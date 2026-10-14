package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

// 套餐状态语义（方案 3.8）：0 开启 / 1 下架 / 2 隐藏。
const (
	SubscriptionStatusOpen   = 0
	SubscriptionStatusOff    = 1
	SubscriptionStatusHidden = 2
)

const (
	maxPlanTags              = 4
	maxPlanSpecs             = 20
	maxPurchaseLimitCount    = 9999
	maxPlanPriorityLevel     = 99
	maxSubscriptionPlansPage = 100
)

var hexColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// SubscriptionSpecRequest 是套餐规格的整体保存输入（替换式）。
type SubscriptionSpecRequest struct {
	ID                 string `json:"id,omitempty"`
	Name               string `json:"name"`
	PriceFen           int64  `json:"priceFen"`
	OriginalPriceFen   int64  `json:"originalPriceFen"`
	ValidityDays       int    `json:"validityDays"`
	Status             int    `json:"status"`
	PurchaseLimitType  string `json:"purchaseLimitType"`
	PurchaseLimitCount int    `json:"purchaseLimitCount"`
	SortOrder          int    `json:"sortOrder"`
}

// SubscriptionPlanRequest 是套餐的整体保存输入。
type SubscriptionPlanRequest struct {
	Name           string                    `json:"name"`
	Description    string                    `json:"description"`
	Status         int                       `json:"status"`
	SortOrder      int                       `json:"sortOrder"`
	Tags           []model.PlanTag           `json:"tags"`
	Quota          model.PlanQuotaConfig     `json:"quota"`
	Benefits       model.PlanBenefitsConfig  `json:"benefits"`
	AllowedScope   model.PlanAllowedScope    `json:"allowedScope"`
	InheritsPlanID string                    `json:"inheritsPlanId"`
	Specs          []SubscriptionSpecRequest `json:"specs"`
}

// PlanMigrationRequest 是编辑/删除触发迁移时的用户决策载荷。
type PlanMigrationRequest struct {
	// TargetPlanID：目标套餐 ID；空串或 "none" 表示迁移为无套餐。
	TargetPlanID     string `json:"targetPlanId"`
	CompensateUnused bool   `json:"compensateUnused"`
}

// PlanMigrationPayload 是 409 plan_migration_required 的展示数据。
type PlanMigrationPayload struct {
	ActiveSubscribers int64 `json:"activeSubscribers"`
}

// SubscriptionPlanStats 是管理端上栏统计。
type SubscriptionPlanStats struct {
	TotalPlans         int64 `json:"totalPlans"`
	ActivePlans        int64 `json:"activePlans"`
	ActiveSubscribers  int64 `json:"activeSubscribers"`
	MonthlyNewPurchase int64 `json:"monthlyNewPurchase"`
}

// SubscriptionSpecView 是规格的管理端/展示投影。
type SubscriptionSpecView struct {
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	PriceFen           int64     `json:"priceFen"`
	OriginalPriceFen   int64     `json:"originalPriceFen"`
	ValidityDays       int       `json:"validityDays"`
	Status             int       `json:"status"`
	PurchaseLimitType  string    `json:"purchaseLimitType"`
	PurchaseLimitCount int       `json:"purchaseLimitCount"`
	SortOrder          int       `json:"sortOrder"`
	CreatedAt          time.Time `json:"createdAt"`
}

// SubscriptionPlanView 是套餐的管理端投影（含解析后的 JSON 配置与统计）。
type SubscriptionPlanView struct {
	ID                string                   `json:"id"`
	Name              string                   `json:"name"`
	Description       string                   `json:"description"`
	Status            int                      `json:"status"`
	SortOrder         int                      `json:"sortOrder"`
	Tags              []model.PlanTag          `json:"tags"`
	Quota             model.PlanQuotaConfig    `json:"quota"`
	Benefits          model.PlanBenefitsConfig `json:"benefits"`
	AllowedScope      model.PlanAllowedScope   `json:"allowedScope"`
	InheritsPlanID    string                   `json:"inheritsPlanId,omitempty"`
	InheritsPlanName  string                   `json:"inheritsPlanName,omitempty"`
	Specs             []SubscriptionSpecView   `json:"specs"`
	ActiveSubscribers int64                    `json:"activeSubscribers"`
	CreatedAt         time.Time                `json:"createdAt"`
	UpdatedAt         time.Time                `json:"updatedAt"`
}

// AdminSubscriptionPlanPage 是管理端分页响应。
type AdminSubscriptionPlanPage struct {
	Plans    []SubscriptionPlanView `json:"plans"`
	Total    int64                  `json:"total"`
	Page     int                    `json:"page"`
	PageSize int                    `json:"pageSize"`
	Stats    SubscriptionPlanStats  `json:"stats"`
}

