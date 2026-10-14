package handler

import "yingce/backend/internal/service"

func userTaskCreatePerMinute(svc *service.Service, userID string, systemLimit int) int {
	benefits, err := svc.ResolveSubscriptionBenefits(userID)
	if err != nil || benefits == nil || !benefits.HasSubscription {
		return systemLimit
	}
	return max(systemLimit, benefits.RequestsPerMinute)
}
