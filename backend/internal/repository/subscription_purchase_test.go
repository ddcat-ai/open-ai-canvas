package repository

import (
	"errors"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

func newSubscriptionPurchaseRepository(t *testing.T) (*Repository, *gorm.DB) {
	t.Helper()
	repo, db := newSubscriptionBillingRepository(t)
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{ID: "buyer", Username: "buyer"}).Error; err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return repo, db
}

func seedPurchasePlan(t *testing.T, db *gorm.DB, suffix string, price int64) (*model.SubscriptionPlan, *model.SubscriptionPlanSpec) {
	t.Helper()
	plan := &model.SubscriptionPlan{
		ID: "plan-" + suffix, Name: "Pro", Description: "Plan description",
		QuotaJSON: `{"monthly":{"enabled":true,"amountMicrocredits":10000000}}`,
	}
	spec := &model.SubscriptionPlanSpec{
		ID: "spec-" + suffix, PlanID: plan.ID, Name: "Month", PriceFen: price, ValidityDays: 30,
		PurchaseLimitType: string(model.PurchaseLimitTotal), PurchaseLimitCount: 1,
	}
	if err := db.Create(plan).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(spec).Error; err != nil {
		t.Fatal(err)
	}
	return plan, spec
}

func purchasePlanOrder(spec *model.SubscriptionPlanSpec, id string) *model.PaymentOrder {
	return &model.PaymentOrder{
		ID: id, UserID: "buyer", IdempotencyKey: "idem-" + id, MerchantOrderNo: "merchant-" + id,
		OrderKind: model.PaymentOrderKindPlan, PlanSpecID: spec.ID, ProductID: spec.PlanID,
		ProductName: "Pro Month", ProviderID: "test-provider", AmountFen: spec.PriceFen,
		Currency: "CNY", Status: model.PaymentOrderCreated, ExpiresAt: time.Now().Add(time.Hour),
	}
}

func TestSubscriptionPurchaseCountsPendingOrdersAndRetries(t *testing.T) {
	repo, db := newSubscriptionPurchaseRepository(t)
	_, spec := seedPurchasePlan(t, db, "paid", 3000)
	first := purchasePlanOrder(spec, "first")
	if _, created, err := repo.CreatePaymentOrder(first); err != nil || !created {
		t.Fatalf("first order created=%v err=%v", created, err)
	}
	retry := purchasePlanOrder(spec, "retry")
	retry.IdempotencyKey = first.IdempotencyKey
	existing, created, err := repo.CreatePaymentOrder(retry)
	if err != nil || created || existing.ID != first.ID {
		t.Fatalf("retry = %#v created=%v err=%v", existing, created, err)
	}
	if _, _, err := repo.CreatePaymentOrder(purchasePlanOrder(spec, "second")); !errors.Is(err, ErrPlanPurchaseLimitReached) {
		t.Fatalf("second unpaid order error=%v, want purchase limit", err)
	}
	if err := repo.MarkPaymentOrderClosed(first.ID, "CLOSED"); err != nil {
		t.Fatal(err)
	}
	if _, created, err := repo.CreatePaymentOrder(purchasePlanOrder(spec, "after-close")); err != nil || !created {
		t.Fatalf("order after close created=%v err=%v", created, err)
	}
}

func TestSubscriptionFreePurchaseIsIdempotentAndLimited(t *testing.T) {
	repo, db := newSubscriptionPurchaseRepository(t)
	plan, spec := seedPurchasePlan(t, db, "free", 0)
	request := SubscriptionGrantRequest{
		PlanID: plan.ID, SpecID: spec.ID, ValidityDays: 30, Source: model.SubscriptionSourcePurchase,
	}
	_, original, err := repo.GrantFreeSubscription("buyer", request, "same-key", "Free plan")
	if err != nil {
		t.Fatal(err)
	}
	_, repeated, err := repo.GrantFreeSubscription("buyer", request, "same-key", "Free plan")
	if err != nil || repeated.ID != original.ID || !repeated.ExpireAt.Equal(original.ExpireAt) {
		t.Fatalf("retry = %#v err=%v", repeated, err)
	}
	if _, _, err := repo.GrantFreeSubscription("buyer", request, "another-key", "Free plan"); !errors.Is(err, ErrPlanPurchaseLimitReached) {
		t.Fatalf("second free purchase error=%v, want purchase limit", err)
	}
	count, err := repo.CountPlanPurchases("buyer", spec.ID, nil)
	if err != nil || count != 1 {
		t.Fatalf("credited purchases=%d err=%v", count, err)
	}
}

