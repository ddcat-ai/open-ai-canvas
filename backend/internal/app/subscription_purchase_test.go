package app

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newSubscriptionPurchaseService(t *testing.T) (*Service, *gorm.DB, *model.User, *model.User) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+newID()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&model.User{}, &model.SystemSetting{}, &model.AdminAuditEvent{}, &model.PaymentOrder{},
		&model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.SubscriptionPlan{},
		&model.SubscriptionPlanSpec{}, &model.UserSubscription{}, &model.SubscriptionQuotaGrant{},
	); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	admin := &model.User{ID: "admin", Username: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	buyer := &model.User{ID: "buyer", Username: "buyer", Role: model.UserRoleUser, Status: model.UserStatusActive}
	for _, user := range []*model.User{admin, buyer} {
		if err := db.Create(user).Error; err != nil {
			t.Fatal(err)
		}
	}
	return &Service{repo: repository.New(db)}, db, admin, buyer
}

func purchasePlanRequest(price int64) SubscriptionPlanRequest {
	return SubscriptionPlanRequest{
		Name: "Pro", Description: "Plan description",
		Quota: model.PlanQuotaConfig{Monthly: model.PlanQuotaPeriodConfig{Enabled: true, AmountMicrocredits: 10_000_000}},
		Specs: []SubscriptionSpecRequest{{
			Name: "Month", PriceFen: price, ValidityDays: 30,
			PurchaseLimitType: string(model.PurchaseLimitTotal), PurchaseLimitCount: 1,
		}},
	}
}

func TestSubscriptionFreeOrderRetriesAfterPurchaseLimit(t *testing.T) {
	svc, _, admin, buyer := newSubscriptionPurchaseService(t)
	plan, err := svc.AdminCreateSubscriptionPlan(admin, purchasePlanRequest(0))
	if err != nil {
		t.Fatal(err)
	}
	request := CreatePaymentOrderRequest{PlanSpecID: plan.Specs[0].ID, IdempotencyKey: "first"}
	first, err := svc.CreateSubscriptionOrder(context.Background(), buyer, request)
	if err != nil || first.OrderKind != "free" || first.Subscription == nil {
		t.Fatalf("first free order = %#v err=%v", first, err)
	}
	second, err := svc.CreateSubscriptionOrder(context.Background(), buyer, request)
	if err != nil || second.Subscription == nil || !second.Subscription.ExpireAt.Equal(first.Subscription.ExpireAt) {
		t.Fatalf("retry free order = %#v err=%v", second, err)
	}
	request.IdempotencyKey = "different-key"
	_, err = svc.CreateSubscriptionOrder(context.Background(), buyer, request)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonPlanPurchaseLimitReached {
		t.Fatalf("purchase limit error = %#v", err)
	}
}

func TestSubscriptionPendingEditRejectsBeforeMigration(t *testing.T) {
	svc, db, admin, buyer := newSubscriptionPurchaseService(t)
	request := purchasePlanRequest(3000)
	plan, err := svc.AdminCreateSubscriptionPlan(admin, request)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.repo.GrantUserSubscription(buyer.ID, repository.SubscriptionGrantRequest{
		PlanID: plan.ID, SpecID: plan.Specs[0].ID, ValidityDays: 30, Source: model.SubscriptionSourceAdmin,
	}); err != nil {
		t.Fatal(err)
	}
	order := &model.PaymentOrder{
		ID: "pending", UserID: buyer.ID, IdempotencyKey: "pending", MerchantOrderNo: "pending-merchant",
		ProductID: plan.ID, PlanSpecID: plan.Specs[0].ID, OrderKind: model.PaymentOrderKindPlan,
		ProviderID: "test-provider", AmountFen: 3000, Currency: "CNY",
		Status: model.PaymentOrderCreated, ExpiresAt: time.Now().Add(time.Hour),
	}
	if _, _, err := svc.repo.CreatePaymentOrder(order); err != nil {
		t.Fatal(err)
	}
	request.Specs[0].ID = plan.Specs[0].ID
	request.Quota.Monthly.AmountMicrocredits = 1
	_, err = svc.AdminUpdateSubscriptionPlan(admin, plan.ID, request, &PlanMigrationRequest{TargetPlanID: "none"})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusConflict {
		t.Fatalf("pending edit error = %#v", err)
	}
	sub, err := svc.repo.ActiveUserSubscription(buyer.ID)
	if err != nil || sub == nil || sub.PlanID != plan.ID {
		t.Fatalf("rejected edit migrated subscriber = %#v err=%v", sub, err)
	}
	var migrated int64
	if err := db.Model(&model.UserSubscription{}).Where("status = ?", model.SubscriptionStatusMigrated).Count(&migrated).Error; err != nil || migrated != 0 {
		t.Fatalf("migrated subscriptions=%d err=%v", migrated, err)
	}
}
