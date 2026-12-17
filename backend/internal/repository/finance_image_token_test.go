package repository

import (
	"errors"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
	"yingce/backend/internal/model"
)

func openImageTokenRepo(t *testing.T, name string) (*Repository, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: "file:" + name + "?mode=memory&cache=shared"}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.CreditAccount{}, &model.BillingOrder{}, &model.ApiCallLog{}, &model.CreditLedgerEntry{}); err != nil {
		t.Fatal(err)
	}
	return &Repository{db: db}, db
}

func TestSettleImageTokenOrderRefundsSurplusAndPersistsUsage(t *testing.T) {
	repo, db := openImageTokenRepo(t, "img-tok-settle-refund")
	const reserved = int64(50_000)
	if err := db.Create(&model.CreditAccount{UserID: "user-1", AvailableMicrocredits: 100_000, ReservedMicrocredits: reserved}).Error; err != nil {
		t.Fatal(err)
	}
	pricing := &model.ImageTokenPricing{
		TextInputPriceMicrocredits:   5_000_000,
		ImageInputPriceMicrocredits:  8_000_000,
		TextOutputPriceMicrocredits:  10_000_000,
		ImageOutputPriceMicrocredits: 30_000_000,
	}
	order := &model.BillingOrder{
		ID: "order-1", UserID: "user-1", IdempotencyKey: "task:1",
		Capability: "image", BillingMode: "token", ImageTokenPricing: pricing, ImageInputImages: 1,
		AmountMicrocredits: reserved, ReservedAmountMicrocredits: reserved, MultiplierBasisPoints: 10_000,
		Status: model.BillingStatusRunning,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ApiCallLog{
		ID: "log-1", BillingOrderID: "order-1", Status: model.ApiCallStatusSucceeded, UsageAvailable: true,
		InputTokens: 50, OutputTokens: 481,
		ImageTokenUsage: &model.ImageTokenUsage{
			TextInputTokens: 10, ImageInputTokens: 40, TextOutputTokens: 209, ImageOutputTokens: 272,
			InputDetailsExplicit: true, OutputDetailsExplicit: true, Source: "provider",
		},
	}).Error; err != nil {
		t.Fatal(err)
	}

	if err := repo.SettleBillingOrder("order-1", "req-1"); err != nil {
		t.Fatal(err)
	}
	// 10*5 + 40*8 + 209*10 + 272*30 = 50 + 320 + 2090 + 8160 = 10620
	var settled model.BillingOrder
	if err := db.First(&settled, "id = ?", "order-1").Error; err != nil {
		t.Fatal(err)
	}
	if settled.Status != model.BillingStatusSettled || settled.ActualAmountMicrocredits != 10_620 || settled.RefundedAmountMicrocredits != reserved-10_620 {
		t.Fatalf("unexpected settled order: %#v", settled)
	}
	if settled.ImageTokenUsage == nil || settled.ImageTokenUsage.ImageOutputTokens != 272 || settled.ImageTokenUsage.ImageInputTokens != 40 {
		t.Fatalf("image token usage not persisted: %#v", settled.ImageTokenUsage)
	}
	var account model.CreditAccount
	if err := db.First(&account, "user_id = ?", "user-1").Error; err != nil {
		t.Fatal(err)
	}
	if account.ReservedMicrocredits != 0 || account.AvailableMicrocredits != 100_000+(reserved-10_620) {
		t.Fatalf("unexpected account balance: %#v", account)
	}
}

func TestSettleImageTokenOrderFailsWhenUsageMissingOrDetailsAmbiguous(t *testing.T) {
	repo, db := openImageTokenRepo(t, "img-tok-settle-fail")
	pricing := &model.ImageTokenPricing{
		TextInputPriceMicrocredits:   5_000_000,
		ImageInputPriceMicrocredits:  8_000_000,
		TextOutputPriceMicrocredits:  10_000_000,
		ImageOutputPriceMicrocredits: 30_000_000,
	}
	if err := db.Create(&model.BillingOrder{
		ID: "order-missing", UserID: "user-1", IdempotencyKey: "k1", Capability: "image", BillingMode: "token",
		ImageTokenPricing: pricing, AmountMicrocredits: 1000, ReservedAmountMicrocredits: 1000, MultiplierBasisPoints: 10_000,
		Status: model.BillingStatusRunning,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.SettleBillingOrder("order-missing", ""); !errors.Is(err, ErrBillingUsageUnavailable) {
		t.Fatalf("expected ErrBillingUsageUnavailable, got %v", err)
	}

	if err := db.Create(&model.BillingOrder{
		ID: "order-ambig", UserID: "user-1", IdempotencyKey: "k2", Capability: "image", BillingMode: "token",
		ImageTokenPricing: pricing, ImageInputImages: 2, AmountMicrocredits: 1000, ReservedAmountMicrocredits: 1000, MultiplierBasisPoints: 10_000,
		Status: model.BillingStatusRunning,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ApiCallLog{
		ID: "log-ambig", BillingOrderID: "order-ambig", Status: model.ApiCallStatusSucceeded, UsageAvailable: true,
		InputTokens: 500, OutputTokens: 272,
		ImageTokenUsage: &model.ImageTokenUsage{TextInputTokens: 500, ImageOutputTokens: 272, InputDetailsExplicit: false},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.SettleBillingOrder("order-ambig", ""); err == nil {
		t.Fatal("expected error for missing input details on multi-image order with differing rates")
	}

	// Missing snapshot on zero-scalar order must NOT be treated as free.
	if zeroPricedTokenOrder(model.BillingOrder{Capability: "image", BillingMode: "token"}) {
		t.Fatal("nil ImageTokenPricing must not be treated as zero-priced")
	}
	if !zeroPricedTokenOrder(model.BillingOrder{Capability: "image", BillingMode: "token", ImageTokenPricing: &model.ImageTokenPricing{}}) {
		t.Fatal("explicit zero ImageTokenPricing should be treated as zero-priced")
	}
}
