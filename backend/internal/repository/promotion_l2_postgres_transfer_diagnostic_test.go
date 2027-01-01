package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestPromotionL2PostgresTransferContentionAndEffectiveMonthQuota(t *testing.T) {
	first, second, _, _ := promotionL2PostgresFixture(t)
	parent := "l2-pg-parent"
	for _, id := range []string{parent, "l2-pg-child", "l2-pg-other", "l2-pg-customer"} {
		if err := first.Create(&model.User{ID: id, Username: id, Status: model.UserStatusActive}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := first.Create(&model.PromotionPartner{UserID: "l2-pg-other", Enabled: true, Level: 2, ParentPartnerID: &parent, RateBasisPoints: 200}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	left, right := l2PGParallel(t, first, second,
		func(db *gorm.DB) error {
			_, err := New(db).TransferPromotionCustomer("l2-pg-child", "l2-pg-customer", parent, "l2-pg-transfer-a", "return", now)
			return err
		},
		func(db *gorm.DB) error {
			_, err := New(db).TransferPromotionCustomer("l2-pg-child", "l2-pg-customer", parent, "l2-pg-transfer-b", "return", now)
			return err
		})
	if (left == nil) == (right == nil) {
		t.Fatalf("same customer competing transfers: left=%v right=%v", left, right)
	}
	var rows []model.PromotionBindingHistory
	if err := first.Where("user_id = ?", "l2-pg-customer").Order("starts_at").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].EndsAt == nil || !rows[0].EndsAt.Equal(rows[1].StartsAt) || rows[1].PartnerID != parent || rows[1].EndsAt != nil {
		t.Fatalf("overlap or missing return interval: %+v", rows)
	}
	if _, err := New(first).TransferPromotionCustomer(parent, "l2-pg-customer", "l2-pg-other", "l2-pg-down-other", "delegate", now.Add(48*time.Hour)); err != nil {
		t.Fatalf("L1 downline transfer: %v", err)
	}
	if _, err := New(second).TransferPromotionCustomer("l2-pg-other", "l2-pg-customer", parent, "l2-pg-return-other", "return again", now.Add(96*time.Hour)); err == nil {
		t.Fatal("second L2 transfer in same effective Beijing month was allowed")
	}
	rows = nil
	if err := first.Where("user_id = ?", "l2-pg-customer").Order("starts_at").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[1].EndsAt == nil || !rows[1].EndsAt.Equal(rows[2].StartsAt) || rows[2].PartnerID != "l2-pg-other" || rows[2].EndsAt != nil {
		t.Fatalf("L1 transfer or quota rejection changed timeline: %+v", rows)
	}
	if child, root, err := promotionLevel2OrderChain(first, "l2-pg-order"); err != nil || child != "l2-pg-child" || root != parent {
		t.Fatalf("historical order ownership changed: child=%s parent=%s err=%v", child, root, err)
	}
}

func TestPromotionL2PostgresDiagnosticSuccessSkipAndDelayedFinish(t *testing.T) {
	first, second, _, _ := promotionL2PostgresFixture(t)
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	var partner model.PromotionPartner
	if err := first.First(&partner, "user_id = ?", "l2-pg-parent").Error; err != nil {
		t.Fatal(err)
	}
	old, err := New(first).beginPromotionDiagnostic(partner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if err := New(first).finishPromotionDiagnostic(partner.UserID, old, now.Add(-time.Hour), "2026-11-03", "2026-11", context.DeadlineExceeded); err != nil {
		t.Fatal(err)
	}
	revision, month, err := New(first).runPromotionDailyAttempt(partner, now)
	if err != nil || month != "" || revision != old+1 {
		t.Fatalf("A accounting: rev=%d month=%s err=%v", revision, month, err)
	}
	if err := New(second).RunPromotionDaily(now); err != nil {
		t.Fatalf("B daily run: %v", err)
	}
	var row model.PromotionDailyDiagnostic
	if err := first.First(&row, "partner_id = ?", partner.UserID).Error; err != nil {
		t.Fatal(err)
	}
	if row.Revision != revision || row.Status != "failed" {
		t.Fatalf("B stole A revision or cleared fault: %+v", row)
	}
	if err := New(first).finishPromotionDiagnostic(partner.UserID, revision, now, "2026-11-04", month, nil); err != nil {
		t.Fatal(err)
	}
	if err := first.First(&row, "partner_id = ?", partner.UserID).Error; err != nil {
		t.Fatal(err)
	}
	if row.Revision != revision || row.Status != "succeeded" || row.Reason != "" || row.FailedMonth != "" {
		t.Fatalf("A success lost: %+v", row)
	}
	if err := New(second).finishPromotionDiagnostic(partner.UserID, old, now.Add(-time.Hour), "2026-11-03", "2026-11", errors.New("stale")); err != nil {
		t.Fatal(err)
	}
	if err := first.First(&row, "partner_id = ?", partner.UserID).Error; err != nil {
		t.Fatal(err)
	}
	if row.Revision != revision || row.Status != "succeeded" {
		t.Fatalf("stale diagnosis overwrote newer result: %+v", row)
	}
}

func TestPromotionL2PostgresDiagnosticAccountingRollbackAndRevision(t *testing.T) {
	first, second, _, _ := promotionL2PostgresFixture(t)
	now := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	var partner model.PromotionPartner
	if err := first.First(&partner, "user_id = ?", "l2-pg-parent").Error; err != nil {
		t.Fatal(err)
	}
	if err := first.Exec(`CREATE FUNCTION l2_test_fail_statement() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'l2_test_statement_failure'; END $$`).Error; err != nil {
		t.Fatal(err)
	}
	if err := first.Exec(`CREATE TRIGGER l2_test_fail_statement BEFORE INSERT ON promotion_statements FOR EACH ROW EXECUTE FUNCTION l2_test_fail_statement()`).Error; err != nil {
		t.Fatal(err)
	}
	revision, month, failure := New(first).runPromotionDailyAttempt(partner, now)
	if failure == nil || revision != 1 || month == "" {
		t.Fatalf("expected committed failure revision: rev=%d month=%s err=%v", revision, month, failure)
	}
	var job model.PromotionJob
	if err := first.Where("id = ?", partner.UserID).Limit(1).Find(&job).Error; err != nil {
		t.Fatal(err)
	}
	if job.CompletedDay != "" {
		t.Fatalf("failed accounting left success marker: %+v", job)
	}
	var statements int64
	if err := first.Model(&model.PromotionStatement{}).Where("partner_id = ?", partner.UserID).Count(&statements).Error; err != nil {
		t.Fatal(err)
	}
	if statements != 0 {
		t.Fatalf("failed accounting left %d statement rows", statements)
	}
	if err := New(second).finishPromotionDiagnostic(partner.UserID, revision, now, "2026-11-04", month, failure); err != nil {
		t.Fatal(err)
	}
	if err := first.Exec(`DROP TRIGGER l2_test_fail_statement ON promotion_statements`).Error; err != nil {
		t.Fatal(err)
	}
	if err := first.Exec(`DROP FUNCTION l2_test_fail_statement()`).Error; err != nil {
		t.Fatal(err)
	}
	newRevision, _, err := New(second).runPromotionDailyAttempt(partner, now)
	if err != nil || newRevision != revision+1 {
		t.Fatalf("recovery: rev=%d err=%v", newRevision, err)
	}
	if err := New(second).finishPromotionDiagnostic(partner.UserID, newRevision, now, "2026-11-04", "", nil); err != nil {
		t.Fatal(err)
	}
	if err := New(first).finishPromotionDiagnostic(partner.UserID, revision, now, "2026-11-04", month, failure); err != nil {
		t.Fatal(err)
	}
	var row model.PromotionDailyDiagnostic
	if err := first.First(&row, "partner_id = ?", partner.UserID).Error; err != nil {
		t.Fatal(err)
	}
	if row.Revision != newRevision || row.Status != "succeeded" || row.Reason != "" {
		t.Fatalf("old failure overwrote recovered result: %+v", row)
	}
}
