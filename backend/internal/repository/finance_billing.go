// 计费订单：预留、运行中、结算、退款与恢复。
//
// 积分扣减遵循「先预留、再按实际用量结算、多退少补」；所有状态迁移都带期望状态条件，
// 并发或重复的结算/退款请求只有一个会生效（ErrBillingStateConflict）。

package repository

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/imagebilling"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func (r *Repository) ReserveBillingOrder(order *model.BillingOrder) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		return reserveBillingOrder(tx, order)
	})
}

func reserveBillingOrder(tx *gorm.DB, order *model.BillingOrder) error {
	if err := validateBillingChargeLimit(*order, order.AmountMicrocredits); err != nil {
		return err
	}
	if order.ReservedAmountMicrocredits <= 0 {
		order.ReservedAmountMicrocredits = order.AmountMicrocredits
	}
	account := model.CreditAccount{UserID: order.UserID}
	if order.TeamID != "" {
		if err := validateTeamBillingReservation(tx, order); err != nil {
			return err
		}
	} else {
		order.BillingAccountID = model.PersonalCreditAccountID(order.UserID)
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&account).Error; err != nil {
			return err
		}
	}
	updatedAccount, alloc, err := reserveAccountForOrder(tx, order)
	if err != nil {
		return err
	}
	if err := tx.Create(order).Error; err != nil {
		return err
	}
	return tx.Create(&model.CreditLedgerEntry{
		ID:        newRepositoryID(),
		UserID:    order.UserID,
		AccountID: order.BillingAccountID, TeamID: order.TeamID, MembershipID: order.MembershipID,
		Type:                       model.CreditLedgerReserve,
		AvailableDeltaMicrocredits: -alloc.General,
		ReservedDeltaMicrocredits:  alloc.General,
		AvailableAfterMicrocredits: updatedAccount.AvailableMicrocredits,
		ReservedAfterMicrocredits:  updatedAccount.ReservedMicrocredits,
		BillingOrderID:             order.ID,
		Model:                      order.Model,
		ChannelID:                  order.ChannelID,
		Scene:                      order.Scene,
		Note:                       referenceVideoLedgerNote(*order),
	}).Error
}

// referenceVideoLedgerNote 在账单流水里写明参考视频秒数和计费状态；没有参考视频时为空。
func referenceVideoLedgerNote(order model.BillingOrder) string {
	if order.ReferenceVideoCount <= 0 {
		return ""
	}
	status := "未计费"
	if order.ReferenceVideoBilled {
		status = "已计费"
		if (order.VideoInputSeconds > 0 && order.VideoInputUnitPriceMicrocredits == 0) || (order.VideoInputFormulaTokens > 0 && order.InputTokenPriceMicrocredits == 0) {
			status = "输入免费"
		}
	}
	if order.ReferenceVideoMillis <= 0 {
		return fmt.Sprintf("参考视频 %d 个%s", order.ReferenceVideoCount, status)
	}
	seconds := fmt.Sprintf("%.1f", float64(order.ReferenceVideoMillis)/1000)
	if order.ReferenceVideoMillis%1000 == 0 {
		seconds = fmt.Sprintf("%d", order.ReferenceVideoMillis/1000)
	}
	return "参考视频 " + seconds + " 秒" + status
}

func joinLedgerNotes(notes ...string) string {
	parts := make([]string, 0, len(notes))
	for _, note := range notes {
		if note = strings.TrimSpace(note); note != "" {
			parts = append(parts, note)
		}
	}
	return strings.Join(parts, "；")
}

