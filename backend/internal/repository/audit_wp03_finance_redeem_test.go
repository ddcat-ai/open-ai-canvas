package repository

import (
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestAdjustAndRedeemCreditsEnforceMaxBalance(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "redeem.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.User{}, &model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.RedeemBatch{}, &model.RedeemCode{}); err != nil {
		t.Fatal(err)
	}
	repo := New(db)

	account := model.CreditAccount{UserID: "u-max", AvailableMicrocredits: maxPaymentCreditBalance - 100}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AdjustCredits("u-max", "admin", 200, "overflow"); err != ErrPaymentCreditOverflow {
		t.Fatalf("expected ErrPaymentCreditOverflow from AdjustCredits, got %v", err)
	}
	reloaded, err := repo.CreditAccount("u-max")
	if err != nil || reloaded.AvailableMicrocredits != maxPaymentCreditBalance-100 {
		t.Fatalf("balance changed after rejected adjust: %+v, %v", reloaded, err)
	}
	// Negative adjustments and in-range positive adjustments still work.
	if _, err := repo.AdjustCredits("u-max", "admin", 50, "ok"); err != nil {
		t.Fatalf("in-range adjust failed: %v", err)
	}

	code := model.RedeemCode{
		ID: "rc1", CodeHash: "hash-max", CodeSuffix: "hash", AmountMicrocredits: 200,
		Status: model.RedeemCodeUnused,
	}
	if err := db.Create(&code).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RedeemCode("u-max", "hash-max", "127.0.0.1"); err != ErrPaymentCreditOverflow {
		t.Fatalf("expected ErrPaymentCreditOverflow from RedeemCode, got %v", err)
	}
	// Failed redeem must roll back code state so it remains redeemable once balance drops.
	var savedCode model.RedeemCode
	if err := db.First(&savedCode, "id = ?", "rc1").Error; err != nil || savedCode.Status != model.RedeemCodeUnused || savedCode.RedeemedBy != "" {
		t.Fatalf("redeem code must remain unused after overflow rejection: %+v, %v", savedCode, err)
	}
	// After balance is lowered, the same redeem code succeeds and credits once.
	if _, err := repo.AdjustCredits("u-max", "admin", -500, "make room"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RedeemCode("u-max", "hash-max", "127.0.0.1"); err != nil {
		t.Fatalf("redeem after balance room must succeed: %v", err)
	}
}
