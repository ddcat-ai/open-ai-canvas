package repository

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"math/big"
	"sort"
	"time"
	"yingce/backend/internal/model"
)

func (r *Repository) PromotionCapPolicy() (*model.PromotionCapPolicy, error) {
	var p model.PromotionCapPolicy
	err := r.db.Order("version DESC").First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &model.PromotionCapPolicy{ProfitBasisPoints: 5000}, nil
	}
	return &p, err
}

type PromotionPendingCost struct {
	OrderID       string    `json:"orderId"`
	CustomerLabel string    `json:"customerLabel"`
	Model         string    `json:"model"`
	Microcredits  int64     `json:"microcredits,string"`
	SettledAt     time.Time `json:"settledAt"`
}

func (r *Repository) PromotionPendingCosts(partner, month string, cutoff time.Time, limit, offset int) ([]PromotionPendingCost, int64, error) {
	start, end, err := promotionBounds(month)
	if err != nil {
		return nil, 0, err
	}
	if cutoff.Before(end) {
		end = cutoff
	}
	// The same windows the statement uses: for an L1 its direct customers and
	// its L2s' customers (both the L1 total and the handed-down share), for an
	// L2 its own customers at the L2 rule. An order is listed once even when
	// both the L1 total and the L2 share wait for its cost.
	windows, labels, err := promotionShareWindows(r.db, partner, start, end)
	if err != nil {
		return nil, 0, err
	}
	type pendingRow struct {
		PromotionPendingCost
		UserID      string
		SettledAtNS int64
	}
	found := map[string]pendingRow{}
	for key, list := range windows {
		sort.SliceStable(list, func(i, j int) bool { return list[i].user < list[j].user })
		for _, batch := range promotionWindowBatches(list) {
			conditions, args := promotionWindowFilter(batch)
			var rows []pendingRow
			err := r.db.Table("(?) c", promotionCapQueryWithCap(r.db, key.rate, key.capOverride())).
				Where("c.status = ? AND c.actual_amount_microcredits > 0 AND c.cap_state = ?", model.BillingStatusSettled, "pending_cost").
				Where(conditions, args...).
				Select("c.id AS order_id, c.report_subject AS user_id, c.model, c.actual_amount_microcredits AS microcredits, c.settled_at, c.settled_at_ns").
				Scan(&rows).Error
			if err != nil {
				return nil, 0, err
			}
			for _, row := range rows {
				found[row.OrderID] = row
			}
		}
	}
	ordered := make([]pendingRow, 0, len(found))
	for _, row := range found {
		ordered = append(ordered, row)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].SettledAtNS != ordered[j].SettledAtNS {
			return ordered[i].SettledAtNS < ordered[j].SettledAtNS
		}
		return ordered[i].OrderID < ordered[j].OrderID
	})
	items := []PromotionPendingCost{}
	total := int64(len(ordered))
	if offset < 0 {
		offset = 0
	}
	for i := offset; i < len(ordered) && (limit <= 0 || i < offset+limit); i++ {
		row := ordered[i]
		row.CustomerLabel = labels[row.UserID]
		items = append(items, row.PromotionPendingCost)
	}
	return items, total, nil
}

func (r *Repository) SavePromotionCapPolicy(actor string, enabled bool, bps, version int64, now time.Time) (*model.PromotionCapPolicy, error) {
	if bps < 0 || bps > 10000 || version < 0 {
		return nil, promotionRule("毛利封顶比例应在0%到100%之间")
	}
	var result model.PromotionCapPolicy
	err := r.db.Transaction(func(tx *gorm.DB) error {
		current, err := (&Repository{db: tx}).PromotionCapPolicy()
		if err != nil {
			return err
		}
		if current.Version != version {
			return ErrPromotionStatement
		}
		if current.Version > 0 && current.Enabled == enabled && current.ProfitBasisPoints == bps {
			result = *current
			return nil
		}
		if now.UnixNano() <= current.StartsAtNS {
			return ErrPromotionStatement
		}
		result = model.PromotionCapPolicy{Version: version + 1, Enabled: enabled, ProfitBasisPoints: bps, StartsAt: now.UTC(), StartsAtNS: now.UnixNano(), ActorID: actor}
		if err := tx.Create(&result).Error; err != nil {
			return err
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: actor, TargetID: "global", Action: "cap.configure", Detail: fmt.Sprintf("version=%d enabled=%t profitBasisPoints=%d", result.Version, enabled, bps)}).Error
	})
	return &result, err
}

func promotionOrderPolicy(tx *gorm.DB, at int64) (*model.PromotionCapPolicy, error) {
	var p model.PromotionCapPolicy
	err := tx.Where("starts_at_ns <= ?", at).Order("version DESC").First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &p, nil
	}
	return &p, err
}

