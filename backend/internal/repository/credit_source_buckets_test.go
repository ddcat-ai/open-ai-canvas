package repository

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func createCreditSourceAccount(t *testing.T, repo *Repository, userID string, gift, topup, legacy, image, video int64) {
	t.Helper()
	account := model.CreditAccount{
		UserID:                      userID,
		AvailableMicrocredits:       gift + topup + legacy,
		GiftAvailableMicrocredits:   gift,
		TopupAvailableMicrocredits:  topup,
		LegacyAvailableMicrocredits: legacy,
		ImageAvailableMicrocredits:  image,
		VideoAvailableMicrocredits:  video,
	}
	if err := repo.db.Create(&account).Error; err != nil {
		t.Fatalf("create credit account %s: %v", userID, err)
	}
}

func assertCreditSourceAccountByID(t *testing.T, repo *Repository, id string, want model.CreditAccount) {
	t.Helper()
	got, err := repo.CreditAccountByID(id)
	if err != nil {
		t.Fatalf("CreditAccountByID(%s): %v", id, err)
	}
	fields := []struct {
		name string
		got  int64
		want int64
	}{
		{"available", got.AvailableMicrocredits, want.AvailableMicrocredits},
		{"reserved", got.ReservedMicrocredits, want.ReservedMicrocredits},
		{"giftAvailable", got.GiftAvailableMicrocredits, want.GiftAvailableMicrocredits},
		{"giftReserved", got.GiftReservedMicrocredits, want.GiftReservedMicrocredits},
		{"topupAvailable", got.TopupAvailableMicrocredits, want.TopupAvailableMicrocredits},
		{"topupReserved", got.TopupReservedMicrocredits, want.TopupReservedMicrocredits},
		{"legacyAvailable", got.LegacyAvailableMicrocredits, want.LegacyAvailableMicrocredits},
		{"legacyReserved", got.LegacyReservedMicrocredits, want.LegacyReservedMicrocredits},
		{"imageAvailable", got.ImageAvailableMicrocredits, want.ImageAvailableMicrocredits},
		{"imageReserved", got.ImageReservedMicrocredits, want.ImageReservedMicrocredits},
		{"videoAvailable", got.VideoAvailableMicrocredits, want.VideoAvailableMicrocredits},
		{"videoReserved", got.VideoReservedMicrocredits, want.VideoReservedMicrocredits},
	}
	for _, field := range fields {
		if field.got != field.want {
			t.Fatalf("%s %s = %d, want %d; account=%+v", id, field.name, field.got, field.want, got)
		}
	}
	if got.GiftAvailableMicrocredits+got.TopupAvailableMicrocredits+got.LegacyAvailableMicrocredits != got.AvailableMicrocredits {
		t.Fatalf("%s available buckets do not sum to available: %+v", id, got)
	}
	if got.GiftReservedMicrocredits+got.TopupReservedMicrocredits+got.LegacyReservedMicrocredits != got.ReservedMicrocredits {
		t.Fatalf("%s reserved buckets do not sum to reserved: %+v", id, got)
	}
}

func assertCreditSourceAccount(t *testing.T, repo *Repository, userID string, want model.CreditAccount) {
	t.Helper()
	assertCreditSourceAccountByID(t, repo, model.PersonalCreditAccountID(userID), want)
}

func newCreditSourceTokenOrder(id, userID, capability, scene string, amount int64) *model.BillingOrder {
	return &model.BillingOrder{
		ID: id, UserID: userID, IdempotencyKey: "key-" + id,
		Capability: capability, Scene: scene, BillingMode: "token",
		AmountMicrocredits: amount, ReservedAmountMicrocredits: amount,
		OutputTokenPriceMicrocredits: 1_000_000, MultiplierBasisPoints: 10_000,
		Status: model.BillingStatusReserved,
	}
}

func settleCreditSourceTokenOrder(t *testing.T, repo *Repository, orderID string, outputTokens int64) {
	t.Helper()
	if err := repo.db.Create(&model.ApiCallLog{
		ID: "call-" + orderID, BillingOrderID: orderID, RequestKind: "generate", Billable: true,
		Status: model.ApiCallStatusSucceeded, UsageAvailable: true, OutputTokens: outputTokens,
	}).Error; err != nil {
		t.Fatalf("create ApiCallLog for %s: %v", orderID, err)
	}
	if err := repo.SettleBillingOrder(orderID, "provider-"+orderID); err != nil {
		t.Fatalf("SettleBillingOrder(%s): %v", orderID, err)
	}
}

