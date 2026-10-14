package repository

import (
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	// ErrSubscriptionPlanNotFound 表示套餐不存在或已删除。
	ErrSubscriptionPlanNotFound = errors.New("subscription plan not found")
	// ErrSubscriptionSpecNotFound 表示套餐规格不存在。
	ErrSubscriptionSpecNotFound = errors.New("subscription plan spec not found")
	// ErrPlanMigrationRequired 表示套餐存在生效订阅，编辑/删除前必须先迁移。
	ErrPlanMigrationRequired = errors.New("plan migration required")
	// ErrSubscriptionPlanInUse 表示套餐仍被生效订阅引用，禁止删除。
	ErrSubscriptionPlanInUse = errors.New("subscription plan still in use")
	// ErrSubscriptionQuotaInsufficient 表示套餐周期额度不足以覆盖本次预留。
	ErrSubscriptionQuotaInsufficient = errors.New("subscription quota insufficient")
	// ErrRedeemPlanUnavailable 表示兑换码指向的套餐或规格已下架，兑换失败且不消耗兑换码。
	ErrRedeemPlanUnavailable = errors.New("redeem plan unavailable")
)

// PlanQuotaDirective 是任务计费预解析出的套餐资金路由决策：
// SubscriptionID 命中的生效订阅；计费事务内会重读该订阅、套餐并复核可用范围，决策仅用于快速短路。
type PlanQuotaDirective struct {
	SubscriptionID string
}

// GrantSubscriptionResult 描述一次订阅发放的落库结果。
type GrantSubscriptionResult struct {
	// Action：created（新建订阅）/ renewed（同套餐顺延）/ replaced（异套餐替换）。
	Action         string
	SubscriptionID string
	// DeferredUntil 是顺延后的新到期时间（仅 renewed 时有效）。
	DeferredUntil *time.Time
}

// SubscriptionGrantRequest 携带一次订阅发放的全部输入；有效期与锚点由调用方按业务规则决定。
type SubscriptionGrantRequest struct {
	PlanID       string
	SpecID       string
	Source       model.SubscriptionSource
	ValidityDays int
	// ExpireAtOverride 供迁移复用原到期时间；为 nil 时按 now + ValidityDays 计算。
	ExpireAtOverride *time.Time
	PaymentOrderID   string
	RedeemCodeID     string
	ActorUserID      string
	// PlanSnapshotJSON 固化开通时的套餐展示快照。
	PlanSnapshotJSON string
}

// CreateSubscriptionPlan 在同一事务内保存套餐与规格（新增）。
func (r *Repository) CreateSubscriptionPlan(plan *model.SubscriptionPlan, specs []model.SubscriptionPlanSpec) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(plan).Error; err != nil {
			return err
		}
		return replaceSubscriptionSpecs(tx, plan.ID, specs)
	})
}

// UpdateSubscriptionPlan 整体保存套餐与规格（替换式）。
func (r *Repository) UpdateSubscriptionPlan(plan *model.SubscriptionPlan, specs []model.SubscriptionPlanSpec) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		existing, err := lockedSubscriptionPlanTx(tx, plan.ID)
		if err != nil {
			return err
		}
		if err := validateSubscriptionPlanPendingPaymentsTx(tx, existing, plan, specs); err != nil {
			return err
		}
		result := tx.Model(&model.SubscriptionPlan{}).
			Where("id = ? AND deleted_at IS NULL", plan.ID).
			Updates(map[string]any{
				"name": plan.Name, "description": plan.Description, "status": plan.Status,
				"sort_order": plan.SortOrder, "tags_json": plan.TagsJSON, "quota_json": plan.QuotaJSON,
				"benefits_json": plan.BenefitsJSON, "allowed_scope_json": plan.AllowedScopeJSON,
				"updated_at": time.Now(),
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrSubscriptionPlanNotFound
		}
		// InheritsPlanID 允许显式清空，单独条件更新。
		if err := tx.Model(&model.SubscriptionPlan{}).Where("id = ?", plan.ID).
			Update("inherits_plan_id", plan.InheritsPlanID).Error; err != nil {
			return err
		}
		return replaceSubscriptionSpecs(tx, plan.ID, specs)
	})
}

