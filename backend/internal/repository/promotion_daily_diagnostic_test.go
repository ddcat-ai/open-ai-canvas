package repository

import (
	"context"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func TestPromotionDiagnosticOrderingAndTimeout(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	conn.SetMaxOpenConns(1)
	defer conn.Close()
	if err = db.AutoMigrate(&model.PromotionDailyDiagnostic{}); err != nil {
		t.Fatal(err)
	}
	r := New(db)
	old, err := r.beginPromotionDiagnostic("p")
	if err != nil {
		t.Fatal(err)
	}
	latest, err := r.beginPromotionDiagnostic("p")
	if err != nil || latest <= old {
		t.Fatalf("revision %d %d %v", old, latest, err)
	}
	now := time.Now()
	if err = r.finishPromotionDiagnostic("p", latest, now, "2026-11-02", "", nil); err != nil {
		t.Fatal(err)
	}
	if err = r.finishPromotionDiagnostic("p", old, now, "2026-11-01", "2026-10", context.DeadlineExceeded); err != nil {
		t.Fatal(err)
	}
	var row model.PromotionDailyDiagnostic
	db.First(&row, "partner_id = ?", "p")
	if row.Status != "succeeded" || row.TargetDay != "2026-11-02" {
		t.Fatalf("late result overwrote newest %+v", row)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err = r.WithContext(ctx).finishPromotionDiagnostic("p", latest, now, "2026-11-02", "2026-11", context.DeadlineExceeded); err != nil {
		t.Fatal(err)
	}
	db.First(&row, "partner_id = ?", "p")
	if row.Status != "failed" || row.Reason != "timeout" {
		t.Fatalf("cancelled accounting context lost diagnosis %+v", row)
	}
	if err = r.finishPromotionDiagnostic("p", old, now, "2026-11-01", "", nil); err != nil {
		t.Fatal(err)
	}
	if err = db.First(&row, "partner_id = ?", "p").Error; err != nil {
		t.Fatal(err)
	}
	if row.Status != "failed" || row.Reason != "timeout" {
		t.Fatal("old success cleared latest failure")
	}
}

// Deterministic interleaving: A commits accounting, B skips, A publishes success.
// This verifies the database protocol in SQLite, not PostgreSQL concurrency.
func TestPromotionDiagnosticSuccessThenSkipBeforeFinish(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	conn.SetMaxOpenConns(1)
	defer conn.Close()
	if err := db.AutoMigrate(&model.PromotionPartner{}, &model.PromotionJob{}, &model.PromotionDailyDiagnostic{}, &model.PromotionStatement{}, &model.PromotionProof{}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, promotionZone)
	partner := model.PromotionPartner{UserID: "p", Enabled: true, CreatedAt: now.Add(-24 * time.Hour)}
	if err := db.Create(&partner).Error; err != nil {
		t.Fatal(err)
	}
	// A closed snapshot is read without rewriting it; the daily success marker
	// still must be committed by the actual daily-attempt implementation.
	if err := db.Create(&model.PromotionStatement{ID: "closed", PartnerID: "p", Month: "2026-11", Status: model.PromotionApproved}).Error; err != nil {
		t.Fatal(err)
	}
	r := New(db)
	old, err := r.beginPromotionDiagnostic("p")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.finishPromotionDiagnostic("p", old, now.Add(-time.Hour), "2026-11-02", "2026-11", context.DeadlineExceeded); err != nil {
		t.Fatal(err)
	}
	revision, month, err := r.runPromotionDailyAttempt(partner, now)
	if err != nil || revision != old+1 || month != "" {
		t.Fatalf("A attempt: %d %s %v", revision, month, err)
	}
	var job model.PromotionJob
	if err := db.First(&job, "id = ?", "p").Error; err != nil || job.CompletedDay != "2026-11-02" {
		t.Fatalf("A did not commit success: %+v %v", job, err)
	}
	if err := r.RunPromotionDaily(now); err != nil {
		t.Fatal(err)
	}
	var row model.PromotionDailyDiagnostic
	if err := db.First(&row, "partner_id = ?", "p").Error; err != nil {
		t.Fatal(err)
	}
	if row.Revision != revision || row.Status != "failed" || row.Reason != "timeout" {
		t.Fatalf("B stole revision or cleared failure: %+v", row)
	}
	if err := r.finishPromotionDiagnostic("p", revision, now, "2026-11-02", month, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&row, "partner_id = ?", "p").Error; err != nil {
		t.Fatal(err)
	}
	if row.Revision != revision || row.Status != "succeeded" || row.Reason != "" || row.Summary != "" || row.FailedMonth != "" {
		t.Fatalf("A success lost: %+v", row)
	}
}
