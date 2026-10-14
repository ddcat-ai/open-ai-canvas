package app

import (
	"errors"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

// subscriptionBenefitsCacheTTL 是用户维度权益的进程内缓存窗口。
// 套餐编辑、迁移、购买、兑换会主动失效；到期判定始终实时比较 expire_at，不依赖缓存。
const subscriptionBenefitsCacheTTL = 30 * time.Second

// ResolvedSubscriptionBenefits 是用户当前生效的权益解析结果。
// 无订阅时全部回落系统默认值；AllowedScope 空集合表示不限制。
type ResolvedSubscriptionBenefits struct {
	Subscription        *model.UserSubscription
	Plan                *model.SubscriptionPlan
	PlanName            string
	PriorityLevel       int
	MaxConcurrentTasks  int
	RequestsPerMinute   int
	StorageBytes        int64
	NewModelEarlyAccess bool
	AllowedScope        model.PlanAllowedScope
	// HasSubscription 便于调用方区分"无订阅的默认值"与"订阅权益解析结果"。
	HasSubscription bool
}

type subscriptionBenefitsCacheEntry struct {
	expiresAt time.Time
	value     *ResolvedSubscriptionBenefits
}

func (s *Service) resolveSubscriptionBenefits(userID string) (*ResolvedSubscriptionBenefits, error) {
	if userID == "" {
		return defaultSubscriptionBenefits(nil, nil, s.runtimePolicyOrDefault()), nil
	}
	s.subscriptionBenefitsMu.Lock()
	if s.subscriptionBenefitsCache != nil {
		if entry, ok := s.subscriptionBenefitsCache[userID]; ok && time.Now().Before(entry.expiresAt) {
			s.subscriptionBenefitsMu.Unlock()
			return entry.value, nil
		}
	}
	s.subscriptionBenefitsMu.Unlock()

	resolved, err := s.computeSubscriptionBenefits(userID)
	if err != nil {
		return nil, err
	}
	s.subscriptionBenefitsMu.Lock()
	if s.subscriptionBenefitsCache == nil {
		s.subscriptionBenefitsCache = make(map[string]subscriptionBenefitsCacheEntry)
	}
	expiresAt := time.Now().Add(subscriptionBenefitsCacheTTL)
	if resolved.Subscription != nil && resolved.Subscription.ExpireAt.Before(expiresAt) {
		expiresAt = resolved.Subscription.ExpireAt
	}
	s.subscriptionBenefitsCache[userID] = subscriptionBenefitsCacheEntry{expiresAt: expiresAt, value: resolved}
	s.subscriptionBenefitsMu.Unlock()
	return resolved, nil
}

func (s *Service) computeSubscriptionBenefits(userID string) (*ResolvedSubscriptionBenefits, error) {
	sub, err := s.repo.ActiveUserSubscription(userID)
	if err != nil {
		return nil, err
	}
	if sub == nil {
		return defaultSubscriptionBenefits(nil, nil, s.runtimePolicyOrDefault()), nil
	}
	plan, err := s.repo.SubscriptionPlanByID(sub.PlanID)
	if err != nil {
		if errors.Is(err, repository.ErrSubscriptionPlanNotFound) {
			return defaultSubscriptionBenefits(sub, nil, s.runtimePolicyOrDefault()), nil
		}
		return nil, err
	}
	return s.resolveSubscriptionBenefitsForPlan(sub, plan), nil
}

func (s *Service) resolveSubscriptionBenefitsForPlan(sub *model.UserSubscription, plan *model.SubscriptionPlan) *ResolvedSubscriptionBenefits {
	benefits := plan.BenefitsConfig()
	if parent := s.loadParentPlanBenefits(plan); parent != nil {
		benefits = mergePlanBenefits(benefits, *parent)
	}
	policy := s.runtimePolicyOrDefault()
	resolved := &ResolvedSubscriptionBenefits{
		Subscription: sub,
		Plan:         plan,
		PlanName:     plan.Name,
		AllowedScope: plan.AllowedScope(),
		// HasSubscription 表示订阅仍在生效窗口内；到期已由 ActiveUserSubscription 过滤。
		HasSubscription: true,
	}
	resolved.PriorityLevel, resolved.MaxConcurrentTasks, resolved.RequestsPerMinute, resolved.StorageBytes =
		resolveBenefitValues(benefits, policy.Task.ActiveTaskLimit, policy.Request.TaskCreatePerMinute, int64(policy.Resource.StoredFileGB)<<30)
	resolved.NewModelEarlyAccess = benefits.NewModelEarlyAccess
	return resolved
}

// runtimePolicyOrDefault 取运行时策略；服务或配置不可用时回落默认值，权益解析不因策略读取失败阻塞。
func (s *Service) runtimePolicyOrDefault() RuntimePolicySetting {
	if s == nil {
		return platform.DefaultRuntimePolicy()
	}
	policy, err := s.RuntimePolicy()
	if err != nil {
		return platform.DefaultRuntimePolicy()
	}
	return policy
}

func (s *Service) loadParentPlanBenefits(plan *model.SubscriptionPlan) *model.PlanBenefitsConfig {
	if plan.InheritsPlanID == "" || plan.InheritsPlanID == plan.ID {
		return nil
	}
	parent, err := s.repo.SubscriptionPlanByID(plan.InheritsPlanID)
	if err != nil {
		return nil
	}
	if parent.InheritsPlanID == plan.ID {
		// 成环（A 继承 B 且 B 继承 A）：放弃父级合并，按子配置处理。
		return nil
	}
	benefits := parent.BenefitsConfig()
	return &benefits
}

// loadSubscriptionBenefits 返回用户的生效订阅与权益；无订阅时 HasSubscription=false。
func (s *Service) loadSubscriptionBenefits(userID string) (*ResolvedSubscriptionBenefits, error) {
	return s.resolveSubscriptionBenefits(userID)
}

func defaultSubscriptionBenefits(sub *model.UserSubscription, plan *model.SubscriptionPlan, policies ...RuntimePolicySetting) *ResolvedSubscriptionBenefits {
	policy := platform.DefaultRuntimePolicy()
	if len(policies) > 0 {
		policy = policies[0]
	}
	resolved := &ResolvedSubscriptionBenefits{Subscription: sub, Plan: plan, AllowedScope: model.PlanAllowedScope{}}
	resolved.PriorityLevel, resolved.MaxConcurrentTasks, resolved.RequestsPerMinute, resolved.StorageBytes =
		resolveBenefitValues(model.PlanBenefitsConfig{}, policy.Task.ActiveTaskLimit, policy.Request.TaskCreatePerMinute, int64(policy.Resource.StoredFileGB)<<30)
	return resolved
}

// mergePlanBenefits 单层继承合并：子配置显式值（非零）覆盖父值，父值填充子未配置项。
func mergePlanBenefits(child model.PlanBenefitsConfig, parent model.PlanBenefitsConfig) model.PlanBenefitsConfig {
	merged := child
	if merged.PriorityLevel == 0 {
		merged.PriorityLevel = parent.PriorityLevel
	}
	if merged.MaxConcurrentTasks == 0 {
		merged.MaxConcurrentTasks = parent.MaxConcurrentTasks
	}
	if merged.RequestsPerMinute == 0 {
		merged.RequestsPerMinute = parent.RequestsPerMinute
	}
	if merged.StorageBytes == 0 {
		merged.StorageBytes = parent.StorageBytes
	}
	merged.NewModelEarlyAccess = merged.NewModelEarlyAccess || parent.NewModelEarlyAccess
	return merged
}

// resolveBenefitValues 以系统运行时值为兜底并做 max 提升；优先级夹取 1-99。
func resolveBenefitValues(benefits model.PlanBenefitsConfig, systemActiveTaskLimit int, systemRequestsPerMinute int, systemStorageBytes int64) (priority int, maxConcurrent int, requestsPerMinute int, storageBytes int64) {
	priority = benefits.PriorityLevel
	if priority <= 0 {
		priority = 1
	}
	if priority > 99 {
		priority = 99
	}
	maxConcurrent = max(benefits.MaxConcurrentTasks, systemActiveTaskLimit)
	requestsPerMinute = max(benefits.RequestsPerMinute, systemRequestsPerMinute)
	storageBytes = benefits.StorageBytes
	if storageBytes <= 0 {
		storageBytes = systemStorageBytes
	}
	return priority, maxConcurrent, requestsPerMinute, storageBytes
}

// ResolveSubscriptionBenefits 供 handler 层解析用户生效权益（任务创建频控等调用点）。
func (s *Service) ResolveSubscriptionBenefits(userID string) (*ResolvedSubscriptionBenefits, error) {
	return s.resolveSubscriptionBenefits(userID)
}

// requireEarlyAccessBenefit 拦截无"新模型优先使用"权益的用户访问尝鲜模型。
// 仅作用于任务创建与报价入口；历史任务重试按创建时的快照继续执行。
func (s *Service) requireEarlyAccessBenefit(userID string, lm *model.LogicalModel) error {
	if lm == nil || !lm.EarlyAccess {
		return nil
	}
	resolved, err := s.resolveSubscriptionBenefits(userID)
	if err != nil {
		return err
	}
	if resolved != nil && resolved.NewModelEarlyAccess {
		return nil
	}
	return ModelEarlyAccess("该模型处于会员尝鲜期，请开通对应套餐后使用")
}

// invalidateSubscriptionBenefitsCache 主动失效指定用户的权益缓存（购买/兑换/迁移后调用）。
func (s *Service) invalidateSubscriptionBenefitsCache(userIDs ...string) {
	s.subscriptionBenefitsMu.Lock()
	defer s.subscriptionBenefitsMu.Unlock()
	if s.subscriptionBenefitsCache == nil {
		return
	}
	for _, id := range userIDs {
		delete(s.subscriptionBenefitsCache, id)
	}
}

// clearSubscriptionBenefitsCache 全量失效（套餐编辑/删除影响全部订阅用户）。
func (s *Service) clearSubscriptionBenefitsCache() {
	s.subscriptionBenefitsMu.Lock()
	defer s.subscriptionBenefitsMu.Unlock()
	s.subscriptionBenefitsCache = nil
}
