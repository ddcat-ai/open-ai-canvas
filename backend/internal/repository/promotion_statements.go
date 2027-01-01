package repository

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"sort"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

type PromotionRuleError struct{ Message string }

func (e *PromotionRuleError) Error() string { return e.Message }
func promotionRule(message string) error    { return &PromotionRuleError{Message: message} }

var ErrPromotionStatement = promotionRule("账单状态已变化，请刷新后重试")

var promotionZone = time.FixedZone("Asia/Shanghai", 8*3600)

func (r *Repository) ReadPromotionSnapshot(fn func(*Repository) error) error {
	options := &sql.TxOptions{ReadOnly: true}
	if r.Dialect() == "postgres" {
		options.Isolation = sql.LevelRepeatableRead
	}
	return r.db.Transaction(func(tx *gorm.DB) error { return fn(&Repository{db: tx}) }, options)
}

func promotionBounds(month string) (time.Time, time.Time, error) {
	start, err := time.ParseInLocation("2006-01", month, promotionZone)
	if err != nil || start.Format("2006-01") != month {
		return time.Time{}, time.Time{}, promotionRule("账期格式无效")
	}
	return start.UTC(), start.AddDate(0, 1, 0).UTC(), nil
}

func promotionDayStart(now time.Time) time.Time {
	v := now.In(promotionZone)
	return time.Date(v.Year(), v.Month(), v.Day(), 0, 0, 0, 0, promotionZone).UTC()
}