// AdminSubscriptionPlans 管理端套餐分页列表 + 统计。
// 默认不返回隐藏（2）套餐；status 参数为 0/1/2 时按状态精确筛选。
func (s *Service) AdminSubscriptionPlans(actor *model.User, status *int, keyword string, page int, pageSize int) (*AdminSubscriptionPlanPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > maxSubscriptionPlansPage {
		pageSize = 20
	}
	filterStatus := -1
	includeHidden := false
	if status != nil {
		filterStatus = *status
		if *status == SubscriptionStatusHidden {
			includeHidden = true
		}
	}
	plans, total, err := s.repo.AdminSubscriptionPlans(filterStatus, keyword, includeHidden, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, err
	}
	views, err := s.buildSubscriptionPlanViews(plans)
	if err != nil {
		return nil, err
	}
	stats, err := s.adminSubscriptionPlanStats()
	if err != nil {
		return nil, err
	}
	return &AdminSubscriptionPlanPage{Plans: views, Total: total, Page: page, PageSize: pageSize, Stats: *stats}, nil
}

func (s *Service) adminSubscriptionPlanStats() (*SubscriptionPlanStats, error) {
	var stats SubscriptionPlanStats
	all, err := s.repo.AllSubscriptionPlans()
	if err != nil {
		return nil, err
	}
	stats.TotalPlans = int64(len(all))
	planIDs := make([]string, 0, len(all))
	for _, plan := range all {
		if plan.Status == SubscriptionStatusOpen {
			stats.ActivePlans++
		}
		planIDs = append(planIDs, plan.ID)
	}
	counts, err := s.repo.CountActiveSubscriptionsByPlanIDs(planIDs)
	if err != nil {
		return nil, err
	}
	for _, count := range counts {
		stats.ActiveSubscribers += count
	}
	monthStart := time.Date(time.Now().Year(), time.Now().Month(), 1, 0, 0, 0, 0, time.Local)
	monthly, err := s.repo.CountSubscriptionsCreatedSince(monthStart, model.SubscriptionSourcePurchase)
	if err != nil {
		return nil, err
	}
	stats.MonthlyNewPurchase = monthly
	return &stats, nil
}

// AdminSubscriptionPlan 管理端套餐详情（含规格）。
func (s *Service) AdminSubscriptionPlan(actor *model.User, id string) (*SubscriptionPlanView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	plan, err := s.repo.SubscriptionPlanByID(id)
	if err != nil {
		return nil, err
	}
	views, err := s.buildSubscriptionPlanViews([]model.SubscriptionPlan{*plan})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

func (s *Service) buildSubscriptionPlanViews(plans []model.SubscriptionPlan) ([]SubscriptionPlanView, error) {
	planIDs := make([]string, 0, len(plans))
	for _, plan := range plans {
		planIDs = append(planIDs, plan.ID)
	}
	specs, err := s.repo.SubscriptionSpecsByPlanIDs(planIDs)
	if err != nil {
		return nil, err
	}
	specsByPlan := make(map[string][]SubscriptionSpecView)
	for _, spec := range specs {
		specsByPlan[spec.PlanID] = append(specsByPlan[spec.PlanID], SubscriptionSpecView{
			ID: spec.ID, Name: spec.Name, PriceFen: spec.PriceFen, OriginalPriceFen: spec.OriginalPriceFen,
			ValidityDays: spec.ValidityDays, Status: spec.Status,
			PurchaseLimitType: spec.PurchaseLimitType, PurchaseLimitCount: spec.PurchaseLimitCount,
			SortOrder: spec.SortOrder, CreatedAt: spec.CreatedAt,
		})
	}
	counts, err := s.repo.CountActiveSubscriptionsByPlanIDs(planIDs)
	if err != nil {
		return nil, err
	}
	parentIDs := make([]string, 0, len(plans))
	for _, plan := range plans {
		if plan.InheritsPlanID != "" {
			parentIDs = append(parentIDs, plan.InheritsPlanID)
		}
	}
	parents, err := s.repo.SubscriptionPlansByIDs(parentIDs)
	if err != nil {
		return nil, err
	}
	views := make([]SubscriptionPlanView, 0, len(plans))
	for _, plan := range plans {
		view := SubscriptionPlanView{
			ID: plan.ID, Name: plan.Name, Description: plan.Description, Status: plan.Status,
			SortOrder: plan.SortOrder, Tags: plan.Tags(), Quota: plan.QuotaConfig(),
			Benefits: plan.BenefitsConfig(), AllowedScope: plan.AllowedScope(),
			InheritsPlanID: plan.InheritsPlanID, Specs: specsByPlan[plan.ID],
			ActiveSubscribers: counts[plan.ID], CreatedAt: plan.CreatedAt, UpdatedAt: plan.UpdatedAt,
		}
		if view.Tags == nil {
			view.Tags = []model.PlanTag{}
		}
		if view.Specs == nil {
			view.Specs = []SubscriptionSpecView{}
		}
		if parent, ok := parents[plan.InheritsPlanID]; ok {
			view.InheritsPlanName = parent.Name
		}
		views = append(views, view)
	}
	return views, nil
}

// AdminCreateSubscriptionPlan 新增套餐（含规格整体保存）并写审计。
func (s *Service) AdminCreateSubscriptionPlan(actor *model.User, req SubscriptionPlanRequest) (*SubscriptionPlanView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	plan, specs, err := s.validateSubscriptionPlanRequest(req, "")
	if err != nil {
		return nil, err
	}
	plan.ID = newID()
	plan.CreatedBy = actor.ID
	for i := range specs {
		specs[i].ID = newID()
	}
	if err := s.repo.CreateSubscriptionPlan(plan, specs); err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "subscription.plan.create", "subscription_plan", plan.ID, "创建订阅套餐", map[string]any{"name": plan.Name, "specs": len(specs)}); err != nil {
		return nil, err
	}
	s.clearSubscriptionBenefitsCache()
	return s.AdminSubscriptionPlan(actor, plan.ID)
}