func (r *Repository) BillingOrder(id string) (*model.BillingOrder, error) {
	var order model.BillingOrder
	if err := r.db.First(&order, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &order, nil
}

func (r *Repository) BillingOrdersByIDs(ids []string) (map[string]model.BillingOrder, error) {
	result := make(map[string]model.BillingOrder, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var orders []model.BillingOrder
	if err := r.db.Where("id IN ?", ids).Find(&orders).Error; err != nil {
		return nil, err
	}
	for _, order := range orders {
		result[order.ID] = order
	}
	return result, nil
}

func (r *Repository) BillingOrdersByTaskIDs(userID string, taskIDs []string) (map[string]model.BillingOrder, error) {
	result := make(map[string]model.BillingOrder, len(taskIDs))
	if len(taskIDs) == 0 {
		return result, nil
	}
	var orders []model.BillingOrder
	if err := r.db.Where("user_id = ? AND task_id IN ?", userID, taskIDs).Find(&orders).Error; err != nil {
		return nil, err
	}
	for _, order := range orders {
		if order.TaskID != "" {
			result[order.TaskID] = order
		}
	}
	return result, nil
}

type BillingAutoRefundCursor struct {
	CreatedAt time.Time
	ID        string
}

// AutoRefundableBillingOrders 只自动退回通用任务已失败或取消、且没有作品交付证据的订单。
// 无通用任务的订单可能属于电商等独立运行域，不能把缺少 tasks 行当作停止执行的证据。
func (r *Repository) AutoRefundableBillingOrders(limit int, before *BillingAutoRefundCursor) ([]BillingAutoRefundCursor, error) {
	var items []BillingAutoRefundCursor
	query := autoRefundableBillingQuery(r.db)
	if before != nil {
		query = query.Where("billing_orders.created_at < ? OR (billing_orders.created_at = ? AND billing_orders.id < ?)", before.CreatedAt, before.CreatedAt, before.ID)
	}
	// 扫描只读取定位字段；退款事务重新检查资格并读取完整订单。
	err := query.Select("billing_orders.id", "billing_orders.created_at").
		Order("billing_orders.created_at desc, billing_orders.id desc").Limit(limit).Find(&items).Error
	return items, err
}

func autoRefundableBillingQuery(db *gorm.DB) *gorm.DB {
	return db.Model(&model.BillingOrder{}).
		Joins("JOIN tasks ON tasks.id = billing_orders.task_id").
		Where("billing_orders.status IN ? OR (billing_orders.status = ? AND billing_orders.updated_at < ?)",
			[]model.BillingStatus{model.BillingStatusUncertain, model.BillingStatusReserved}, model.BillingStatusRunning, time.Now().Add(-40*time.Minute)).
		Where("tasks.status IN ?", []model.TaskStatus{model.TaskStatusFailed, model.TaskStatusCancelled}).
		Where("COALESCE(tasks.media_recovery_json, '') = '' AND COALESCE(tasks.execution_diagnostic_json, '') NOT LIKE ?", `%"code":"result_persistence_failed"%`)
}

func (r *Repository) AdminBillingOrders(status string, keyword string, limit int, offset int) ([]model.BillingOrder, int64, error) {
	var items []model.BillingOrder
	var total int64
	query := r.db.Model(&model.BillingOrder{})
	if status == "review" {
		query = query.Joins("LEFT JOIN tasks ON tasks.id = billing_orders.task_id").Where(
			"billing_orders.status = ? OR (billing_orders.status = ? AND billing_orders.updated_at < ?) OR (billing_orders.status = ? AND tasks.status IN ?)",
			model.BillingStatusUncertain, model.BillingStatusRunning, time.Now().Add(-40*time.Minute), model.BillingStatusReserved,
			[]model.TaskStatus{model.TaskStatusFailed, model.TaskStatusCancelled},
		)
	} else if status != "" && status != "all" {
		query = query.Where("billing_orders.status = ?", status)
	}
	if value := strings.TrimSpace(keyword); value != "" {
		pattern := "%" + strings.ToLower(value) + "%"
		query = query.Joins("LEFT JOIN users ON users.id = billing_orders.user_id").Where(
			"lower(billing_orders.model) LIKE ? OR lower(billing_orders.scene) LIKE ? OR lower(billing_orders.provider_request_id) LIKE ? OR lower(users.username) LIKE ? OR lower(users.display_name) LIKE ?",
			pattern, pattern, pattern, pattern, pattern,
		)
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := query.Select("billing_orders.*").Order("billing_orders.created_at desc").Limit(limit).Offset(offset).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// BillingOrderHasTerminalFailure 只读取该次订单的明确上游失败证据，不借用重试后的任务状态。
func (r *Repository) BillingOrderHasTerminalFailure(orderID string) (bool, error) {
	var count int64
	err := r.db.Model(&model.ApiCallLog{}).
		Where("billing_order_id = ? AND billable = ? AND request_kind = ? AND status = ? AND error_code IN ?", orderID, true, "create", model.ApiCallStatusFailed, []string{"task_failed", "task_cancelled"}).
		Count(&count).Error
	return count > 0, err
}

func (r *Repository) BillingOrderHasSuccessfulBillableCall(orderID string) (bool, error) {
	var count int64
	err := r.db.Model(&model.ApiCallLog{}).
		Where("billing_order_id = ? AND billable = ? AND status = ?", orderID, true, model.ApiCallStatusSucceeded).
		Count(&count).Error
	return count > 0, err
}

func (r *Repository) TaskHasSuccessfulBillableCall(taskID string) (bool, error) {
	var count int64
	err := r.db.Model(&model.ApiCallLog{}).
		Where("task_id = ? AND billable = ? AND status = ?", taskID, true, model.ApiCallStatusSucceeded).
		Count(&count).Error
	return count > 0, err
}

type BillingUsage struct {
	videoTokenKind string
	InputTokens    int64
	OutputTokens   int64
	CachedTokens   int64
	// CacheWriteTokens 已计入 InputTokens。
	CacheWriteTokens int64
}

func (r *Repository) BillingUsage(orderID string) (*BillingUsage, error) {
	order, err := r.BillingOrder(orderID)
	if err != nil {
		return nil, err
	}
	if order.Capability == "video" {
		return videoBillingUsage(r.db, *order, order.ProviderRequestID)
	}
	return billingUsage(r.db, orderID)
}

func billingUsage(db *gorm.DB, orderID string) (*BillingUsage, error) {
	return latestBillingUsage(db, orderID, false)
}

func latestBillingUsage(db *gorm.DB, orderID string, video bool) (*BillingUsage, error) {
	// 人工核对、退款恢复可能不再轮询。跳过旧日志中 HTTP 成功但任务尚未成功的临时用量。
	rows, err := db.Model(&model.ApiCallLog{}).
		Select("capability", "user_id", "task_id", "channel_id", "provider_request_id", "request_kind", "provider_status", "video_token_kind", "input_tokens", "output_tokens", "cached_tokens", "cache_write_tokens").
		Where("billing_order_id = ? AND status = ? AND usage_available = ?", orderID, model.ApiCallStatusSucceeded, true).
		Order("created_at desc, id").Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var best *model.ApiCallLog
	for rows.Next() {
		var log model.ApiCallLog
		if err := db.ScanRows(rows, &log); err != nil {
			return nil, err
		}
		// 拆价前的轮询日志可能只保存成功标记与输出合计。带分项类型的异步回执必须确认终态。
		typedAsync := log.VideoTokenKind != "" && (log.RequestKind == "create" || log.RequestKind == "poll")
		requireStatus := log.RequestKind == "cancel-query" || typedAsync || strings.TrimSpace(log.ProviderStatus) != ""
		if !video && log.Capability != "video" {
			if best == nil {
				best = &log
			}
			break
		}
		if slices.Contains(model.VideoNonGenerationKinds(), log.RequestKind) ||
			(requireStatus && protocol.NormalizeStatus(log.ProviderStatus) != protocol.StatusSucceeded) {
			continue
		}
		// 补录、恢复时多条成功回执可能没有合并。同一上游任务优先选精确分项，同精度保留最新值。
		if best == nil || (log.UserID == best.UserID && log.ProviderRequestID == best.ProviderRequestID && log.ChannelID == best.ChannelID &&
			log.TaskID == best.TaskID && model.VideoTokenPriority(log.VideoTokenKind) > model.VideoTokenPriority(best.VideoTokenKind)) {
			best = &log
		}
		if best.VideoTokenKind == model.VideoTokensDetail || best.ProviderRequestID == "" {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if best != nil {
		return &BillingUsage{videoTokenKind: best.VideoTokenKind, InputTokens: best.InputTokens, OutputTokens: best.OutputTokens, CachedTokens: best.CachedTokens, CacheWriteTokens: best.CacheWriteTokens}, nil
	}
	return nil, ErrBillingUsageUnavailable
}

const (
	billingUsageSourceProvider       = "provider"
	billingUsageSourceVideoFormula   = "video_formula"
	billingUsageSourceVideoAllocated = "video_allocated"
	billingUsageSourceVideoOutput    = "video_output"
)

// 合计用量按下单时参考视频占比分配。先算输入后取差，避免重复计量和大整数乘法溢出。
func splitVideoUsage(total, input, formula int64) (*BillingUsage, error) {
	if total <= 0 || input < 0 || input >= formula {
		return nil, ErrBillingUsageUnavailable
	}
	n := new(big.Int).Mul(big.NewInt(total), big.NewInt(input))
	in := n.Quo(n, big.NewInt(formula)).Int64()
	return &BillingUsage{InputTokens: in, OutputTokens: total - in}, nil
}

func providerUsageAvailable(source string) bool {
	return source == billingUsageSourceProvider || source == billingUsageSourceVideoAllocated || source == billingUsageSourceVideoOutput
}

type tokenSettlement struct {
	usage      *BillingUsage
	source     string
	cost       *BillingUsage
	costSource string
}

func (s tokenSettlement) videoLedgerNote() string {
	switch s.source {
	case billingUsageSourceVideoAllocated:
		return "上游视频 Token 总量按输入输出公式占比分摊"
	case billingUsageSourceVideoOutput:
		return "上游仅返回视频输出 Token，参考输入按公式估算"
	case billingUsageSourceVideoFormula:
		return "按提交时的视频 Token 公式快照结算"
	default:
		return ""
	}
}

func (s tokenSettlement) apply(updates map[string]any, rule int) {
	if s.usage != nil {
		updates["input_tokens"] = s.usage.InputTokens
		updates["output_tokens"] = s.usage.OutputTokens
		updates["cached_tokens"] = s.usage.CachedTokens
		updates["cache_write_tokens"] = s.usage.CacheWriteTokens
		updates["usage_available"] = providerUsageAvailable(s.source)
		updates["usage_source"] = s.source
		updates["token_price_rule"] = rule
	}
	if s.cost != nil {
		updates["cost_video_input_tokens"] = s.cost.InputTokens
		updates["cost_video_output_tokens"] = s.cost.OutputTokens
		updates["cost_video_usage_source"] = s.costSource
	}
}

func billedVideoOwner(order model.BillingOrder) string {
	if order.TeamID != "" {
		return model.TeamContentKey(order.TeamID)
	}
	return order.UserID
}

func billedVideoTask(db *gorm.DB, order model.BillingOrder) *gorm.DB {
	return db.Where("id = ? AND user_id = ? AND billing_order_id = ?", order.TaskID, billedVideoOwner(order), order.ID)
}

// 旧渠道订单记录了参考数量，旧统一价订单则要从原任务区分参考输入、普通生成和视频处理。
func legacyVideoHasReferences(db *gorm.DB, order model.BillingOrder) (bool, error) {
	if order.ReferenceVideoBilled || order.ReferenceVideoCount > 0 {
		return true, nil
	}
	if order.PriceTierID != "" || order.TaskID == "" {
		return false, nil
	}
	var task model.Task
	err := billedVideoTask(db, order).Select("input_json").First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var input struct {
		ReferenceVideos []json.RawMessage `json:"referenceVideos"`
		Metadata        struct {
			VideoProcessing bool `json:"videoProcessing"`
		} `json:"metadata"`
	}
	return json.Unmarshal([]byte(task.InputJSON), &input) == nil && !input.Metadata.VideoProcessing && len(input.ReferenceVideos) > 0, nil
}

func videoBillingUsage(db *gorm.DB, order model.BillingOrder, providerRequestID string) (*BillingUsage, error) {
	if providerRequestID == "" {
		providerRequestID = order.ProviderRequestID
	}
	// 取消确认、素材上传和下载都可能共用订单 ID。取消后的终态查询仍是有效回执。
	query := videoReceiptScope(db, billedVideoOwner(order), order.ChannelID, providerRequestID).
		Where("COALESCE(request_kind, '') NOT IN ?", model.VideoNonGenerationKinds())
	if order.TaskID != "" {
		query = query.Where("task_id = ? OR COALESCE(task_id, '') = ''", order.TaskID)
	}
	if order.RecoveredVideoRequestID != "" || (order.ProviderRequestID != "" && order.ProviderRequestID != providerRequestID) {
		// 人工更正了上游任务 ID，不允许复用原任务或缺少标识的历史用量。
		query = query.Where("provider_request_id = ?", providerRequestID)
	} else if providerRequestID != "" {
		// 补填 ID 时，即使对应的回执没有用量，也不能回退到无 ID 的旧回执。
		exact := query.Session(&gorm.Session{}).Model(&model.ApiCallLog{}).Select("1").
			Where("billing_order_id = ? AND provider_request_id = ?", order.ID, providerRequestID)
		query = query.Where("provider_request_id = ? OR NOT EXISTS (?)", providerRequestID, exact)
	}
	return latestBillingUsage(query, order.ID, true)
}

func tokenSettlementUsage(db *gorm.DB, order model.BillingOrder, providerRequestID string) (tokenSettlement, error) {
	// 只读一次回执，分别保存用户和供应商用量。按次、按秒销售也可能需要 Token 成本。
	sale := order.BillingMode == "token" && !zeroPricedTokenOrder(order)
	cost := order.Capability == "video" && order.CostPricing.Configured && order.CostBillingMode == "token"
	if !sale && !cost {
		return tokenSettlement{}, nil
	}
	if order.Capability != "video" {
		usage, err := billingUsage(db, order.ID)
		return tokenSettlement{usage: usage, source: billingUsageSourceProvider}, err
	}
	// 关闭参考收费仍沿用纯输出公式。供应商成本独立使用同一条上游用量记录。
	outputFormulaOnly := order.ReferenceVideoCount > 0 && !order.ReferenceVideoBilled && order.VideoFormulaTokens > 0
	var raw *BillingUsage
	var err error
	if (sale && !outputFormulaOnly) || cost {
		raw, err = videoBillingUsage(db, order, providerRequestID)
		if err != nil && !errors.Is(err, ErrBillingUsageUnavailable) {
			return tokenSettlement{}, err
		}
	}
	// 售价与成本快照可能采用不同计费方式，合并旧单用量时不能改变另一侧的分项回执。
	saleRaw, costRaw := raw, raw
	combinedSale := sale && !outputFormulaOnly && order.VideoInputFormulaTokens == 0 && order.VideoFormulaTokens > 0
	combinedCost := cost && order.CostVideoInputFormulaTokens == 0 && order.CostVideoFormulaTokens > 0
	if (combinedSale || combinedCost) && raw != nil && raw.videoTokenKind == model.VideoTokensDetail && raw.InputTokens != 0 {
		hasReferences, err := legacyVideoHasReferences(db, order)
		if err != nil {
			return tokenSettlement{}, err
		}
		if hasReferences {
			if raw.InputTokens < 0 || raw.OutputTokens < 0 || raw.InputTokens > math.MaxInt64-raw.OutputTokens {
				return tokenSettlement{}, kernel.ErrTokenBillingOverflow
			}
			combined := &BillingUsage{OutputTokens: raw.InputTokens + raw.OutputTokens, videoTokenKind: model.VideoTokensDetail}
			if combinedSale {
				saleRaw = combined
			}
			if combinedCost {
				costRaw = combined
			}
		}
	}
	var result tokenSettlement
	if sale && outputFormulaOnly {
		result.usage, result.source = &BillingUsage{OutputTokens: order.VideoFormulaTokens}, billingUsageSourceVideoFormula
	} else if sale {
		result.usage, result.source, err = videoSettlementUsage(saleRaw, order.VideoInputFormulaTokens, order.VideoFormulaTokens)
		if err != nil {
			return tokenSettlement{}, err
		}
	}
	if cost && (raw != nil || order.CostVideoFormulaTokens > 0) {
		result.cost, result.costSource, err = videoSettlementUsage(costRaw, order.CostVideoInputFormulaTokens, order.CostVideoFormulaTokens)
		if err != nil {
			return tokenSettlement{}, err
		}
	}
	return result, nil
}

func videoSettlementUsage(raw *BillingUsage, input, formula int64) (*BillingUsage, string, error) {
	if raw != nil && raw.InputTokens >= 0 && raw.OutputTokens >= 0 && raw.CachedTokens >= 0 {
		if raw.videoTokenKind == model.VideoTokensDetail && (input > 0 || raw.InputTokens == 0) {
			return &BillingUsage{InputTokens: raw.InputTokens, OutputTokens: raw.OutputTokens, videoTokenKind: model.VideoTokensDetail}, billingUsageSourceProvider, nil
		}
		if raw.OutputTokens > 0 {
			switch {
			case input == 0:
				return &BillingUsage{OutputTokens: raw.OutputTokens}, billingUsageSourceProvider, nil
			case raw.videoTokenKind == model.VideoTokensTotal:
				split, err := splitVideoUsage(raw.OutputTokens, input, formula)
				return split, billingUsageSourceVideoAllocated, err
			case raw.videoTokenKind == model.VideoTokensOutput:
				return &BillingUsage{InputTokens: input, OutputTokens: raw.OutputTokens}, billingUsageSourceVideoOutput, nil
			}
		}
	}
	// 预授权 Quantity 含余量，缺失用量时只用提交时的公式快照。
	split, err := splitVideoUsage(formula, input, formula)
	return split, billingUsageSourceVideoFormula, err
}

func (r *Repository) RecordBillingResolution(id string, actorUserID string, note string) error {
	return r.db.Model(&model.BillingOrder{}).Where("id = ?", id).Updates(map[string]any{
		"resolved_by": actorUserID, "resolution_note": note, "updated_at": time.Now(),
	}).Error
}

func (r *Repository) UpdateBillingProviderRequestID(id string, providerRequestID string) error {
	if id == "" || providerRequestID == "" {
		return nil
	}
	return r.db.Model(&model.BillingOrder{}).Where("id = ?", id).Updates(map[string]any{
		"provider_request_id": providerRequestID, "updated_at": time.Now(),
	}).Error
}

func (r *Repository) MarkBillingRunning(id string) error {
	if id == "" {
		return nil
	}
	var order model.BillingOrder
	if err := r.db.Select("id", "status").First(&order, "id = ?", id).Error; err != nil {
		return err
	}
	if order.Status == model.BillingStatusRunning {
		return nil
	}
	now := time.Now()
	result := r.db.Model(&model.BillingOrder{}).
		Where("id = ? AND status = ?", id, model.BillingStatusReserved).
		Updates(map[string]any{"status": model.BillingStatusRunning, "started_at": &now, "updated_at": now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrBillingStateConflict
	}
	return nil
}

func (r *Repository) MarkBillingUncertain(id string, errorText string) error {
	// uncertain 保留冻结积分，直到人工核对；这里故意不自动结算或退款。
	return r.db.Model(&model.BillingOrder{}).
		Where("id = ? AND status IN ?", id, []model.BillingStatus{model.BillingStatusReserved, model.BillingStatusRunning}).
		Updates(map[string]any{"status": model.BillingStatusUncertain, "error": errorText, "updated_at": time.Now()}).Error
}

func (r *Repository) SettleBillingOrder(id string, providerRequestID string) error {
	return r.settleBillingOrder(id, providerRequestID, nil)
}

// Lock the task before its order, as in retry. Measurement happened outside
// the transaction, so recheck the delivery, payment and object identities.
func (r *Repository) SettleReviewedAudio(order *model.BillingOrder, task *model.Task, resource *model.Resource, durationMs int64, audit *model.AdminAuditEvent, note string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		lock := clause.Locking{Strength: "UPDATE"}
		var original model.Task
		if err := tx.Clauses(lock).Where("id = ? AND user_id = ? AND billing_order_id = ? AND status = ? AND type = ? AND route_run = ? AND result_json = ?",
			task.ID, task.UserID, order.ID, model.TaskStatusSucceeded, task.Type, task.RouteRun, task.ResultJSON).First(&original).Error; err != nil {
			return err
		}
		var currentOrder model.BillingOrder
		if err := tx.Clauses(lock).First(&currentOrder, "id = ?", order.ID).Error; err != nil {
			return err
		}
		if currentOrder.Status != order.Status || !currentOrder.UpdatedAt.Equal(order.UpdatedAt) || currentOrder.TaskID != task.ID || currentOrder.UserID != task.UserID ||
			currentOrder.BillingAccountID != order.BillingAccountID || currentOrder.TeamID != "" || currentOrder.MembershipID != "" || currentOrder.BillingMode != "per_second" || currentOrder.Capability != "audio" {
			return ErrBillingStateConflict
		}
		var current model.Resource
		if err := tx.Clauses(lock).First(&current, "id = ? AND user_id = ? AND status = ? AND kind = 'audio'", resource.ID, task.UserID, model.ResourceStatusReady).Error; err != nil {
			return err
		}
		if current.Provider != resource.Provider || current.ObjectKey != resource.ObjectKey || current.StorageSettingID != resource.StorageSettingID || current.Endpoint != resource.Endpoint ||
			current.Bucket != resource.Bucket || current.ETag != resource.ETag || current.Size != resource.Size || !current.UpdatedAt.Equal(resource.UpdatedAt) {
			return ErrBillingStateConflict
		}
		var payer model.CreditAccount
		if err := tx.Clauses(lock).First(&payer, "id = ? AND kind = ? AND user_id = ?", order.BillingAccountID, model.CreditAccountPersonal, task.UserID).Error; err != nil {
			return err
		}
		repo := New(tx)
		if err := repo.SettleBillingOrderWithAudioDuration(order.ID, order.ProviderRequestID, durationMs); err != nil {
			return err
		}
		if err := repo.RecordBillingResolution(order.ID, audit.ActorUserID, note); err != nil {
			return err
		}
		return repo.AppendAdminAudit(audit)
	})
}

func (r *Repository) SettleBillingOrderWithAudioDuration(id string, providerRequestID string, durationMs int64) error {
	return r.settleBillingOrder(id, providerRequestID, &durationMs)
}

func videoDurationPricing(order model.BillingOrder) (charge, cost bool) {
	if order.Capability != "video" || order.TaskID == "" {
		return false, false
	}
	// 拆价前的按秒订单已按同一单价保存输入和输出合计，单独回写输出秒数会抹掉参考成本。
	if order.BillingMode == "per_second" && order.ReferenceVideoBilled && order.VideoInputSeconds == 0 {
		return false, false
	}
	charge = order.BillingMode == "per_second" && order.VideoInputSeconds > 0
	cost = order.CostPricing.Configured && order.CostBillingMode == "per_second" && (order.ReferenceVideoCount > 0 || order.CostVideoInputSeconds > 0)
	return charge, cost
}

// 先保存回查凭据，再尝试扣款。余额不足或进程重启后，人工结算仍能读取确认的秒数。
func (r *Repository) RecordCancelledVideoOutput(task model.Task, ms int64) error {
	if task.ID == "" || task.UserID == "" || task.ProviderRequestID == "" || task.BillingOrderID == "" || ms <= 0 {
		return ErrBillingStateConflict
	}
	order, err := r.BillingOrder(task.BillingOrderID)
	if err != nil {
		return err
	}
	charge, cost := videoDurationPricing(*order)
	if (!charge && !cost) || order.Status == model.BillingStatusSettled {
		return nil
	}
	owner := order.UserID
	if order.TeamID != "" {
		owner = model.TeamContentKey(order.TeamID)
	}
	if owner != task.UserID || order.TaskID != task.ID {
		return ErrBillingStateConflict
	}
	current := r.db.Model(&model.Task{}).Select("id").
		Where("id = ? AND user_id = ? AND billing_order_id = ? AND provider_request_id = ?", task.ID, task.UserID, task.BillingOrderID, task.ProviderRequestID).
		Where("status = ? AND provider_cancel_status = ?", model.TaskStatusCancelled, model.ProviderCancelStatusRequested)
	result := r.db.Model(&model.BillingOrder{}).
		Where("id = ? AND task_id IN (?) AND capability = ?", task.BillingOrderID, current, "video").
		Where("(provider_request_id = '' OR provider_request_id IS NULL OR provider_request_id = ?)", task.ProviderRequestID).
		Where("status IN ? AND (cancel_video_output_ms = 0 OR cancel_video_output_ms = ?)", []model.BillingStatus{model.BillingStatusReserved, model.BillingStatusRunning, model.BillingStatusUncertain}, ms).
		Update("cancel_video_output_ms", ms)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrBillingStateConflict
	}
	return nil
}

// 按秒拆价的订单用实际时长结算售价和成本。其他售价保持原规则，只更新按秒成本。
func videoSettlementDuration(tx *gorm.DB, order model.BillingOrder, measuredMs *int64) (chargeMs *int64, costSeconds int64, err error) {
	if measuredMs != nil {
		if !order.NeedsVideoProcessingDuration() || *measuredMs <= 0 {
			return nil, 0, ErrBillingStateConflict
		}
		if order.BillingMode == "per_second" {
			return measuredMs, 0, nil
		}
		return nil, 1 + (*measuredMs-1)/1000, nil
	}
	chargeByDuration, costByDuration := videoDurationPricing(order)
	if !chargeByDuration && !costByDuration {
		return nil, 0, nil
	}
	var task model.Task
	if err := billedVideoTask(tx, order).Select("status", "result_json").First(&task).Error; err != nil {
		return nil, 0, err
	}
	// usage.duration 可能包含参考时长，不能作为输出时长。
	var result struct {
		Usage struct {
			Seconds float64 `json:"output_video_duration"`
		} `json:"usage"`
	}
	var ms int64
	switch task.Status {
	case model.TaskStatusCancelled:
		ms = order.CancelVideoOutputMs
	case model.TaskStatusSucceeded:
		if json.Unmarshal([]byte(task.ResultJSON), &result) == nil && result.Usage.Seconds > 0 && result.Usage.Seconds < float64(math.MaxInt64)/1000 {
			ms = int64(math.Ceil(result.Usage.Seconds * 1000))
		}
	}
	if ms <= 0 {
		return nil, 0, nil
	}
	if chargeByDuration {
		return &ms, 0, nil
	}
	return nil, 1 + (ms-1)/1000, nil
}

func measuredMediaCharge(order model.BillingOrder, durationMs int64) (amount, quantity, costQuantity int64, err error) {
	quantity = 1 + (durationMs-1)/1000
	costQuantity = order.CostQuantity
	if order.VideoInputSeconds > 0 {
		if quantity > math.MaxInt64-order.VideoInputSeconds {
			return 0, 0, 0, kernel.ErrTokenBillingOverflow
		}
		amount, err = kernel.VideoSecondsAmount(order.VideoInputSeconds, quantity, order.VideoInputUnitPriceMicrocredits, order.UnitPriceMicrocredits, order.MultiplierBasisPoints)
		quantity += order.VideoInputSeconds
	} else {
		// 早期订单的单价适用于全部秒数。
		if order.Capability == "video" && order.ReferenceVideoBilled {
			quantity += (order.ReferenceVideoMillis + 999) / 1000
		}
		amount, err = audioBillingAmount(order.UnitPriceMicrocredits, quantity, order.MultiplierBasisPoints)
	}
	if order.CostBillingMode == "per_second" {
		costQuantity = quantity - order.VideoInputSeconds
	}
	if err == nil && billingChargeLimitApplies(order) && amount > order.ChargeLimitMicrocredits {
		err = ErrBillingChargeLimit
		if order.Capability == "video" {
			err = errors.New("视频实际费用超过本次授权上限，需人工核对")
		}
	}
	return
}

func (r *Repository) settleBillingOrder(id string, providerRequestID string, durationMs *int64) error {
	var observedUsage *BillingUsage
	var observedUsageSource string
	var observedActual int64
	var observedUncappedActual int64
	observedActualAvailable := false
	err := r.db.Transaction(func(tx *gorm.DB) (settleErr error) {
		if err := lockTeamForBilling(tx, id); err != nil {
			return err
		}
		var order model.BillingOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "id = ?", id).Error; err != nil {
			return err
		}
		if order.Status == model.BillingStatusSettled {
			return nil
		}
		if order.Status == model.BillingStatusRefunded {
			return errors.New("billing order already refunded")
		}
		defer func() {
			if settleErr == nil {
				settleErr = reclaimDepartedBillingAccount(tx, order)
			}
		}()
		if order.CostBillingMode == imagebilling.Mode && order.CostPricing.Configured {
			if _, err := imagebilling.Amount(order.CostPricing.ImagePricing, order.ImageUsage, 10_000); err != nil {
				return err
			}
		}
		if order.BillingMode == imagebilling.Mode {
			return settleImageBillingOrder(tx, order, providerRequestID)
		}
		if order.BillingMode != "token" {
			if err := validateBillingChargeLimit(order, order.AmountMicrocredits); err != nil {
				return err
			}
		}
		var costSeconds int64
		if order.Capability == "video" {
			var err error
			durationMs, costSeconds, err = videoSettlementDuration(tx, order, durationMs)
			if err != nil {
				return err
			}
		}
		if order.RecoveredVideoRequestID != "" {
			providerRequestID = order.RecoveredVideoRequestID
		}
		tokens, err := tokenSettlementUsage(tx, order, providerRequestID)
		if err != nil {
			return err
		}
		if tokens.usage != nil {
			usage, usageSource := tokens.usage, tokens.source
			observedUsage = usage
			observedUsageSource = usageSource
			reserved := order.ReservedAmountMicrocredits
			if reserved <= 0 {
				reserved = order.AmountMicrocredits
			}
			actual, priceRule, err := tokenUsageAmount(order, usage)
			if err != nil {
				return err
			}
			uncappedActual := actual
			chargeCapped := billingChargeLimitApplies(order) && actual > order.ChargeLimitMicrocredits
			if chargeCapped {
				actual = order.ChargeLimitMicrocredits
			}
			observedActual = actual
			observedUncappedActual = uncappedActual
			observedActualAvailable = true
			settlement, err := settleOrderPools(tx, order, reserved, actual, true, "reserved credit balance is inconsistent", "reserved credit balance is inconsistent")
			if err != nil {
				return err
			}
			account := settlement.Account
			refund := settlement.TotalRefund
			supplement := settlement.TotalSupplemnt
			now := time.Now()
			updates := map[string]any{"status": model.BillingStatusSettled, "settled_at": &now, "updated_at": now,
				"actual_amount_microcredits": actual, "uncapped_amount_microcredits": uncappedActual, "refunded_amount_microcredits": refund,
				"image_actual_microcredits": settlement.Actual.Image, "video_actual_microcredits": settlement.Actual.Video}
			tokens.apply(updates, priceRule)
			if costSeconds > 0 {
				updates["cost_quantity"] = costSeconds
			}
			if providerRequestID != "" {
				updates["provider_request_id"] = providerRequestID
			}
			if err := updateBillingOrderState(tx, order, updates); err != nil {
				return err
			}
			consumeNote := ""
			if chargeCapped {
				consumeNote = "Token 实际用量超过授权报价，已按本轮硬上限结算"
			} else if supplement > 0 {
				consumeNote = "Token 实际用量超过预授权，已补扣差额"
			}
			if priceRule > 0 {
				ruleNote := fmt.Sprintf("按分时与上下文价格第 %d 条结算", priceRule)
				if consumeNote != "" {
					ruleNote += "；" + consumeNote
				}
				consumeNote = ruleNote
			}
			consumeNote = joinLedgerNotes(tokens.videoLedgerNote(), consumeNote)
			if err := tx.Create(&model.CreditLedgerEntry{ID: newRepositoryID(), UserID: order.UserID, AccountID: order.BillingAccountID, TeamID: order.TeamID, MembershipID: order.MembershipID, Type: model.CreditLedgerConsume,
				AmountMicrocredits: -actual, AvailableDeltaMicrocredits: -settlement.Supplement.General, ReservedDeltaMicrocredits: -settlement.OrderReserved.General,
				AvailableAfterMicrocredits: account.AvailableMicrocredits, ReservedAfterMicrocredits: account.ReservedMicrocredits,
				BillingOrderID: order.ID, Model: order.Model, ChannelID: order.ChannelID, Scene: order.Scene, Note: joinLedgerNotes(consumeNote, referenceVideoLedgerNote(order))}).Error; err != nil {
				return err
			}
			if refund > 0 {
				if err := tx.Create(&model.CreditLedgerEntry{ID: newRepositoryID(), UserID: order.UserID, AccountID: order.BillingAccountID, TeamID: order.TeamID, MembershipID: order.MembershipID, Type: model.CreditLedgerRefund,
					AmountMicrocredits: refund, AvailableDeltaMicrocredits: settlement.Refund.General,
					AvailableAfterMicrocredits: account.AvailableMicrocredits, ReservedAfterMicrocredits: account.ReservedMicrocredits,
					BillingOrderID: order.ID, Model: order.Model, ChannelID: order.ChannelID, Scene: order.Scene, Note: "Token 预授权差额退回"}).Error; err != nil {
					return err
				}
			}
			return nil
		}
		refund := int64(0)
		supplement := int64(0)
		// 音频始终按实测时长结算。视频有独立输出时长时按其重算，否则沿用下单预留。
		if order.BillingMode == "per_second" && (order.Capability == "audio" || (order.Capability == "video" && durationMs != nil)) {
			mediaLabel := "音频"
			if order.Capability == "video" {
				mediaLabel = "视频"
			}
			if durationMs == nil || *durationMs <= 0 {
				return errors.New(mediaLabel + "实际时长不可用，无法按秒结算")
			}
			actual, quantity, costQuantity, err := measuredMediaCharge(order, *durationMs)
			if err != nil {
				return err
			}
			reserved := order.ReservedAmountMicrocredits
			if reserved <= 0 {
				reserved = order.AmountMicrocredits
			}
			settlement, err := settleOrderPools(tx, order, reserved, actual, false, "reserved credit balance is inconsistent", "预留积分不足以完成"+mediaLabel+"实际结算")
			if err != nil {
				if order.Capability == "audio" && (errors.Is(err, errPoolSupplementInsufficient) || errors.Is(err, errPoolReservedInconsistent)) {
					return ErrInsufficientCredits
				}
				return err
			}
			account := settlement.Account
			refund = settlement.TotalRefund
			supplement = settlement.TotalSupplemnt
			now := time.Now()
			orderUpdates := map[string]any{"status": model.BillingStatusSettled, "quantity": quantity, "actual_amount_microcredits": actual, "uncapped_amount_microcredits": actual, "refunded_amount_microcredits": refund, "image_actual_microcredits": settlement.Actual.Image, "video_actual_microcredits": settlement.Actual.Video, "cost_quantity": costQuantity, "settled_at": &now, "updated_at": now}
			tokens.apply(orderUpdates, 0)
			if providerRequestID != "" {
				orderUpdates["provider_request_id"] = providerRequestID
			}
			if err := updateBillingOrderState(tx, order, orderUpdates); err != nil {
				return err
			}
			note := mediaLabel + "按实际输出时长结算"
			if supplement > 0 {
				note += "，已补扣差额"
			}
			note = joinLedgerNotes(note, referenceVideoLedgerNote(order))
			if err := tx.Create(&model.CreditLedgerEntry{ID: newRepositoryID(), UserID: order.UserID, AccountID: order.BillingAccountID, TeamID: order.TeamID, MembershipID: order.MembershipID, Type: model.CreditLedgerConsume,
				AmountMicrocredits: -actual, AvailableDeltaMicrocredits: -settlement.Supplement.General, ReservedDeltaMicrocredits: -settlement.OrderReserved.General,
				AvailableAfterMicrocredits: account.AvailableMicrocredits, ReservedAfterMicrocredits: account.ReservedMicrocredits,
				BillingOrderID: order.ID, Model: order.Model, ChannelID: order.ChannelID, Scene: order.Scene, Note: note}).Error; err != nil {
				return err
			}
			if refund > 0 {
				if err := tx.Create(&model.CreditLedgerEntry{ID: newRepositoryID(), UserID: order.UserID, AccountID: order.BillingAccountID, TeamID: order.TeamID, MembershipID: order.MembershipID, Type: model.CreditLedgerRefund,
					AmountMicrocredits: refund, AvailableDeltaMicrocredits: settlement.Refund.General,
					AvailableAfterMicrocredits: account.AvailableMicrocredits, ReservedAfterMicrocredits: account.ReservedMicrocredits,
					BillingOrderID: order.ID, Model: order.Model, ChannelID: order.ChannelID, Scene: order.Scene, Note: mediaLabel + "实际时长短于预授权，差额退回"}).Error; err != nil {
					return err
				}
			}
			return nil
		}
		settlement, err := settleOrderPools(tx, order, order.AmountMicrocredits, order.AmountMicrocredits, false, "reserved credit balance is inconsistent", "reserved credit balance is inconsistent")
		if err != nil {
			return err
		}
		account := settlement.Account
		now := time.Now()
		orderUpdates := map[string]any{"status": model.BillingStatusSettled, "actual_amount_microcredits": order.AmountMicrocredits, "uncapped_amount_microcredits": order.AmountMicrocredits, "image_actual_microcredits": settlement.Actual.Image, "video_actual_microcredits": settlement.Actual.Video, "settled_at": &now, "updated_at": now}
		tokens.apply(orderUpdates, 0)
		if costSeconds > 0 {
			orderUpdates["cost_quantity"] = costSeconds
		}
		if providerRequestID != "" {
			orderUpdates["provider_request_id"] = providerRequestID
		}
		if err := updateBillingOrderState(tx, order, orderUpdates); err != nil {
			return err
		}
		return tx.Create(&model.CreditLedgerEntry{
			ID:        newRepositoryID(),
			UserID:    order.UserID,
			AccountID: order.BillingAccountID, TeamID: order.TeamID, MembershipID: order.MembershipID,
			Type:                       model.CreditLedgerConsume,
			AmountMicrocredits:         -order.AmountMicrocredits,
			ReservedDeltaMicrocredits:  -settlement.OrderReserved.General,
			AvailableAfterMicrocredits: account.AvailableMicrocredits,
			ReservedAfterMicrocredits:  account.ReservedMicrocredits,
			BillingOrderID:             order.ID,
			Model:                      order.Model,
			ChannelID:                  order.ChannelID,
			Scene:                      order.Scene,
			Note:                       referenceVideoLedgerNote(order),
		}).Error
	})
	if err != nil && observedUsage != nil {
		// 即使账户状态异常导致回滚，也保留结算依据并标明来源，供用户和管理员核对。
		updates := map[string]any{
			"input_tokens": observedUsage.InputTokens, "output_tokens": observedUsage.OutputTokens,
			"cached_tokens": observedUsage.CachedTokens, "cache_write_tokens": observedUsage.CacheWriteTokens, "usage_available": providerUsageAvailable(observedUsageSource),
			"usage_source": observedUsageSource, "updated_at": time.Now(),
		}
		if observedActualAvailable {
			updates["actual_amount_microcredits"] = observedActual
			updates["uncapped_amount_microcredits"] = observedUncappedActual
		}
		if providerRequestID != "" {
			updates["provider_request_id"] = providerRequestID
		}
		usageErr := r.db.Model(&model.BillingOrder{}).
			Where("id = ? AND status NOT IN ?", id, []model.BillingStatus{model.BillingStatusSettled, model.BillingStatusRefunded}).
			Updates(updates).Error
		if usageErr != nil {
			return errors.Join(err, usageErr)
		}
	}
	return err
}

func audioBillingAmount(unitPrice int64, quantity int64, multiplierBPS int64) (int64, error) {
	if unitPrice < 0 || quantity <= 0 || multiplierBPS <= 0 {
		return 0, errors.New("积分计费参数无效")
	}
	const maxInt64 = int64(^uint64(0) >> 1)
	if unitPrice > maxInt64/quantity || unitPrice*quantity > (maxInt64-9_999)/multiplierBPS {
		return 0, errors.New("积分计费金额溢出")
	}
	amount := (unitPrice*quantity*multiplierBPS + 9_999) / 10_000
	if amount < 0 {
		return 0, fmt.Errorf("积分计费金额无效：%d", amount)
	}
	return amount, nil
}

// RestoreRefundedBillingOrder compensates a billing order that was refunded
// before an operator confirmed the upstream task had actually succeeded.
//
// The original reservation has already been returned to available credits, so
// this transition charges the final amount directly from available credits.
// The conditional refunded -> settled update keeps concurrent/repeated manual
// recovery requests idempotent.
func (r *Repository) RestoreRefundedBillingOrder(id string, providerRequestID string) error {
	return r.restoreRefundedBillingOrder(id, providerRequestID, nil, 0)
}

// 仅在已确认补扣的恢复路径调用。实测发生在事务外，补扣前核对原任务与交付结果。
func (r *Repository) RestoreRefundedVideoProcessingOrder(task model.Task, providerRequestID string, durationMs int64) error {
	if task.ID == "" || task.BillingOrderID == "" || task.UserID == "" || task.Status != model.TaskStatusSucceeded || durationMs <= 0 {
		return ErrBillingStateConflict
	}
	return r.restoreRefundedBillingOrder(task.BillingOrderID, providerRequestID, &task, durationMs)
}

func (r *Repository) restoreRefundedBillingOrder(id string, providerRequestID string, processing *model.Task, processingMs int64) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockSQLiteBillingWrite(tx); err != nil {
			return err
		}
		if processing != nil {
			var current model.Task
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ? AND user_id = ? AND billing_order_id = ? AND status = ? AND result_json = ?", processing.ID, processing.UserID, id, model.TaskStatusSucceeded, processing.ResultJSON).First(&current).Error; err != nil {
				return err
			}
		}
		var order model.BillingOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "id = ?", id).Error; err != nil {
			return err
		}
		if order.Status == model.BillingStatusSettled {
			return nil
		}
		if order.Status != model.BillingStatusRefunded {
			return ErrBillingStateConflict
		}
		if order.TeamID != "" {
			return errors.New("团队订单已退款，恢复作品不能自动重新扣款，请人工核对")
		}
		if order.BillingMode != "token" {
			if err := validateBillingChargeLimit(order, order.AmountMicrocredits); err != nil {
				return err
			}
		}

		actual := order.AmountMicrocredits
		var measured *int64
		if processing != nil {
			if order.TaskID != processing.ID || order.UserID != processing.UserID || order.VideoInputSeconds != 0 {
				return ErrBillingStateConflict
			}
			measured = &processingMs
		}
		durationMs, costSeconds, err := videoSettlementDuration(tx, order, measured)
		if err != nil {
			return err
		}
		var quantity, costQuantity int64
		if durationMs != nil {
			actual, quantity, costQuantity, err = measuredMediaCharge(order, *durationMs)
			if err != nil {
				return err
			}
		}
		if order.RecoveredVideoRequestID != "" {
			providerRequestID = order.RecoveredVideoRequestID
		}
		tokens, err := tokenSettlementUsage(tx, order, providerRequestID)
		if err != nil {
			return err
		}
		if order.BillingMode == imagebilling.Mode {
			var err error
			actual, err = imagebilling.Amount(order.ImagePricing, order.ImageUsage, order.MultiplierBasisPoints)
			if err != nil {
				return err
			}
			if actual > order.AmountMicrocredits || billingChargeLimitApplies(order) && actual > order.ChargeLimitMicrocredits {
				return errors.New("图片实际费用超过原授权上限，需人工核对")
			}
		}
		priceRule := 0
		if order.BillingMode == "token" {
			if tokens.usage == nil {
				actual = 0
			} else {
				actual, priceRule, err = tokenUsageAmount(order, tokens.usage)
				if err != nil {
					return err
				}
			}
		}
		uncappedActual := actual
		chargeCapped := billingChargeLimitApplies(order) && actual > order.ChargeLimitMicrocredits
		if chargeCapped {
			actual = order.ChargeLimitMicrocredits
		}
		if actual < 0 {
			return errors.New("invalid restored billing amount")
		}

		account, taken, err := chargeRestoredOrderPools(tx, order, actual)
		if err != nil {
			return err
		}
		now := time.Now()
		orderUpdates := map[string]any{
			"status":                       model.BillingStatusSettled,
			"actual_amount_microcredits":   actual,
			"uncapped_amount_microcredits": uncappedActual,
			"refunded_amount_microcredits": max(order.AmountMicrocredits-actual, int64(0)),
			"image_actual_microcredits":    taken.Image,
			"video_actual_microcredits":    taken.Video,
			"refunded_at":                  nil,
			"settled_at":                   &now,
			"error":                        "",
			"updated_at":                   now,
		}
		if providerRequestID != "" {
			orderUpdates["provider_request_id"] = providerRequestID
		}
		if durationMs != nil {
			orderUpdates["quantity"] = quantity
			orderUpdates["cost_quantity"] = costQuantity
		} else if costSeconds > 0 {
			orderUpdates["cost_quantity"] = costSeconds
		}
		tokens.apply(orderUpdates, priceRule)
		orderUpdate := tx.Model(&model.BillingOrder{}).
			Where("id = ? AND status = ?", order.ID, model.BillingStatusRefunded).
			Updates(orderUpdates)
		if orderUpdate.Error != nil {
			return orderUpdate.Error
		}
		if orderUpdate.RowsAffected != 1 {
			return ErrBillingStateConflict
		}

		consumeNote := joinLedgerNotes("人工查询确认上游成功，退款订单重新扣费", tokens.videoLedgerNote())
		if chargeCapped {
			consumeNote += "；已按本轮 Agent 硬上限结算"
		}
		return tx.Create(&model.CreditLedgerEntry{
			ID:                         newRepositoryID(),
			UserID:                     order.UserID,
			Type:                       model.CreditLedgerConsume,
			AmountMicrocredits:         -actual,
			AvailableDeltaMicrocredits: -taken.General,
			AvailableAfterMicrocredits: account.AvailableMicrocredits,
			ReservedAfterMicrocredits:  account.ReservedMicrocredits,
			BillingOrderID:             order.ID,
			Model:                      order.Model,
			ChannelID:                  order.ChannelID,
			Scene:                      order.Scene,
			Note:                       consumeNote,
		}).Error
	})
}