func lockPromotionPartner(tx *gorm.DB, partnerID string) error {
	r := tx.Model(&model.PromotionPartner{}).Where("user_id = ?", partnerID).UpdateColumn("user_id", partnerID)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// promotionWindow is one customer's settled_at_ns range [from, to) that is
// both inside an ownership interval and inside one rate interval.
type promotionWindow struct {
	user            string
	snapshotPartner string
	from, to        int64
}

// Bounds the OR list per query so SQLite/PostgreSQL parameter limits hold.
const promotionWindowBatch = 225

// promotionWindowBatches splits one rate's windows into query batches without
// ever separating a customer's windows. The query groups by customer and spec,
// so a customer split across two batches would yield two rows for the same
// spec. A batch only closes at a customer boundary; a single customer with
// more windows than the limit stays in one batch.
func promotionWindowBatches(windows []promotionWindow) [][]promotionWindow {
	batches := [][]promotionWindow{}
	for start := 0; start < len(windows); {
		end := start
		for end < len(windows) {
			next := end + 1
			for next < len(windows) && windows[next].user == windows[end].user {
				next++
			}
			if end > start && next-start > promotionWindowBatch {
				break
			}
			end = next
		}
		batches = append(batches, windows[start:end])
		start = end
	}
	return batches
}

// promotionShareKey groups windows that share one query: the summary role,
// the effective rate, and the effective level 2 cap (nil = level 1 rule).
type promotionShareKey struct {
	role string
	rate int64
	cap  int64 // -1 means no level 2 cap
}

func (k promotionShareKey) capOverride() *int64 {
	if k.cap < 0 {
		return nil
	}
	v := k.cap
	return &v
}

// promotionRateHistory loads a partner's rate intervals and rejects invalid
// or overlapping history, as the level 1 statement always did.
func promotionRateHistory(tx *gorm.DB, partnerID string) ([]model.PromotionRate, error) {
	var rates []model.PromotionRate
	if err := tx.Where("partner_id = ?", partnerID).Order("starts_at").Find(&rates).Error; err != nil {
		return nil, err
	}
	for i, rate := range rates {
		if rate.RateBasisPoints < 0 || rate.RateBasisPoints > 10000 || (rate.EndsAt != nil && rate.EndsAt.Before(rate.StartsAt)) {
			return nil, promotionRule("推广比例历史无效")
		}
		if rate.CapBasisPoints != nil && (*rate.CapBasisPoints < 0 || *rate.CapBasisPoints > 10000) {
			return nil, promotionRule("推广比例历史无效")
		}
		if i > 0 && (rates[i-1].EndsAt == nil || rates[i-1].EndsAt.After(rate.StartsAt)) {
			return nil, promotionRule("推广比例历史重叠")
		}
	}
	return rates, nil
}

// clipWindow narrows [from, to) by an optional [s, e) interval.
func clipWindow(from, to, s time.Time, e *time.Time) (time.Time, time.Time) {
	if s.After(from) {
		from = s
	}
	if e != nil && e.Before(to) {
		to = *e
	}
	return from, to
}

// addLevel1Windows: ownership ∩ level 1 rate ∩ [start, cutoff), keyed by p1
// and the global cap rule. Used for an L1's direct customers and for the L1
// total on its L2s' customers.
func addLevel1Windows(windows map[promotionShareKey][]promotionWindow, role string, ownership []promotionOwnership, rates []model.PromotionRate, start, cutoff time.Time) {
	for _, owner := range ownership {
		for _, rate := range rates {
			from, to := clipWindow(start, cutoff, owner.StartsAt, owner.EndsAt)
			from, to = clipWindow(from, to, rate.StartsAt, rate.EndsAt)
			if from.Before(to) {
				k := promotionShareKey{role, rate.RateBasisPoints, -1}
				windows[k] = append(windows[k], promotionWindow{owner.UserID, owner.SnapshotPartner, from.UnixNano(), to.UnixNano()})
			}
		}
	}
}

// addLevel2Windows: ownership ∩ L2 rate ∩ L1 rate ∩ [start, cutoff), keyed by
// p2_eff = min(p2, p1) and c2. The SQL then caps at min(c2, global ratio).
// With no L1 interval (L1 disabled) or no L2 interval (L2 disabled) at
// settlement there is no window, so the L2 share is 0.
func addLevel2Windows(windows map[promotionShareKey][]promotionWindow, role string, ownership []promotionOwnership, childRates, parentRates []model.PromotionRate, start, cutoff time.Time) error {
	for _, child := range childRates {
		// Every L2 rate interval carries c2; a missing value is corrupt history,
		// never "cap at 0".
		if child.CapBasisPoints == nil {
			return promotionRule("推广比例历史无效")
		}
	}
	for _, owner := range ownership {
		for _, child := range childRates {
			for _, parent := range parentRates {
				from, to := clipWindow(start, cutoff, owner.StartsAt, owner.EndsAt)
				from, to = clipWindow(from, to, child.StartsAt, child.EndsAt)
				from, to = clipWindow(from, to, parent.StartsAt, parent.EndsAt)
				if !from.Before(to) {
					continue
				}
				rate := min(child.RateBasisPoints, parent.RateBasisPoints)
				k := promotionShareKey{role, rate, *child.CapBasisPoints}
				windows[k] = append(windows[k], promotionWindow{owner.UserID, owner.SnapshotPartner, from.UnixNano(), to.UnixNano()})
			}
		}
	}
	return nil
}

// promotionShareWindows builds the settlement windows of one statement, keyed
// by role, effective rate and level 2 cap, plus the customer labels. The
// statement, the pending-cost list and cost resolution all use it, so they
// always agree on which orders each partner is paid for.
func promotionShareWindows(tx *gorm.DB, partnerID string, start, cutoff time.Time) (map[promotionShareKey][]promotionWindow, map[string]string, error) {
	var partner model.PromotionPartner
	if err := tx.Where("user_id = ?", partnerID).Limit(1).Find(&partner).Error; err != nil {
		return nil, nil, err
	}
	rates, err := promotionRateHistory(tx, partnerID)
	if err != nil {
		return nil, nil, err
	}
	ownership, err := promotionReportingIntervals(tx, partnerID, start, cutoff)
	if err != nil {
		return nil, nil, err
	}
	labels := map[string]string{}
	remember := func(rows []promotionOwnership) {
		for _, owner := range rows {
			labels[owner.UserID] = owner.CustomerLabel
		}
	}
	remember(ownership)
	windows := map[promotionShareKey][]promotionWindow{}
	if partner.Level == promotionLevel2 {
		if partner.ParentPartnerID == nil {
			return nil, nil, promotionRule("二级推广人缺少上级")
		}
		parentRates, err := promotionRateHistory(tx, *partner.ParentPartnerID)
		if err != nil {
			return nil, nil, err
		}
		if err := addLevel2Windows(windows, model.PromotionSummaryRoleDirect, ownership, rates, parentRates, start, cutoff); err != nil {
			return nil, nil, err
		}
		return windows, labels, nil
	}
	addLevel1Windows(windows, model.PromotionSummaryRoleDirect, ownership, rates, start, cutoff)
	var children []model.PromotionPartner
	if err := tx.Where("parent_partner_id = ? AND level = ?", partnerID, promotionLevel2).Order("user_id").Find(&children).Error; err != nil {
		return nil, nil, err
	}
	for _, child := range children {
		childOwnership, err := promotionReportingIntervals(tx, child.UserID, start, cutoff)
		if err != nil {
			return nil, nil, err
		}
		childRates, err := promotionRateHistory(tx, child.UserID)
		if err != nil {
			return nil, nil, err
		}
		remember(childOwnership)
		addLevel1Windows(windows, model.PromotionSummaryRoleDirect, childOwnership, rates, start, cutoff)
		if err := addLevel2Windows(windows, model.PromotionSummaryRoleDownlineShare, childOwnership, childRates, rates, start, cutoff); err != nil {
			return nil, nil, err
		}
	}
	return windows, labels, nil
}

// The database aggregates existing final billing snapshots. Only grouped rows
// cross this boundary; customer requests never call this method.
//
// Level 1 statement: direct customers as before (role direct, L1 rule); for
// each L2 child, the L1 total on the child's customers (role direct, L1 rule)
// and the share handed down (role downline_share, negative numerators, L2
// rule). Level 2 statement: its own customers at the L2 rule (role direct).
// Both levels derive the L2 share from orders with the same windows, so the
// L1 deduction and the L2 statement always agree.
func promotionGroupedConsumption(tx *gorm.DB, partnerID string, start, cutoff time.Time) ([]model.PromotionSummary, error) {
	items := []model.PromotionSummary{}
	windows, labels, err := promotionShareWindows(tx, partnerID, start, cutoff)
	if err != nil {
		return nil, err
	}
	const fixedAmount = "CASE WHEN billing_mode IN ('token','per_second') THEN 0 ELSE actual_amount_microcredits END"
	group := "model, capability, usage_spec_json, billing_mode, unit_price_microcredits, input_token_price_microcredits, output_token_price_microcredits, cached_token_price_microcredits, multiplier_basis_points, " + fixedAmount
	group += ", cap_policy_version, profit_basis_points, cap_state"
	for _, field := range []string{"cost_unit_price_microcredits", "cost_input_token_price_microcredits", "cost_output_token_price_microcredits", "cost_cached_token_price_microcredits"} {
		group += ", CASE WHEN cap_state='uncapped' THEN 0 ELSE " + field + " END"
	}
	group += ", CASE WHEN cap_state='uncapped' OR billing_mode IN ('token','per_second') THEN 0 ELSE settled_cost_microcredits END"
	selects := `model, capability, usage_spec_json, billing_mode, unit_price_microcredits,
	input_token_price_microcredits AS input_price_microcredits, output_token_price_microcredits AS output_price_microcredits,
	cached_token_price_microcredits AS cached_price_microcredits, multiplier_basis_points, ` + fixedAmount + ` AS fixed_amount_microcredits,
	COUNT(*) AS order_count, SUM(quantity) AS quantity, SUM(input_tokens) AS input_tokens, SUM(output_tokens) AS output_tokens,
	SUM(cached_tokens) AS cached_tokens, SUM(actual_amount_microcredits) AS microcredits`
	selects += `, cap_policy_version, profit_basis_points, cap_state,
 SUM(CASE WHEN cap_state IN ('uncapped','pending_cost') THEN 0 ELSE gross_profit_microcredits END) AS gross_profit_microcredits`
	keys := make([]promotionShareKey, 0, len(windows))
	for k := range windows {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.role != b.role {
			return a.role < b.role
		}
		if a.rate != b.rate {
			return a.rate < b.rate
		}
		return a.cap < b.cap
	})
	for _, key := range keys {
		list := windows[key]
		// One customer's windows can come from several ownership intervals
		// (e.g. direct, then under an L2); keep them adjacent so batching never
		// splits a customer and the GROUP BY yields one row per spec.
		sort.SliceStable(list, func(i, j int) bool { return list[i].user < list[j].user })
		for _, batch := range promotionWindowBatches(list) {
			conditions, args := promotionWindowFilter(batch)
			var rows []model.PromotionSummary
			err := tx.Table("(?) capped", promotionCapQueryWithCap(tx, key.rate, key.capOverride())).Select("report_subject AS customer_id, "+selects).
				Where("status = ? AND actual_amount_microcredits > 0", model.BillingStatusSettled).
				Where(conditions, args...).Group("report_subject, " + group).Limit(10001).Scan(&rows).Error
			if err != nil {
				return nil, err
			}
			if len(items)+len(rows) > 10000 {
				return nil, promotionRule("本月规格分组超过上限，请联系管理员")
			}
			for i := range rows {
				row := &rows[i]
				if row.CapState == "invalid_amount" {
					return nil, promotionRule("单笔金额超出毛利封顶精确计算范围")
				}
				if row.CapState == "missing_cap_policy" {
					return nil, promotionRule("请先配置毛利封顶规则")
				}
				if row.Microcredits < 0 || row.OrderCount < 0 || row.Quantity < 0 || row.InputTokens < 0 || row.OutputTokens < 0 || row.CachedTokens < 0 {
					return nil, promotionRule("账单汇总溢出或用量异常")
				}
				row.Role, row.CustomerLabel, row.RateBasisPoints = key.role, labels[row.CustomerID], key.rate
				nominal := new(big.Int).Mul(big.NewInt(row.Microcredits), big.NewInt(key.rate))
				commission := new(big.Int).Set(nominal)
				reduction := new(big.Int)
				row.CapLimitNumerator = "0"
				if row.CapState == "pending_cost" {
					commission.SetInt64(0)
				} else if row.CapState != "uncapped" {
					if row.GrossProfitMicrocredits < 0 {
						return nil, promotionRule("毛利汇总溢出")
					}
					limit := new(big.Int).Mul(big.NewInt(row.GrossProfitMicrocredits), big.NewInt(row.ProfitBasisPoints))
					row.CapLimitNumerator = limit.String()
					if row.CapState == "capped" {
						commission.Set(limit)
						reduction.Sub(nominal, limit)
					}
				}
				if key.role == model.PromotionSummaryRoleDownlineShare {
					// Handed to the L2: deducted from the L1 statement.
					nominal.Neg(nominal)
					commission.Neg(commission)
					reduction.Neg(reduction)
				}
				row.NominalNumerator, row.CommissionNumerator, row.CapReductionNumerator = nominal.String(), commission.String(), reduction.String()
			}
			items = append(items, rows...)
		}
	}
	if err := promotionCheckNetShare(items); err != nil {
		return nil, err
	}
	// Stable content hashes make reviewing a snapshot meaningful even when a
	// concurrent daily rebuild changed its row IDs.
	sort.Slice(items, func(i, j int) bool { return promotionSummaryKey(items[i]) < promotionSummaryKey(items[j]) })
	return items, nil
}

