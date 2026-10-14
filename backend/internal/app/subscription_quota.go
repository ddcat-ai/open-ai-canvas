package app

import (
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// PlanQuotaDirective 是任务创建预解析出的套餐资金路由决策：
// 计费事务内会重读订阅与套餐（含范围复核），决策仅用于跳过明显不命中的路径。
type PlanQuotaDirective = repository.PlanQuotaDirective

// planQuotaDirectiveForTask 判定任务计费是否可走套餐额度：
// 用户存在生效订阅 且 任务解析出的渠道模型在套餐可用范围（范围外模型回退账户积分，不隐藏目录）。
func (s *Service) planQuotaDirectiveForTask(userID string, channelID string, channelModelID string) *PlanQuotaDirective {
	resolved, err := s.resolveSubscriptionBenefits(userID)
	if err != nil || resolved == nil || !resolved.HasSubscription || resolved.Subscription == nil {
		return nil
	}
	if !resolved.AllowedScope.Allows(channelID, channelModelID) {
		return nil
	}
	return &PlanQuotaDirective{SubscriptionID: resolved.Subscription.ID}
}

// SubscriptionQuotaWindowView 是用户当前周期窗口的额度明细（展示层）。
type SubscriptionQuotaWindowView struct {
	PeriodType    model.QuotaPeriodType `json:"periodType"`
	PeriodKey     string                `json:"periodKey"`
	PeriodStartAt time.Time             `json:"periodStartAt"`
	PeriodEndAt   time.Time             `json:"periodEndAt"`
	Granted       int64                 `json:"granted"`
	Used          int64                 `json:"used"`
	Remaining     int64                 `json:"remaining"`
}

// SubscriptionQuotaSummary 是 /subscriptions/me 的额度与权益载荷。
type SubscriptionQuotaSummary struct {
	Subscription *SubscriptionView             `json:"subscription"`
	Quota        []SubscriptionQuotaWindowView `json:"quota"`
	Benefits     *ResolvedBenefitsView         `json:"benefits"`
	// PlanCredits is the minimum remaining amount across the active period caps.
	PlanCredits int64 `json:"planCredits"`
}

// SubscriptionView 是订阅的用户端投影（含套餐快照名）。
type SubscriptionView struct {
	ID           string          `json:"id"`
	PlanID       string          `json:"planId"`
	PlanName     string          `json:"planName"`
	Tags         []model.PlanTag `json:"tags,omitempty"`
	Status       string          `json:"status"`
	Source       string          `json:"source"`
	StartAt      time.Time       `json:"startAt"`
	ExpireAt     time.Time       `json:"expireAt"`
	PriceFen     *int64          `json:"priceFen,omitempty"`
	ValidityDays *int            `json:"validityDays,omitempty"`
}

// ResolvedBenefitsView 是权益的用户端展示投影（不含内部缓存与对象引用）。
type ResolvedBenefitsView struct {
	PriorityLevel       int   `json:"priorityLevel"`
	MaxConcurrentTasks  int   `json:"maxConcurrentTasks"`
	RequestsPerMinute   int   `json:"requestsPerMinute"`
	StorageBytes        int64 `json:"storageBytes"`
	NewModelEarlyAccess bool  `json:"newModelEarlyAccess"`
}

// MySubscriptionQuota 组合"我的订阅"响应：订阅、各周期额度明细、权益与套餐积分。
// 额度窗口在读取前惰性发放，保证当天/当窗口数据已就位。
func (s *Service) MySubscriptionQuota(userID string) (*SubscriptionQuotaSummary, error) {
	resolved, err := s.resolveSubscriptionBenefits(userID)
	if err != nil {
		return nil, err
	}
	summary := &SubscriptionQuotaSummary{Quota: []SubscriptionQuotaWindowView{}, Benefits: resolvedBenefitsView(resolved)}
	if !resolved.HasSubscription || resolved.Subscription == nil {
		return summary, nil
	}
	sub := resolved.Subscription
	now := time.Now()
	if resolved.Plan != nil {
		if err := s.repo.EnsurePeriodGrants(sub, resolved.Plan, now); err != nil {
			return nil, err
		}
	}
	grants, err := s.repo.CurrentSubscriptionGrants(sub.ID, now)
	if err != nil {
		return nil, err
	}
	planName := resolved.PlanName
	tags := []model.PlanTag(nil)
	var priceFen *int64
	var validityDays *int
	if resolved.Plan != nil {
		tags = resolved.Plan.Tags()
		if sub.SpecID != "" {
			if spec, err := s.repo.SubscriptionSpecByID(sub.SpecID); err == nil {
				value := spec.PriceFen
				priceFen = &value
				days := spec.ValidityDays
				validityDays = &days
			}
		}
	}
	summary.Subscription = &SubscriptionView{
		ID: sub.ID, PlanID: sub.PlanID, PlanName: planName, Tags: tags,
		Status: string(sub.Status), Source: string(sub.Source),
		StartAt: sub.StartAt, ExpireAt: sub.ExpireAt,
		PriceFen: priceFen, ValidityDays: validityDays,
	}
	planCredits := availableSubscriptionQuota(grants)
	for _, grant := range grants {
		remaining := max(grant.GrantedMicrocredits-grant.UsedMicrocredits, int64(0))
		summary.Quota = append(summary.Quota, SubscriptionQuotaWindowView{
			PeriodType: grant.PeriodType, PeriodKey: grant.PeriodKey,
			PeriodStartAt: grant.PeriodStartAt, PeriodEndAt: grant.PeriodEndAt,
			Granted: grant.GrantedMicrocredits, Used: grant.UsedMicrocredits, Remaining: remaining,
		})
	}
	summary.PlanCredits = planCredits
	return summary, nil
}

func availableSubscriptionQuota(grants []model.SubscriptionQuotaGrant) int64 {
	if len(grants) == 0 {
		return 0
	}
	available := int64(-1)
	for _, grant := range grants {
		remaining := max(grant.GrantedMicrocredits-grant.UsedMicrocredits, int64(0))
		if available < 0 || remaining < available {
			available = remaining
		}
	}
	return available
}

func resolvedBenefitsView(resolved *ResolvedSubscriptionBenefits) *ResolvedBenefitsView {
	if resolved == nil {
		return &ResolvedBenefitsView{}
	}
	return &ResolvedBenefitsView{
		PriorityLevel:       resolved.PriorityLevel,
		MaxConcurrentTasks:  resolved.MaxConcurrentTasks,
		RequestsPerMinute:   resolved.RequestsPerMinute,
		StorageBytes:        resolved.StorageBytes,
		NewModelEarlyAccess: resolved.NewModelEarlyAccess,
	}
}
