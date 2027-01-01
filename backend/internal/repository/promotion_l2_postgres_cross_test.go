package repository

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

type l2PGResult struct {
	name string
	err  error
}

func l2PGParallel(t *testing.T, first, second *gorm.DB, left, right func(*gorm.DB) error) (error, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	gate := first.Begin()
	if gate.Error != nil {
		t.Fatal(gate.Error)
	}
	defer gate.Rollback()
	if err := lockPromotionPartner(gate, "l2-pg-parent"); err != nil {
		t.Fatal(err)
	}
	results := make(chan l2PGResult, 2)
	go func() { results <- l2PGResult{"left", left(first.WithContext(ctx))} }()
	go func() { results <- l2PGResult{"right", right(second.WithContext(ctx))} }()
	// Release the parent row only after both independent clients have started.
	// Never query lock state through the transaction holding the gate.
	time.Sleep(150 * time.Millisecond)
	if err := gate.Commit().Error; err != nil {
		t.Fatal(err)
	}
	var leftErr, rightErr error
	for i := 0; i < 2; i++ {
		select {
		case result := <-results:
			if result.name == "left" {
				leftErr = result.err
			} else {
				rightErr = result.err
			}
		case <-ctx.Done():
			t.Fatal("cross-business PostgreSQL operations timed out")
		}
	}
	return leftErr, rightErr
}

func l2PGRefund(t *testing.T, db *gorm.DB, now time.Time) error {
	t.Helper()
	_, err := New(db).RefundPromotionConsumption("admin", "l2-pg-child", "l2-pg-order", "cross-business-refund", "refund", 50_000_000, now)
	return err
}

func l2PGRefundState(t *testing.T, db *gorm.DB, expectedCost *int64) {
	t.Helper()
	var order model.BillingOrder
	var account model.CreditAccount
	if err := db.First(&order, "id = ?", "l2-pg-order").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&account, "user_id = ?", "l2-pg-customer").Error; err != nil {
		t.Fatal(err)
	}
	if order.SettledRefundMicrocredits != 50_000_000 || account.AvailableMicrocredits != 150_000_000 || account.Version != 1 {
		t.Fatalf("refund state order=%d account=%d version=%d", order.SettledRefundMicrocredits, account.AvailableMicrocredits, account.Version)
	}
	if expectedCost == nil && order.SettledCostMicrocredits != nil || expectedCost != nil && (order.SettledCostMicrocredits == nil || *order.SettledCostMicrocredits != *expectedCost) {
		t.Fatalf("cost changed unexpectedly: %v", order.SettledCostMicrocredits)
	}
	var refunds []model.PromotionRefund
	if err := db.Where("billing_order_id = ?", order.ID).Find(&refunds).Error; err != nil {
		t.Fatal(err)
	}
	if len(refunds) != 2 {
		t.Fatalf("expected one L1 and one L2 refund, got %d", len(refunds))
	}
	var ledger int64
	if err := db.Model(&model.CreditLedgerEntry{}).Where("billing_order_id = ? AND type = ?", order.ID, model.CreditLedgerRefund).Count(&ledger).Error; err != nil {
		t.Fatal(err)
	}
	if ledger != 1 {
		t.Fatalf("expected one credit ledger refund, got %d", ledger)
	}
}