func TestCreditSourceReserveConsumeAndReleaseGiftFirst(t *testing.T) {
	db := newBillingTerminalDB(t, "sqlite")
	repo := New(db)
	createCreditSourceAccount(t, repo, "user-consume", 30, 100, 0, 0, 0)

	order := newCreditSourceTokenOrder("order-consume", "user-consume", "text", "text", 50)
	if err := repo.ReserveBillingOrder(order); err != nil {
		t.Fatalf("ReserveBillingOrder(): %v", err)
	}
	if order.GiftReservedMicrocredits != 30 || order.TopupReservedMicrocredits != 20 || order.LegacyReservedMicrocredits != 0 {
		t.Fatalf("order reserved split = %+v", order)
	}
	assertCreditSourceAccount(t, repo, "user-consume", model.CreditAccount{
		AvailableMicrocredits:       80,
		ReservedMicrocredits:        50,
		GiftAvailableMicrocredits:   0,
		GiftReservedMicrocredits:    30,
		TopupAvailableMicrocredits:  80,
		TopupReservedMicrocredits:   20,
		LegacyAvailableMicrocredits: 0,
		LegacyReservedMicrocredits:  0,
	})

	settleCreditSourceTokenOrder(t, repo, order.ID, 35)
	var settled model.BillingOrder
	if err := db.First(&settled, "id = ?", order.ID).Error; err != nil {
		t.Fatal(err)
	}
	if settled.Status != model.BillingStatusSettled || settled.ActualAmountMicrocredits != 35 || settled.RefundedAmountMicrocredits != 15 {
		t.Fatalf("settled order = %+v", settled)
	}
	assertCreditSourceAccount(t, repo, "user-consume", model.CreditAccount{
		AvailableMicrocredits:       95,
		ReservedMicrocredits:        0,
		GiftAvailableMicrocredits:   0,
		GiftReservedMicrocredits:    0,
		TopupAvailableMicrocredits:  95,
		TopupReservedMicrocredits:   0,
		LegacyAvailableMicrocredits: 0,
		LegacyReservedMicrocredits:  0,
	})
}

func TestCreditSourceFullCancelRestoresOriginalBucketsIdempotently(t *testing.T) {
	db := newBillingTerminalDB(t, "sqlite")
	repo := New(db)
	createCreditSourceAccount(t, repo, "user-cancel", 30, 100, 0, 0, 0)

	order := newCreditSourceTokenOrder("order-cancel", "user-cancel", "text", "text", 50)
	if err := repo.ReserveBillingOrder(order); err != nil {
		t.Fatalf("ReserveBillingOrder(): %v", err)
	}
	for range 2 {
		if err := repo.RefundBillingOrder(order.ID, "cancel"); err != nil {
			t.Fatalf("RefundBillingOrder(): %v", err)
		}
	}
	assertCreditSourceAccount(t, repo, "user-cancel", model.CreditAccount{
		AvailableMicrocredits:       130,
		ReservedMicrocredits:        0,
		GiftAvailableMicrocredits:   30,
		GiftReservedMicrocredits:    0,
		TopupAvailableMicrocredits:  100,
		TopupReservedMicrocredits:   0,
		LegacyAvailableMicrocredits: 0,
		LegacyReservedMicrocredits:  0,
	})
	var refunds int64
	if err := db.Model(&model.CreditLedgerEntry{}).Where("billing_order_id = ? AND type = ?", order.ID, model.CreditLedgerRefund).Count(&refunds).Error; err != nil || refunds != 1 {
		t.Fatalf("refund ledger count = %d, error = %v", refunds, err)
	}
}

