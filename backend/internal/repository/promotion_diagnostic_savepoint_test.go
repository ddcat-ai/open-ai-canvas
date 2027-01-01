package repository

import (
	"errors"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

// Inject at GORM's actual Exec callback, not at the attempt helper boundary.
// The real SQLite outer transaction must undo SQL already executed before failure.
func TestPromotionDiagnosticSavepointFailures(t *testing.T) {
	for _, sql := range []string{
		"SAVEPOINT promotion_diagnostic_revision",
		"SAVEPOINT promotion_daily_accounting",
		"ROLLBACK TO SAVEPOINT promotion_diagnostic_revision",
		"ROLLBACK TO SAVEPOINT promotion_daily_accounting",
	} {
		t.Run(sql, func(t *testing.T) {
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
			if err := db.Create(&model.PromotionStatement{ID: "closed", PartnerID: "p", Month: "2026-11", Status: model.PromotionApproved}).Error; err != nil {
				t.Fatal(err)
			}
			injected := errors.New("savepoint Exec failed")
			original := errors.New("original accounting or diagnostic failure")
			hits, jobs, written := 0, 0, false
			if err := db.Callback().Raw().Before("gorm:raw").Register("fail_savepoint_exec", func(tx *gorm.DB) {
				if tx.Statement.SQL.String() == sql {
					hits++
					tx.AddError(injected)
				}
			}); err != nil {
				t.Fatal(err)
			}
			if err := db.Callback().Create().After("gorm:create").Register("observe_attempt_writes", func(tx *gorm.DB) {
				if tx.Statement.Table == "promotion_jobs" {
					jobs++
				}
				if sql == "ROLLBACK TO SAVEPOINT promotion_diagnostic_revision" && tx.Statement.Table == "promotion_daily_diagnostics" && tx.Error == nil {
					written = true
					tx.AddError(original)
				}
			}); err != nil {
				t.Fatal(err)
			}
			if err := db.Callback().Update().After("gorm:update").Register("fail_after_accounting_write", func(tx *gorm.DB) {
				if sql == "ROLLBACK TO SAVEPOINT promotion_daily_accounting" && tx.Statement.Table == "promotion_jobs" && tx.Error == nil {
					// Verify the successful-day write really happened inside this transaction.
					var job model.PromotionJob
					if err := tx.Session(&gorm.Session{NewDB: true}).First(&job, "id = ?", "p").Error; err != nil {
						t.Error(err)
					}
					written = job.CompletedDay == "2026-11-02"
					tx.AddError(original)
				}
			}); err != nil {
				t.Fatal(err)
			}
			revision, _, err := New(db).runPromotionDailyAttempt(partner, now)
			if revision != 0 || !errors.Is(err, injected) || hits != 1 {
				t.Fatalf("revision=%d err=%v hits=%d", revision, err, hits)
			}
			if sql == "ROLLBACK TO SAVEPOINT promotion_daily_accounting" || sql == "ROLLBACK TO SAVEPOINT promotion_diagnostic_revision" {
				if !written || !errors.Is(err, original) {
					t.Fatalf("original write/error missing: written=%v err=%v", written, err)
				}
			}
			if sql != "ROLLBACK TO SAVEPOINT promotion_daily_accounting" && jobs != 0 {
				t.Fatal("accounting continued after failed control operation")
			}
			if sql == "ROLLBACK TO SAVEPOINT promotion_daily_accounting" && jobs != 1 {
				t.Fatal("partial accounting not exercised")
			}
			for _, table := range []string{"promotion_jobs", "promotion_daily_diagnostics"} {
				var count int64
				if err := db.Table(table).Count(&count).Error; err != nil {
					t.Fatal(err)
				}
				if count != 0 {
					t.Fatalf("outer rollback left %s rows: %d", table, count)
				}
			}
			var statement model.PromotionStatement
			if err := db.First(&statement, "id = ?", "closed").Error; err != nil || statement.Status != model.PromotionApproved {
				t.Fatalf("original snapshot changed: %+v %v", statement, err)
			}
		})
	}
}