// promotionCheckNetShare enforces L1 net = L1 total − L2 share ≥ 0 per
// customer. p2_eff ≤ p1 and c2_eff ≤ global make it hold order by order, and
// a customer's direct rows only add non-negative amounts, so a violation means
// corrupt history and the statement is refused.
func promotionCheckNetShare(items []model.PromotionSummary) error {
	total, share := map[string]*big.Int{}, map[string]*big.Int{}
	for _, row := range items {
		n, ok := new(big.Int).SetString(row.CommissionNumerator, 10)
		if !ok {
			return promotionRule("返利金额无效")
		}
		bucket := total
		if row.Role == model.PromotionSummaryRoleDownlineShare {
			bucket = share
		}
		if bucket[row.CustomerID] == nil {
			bucket[row.CustomerID] = new(big.Int)
		}
		bucket[row.CustomerID].Add(bucket[row.CustomerID], n)
	}
	for customer, handed := range share {
		gross := total[customer]
		if gross == nil {
			gross = new(big.Int)
		}
		if new(big.Int).Add(gross, handed).Sign() < 0 {
			return promotionRule("二级分成超过一级返利，停止核算")
		}
	}
	return nil
}

func promotionSummaryKey(row model.PromotionSummary) string {
	row.ID, row.StatementID = "", ""
	b, _ := json.Marshal(row)
	// Role is not in the JSON; prefix non-direct rows so a share row never
	// collides with a direct row. Direct keys are unchanged.
	prefix := ""
	if row.Role != "" && row.Role != model.PromotionSummaryRoleDirect {
		prefix = row.Role + ":"
	}
	return prefix + row.CustomerID + ":" + string(b) + ":" + row.CommissionNumerator + ":" + row.CapLimitNumerator
}