func TestCreditSourcePureSourcesAndCapabilityPoolBoundaries(t *testing.T) {
	t.Run("gift-only rejects shortfall and settles partial", func(t *testing.T) {
		db := newBillingTerminalDB(t, "sqlite")
		repo := New(db)
		createCreditSourceAccount(t, repo, "user-gift", 30, 0, 0, 0, 0)
		if err := repo.ReserveBillingOrder(newCreditSourceTokenOrder("order-gift-too-large", "user-gift", "text", "text", 50)); !errors.Is(err, ErrInsufficientCredits) {
			t.Fatalf("oversized reserve error = %v, want ErrInsufficientCredits", err)
		}
		assertCreditSourceAccount(t, repo, "user-gift", model.CreditAccount{AvailableMicrocredits: 30, GiftAvailableMicrocredits: 30})

		order := newCreditSourceTokenOrder("order-gift-ok", "user-gift", "text", "text", 30)
		if err := repo.ReserveBillingOrder(order); err != nil {
			t.Fatalf("ReserveBillingOrder(): %v", err)
		}
		if order.GiftReservedMicrocredits != 30 || order.TopupReservedMicrocredits != 0 || order.LegacyReservedMicrocredits != 0 {
			t.Fatalf("order reserved split = %+v", order)
		}
		settleCreditSourceTokenOrder(t, repo, order.ID, 10)
		assertCreditSourceAccount(t, repo, "user-gift", model.CreditAccount{AvailableMicrocredits: 20, GiftAvailableMicrocredits: 20})
	})

	t.Run("topup-only settles and refunds remain topup", func(t *testing.T) {
		db := newBillingTerminalDB(t, "sqlite")
		repo := New(db)
		createCreditSourceAccount(t, repo, "user-topup", 0, 100, 0, 0, 0)
		order := newCreditSourceTokenOrder("order-topup", "user-topup", "text", "text", 40)
		if err := repo.ReserveBillingOrder(order); err != nil {
			t.Fatalf("ReserveBillingOrder(): %v", err)
		}
		if order.TopupReservedMicrocredits != 40 || order.GiftReservedMicrocredits != 0 || order.LegacyReservedMicrocredits != 0 {
			t.Fatalf("order reserved split = %+v", order)
		}
		settleCreditSourceTokenOrder(t, repo, order.ID, 25)
		assertCreditSourceAccount(t, repo, "user-topup", model.CreditAccount{AvailableMicrocredits: 75, TopupAvailableMicrocredits: 75})
	})

	t.Run("video order cannot use image-only pool and keeps general source split", func(t *testing.T) {
		db := newBillingTerminalDB(t, "sqlite")
		repo := New(db)
		createCreditSourceAccount(t, repo, "user-video", 30, 100, 0, 300, 0)
		order := newCreditSourceTokenOrder("order-video-boundary", "user-video", "video", "image_to_video", 50)
		if err := repo.ReserveBillingOrder(order); err != nil {
			t.Fatalf("ReserveBillingOrder(): %v", err)
		}
		if order.ImageReservedMicrocredits != 0 || order.GiftReservedMicrocredits != 30 || order.TopupReservedMicrocredits != 20 {
			t.Fatalf("video order reserved split = %+v", order)
		}
		settleCreditSourceTokenOrder(t, repo, order.ID, 35)
		assertCreditSourceAccount(t, repo, "user-video", model.CreditAccount{
			AvailableMicrocredits:      95,
			ImageAvailableMicrocredits: 300,
			TopupAvailableMicrocredits: 95,
		})
	})

	t.Run("image order drains image pool before general gift then topup", func(t *testing.T) {
		db := newBillingTerminalDB(t, "sqlite")
		repo := New(db)
		createCreditSourceAccount(t, repo, "user-image", 30, 100, 0, 100, 0)
		order := newCreditSourceTokenOrder("order-image-boundary", "user-image", "image", "image", 120)
		if err := repo.ReserveBillingOrder(order); err != nil {
			t.Fatalf("ReserveBillingOrder(): %v", err)
		}
		if order.ImageReservedMicrocredits != 100 || order.GiftReservedMicrocredits != 20 || order.TopupReservedMicrocredits != 0 {
			t.Fatalf("image order reserved split = %+v", order)
		}
		settleCreditSourceTokenOrder(t, repo, order.ID, 110)
		assertCreditSourceAccount(t, repo, "user-image", model.CreditAccount{
			AvailableMicrocredits:      120,
			GiftAvailableMicrocredits:  20,
			TopupAvailableMicrocredits: 100,
			ImageAvailableMicrocredits: 0,
		})
	})
}

func TestCreditSourcePartialSettlementAndSupplement(t *testing.T) {
	t.Run("supplement draws from remaining topup source", func(t *testing.T) {
		db := newBillingTerminalDB(t, "sqlite")
		repo := New(db)
		createCreditSourceAccount(t, repo, "user-supp-topup", 30, 100, 0, 0, 0)
		order := newCreditSourceTokenOrder("order-supp-topup", "user-supp-topup", "text", "text", 50)
		if err := repo.ReserveBillingOrder(order); err != nil {
			t.Fatalf("ReserveBillingOrder(): %v", err)
		}
		settleCreditSourceTokenOrder(t, repo, order.ID, 60)
		assertCreditSourceAccount(t, repo, "user-supp-topup", model.CreditAccount{
			AvailableMicrocredits:      70,
			TopupAvailableMicrocredits: 70,
		})
		var entry model.CreditLedgerEntry
		if err := db.First(&entry, "billing_order_id = ? AND type = ?", order.ID, model.CreditLedgerConsume).Error; err != nil {
			t.Fatal(err)
		}
		if entry.AmountMicrocredits != -60 || entry.AvailableDeltaMicrocredits != -10 || entry.ReservedDeltaMicrocredits != -50 {
			t.Fatalf("consume ledger = %+v", entry)
		}
	})

	t.Run("supplement draws from remaining gift source first", func(t *testing.T) {
		db := newBillingTerminalDB(t, "sqlite")
		repo := New(db)
		createCreditSourceAccount(t, repo, "user-supp-gift", 100, 50, 0, 0, 0)
		order := newCreditSourceTokenOrder("order-supp-gift", "user-supp-gift", "text", "text", 50)
		if err := repo.ReserveBillingOrder(order); err != nil {
			t.Fatalf("ReserveBillingOrder(): %v", err)
		}
		if order.GiftReservedMicrocredits != 50 {
			t.Fatalf("order reserved split = %+v", order)
		}
		settleCreditSourceTokenOrder(t, repo, order.ID, 80)
		assertCreditSourceAccount(t, repo, "user-supp-gift", model.CreditAccount{
			AvailableMicrocredits:      70,
			GiftAvailableMicrocredits:  20,
			TopupAvailableMicrocredits: 50,
		})
	})
}