func replaceSubscriptionSpecs(tx *gorm.DB, planID string, specs []model.SubscriptionPlanSpec) error {
	if err := tx.Where("plan_id = ?", planID).Delete(&model.SubscriptionPlanSpec{}).Error; err != nil {
		return err
	}
	for i := range specs {
		specs[i].PlanID = planID
	}
	if len(specs) == 0 {
		return nil
	}
	return tx.CreateInBatches(specs, 100).Error
}

func (r *Repository) SubscriptionPlanByID(id string) (*model.SubscriptionPlan, error) {
	var plan model.SubscriptionPlan
	if err := r.db.Where("id = ? AND deleted_at IS NULL", id).First(&plan).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSubscriptionPlanNotFound
		}
		return nil, err
	}
	return &plan, nil
}

// AdminSubscriptionPlans 管理端分页列表：默认不返回隐藏（2）套餐，按筛选可查。
func (r *Repository) AdminSubscriptionPlans(status int, keyword string, includeHidden bool, limit int, offset int) ([]model.SubscriptionPlan, int64, error) {
	var items []model.SubscriptionPlan
	var total int64
	query := r.db.Model(&model.SubscriptionPlan{}).Where("deleted_at IS NULL")
	if !includeHidden {
		query = query.Where("status <> ?", 2)
	}
	if status >= 0 {
		query = query.Where("status = ?", status)
	}
	if value := strings.TrimSpace(keyword); value != "" {
		pattern := "%" + strings.ToLower(value) + "%"
		query = query.Where("lower(name) LIKE ? OR lower(description) LIKE ?", pattern, pattern)
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := query.Order("sort_order asc, created_at asc").Limit(limit).Offset(offset).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// PublicSubscriptionPlans 公开列表：仅返回开启（0）套餐，排序升序。
func (r *Repository) PublicSubscriptionPlans() ([]model.SubscriptionPlan, error) {
	var items []model.SubscriptionPlan
	err := r.db.Where("deleted_at IS NULL AND status = ?", 0).
		Order("sort_order asc, created_at asc").Find(&items).Error
	return items, err
}

// SubscriptionPlansByIDs 批量读取套餐（保留内部引用）。
func (r *Repository) SubscriptionPlansByIDs(ids []string) (map[string]model.SubscriptionPlan, error) {
	result := make(map[string]model.SubscriptionPlan, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var items []model.SubscriptionPlan
	if err := r.db.Where("id IN ? AND deleted_at IS NULL", ids).Find(&items).Error; err != nil {
		return nil, err
	}
	for _, item := range items {
		result[item.ID] = item
	}
	return result, nil
}

func (r *Repository) SubscriptionSpecsByPlanIDs(planIDs []string) ([]model.SubscriptionPlanSpec, error) {
	if len(planIDs) == 0 {
		return nil, nil
	}
	var items []model.SubscriptionPlanSpec
	err := r.db.Where("plan_id IN ?", planIDs).Order("sort_order asc, created_at asc").Find(&items).Error
	return items, err
}

func (r *Repository) SubscriptionSpecByID(id string) (*model.SubscriptionPlanSpec, error) {
	var spec model.SubscriptionPlanSpec
	if err := r.db.Where("id = ?", id).First(&spec).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSubscriptionSpecNotFound
		}
		return nil, err
	}
	return &spec, nil
}

// SoftDeleteSubscriptionPlan 软删除套餐并清空其规格。
func (r *Repository) SoftDeleteSubscriptionPlan(id string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		existing, err := lockedSubscriptionPlanTx(tx, id)
		if err != nil {
			return err
		}
		if err := validateSubscriptionPlanPendingPaymentsTx(tx, existing, nil, nil); err != nil {
			return err
		}
		var active int64
		if err := tx.Model(&model.UserSubscription{}).
			Where("plan_id = ? AND status = ? AND expire_at > ?", id, model.SubscriptionStatusActive, time.Now()).
			Count(&active).Error; err != nil {
			return err
		}
		if active > 0 {
			return ErrSubscriptionPlanInUse
		}
		result := tx.Model(&model.SubscriptionPlan{}).
			Where("id = ? AND deleted_at IS NULL", id).
			Updates(map[string]any{"deleted_at": time.Now(), "updated_at": time.Now()})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrSubscriptionPlanNotFound
		}
		return tx.Where("plan_id = ?", id).Delete(&model.SubscriptionPlanSpec{}).Error
	})
}