// AdminUpdateSubscriptionPlan 编辑套餐。
// 触发条件（方案 3.10）：本次编辑实际改变额度配置或任一规格有效天数，且套餐存在生效订阅时，
// 未携带迁移决策的首次提交返回 409 plan_migration_required；携带 migration 块则完成编辑并执行迁移。
func (s *Service) AdminUpdateSubscriptionPlan(actor *model.User, id string, req SubscriptionPlanRequest, migration *PlanMigrationRequest) (*SubscriptionPlanView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	existing, err := s.repo.SubscriptionPlanByID(id)
	if err != nil {
		return nil, err
	}
	existingSpecs, err := s.repo.SubscriptionSpecsByPlanIDs([]string{id})
	if err != nil {
		return nil, err
	}
	plan, specs, err := s.validateSubscriptionPlanRequest(req, id)
	if err != nil {
		return nil, err
	}
	plan.ID = existing.ID
	// 规格沿用客户端提交的既有 ID，保证有效天数变更可与旧规格对比；新规格生成新 ID。
	validateSpecIDs(specs, existingSpecs)
	if err := s.repo.ValidateSubscriptionPlanUpdate(plan, specs); err != nil {
		return nil, subscriptionRepositoryError(err)
	}
	quotaChanged := quotaJSONOf(plan.QuotaConfig()) != quotaJSONOf(existing.QuotaConfig())
	validityChanged := subscriptionValidityChanged(specs, existingSpecs)
	if quotaChanged || validityChanged {
		activeCount, err := s.countPlanActiveSubscribers(id)
		if err != nil {
			return nil, err
		}
		if activeCount > 0 && migration == nil {
			return nil, kernel.PlanMigrationRequired("套餐额度或规格有效期已变更，存在生效订阅，请先选择迁移或保留方案")
		}
		if activeCount > 0 && migration != nil {
			if err := s.migratePlanSubscribers(actor, existing, *migration, nil); err != nil {
				return nil, err
			}
		}
	}
	if err := s.repo.UpdateSubscriptionPlan(plan, specs); err != nil {
		return nil, subscriptionRepositoryError(err)
	}
	if err := s.appendAdminAudit(actor, "subscription.plan.update", "subscription_plan", plan.ID, "更新订阅套餐", map[string]any{
		"name": plan.Name, "quotaChanged": quotaChanged, "validityChanged": validityChanged, "migration": migration,
	}); err != nil {
		return nil, err
	}
	s.clearSubscriptionBenefitsCache()
	return s.AdminSubscriptionPlan(actor, plan.ID)
}

func validateSpecIDs(specs []model.SubscriptionPlanSpec, existing []model.SubscriptionPlanSpec) {
	existingIDs := make(map[string]bool, len(existing))
	for _, spec := range existing {
		existingIDs[spec.ID] = true
	}
	for i := range specs {
		if specs[i].ID == "" || !existingIDs[specs[i].ID] {
			specs[i].ID = newID()
		}
	}
}

// QuotaJSON 返回规范化序列化的额度配置，用于变更对比。
func quotaJSONOf(config model.PlanQuotaConfig) string {
	encoded, err := json.Marshal(config)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func subscriptionValidityChanged(next []model.SubscriptionPlanSpec, existing []model.SubscriptionPlanSpec) bool {
	existingValidity := make(map[string]int, len(existing))
	for _, spec := range existing {
		existingValidity[spec.ID] = spec.ValidityDays
	}
	for _, spec := range next {
		if spec.ID != "" {
			if old, ok := existingValidity[spec.ID]; ok && old != spec.ValidityDays {
				return true
			}
		}
	}
	return false
}

// AdminDeleteSubscriptionPlan 软删除套餐；存在生效订阅时必须先迁移（409）。
func (s *Service) AdminDeleteSubscriptionPlan(actor *model.User, id string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	if _, err := s.repo.SubscriptionPlanByID(id); err != nil {
		return err
	}
	activeCount, err := s.countPlanActiveSubscribers(id)
	if err != nil {
		return err
	}
	if activeCount > 0 {
		return kernel.PlanMigrationRequired("该套餐仍存在生效订阅，请先迁移后再删除")
	}
	if err := s.repo.SoftDeleteSubscriptionPlan(id); err != nil {
		return subscriptionRepositoryError(err)
	}
	if err := s.appendAdminAudit(actor, "subscription.plan.delete", "subscription_plan", id, "删除订阅套餐", nil); err != nil {
		return err
	}
	s.clearSubscriptionBenefitsCache()
	return nil
}

// AdminSubscriptionPlanSubscribers 生效订阅分页（迁移弹窗上下文）。
func (s *Service) AdminSubscriptionPlanSubscribers(actor *model.User, id string, page int, pageSize int) ([]AdminSubscriptionSubscriber, int64, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, 0, err
	}
	if _, err := s.repo.SubscriptionPlanByID(id); err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}
	subs, total, err := s.repo.ActiveSubscriptionsByPlanID(id, (page-1)*pageSize, pageSize)
	if err != nil {
		return nil, 0, err
	}
	userIDs := make([]string, 0, len(subs))
	for _, sub := range subs {
		userIDs = append(userIDs, sub.UserID)
	}
	users, err := s.repo.UsersByIDs(userIDs)
	if err != nil {
		return nil, 0, err
	}
	result := make([]AdminSubscriptionSubscriber, 0, len(subs))
	for _, sub := range subs {
		item := AdminSubscriptionSubscriber{
			SubscriptionID: sub.ID, UserID: sub.UserID,
			StartAt: sub.StartAt, ExpireAt: sub.ExpireAt, Source: string(sub.Source),
		}
		if user, ok := users[sub.UserID]; ok {
			item.Username = user.Username
			item.DisplayName = user.DisplayName
		}
		result = append(result, item)
	}
	return result, total, nil
}