func zeroPricedTokenOrder(order model.BillingOrder) bool {
	// 免单视频仍需按实际用量核算上游成本。
	if (order.VideoInputFormulaTokens > 0 || order.CostVideoInputFormulaTokens > 0) && order.CostPricing.Configured {
		return false
	}
	if order.BillingMode != "token" ||
		order.InputTokenPriceMicrocredits != 0 ||
		order.OutputTokenPriceMicrocredits != 0 ||
		order.CachedTokenPriceMicrocredits != 0 ||
		order.CacheWriteTokenPriceMicrocredits != 0 {
		return false
	}
	// 基础价为 0 但分时规则有价时仍需读取 usage 结算；快照损坏交给结算路径报错。
	rules, err := order.BillingTokenPriceRules()
	if err != nil {
		return false
	}
	for _, rule := range rules {
		if rule.Input != 0 || rule.Output != 0 || rule.Cached != 0 || rule.CacheWrite != 0 {
			return false
		}
	}
	return true
}

func (r *Repository) RefundBillingOrder(id string, errorText string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockTeamForBilling(tx, id); err != nil {
			return err
		}
		var order model.BillingOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "id = ?", id).Error; err != nil {
			return err
		}
		return refundBillingOrder(tx, order, errorText)
	})
}

// AutoRefundBillingOrder 重新检查候选，避免扫描后任务重试或作品落库仍被自动退款。
// 锁顺序与任务写路径保持一致：任务、订单、账户。退款及处理记录一起提交。
func (r *Repository) AutoRefundBillingOrder(id string, note string) (bool, error) {
	refunded := false
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var candidate model.BillingOrder
		if err := tx.Select("id", "task_id").First(&candidate, "id = ?", id).Error; err != nil {
			return err
		}
		if candidate.TaskID != "" {
			var task model.Task
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&task, "id = ?", candidate.TaskID).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		var order model.BillingOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "id = ?", id).Error; err != nil {
			return err
		}
		var count int64
		if err := autoRefundableBillingQuery(tx).Where("billing_orders.id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return nil
		}
		if err := refundBillingOrder(tx, order, note); err != nil {
			return err
		}
		if err := New(tx).RecordBillingResolution(id, "", note); err != nil {
			return err
		}
		refunded = true
		return nil
	})
	return refunded && err == nil, err
}

