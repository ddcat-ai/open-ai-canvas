package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"
	paymentplugins "yingce/backend/payment-plugins"
)

func init() {
	// Test-only allowlist (existing env var, _test.go binary only) for local TLS httptest gateways.
	existing := os.Getenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS")
	if existing == "" {
		_ = os.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1,localhost")
	} else {
		_ = os.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", existing+",127.0.0.1,localhost")
	}
}

func wp03OpenTestDB(t *testing.T, models ...any) (*gorm.DB, *repository.Repository) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "wp03.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if len(models) > 0 {
		if err := db.AutoMigrate(models...); err != nil {
			t.Fatal(err)
		}
	}
	return db, repository.New(db)
}

func TestPaymentNotificationRetriesReferralCommission(t *testing.T) {
	db, repo := wp03OpenTestDB(t,
		&model.User{}, &model.SystemSetting{}, &model.ReferralBinding{}, &model.ReferralCommission{},
		&model.PromotionPartner{}, &model.PromotionBinding{},
		&model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.PaymentOrder{}, &model.PaymentNotification{},
	)
	if err := db.Create(&model.User{ID: "inviter", Username: "inviter", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{ID: "invitee", Username: "invitee", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ReferralBinding{InviteeUserID: "invitee", InviterUserID: "inviter", Code: "INV"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.SystemSetting{Key: "referral", ValueJSON: `{"enabled":true,"mode":"all","commissionRateBasisPoints":1000}`}).Error; err != nil {
		t.Fatal(err)
	}
	order := model.PaymentOrder{
		ID: "po-ref-1", UserID: "invitee", IdempotencyKey: "idem-ref-1", MerchantOrderNo: "MREF1",
		ProviderID: "test-referral", ProductID: "prod-c", ProductKind: model.TopupProductKindCredits,
		Status: model.PaymentOrderPending, AmountFen: 1000, Currency: "CNY", ChargeAmountFen: 1000, ChargeCurrency: "CNY",
		CreditsMicrocredits: 10_000_000,
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(payment.Result{
		MerchantOrderNo: order.MerchantOrderNo, ProviderTradeNo: "TRADE-REF-1", ProviderStatus: "TRADE_SUCCESS",
		AmountFen: 1000, Currency: "CNY", Paid: true,
	})
	now := time.Now()
	notif := model.PaymentNotification{
		ID: "notif-ref-1", ProviderID: order.ProviderID, ProviderEventID: "TRADE-REF-1",
		ProviderConfigID: "cfg", MerchantOrderNo: order.MerchantOrderNo, PaymentOrderID: order.ID,
		PayloadDigest: "d", PayloadCipher: "c", NormalizedJSON: string(encoded),
		Status: model.PaymentNotificationPending, NextAttemptAt: now,
	}
	if err := db.Create(&notif).Error; err != nil {
		t.Fatal(err)
	}

	// Inject a transient DB failure on the commission table for the first attempt.
	if err := db.Migrator().DropTable(&model.ReferralCommission{}); err != nil {
		t.Fatal(err)
	}
	s := &Service{repo: repo, dataDir: t.TempDir()}
	err := s.processPaymentNotification(&notif)
	if err == nil {
		t.Fatal("processPaymentNotification must fail when referral commission write fails (D3)")
	}
	var savedNotif model.PaymentNotification
	if err := db.First(&savedNotif, "id = ?", notif.ID).Error; err != nil {
		t.Fatal(err)
	}
	if savedNotif.Status == model.PaymentNotificationProcessed {
		t.Fatal("notification must not be marked processed after referral failure")
	}

	// Simulate worker retry: restore table, retry the notification.
	if err := db.AutoMigrate(&model.ReferralCommission{}); err != nil {
		t.Fatal(err)
	}
	if err := s.processPaymentNotification(&savedNotif); err != nil {
		t.Fatalf("retry must succeed once commission store is healthy: %v", err)
	}
	var commissions int64
	if err := db.Model(&model.ReferralCommission{}).Where("payment_order_id = ?", order.ID).Count(&commissions).Error; err != nil || commissions != 1 {
		t.Fatalf("expected exactly one commission, got %d (%v)", commissions, err)
	}
	// Repeating after completion must not duplicate the commission.
	if err := s.processPaymentNotification(&savedNotif); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.ReferralCommission{}).Where("payment_order_id = ?", order.ID).Count(&commissions).Error; err != nil || commissions != 1 {
		t.Fatalf("duplicate commission after repeated processing: %d (%v)", commissions, err)
	}
}

func TestProcessPaymentNotificationCompletesNonPaid(t *testing.T) {
	db, repo := wp03OpenTestDB(t, &model.PaymentOrder{}, &model.PaymentNotification{}, &model.CreditAccount{}, &model.CreditLedgerEntry{})
	order := model.PaymentOrder{
		ID: "po-np-1", UserID: "u1", IdempotencyKey: "idem-np-1", MerchantOrderNo: "MNP1",
		ProviderID: "xunhu", Status: model.PaymentOrderPending, AmountFen: 100, Currency: "CNY",
		ChargeAmountFen: 100, ChargeCurrency: "CNY",
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(payment.Result{MerchantOrderNo: order.MerchantOrderNo, ProviderStatus: "WP", AmountFen: 100, Currency: "CNY", Paid: false, Closed: false})
	notif := model.PaymentNotification{
		ID: "notif-np-1", ProviderID: order.ProviderID, ProviderEventID: "EV-NP-1", MerchantOrderNo: order.MerchantOrderNo,
		PaymentOrderID: order.ID, NormalizedJSON: string(encoded), Status: model.PaymentNotificationPending, NextAttemptAt: time.Now(),
	}
	if err := db.Create(&notif).Error; err != nil {
		t.Fatal(err)
	}
	s := &Service{repo: repo}
	if err := s.processPaymentNotification(&notif); err != nil {
		t.Fatalf("non-paid notification must complete instead of retrying: %v", err)
	}
	var saved model.PaymentNotification
	if err := db.First(&saved, "id = ?", notif.ID).Error; err != nil || saved.Status != model.PaymentNotificationProcessed {
		t.Fatalf("notification not marked processed: %+v, %v", saved, err)
	}
	savedOrder, err := repo.PaymentOrder(order.ID)
	if err != nil || savedOrder.Status != model.PaymentOrderPending {
		t.Fatalf("non-paid notification must not close pending order: %+v, %v", savedOrder, err)
	}
	if savedOrder.ProviderStatus != "WP" {
		t.Fatalf("provider status not recorded: %+v", savedOrder)
	}
}

func TestZhiFuFMHostUnsupportedCloseKeepsOrderAndStock(t *testing.T) {
	db, repo := wp03OpenTestDB(t,
		&model.TopupProduct{}, &model.PaymentOrder{}, &model.PaymentProviderConfig{},
		&model.CreditAccount{}, &model.CreditLedgerEntry{},
	)
	provider := paymentplugins.NewZhiFuFMProvider(nil)
	desc := provider.Descriptor()
	registry, err := payment.NewRegistry(provider)
	if err != nil {
		t.Fatal(err)
	}
	product := model.TopupProduct{ID: "prod-zf", Name: "Credits", Kind: model.TopupProductKindCredits, Enabled: true, AmountFen: 100, StockTotal: 5, StockRemaining: 5}
	if err := db.Create(&product).Error; err != nil {
		t.Fatal(err)
	}
	configCipher := `{"merchantNum":"m","secretKey":"s","gateway":"https://api.zhifu.example/api"}`
	config := model.PaymentProviderConfig{ID: "cfg-zf", ProviderID: desc.ID, PluginID: desc.PluginID, Version: 1, Enabled: true, CloseAfterMinutes: 30, ConfigCipher: configCipher}
	if err := db.Create(&config).Error; err != nil {
		t.Fatal(err)
	}
	order := model.PaymentOrder{
		ID: "ord-zf", UserID: "u-zf", IdempotencyKey: "idem-zf", MerchantOrderNo: "MZF1",
		ProductID: product.ID, ProductName: product.Name, ProductKind: model.TopupProductKindCredits,
		ProviderID: desc.ID, PluginID: desc.PluginID, ProviderConfigID: config.ID, ProviderConfigVersion: 1,
		AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY", CreditsMicrocredits: 1000,
		Status: model.PaymentOrderPending, StockReserved: true, ExpiresAt: time.Now().Add(-time.Minute),
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	s := &Service{repo: repo, paymentRegistry: registry, dataDir: t.TempDir()}
	ctx := context.Background()

	if err := s.closePaymentOrder(ctx, &order); err == nil {
		t.Fatal("closePaymentOrder must fail when upstream close is unsupported")
	}
	saved, err := repo.PaymentOrder(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Status == model.PaymentOrderClosed || saved.ClosedAt != nil || !saved.StockReserved {
		t.Fatalf("order must not be closed or release stock on unsupported close: %+v", saved)
	}
	var savedProduct model.TopupProduct
	if err := db.First(&savedProduct, "id = ?", product.ID).Error; err != nil || savedProduct.StockRemaining != 5 {
		t.Fatalf("stock must remain reserved: %+v, %v", savedProduct, err)
	}

	// Expired-order worker path claims then restores to pending without closing.
	s.reconcileExpiredPaymentOrders(ctx)
	saved, err = repo.PaymentOrder(order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Status != model.PaymentOrderPending || saved.ClosedAt != nil {
		t.Fatalf("expired worker must restore unsupported-close order to pending, got %+v", saved)
	}
	if err := db.First(&savedProduct, "id = ?", product.ID).Error; err != nil || savedProduct.StockRemaining != 5 {
		t.Fatalf("stock changed after worker close attempt: %+v, %v", savedProduct, err)
	}
}

type wp03QueryFailProvider struct {
	payment.Provider
	mu      sync.Mutex
	queried map[string]int
}

func (p *wp03QueryFailProvider) Descriptor() payment.Descriptor {
	return payment.Descriptor{ID: "stub-query-fail", PluginID: "stub-query-plugin"}
}

func (p *wp03QueryFailProvider) QueryOrder(_ context.Context, _ payment.Config, req payment.QueryRequest) (payment.Result, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.queried == nil {
		p.queried = make(map[string]int)
	}
	p.queried[req.MerchantOrderNo]++
	return payment.Result{}, errors.New("upstream temporarily unavailable")
}

func TestQueryPendingPaymentOrdersFailureRotatesBatch(t *testing.T) {
	db, repo := wp03OpenTestDB(t, &model.PaymentOrder{}, &model.PaymentProviderConfig{})
	provider := &wp03QueryFailProvider{}
	registry, err := payment.NewRegistry(provider)
	if err != nil {
		t.Fatal(err)
	}
	config := model.PaymentProviderConfig{ID: "cfg-q", ProviderID: provider.Descriptor().ID, PluginID: provider.Descriptor().PluginID, Version: 1, ConfigCipher: `{"k":"v"}`}
	if err := db.Create(&config).Error; err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	for i := 0; i < 35; i++ {
		merchantNo := fmt.Sprintf("MQ%04d", i)
		order := model.PaymentOrder{
			ID: fmt.Sprintf("ord-q-%02d", i), UserID: "u-q", IdempotencyKey: merchantNo, MerchantOrderNo: merchantNo,
			ProviderID: provider.Descriptor().ID, PluginID: config.PluginID, ProviderConfigID: config.ID, ProviderConfigVersion: 1,
			Status: model.PaymentOrderPending, AmountFen: 100, Currency: "CNY", ChargeAmountFen: 100, ChargeCurrency: "CNY",
			CreatedAt: base.Add(time.Duration(i) * time.Second), UpdatedAt: base.Add(time.Duration(i) * time.Second), ExpiresAt: time.Now().Add(time.Hour),
		}
		if err := db.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{repo: repo, paymentRegistry: registry}
	s.queryPendingPaymentOrders(context.Background())
	s.queryPendingPaymentOrders(context.Background())

	provider.mu.Lock()
	unique := len(provider.queried)
	provider.mu.Unlock()
	if unique != 35 {
		t.Fatalf("persistently failing oldest 32 orders starved newer orders: unique queried=%d, want 35", unique)
	}
}
