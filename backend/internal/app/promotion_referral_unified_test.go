package app

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestUnifiedReferralAndPromotionFlow(t *testing.T) {
	svc, db := newReferralTestService(t)
	now := time.Now().UTC()

	admin := &model.User{ID: "admin-1", Username: "admin", Role: "admin", Status: model.UserStatusActive, CreatedAt: now, UpdatedAt: now}
	partner := &model.User{ID: "partner-1", Username: "partner1", DisplayName: "一级代理", Role: "user", Status: model.UserStatusActive, CreatedAt: now, UpdatedAt: now}
	disabledPartner := &model.User{ID: "partner-2", Username: "partner2", DisplayName: "停用代理", Role: "user", Status: model.UserStatusActive, CreatedAt: now, UpdatedAt: now}
	customer := &model.User{ID: "cust-1", Username: "cust1", Role: "user", Status: model.UserStatusActive, CreatedAt: now, UpdatedAt: now}
	customer2 := &model.User{ID: "cust-2", Username: "cust2", Role: "user", Status: model.UserStatusActive, CreatedAt: now, UpdatedAt: now}
	for _, u := range []*model.User{admin, partner, disabledPartner, customer, customer2} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("seed user %s: %v", u.ID, err)
		}
	}

	// Enable partner-1 (global referral remains disabled by default).
	if err := svc.repo.SavePromotionPartner(admin.ID, partner.ID, true, 1500, 0); err != nil {
		t.Fatalf("enable partner-1: %v", err)
	}
	if err := svc.repo.SavePromotionPartner(admin.ID, disabledPartner.ID, true, 1500, 0); err != nil {
		t.Fatalf("enable partner-2: %v", err)
	}

	// 1. Enabled L1 partner can obtain invite code even when global referral is OFF.
	avail, err := svc.ReferralAvailable(partner)
	if err != nil || !avail {
		t.Fatalf("expected enabled partner to have referral available, got avail=%v err=%v", avail, err)
	}
	overview, err := svc.ReferralOverview(partner)
	if err != nil || overview.Code == "" {
		t.Fatalf("expected partner invite code, got %+v err=%v", overview, err)
	}
	disabledOverview, err := svc.ReferralOverview(disabledPartner)
	if err != nil || disabledOverview.Code == "" {
		t.Fatalf("expected partner-2 invite code before disable, got %+v err=%v", disabledOverview, err)
	}

	// 2. Registering with enabled partner's code auto-binds customer to L1 PromotionBinding + PromotionBindingHistory.
	svc.bindReferral(customer.ID, overview.Code)
	bound, err := svc.repo.HasPromotionBinding(customer.ID)
	if err != nil || !bound {
		t.Fatalf("expected customer-1 bound to PromotionBinding, got bound=%v err=%v", bound, err)
	}
	var historyCount int64
	if err := db.Model(&model.PromotionBindingHistory{}).Where("user_id = ? AND partner_id = ? AND ends_at IS NULL", customer.ID, partner.ID).Count(&historyCount).Error; err != nil || historyCount != 1 {
		t.Fatalf("expected 1 open PromotionBindingHistory, got count=%d err=%v", historyCount, err)
	}

	// 3. Even if global referral is turned ON, customer bound to L1 partner must NOT double-trigger recharge credit commission.
	saveReferralTestSetting(t, db, ReferralSetting{Enabled: true, Mode: ReferralModeAll, CommissionRateBasisPoints: 1000})
	order := &model.PaymentOrder{
		ID:                  "pay-order-1",
		UserID:              customer.ID,
		Status:              model.PaymentOrderCredited,
		ProductKind:         model.TopupProductKindCredits,
		AmountFen:           10000,
		CreditsMicrocredits: 100_0000,
	}
	svc.grantReferralCommission(order)
	var commCount int64
	if err := db.Model(&model.ReferralCommission{}).Where("payment_order_id = ?", order.ID).Count(&commCount).Error; err != nil || commCount != 0 {
		t.Fatalf("expected 0 referral commissions for L1 partner customer, got %d err=%v", commCount, err)
	}

	// 4. Disabled partner's old invite link must NOT bind new users even when global referral is ON.
	if err := svc.repo.SavePromotionPartner(admin.ID, disabledPartner.ID, false, 1500, 1); err != nil {
		t.Fatalf("disable partner-2: %v", err)
	}
	svc.bindReferral(customer2.ID, disabledOverview.Code)
	bound2, _ := svc.repo.HasPromotionBinding(customer2.ID)
	if bound2 {
		t.Fatalf("disabled partner link must not create PromotionBinding")
	}
	if _, err := svc.repo.ReferralBindingByInvitee(customer2.ID); err == nil {
		t.Fatalf("disabled partner link must not fall back to ordinary ReferralBinding")
	}
}