// AdminSubscriptionSubscriber 是订阅者管理端投影。
type AdminSubscriptionSubscriber struct {
	SubscriptionID string    `json:"subscriptionId"`
	UserID         string    `json:"userId"`
	Username       string    `json:"username,omitempty"`
	DisplayName    string    `json:"displayName,omitempty"`
	StartAt        time.Time `json:"startAt"`
	ExpireAt       time.Time `json:"expireAt"`
	Source         string    `json:"source"`
}

// AdminMigrateSubscriptionPlan 把套餐的生效订阅迁移到目标套餐（或无套餐），可补发剩余套餐积分。
func (s *Service) AdminMigrateSubscriptionPlan(actor *model.User, id string, migration PlanMigrationRequest) (*PlanMigrationPayload, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	plan, err := s.repo.SubscriptionPlanByID(id)
	if err != nil {
		return nil, err
	}
	if err := s.migratePlanSubscribers(actor, plan, migration, nil); err != nil {
		return nil, err
	}
	activeCount, err := s.countPlanActiveSubscribers(id)
	if err != nil {
		return nil, err
	}
	return &PlanMigrationPayload{ActiveSubscribers: activeCount}, nil
}

// migratePlanSubscribers 逐订阅迁移：置 migrated →（可选）补偿剩余积分 → 创建保持原到期时间的新订阅。
// compensate 覆盖函数仅用于测试注入。
func (s *Service) migratePlanSubscribers(actor *model.User, plan *model.SubscriptionPlan, migration PlanMigrationRequest, _ func() []AdminSubscriptionSubscriber) error {
	targetPlanID := strings.TrimSpace(migration.TargetPlanID)
	if targetPlanID == "none" {
		targetPlanID = ""
	}
	var target *model.SubscriptionPlan
	if targetPlanID != "" {
		if targetPlanID == plan.ID {
			return BadAuthRequest("迁移目标不能是当前套餐本身")
		}
		item, err := s.repo.SubscriptionPlanByID(targetPlanID)
		if err != nil {
			return BadAuthRequest("迁移目标套餐不存在")
		}
		if item.Status != SubscriptionStatusOpen {
			return BadAuthRequest("迁移目标套餐必须为开启状态")
		}
		target = item
	}
	// 迁移在遍历过程中可能新增订阅（目标套餐），固定遍历集合：先读出全部生效订阅再逐条处理。
	subscriberRows, _, err := s.repo.ActiveSubscriptionsByPlanID(plan.ID, 0, 1000)
	if err != nil {
		return err
	}
	subscribers := make([]AdminSubscriptionSubscriber, 0, len(subscriberRows))
	for _, row := range subscriberRows {
		subscribers = append(subscribers, AdminSubscriptionSubscriber{
			SubscriptionID: row.ID, UserID: row.UserID, StartAt: row.StartAt, ExpireAt: row.ExpireAt, Source: string(row.Source),
		})
	}
	affectedUsers := make([]string, 0, len(subscribers))
	for _, subscriber := range subscribers {
		if err := s.migrateOneSubscription(actor, subscriber, target, migration.CompensateUnused); err != nil {
			return err
		}
		affectedUsers = append(affectedUsers, subscriber.UserID)
	}
	if err := s.appendAdminAudit(actor, "subscription.plan.migrate", "subscription_plan", plan.ID, "迁移套餐生效订阅", map[string]any{
		"targetPlanId": targetPlanID, "compensateUnused": migration.CompensateUnused, "migrated": len(subscribers),
	}); err != nil {
		return err
	}
	s.invalidateSubscriptionBenefitsCache(affectedUsers...)
	return nil
}