// The SQL compares per-order amounts before grouping. Multiplications are
// bounded before use so SQLite cannot silently promote large integers to floats.
func promotionCapQuery(tx *gorm.DB, rate int64) *gorm.DB {
	return promotionCapQueryWithCap(tx, rate, nil)
}

// promotionCapQueryWithCap is promotionCapQuery with an optional level 2 cap.
// nil keeps the level 1 rule: the global policy, uncapped when it is disabled.
// A non-nil c2 always caps, at min(c2, global ratio at settlement): the global
// ratio still bounds c2 when the global cap is switched off (user decision).
// With no policy revision at settlement there is no global ratio to bound c2,
// so the order is marked missing_cap_policy and the statement is refused.
func promotionCapQueryWithCap(tx *gorm.DB, rate int64, capBPS *int64) *gorm.DB {
	profit := "CASE WHEN p.enabled THEN p.profit_basis_points ELSE 0 END AS profit_basis_points,\n CASE WHEN p.enabled THEN 1 ELSE 0 END AS cap_enabled"
	missing := ""
	if capBPS != nil {
		profit = fmt.Sprintf("CASE WHEN p.profit_basis_points IS NULL THEN 0 WHEN %d < p.profit_basis_points THEN %d ELSE p.profit_basis_points END AS profit_basis_points,\n 1 AS cap_enabled,\n CASE WHEN p.version IS NULL THEN 1 ELSE 0 END AS cap_missing", *capBPS, *capBPS)
		missing = "WHEN cap_missing=1 THEN 'missing_cap_policy'\n "
	}
	base := tx.Table("billing_orders b").Where("(" + promotionBoundSQL + ") OR (" + promotionLegacySQL + ")").Select(`b.*, ` + promotionReportSubjectSQL + ` AS report_subject, COALESCE(b.promotion_partner_id, '') AS report_partner, COALESCE(p.version,0) AS cap_policy_version,
 ` + profit).
		Joins(`LEFT JOIN promotion_cap_policies p ON p.version = (SELECT MAX(p2.version) FROM promotion_cap_policies p2 WHERE p2.starts_at_ns <= b.settled_at_ns)`)
	gross := `CASE WHEN settled_cost_microcredits IS NULL OR settled_cost_microcredits < 0 OR settled_cost_microcredits >= actual_amount_microcredits THEN 0 ELSE actual_amount_microcredits - settled_cost_microcredits END`
	state := fmt.Sprintf(`CASE `+missing+`WHEN cap_enabled=0 THEN 'uncapped'
 WHEN actual_amount_microcredits>922337203685477 THEN 'invalid_amount'
 WHEN settled_cost_microcredits IS NULL OR settled_cost_microcredits<0 THEN 'pending_cost'
 WHEN (%s)*profit_basis_points <= actual_amount_microcredits*%d THEN 'capped' ELSE 'within_limit' END`, gross, rate)
	return tx.Table("(?) cap_input", base).Select("cap_input.*, " + state + " AS cap_state, " + gross + " AS gross_profit_microcredits")
}

func promotionOrderRate(tx *gorm.DB, partner string, order model.BillingOrder) (int64, bool, error) {
	owned, known, err := promotionOrderOwnership(tx, partner, order)
	if err != nil {
		return 0, false, err
	}
	if !known {
		// Same contract as the former binding lookup: a customer that never
		// belonged to this partner is not found.
		return 0, false, gorm.ErrRecordNotFound
	}
	if !owned {
		return 0, false, nil
	}
	var rates []model.PromotionRate
	if err := tx.Where("partner_id = ?", partner).Find(&rates).Error; err != nil {
		return 0, false, err
	}
	rate, matched := int64(0), false
	for _, r := range rates {
		if !order.SettledAt.Before(r.StartsAt) && (r.EndsAt == nil || order.SettledAt.Before(*r.EndsAt)) {
			if matched || r.RateBasisPoints < 0 || r.RateBasisPoints > 10000 {
				return 0, false, promotionRule("推广比例历史异常")
			}
			rate, matched = r.RateBasisPoints, true
		}
	}
	return rate, matched, nil
}

func promotionNetCommission(order model.BillingOrder, rate, refunded int64, policy *model.PromotionCapPolicy) (*big.Int, bool) {
	revenue := max(int64(0), order.ActualAmountMicrocredits-refunded)
	nominal := new(big.Int).Mul(big.NewInt(revenue), big.NewInt(rate))
	if !policy.Enabled {
		return nominal, false
	}
	if order.SettledCostMicrocredits == nil || *order.SettledCostMicrocredits < 0 {
		return new(big.Int), true
	}
	gross := max(int64(0), revenue-*order.SettledCostMicrocredits)
	limit := new(big.Int).Mul(big.NewInt(gross), big.NewInt(policy.ProfitBasisPoints))
	if nominal.Cmp(limit) > 0 {
		return limit, false
	}
	return nominal, false
}