// CountActiveSubscriptionsByPlanIDs 统计各套餐当前生效订阅数（status=active 且未到期）。
func (r *Repository) CountActiveSubscriptionsByPlanIDs(planIDs []string) (map[string]int64, error) {
	result := make(map[string]int64, len(planIDs))
	if len(planIDs) == 0 {
		return result, nil
	}
	type row struct {
		PlanID string
		Count  int64
	}
	var rows []row
	err := r.db.Model(&model.UserSubscription{}).
		Select("plan_id, count(*) as count").
		Where("plan_id IN ? AND status = ? AND expire_at > ?", planIDs, model.SubscriptionStatusActive, time.Now()).
		Group("plan_id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, item := range rows {
		result[item.PlanID] = item.Count
	}
	return result, nil
}

// ActiveUserSubscription 返回用户当前生效订阅；到期以实时比较判定。
func (r *Repository) ActiveUserSubscription(userID string) (*model.UserSubscription, error) {
	var sub model.UserSubscription
	err := r.db.Where("user_id = ? AND status = ? AND expire_at > ?", userID, model.SubscriptionStatusActive, time.Now()).
		Order("created_at desc").First(&sub).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sub, nil
}

// GrantUserSubscription 执行"单生效套餐"发放事务：同套餐顺延、异套餐替换、无订阅新建。
// 条件更新保证并发下每用户至多一条 active（兼容 SQLite）。
func (r *Repository) GrantUserSubscription(userID string, req SubscriptionGrantRequest) (*GrantSubscriptionResult, *model.UserSubscription, error) {
	var result *GrantSubscriptionResult
	var saved *model.UserSubscription
	err := r.db.Transaction(func(tx *gorm.DB) error {
		action, subscription, err := grantUserSubscriptionTx(tx, userID, req)
		if err != nil {
			return err
		}
		result = action
		saved = subscription
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return result, saved, nil
}

func grantUserSubscriptionTx(tx *gorm.DB, userID string, req SubscriptionGrantRequest) (*GrantSubscriptionResult, *model.UserSubscription, error) {
	now := time.Now()
	if tx.Dialector.Name() == "postgres" {
		account := model.CreditAccount{UserID: userID}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&account).Error; err != nil {
			return nil, nil, err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&account, "user_id = ?", userID).Error; err != nil {
			return nil, nil, err
		}
	}
	if err := tx.Model(&model.UserSubscription{}).
		Where("user_id = ? AND status = ? AND expire_at <= ?", userID, model.SubscriptionStatusActive, now).
		Update("status", model.SubscriptionStatusExpired).Error; err != nil {
		return nil, nil, err
	}
	var current model.UserSubscription
	currentQuery := tx.Where("user_id = ? AND status = ? AND expire_at > ?", userID, model.SubscriptionStatusActive, now).
		Order("created_at desc")
	if tx.Dialector.Name() == "postgres" {
		currentQuery = currentQuery.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := currentQuery.First(&current).Error
	hasCurrent := err == nil
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, err
	}
	if hasCurrent && current.PlanID == req.PlanID {
		// 同套餐顺延：续接原到期时间，保留原周期锚点 StartAt。
		deferred := current.ExpireAt.AddDate(0, 0, req.ValidityDays)
		updates := map[string]any{
			"expire_at": deferred, "updated_at": now, "spec_id": req.SpecID,
			"payment_order_id": req.PaymentOrderID, "redeem_code_id": req.RedeemCodeID,
			"actor_user_id": req.ActorUserID, "plan_snapshot_json": req.PlanSnapshotJSON,
		}
		if err := tx.Model(&model.UserSubscription{}).Where("id = ? AND status = ?", current.ID, model.SubscriptionStatusActive).
			Updates(updates).Error; err != nil {
			return nil, nil, err
		}
		if err := tx.First(&current, "id = ?", current.ID).Error; err != nil {
			return nil, nil, err
		}
		return &GrantSubscriptionResult{Action: "renewed", SubscriptionID: current.ID, DeferredUntil: &deferred}, &current, nil
	}
	if hasCurrent {
		// 异套餐替换：旧 active 置 replaced，其未用完周期额度作废（不自动补偿）。
		replaced := tx.Model(&model.UserSubscription{}).
			Where("user_id = ? AND status = ?", userID, model.SubscriptionStatusActive).
			Update("status", model.SubscriptionStatusReplaced)
		if replaced.Error != nil {
			return nil, nil, replaced.Error
		}
	}
	expireAt := now.AddDate(0, 0, req.ValidityDays)
	if req.ExpireAtOverride != nil {
		expireAt = *req.ExpireAtOverride
	}
	sub := model.UserSubscription{
		ID:               newRepositoryID(),
		UserID:           userID,
		PlanID:           req.PlanID,
		SpecID:           req.SpecID,
		Status:           model.SubscriptionStatusActive,
		Source:           req.Source,
		StartAt:          now,
		ExpireAt:         expireAt,
		PlanSnapshotJSON: req.PlanSnapshotJSON,
		PaymentOrderID:   req.PaymentOrderID,
		RedeemCodeID:     req.RedeemCodeID,
		ActorUserID:      req.ActorUserID,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := tx.Create(&sub).Error; err != nil {
		return nil, nil, err
	}
	action := "created"
	if hasCurrent {
		action = "replaced"
	}
	return &GrantSubscriptionResult{Action: action, SubscriptionID: sub.ID}, &sub, nil
}

// ReplaceUserSubscriptionForMigration 迁移专用：把指定用户的 active 订阅置为 migrated，
// 并创建保持原到期时间、锚点自迁移时刻起算的新订阅（targetPlanID 为空表示迁出为无套餐）。
func (r *Repository) ReplaceUserSubscriptionForMigration(userID string, fromSubscriptionID string, req SubscriptionGrantRequest) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		migrated := tx.Model(&model.UserSubscription{}).
			Where("id = ? AND user_id = ? AND status = ?", fromSubscriptionID, userID, model.SubscriptionStatusActive).
			Update("status", model.SubscriptionStatusMigrated)
		if migrated.Error != nil {
			return migrated.Error
		}
		if migrated.RowsAffected != 1 {
			return ErrBillingStateConflict
		}
		if req.PlanID == "" {
			return nil
		}
		_, _, err := grantUserSubscriptionTx(tx, userID, req)
		return err
	})
}