func (s *Service) migrateOneSubscription(actor *model.User, subscriber AdminSubscriptionSubscriber, target *model.SubscriptionPlan, compensateUnused bool) error {
	sub, err := s.repo.UserSubscriptionByID(subscriber.SubscriptionID)
	if err != nil {
		return err
	}
	if sub.Status != model.SubscriptionStatusActive || sub.ExpireAt.Before(time.Now()) {
		// 遍历间隙已失效或到期的订阅跳过，避免重复迁移。
		return nil
	}
	compensated := int64(0)
	if compensateUnused {
		compensated, err = s.compensateSubscriptionQuota(actor, sub)
		if err != nil {
			return err
		}
	}
	req := repository.SubscriptionGrantRequest{Source: model.SubscriptionSourceMigrate, ActorUserID: actor.ID}
	if target != nil {
		req.PlanID = target.ID
		validity := int(sub.ExpireAt.Sub(time.Now()).Hours()/24) + 1
		if validity < 1 {
			validity = 1
		}
		req.ValidityDays = validity
		req.ExpireAtOverride = &sub.ExpireAt // 迁移保持原到期时间；新周期锚点自迁移时刻起算。
		snapshot, err := target.SnapshotJSON(nil)
		if err != nil {
			return err
		}
		req.PlanSnapshotJSON = snapshot
	}
	if err := s.repo.ReplaceUserSubscriptionForMigration(sub.UserID, sub.ID, req); err != nil {
		return err
	}
	if compensated > 0 {
		_ = s.log(sub.UserID, "", "info", fmt.Sprintf("套餐迁移补偿 %s 积分已发放至账户积分", formatMicrocreditsForLog(compensated)), "")
	}
	return nil
}

// compensateSubscriptionQuota 把订阅当前窗口的剩余套餐积分补偿到账户积分（幂等键防重）。
func (s *Service) compensateSubscriptionQuota(actor *model.User, sub *model.UserSubscription) (int64, error) {
	now := time.Now()
	grants, err := s.repo.CurrentSubscriptionGrants(sub.ID, now)
	if err != nil {
		return 0, err
	}
	unused := availableSubscriptionQuota(grants)
	if unused <= 0 {
		return 0, nil
	}
	_, granted, err := s.repo.GrantCreditsOnce(sub.UserID, model.CreditLedgerPlanCompensation, unused, "plan_migrate_compensate:"+sub.ID, "套餐迁移补偿剩余套餐积分")
	if err != nil {
		return 0, err
	}
	if granted {
		_ = actor
	}
	return unused, nil
}

func (s *Service) countPlanActiveSubscribers(planID string) (int64, error) {
	counts, err := s.repo.CountActiveSubscriptionsByPlanIDs([]string{planID})
	if err != nil {
		return 0, err
	}
	return counts[planID], nil
}

// validateSubscriptionPlanRequest 校验方案 3.2/3.3/3.6/4.1.5 的全部规则，返回持久化模型。
func (s *Service) validateSubscriptionPlanRequest(req SubscriptionPlanRequest, selfID string) (*model.SubscriptionPlan, []model.SubscriptionPlanSpec, error) {
	name := strings.TrimSpace(req.Name)
	if utf8Len(name) < 1 || utf8Len(name) > 10 {
		return nil, nil, BadAuthRequest("套餐名称需为 1-10 个字")
	}
	description := strings.TrimSpace(req.Description)
	if utf8Len(description) < 2 || utf8Len(description) > 50 {
		return nil, nil, BadAuthRequest("套餐介绍需为 2-50 个字")
	}
	if req.Status != SubscriptionStatusOpen && req.Status != SubscriptionStatusOff && req.Status != SubscriptionStatusHidden {
		return nil, nil, BadAuthRequest("套餐状态不合法")
	}
	tags, err := validatePlanTags(req.Tags)
	if err != nil {
		return nil, nil, err
	}
	quota := req.Quota
	if err := validatePlanQuotaConfig(quota); err != nil {
		return nil, nil, err
	}
	benefits := req.Benefits
	if err := s.validatePlanBenefitsConfig(benefits); err != nil {
		return nil, nil, err
	}
	scope, err := s.validatePlanAllowedScope(req.AllowedScope)
	if err != nil {
		return nil, nil, err
	}
	inheritsPlanID := strings.TrimSpace(req.InheritsPlanID)
	if inheritsPlanID != "" {
		if inheritsPlanID == selfID {
			return nil, nil, BadAuthRequest("套餐不能继承自身")
		}
		parent, err := s.repo.SubscriptionPlanByID(inheritsPlanID)
		if err != nil {
			return nil, nil, BadAuthRequest("继承的套餐不存在")
		}
		if parent.InheritsPlanID == selfID && selfID != "" {
			return nil, nil, BadAuthRequest("继承关系存在循环，请调整继承套餐")
		}
	}
	if len(req.Specs) > maxPlanSpecs {
		return nil, nil, BadAuthRequest(fmt.Sprintf("套餐规格最多 %d 个", maxPlanSpecs))
	}
	specs := make([]model.SubscriptionPlanSpec, 0, len(req.Specs))
	for _, item := range req.Specs {
		spec, err := validateSubscriptionSpecRequest(item)
		if err != nil {
			return nil, nil, err
		}
		specs = append(specs, *spec)
	}
	plan := &model.SubscriptionPlan{
		Name: name, Description: description, Status: req.Status, SortOrder: req.SortOrder,
		InheritsPlanID: inheritsPlanID,
	}
	if encoded, err := json.Marshal(tags); err != nil {
		return nil, nil, err
	} else {
		plan.TagsJSON = string(encoded)
	}
	if encoded, err := json.Marshal(quota); err != nil {
		return nil, nil, err
	} else {
		plan.QuotaJSON = string(encoded)
	}
	if encoded, err := json.Marshal(benefits); err != nil {
		return nil, nil, err
	} else {
		plan.BenefitsJSON = string(encoded)
	}
	if encoded, err := json.Marshal(scope); err != nil {
		return nil, nil, err
	} else {
		plan.AllowedScopeJSON = string(encoded)
	}
	return plan, specs, nil
}