// updateBillingOrderState 是账务事务的最后一道状态栅栏；冲突必须回滚账户和流水。
func updateBillingOrderState(tx *gorm.DB, order model.BillingOrder, updates map[string]any) error {
	result := tx.Model(&model.BillingOrder{}).Where("id = ? AND status = ?", order.ID, order.Status).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrBillingStateConflict
	}
	return nil
}

func refundBillingOrder(tx *gorm.DB, order model.BillingOrder, errorText string) error {
	if order.Status == model.BillingStatusRefunded {
		return nil
	}
	if order.Status == model.BillingStatusSettled {
		return errors.New("settled billing order requires a manual refund")
	}
	account, released, err := refundReservedOrderPools(tx, order)
	if err != nil {
		return err
	}
	now := time.Now()
	refundTotal := released.total()
	updates := map[string]any{"status": model.BillingStatusRefunded, "error": truncateRefundReason(errorText, 1000), "refunded_amount_microcredits": refundTotal, "refunded_at": &now, "updated_at": now}
	if err := updateBillingOrderState(tx, order, updates); err != nil {
		return err
	}
	if err := tx.Create(&model.CreditLedgerEntry{
		ID:        newRepositoryID(),
		UserID:    order.UserID,
		AccountID: order.BillingAccountID, TeamID: order.TeamID, MembershipID: order.MembershipID,
		Type:                       model.CreditLedgerRefund,
		AmountMicrocredits:         refundTotal,
		AvailableDeltaMicrocredits: released.General,
		ReservedDeltaMicrocredits:  -released.General,
		AvailableAfterMicrocredits: account.AvailableMicrocredits,
		ReservedAfterMicrocredits:  account.ReservedMicrocredits,
		BillingOrderID:             order.ID,
		Model:                      order.Model,
		ChannelID:                  order.ChannelID,
		Scene:                      order.Scene,
		Note:                       truncateRefundReason(errorText, 500),
	}).Error; err != nil {
		return err
	}
	return reclaimDepartedBillingAccount(tx, order)
}

