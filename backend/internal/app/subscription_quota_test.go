package app

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestAvailableSubscriptionQuotaUsesTightestCap(t *testing.T) {
	grants := []model.SubscriptionQuotaGrant{
		{PeriodType: model.QuotaPeriodTypeWeekly, GrantedMicrocredits: 10_000_000, UsedMicrocredits: 5_000_000},
		{PeriodType: model.QuotaPeriodTypeMonthly, GrantedMicrocredits: 25_000_000, UsedMicrocredits: 5_000_000},
	}
	if got := availableSubscriptionQuota(grants); got != 5_000_000 {
		t.Fatalf("available = %d, want 5000000", got)
	}
	grants[0].UsedMicrocredits = 12_000_000
	if got := availableSubscriptionQuota(grants); got != 0 {
		t.Fatalf("over-cap history available = %d, want 0", got)
	}
}