func validateSubscriptionSpecRequest(req SubscriptionSpecRequest) (*model.SubscriptionPlanSpec, error) {
	name := strings.TrimSpace(req.Name)
	if utf8Len(name) < 1 || utf8Len(name) > 10 {
		return nil, BadAuthRequest("规格名称需为 1-10 个字")
	}
	if req.PriceFen < 0 || req.PriceFen > 100_000_000 {
		return nil, BadAuthRequest("规格价格必须为 0 分至 100 万元")
	}
	// 划线价 0 视为未配置；配置时必须 >= 价格。
	if req.OriginalPriceFen != 0 && req.OriginalPriceFen < req.PriceFen {
		return nil, BadAuthRequest("划线价必须大于等于规格价格")
	}
	if req.OriginalPriceFen < 0 || req.OriginalPriceFen > 100_000_000 {
		return nil, BadAuthRequest("划线价不合法")
	}
	validityDays := req.ValidityDays
	if validityDays == 0 {
		validityDays = 30
	}
	if validityDays < 1 || validityDays > 3650 {
		return nil, BadAuthRequest("规格有效期需为 1-3650 天")
	}
	if req.Status != SubscriptionStatusOpen && req.Status != SubscriptionStatusOff && req.Status != SubscriptionStatusHidden {
		return nil, BadAuthRequest("规格状态不合法")
	}
	limitType := model.PurchaseLimitType(strings.TrimSpace(req.PurchaseLimitType))
	switch limitType {
	case model.PurchaseLimitNone, "":
		limitType = model.PurchaseLimitNone
		if req.PurchaseLimitCount != 0 {
			return nil, BadAuthRequest("不限购时不能配置限购阈值")
		}
	case model.PurchaseLimitDaily, model.PurchaseLimitMonthly, model.PurchaseLimitYearly, model.PurchaseLimitTotal:
		if req.PurchaseLimitCount < 1 || req.PurchaseLimitCount > maxPurchaseLimitCount {
			return nil, BadAuthRequest("限购阈值需为 1-9999 次")
		}
	default:
		return nil, BadAuthRequest("限购类型不合法")
	}
	return &model.SubscriptionPlanSpec{
		ID:   strings.TrimSpace(req.ID),
		Name: name, PriceFen: req.PriceFen, OriginalPriceFen: req.OriginalPriceFen,
		ValidityDays: validityDays, Status: req.Status,
		PurchaseLimitType: string(limitType), PurchaseLimitCount: req.PurchaseLimitCount, SortOrder: req.SortOrder,
	}, nil
}

func validatePlanTags(tags []model.PlanTag) ([]model.PlanTag, error) {
	if len(tags) > maxPlanTags {
		return nil, BadAuthRequest(fmt.Sprintf("套餐标签最多 %d 个", maxPlanTags))
	}
	cleaned := make([]model.PlanTag, 0, len(tags))
	seen := make(map[string]bool, len(tags))
	for _, tag := range tags {
		text := strings.TrimSpace(tag.Text)
		if text == "" {
			continue
		}
		if utf8Len(text) > 6 {
			return nil, BadAuthRequest("套餐标签需为 1-6 个字")
		}
		if seen[text] {
			return nil, BadAuthRequest("套餐标签不能重复")
		}
		seen[text] = true
		item := model.PlanTag{Text: text, Preset: strings.TrimSpace(tag.Preset)}
		if item.Preset == "" {
			// 自定义配色：存 hex，展示层只做可读性提示不做硬校验。
			fg := strings.TrimSpace(tag.ColorFg)
			bg := strings.TrimSpace(tag.ColorBg)
			if !hexColorPattern.MatchString(fg) || !hexColorPattern.MatchString(bg) {
				return nil, BadAuthRequest("自定义标签颜色需为 #RRGGBB 格式")
			}
			item.ColorFg, item.ColorBg = strings.ToLower(fg), strings.ToLower(bg)
		} else {
			item.ColorFg, item.ColorBg = "", ""
		}
		cleaned = append(cleaned, item)
	}
	return cleaned, nil
}

// validatePlanQuotaConfig 校验额度组合：至少启用一类；启用一次性时日/周/月必须全关；金额必须为正。
func validatePlanQuotaConfig(config model.PlanQuotaConfig) error {
	enabled := 0
	if config.Daily.Enabled {
		enabled++
	}
	if config.Weekly.Enabled {
		enabled++
	}
	if config.Monthly.Enabled {
		enabled++
	}
	if config.OneTime.Enabled {
		enabled++
		if config.Daily.Enabled || config.Weekly.Enabled || config.Monthly.Enabled {
			return BadAuthRequest("一次性额度只能单独启用，不能与日/周/月额度组合")
		}
	}
	if enabled == 0 {
		return BadAuthRequest("至少启用一类套餐额度")
	}
	for _, entry := range config.EnabledPeriods() {
		if entry.AmountMicrocredits <= 0 || entry.AmountMicrocredits > maxTopupCreditsMicrocredits {
			return BadAuthRequest("套餐额度必须为 0.000001 至 10 亿积分")
		}
	}
	return nil
}

