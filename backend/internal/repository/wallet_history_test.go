package repository

import (
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestWalletHistoryCombinesPlanAndAccountConsumption(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+newRepositoryID()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.CreditLedgerEntry{}, &model.BillingOrder{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	orders := []model.BillingOrder{
		{ID: "plan-only", UserID: "user", IdempotencyKey: "plan-only", Status: model.BillingStatusSettled, ActualAmountMicrocredits: 5_000_000, PlanConsumedMicrocredits: 5_000_000, Model: "mini", SettledAt: timePointer(now.Add(-time.Minute))},
		{ID: "mixed", UserID: "user", IdempotencyKey: "mixed", Status: model.BillingStatusSettled, ActualAmountMicrocredits: 5_000_000, PlanConsumedMicrocredits: 3_000_000, Model: "mini", SettledAt: timePointer(now)},
		{ID: "other-user", UserID: "other", IdempotencyKey: "other", Status: model.BillingStatusSettled, ActualAmountMicrocredits: 5_000_000, PlanConsumedMicrocredits: 5_000_000, SettledAt: timePointer(now)},
	}
	if err := db.Create(&orders).Error; err != nil {
		t.Fatal(err)
	}
	ledger := []model.CreditLedgerEntry{
		{ID: "mixed-account", UserID: "user", Type: model.CreditLedgerConsume, BillingOrderID: "mixed", AmountMicrocredits: -2_000_000, CreatedAt: now},
		{ID: "account-only", UserID: "user", Type: model.CreditLedgerConsume, AmountMicrocredits: -1_000_000, CreatedAt: now.Add(-2 * time.Minute)},
		{ID: "redeem", UserID: "user", Type: model.CreditLedgerRedeem, AmountMicrocredits: 2_000_000, CreatedAt: now.Add(-3 * time.Minute)},
		{ID: "refund", UserID: "user", Type: model.CreditLedgerRefund, AmountMicrocredits: 1_000_000, CreatedAt: now.Add(-4 * time.Minute)},
	}
	if err := db.Create(&ledger).Error; err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	first, total, err := repo.WalletHistory("user", "all", 2, 0)
	if err != nil || total != 5 || len(first) != 2 {
		t.Fatalf("first page = %+v, total=%d, err=%v", first, total, err)
	}
	if first[0].BillingOrderID != "mixed" || first[0].AmountMicrocredits != -5_000_000 || first[0].PlanAmountMicrocredits != 3_000_000 || first[0].AccountAmountMicrocredits != 2_000_000 || first[0].AvailableAfterMicrocredits != nil {
		t.Fatalf("mixed row = %+v", first[0])
	}
	if first[1].BillingOrderID != "plan-only" || first[1].PlanAmountMicrocredits != 5_000_000 {
		t.Fatalf("plan row = %+v", first[1])
	}
	second, total, err := repo.WalletHistory("user", "all", 2, 2)
	if err != nil || total != 5 || len(second) != 2 || second[0].ID != "account-only" || second[1].ID != "redeem" {
		t.Fatalf("second page = %+v, total=%d, err=%v", second, total, err)
	}
	consumes, total, err := repo.WalletHistory("user", "consume", 10, 0)
	if err != nil || total != 3 || len(consumes) != 3 {
		t.Fatalf("consumes = %+v, total=%d, err=%v", consumes, total, err)
	}
	_, total, err = repo.WalletHistory("user", "income", 10, 0)
	if err != nil || total != 1 {
		t.Fatalf("income total=%d, err=%v", total, err)
	}
	_, total, err = repo.WalletHistory("user", "refund", 10, 0)
	if err != nil || total != 1 {
		t.Fatalf("refund total=%d, err=%v", total, err)
	}
}

func timePointer(value time.Time) *time.Time { return &value }

func TestWalletHistoryUsesOrderCreationTimeWhenSettlementTimeIsMissing(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+newRepositoryID()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.CreditLedgerEntry{}, &model.BillingOrder{}); err != nil {
		t.Fatal(err)
	}
	createdAt := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if err := db.Create(&model.BillingOrder{
		ID: "legacy", UserID: "user", IdempotencyKey: "legacy", Status: model.BillingStatusSettled,
		ActualAmountMicrocredits: 5_000_000, PlanConsumedMicrocredits: 5_000_000, CreatedAt: createdAt,
	}).Error; err != nil {
		t.Fatal(err)
	}
	entries, total, err := New(db).WalletHistory("user", "consume", 10, 0)
	if err != nil || total != 1 || len(entries) != 1 || !entries[0].CreatedAt.Equal(createdAt) {
		t.Fatalf("legacy history = %+v, total=%d, err=%v", entries, total, err)
	}
}