// EnsurePeriodGrants 惰性发放当前窗口额度（幂等，唯一键兜底）。
func (r *Repository) EnsurePeriodGrants(sub *model.UserSubscription, plan *model.SubscriptionPlan, now time.Time) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		return ensurePeriodGrantsTx(tx, sub, plan, now)
	})
}

func ensurePeriodGrantsTx(tx *gorm.DB, sub *model.UserSubscription, plan *model.SubscriptionPlan, now time.Time) error {
	if sub == nil || plan == nil {
		return nil
	}
	userID := sub.UserID
	for _, entry := range plan.QuotaConfig().EnabledPeriods() {
		periodKey, start, end, ok := sub.PeriodWindow(entry.Type, now)
		if !ok {
			continue
		}
		grant := model.SubscriptionQuotaGrant{
			ID:                  newRepositoryID(),
			SubscriptionID:      sub.ID,
			UserID:              userID,
			PeriodType:          entry.Type,
			PeriodKey:           periodKey,
			PeriodStartAt:       start,
			PeriodEndAt:         end,
			GrantedMicrocredits: entry.AmountMicrocredits,
			UsedMicrocredits:    0,
			CreatedAt:           now,
			UpdatedAt:           now,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "subscription_id"}, {Name: "period_type"}, {Name: "period_key"}},
			DoUpdates: clause.Assignments(map[string]any{"period_end_at": end, "updated_at": now}),
		}).Create(&grant).Error; err != nil {
			return err
		}
	}
	return nil
}