// validatePlanBenefitsConfig 校验权益配置：优先级夹取范围；并发/请求提升值不得低于系统当前值（方案 3.6）。
func (s *Service) validatePlanBenefitsConfig(benefits model.PlanBenefitsConfig) error {
	if benefits.PriorityLevel < 0 || benefits.PriorityLevel > maxPlanPriorityLevel {
		return BadAuthRequest("高峰优先级需为 1-99")
	}
	if benefits.MaxConcurrentTasks < 0 || benefits.RequestsPerMinute < 0 {
		return BadAuthRequest("并发与请求限制需为非负整数")
	}
	if benefits.StorageBytes < 0 {
		return BadAuthRequest("空间大小需为非负值")
	}
	if benefits.MaxConcurrentTasks == 0 && benefits.RequestsPerMinute == 0 && benefits.StorageBytes == 0 && benefits.PriorityLevel == 0 && !benefits.NewModelEarlyAccess {
		return nil
	}
	policy := s.runtimePolicyOrDefault()
	if benefits.MaxConcurrentTasks > 0 && benefits.MaxConcurrentTasks < policy.Task.ActiveTaskLimit {
		return BadAuthRequest(fmt.Sprintf("可同时进行任务数不能低于系统当前上限 %d", policy.Task.ActiveTaskLimit))
	}
	if benefits.RequestsPerMinute > 0 && benefits.RequestsPerMinute < policy.Request.TaskCreatePerMinute {
		return BadAuthRequest(fmt.Sprintf("每分钟请求限制不能低于系统当前上限 %d", policy.Request.TaskCreatePerMinute))
	}
	return nil
}

// validatePlanAllowedScope 校验可用范围引用存在；空集合 = 不限制。
func (s *Service) validatePlanAllowedScope(scope model.PlanAllowedScope) (model.PlanAllowedScope, error) {
	cleaned := model.PlanAllowedScope{ChannelIDs: []string{}, ChannelModelIDs: []string{}}
	if len(scope.ChannelIDs) == 0 && len(scope.ChannelModelIDs) == 0 {
		return cleaned, nil
	}
	channelIDs := dedupeNonEmpty(scope.ChannelIDs)
	channelModelIDs := dedupeNonEmpty(scope.ChannelModelIDs)
	if len(channelIDs) > 0 {
		channels, err := s.repo.SystemChannelsByIDs(channelIDs, false)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return cleaned, BadAuthRequest("可用范围中的渠道不存在")
			}
			return cleaned, err
		}
		known := make(map[string]bool, len(channels))
		for _, channel := range channels {
			known[channel.ID] = true
		}
		for _, id := range channelIDs {
			if !known[id] {
				return cleaned, BadAuthRequest("可用范围中的渠道不存在")
			}
		}
	}
	if len(channelModelIDs) > 0 {
		models, err := s.repo.ChannelModelsByIDs(channelModelIDs)
		if err != nil {
			return cleaned, err
		}
		known := make(map[string]bool, len(models))
		for _, item := range models {
			known[item.ID] = true
		}
		for _, id := range channelModelIDs {
			if !known[id] {
				return cleaned, BadAuthRequest("可用范围中的模型不存在")
			}
		}
	}
	cleaned.ChannelIDs = channelIDs
	cleaned.ChannelModelIDs = channelModelIDs
	return cleaned, nil
}

func dedupeNonEmpty(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func utf8Len(value string) int {
	return len([]rune(value))
}

// PublicSubscriptionPlanSpec 是公开列表的规格投影（仅开启状态）。
type PublicSubscriptionPlanSpec struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	PriceFen           int64  `json:"priceFen"`
	OriginalPriceFen   int64  `json:"originalPriceFen"`
	ValidityDays       int    `json:"validityDays"`
	PurchaseLimitType  string `json:"purchaseLimitType"`
	PurchaseLimitCount int    `json:"purchaseLimitCount"`
	SortOrder          int    `json:"sortOrder"`
}

// PublicSubscriptionPlan 是公开套餐列表投影（/prices 与积分中心共用）。
type PublicSubscriptionPlan struct {
	ID           string                   `json:"id"`
	Name         string                   `json:"name"`
	Description  string                   `json:"description"`
	SortOrder    int                      `json:"sortOrder"`
	Tags         []model.PlanTag          `json:"tags"`
	Quota        model.PlanQuotaConfig    `json:"quota"`
	Benefits     model.PlanBenefitsConfig `json:"benefits"`
	AllowedScope model.PlanAllowedScope   `json:"allowedScope"`
	// AllowedScopeNames 是可用范围的展示投影：渠道名与模型显示名列表，供前端气泡弹窗直接渲染。
	AllowedScopeNames *PlanAllowedScopeNames       `json:"allowedScopeNames,omitempty"`
	Specs             []PublicSubscriptionPlanSpec `json:"specs"`
}

// PlanAllowedScopeNames 是套餐可用范围的展示名称集合。
type PlanAllowedScopeNames struct {
	Channels []string `json:"channels"`
	Models   []string `json:"models"`
}

