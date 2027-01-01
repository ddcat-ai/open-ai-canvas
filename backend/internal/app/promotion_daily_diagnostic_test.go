package app

import (
	"errors"
	"gorm.io/gorm"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func TestPromotionDailyDiagnosticRecovery(t *testing.T) {
	f, start, now := promotionSettlementFixture(t)
	if err := f.db.AutoMigrate(&model.PromotionDailyDiagnostic{}); err != nil {
		t.Fatal(err)
	}
	settlementOrder(t, f, "diagnostic-good", start.Add(time.Hour), 100_000_000, nil)
	bad := model.PromotionPartner{UserID: "aaa-bad", Enabled: true, CreatedAt: start}
	if err := f.db.Create(&bad).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.PromotionRate{ID: "diagnostic-bad", PartnerID: bad.UserID, RateBasisPoints: 10001, StartsAt: start}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.s.repo.RunPromotionDaily(now); err == nil {
		t.Fatal("expected failing partner")
	}
	status, err := f.s.repo.PromotionDailyStatus(bad.UserID)
	if err != nil || status.Status != "failed" || status.FailedMonth == "" || status.AttemptedAt == nil || status.Summary != "汇总失败，请查服务端日志" {
		t.Fatalf("diagnostic %+v %v", status, err)
	}
	var count int64
	f.db.Model(&model.PromotionJob{}).Where("id = ?", bad.UserID).Count(&count)
	if count != 0 {
		t.Fatal("failed job committed")
	}
	f.db.Model(&model.PromotionStatement{}).Where("partner_id = ?", bad.UserID).Count(&count)
	if count != 0 {
		t.Fatal("failed snapshot committed")
	}
	good, err := f.s.repo.PromotionDailyStatus("partner")
	if err != nil || good.Status != "succeeded" || good.CompletedDay == "" {
		t.Fatalf("good partner blocked %+v %v", good, err)
	}
	if err := f.db.Model(&model.PromotionRate{}).Where("id = ?", "diagnostic-bad").Update("rate_basis_points", 500).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.s.repo.RunPromotionDaily(now); err != nil {
		t.Fatal(err)
	}
	status, err = f.s.repo.PromotionDailyStatus(bad.UserID)
	if err != nil || status.Status != "succeeded" || status.Reason != "" || status.FailedMonth != "" || status.CompletedDay == "" {
		t.Fatalf("recovery %+v %v", status, err)
	}
	// A successful day may coexist with a later active failure; a skipped retry must retain it.
	if err := f.db.Model(&model.PromotionDailyDiagnostic{}).Where("partner_id = ?", bad.UserID).Updates(map[string]any{"status": "failed", "reason": "timeout", "summary": "private SQL must not leak"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.s.repo.RunPromotionDaily(now); err != nil {
		t.Fatal(err)
	}
	status, err = f.s.repo.PromotionDailyStatus(bad.UserID)
	if err != nil || status.Status != "failed" || status.Reason != "timeout" || status.Summary != "汇总超时，等待下一次重试" {
		t.Fatalf("skip cleared failure %+v %v", status, err)
	}
}

func TestPromotionDiagnosticWriteFailureKeepsAccountingError(t *testing.T) {
	f, start, now := promotionSettlementFixture(t)
	if err := f.db.AutoMigrate(&model.PromotionDailyDiagnostic{}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.PromotionPartner{UserID: "aaa-bad", Enabled: true, CreatedAt: start}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.PromotionRate{ID: "bad-diag", PartnerID: "aaa-bad", RateBasisPoints: 10001, StartsAt: start}).Error; err != nil {
		t.Fatal(err)
	}
	attempted := 0
	if err := f.db.Callback().Update().Before("gorm:update").Register("diagnostic_failure", func(tx *gorm.DB) {
		if tx.Statement.Table == "promotion_daily_diagnostics" {
			attempted++
			tx.AddError(errors.New("diagnostic storage unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer f.db.Callback().Update().Remove("diagnostic_failure")
	err := f.s.repo.RunPromotionDaily(now)
	if err == nil || !strings.Contains(err.Error(), "aaa-bad") || strings.Contains(err.Error(), "diagnostic storage unavailable") {
		t.Fatalf("original accounting failure lost: %v", err)
	}
	var job model.PromotionJob
	if err := f.db.First(&job, "id = ?", "partner").Error; err != nil || job.CompletedDay == "" {
		t.Fatalf("healthy partner blocked: %+v %v", job, err)
	}
	if attempted < 2 {
		t.Fatal("diagnostic failure not exercised for both partners")
	}
}