func promotionRefundCommission(tx *gorm.DB, partner string, order model.BillingOrder, amount int64) (string, bool, error) {
	rate, matched, err := promotionOrderRate(tx, partner, order)
	if err != nil {
		return "", false, err
	}
	if !matched {
		return "0", false, nil
	}
	policy, err := promotionOrderPolicy(tx, order.SettledAtNS)
	if err != nil {
		return "", false, err
	}
	before, pending := promotionNetCommission(order, rate, order.SettledRefundMicrocredits, policy)
	after, _ := promotionNetCommission(order, rate, order.SettledRefundMicrocredits+amount, policy)
	return new(big.Int).Sub(before, after).String(), pending, nil
}

func (r *Repository) ResolvePromotionCost(actor, partner, orderID, reason string, amount int64, now time.Time) error {
	if amount < 0 {
		return promotionRule("成本不能为负数")
	}
	owner, parent, err := promotionLevel2OrderChain(r.db, orderID)
	if err != nil {
		return err
	}
	if owner != "" {
		// The order belongs to an L2 at settlement: the admin may name the L2 or
		// its L1; anyone else is rejected. Both statements are refreshed.
		if partner != owner && partner != parent {
			return promotionRule("该订单结算时不属于此推广人")
		}
		return r.resolveLevel2Cost(actor, parent, owner, orderID, reason, amount, now)
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockPromotionPartner(tx, partner); err != nil {
			return err
		}
		var order model.BillingOrder
		if err := tx.First(&order, "id = ?", orderID).Error; err != nil {
			return err
		}
		if order.Status != model.BillingStatusSettled || order.SettledAt == nil || order.SettledCostMicrocredits != nil {
			return promotionRule("仅能补录已结算且成本待核算的订单")
		}
		_, matched, err := promotionOrderRate(tx, partner, order)
		if err != nil {
			return err
		}
		if !matched {
			return promotionRule("该订单不属于有效推广消费")
		}
		policy, err := promotionOrderPolicy(tx, order.SettledAtNS)
		if err != nil {
			return err
		}
		if !policy.Enabled {
			return promotionRule("该订单未启用毛利封顶")
		}
		month := order.SettledAt.In(promotionZone).Format("2006-01")
		var statement model.PromotionStatement
		err = tx.First(&statement, "partner_id = ? AND month = ?", partner, month).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil && statement.Status != model.PromotionDraft {
			return promotionRule("账期已审核，不能补改成本")
		}
		result := tx.Model(&model.BillingOrder{}).Where("id = ? AND settled_cost_microcredits IS NULL", orderID).Update("settled_cost_microcredits", amount)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrPromotionStatement
		}
		order.SettledCostMicrocredits = &amount
		order.SettledRefundMicrocredits = 0
		var refunds []model.PromotionRefund
		if err := tx.Where("billing_order_id = ?", orderID).Order("created_at, id").Find(&refunds).Error; err != nil {
			return err
		}
		for _, ref := range refunds {
			if !ref.CalculationPending {
				return promotionRule("退款核算状态已变化，请刷新")
			}
			n, _, err := promotionRefundCommission(tx, partner, order, ref.Microcredits)
			if err != nil {
				return err
			}
			if err := tx.Model(&ref).Updates(map[string]any{"commission_numerator": n, "calculation_pending": false}).Error; err != nil {
				return err
			}
			order.SettledRefundMicrocredits += ref.Microcredits
		}
		if err := tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: actor, TargetID: orderID, Action: "cost.resolve", Detail: fmt.Sprintf("microcredits=%d reason=%s", amount, reason)}).Error; err != nil {
			return err
		}
		_, err = promotionRefreshLocked(tx, partner, month, promotionDayStart(now))
		return err
	})
}