// CurrentSubscriptionGrants 返回订阅当前未过期窗口的额度行（需先 EnsurePeriodGrants）。
func (r *Repository) CurrentSubscriptionGrants(subscriptionID string, now time.Time) ([]model.SubscriptionQuotaGrant, error) {
	var grants []model.SubscriptionQuotaGrant
	err := r.db.Where("subscription_id = ? AND period_start_at <= ? AND period_end_at > ?", subscriptionID, now, now).
		Order("created_at asc").Find(&grants).Error
	return grants, err
}

// reserveSubscriptionQuota applies the same charge to every enabled period cap.
// The caller locks the subscription row, and the transaction rolls back all caps on failure.
func reserveSubscriptionQuota(tx *gorm.DB, sub *model.UserSubscription, plan *model.SubscriptionPlan, orderID string, amount int64, now time.Time) (int64, error) {
	if amount <= 0 {
		return 0, nil
	}
	if err := ensurePeriodGrantsTx(tx, sub, plan, now); err != nil {
		return 0, err
	}
	grants := make([]model.SubscriptionQuotaGrant, 0, 4)
	take := amount
	for _, entry := range plan.QuotaConfig().EnabledPeriods() {
		periodKey, _, _, ok := sub.PeriodWindow(entry.Type, now)
		if !ok {
			return 0, ErrBillingStateConflict
		}
		var grant model.SubscriptionQuotaGrant
		if err := tx.Where("subscription_id = ? AND period_type = ? AND period_key = ?", sub.ID, entry.Type, periodKey).First(&grant).Error; err != nil {
			return 0, err
		}
		grants = append(grants, grant)
		take = min(take, max(grant.GrantedMicrocredits-grant.UsedMicrocredits, int64(0)))
	}
	if len(grants) == 0 || take <= 0 {
		return 0, nil
	}
	for _, grant := range grants {
		updated := tx.Model(&model.SubscriptionQuotaGrant{}).
			Where("id = ? AND used_microcredits + ? <= granted_microcredits", grant.ID, take).
			Updates(map[string]any{"used_microcredits": gorm.Expr("used_microcredits + ?", take), "updated_at": now})
		if updated.Error != nil {
			return 0, updated.Error
		}
		if updated.RowsAffected != 1 {
			return 0, ErrBillingStateConflict
		}
		// 订单与额度行的分配唯一；结算追缴复用本函数时累加 applied，不新插行。
		// Postgres 的 DO UPDATE 里未限定表名的列引用会与 EXCLUDED 行冲突（42702），必须带表名。
		allocation := model.SubscriptionQuotaAllocation{
			BillingOrderID: orderID, GrantID: grant.ID,
			ReservedMicrocredits: take, AppliedMicrocredits: take,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "billing_order_id"}, {Name: "grant_id"}},
			DoUpdates: clause.Assignments(map[string]any{
				"applied_microcredits": gorm.Expr("subscription_quota_allocations.applied_microcredits + ?", take),
				"updated_at":           now,
			}),
		}).Create(&allocation).Error; err != nil {
			return 0, err
		}
	}
	return take, nil
}