func promotionBuildSnapshot(tx *gorm.DB, partnerID, month string, cutoff time.Time) (*model.PromotionStatement, []model.PromotionSummary, error) {
	start, end, err := promotionBounds(month)
	if err != nil {
		return nil, nil, err
	}
	if cutoff.After(end) {
		cutoff = end
	}
	if cutoff.Before(start) {
		cutoff = start
	}
	rows, err := promotionGroupedConsumption(tx, partnerID, start, cutoff)
	if err != nil {
		return nil, nil, err
	}
	statement := &model.PromotionStatement{PartnerID: partnerID, Month: month, Status: model.PromotionDraft, CutoffAt: cutoff, CalculatedAt: time.Now().UTC(), CarryInNumerator: "0", CarryOutNumerator: "0"}
	total := new(big.Int)
	nominalTotal, capTotal, pendingTotal, downlineTotal := new(big.Int), new(big.Int), new(big.Int), new(big.Int)
	hash := sha256.New()
	for _, row := range rows {
		// downline_share rows repeat orders already counted by the L1 total
		// rows; they only contribute their (negative) money.
		share := row.Role == model.PromotionSummaryRoleDownlineShare
		if !share {
			if statement.ConsumptionMicrocredits > math.MaxInt64-row.Microcredits || statement.OrderCount > math.MaxInt64-row.OrderCount {
				return nil, nil, promotionRule("账单合计超出上限")
			}
			statement.ConsumptionMicrocredits += row.Microcredits
			statement.OrderCount += row.OrderCount
		}
		n, ok := new(big.Int).SetString(row.CommissionNumerator, 10)
		if !ok {
			return nil, nil, promotionRule("返利金额无效")
		}
		total.Add(total, n)
		nominal, ok := new(big.Int).SetString(row.NominalNumerator, 10)
		if !ok {
			return nil, nil, promotionRule("返利金额无效")
		}
		reduction, ok := new(big.Int).SetString(row.CapReductionNumerator, 10)
		if !ok {
			return nil, nil, promotionRule("封顶金额无效")
		}
		if share {
			// Nominal, cap reduction and pending totals describe the partner's
			// own (direct) commission. The handed-down share is reported on its
			// own, and an uncomputable share gets its own approval flag.
			downlineTotal.Add(downlineTotal, n)
			if row.CapState == "pending_cost" {
				statement.DownlinePending = true
			}
		} else {
			nominalTotal.Add(nominalTotal, nominal)
			capTotal.Add(capTotal, reduction)
			if row.CapState == "pending_cost" {
				statement.PendingOrderCount += row.OrderCount
				pendingTotal.Add(pendingTotal, nominal)
			}
			if row.CapState == "capped" {
				statement.CappedOrderCount += row.OrderCount
			}
		}
		fmt.Fprintln(hash, promotionSummaryKey(row))
	}
	var adjustments []model.PromotionRefund
	if err := tx.Where("partner_id = ? AND month = ?", partnerID, month).Order("id").Find(&adjustments).Error; err != nil {
		return nil, nil, err
	}
	adjustment := new(big.Int)
	for _, entry := range adjustments {
		if !entry.EffectiveAt.Before(cutoff) {
			continue
		}
		n, ok := new(big.Int).SetString(entry.CommissionNumerator, 10)
		if !ok {
			return nil, nil, promotionRule("退款返利金额无效")
		}
		adjustment.Sub(adjustment, n)
		fmt.Fprintln(hash, entry.ID, entry.CommissionNumerator)
	}
	statement.CommissionNumerator, statement.AdjustmentNumerator = total.String(), adjustment.String()
	statement.NominalNumerator, statement.CapReductionNumerator, statement.PendingNumerator = nominalTotal.String(), capTotal.String(), pendingTotal.String()
	statement.DownlineNumerator = downlineTotal.String()
	statement.Digest = hex.EncodeToString(hash.Sum(nil))
	return statement, rows, nil
}

