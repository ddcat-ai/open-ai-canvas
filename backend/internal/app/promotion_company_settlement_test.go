package app

import (
	"testing"
	"time"
	"yingce/backend/internal/model"
)

const settlementCompany = "a123456789abcdefa123456789abcdef"
const settlementMember = "original-membership"

func companySettlementWallet(t *testing.T, f *shareFixture) {
	t.Helper()
	if err := f.db.AutoMigrate(&model.Team{}, &model.TeamMembership{}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&model.Team{ID: settlementCompany, OwnerUserID: "admin", Name: "Company", Status: model.TeamActive},
		&model.TeamMembership{ID: settlementMember, UserID: "customer", TeamID: settlementCompany, Role: model.TeamMember, Status: model.TeamActive},
		&model.CreditAccount{Kind: model.CreditAccountTeamMember, TeamID: settlementCompany, MembershipID: settlementMember, AvailableMicrocredits: 700},
	} {
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestPromotionCompanyRefundPreservesClosedMonthAndRejectsUnreconciledCredit(t *testing.T) {
	f := newShareFixture(t)
	companySettlementWallet(t, f)
	subject := model.PromotionCompanyKey(settlementCompany)
	account := model.TeamMemberCreditAccountID(settlementMember)
	at := f.base.UTC()
	// Simulate the current binding after a transfer to another partner. No
	// historical lookup (or L2 relationship of the new owner) may replace the
	// original order's frozen direct L1 ownership.
	if err := f.db.Create(&model.PromotionBinding{UserID: subject, PartnerID: "invitee", CustomerLabel: "Company"}).Error; err != nil {
		t.Fatal(err)
	}
	settlementOrder(t, f.promotionSimulation, "company-direct", at, 100_000_000, func(o *model.BillingOrder) {
		o.TeamID, o.MembershipID, o.BillingAccountID = settlementCompany, settlementMember, account
		o.PromotionSubjectKey, o.PromotionPartnerID, o.PromotionAttributionState = subject, "partner", "bound"
		o.SettledCostMicrocredits = cost(0)
	})
	debit := model.CreditLedgerEntry{ID: "company-direct-debit", UserID: "customer", TeamID: settlementCompany, MembershipID: settlementMember, AccountID: account, Type: model.CreditLedgerConsume, AmountMicrocredits: -100_000_000, ReservedDeltaMicrocredits: -100_000_000, BillingOrderID: "company-direct"}
	if err := f.db.Create(&debit).Error; err != nil {
		t.Fatal(err)
	}
	closed, _ := f.refresh(t, "partner")
	if err := f.approve(t, "partner"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.refund(t, "invitee", "company-direct", "new-owner", 10_000_000); err == nil {
		t.Fatal("current owner refunded another partner's frozen order")
	}
	ref, err := f.refund(t, "partner", "company-direct", "direct-refund", 10_000_000)
	if err != nil || ref.Month == f.month || ref.OriginalMonth != f.month || ref.CommissionNumerator != "5000000000" {
		t.Fatalf("direct closed-month refund %+v %v", ref, err)
	}
	var original model.PromotionStatement
	if err := f.db.First(&original, "id = ?", closed.ID).Error; err != nil || original.Digest != closed.Digest || original.AdjustmentNumerator != "0" {
		t.Fatalf("closed month changed %+v %v", original, err)
	}
	ext := debit
	ext.ID = "unknown-credit"
	ext.Type = model.CreditLedgerRefund
	ext.AmountMicrocredits, ext.AvailableDeltaMicrocredits, ext.ReservedDeltaMicrocredits = 10, 10, 0
	if err := f.db.Create(&ext).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.refund(t, "partner", "company-direct", "new-request", 10_000_000); err == nil {
		t.Fatal("refunded despite an unexplained credit")
	}
	var o model.BillingOrder
	if err := f.db.First(&o, "id = ?", "company-direct").Error; err != nil || o.SettledRefundMicrocredits != 10_000_000 {
		t.Fatalf("amount after refused refund %d %v", o.SettledRefundMicrocredits, err)
	}
}

func TestPromotionCompanySettlementWalletAndSnapshotIsolation(t *testing.T) {
	f := newShareFixture(t)
	at := f.base.UTC()
	companySettlementWallet(t, f)
	subject := model.PromotionCompanyKey(settlementCompany)
	// The same employee's personal orders belong to L1. The first company order
	// was settled under L2; the company was subsequently transferred to the L1.
	transferred := at.Add(time.Hour)
	for _, row := range []any{
		&model.PromotionBinding{UserID: subject, PartnerID: "partner", CustomerLabel: "Corporate payer", CreatedAt: at},
		&model.PromotionBindingHistory{ID: "old-company-owner", UserID: subject, PartnerID: "invitee", StartsAt: at.Add(-time.Hour), EndsAt: &transferred},
		&model.PromotionBindingHistory{ID: "new-company-owner", UserID: subject, PartnerID: "partner", StartsAt: transferred},
	} {
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	add := func(id, state, key, partner, team string, amount int64) {
		settlementOrder(t, f.promotionSimulation, id, at, amount, func(o *model.BillingOrder) {
			o.PromotionAttributionState, o.PromotionSubjectKey, o.PromotionPartnerID = state, key, partner
			if team != "" {
				o.TeamID, o.MembershipID, o.BillingAccountID = team, settlementMember, model.TeamMemberCreditAccountID(settlementMember)
			}
		})
	}
	add("personal-old", "", "", "", "", 100)
	add("personal-bound", "bound", "customer", "partner", "", 100)
	add("company-bound", "bound", subject, "invitee", settlementCompany, 1000)
	other := "b123456789abcdefb123456789abcdef"
	add("other-company", "unbound", model.PromotionCompanyKey(other), "", other, 6000)
	add("historical-team", "", "", "", other, 6000)
	add("review-team", "review", subject, "invitee", settlementCompany, 6000)
	add("unbound-personal", "unbound", "customer", "", "", 6000)
	add("review-personal", "review", "customer", "partner", "", 6000)
	for _, tc := range []struct {
		partner, key  string
		count, amount int64
	}{{"partner", "customer", 2, 200}, {"invitee", subject, 1, 1000}} {
		rows, err := f.s.repo.PromotionConsumption(tc.partner, at.Add(-time.Hour), at.Add(time.Hour))
		if err != nil || len(rows) != 1 || rows[0].CustomerID != tc.key || rows[0].OrderCount != tc.count || rows[0].Microcredits != tc.amount {
			t.Fatalf("%s consumption %+v err %v", tc.partner, rows, err)
		}
	}
	var digest string
	for range 2 {
		l2, details := f.refresh(t, "invitee")
		if len(details) != 1 || details[0].CustomerID != subject || details[0].CustomerLabel != "Corporate payer" || l2.ConsumptionMicrocredits != 1000 || (digest != "" && digest != l2.Digest) {
			t.Fatalf("company detail %+v statement %+v", details, l2)
		}
		digest = l2.Digest
		l1, _ := f.refresh(t, "partner")
		if l1.ConsumptionMicrocredits != 1200 {
			t.Fatalf("L1 base includes unrelated wallet: %d", l1.ConsumptionMicrocredits)
		}
	}
	pending, total, err := f.s.repo.PromotionPendingCosts("invitee", f.month, f.monthEnd, 50, 0)
	if err != nil || total != 1 || len(pending) != 1 || pending[0].OrderID != "company-bound" || pending[0].CustomerLabel != "Corporate payer" {
		t.Fatalf("pending %+v %d %v", pending, total, err)
	}
	if err := f.s.repo.ResolvePromotionCost("admin", "invitee", "personal-bound", "no cross-wallet write", 0, f.monthEnd); err == nil {
		t.Fatal("L2 modified personal cost")
	}
	if err := f.s.repo.ResolvePromotionCost("admin", "invitee", "company-bound", "confirmed", 500, f.monthEnd); err != nil {
		t.Fatal(err)
	}
	before := f.account(t, "customer")
	acct := model.TeamMemberCreditAccountID(settlementMember)
	if _, err := f.refund(t, "invitee", "company-bound", "company-request", 200); err == nil {
		t.Fatal("accepted refund without original debit")
	}
	if err := f.db.Create(&model.CreditLedgerEntry{ID: "real-company-debit", AccountID: acct, TeamID: settlementCompany, MembershipID: settlementMember, UserID: "customer", Type: model.CreditLedgerConsume, BillingOrderID: "company-bound", AmountMicrocredits: -1000, ReservedDeltaMicrocredits: -1000}).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		ref, err := f.refund(t, "invitee", "company-bound", "company-request", 200)
		if err != nil || ref.PartnerID != "invitee" || ref.CustomerLabel != "Corporate payer" || ref.CommissionNumerator != "60000" {
			t.Fatalf("refund %+v %v", ref, err)
		}
	}
	if rows := f.refundRows(t, "company-bound"); len(rows) != 2 || rows["partner"].CommissionNumerator != "40000" {
		t.Fatalf("original L1/L2 adjustment %+v", rows)
	}
	var teamWallet model.CreditAccount
	if err := f.db.First(&teamWallet, "id = ?", acct).Error; err != nil || teamWallet.AvailableMicrocredits != 900 {
		t.Fatalf("team wallet %+v %v", teamWallet, err)
	}
	if after := f.account(t, "customer"); before.AvailableMicrocredits != after.AvailableMicrocredits {
		t.Fatal("company credited personal wallet")
	}
	var entries []model.CreditLedgerEntry
	if err := f.db.Where("billing_order_id = ? AND type = ?", "company-bound", model.CreditLedgerRefund).Find(&entries).Error; err != nil || len(entries) != 1 || entries[0].AccountID != acct || entries[0].TeamID != settlementCompany || entries[0].MembershipID != settlementMember || entries[0].AmountMicrocredits != 200 {
		t.Fatalf("wallet evidence %+v %v", entries, err)
	}
	if err := f.db.Model(&model.TeamMembership{}).Where("id = ?", settlementMember).Update("status", model.TeamLeft).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.refund(t, "invitee", "company-bound", "after-exit", 50); err == nil {
		t.Fatal("refunded to departed member")
	}
	if _, err := f.refund(t, "invitee", "company-bound", "company-request", 200); err != nil {
		t.Fatalf("legitimate replay after exit failed: %v", err)
	}
}
