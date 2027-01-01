package app

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestPromotionL2DisabledSettlementRefundReplay(t *testing.T) {
	f := newShareFixture(t)
	at := f.base.Add(24 * time.Hour)
	f.setNow(t, at)
	if err := f.s.DisablePromotionLevel2(f.admin, "invitee"); err != nil {
		t.Fatal(err)
	}
	f.order(t, "disabled-settlement", "stranger", at.Add(time.Hour), 100_000_000, cost(95_000_000))
	if err := f.db.Model(&model.CreditAccount{}).Where("user_id = ?", "stranger").Update("available_microcredits", 100_000_000).Error; err != nil {
		t.Fatal(err)
	}

	var before model.CreditAccount
	if err := f.db.First(&before, "user_id = ?", "stranger").Error; err != nil {
		t.Fatal(err)
	}
	row, err := f.refund(t, "invitee", "disabled-settlement", "disabled-replay", 50_000_000)
	if err != nil || row == nil || row.PartnerID != "partner" {
		t.Fatalf("first refund through historical L2: %+v %v", row, err)
	}

	state := func() string {
		t.Helper()
		var account model.CreditAccount
		var order model.BillingOrder
		if err := f.db.First(&account, "user_id = ?", "stranger").Error; err != nil {
			t.Fatal(err)
		}
		if err := f.db.First(&order, "id = ?", "disabled-settlement").Error; err != nil {
			t.Fatal(err)
		}
		var refunds, ledger, audits int64
		for _, item := range []struct {
			model any
			count *int64
		}{{&model.PromotionRefund{}, &refunds}, {&model.CreditLedgerEntry{}, &ledger}, {&model.PromotionAudit{}, &audits}} {
			if err := f.db.Model(item.model).Count(item.count).Error; err != nil {
				t.Fatal(err)
			}
		}
		return fmt.Sprint(account.AvailableMicrocredits, ":", account.Version, ":", order.SettledRefundMicrocredits, ":", refunds, ":", ledger, ":", audits)
	}
	initial := state()
	var account model.CreditAccount
	var order model.BillingOrder
	if err := f.db.First(&account, "user_id = ?", "stranger").Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.First(&order, "id = ?", "disabled-settlement").Error; err != nil {
		t.Fatal(err)
	}
	if account.AvailableMicrocredits != before.AvailableMicrocredits+50_000_000 || order.SettledRefundMicrocredits != 50_000_000 {
		t.Fatalf("first refund balance/order: %+v %+v", account, order)
	}
	if rows := f.refundRows(t, "disabled-settlement"); len(rows) != 1 || rows["partner"].ID != row.ID {
		t.Fatalf("expected only L1 refund row: %+v", rows)
	}
	var refundLedger int64
	if err := f.db.Model(&model.CreditLedgerEntry{}).Where("billing_order_id = ? AND type = ?", "disabled-settlement", model.CreditLedgerRefund).Count(&refundLedger).Error; err != nil {
		t.Fatal(err)
	}
	if refundLedger != 1 {
		t.Fatalf("refund ledger entries = %d, want 1", refundLedger)
	}

	for _, partner := range []string{"invitee", "partner"} {
		replay, err := f.refund(t, partner, "disabled-settlement", "disabled-replay", 50_000_000)
		if err != nil || replay == nil || replay.ID != row.ID || replay.PartnerID != "partner" {
			t.Fatalf("%s replay: %+v %v", partner, replay, err)
		}
		if got := state(); got != initial {
			t.Fatalf("%s replay wrote: %s != %s", partner, got, initial)
		}
	}
	for _, variant := range []struct {
		amount int64
		reason string
	}{{40_000_000, "refund"}, {50_000_000, "changed reason"}} {
		_, err := f.s.repo.RefundPromotionConsumption("admin", "invitee", "disabled-settlement", "disabled-replay", variant.reason, variant.amount, f.monthEnd.Add(2*time.Hour))
		if !errors.Is(err, repository.ErrPromotionStatement) {
			t.Fatalf("changed request accepted: %v", err)
		}
		if got := state(); got != initial {
			t.Fatalf("changed request wrote: %s != %s", got, initial)
		}
	}
	if _, err := f.refund(t, "customer", "disabled-settlement", "disabled-replay", 50_000_000); !errors.Is(err, repository.ErrPromotionRefundOwner) {
		t.Fatalf("non-owner replay: %v", err)
	}
	if got := state(); got != initial {
		t.Fatalf("non-owner replay wrote: %s != %s", got, initial)
	}
}