// releaseSubscriptionQuota only reverses the windows occupied by this order.
func releaseSubscriptionQuota(tx *gorm.DB, orderID string, amount int64) error {
	if amount <= 0 {
		return nil
	}
	var allocations []model.SubscriptionQuotaAllocation
	if err := tx.Where("billing_order_id = ? AND applied_microcredits > 0", orderID).Find(&allocations).Error; err != nil {
		return err
	}
	if len(allocations) == 0 {
		return ErrBillingStateConflict
	}
	for _, allocation := range allocations {
		if allocation.AppliedMicrocredits < amount {
			return ErrBillingStateConflict
		}
		updated := tx.Model(&model.SubscriptionQuotaGrant{}).
			Where("id = ? AND used_microcredits >= ?", allocation.GrantID, amount).
			Updates(map[string]any{
				"used_microcredits": gorm.Expr("used_microcredits - ?", amount),
				"updated_at":        time.Now(),
			})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrBillingStateConflict
		}
		updated = tx.Model(&model.SubscriptionQuotaAllocation{}).
			Where("billing_order_id = ? AND grant_id = ? AND applied_microcredits >= ?", allocation.BillingOrderID, allocation.GrantID, amount).
			Updates(map[string]any{"applied_microcredits": gorm.Expr("applied_microcredits - ?", amount), "updated_at": time.Now()})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrBillingStateConflict
		}
	}
	return nil
}

// CountPlanPurchases 统计用户对某规格的成功购买次数（credited 订单）；
// since 为 nil 时统计全部（总限购）。
func (r *Repository) CountPlanPurchases(userID string, specID string, since *time.Time) (int64, error) {
	var count int64
	query := r.db.Model(&model.PaymentOrder{}).
		Where("user_id = ? AND plan_spec_id = ? AND order_kind = ? AND status = ?", userID, specID, model.PaymentOrderKindPlan, model.PaymentOrderCredited)
	if since != nil {
		query = query.Where("created_at >= ?", *since)
	}
	err := query.Count(&count).Error
	return count, err
}

// AllSubscriptionPlans 返回未删除的全部套餐（统计用）。
func (r *Repository) AllSubscriptionPlans() ([]model.SubscriptionPlan, error) {
	var items []model.SubscriptionPlan
	err := r.db.Where("deleted_at IS NULL").Order("sort_order asc, created_at asc").Find(&items).Error
	return items, err
}

// ActiveSubscriptionsByPlanID 分页返回套餐的生效订阅（实时过滤到期）。
func (r *Repository) ActiveSubscriptionsByPlanID(planID string, offset int, limit int) ([]model.UserSubscription, int64, error) {
	var items []model.UserSubscription
	var total int64
	query := r.db.Model(&model.UserSubscription{}).
		Where("plan_id = ? AND status = ? AND expire_at > ?", planID, model.SubscriptionStatusActive, time.Now())
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := query.Order("created_at asc").Limit(limit).Offset(offset).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// UserSubscriptionByID 按 ID 读取订阅。
func (r *Repository) UserSubscriptionByID(id string) (*model.UserSubscription, error) {
	var sub model.UserSubscription
	if err := r.db.Where("id = ?", id).First(&sub).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSubscriptionPlanNotFound
		}
		return nil, err
	}
	return &sub, nil
}

// CountSubscriptionsCreatedSince 统计时间之后创建的订阅数（来源可选；统计"本月新购"）。
func (r *Repository) CountSubscriptionsCreatedSince(since time.Time, source model.SubscriptionSource) (int64, error) {
	var count int64
	query := r.db.Model(&model.UserSubscription{}).Where("created_at >= ?", since)
	if source != "" {
		query = query.Where("source = ?", source)
	}
	err := query.Count(&count).Error
	return count, err
}