// Receipt availability is read by primary key without loading private image bytes.
const promotionStatementReadColumns = "promotion_statements.*, EXISTS (SELECT 1 FROM promotion_proofs WHERE promotion_proofs.statement_id = promotion_statements.id) AS has_payment_proof"

func promotionRefreshLocked(tx *gorm.DB, partnerID, month string, cutoff time.Time) (*model.PromotionStatement, error) {
	var previous model.PromotionStatement
	err := tx.Select(promotionStatementReadColumns).First(&previous, "partner_id = ? AND month = ?", partnerID, month).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err == nil && previous.Status != model.PromotionDraft {
		return &previous, nil
	}
	current, rows, err := promotionBuildSnapshot(tx, partnerID, month, cutoff)
	if err != nil {
		return nil, err
	}
	current.ID, current.Version = previous.ID, previous.Version+1
	if current.ID == "" {
		current.ID = newRepositoryID()
	}
	current.CreatedAt = previous.CreatedAt
	if err := tx.Save(current).Error; err != nil {
		return nil, err
	}
	if err := tx.Where("statement_id = ?", current.ID).Delete(&model.PromotionSummary{}).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].ID, rows[i].StatementID = newRepositoryID(), current.ID
	}
	if len(rows) > 0 {
		if err := tx.CreateInBatches(rows, 100).Error; err != nil {
			return nil, err
		}
	}
	return current, nil
}

