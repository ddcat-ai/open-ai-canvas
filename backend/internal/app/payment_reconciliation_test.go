package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/invite"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type reconciliationQueryProvider struct {
	payment.Provider
	result payment.Result
	err    error
	calls  int
}

func (p *reconciliationQueryProvider) QueryOrder(_ context.Context, _ payment.Config, request payment.QueryRequest) (payment.Result, error) {
	p.calls++
	if request.MerchantOrderNo != "merchant-1" {
		return payment.Result{}, errors.New("unexpected merchant order number")
	}
	return p.result, p.err
}

func newReconciliationRewardFixture(t *testing.T, kind model.PaymentOrderKind, status model.InviteRecordStatus) (*Service, *gorm.DB, *model.PaymentOrder) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.SystemSetting{}, &model.User{}, &model.PaymentOrder{},
		&model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.InviteRecord{},
		&model.InviteRewardRecord{}, &model.RewardAccount{}, &model.SubscriptionPlan{},
		&model.SubscriptionPlanSpec{}, &model.UserSubscription{}, &model.SubscriptionQuotaGrant{}); err != nil {
		t.Fatal(err)
	}
	policy := invite.DefaultInvitePolicy()
	policy.Level = 2
	policy.AuditEnabled = status == model.InviteRecordPending
	encoded, err := json.Marshal(policy)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.SystemSetting{Key: invite.SettingKey, ValueJSON: string(encoded)}).Error; err != nil {
		t.Fatal(err)
	}
	for _, user := range []model.User{
		{ID: "invitee", Username: "invitee", InviteCode: "AAAA2345", Status: model.UserStatusActive},
		{ID: "l1", Username: "l1", InviteCode: "BBBB2345", Status: model.UserStatusActive},
		{ID: "l2", Username: "l2", InviteCode: "CCCC2345", Status: model.UserStatusActive},
	} {
		if err := db.Create(&user).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.InviteRecord{
		UserID: "invitee", L1InviterID: "l1", L2InviterID: "l2", Status: status,
	}).Error; err != nil {
		t.Fatal(err)
	}
	order := &model.PaymentOrder{
		ID: "order-1", UserID: "invitee", IdempotencyKey: "idem-1",
		OrderKind: kind, MerchantOrderNo: "merchant-1", ProviderID: "provider-1",
		ProviderConfigID: "config-1", ProviderConfigVersion: 1,
		ProductID: "product-1", ProductName: "Topup", AmountFen: 10_000,
		ChargeAmountFen: 10_000, ChargeCurrency: "CNY",
		Currency: "CNY", CreditsMicrocredits: 100_000_000,
		Status: model.PaymentOrderPending, ExpiresAt: time.Now().Add(time.Hour),
	}
	if kind == model.PaymentOrderKindPlan {
		plan := &model.SubscriptionPlan{
			ID: "plan-1", Name: "Member",
			QuotaJSON:    `{"oneTime":{"enabled":true,"amountMicrocredits":100000000}}`,
			BenefitsJSON: `{"newModelEarlyAccess":true,"maxConcurrentTasks":30}`,
		}
		if err := db.Create(plan).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.SubscriptionPlanSpec{
			ID: "spec-1", PlanID: plan.ID, Name: "Monthly", PriceFen: order.AmountFen,
			ValidityDays: 30, PurchaseLimitType: string(model.PurchaseLimitNone),
		}).Error; err != nil {
			t.Fatal(err)
		}
		order.PlanSpecID = "spec-1"
		order.ProductID, order.CreditsMicrocredits = "", 0
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatal(err)
	}
	return &Service{repo: repository.New(db)}, db, order
}

