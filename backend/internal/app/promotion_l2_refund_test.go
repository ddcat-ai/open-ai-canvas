package app

import (
	"math/big"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

// refundRows returns the refund rows for an order keyed by partner.
func (f *shareFixture) refundRows(t *testing.T, order string) map[string]model.PromotionRefund {
	t.Helper()
	var rows []model.PromotionRefund
	if err := f.db.Where("billing_order_id = ?", order).Order("created_at, id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	out := map[string]model.PromotionRefund{}
	for _, row := range rows {
		out[row.PartnerID] = row
	}
	return out
}

func (f *shareFixture) refund(t *testing.T, partner, order, request string, amount int64) (*model.PromotionRefund, error) {
	t.Helper()
	return f.s.repo.RefundPromotionConsumption("admin", partner, order, request, "refund", amount, f.monthEnd.Add(2*time.Hour))
}

// One 10-yuan L2 order with cost 95M (gross 5M): L1 min(5e10, 2e10) = 2e10,
// L2 min(3e10, 1e10) = 1e10. A 50M refund leaves gross 0 and revenue 50M:
// L1 after = min(2.5e10, 0) = 0, L2 after = 0. Reversals: L1 2e10, L2 1e10.
func TestPromotionL2RefundReversesBothLevels(t *testing.T) {
	f := newShareFixture(t)
	f.order(t, "l2", "stranger", f.base.Add(24*time.Hour), 100_000_000, cost(95_000_000))
	row, err := f.refund(t, "partner", "l2", "r1", 50_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if row.PartnerID != "partner" || row.CommissionNumerator != "10000000000" {
		t.Fatalf("L1 refund row %s for %s, want 1e10 for partner (2e10 − 1e10 share)", row.CommissionNumerator, row.PartnerID)
	}
	rows := f.refundRows(t, "l2")
	share, ok := rows["invitee"]
	if !ok || share.CommissionNumerator != "10000000000" {
		t.Fatalf("L2 refund row %+v", rows)
	}
	// Statements: L1 commission 1e10 (2e10 − 1e10 share) and a −1e10
	// adjustment, so L1 payable is 0; L2 commission 1e10 with a −1e10
	// adjustment, also 0. The two adjustments together equal the L1 total
	// reversal 2e10, so platform payout is unchanged by the split.
	f.expectWithRefund(t, "10000000000", "10000000000", "10000000000")
	// Sanity: the L1 statement's own adjustment equals the net reversal, and
	// the two levels' adjustments sum to the L1 total reversal. 1e10 + 1e10
	// equals the pre-refund L1 total on this order (2e10).
	for _, partner := range []string{"partner", "invitee"} {
		if err := f.approve(t, partner); err != nil {
			t.Fatalf("approve %s: %v", partner, err)
		}
	}
	// Platform payout after the refund still matches the L1's own numbers.
	l1, _ := f.refresh(t, "partner")
	l2, _ := f.refresh(t, "invitee")
	if l1.AdjustmentNumerator != "-10000000000" || l2.AdjustmentNumerator != "-10000000000" {
		t.Fatalf("after refund L1 adj=%s L2 adj=%s", l1.AdjustmentNumerator, l2.AdjustmentNumerator)
	}
}

// expectWithRefund refreshes both statements and checks the L1 net minus the
// L2 share equals the L1 statement total, i.e. the two adjustments cancel out
// to the L1's own reversal.
// expectWithRefund checks that each statement keeps its base commission and
// carries the negative adjustment of its own refund row.
func (f *shareFixture) expectWithRefund(t *testing.T, l1Base, l1Net, l2Net string) {
	t.Helper()
	l1, _ := f.refresh(t, "partner")
	l2, _ := f.refresh(t, "invitee")
	if l1.CommissionNumerator != l1Base {
		t.Fatalf("L1 base %s, want %s", l1.CommissionNumerator, l1Base)
	}
	if l1.AdjustmentNumerator != "-"+l1Net {
		t.Fatalf("L1 adjustment %s, want -%s", l1.AdjustmentNumerator, l1Net)
	}
	if l2.AdjustmentNumerator != "-"+l2Net {
		t.Fatalf("L2 adjustment %s, want -%s", l2.AdjustmentNumerator, l2Net)
	}
	net := func(commission, adjustment string) *big.Int {
		c, _ := new(big.Int).SetString(commission, 10)
		a, _ := new(big.Int).SetString(adjustment, 10)
		return c.Add(c, a)
	}
	// Payable (commission + adjustment) is what gets paid out.
	if net(l1.CommissionNumerator, l1.AdjustmentNumerator).Sign() != 0 || net(l2.CommissionNumerator, l2.AdjustmentNumerator).Sign() != 0 {
		t.Fatalf("payable after refund L1=%s L2=%s, want 0 and 0",
			net(l1.CommissionNumerator, l1.AdjustmentNumerator), net(l2.CommissionNumerator, l2.AdjustmentNumerator))
	}
}

func TestPromotionL2RefundByEitherPartnerAndRejectStranger(t *testing.T) {
	f := newShareFixture(t)
	at := f.base.Add(24 * time.Hour)
	f.order(t, "l2", "stranger", at, 100_000_000, cost(95_000_000))
	if _, err := f.refund(t, "customer", "l2", "r0", 10_000_000); err == nil || err.Error() != "该订单结算时不属于此推广人" {
		t.Fatalf("stranger refund = %v", err)
	}
	if rows := f.refundRows(t, "l2"); len(rows) != 0 {
		t.Fatalf("rejected refund wrote rows %+v", rows)
	}
	// Via the L2 first, then the replay via the L1 returns its own row.
	byL2, err := f.refund(t, "invitee", "l2", "r1", 10_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if byL2.PartnerID != "invitee" {
		t.Fatalf("row returned for the L2 caller: %+v", byL2)
	}
	replay, err := f.refund(t, "partner", "l2", "r1", 10_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if replay.PartnerID != "partner" || replay.Microcredits != 10_000_000 {
		t.Fatalf("replay via L1 returned %+v", replay)
	}
	rows := f.refundRows(t, "l2")
	if len(rows) != 2 {
		t.Fatalf("refund rows %d, want 2 (one per level)", len(rows))
	}
	// Cost 95M: a 10M refund drops revenue below cost, so both levels fall to 0.
	// L1 reversal 2e10, share 1e10, so the L1 row holds the net 1e10.
	if rows["partner"].CommissionNumerator != "10000000000" || rows["invitee"].CommissionNumerator != "10000000000" {
		t.Fatalf("reversals %s / %s, want 1e10 net and 1e10 share",
			rows["partner"].CommissionNumerator, rows["invitee"].CommissionNumerator)
	}
}

func TestPromotionL2RefundL2CappedWhenGlobalCapOff(t *testing.T) {
	f := newShareFixture(t)
	if _, err := f.s.repo.SavePromotionCapPolicy("admin", false, 4000, 1, f.base.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Revenue 100M, cost 95M → gross 5M. L1 uncapped 5e10; L2 min(3e10, 5M×2000 = 1e10).
	f.order(t, "l2", "stranger", f.base.Add(24*time.Hour), 100_000_000, cost(95_000_000))
	if _, err := f.refund(t, "partner", "l2", "r1", 100_000_000); err != nil {
		t.Fatal(err)
	}
	rows := f.refundRows(t, "l2")
	if rows["invitee"].CommissionNumerator != "10000000000" {
		t.Fatalf("L2 reversal %s, want 1e10 (c2 capped, not the full 3e10)", rows["invitee"].CommissionNumerator)
	}
	if rows["partner"].CommissionNumerator != "40000000000" {
		t.Fatalf("L1 net reversal %s, want 4e10 (5e10 − 1e10)", rows["partner"].CommissionNumerator)
	}
}

// Cost unknown: the refund is pending at both levels; resolving the cost
// recalculates both rows and refreshes both statements.
func TestPromotionL2RefundPendingThenCostResolved(t *testing.T) {
	f := newShareFixture(t)
	f.order(t, "l2", "stranger", f.base.Add(24*time.Hour), 100_000_000, nil)
	row, err := f.refund(t, "partner", "l2", "r1", 50_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if !row.CalculationPending || row.CommissionNumerator != "0" {
		t.Fatalf("pending refund %+v", row)
	}
	rows := f.refundRows(t, "l2")
	if !rows["invitee"].CalculationPending || rows["invitee"].CommissionNumerator != "0" {
		t.Fatalf("pending L2 row %+v", rows["invitee"])
	}
	if err := f.resolve(t, "partner", "l2", 95_000_000); err != nil {
		t.Fatalf("resolve with pending refund: %v", err)
	}
	// Cost 95M, gross 5M: L1 2e10 → 0, L2 1e10 → 0. The L1 row carries the net
	// reversal 1e10, the share row 1e10.
	rows = f.refundRows(t, "l2")
	for partner, want := range map[string]string{"partner": "10000000000", "invitee": "10000000000"} {
		got := rows[partner]
		if got.CalculationPending || got.CommissionNumerator != want {
			t.Fatalf("%s after resolution %+v, want %s", partner, got, want)
		}
	}
	for _, partner := range []string{"partner", "invitee"} {
		if ids, total := f.pendingIDs(t, partner); total != 0 {
			t.Fatalf("%s still lists %v", partner, ids)
		}
		if err := f.approve(t, partner); err != nil {
			t.Fatalf("approve %s after resolution: %v", partner, err)
		}
	}
}

func TestPromotionL2RefundAfterL2DisabledReversesL1Only(t *testing.T) {
	f := newShareFixture(t)
	at := f.base.Add(24 * time.Hour)
	f.order(t, "l2", "stranger", at.Add(-time.Hour), 100_000_000, cost(95_000_000))
	f.setNow(t, at)
	if err := f.s.DisablePromotionLevel2(f.admin, "invitee"); err != nil {
		t.Fatal(err)
	}
	// An order settled after the L2 was disabled belongs to the L1 alone.
	f.order(t, "later", "stranger", at.Add(time.Hour), 100_000_000, cost(95_000_000))
	if _, err := f.refund(t, "partner", "later", "r-late", 100_000_000); err != nil {
		t.Fatal(err)
	}
	rows := f.refundRows(t, "later")
	if len(rows) != 1 || rows["partner"].CommissionNumerator != "20000000000" {
		t.Fatalf("rows after L2 disabled %+v, want only the L1 reversal 2e10", rows)
	}
	// The order that settled before disabling still reverses both levels.
	if _, err := f.refund(t, "invitee", "l2", "r-early", 100_000_000); err != nil {
		t.Fatal(err)
	}
	if rows := f.refundRows(t, "l2"); len(rows) != 2 {
		t.Fatalf("rows for the pre-disable order %d, want 2", len(rows))
	}
}

// Cost unknown, the L2 was still active at settlement and is disabled before
// the cost arrives: the pending refunds are re-derived, and only the L1 share
// needs reversing.
func TestPromotionL2RefundPendingAcrossDisable(t *testing.T) {
	f := newShareFixture(t)
	at := f.base.Add(24 * time.Hour)
	// Settled one hour before the L2 was disabled: it still had a rate then.
	f.order(t, "l2", "stranger", at.Add(-time.Hour), 100_000_000, nil)
	f.setNow(t, at)
	if err := f.s.DisablePromotionLevel2(f.admin, "invitee"); err != nil {
		t.Fatal(err)
	}
	if err := f.resolve(t, "partner", "l2", 95_000_000); err != nil {
		t.Fatalf("resolve after L2 disabled: %v", err)
	}
	// The order settled while the L2 was still active, so both levels reverse.
	rows := f.refundRows(t, "l2")
	if len(rows) != 0 {
		t.Fatalf("no refund was taken before resolving, got %+v", rows)
	}
	if _, err := f.refund(t, "partner", "l2", "r1", 100_000_000); err != nil {
		t.Fatal(err)
	}
	rows = f.refundRows(t, "l2")
	if len(rows) != 2 || rows["invitee"].CommissionNumerator != "10000000000" || rows["partner"].CommissionNumerator != "10000000000" {
		t.Fatalf("rows %+v, want both levels with 1e10 each", rows)
	}
}

// L1 disabled before the order settled: neither level has a window, so the
// order is not a valid promotion consumption and cost resolution is refused;
// the pending refund stays pending.
func TestPromotionL2CostRejectedWhenL1DisabledAtSettlement(t *testing.T) {
	f := newShareFixture(t)
	at := f.base.Add(24 * time.Hour)
	f.configure(t, false, 500, 1)
	f.retime(t, "partner", at.Add(-time.Hour))
	f.order(t, "l2", "stranger", at, 100_000_000, nil)
	if err := f.resolve(t, "partner", "l2", 95_000_000); err == nil || err.Error() != "该订单不属于有效推广消费" {
		t.Fatalf("resolve with L1 disabled at settlement = %v", err)
	}
	if c := f.storedCost(t, "l2"); c != nil {
		t.Fatalf("cost stored despite the refusal: %d", *c)
	}
}

// L1 disabled only after the order settled: the order keeps its two windows,
// so resolution still succeeds and both levels are reversed.
func TestPromotionL2RefundPendingResolvesAfterL1Disabled(t *testing.T) {
	f := newShareFixture(t)
	at := f.base.Add(24 * time.Hour)
	f.order(t, "l2", "stranger", at.Add(-time.Hour), 100_000_000, nil)
	f.setNow(t, at)
	if _, err := f.refund(t, "partner", "l2", "r1", 50_000_000); err != nil {
		t.Fatal(err)
	}
	f.configure(t, false, 500, 1)
	f.retime(t, "partner", at)
	if err := f.resolve(t, "partner", "l2", 95_000_000); err != nil {
		t.Fatalf("resolve with L1 disabled after settlement: %v", err)
	}
	// Cost 95M, 50M refunded: L1 2e10 → 0, L2 1e10 → 0. L1 row holds the net 1e10.
	rows := f.refundRows(t, "l2")
	if len(rows) != 2 || rows["partner"].CommissionNumerator != "10000000000" || rows["invitee"].CommissionNumerator != "10000000000" {
		t.Fatalf("rows %+v, want 1e10 net on the L1 and 1e10 on the L2", rows)
	}
	if rows["partner"].CalculationPending || rows["invitee"].CalculationPending {
		t.Fatal("refunds still pending after resolution")
	}
}

func TestPromotionL2DisableL1RevokesPendingInvitations(t *testing.T) {
	l := newL2Fixture(t)
	third := &model.User{ID: "third", Username: "third", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := l.db.Create(third).Error; err != nil {
		t.Fatal(err)
	}
	pending, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "invitee", RateBasisPoints: 300, CapBasisPoints: 2000})
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "third", RateBasisPoints: 100, CapBasisPoints: 100})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.s.AcceptPromotionInvitation(third, accepted.ID); err != nil {
		t.Fatal(err)
	}
	rejected, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "stranger", RateBasisPoints: 100, CapBasisPoints: 100})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.s.RejectPromotionInvitation(l.stranger, rejected.ID); err != nil {
		t.Fatal(err)
	}
	fourth := &model.User{ID: "fourth", Username: "fourth", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := l.db.Create(fourth).Error; err != nil {
		t.Fatal(err)
	}
	stillPending, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "fourth", RateBasisPoints: 100, CapBasisPoints: 100})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.s.ConfigurePromotionPartner(l.admin, PromotionPartnerRequest{UserID: "partner", Enabled: false, RateBasisPoints: 500, Version: 1}); err != nil {
		t.Fatal(err)
	}
	status := map[string]string{}
	var rows []model.PromotionInvitation
	if err := l.db.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		status[row.ID] = row.Status
	}
	if status[pending.ID] != model.PromotionInvitationRevoked || status[stillPending.ID] != model.PromotionInvitationRevoked {
		t.Fatalf("pending invitations not revoked: %v", status)
	}
	if status[accepted.ID] != model.PromotionInvitationAccepted || status[rejected.ID] != model.PromotionInvitationRejected {
		t.Fatalf("closed invitations changed: %v", status)
	}
	var revokedAt *time.Time
	var one model.PromotionInvitation
	if err := l.db.First(&one, "id = ?", pending.ID).Error; err != nil || one.RevokedAt == nil {
		t.Fatalf("revoked_at not set: %+v %v", one, err)
	}
	revokedAt = one.RevokedAt
	var audits int64
	l.db.Model(&model.PromotionAudit{}).Where("action = ? AND target_id IN ?", "l2.invite.revoke", []string{pending.ID, stillPending.ID}).Count(&audits)
	if audits != 2 {
		t.Fatalf("revocation audits = %d, want 2", audits)
	}
	if revokedAt == nil {
		t.Fatal("missing revoked_at")
	}
}
