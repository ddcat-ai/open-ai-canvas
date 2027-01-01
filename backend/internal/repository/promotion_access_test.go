package repository

import (
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func TestPromotionTransferAvailabilityEffectiveMonth(t *testing.T) {
	now := time.Date(2026, 11, 30, 23, 0, 0, 0, promotionZone)
	used := model.PromotionBindingHistory{Operator: "other-l2", Reason: "transfer:l2:return", StartsAt: time.Date(2026, 12, 1, 0, 0, 0, 0, promotionZone)}
	// An existing future transition wins over all other availability rules.
	allowed, reason, _ := promotionTransferAvailability([]model.PromotionBindingHistory{used}, 1, now)
	if allowed || reason != "已有待生效转接" {
		t.Fatalf("pending %t %s", allowed, reason)
	}
	now = time.Date(2026, 12, 10, 12, 0, 0, 0, promotionZone)
	allowed, reason, effective := promotionTransferAvailability([]model.PromotionBindingHistory{used}, 2, now)
	if allowed || reason == "" || effective.In(promotionZone).Day() != 11 || effective.In(promotionZone).Hour() != 0 {
		t.Fatalf("quota %t %s %s", allowed, reason, effective)
	}
	allowed, _, _ = promotionTransferAvailability([]model.PromotionBindingHistory{used}, 1, now)
	if !allowed {
		t.Fatal("L1 quota exemption missing")
	}
	now = time.Date(2026, 12, 31, 23, 0, 0, 0, promotionZone)
	allowed, _, effective = promotionTransferAvailability([]model.PromotionBindingHistory{used}, 2, now)
	if !allowed || effective.In(promotionZone).Month() != time.January {
		t.Fatal("next effective month should reset availability")
	}
}