func TestReconciliationRecoveryGrantsRewardsAndRefreshesBenefits(t *testing.T) {
	for _, kind := range []model.PaymentOrderKind{model.PaymentOrderKindCredits, model.PaymentOrderKindPlan} {
		for _, status := range []model.InviteRecordStatus{model.InviteRecordApproved, model.InviteRecordPending} {
			t.Run(string(kind)+"_"+status, func(t *testing.T) {
				svc, db, order := newReconciliationRewardFixture(t, kind, status)
				before, err := svc.ResolveSubscriptionBenefits(order.UserID)
				if err != nil || before.HasSubscription {
					t.Fatalf("pre-payment benefits = %+v, err=%v", before, err)
				}
				billDate := time.Date(2026, 10, 12, 0, 0, 0, 0, paymentBillLocation)
				paidAt := billDate.Add(9 * time.Hour)
				record := payment.BillRecord{
					MerchantOrderNo: order.MerchantOrderNo, ProviderTradeNo: "trade-1",
					AmountFen: order.AmountFen, Currency: order.Currency, PaidAt: paidAt,
				}
				provider := &reconciliationQueryProvider{result: payment.Result{
					MerchantOrderNo: order.MerchantOrderNo, ProviderTradeNo: record.ProviderTradeNo,
					AmountFen: order.AmountFen, Currency: order.Currency, Paid: true, ProviderStatus: "SUCCESS",
				}}
				if kind == model.PaymentOrderKindCredits && status == model.InviteRecordApproved {
					provider.result.MerchantOrderNo = " " + order.MerchantOrderNo + " "
				}
				run := &model.PaymentReconciliationRun{ID: "run-1", ProviderID: order.ProviderID}
				items, matched, recovered, failed, err := svc.comparePaymentReconciliation(
					context.Background(), provider, nil, run, billDate, []payment.BillRecord{record}, nil)
				if err != nil || matched != 0 || recovered != 1 || failed != 0 || len(items) != 1 ||
					items[0].Result != model.PaymentReconciliationRecovered || !items[0].Resolved || provider.calls != 1 {
					t.Fatalf("recovery: items=%+v matched=%d recovered=%d failed=%d calls=%d err=%v",
						items, matched, recovered, failed, provider.calls, err)
				}
				completed, err := svc.repo.PaymentOrder(order.ID)
				if err != nil || completed.Status != model.PaymentOrderCredited ||
					completed.ProviderPaidAt == nil || !completed.ProviderPaidAt.Equal(paidAt) {
					t.Fatalf("recovered payment = %+v, err=%v", completed, err)
				}
				after, err := svc.ResolveSubscriptionBenefits(order.UserID)
				if err != nil {
					t.Fatal(err)
				}
				if kind == model.PaymentOrderKindPlan {
					if !after.HasSubscription || !after.NewModelEarlyAccess || after.MaxConcurrentTasks < 30 {
						t.Fatalf("plan recovery retained stale benefits: %+v", after)
					}
					if err := svc.requireEarlyAccessBenefit(order.UserID, &model.LogicalModel{EarlyAccess: true}); err != nil {
						t.Fatalf("recovered plan did not unlock early-access model: %v", err)
					}
				}
				assertReconciliationRewards(t, svc, db, order, status)
				account, err := svc.repo.CreditAccount(order.UserID)
				if err != nil || account.AvailableMicrocredits != order.CreditsMicrocredits {
					t.Fatalf("recovered credits = %+v, err=%v", account, err)
				}
				var ledgerCount int64
				if err := db.Model(&model.CreditLedgerEntry{}).Where("payment_order_id = ?", order.ID).Count(&ledgerCount).Error; err != nil {
					t.Fatal(err)
				}
				expectedLedgerCount := int64(1)
				if kind == model.PaymentOrderKindPlan {
					expectedLedgerCount = 0
				}
				if ledgerCount != expectedLedgerCount {
					t.Fatalf("payment ledger entries = %d, want %d", ledgerCount, expectedLedgerCount)
				}
				confirmed := provider.result
				confirmed.MerchantOrderNo = order.MerchantOrderNo
				confirmed.PaidAt = paidAt
				if _, err := svc.applyPaymentResult(order.ProviderID, confirmed); err != nil {
					t.Fatalf("duplicate callback after reconciliation: %v", err)
				}
				items, matched, recovered, failed, err = svc.comparePaymentReconciliation(
					context.Background(), provider, nil, run, billDate, []payment.BillRecord{record, record}, nil)
				if err != nil || matched != 1 || recovered != 0 || failed != 0 || len(items) != 1 || provider.calls != 1 {
					t.Fatalf("duplicate reconciliation: items=%+v matched=%d recovered=%d failed=%d calls=%d err=%v",
						items, matched, recovered, failed, provider.calls, err)
				}
				assertReconciliationRewards(t, svc, db, order, status)
				if kind == model.PaymentOrderKindPlan {
					sub, err := svc.repo.ActiveUserSubscription(order.UserID)
					if err != nil || sub.ID != after.Subscription.ID || !sub.ExpireAt.Equal(after.Subscription.ExpireAt) {
						t.Fatalf("duplicate recovery extended subscription: %+v, err=%v", sub, err)
					}
				}
			})
		}
	}
}