// PublicSubscriptionPlans 公开套餐列表：仅返回开启（0）套餐与开启（0）规格，排序升序。
// 功能开关关闭时返回空列表（保持 /prices 页面可用空态）。
func (s *Service) PublicSubscriptionPlans() ([]PublicSubscriptionPlan, error) {
	enabled, err := s.FeatureEnabled(FeatureSubscriptions)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return []PublicSubscriptionPlan{}, nil
	}
	plans, err := s.repo.PublicSubscriptionPlans()
	if err != nil {
		return nil, err
	}
	if len(plans) == 0 {
		return []PublicSubscriptionPlan{}, nil
	}
	planIDs := make([]string, 0, len(plans))
	for _, plan := range plans {
		planIDs = append(planIDs, plan.ID)
	}
	specs, err := s.repo.SubscriptionSpecsByPlanIDs(planIDs)
	if err != nil {
		return nil, err
	}
	specsByPlan := make(map[string][]PublicSubscriptionPlanSpec)
	for _, spec := range specs {
		if spec.Status != SubscriptionStatusOpen {
			continue
		}
		limitCount := 0
		if model.PurchaseLimitType(spec.PurchaseLimitType) != model.PurchaseLimitNone {
			limitCount = spec.PurchaseLimitCount
		}
		specsByPlan[spec.PlanID] = append(specsByPlan[spec.PlanID], PublicSubscriptionPlanSpec{
			ID: spec.ID, Name: spec.Name, PriceFen: spec.PriceFen, OriginalPriceFen: spec.OriginalPriceFen,
			ValidityDays: spec.ValidityDays, PurchaseLimitType: spec.PurchaseLimitType,
			PurchaseLimitCount: limitCount, SortOrder: spec.SortOrder,
		})
	}
	scopeChannelIDs := make([]string, 0)
	scopeModelIDs := make([]string, 0)
	for _, plan := range plans {
		scopeChannelIDs = append(scopeChannelIDs, plan.AllowedScope().ChannelIDs...)
		scopeModelIDs = append(scopeModelIDs, plan.AllowedScope().ChannelModelIDs...)
	}
	channelNameByID := make(map[string]string)
	if len(scopeChannelIDs) > 0 {
		channels, err := s.repo.SystemChannelsByIDs(scopeChannelIDs, false)
		if err != nil {
			return nil, err
		}
		for _, channel := range channels {
			channelNameByID[channel.ID] = channel.Name
		}
	}
	modelNameByID := make(map[string]string)
	if len(scopeModelIDs) > 0 {
		channelModels, err := s.repo.ChannelModelsByIDs(scopeModelIDs)
		if err != nil {
			return nil, err
		}
		for _, channelModel := range channelModels {
			modelNameByID[channelModel.ID] = firstNonEmpty(channelModel.DisplayName, channelModel.ModelKey)
		}
	}
	result := make([]PublicSubscriptionPlan, 0, len(plans))
	for _, plan := range plans {
		item := PublicSubscriptionPlan{
			ID: plan.ID, Name: plan.Name, Description: plan.Description, SortOrder: plan.SortOrder,
			Tags: plan.Tags(), Quota: plan.QuotaConfig(), Benefits: plan.BenefitsConfig(),
			AllowedScope: plan.AllowedScope(), Specs: specsByPlan[plan.ID],
		}
		scope := item.AllowedScope
		if len(scope.ChannelIDs) > 0 || len(scope.ChannelModelIDs) > 0 {
			names := &PlanAllowedScopeNames{Channels: []string{}, Models: []string{}}
			for _, id := range scope.ChannelIDs {
				if name, ok := channelNameByID[id]; ok {
					names.Channels = append(names.Channels, name)
				}
			}
			for _, id := range scope.ChannelModelIDs {
				if name, ok := modelNameByID[id]; ok {
					names.Models = append(names.Models, name)
				}
			}
			item.AllowedScopeNames = names
		}
		if item.Tags == nil {
			item.Tags = []model.PlanTag{}
		}
		if item.Specs == nil {
			item.Specs = []PublicSubscriptionPlanSpec{}
		}
		result = append(result, item)
	}
	return result, nil
}

func formatMicrocreditsForLog(amount int64) string {
	return fmt.Sprintf("%.6f", float64(amount)/1_000_000)
}

func subscriptionRepositoryError(err error) error {
	switch {
	case errors.Is(err, repository.ErrPlanPurchaseLimitReached):
		return kernel.PlanPurchaseLimitReached("该规格已达限购上限，请先完成或关闭已有订单")
	case errors.Is(err, repository.ErrPlanPendingPayment):
		return NewAppError(409, "该套餐仍有待付款订单，暂不能变更额度、权益、范围或已售规格的价格和有效期，也不能删除")
	case errors.Is(err, repository.ErrSubscriptionPlanInUse):
		return kernel.PlanMigrationRequired("该套餐仍存在生效订阅，请先迁移后再删除")
	case errors.Is(err, repository.ErrPlanPurchaseUnavailable):
		return kernel.PlanNotPurchasable("该套餐或规格暂不可购买")
	case errors.Is(err, repository.ErrPlanPurchaseSnapshotChanged):
		return NewAppError(409, "套餐规格已变更，请刷新后重新购买")
	case errors.Is(err, repository.ErrPaymentOrderStateConflict):
		return NewAppError(409, "支付幂等标识或订单状态已变化，请刷新后重试")
	default:
		return err
	}
}
