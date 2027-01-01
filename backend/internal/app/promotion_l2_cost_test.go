package app

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func (f *shareFixture) pendingIDs(t *testing.T, partner string) ([]string, int64) {
	t.Helper()
	items, total, err := f.s.repo.PromotionPendingCosts(partner, f.month, f.monthEnd.Add(time.Hour), 20, 0)
	if err != nil {
		t.Fatalf("pending costs %s: %v", partner, err)
	}
	ids := []string{}
	for _, item := range items {
		ids = append(ids, item.OrderID)
	}
	return ids, total
}

func (f *shareFixture) resolve(t *testing.T, partner, order string, amount int64) error {
	t.Helper()
	return f.s.repo.ResolvePromotionCost("admin", partner, order, "invoice", amount, f.monthEnd.Add(time.Hour))
}

func (f *shareFixture) storedCost(t *testing.T, order string) *int64 {
	t.Helper()
	var o model.BillingOrder
	if err := f.db.First(&o, "id = ?", order).Error; err != nil {
		t.Fatal(err)
	}
	return o.SettledCostMicrocredits
}

// Cap off, unknown cost on the L2's customer: the L1 total needs no cost, the
// L2 share does. Both lists show the order, resolution refreshes both
// statements, and both can then be approved.
func TestPromotionL2CostCapOffListResolveApprove(t *testing.T) {
	f := newShareFixture(t)
	if _, err := f.s.repo.SavePromotionCapPolicy("admin", false, 4000, 1, f.base.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	at := f.base.Add(24 * time.Hour)
	f.order(t, "l2", "stranger", at, 100_000_000, nil)
	f.order(t, "direct", "customer", at, 100_000_000, nil)
	l1, _ := f.refresh(t, "partner")
	if l1.PendingOrderCount != 0 || !l1.DownlinePending {
		t.Fatalf("L1 before: pending=%d downlinePending=%v", l1.PendingOrderCount, l1.DownlinePending)
	}
	// L1 list = direct pending orders + orders waiting only for the L2 share.
	// The direct order is uncapped with the cap off, so it is not listed.
	for _, partner := range []string{"partner", "invitee"} {
		ids, total := f.pendingIDs(t, partner)
		if total != 1 || len(ids) != 1 || ids[0] != "l2" {
			t.Fatalf("%s pending list %v total %d, want [l2]", partner, ids, total)
		}
	}
	// The direct order keeps the level 1 rule: nothing to resolve.
	if err := f.resolve(t, "partner", "direct", 10_000_000); err == nil || err.Error() != "该订单未启用毛利封顶" {
		t.Fatalf("direct resolve with cap off = %v", err)
	}
	if err := f.resolve(t, "partner", "l2", 90_000_000); err != nil {
		t.Fatalf("resolve via L1: %v", err)
	}
	if c := f.storedCost(t, "l2"); c == nil || *c != 90_000_000 {
		t.Fatalf("cost not stored: %v", c)
	}
	// Refreshed in the same transaction: no pending left on either level.
	var stored []model.PromotionStatement
	f.db.Where("month = ?", f.month).Find(&stored)
	for _, s := range stored {
		if s.PendingOrderCount != 0 || s.DownlinePending {
			t.Fatalf("statement %s still pending after resolution", s.PartnerID)
		}
	}
	for _, partner := range []string{"partner", "invitee"} {
		if ids, total := f.pendingIDs(t, partner); total != 0 || len(ids) != 0 {
			t.Fatalf("%s still lists %v", partner, ids)
		}
	}
	// Gross 10M. L1 uncapped: direct 5e10 + L2 customer 5e10; L2 min(3e10, 10M×2000 = 2e10).
	f.expect(t, "50000000000", "50000000000", "20000000000")
	for _, partner := range []string{"partner", "invitee"} {
		if err := f.approve(t, partner); err != nil {
			t.Fatalf("approve %s: %v", partner, err)
		}
	}
}

// Cap on, unknown cost: the L1 list shows the order and its count matches the
// statement's pending count. Resolving via the L2 refreshes both levels.
func TestPromotionL2CostCapOnListMatchesStatement(t *testing.T) {
	f := newShareFixture(t)
	at := f.base.Add(24 * time.Hour)
	f.order(t, "l2", "stranger", at, 100_000_000, nil)
	f.order(t, "direct", "customer", at, 100_000_000, nil)
	l1, _ := f.refresh(t, "partner")
	l2, _ := f.refresh(t, "invitee")
	ids, total := f.pendingIDs(t, "partner")
	if total != l1.PendingOrderCount || total != 2 || len(ids) != 2 {
		t.Fatalf("L1 pending list %v total %d, statement count %d", ids, total, l1.PendingOrderCount)
	}
	ids, total = f.pendingIDs(t, "invitee")
	if total != l2.PendingOrderCount || total != 1 || ids[0] != "l2" {
		t.Fatalf("L2 pending list %v total %d, statement count %d", ids, total, l2.PendingOrderCount)
	}
	if err := f.approve(t, "partner"); err == nil {
		t.Fatal("L1 approved with pending costs")
	}
	if err := f.resolve(t, "invitee", "l2", 95_000_000); err != nil {
		t.Fatalf("resolve via L2: %v", err)
	}
	if err := f.resolve(t, "partner", "direct", 95_000_000); err != nil {
		t.Fatalf("resolve direct order: %v", err)
	}
	// Gross 5M on both. L1 min(5e10, 2e10) = 2e10 each; L2 min(3e10, 1e10) = 1e10.
	f.expect(t, "20000000000", "20000000000", "10000000000")
	for _, partner := range []string{"partner", "invitee"} {
		if ids, total := f.pendingIDs(t, partner); total != 0 {
			t.Fatalf("%s still lists %v", partner, ids)
		}
		if err := f.approve(t, partner); err != nil {
			t.Fatalf("approve %s: %v", partner, err)
		}
	}
}

func TestPromotionL2CostRejectsWrongPartner(t *testing.T) {
	f := newShareFixture(t)
	other := &model.User{ID: "other-l1", Username: "other-l1", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := f.db.Create(other).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.s.ConfigurePromotionPartner(f.admin, PromotionPartnerRequest{UserID: "other-l1", Enabled: true, RateBasisPoints: 900, Version: 0}); err != nil {
		t.Fatal(err)
	}
	f.order(t, "l2", "stranger", f.base.Add(24*time.Hour), 100_000_000, nil)
	for _, partner := range []string{"other-l1", "customer"} {
		if err := f.resolve(t, partner, "l2", 90_000_000); err == nil || err.Error() != "该订单结算时不属于此推广人" {
			t.Fatalf("resolve via %s = %v", partner, err)
		}
	}
	if c := f.storedCost(t, "l2"); c != nil {
		t.Fatalf("cost written by a rejected call: %d", *c)
	}
	// The app layer maps it to a 400 like every other promotion rule.
	err := f.s.ResolvePromotionCost(f.admin, "other-l1", PromotionCostRequest{OrderID: "l2", Microcredits: "90000000", Reason: "invoice"})
	expectStatus(t, err, 400, "该订单结算时不属于此推广人")
}

// Cap on, L2 disabled, then its old customer settles an order with unknown
// cost. The L1 earns the full share and needs the cost, so the order is listed
// for the L1 and can be resolved via the L1 or the L2; afterwards the L1
// statement can be approved with the full amount and the L2 share is 0.
func TestPromotionL2CostAfterL2DisabledResolvesViaEitherLevel(t *testing.T) {
	for _, via := range []string{"partner", "invitee"} {
		t.Run("via "+via, func(t *testing.T) {
			f := newShareFixture(t)
			f.setNow(t, f.base.Add(time.Hour))
			if err := f.s.DisablePromotionLevel2(f.admin, "invitee"); err != nil {
				t.Fatal(err)
			}
			f.order(t, "l2", "stranger", f.base.Add(24*time.Hour), 100_000_000, nil)
			l1, _ := f.refresh(t, "partner")
			if l1.PendingOrderCount != 1 {
				t.Fatalf("L1 pending count = %d, want 1", l1.PendingOrderCount)
			}
			if ids, total := f.pendingIDs(t, "partner"); total != 1 || len(ids) != 1 || ids[0] != "l2" {
				t.Fatalf("L1 pending list %v total %d, want [l2]", ids, total)
			}
			if err := f.approve(t, "partner"); err == nil {
				t.Fatal("L1 approved with a pending cost")
			}
			if err := f.resolve(t, via, "l2", 90_000_000); err != nil {
				t.Fatalf("resolve via %s: %v", via, err)
			}
			if c := f.storedCost(t, "l2"); c == nil || *c != 90_000_000 {
				t.Fatalf("cost not stored: %v", c)
			}
			// Gross 10M, cap 40%: L1 min(5e10, 4e10) = 4e10; L2 disabled, share 0.
			f.expect(t, "0", "40000000000", "0")
			if ids, total := f.pendingIDs(t, "partner"); total != 0 {
				t.Fatalf("L1 still lists %v", ids)
			}
			if err := f.approve(t, "partner"); err != nil {
				t.Fatalf("approve L1: %v", err)
			}
		})
	}
}
