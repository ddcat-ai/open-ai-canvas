package repository

import (
	"math"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestPromotionSimulationRejectsCorruptTotals(t *testing.T) {
	for _, overlap := range []bool{false, true} {
		name := "integer_overflow"
		if overlap {
			name = "overlapping_rate_history"
		}
		t.Run(name, func(t *testing.T) {
			r, db := promotionTestRepo(t)
			start := time.Now().UTC().Add(-time.Hour)
			settled := start.Add(time.Minute)
			for _, row := range []any{
				&model.PromotionBinding{UserID: "customer", PartnerID: "partner", CreatedAt: start},
				&model.PromotionRate{ID: "a", PartnerID: "partner", RateBasisPoints: 500, StartsAt: start},
				&model.BillingOrder{ID: "a", UserID: "customer", IdempotencyKey: "a", Status: model.BillingStatusSettled, ActualAmountMicrocredits: math.MaxInt64, SettledAt: &settled},
			} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			syncPromotionHistory(t, db)
			if overlap {
				if err := db.Create(&model.PromotionRate{ID: "b", PartnerID: "partner", RateBasisPoints: 100, StartsAt: start}).Error; err != nil {
					t.Fatal(err)
				}
			} else {
				if err := db.Create(&model.BillingOrder{ID: "b", UserID: "customer", IdempotencyKey: "b", Status: model.BillingStatusSettled, ActualAmountMicrocredits: 1, SettledAt: &settled}).Error; err != nil {
					t.Fatal(err)
				}
			}
			rows, err := r.PromotionConsumption("partner", start, start.Add(time.Hour))
			if err == nil || len(rows) != 0 {
				t.Fatalf("unsafe partial totals: %+v %v", rows, err)
			}
		})
	}
}

func TestPromotionSimulationConcurrentSQLiteConfiguration(t *testing.T) {
	r, db := promotionTestRepo(t)
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	// Match the single-connection SQLite path; PostgreSQL concurrency is separate.
	conn.SetMaxOpenConns(1)
	if err := r.SavePromotionPartner("admin", "partner", true, 500, 0); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	start := make(chan struct{})
	results := make(chan error, 8)
	for i := range 8 {
		workers.Add(1)
		go func(rate int64) {
			defer workers.Done()
			<-start
			results <- r.SavePromotionPartner("admin", "partner", true, rate, 1)
		}(int64(i + 100))
	}
	close(start)
	workers.Wait()
	close(results)
	var passed, rejected int
	for err := range results {
		if err == nil {
			passed++
		} else if err == ErrPromotionConflict {
			rejected++
		} else {
			t.Fatal(err)
		}
	}
	if passed != 1 || rejected != 7 {
		t.Fatalf("passed=%d rejected=%d", passed, rejected)
	}
	var audits, open int64
	if err := db.Model(&model.PromotionAudit{}).Count(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.PromotionRate{}).Where("ends_at IS NULL").Count(&open).Error; err != nil {
		t.Fatal(err)
	}
	if audits != 2 || open != 1 {
		t.Fatalf("audits=%d open=%d", audits, open)
	}
}