// GrantFreeSubscription 0 元规格开通：同一事务落一条 0 元 credited 支付订单（幂等键防重）并发放订阅。
// 幂等：幂等键命中已有订单时不重复发放，由调用方读取已有订阅返回。
func (r *Repository) GrantFreeSubscription(userID string, req SubscriptionGrantRequest, idempotencyKey string, productName string) (*GrantSubscriptionResult, *model.UserSubscription, error) {
	now := time.Now()
	order := model.PaymentOrder{
		ID: newRepositoryID(), UserID: userID, IdempotencyKey: idempotencyKey, MerchantOrderNo: newRepositoryID(),
		OrderKind: model.PaymentOrderKindPlan, PlanSpecID: req.SpecID, ProductID: req.PlanID, ProductName: productName,
		ProviderID: "free", AmountFen: 0, Currency: "CNY",
		Status: model.PaymentOrderCredited, ExpiresAt: now,
		CreatedAt: now, UpdatedAt: now,
	}
	var result *GrantSubscriptionResult
	var saved *model.UserSubscription
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := lockSubscriptionPurchaserTx(tx, userID); err != nil {
			return err
		}
		var existing model.PaymentOrder
		if err := tx.Where("user_id = ? AND idempotency_key = ?", userID, idempotencyKey).First(&existing).Error; err == nil {
			if existing.OrderKind != model.PaymentOrderKindPlan || existing.PlanSpecID != req.SpecID || existing.ProviderID != "free" || existing.Status != model.PaymentOrderCredited {
				return ErrPaymentOrderStateConflict
			}
			var sub model.UserSubscription
			if err := tx.Where("user_id = ? AND plan_id = ?", userID, req.PlanID).Order("created_at desc").First(&sub).Error; err != nil {
				return err
			}
			result = &GrantSubscriptionResult{Action: "created", SubscriptionID: sub.ID}
			saved = &sub
			return nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		plan, err := lockedSubscriptionPlanTx(tx, req.PlanID)
		if err != nil {
			return err
		}
		spec, err := purchasableSubscriptionSpecTx(tx, plan, req.SpecID)
		if err != nil {
			return err
		}
		if spec.PriceFen != 0 {
			return ErrPlanPurchaseSnapshotChanged
		}
		if err := enforceSubscriptionPurchaseLimitTx(tx, userID, spec, now); err != nil {
			return err
		}
		req.ValidityDays = spec.ValidityDays
		if req.ValidityDays <= 0 {
			req.ValidityDays = 30
		}
		req.PlanSnapshotJSON, err = plan.SnapshotJSON(spec)
		if err != nil {
			return err
		}
		created := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&order)
		if created.Error != nil {
			return created.Error
		}
		if created.RowsAffected == 0 {
			// 并发幂等：另一请求已用该幂等键开通，直接读回订阅。
			var existing model.PaymentOrder
			if err := tx.Where("user_id = ? AND idempotency_key = ?", userID, idempotencyKey).First(&existing).Error; err != nil {
				return err
			}
			if existing.OrderKind != model.PaymentOrderKindPlan || existing.PlanSpecID != req.SpecID || existing.ProviderID != "free" || existing.Status != model.PaymentOrderCredited {
				return ErrPaymentOrderStateConflict
			}
			var sub model.UserSubscription
			if err := tx.Where("user_id = ? AND plan_id = ?", userID, req.PlanID).Order("created_at desc").First(&sub).Error; err != nil {
				return err
			}
			result = &GrantSubscriptionResult{Action: "created", SubscriptionID: sub.ID}
			saved = &sub
			return nil
		}
		req.PaymentOrderID = order.ID
		action, subscription, err := grantUserSubscriptionTx(tx, userID, req)
		if err != nil {
			return err
		}
		result = action
		saved = subscription
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return result, saved, nil
}

func (r *Repository) latestSubscriptionForPayment(userID string, idempotencyKey string) (*model.UserSubscription, error) {
	var order model.PaymentOrder
	if err := r.db.Where("user_id = ? AND idempotency_key = ?", userID, idempotencyKey).First(&order).Error; err != nil {
		return nil, err
	}
	var sub model.UserSubscription
	err := r.db.Where("payment_order_id = ?", order.ID).Order("created_at desc").First(&sub).Error
	return &sub, err
}
