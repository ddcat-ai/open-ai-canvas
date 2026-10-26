package app

import (
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// 二开订阅权益：套餐可覆盖并发任务上限，并在有计费订单时携带套餐配额指令。
type taskAdmissionLimits struct {
	activeTaskLimit int
	planDirective  *repository.PlanQuotaDirective
}

func (s *Service) taskAdmissionLimitsFor(userID string, policy RuntimePolicySetting, order *model.BillingOrder) taskAdmissionLimits {
	limits := taskAdmissionLimits{activeTaskLimit: policy.Task.ActiveTaskLimit}
	if resolved, err := s.resolveSubscriptionBenefits(userID); err == nil && resolved != nil && resolved.MaxConcurrentTasks > 0 {
		limits.activeTaskLimit = resolved.MaxConcurrentTasks
	}
	if order != nil {
		limits.planDirective = s.planQuotaDirectiveForTask(userID, order.ChannelID, order.ChannelModelID)
	}
	return limits
}