func (r *Repository) RefreshPromotionMonth(partnerID, month string, now time.Time) (*model.PromotionStatement, error) {
	var result *model.PromotionStatement
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockPromotionPartner(tx, partnerID); err != nil {
			return err
		}
		var partner model.PromotionPartner
		if err := tx.First(&partner, "user_id = ?", partnerID).Error; err != nil {
			return err
		}
		if month < partner.CreatedAt.In(promotionZone).Format("2006-01") || month > now.In(promotionZone).Format("2006-01") {
			return promotionRule("账期应在推广资格创建月份与当前月份之间")
		}
		var err error
		result, err = promotionRefreshLocked(tx, partnerID, month, promotionDayStart(now))
		return err
	})
	return result, err
}

// Each partner is a retryable daily unit. A failed transaction keeps the old
// snapshot and day marker without blocking other partners' completed work.
func (r *Repository) RunPromotionDaily(now time.Time) error {
	var partners []model.PromotionPartner
	if err := r.db.Order("user_id").Find(&partners).Error; err != nil {
		return err
	}
	var failures []error
	for _, partner := range partners {
		if err := r.db.Statement.Context.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		attempted := time.Now().UTC()
		revision, failedMonth, err := r.runPromotionDailyAttempt(partner, now)
		day := now.In(promotionZone).Format("2006-01-02")
		if revision != 0 {
			if saveErr := r.finishPromotionDiagnostic(partner.UserID, revision, attempted, day, failedMonth, err); saveErr != nil {
				logPromotionDiagnosticFailure(partner.UserID, saveErr)
			}
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("partner %s: %w", partner.UserID, err))
		}
	}
	return errors.Join(failures...)
}

func (r *Repository) PromotionStatements(partnerID string, limit, offset int) ([]model.PromotionStatement, int64, error) {
	rows := []model.PromotionStatement{}
	var total int64
	q := r.db.Model(&model.PromotionStatement{}).Where("partner_id = ?", partnerID)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := q.Select(promotionStatementReadColumns).Order("month DESC").Limit(limit).Offset(offset).Find(&rows).Error
	return rows, total, err
}

func (r *Repository) PromotionStatement(id string) (*model.PromotionStatement, error) {
	var row model.PromotionStatement
	err := r.db.Select(promotionStatementReadColumns).First(&row, "id = ?", id).Error
	return &row, err
}

func (r *Repository) PromotionSummaryPage(statementID string, limit, offset int) ([]model.PromotionSummary, int64, error) {
	rows := []model.PromotionSummary{}
	var total int64
	q := r.db.Model(&model.PromotionSummary{}).Where("statement_id = ?", statementID)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := q.Order("customer_label, model, usage_spec_json, unit_price_microcredits, multiplier_basis_points, rate_basis_points, id").Limit(limit).Offset(offset).Find(&rows).Error
	return rows, total, err
}

func (r *Repository) PromotionAdjustments(partnerID, month string, limit, offset int) ([]model.PromotionRefund, int64, error) {
	rows := []model.PromotionRefund{}
	var total int64
	q := r.db.Model(&model.PromotionRefund{}).Where("partner_id = ? AND month = ?", partnerID, month)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := q.Order("created_at DESC, id").Limit(limit).Offset(offset).Find(&rows).Error
	return rows, total, err
}
