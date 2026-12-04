package repository

import (
	"errors"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
	"yingce/backend/internal/model"
)

func setupWalletTestRepo(t *testing.T) *Repository {
	t.Helper()
	db, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: "file:" + newRepositoryID() + "?mode=memory&cache=shared"}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}
	if err := db.AutoMigrate(
		&model.User{},
		&model.CreditAccount{},
		&model.CreditLedgerEntry{},
		&model.BillingOrder{},
		&model.Task{},
		&model.ApiCallLog{},
		&model.RedeemBatch{},
		&model.RedeemCode{},
	); err != nil {
		t.Fatalf("AutoMigrate() error = %v", err)
	}
	return New(db)
}

func seedRedeemCodeWithCapability(t *testing.T, repo *Repository, batchID, codeID, plainCode, allowedCap string, amount int64) {
	t.Helper()
	batch := &model.RedeemBatch{
		ID:                 batchID,
		AmountMicrocredits: amount,
		Count:              1,
		Note:               "test-" + batchID,
		CreatedBy:          "admin-1",
	}
	code := model.RedeemCode{
		ID:                 codeID,
		BatchID:            batchID,
		CodeHash:           plainCode,
		CodeSuffix:         "0001",
		AmountMicrocredits: amount,
		Status:             model.RedeemCodeUnused,
	}
	if err := repo.CreateRedeemBatch(batch, []model.RedeemCode{code}); err != nil {
		t.Fatalf("CreateRedeemBatch() error = %v", err)
	}
	if err := repo.db.Exec("UPDATE redeem_batches SET allowed_capability = ? WHERE id = ?", allowedCap, batchID).Error; err != nil {
		t.Fatal(err)
	}
}

func TestLegacyScopedRedemptionsFundAnyCapability(t *testing.T) {
	repo := setupWalletTestRepo(t)
	if err := repo.db.Exec("ALTER TABLE redeem_batches ADD COLUMN allowed_capability text").Error; err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"image", "video", "all"} {
		seedRedeemCodeWithCapability(t, repo, scope, scope, scope, scope, 100)
		if _, err := repo.RedeemCode("user", scope, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.RedeemCode("user", "image", ""); err == nil {
		t.Fatal("redeemed the same code twice")
	}
	var credited int64
	if err := repo.db.Model(&model.CreditLedgerEntry{}).Select("SUM(available_delta_microcredits)").Where("user_id=? AND type=?", "user", model.CreditLedgerRedeem).Scan(&credited).Error; err != nil || credited != 300 {
		t.Fatalf("credited=%d err=%v", credited, err)
	}
	for _, capability := range []string{"image", "video", "text", "audio"} {
		order := model.BillingOrder{ID: capability, UserID: "user", IdempotencyKey: capability, Capability: capability, BillingMode: "fixed_request", AmountMicrocredits: 300, Status: model.BillingStatusReserved}
		if err := repo.ReserveBillingOrder(&order); err != nil {
			t.Fatal(err)
		}
		account, err := repo.CreditAccount("user")
		if err != nil || account.AvailableMicrocredits != 0 || account.ReservedMicrocredits != 300 {
			t.Fatalf("held wallet=%+v err=%v", account, err)
		}
		if err := repo.RefundBillingOrder(order.ID, "cancel"); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.ReserveBillingOrder(&model.BillingOrder{UserID: "user", AmountMicrocredits: 301}); !errors.Is(err, ErrInsufficientCredits) {
		t.Fatalf("insufficient balance: %v", err)
	}
}