func TestCreditSourcePaymentAndMembershipBucketsWithDuplicateCallback(t *testing.T) {
	db := newBillingTerminalDB(t, "sqlite")
	if err := db.AutoMigrate(&model.User{}, &model.PaymentOrder{}); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	if err := db.Create(&model.User{ID: "buyer", Username: "buyer"}).Error; err != nil {
		t.Fatal(err)
	}
	topupOrder := model.PaymentOrder{
		ID: "payment-source-topup", UserID: "buyer", IdempotencyKey: "payment-source-topup", MerchantOrderNo: "payment-source-topup",
		ProductID: "product-topup", ProductName: "100 积分", ProviderID: "wechat-native", PluginID: "plugin-topup",
		AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY", CreditsMicrocredits: 100,
		Status: model.PaymentOrderPending, ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := db.Create(&topupOrder).Error; err != nil {
		t.Fatal(err)
	}
	topupEvidence := PaymentEvidence{ProviderTradeNo: "trade-topup-1", ProviderStatus: "SUCCESS", AmountFen: 100, Currency: "CNY", PaidAt: time.Now()}
	for attempt := range 2 {
		_, granted, err := repo.CompletePaymentOrder(topupOrder.ProviderID, topupOrder.MerchantOrderNo, topupEvidence)
		if err != nil {
			t.Fatalf("CompletePaymentOrder(topup attempt %d): %v", attempt, err)
		}
		if granted != (attempt == 0) {
			t.Fatalf("topup attempt %d granted = %v", attempt, granted)
		}
	}
	assertCreditSourceAccount(t, repo, "buyer", model.CreditAccount{AvailableMicrocredits: 100, TopupAvailableMicrocredits: 100})

	membershipOrder := model.PaymentOrder{
		ID: "payment-source-vip", UserID: "buyer", IdempotencyKey: "payment-source-vip", MerchantOrderNo: "payment-source-vip",
		ProductID: "product-vip", ProductName: "会员赠送", ProductKind: model.TopupProductKindMembership,
		ProviderID: "wechat-native", PluginID: "plugin-vip",
		AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY", CreditsMicrocredits: 30,
		Status: model.PaymentOrderPending, MembershipTerms: model.MembershipTerms{MembershipGroup: "vip", MembershipDays: 7},
	}
	if err := db.Create(&membershipOrder).Error; err != nil {
		t.Fatal(err)
	}
	membershipEvidence := PaymentEvidence{ProviderTradeNo: "trade-vip-1", ProviderStatus: "SUCCESS", AmountFen: 100, Currency: "CNY", PaidAt: time.Now()}
	for attempt := range 2 {
		_, granted, err := repo.CompletePaymentOrder(membershipOrder.ProviderID, membershipOrder.MerchantOrderNo, membershipEvidence)
		if err != nil {
			t.Fatalf("CompletePaymentOrder(membership attempt %d): %v", attempt, err)
		}
		if granted != (attempt == 0) {
			t.Fatalf("membership attempt %d granted = %v", attempt, granted)
		}
	}
	assertCreditSourceAccount(t, repo, "buyer", model.CreditAccount{
		AvailableMicrocredits:      130,
		GiftAvailableMicrocredits:  30,
		TopupAvailableMicrocredits: 100,
	})
}

func TestCreditSourceRewardsRedeemAndAdminAdjustmentBuckets(t *testing.T) {
	db := newBillingTerminalDB(t, "sqlite")
	if err := db.AutoMigrate(&model.ReferralCommission{}, &model.RedeemBatch{}, &model.RedeemCode{}); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	for _, grant := range []struct {
		entryType model.CreditLedgerType
		amount    int64
		key       string
	}{
		{model.CreditLedgerSignupBonus, 20, "signup:u"},
		{model.CreditLedgerCheckinBonus, 5, "checkin:u:2026-12-23"},
	} {
		if _, granted, err := repo.GrantCreditsOnce("u", grant.entryType, grant.amount, grant.key, string(grant.entryType)); err != nil || !granted {
			t.Fatalf("GrantCreditsOnce(%s): granted=%v err=%v", grant.entryType, granted, err)
		}
	}
	if _, granted, err := repo.GrantCreditsOnce("u", model.CreditLedgerSignupBonus, 20, "signup:u", "dup"); err != nil || granted {
		t.Fatalf("duplicate GrantCreditsOnce: granted=%v err=%v", granted, err)
	}

	commission := &model.ReferralCommission{ID: "rc-1", InviterUserID: "u", InviteeUserID: "invitee", PaymentOrderID: "pay-1", CommissionMicrocredits: 15}
	if granted, err := repo.GrantReferralCommission(commission, "referral bonus"); err != nil || !granted {
		t.Fatalf("GrantReferralCommission: granted=%v err=%v", granted, err)
	}
	duplicate := &model.ReferralCommission{ID: "rc-2", InviterUserID: "u", InviteeUserID: "invitee", PaymentOrderID: "pay-1", CommissionMicrocredits: 15}
	if granted, err := repo.GrantReferralCommission(duplicate, "referral bonus"); err != nil || granted {
		t.Fatalf("duplicate GrantReferralCommission: granted=%v err=%v", granted, err)
	}

	seedRedeemCodeWithCapability(t, repo, "batch-source-all", "code-source-all", "hash-source-all", model.RedeemCapabilityAll, 30)
	if _, err := repo.RedeemCode("u", "hash-source-all", "127.0.0.1"); err != nil {
		t.Fatalf("RedeemCode(all): %v", err)
	}
	seedRedeemCodeWithCapability(t, repo, "batch-source-image", "code-source-image", "hash-source-image", model.RedeemCapabilityImage, 100)
	if _, err := repo.RedeemCode("u", "hash-source-image", "127.0.0.1"); err != nil {
		t.Fatalf("RedeemCode(image): %v", err)
	}

	if _, err := repo.AdjustCredits("u", "admin", 40, "manual grant"); err != nil {
		t.Fatalf("AdjustCredits(+40): %v", err)
	}
	if _, err := repo.AdjustCredits("u", "admin", -10, "manual deduct"); err != nil {
		t.Fatalf("AdjustCredits(-10): %v", err)
	}
	if _, err := repo.AdjustCredits("u", "admin", -1000, "too much"); !errors.Is(err, ErrInsufficientCredits) {
		t.Fatalf("oversized AdjustCredits error = %v, want ErrInsufficientCredits", err)
	}

	// gift: 20+5+15-10 = 30; legacy: 30+40 = 70; image-only redeem stays separate.
	assertCreditSourceAccount(t, repo, "u", model.CreditAccount{
		AvailableMicrocredits:       100,
		GiftAvailableMicrocredits:   30,
		TopupAvailableMicrocredits:  0,
		LegacyAvailableMicrocredits: 70,
		ImageAvailableMicrocredits:  100,
	})
}

func TestCreditSourceLegacyAccountAndInFlightOrdersSettleConservatively(t *testing.T) {
	db := newBillingTerminalDB(t, "sqlite")
	repo := New(db)
	legacy := model.CreditAccount{
		UserID:                "user-legacy",
		AvailableMicrocredits: 200, ReservedMicrocredits: 100,
		LegacyAvailableMicrocredits: 200, LegacyReservedMicrocredits: 100,
	}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	for _, order := range []*model.BillingOrder{
		{
			ID: "legacy-order-migrated", UserID: "user-legacy", IdempotencyKey: "legacy-order-migrated",
			Capability: "text", Scene: "text", BillingMode: "token", AmountMicrocredits: 50, ReservedAmountMicrocredits: 50,
			OutputTokenPriceMicrocredits: 1_000_000, MultiplierBasisPoints: 10_000, Status: model.BillingStatusRunning,
			LegacyReservedMicrocredits: 50,
		},
		{
			ID: "legacy-order-residual", UserID: "user-legacy", IdempotencyKey: "legacy-order-residual",
			Capability: "text", Scene: "text", BillingMode: "token", AmountMicrocredits: 50, ReservedAmountMicrocredits: 50,
			OutputTokenPriceMicrocredits: 1_000_000, MultiplierBasisPoints: 10_000, Status: model.BillingStatusRunning,
		},
	} {
		if err := db.Create(order).Error; err != nil {
			t.Fatal(err)
		}
	}
	settleCreditSourceTokenOrder(t, repo, "legacy-order-migrated", 35)
	settleCreditSourceTokenOrder(t, repo, "legacy-order-residual", 10)
	assertCreditSourceAccount(t, repo, "user-legacy", model.CreditAccount{
		AvailableMicrocredits:       255,
		ReservedMicrocredits:        0,
		LegacyAvailableMicrocredits: 255,
		LegacyReservedMicrocredits:  0,
	})
}

func TestCreditSourceTeamTransfersUseLegacyBucket(t *testing.T) {
	repo, db := newTeamWalletTestRepo(t)
	if err := db.Model(&model.CreditAccount{}).Where("id = ?", model.PersonalCreditAccountID("owner")).Updates(map[string]any{
		"gift_available_microcredits":   30,
		"topup_available_microcredits":  170,
		"legacy_available_microcredits": 1800,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repo.TransferTeamCredits("owner", "team", "", "fund", 50, "fund-buckets"); err != nil {
		t.Fatalf("fund: %v", err)
	}
	assertCreditSourceAccountByID(t, repo, model.PersonalCreditAccountID("owner"), model.CreditAccount{
		AvailableMicrocredits:       1950,
		TopupAvailableMicrocredits:  150,
		LegacyAvailableMicrocredits: 1800,
	})
	assertCreditSourceAccountByID(t, repo, model.TeamPoolCreditAccountID("team"), model.CreditAccount{
		AvailableMicrocredits:       50,
		LegacyAvailableMicrocredits: 50,
	})
	if _, err := repo.TransferTeamCredits("owner", "team", "", "withdraw", 20, "withdraw-buckets"); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	assertCreditSourceAccountByID(t, repo, model.PersonalCreditAccountID("owner"), model.CreditAccount{
		AvailableMicrocredits:       1970,
		TopupAvailableMicrocredits:  150,
		LegacyAvailableMicrocredits: 1820,
	})
	assertCreditSourceAccountByID(t, repo, model.TeamPoolCreditAccountID("team"), model.CreditAccount{
		AvailableMicrocredits:       30,
		LegacyAvailableMicrocredits: 30,
	})
	if _, err := repo.TransferTeamCredits("owner", "team", "member-1", "allocate", 10, "allocate-buckets"); err != nil {
		t.Fatalf("allocate: %v", err)
	}
	assertCreditSourceAccountByID(t, repo, model.TeamPoolCreditAccountID("team"), model.CreditAccount{
		AvailableMicrocredits:       20,
		LegacyAvailableMicrocredits: 20,
	})
	assertCreditSourceAccountByID(t, repo, model.TeamMemberCreditAccountID("member-1"), model.CreditAccount{
		AvailableMicrocredits:       10,
		LegacyAvailableMicrocredits: 10,
	})
}

func TestCreditSourceConcurrentReservationsKeepBucketInvariant(t *testing.T) {
	db := newBillingTerminalDB(t, "sqlite")
	repo := New(db)
	createCreditSourceAccount(t, repo, "user-race", 30, 100, 0, 0, 0)

	const workers = 10
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for index := range workers {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			order := newCreditSourceTokenOrder(fmt.Sprintf("race-order-%d", index), "user-race", "text", "text", 30)
			err := repo.ReserveBillingOrder(order)
			if err == nil || errors.Is(err, ErrInsufficientCredits) {
				errs <- err
				return
			}
			errs <- fmt.Errorf("unexpected error: %w", err)
		}(index)
	}
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
			continue
		}
		if errors.Is(err, ErrInsufficientCredits) {
			continue
		}
		t.Fatal(err)
	}
	if successes != 4 {
		t.Fatalf("successful reservations = %d, want 4", successes)
	}
	assertCreditSourceAccount(t, repo, "user-race", model.CreditAccount{
		AvailableMicrocredits:      10,
		ReservedMicrocredits:       120,
		GiftAvailableMicrocredits:  0,
		GiftReservedMicrocredits:   30,
		TopupAvailableMicrocredits: 10,
		TopupReservedMicrocredits:  90,
	})
	var orders []model.BillingOrder
	if err := db.Where("user_id = ?", "user-race").Find(&orders).Error; err != nil {
		t.Fatal(err)
	}
	if len(orders) != 4 {
		t.Fatalf("order count = %d, want 4", len(orders))
	}
	var reservedSum int64
	for _, order := range orders {
		if order.GiftReservedMicrocredits+order.TopupReservedMicrocredits+order.LegacyReservedMicrocredits != order.ReservedAmountMicrocredits {
			t.Fatalf("order bucket sum mismatch: %+v", order)
		}
		reservedSum += order.ReservedAmountMicrocredits
	}
	if reservedSum != 120 {
		t.Fatalf("reserved order total = %d, want 120", reservedSum)
	}
}

