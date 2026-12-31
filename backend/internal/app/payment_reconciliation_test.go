package app

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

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
		&model.PaymentReconciliationItem{}, &model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.ReferralBinding{}, &model.AdminAuditEvent{}); err != nil {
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