func TestPromotionL2PostgresRefundVersusStatementApproval(t *testing.T) {
	first, second, _, _ := promotionL2PostgresFixture(t)
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	statement, err := New(first).RefreshPromotionMonth("l2-pg-parent", "2026-11", now)
	if err != nil {
		t.Fatal(err)
	}
	if statement.Status != model.PromotionDraft {
		t.Fatalf("unexpected initial statement status %s", statement.Status)
	}
	refundErr, approvalErr := l2PGParallel(t, first, second,
		func(db *gorm.DB) error { return l2PGRefund(t, db, now) },
		func(db *gorm.DB) error {
			_, err := New(db).ApprovePromotionStatement("admin", statement.ID, statement.Version, now)
			return err
		})
	if refundErr != nil {
		t.Fatalf("refund: %v", refundErr)
	}
	l2PGRefundState(t, first, ptrInt64(95_000_000))
	var approved model.PromotionStatement
	if err := first.First(&approved, "id = ?", statement.ID).Error; err != nil {
		t.Fatal(err)
	}
	if approvalErr == nil {
		if approved.Status == model.PromotionDraft {
			t.Fatal("approval returned success without closing statement")
		}
		var adjustment model.PromotionStatement
		if err := first.First(&adjustment, "partner_id = ? AND month = ?", "l2-pg-parent", "2026-12").Error; err != nil {
			t.Fatal(err)
		}
		if adjustment.AdjustmentNumerator == "" || adjustment.AdjustmentNumerator == "0" {
			t.Fatalf("approved prior month lost refund adjustment: %+v", adjustment)
		}
	} else if approved.Status != model.PromotionDraft {
		t.Fatalf("approval failed but status changed: %s (%v)", approved.Status, approvalErr)
	}
}

func TestPromotionL2PostgresRefundVersusCostResolution(t *testing.T) {
	first, second, _, now := promotionL2PostgresFixture(t)
	if err := first.Model(&model.BillingOrder{}).Where("id = ?", "l2-pg-order").Update("settled_cost_microcredits", nil).Error; err != nil {
		t.Fatal(err)
	}
	refundErr, costErr := l2PGParallel(t, first, second,
		func(db *gorm.DB) error { return l2PGRefund(t, db, now) },
		func(db *gorm.DB) error {
			return New(db).ResolvePromotionCost("admin", "l2-pg-child", "l2-pg-order", "cost evidence", 95_000_000, now)
		})
	if refundErr != nil || costErr != nil {
		t.Fatalf("refund=%v cost=%v", refundErr, costErr)
	}
	l2PGRefundState(t, first, ptrInt64(95_000_000))
	var pending int64
	if err := first.Model(&model.PromotionRefund{}).Where("billing_order_id = ? AND calculation_pending = ?", "l2-pg-order", true).Count(&pending).Error; err != nil {
		t.Fatal(err)
	}
	if pending != 0 {
		t.Fatalf("cost resolution left %d pending refund rows", pending)
	}
}

func TestPromotionL2PostgresRefundVersusDisable(t *testing.T) {
	first, second, _, now := promotionL2PostgresFixture(t)
	for _, id := range []string{"l2-pg-parent", "l2-pg-child"} {
		if err := first.Create(&model.User{ID: id, Username: id, Status: model.UserStatusActive}).Error; err != nil {
			t.Fatal(err)
		}
	}
	var before model.PromotionBindingHistory
	if err := first.First(&before, "id = ?", "l2-pg-history").Error; err != nil {
		t.Fatal(err)
	}
	refundErr, disableErr := l2PGParallel(t, first, second,
		func(db *gorm.DB) error { return l2PGRefund(t, db, now) },
		func(db *gorm.DB) error {
			return New(db).DisablePromotionLevel2("admin", "l2-pg-child", now.Add(time.Second))
		})
	if refundErr != nil || disableErr != nil {
		t.Fatalf("refund=%v disable=%v", refundErr, disableErr)
	}
	l2PGRefundState(t, first, ptrInt64(95_000_000))
	var after model.PromotionBindingHistory
	if err := first.First(&after, "id = ?", before.ID).Error; err != nil {
		t.Fatal(err)
	}
	if after.UserID != before.UserID || after.PartnerID != before.PartnerID || !after.StartsAt.Equal(before.StartsAt) || after.EndsAt != nil {
		t.Fatalf("historical ownership changed: before=%+v after=%+v", before, after)
	}
	var child model.PromotionPartner
	if err := first.First(&child, "user_id = ?", "l2-pg-child").Error; err != nil {
		t.Fatal(err)
	}
	if child.Enabled {
		t.Fatal("L2 not disabled")
	}
	var refunds []model.PromotionRefund
	if err := first.Where("billing_order_id = ?", "l2-pg-order").Find(&refunds).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range refunds {
		if row.CalculationPending {
			t.Fatal("known-cost refund unexpectedly pending")
		}
	}
}