func TestSubscriptionFreeConcurrentPurchasesCannotBypassLimit(t *testing.T) {
	repo, db := newSubscriptionPurchaseRepository(t)
	plan, spec := seedPurchasePlan(t, db, "free", 0)
	request := SubscriptionGrantRequest{
		PlanID: plan.ID, SpecID: spec.ID, ValidityDays: 30, Source: model.SubscriptionSourcePurchase,
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var group sync.WaitGroup
	for _, key := range []string{"first-key", "second-key"} {
		group.Add(1)
		go func(key string) {
			defer group.Done()
			<-start
			_, _, err := repo.GrantFreeSubscription("buyer", request, key, "Free plan")
			results <- err
		}(key)
	}
	close(start)
	group.Wait()
	close(results)
	var granted int
	for err := range results {
		if err == nil {
			granted++
		} else if !errors.Is(err, ErrPlanPurchaseLimitReached) {
			t.Fatalf("unexpected concurrent purchase error: %v", err)
		}
	}
	if granted != 1 {
		t.Fatalf("concurrent grants=%d, want 1", granted)
	}
}

func TestSubscriptionPendingPaymentProtectsFulfillment(t *testing.T) {
	for _, mutation := range []struct {
		name   string
		change func(*model.SubscriptionPlan, *model.SubscriptionPlanSpec) []model.SubscriptionPlanSpec
	}{
		{name: "delete-spec", change: func(_ *model.SubscriptionPlan, _ *model.SubscriptionPlanSpec) []model.SubscriptionPlanSpec {
			return nil
		}},
		{name: "price", change: func(_ *model.SubscriptionPlan, spec *model.SubscriptionPlanSpec) []model.SubscriptionPlanSpec {
			spec.PriceFen++
			return []model.SubscriptionPlanSpec{*spec}
		}},
		{name: "validity", change: func(_ *model.SubscriptionPlan, spec *model.SubscriptionPlanSpec) []model.SubscriptionPlanSpec {
			spec.ValidityDays = 1
			return []model.SubscriptionPlanSpec{*spec}
		}},
		{name: "quota", change: func(plan *model.SubscriptionPlan, spec *model.SubscriptionPlanSpec) []model.SubscriptionPlanSpec {
			plan.QuotaJSON = `{"monthly":{"enabled":true,"amountMicrocredits":1}}`
			return []model.SubscriptionPlanSpec{*spec}
		}},
		{name: "benefits", change: func(plan *model.SubscriptionPlan, spec *model.SubscriptionPlanSpec) []model.SubscriptionPlanSpec {
			plan.BenefitsJSON = `{"priorityLevel":2}`
			return []model.SubscriptionPlanSpec{*spec}
		}},
		{name: "scope", change: func(plan *model.SubscriptionPlan, spec *model.SubscriptionPlanSpec) []model.SubscriptionPlanSpec {
			plan.AllowedScopeJSON = `{"channelIds":["limited"]}`
			return []model.SubscriptionPlanSpec{*spec}
		}},
	} {
		t.Run(mutation.name, func(t *testing.T) {
			repo, db := newSubscriptionPurchaseRepository(t)
			plan, spec := seedPurchasePlan(t, db, "paid", 3000)
			order := purchasePlanOrder(spec, "pending")
			if _, _, err := repo.CreatePaymentOrder(order); err != nil {
				t.Fatal(err)
			}
			nextPlan, nextSpec := *plan, *spec
			specs := mutation.change(&nextPlan, &nextSpec)
			if err := repo.UpdateSubscriptionPlan(&nextPlan, specs); !errors.Is(err, ErrPlanPendingPayment) {
				t.Fatalf("pending edit error=%v, want pending-payment conflict", err)
			}
			evidence := PaymentEvidence{ProviderTradeNo: "paid-trade", AmountFen: order.AmountFen, Currency: "CNY"}
			completed, granted, err := repo.CompletePaymentOrder(order.ProviderID, order.MerchantOrderNo, evidence)
			if err != nil || !granted || completed.Status != model.PaymentOrderCredited {
				t.Fatalf("completion = %#v granted=%v err=%v", completed, granted, err)
			}
			sub, err := repo.ActiveUserSubscription("buyer")
			if err != nil || sub == nil || sub.ExpireAt.Sub(sub.StartAt) < 29*24*time.Hour {
				t.Fatalf("subscription = %#v err=%v", sub, err)
			}
			expireAt := sub.ExpireAt
			if _, granted, err := repo.CompletePaymentOrder(order.ProviderID, order.MerchantOrderNo, evidence); err != nil || granted {
				t.Fatalf("duplicate callback granted=%v err=%v", granted, err)
			}
			sub, err = repo.ActiveUserSubscription("buyer")
			if err != nil || !sub.ExpireAt.Equal(expireAt) {
				t.Fatalf("duplicate callback renewed subscription=%#v err=%v", sub, err)
			}
		})
	}
}

func TestSubscriptionPendingPaymentAllowsCopyEdits(t *testing.T) {
	repo, db := newSubscriptionPurchaseRepository(t)
	plan, spec := seedPurchasePlan(t, db, "paid", 3000)
	if _, _, err := repo.CreatePaymentOrder(purchasePlanOrder(spec, "pending")); err != nil {
		t.Fatal(err)
	}
	next := *plan
	next.Name, next.Description = "Renamed", "Updated description"
	next.AllowedScopeJSON = `{"channelIds":[],"channelModelIds":[]}`
	if err := repo.UpdateSubscriptionPlan(&next, []model.SubscriptionPlanSpec{*spec}); err != nil {
		t.Fatalf("copy-only edit: %v", err)
	}
}

func TestSubscriptionPendingPaymentProtectsPlanDeletion(t *testing.T) {
	repo, db := newSubscriptionPurchaseRepository(t)
	plan, spec := seedPurchasePlan(t, db, "paid", 3000)
	order := purchasePlanOrder(spec, "pending")
	if _, _, err := repo.CreatePaymentOrder(order); err != nil {
		t.Fatal(err)
	}
	if err := repo.SoftDeleteSubscriptionPlan(plan.ID); !errors.Is(err, ErrPlanPendingPayment) {
		t.Fatalf("pending deletion error=%v, want pending-payment conflict", err)
	}
	if err := repo.MarkPaymentOrderClosed(order.ID, "CLOSED"); err != nil {
		t.Fatal(err)
	}
	if err := repo.SoftDeleteSubscriptionPlan(plan.ID); err != nil {
		t.Fatalf("delete after confirmed close: %v", err)
	}
}

func TestSubscriptionPurchaseRejectsIdempotencyKeyForDifferentItems(t *testing.T) {
	repo, db := newSubscriptionPurchaseRepository(t)
	_, firstSpec := seedPurchasePlan(t, db, "first", 3000)
	_, secondSpec := seedPurchasePlan(t, db, "second", 4000)
	first := purchasePlanOrder(firstSpec, "first")
	if _, _, err := repo.CreatePaymentOrder(first); err != nil {
		t.Fatal(err)
	}
	second := purchasePlanOrder(secondSpec, "second")
	second.IdempotencyKey = first.IdempotencyKey
	if _, _, err := repo.CreatePaymentOrder(second); !errors.Is(err, ErrPaymentOrderStateConflict) {
		t.Fatalf("different specification idempotency error=%v, want conflict", err)
	}
}
