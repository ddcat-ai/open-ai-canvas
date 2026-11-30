package repository

import (
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSyncExpiringCreditsClearsOnlyUnusedCheckinBalance(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.CreditExpiringGrant{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	grant := model.CreditExpiringGrant{
		ID: "grant-1", UserID: "user", Source: "checkin_bonus",
		AmountMicrocredits: 100_000_000, RemainingMicrocredits: 100_000_000,
		ExpiresAt: now.Add(-time.Hour), CreatedAt: now.Add(-2 * time.Hour),
	}
	if err := db.Create(&grant).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CreditAccount{UserID: "user", AvailableMicrocredits: 70_000_000}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CreditLedgerEntry{
		ID: "consume-1", UserID: "user", Type: model.CreditLedgerConsume,
		AmountMicrocredits: -30_000_000, CreatedAt: now.Add(-90 * time.Minute),
	}).Error; err != nil {
		t.Fatal(err)
	}

	entries := []model.CreditLedgerEntry{
		{ID: "consume-image", UserID: "user", Type: model.CreditLedgerConsume, BillingOrderID: "image-order", AmountMicrocredits: -50_000_000, CreatedAt: now.Add(-time.Hour)},
		{ID: "consume-team", UserID: "user", TeamID: "team", Type: model.CreditLedgerConsume, BillingOrderID: "team-order", AmountMicrocredits: -40_000_000, ReservedDeltaMicrocredits: -40_000_000, CreatedAt: now.Add(-time.Hour)},
		{ID: "refund-hold", UserID: "user", Type: model.CreditLedgerRefund, BillingOrderID: "cancelled-order", AmountMicrocredits: 20_000_000, AvailableDeltaMicrocredits: 20_000_000, ReservedDeltaMicrocredits: -20_000_000, CreatedAt: now.Add(-time.Hour)},
	}
	if err := db.Create(&entries).Error; err != nil {
		t.Fatal(err)
	}

	account, err := New(db).SyncExpiringCredits("user", now)
	if err != nil {
		t.Fatal(err)
	}
	if account.AvailableMicrocredits != 0 {
		t.Fatalf("available = %d, want 0", account.AvailableMicrocredits)
	}
	var storedGrant model.CreditExpiringGrant
	if err := db.First(&storedGrant, "id = ?", grant.ID).Error; err != nil {
		t.Fatal(err)
	}
	if storedGrant.RemainingMicrocredits != 0 || storedGrant.ExpiredAt == nil {
		t.Fatalf("grant not expired: %+v", storedGrant)
	}
	var expired model.CreditLedgerEntry
	if err := db.First(&expired, "user_id = ? AND type = ?", "user", model.CreditLedgerCheckinExpire).Error; err != nil {
		t.Fatal(err)
	}
	if expired.AmountMicrocredits != -70_000_000 {
		t.Fatalf("expired amount = %d, want -70000000", expired.AmountMicrocredits)
	}
}

func TestSyncExpiringCreditsDoesNotGoNegative(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.CreditExpiringGrant{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := db.Create(&model.CreditExpiringGrant{
		ID: "grant-2", UserID: "user", Source: "checkin_bonus",
		AmountMicrocredits: 50_000_000, RemainingMicrocredits: 50_000_000,
		ExpiresAt: now.Add(-time.Minute), CreatedAt: now.Add(-time.Hour),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CreditAccount{UserID: "user", AvailableMicrocredits: 10_000_000}).Error; err != nil {
		t.Fatal(err)
	}
	account, err := New(db).SyncExpiringCredits("user", now)
	if err != nil {
		t.Fatal(err)
	}
	if account.AvailableMicrocredits != 0 {
		t.Fatalf("available = %d, want 0", account.AvailableMicrocredits)
	}
}