func TestCreditSourceOverdrawnGeneralAgentSplitsNetAndDedicatedPool(t *testing.T) {
	db := newBillingTerminalDB(t, "sqlite")
	if err := db.AutoMigrate(&model.User{}, &model.PaymentOrder{}); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	if err := db.Create(&model.User{ID: "user-overdrawn-agent", Username: "user-overdrawn-agent"}).Error; err != nil {
		t.Fatal(err)
	}
	// 旧 Token 透支 60，另有 100 图片专享余额。
	if err := db.Create(&model.CreditAccount{
		UserID: "user-overdrawn-agent", AvailableMicrocredits: -60,
		LegacyAvailableMicrocredits: -60, ImageAvailableMicrocredits: 100,
	}).Error; err != nil {
		t.Fatal(err)
	}
	payment := model.PaymentOrder{
		ID: "payment-overdrawn-agent", UserID: "user-overdrawn-agent", IdempotencyKey: "payment-overdrawn-agent", MerchantOrderNo: "payment-overdrawn-agent",
		ProductID: "product-topup", ProductName: "100 积分", ProviderID: "wechat-native", PluginID: "plugin-topup",
		AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY", CreditsMicrocredits: 100,
		Status: model.PaymentOrderPending, ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := db.Create(&payment).Error; err != nil {
		t.Fatal(err)
	}
	evidence := PaymentEvidence{ProviderTradeNo: "trade-overdrawn-agent", ProviderStatus: "SUCCESS", AmountFen: 100, Currency: "CNY", PaidAt: time.Now()}
	if _, granted, err := repo.CompletePaymentOrder(payment.ProviderID, payment.MerchantOrderNo, evidence); err != nil || !granted {
		t.Fatalf("CompletePaymentOrder: granted=%v err=%v", granted, err)
	}
	// 充值 100 记入 topup，通用净额为 40。
	assertCreditSourceAccount(t, repo, "user-overdrawn-agent", model.CreditAccount{
		AvailableMicrocredits:       40,
		TopupAvailableMicrocredits:  100,
		LegacyAvailableMicrocredits: -60,
		ImageAvailableMicrocredits:  100,
	})

	order := newCreditSourceTokenOrder("order-overdrawn-agent", "user-overdrawn-agent", "text", "cloud_agent_step", 50)
	if err := repo.ReserveBillingOrder(order); err != nil {
		t.Fatalf("ReserveBillingOrder(): %v", err)
	}
	// 通用只能出 40，剩下 10 由图片专享池补足，而不是通用硬扣 50 后被拒。
	if order.GiftReservedMicrocredits != 0 || order.TopupReservedMicrocredits != 40 || order.LegacyReservedMicrocredits != 0 ||
		order.ImageReservedMicrocredits != 10 || order.VideoReservedMicrocredits != 0 {
		t.Fatalf("overdrawn agent reserved split = %+v", order)
	}
	assertCreditSourceAccount(t, repo, "user-overdrawn-agent", model.CreditAccount{
		ReservedMicrocredits:        40,
		TopupAvailableMicrocredits:  60,
		TopupReservedMicrocredits:   40,
		LegacyAvailableMicrocredits: -60,
		ImageAvailableMicrocredits:  90,
		ImageReservedMicrocredits:   10,
	})

	settleCreditSourceTokenOrder(t, repo, order.ID, 50)
	var settled model.BillingOrder
	if err := db.First(&settled, "id = ?", order.ID).Error; err != nil {
		t.Fatal(err)
	}
	if settled.Status != model.BillingStatusSettled || settled.ActualAmountMicrocredits != 50 {
		t.Fatalf("settled overdrawn agent order = %+v", settled)
	}
	assertCreditSourceAccount(t, repo, "user-overdrawn-agent", model.CreditAccount{
		TopupAvailableMicrocredits:  60,
		LegacyAvailableMicrocredits: -60,
		ImageAvailableMicrocredits:  90,
	})
}

func TestCreditSourcePerSecondSupplementRejectsOverdrawnGeneralNet(t *testing.T) {
	db := newBillingTerminalDB(t, "sqlite")
	repo := New(db)
	// 通用净额 10（topup 70 抵消 legacy -60）；预扣后净额为零。
	createCreditSourceAccount(t, repo, "user-second-overdrawn", 0, 70, -60, 0, 0)
	order := &model.BillingOrder{
		ID: "order-second-overdrawn", UserID: "user-second-overdrawn", IdempotencyKey: "key-order-second-overdrawn",
		Capability: "audio", Scene: "audio", BillingMode: "per_second",
		UnitPriceMicrocredits: 1, MultiplierBasisPoints: 10_000,
		Quantity: 10, AmountMicrocredits: 10, ReservedAmountMicrocredits: 10,
		Status: model.BillingStatusReserved,
	}
	if err := repo.ReserveBillingOrder(order); err != nil {
		t.Fatalf("ReserveBillingOrder(): %v", err)
	}
	assertCreditSourceAccount(t, repo, "user-second-overdrawn", model.CreditAccount{
		ReservedMicrocredits:        10,
		TopupAvailableMicrocredits:  60,
		TopupReservedMicrocredits:   10,
		LegacyAvailableMicrocredits: -60,
	})
	// 实际 20 秒需补扣 10；通用净额已清零，不可透支的按秒结算必须拒绝并整体回滚。
	if err := repo.SettleBillingOrderWithAudioDuration(order.ID, "provider-second-overdrawn", 20_000); !errors.Is(err, ErrInsufficientCredits) {
		t.Fatalf("per-second supplement error = %v, want ErrInsufficientCredits", err)
	}
	assertCreditSourceAccount(t, repo, "user-second-overdrawn", model.CreditAccount{
		ReservedMicrocredits:        10,
		TopupAvailableMicrocredits:  60,
		TopupReservedMicrocredits:   10,
		LegacyAvailableMicrocredits: -60,
	})
	var reloaded model.BillingOrder
	if err := db.First(&reloaded, "id = ?", order.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.Status != model.BillingStatusReserved || reloaded.ActualAmountMicrocredits != 0 {
		t.Fatalf("failed per-second settlement mutated order = %+v", reloaded)
	}
}

func TestCreditSourceAdminAdjustmentRepaysOverdraftWithinNetLimit(t *testing.T) {
	db := newBillingTerminalDB(t, "sqlite")
	repo := New(db)
	createCreditSourceAccount(t, repo, "user-admin-overdrawn", 0, 0, -100, 0, 0)

	account, err := repo.AdjustCredits("user-admin-overdrawn", "admin", 30, "还款 30")
	if err != nil {
		t.Fatalf("AdjustCredits(+30): %v", err)
	}
	if account.AvailableMicrocredits != -70 || account.LegacyAvailableMicrocredits != -70 {
		t.Fatalf("after +30 account = %+v", account)
	}
	var grant model.CreditLedgerEntry
	if err := db.First(&grant, "user_id = ? AND type = ? AND amount_microcredits = ?", "user-admin-overdrawn", model.CreditLedgerAdminGrant, 30).Error; err != nil {
		t.Fatal(err)
	}
	if grant.AvailableDeltaMicrocredits != 30 || grant.AvailableAfterMicrocredits != -70 {
		t.Fatalf("repayment ledger = %+v", grant)
	}
	// 仍为负余额时，负向调账继续被限制。
	if _, err := repo.AdjustCredits("user-admin-overdrawn", "admin", -30, "仍为透支状态"); !errors.Is(err, ErrInsufficientCredits) {
		t.Fatalf("negative adjust while overdrawn error = %v, want ErrInsufficientCredits", err)
	}

	account, err = repo.AdjustCredits("user-admin-overdrawn", "admin", 100, "继续还款")
	if err != nil {
		t.Fatalf("AdjustCredits(+100): %v", err)
	}
	if account.AvailableMicrocredits != 30 || account.LegacyAvailableMicrocredits != 30 {
		t.Fatalf("after +100 account = %+v", account)
	}
	account, err = repo.AdjustCredits("user-admin-overdrawn", "admin", -20, "负向调整")
	if err != nil {
		t.Fatalf("AdjustCredits(-20): %v", err)
	}
	if account.AvailableMicrocredits != 10 || account.LegacyAvailableMicrocredits != 10 {
		t.Fatalf("after -20 account = %+v", account)
	}
	if _, err := repo.AdjustCredits("user-admin-overdrawn", "admin", -50, "超过可用净额"); !errors.Is(err, ErrInsufficientCredits) {
		t.Fatalf("negative adjust beyond available error = %v, want ErrInsufficientCredits", err)
	}
	assertCreditSourceAccount(t, repo, "user-admin-overdrawn", model.CreditAccount{
		AvailableMicrocredits:       10,
		LegacyAvailableMicrocredits: 10,
	})
}

func TestCreditSourceTeamTransferRejectsBeyondOverdrawnGeneralNet(t *testing.T) {
	repo, db := newTeamWalletTestRepo(t)
	if err := db.Model(&model.CreditAccount{}).Where("id = ?", model.PersonalCreditAccountID("owner")).Updates(map[string]any{
		"available_microcredits":        40,
		"topup_available_microcredits":  100,
		"legacy_available_microcredits": -60,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repo.TransferTeamCredits("owner", "team", "", "fund", 50, "fund-overdrawn-net"); !errors.Is(err, ErrInsufficientCredits) {
		t.Fatalf("overdrawn fund error = %v, want ErrInsufficientCredits", err)
	}
	// 失败划转整体回滚，不留下转账记录。
	assertCreditSourceAccountByID(t, repo, model.PersonalCreditAccountID("owner"), model.CreditAccount{
		AvailableMicrocredits:       40,
		TopupAvailableMicrocredits:  100,
		LegacyAvailableMicrocredits: -60,
	})
	var transfers int64
	if err := db.Model(&model.CreditTransfer{}).Count(&transfers).Error; err != nil || transfers != 0 {
		t.Fatalf("failed transfer rows = %d, err = %v", transfers, err)
	}

	if _, err := repo.TransferTeamCredits("owner", "team", "", "fund", 40, "fund-overdrawn-net-exact"); err != nil {
		t.Fatalf("fund 40: %v", err)
	}
	assertCreditSourceAccountByID(t, repo, model.PersonalCreditAccountID("owner"), model.CreditAccount{
		TopupAvailableMicrocredits:  60,
		LegacyAvailableMicrocredits: -60,
	})
	assertCreditSourceAccountByID(t, repo, model.TeamPoolCreditAccountID("team"), model.CreditAccount{
		AvailableMicrocredits:       40,
		LegacyAvailableMicrocredits: 40,
	})
}