func truncateRefundReason(reason string, limit int) string {
	if utf8.RuneCountInString(reason) <= limit {
		return reason
	}
	// The truncation suffix is part of the database column limit.
	return kernel.TruncateRunes(reason, limit-len("..."))
}

// tokenUsageAmount 返回实际费用与命中的分时规则序号（0 表示基础价）。上下文档位按 usage.InputTokens
// 判定，它包含缓存命中与缓存写入，与上游计费口径的“输入上下文”一致。
func tokenUsageAmount(order model.BillingOrder, usage *BillingUsage) (int64, int, error) {
	if usage == nil {
		return 0, 0, ErrBillingUsageUnavailable
	}
	if usage.InputTokens < 0 || usage.OutputTokens < 0 || usage.CachedTokens < 0 || usage.CacheWriteTokens < 0 {
		return 0, 0, errors.New("invalid token usage amount")
	}
	if order.Capability == "video" && usage.OutputTokens == 0 && usage.videoTokenKind != model.VideoTokensDetail {
		return 0, 0, ErrBillingUsageUnavailable
	}
	prices, rule, err := order.TokenPrices(usage.InputTokens)
	if err != nil {
		return 0, 0, err
	}
	terms := []kernel.TokenBillingTerm{
		{Tokens: usage.OutputTokens, PriceMicrocredits: prices.Output},
	}
	if order.Capability == "video" && order.VideoInputFormulaTokens > 0 {
		terms = append(terms, kernel.TokenBillingTerm{Tokens: usage.InputTokens, PriceMicrocredits: prices.Input})
	}
	// 视频订单不叠加文本输入或缓存用量。
	if order.Capability != "video" {
		input := max(usage.InputTokens-usage.CachedTokens-usage.CacheWriteTokens, 0)
		terms = append(terms,
			kernel.TokenBillingTerm{Tokens: input, PriceMicrocredits: prices.Input},
			kernel.TokenBillingTerm{Tokens: usage.CachedTokens, PriceMicrocredits: prices.Cached},
			kernel.TokenBillingTerm{Tokens: usage.CacheWriteTokens, PriceMicrocredits: prices.CacheWrite},
		)
	}
	amount, err := kernel.TokenBillingAmount(order.MultiplierBasisPoints, terms...)
	if err != nil {
		return 0, 0, errors.New("invalid token usage amount")
	}
	return amount, rule, nil
}
