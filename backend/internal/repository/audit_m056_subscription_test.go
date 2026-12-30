package repository

import (
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func auditM056Repo(t *testing.T, models ...any) *Repository {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	return New(db)
}

func TestAuditM056SaveSubscriptionKeepsClaimedReportDate(t *testing.T) {
	r := auditM056Repo(t, &model.UserNotificationSetting{})
	if err := r.db.Create(&model.UserNotificationSetting{UserID: "u1", ConsumptionReportEnabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := r.UserNotificationSetting("u1"); err != nil {
		t.Fatal(err)
	}
	claimed, err := r.ClaimConsumptionReport("u1", "2026-12-24")
	if err != nil || !claimed {
		t.Fatalf("expected claim to succeed, claimed=%v err=%v", claimed, err)
	}
	updated, err := r.SaveConsumptionReportSubscription("u1", false)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ConsumptionReportEnabled {
		t.Fatal("expected subscription disabled")
	}
	if updated.LastConsumptionReportDate != "2026-12-24" {
		t.Fatalf("expected claimed report date preserved, got %q", updated.LastConsumptionReportDate)
	}
}

func TestAuditM056SaveSubscriptionCreatesMissingSetting(t *testing.T) {
	r := auditM056Repo(t, &model.UserNotificationSetting{})
	updated, err := r.SaveConsumptionReportSubscription("u2", true)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.ConsumptionReportEnabled {
		t.Fatal("expected subscription enabled")
	}
	if updated.CreatedAt.IsZero() {
		t.Fatal("expected created timestamp set")
	}
}