// promotionLevel2OrderChain returns the L2 that owned the order's customer at
// settlement and that L2's parent. Both are empty when the order is not an L2
// customer's order (direct L1 orders keep the existing single-level path).
func promotionLevel2OrderChain(tx *gorm.DB, orderID string) (string, string, error) {
	var order model.BillingOrder
	if err := tx.Select("id", "user_id", "settled_at", "team_id", "membership_id", "billing_account_id", "promotion_attribution_state", "promotion_subject_key", "promotion_partner_id").First(&order, "id = ?", orderID).Error; err != nil {
		return "", "", err
	}
	subject, frozen := promotionReportIdentity(order)
	if order.SettledAt == nil || subject == "" {
		return "", "", nil
	}
	ownerID := frozen
	if ownerID == "" {
		var history []model.PromotionBindingHistory
		if err := tx.Where("user_id = ?", subject).Find(&history).Error; err != nil {
			return "", "", err
		}
		for _, h := range history {
			if (promotionOwnership{StartsAt: h.StartsAt, EndsAt: h.EndsAt}).contains(*order.SettledAt) {
				ownerID = h.PartnerID
				break
			}
		}
	}
	if ownerID != "" {
		var owner model.PromotionPartner
		if err := tx.Where("user_id = ?", ownerID).Limit(1).Find(&owner).Error; err != nil {
			return "", "", err
		}
		if owner.Level == promotionLevel2 && owner.ParentPartnerID != nil {
			return owner.UserID, *owner.ParentPartnerID, nil
		}
		return "", "", nil
	}
	return "", "", nil
}

// promotionOrderInWindows reports whether an order falls in any of the given
// statement windows.
func promotionOrderInWindows(windows map[promotionShareKey][]promotionWindow, order model.BillingOrder) bool {
	subject, partner := promotionReportIdentity(order)
	for _, list := range windows {
		for _, w := range list {
			if w.user == subject && w.snapshotPartner == partner && order.SettledAtNS >= w.from && order.SettledAtNS < w.to {
				return true
			}
		}
	}
	return false
}

// resolveLevel2Cost records a missing cost for an L2 customer's order and
// refreshes the L1 and L2 statements in the same transaction. Unlike the
// level 1 path it does not require the global cap to be enabled: the L2 share
// is capped at c2 even then, so it needs the cost. Partner rows are locked
// upper first.
func (r *Repository) resolveLevel2Cost(actor, parentID, childID, orderID, reason string, amount int64, now time.Time) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockPromotionPartner(tx, parentID); err != nil {
			return err
		}
		if err := lockPromotionPartner(tx, childID); err != nil {
			return err
		}
		// Re-check the chain under lock.
		owner, parent, err := promotionLevel2OrderChain(tx, orderID)
		if err != nil {
			return err
		}
		if owner != childID || parent != parentID {
			return promotionRule("该订单结算时不属于此推广人")
		}
		var order model.BillingOrder
		if err := tx.First(&order, "id = ?", orderID).Error; err != nil {
			return err
		}
		if order.Status != model.BillingStatusSettled || order.SettledAt == nil || order.SettledCostMicrocredits != nil {
			return promotionRule("仅能补录已结算且成本待核算的订单")
		}
		start, end, err := promotionBounds(order.SettledAt.In(promotionZone).Format("2006-01"))
		if err != nil {
			return err
		}
		// The order needs a cost if either level computes on it. After the L2 is
		// disabled its own windows end, but the L1 still earns the full share on
		// the L2's old customers and needs the cost when the global cap is on.
		childWindows, _, err := promotionShareWindows(tx, childID, start, end)
		if err != nil {
			return err
		}
		parentWindows, _, err := promotionShareWindows(tx, parentID, start, end)
		if err != nil {
			return err
		}
		if !promotionOrderInWindows(childWindows, order) && !promotionOrderInWindows(parentWindows, order) {
			return promotionRule("该订单不属于有效推广消费")
		}
		month := order.SettledAt.In(promotionZone).Format("2006-01")
		for _, partner := range []string{parentID, childID} {
			var statement model.PromotionStatement
			err := tx.First(&statement, "partner_id = ? AND month = ?", partner, month).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if err == nil && statement.Status != model.PromotionDraft {
				return promotionRule("账期已审核，不能补改成本")
			}
		}
		result := tx.Model(&model.BillingOrder{}).Where("id = ? AND settled_cost_microcredits IS NULL", orderID).Update("settled_cost_microcredits", amount)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrPromotionStatement
		}
		// Refunds taken while the cost was unknown are re-derived now, at both
		// levels, and their statements refreshed with the one below.
		order.SettledCostMicrocredits = &amount
		if err := recalculateLevel2Refunds(tx, order, now); err != nil {
			return err
		}
		if err := tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: actor, TargetID: orderID, Action: "cost.resolve", Detail: truncatePromotionDetail(fmt.Sprintf("microcredits=%d l1=%s l2=%s reason=%s", amount, parentID, childID, reason))}).Error; err != nil {
			return err
		}
		for _, partner := range []string{parentID, childID} {
			if _, err := promotionRefreshLocked(tx, partner, month, promotionDayStart(now)); err != nil {
				return err
			}
		}
		return nil
	})
}
