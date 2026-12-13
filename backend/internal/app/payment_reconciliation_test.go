package app

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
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

func (p *reconciliationQueryProvider) Descriptor() payment.Descriptor {
	return payment.Descriptor{ID: "provider-1"}
}

func checkReconciliationRecords(t *testing.T, svc *Service, provider *reconciliationQueryProvider, run *model.PaymentReconciliationRun, records ...payment.BillRecord) model.PaymentReconciliationItem {
	t.Helper()
	registry, err := payment.NewRegistry(provider)
	if err != nil {
		t.Fatal(err)
	}
	svc.paymentRegistry = registry
	items := paymentReconciliationBillItems(run, records, nil)
	if len(items) != 1 || items[0].Result != model.PaymentReconciliationUnchecked {
		t.Fatalf("unexpected bill items: %+v", items)
	}
	if err := svc.checkPaymentReconciliationItem(context.Background(), svc.repo, &items[0]); err != nil {
		t.Fatal(err)
	}
	return items[0]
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
	if err := db.AutoMigrate(&model.SystemSetting{}, &model.PaymentProviderConfig{}, &model.User{}, &model.PaymentOrder{},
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
	if err := db.Create(&model.PaymentProviderConfig{ID: order.ProviderConfigID, ProviderID: order.ProviderID, Version: order.ProviderConfigVersion, ConfigCipher: `{}`}).Error; err != nil {
		t.Fatal(err)
	}
	return &Service{repo: repository.New(db), dataDir: t.TempDir()}, db, order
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
				item := checkReconciliationRecords(t, svc, provider, run, record)
				if item.Result != model.PaymentReconciliationRecovered || !item.Resolved || provider.calls != 1 {
					t.Fatalf("recovery: item=%+v calls=%d", item, provider.calls)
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
				item = checkReconciliationRecords(t, svc, provider, run, record, record)
				if item.Result != model.PaymentReconciliationMatched || !item.Resolved || provider.calls != 1 {
					t.Fatalf("duplicate reconciliation: item=%+v calls=%d", item, provider.calls)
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

func TestReconciliationUsesOrderSettlementSnapshot(t *testing.T) {
	svc, db, order := newReconciliationRewardFixture(t, model.PaymentOrderKindCredits, model.InviteRecordApproved)
	if err := db.Model(order).Updates(map[string]any{"charge_currency": "USD", "charge_amount_fen": 1400}).Error; err != nil {
		t.Fatal(err)
	}
	run := &model.PaymentReconciliationRun{ProviderID: order.ProviderID}
	provider := &reconciliationQueryProvider{result: payment.Result{
		MerchantOrderNo: order.MerchantOrderNo, ProviderTradeNo: "trade-1", Paid: true,
		AmountFen: 1400, Currency: "USD", PaidAt: time.Now(),
	}}
	record := payment.BillRecord{MerchantOrderNo: order.MerchantOrderNo, ProviderTradeNo: "trade-1", AmountFen: order.AmountFen, Currency: order.Currency}
	if item := checkReconciliationRecords(t, svc, provider, run, record); item.Result != model.PaymentReconciliationAmountMismatch || provider.calls != 0 {
		t.Fatalf("accepted nominal price instead of settlement: %+v, queries=%d", item, provider.calls)
	}
	record.AmountFen, record.Currency = 1400, "USD"
	if item := checkReconciliationRecords(t, svc, provider, run, record); item.Result != model.PaymentReconciliationRecovered || provider.calls != 1 {
		t.Fatalf("settlement recovery: %+v, queries=%d", item, provider.calls)
	}
}

func TestReconciliationRecoveryRejectsUnverifiedPayment(t *testing.T) {
	cases := []struct {
		name   string
		change func(*reconciliationQueryProvider)
		want   model.PaymentReconciliationResult
	}{
		{name: "query_failed", change: func(p *reconciliationQueryProvider) { p.err = errors.New("invalid signature") }, want: model.PaymentReconciliationUnchecked},
		{name: "missing_time", change: func(p *reconciliationQueryProvider) {}, want: model.PaymentReconciliationCreditFailed},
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
			item := checkReconciliationRecords(t, svc, provider, &model.PaymentReconciliationRun{ProviderID: order.ProviderID}, record)
			if item.Result != tc.want || item.Resolved || item.Detail == "" || provider.calls != 1 {
				t.Fatalf("unverified recovery: item=%+v calls=%d", item, provider.calls)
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

func TestPaymentReconciliationBillItemsPreserveExternalIDsAndQuarantineConflicts(t *testing.T) {
	longNumber := strings.Repeat("0", 80)
	ready := payment.BillRecord{MerchantOrderNo: longNumber, ProviderTradeNo: "trade-1", AmountFen: 100, Currency: "CNY"}
	items := paymentReconciliationBillItems(&model.PaymentReconciliationRun{ID: "run", ProviderID: PaymentProviderAlipay}, []payment.BillRecord{
		ready, ready,
		{MerchantOrderNo: "two", ProviderTradeNo: "trade-2", AmountFen: 100, Currency: "CNY"},
		{MerchantOrderNo: "two", ProviderTradeNo: "trade-3", AmountFen: 100, Currency: "CNY"},
		{MerchantOrderNo: "bad", ProviderTradeNo: "trade-4", InvalidReason: "原账单金额无效"},
	}, nil)
	if len(items) != 4 || items[0].Result != model.PaymentReconciliationUnchecked || items[0].MerchantOrderNo != longNumber {
		t.Fatalf("expected intact external order number and deduplicated record: %+v", items)
	}
	for _, item := range items[1:] {
		if item.Result != model.PaymentReconciliationInvalidBillRecord || item.Detail == "" {
			t.Fatalf("invalid bill record was not retained: %+v", item)
		}
	}
}

func TestPaymentReconciliationResumesAndCreditsOnce(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "reconciliation.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	if err := db.AutoMigrate(&model.PaymentOrder{}, &model.PaymentProviderConfig{}, &model.PaymentReconciliationRun{},
		&model.PaymentReconciliationItem{}, &model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.ReferralBinding{}, &model.SystemSetting{}, &model.InviteRecord{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	for i, kind := range []string{"order", "bill"} {
		config := model.PaymentProviderConfig{ID: kind, ProviderID: PaymentProviderAlipay, PluginID: PaymentPluginAlipayPage,
			Version: int64(i + 1), ConfigCipher: `{"fixture":"` + kind + `"}`}
		if err := db.Create(&config).Error; err != nil {
			t.Fatal(err)
		}
	}
	order := model.PaymentOrder{ID: "payment", UserID: "member", MerchantOrderNo: "merchant", ProviderID: PaymentProviderAlipay,
		PluginID: PaymentPluginAlipayPage, ProviderConfigID: "order", ProviderConfigVersion: 1, Status: model.PaymentOrderPending,
		AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY", CreditsMicrocredits: 1_000_000}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	day := time.Now().In(paymentBillLocation).AddDate(0, 0, -2)
	date := day.Format(time.DateOnly)
	provider := &reconciliationTestProvider{t: t, result: payment.Result{MerchantOrderNo: order.MerchantOrderNo, Paid: true,
		ProviderTradeNo: "trade", AmountFen: 100, Currency: "CNY", ProviderStatus: "TRADE_SUCCESS", PaidAt: day}}
	registry, err := payment.NewRegistry(provider)
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{repo: repository.New(db), paymentRegistry: registry, dataDir: t.TempDir()}
	ctx := context.Background()
	first, err := s.runPaymentReconciliation(ctx, nil, order.ProviderID, date)
	if err == nil || first == nil || first.Status != model.PaymentReconciliationFailed || first.BillImportedAt == nil || first.ErrorItems != 2 {
		t.Fatalf("first attempt: %+v, %v", first, err)
	}
	if err := db.Model(first).Update("updated_at", time.Now().Add(-31*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	resumed, err := s.runPaymentReconciliation(ctx, nil, order.ProviderID, date)
	if err != nil || resumed.Status != model.PaymentReconciliationCompleted || resumed.RecoveredItems != 1 || resumed.ErrorItems != 2 ||
		provider.downloads != 1 || provider.queries != 2 {
		t.Fatalf("resumed attempt: %+v, downloads=%d, queries=%d, err=%v", resumed, provider.downloads, provider.queries, err)
	}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	rerun, err := s.RunPaymentReconciliation(ctx, admin, RunPaymentReconciliationRequest{ProviderID: order.ProviderID, BillDate: date})
	if err != nil || rerun.Status != model.PaymentReconciliationCompleted || rerun.MatchItems != 1 || rerun.RecoveredItems != 0 ||
		provider.downloads != 2 || provider.queries != 2 {
		t.Fatalf("manual rerun: %+v, downloads=%d, queries=%d, err=%v", rerun, provider.downloads, provider.queries, err)
	}
	if _, err := s.applyPaymentResult(order.ProviderID, provider.result); err != nil {
		t.Fatal(err)
	}
	var ledger []model.CreditLedgerEntry
	if err := db.Where("payment_order_id = ?", order.ID).Find(&ledger).Error; err != nil || len(ledger) != 1 ||
		ledger[0].AvailableDeltaMicrocredits != order.CreditsMicrocredits {
		t.Fatalf("ledger after retries: %+v, %v", ledger, err)
	}
	provider.noBill = true
	missing, err := s.runPaymentReconciliation(ctx, nil, order.ProviderID, day.AddDate(0, 0, -1).Format(time.DateOnly))
	if err == nil || missing == nil || missing.Status != model.PaymentReconciliationFailed || missing.BillImportedAt != nil || missing.Error != "TRADE_BILL_NOT_FOUND" {
		t.Fatalf("missing bill treated as complete: %+v, %v", missing, err)
	}
}

type reconciliationTestProvider struct {
	payment.Provider
	t         *testing.T
	result    payment.Result
	downloads int
	queries   int
	noBill    bool
}

func (p *reconciliationTestProvider) Descriptor() payment.Descriptor {
	return payment.Descriptor{ID: PaymentProviderAlipay, PluginID: PaymentPluginAlipayPage}
}

func (p *reconciliationTestProvider) ValidateConfig(payment.Config) error { return nil }

func (p *reconciliationTestProvider) DownloadTradeBill(_ context.Context, config payment.Config, _ time.Time) ([]payment.BillRecord, error) {
	p.downloads++
	if config["fixture"] != "bill" {
		p.t.Fatalf("bill downloaded with the wrong config: %v", config)
	}
	if p.noBill {
		return nil, payment.ErrTradeBillNotFound
	}
	return []payment.BillRecord{
		{MerchantOrderNo: p.result.MerchantOrderNo, ProviderTradeNo: p.result.ProviderTradeNo, AmountFen: 100, Currency: "CNY"},
		{MerchantOrderNo: strings.Repeat("x", 96), ProviderTradeNo: "external", AmountFen: 100, Currency: "CNY"},
		{MerchantOrderNo: "bad", ProviderTradeNo: "bad", InvalidReason: "金额无效"},
	}, nil
}

func (p *reconciliationTestProvider) QueryOrder(_ context.Context, config payment.Config, req payment.QueryRequest) (payment.Result, error) {
	p.queries++
	if config["fixture"] != "order" || req.MerchantOrderNo != p.result.MerchantOrderNo {
		p.t.Fatalf("queried with the wrong order config: %v, %s", config, req.MerchantOrderNo)
	}
	if p.queries == 1 {
		return payment.Result{}, &payment.ProviderError{Code: "temporary", Temporary: true}
	}
	return p.result, nil
}

func TestPaymentReconciliationDatesIncludeYesterdayFailedAndMissingBills(t *testing.T) {
	now := time.Date(2026, 12, 10, 11, 0, 0, 0, paymentBillLocation)
	start := time.Date(2026, 12, 5, 0, 0, 0, 0, paymentBillLocation)
	yesterday := start.AddDate(0, 0, 4)
	dates := paymentReconciliationDates(start, yesterday, now.Add(-30*time.Minute), []model.PaymentReconciliationRun{
		{BillDate: "2026-12-05", Status: model.PaymentReconciliationCompleted},
		{BillDate: "2026-12-06", Status: model.PaymentReconciliationFailed, UpdatedAt: now.Add(-time.Hour)},
		{BillDate: "2026-12-07", Status: model.PaymentReconciliationRunning, UpdatedAt: now.Add(-10 * time.Minute)},
	})
	if want := []string{"2026-12-09", "2026-12-06", "2026-12-08"}; !slices.Equal(dates, want) {
		t.Fatalf("dates = %v, want %v", dates, want)
	}
}