func assertReconciliationRewards(t *testing.T, svc *Service, db *gorm.DB, order *model.PaymentOrder, status model.InviteRecordStatus) {
	t.Helper()
	var rewards []model.InviteRewardRecord
	if err := db.Where("payment_order_id = ?", order.ID).Order("level").Find(&rewards).Error; err != nil {
		t.Fatal(err)
	}
	if len(rewards) != 2 {
		t.Fatalf("recovered order has %d invite rewards, want 2", len(rewards))
	}
	source := model.InviteRewardSourceProduct
	if order.OrderKind == model.PaymentOrderKindPlan {
		source = model.InviteRewardSourcePlan
	}
	for index, expectedAmount := range []int64{5_000_000, 3_000_000} {
		reward := rewards[index]
		expectedStatus := model.InviteRewardCredited
		if status == model.InviteRecordPending {
			expectedStatus = model.InviteRewardPending
		}
		if reward.Level != index+1 || reward.Source != source || reward.AmountMicroYuan != expectedAmount || reward.Status != expectedStatus {
			t.Fatalf("recovered invite reward = %+v", reward)
		}
		account, err := svc.repo.RewardAccount(reward.InviterID)
		if err != nil {
			t.Fatal(err)
		}
		expectedAvailable, expectedFrozen := expectedAmount, int64(0)
		if status == model.InviteRecordPending {
			expectedAvailable, expectedFrozen = 0, expectedAmount
		}
		if account.TotalMicroYuan != expectedAmount || account.AvailableMicroYuan != expectedAvailable ||
			account.FrozenMicroYuan != expectedFrozen || account.UsedMicroYuan != 0 {
			t.Fatalf("recovered invite account = %+v", account)
		}
	}
}

func TestReconciliationRecoveryRejectsUnverifiedPayment(t *testing.T) {
	cases := []struct {
		name   string
		change func(*reconciliationQueryProvider)
		want   model.PaymentReconciliationResult
	}{
		{name: "query_failed", change: func(p *reconciliationQueryProvider) { p.err = errors.New("invalid signature") }, want: model.PaymentReconciliationCreditFailed},
		{name: "not_paid", change: func(p *reconciliationQueryProvider) { p.result.Paid = false }, want: model.PaymentReconciliationCreditFailed},
		{name: "wrong_merchant", change: func(p *reconciliationQueryProvider) { p.result.MerchantOrderNo = "other-order" }, want: model.PaymentReconciliationCreditFailed},
		{name: "wrong_amount", change: func(p *reconciliationQueryProvider) { p.result.AmountFen++ }, want: model.PaymentReconciliationAmountMismatch},
		{name: "wrong_currency", change: func(p *reconciliationQueryProvider) { p.result.Currency = "USD" }, want: model.PaymentReconciliationAmountMismatch},
		{name: "wrong_trade", change: func(p *reconciliationQueryProvider) { p.result.ProviderTradeNo = "other-trade" }, want: model.PaymentReconciliationTradeNoMismatch},
		{name: "empty_trade", change: func(p *reconciliationQueryProvider) { p.result.ProviderTradeNo = "" }, want: model.PaymentReconciliationTradeNoMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, db, order := newReconciliationRewardFixture(t, model.PaymentOrderKindPlan, model.InviteRecordApproved)
			provider := &reconciliationQueryProvider{result: payment.Result{
				MerchantOrderNo: order.MerchantOrderNo, ProviderTradeNo: "trade-1",
				AmountFen: order.AmountFen, Currency: order.Currency, Paid: true,
			}}
			tc.change(provider)
			record := payment.BillRecord{
				MerchantOrderNo: order.MerchantOrderNo, ProviderTradeNo: "trade-1",
				AmountFen: order.AmountFen, Currency: order.Currency,
			}
			items, matched, recovered, failed, err := svc.comparePaymentReconciliation(
				context.Background(), provider, nil, &model.PaymentReconciliationRun{ProviderID: order.ProviderID},
				time.Now().Add(-24*time.Hour), []payment.BillRecord{record}, nil)
			if err != nil || matched != 0 || recovered != 0 || failed != 1 || len(items) != 1 || items[0].Result != tc.want {
				t.Fatalf("unverified recovery: items=%+v matched=%d recovered=%d failed=%d err=%v", items, matched, recovered, failed, err)
			}
			unchanged, err := svc.repo.PaymentOrder(order.ID)
			if err != nil || unchanged.Status != model.PaymentOrderPending {
				t.Fatalf("unverified payment changed order: %+v, err=%v", unchanged, err)
			}
			for _, table := range []string{"user_subscriptions", "invite_reward_records", "credit_ledger_entries", "reward_accounts"} {
				var count int64
				if err := db.Table(table).Count(&count).Error; err != nil {
					t.Fatal(err)
				}
				if count != 0 {
					t.Fatalf("unverified payment wrote %s: count=%d", table, count)
				}
			}
		})
	}
}
