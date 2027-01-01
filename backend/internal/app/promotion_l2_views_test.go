package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func assertL2JSON(t *testing.T, value any) map[string]any {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"rateBasisPoints", "profitBasisPoints", "capEnabled", "capLimitYuan", "capReductionYuan", "nominalYuan", "pendingYuan", "capPolicyVersion", "unitPriceMicrocredits", "inputPriceMicrocredits", "outputPriceMicrocredits", "cachedPriceMicrocredits", "multiplierBasisPoints", "grossProfitMicrocredits", "fixedAmountMicrocredits", "reason", "paymentNote", "paymentReference"} {
		if strings.Contains(string(data), `"`+key+`"`) {
			t.Fatalf("L2 JSON leaked %s: %s", key, data)
		}
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	return decoded
}

func TestPromotionL2ViewsActualJSONAndPermissions(t *testing.T) {
	f := newShareFixture(t)
	f.order(t, "view-order", "stranger", f.base.Add(time.Hour), 100_000_000, cost(10_000_000))
	statement, _ := f.refresh(t, "invitee")
	if err := f.db.Create(&model.PromotionRefund{ID: "view-refund", RequestID: "view-refund", BillingOrderID: "view-order", PartnerID: "invitee", Month: f.month, OriginalMonth: f.month, CustomerLabel: "L2 Co", Microcredits: 1, CommissionNumerator: "1", Reason: "private admin note", CreatedAt: f.base, EffectiveAt: f.base}).Error; err != nil {
		t.Fatal(err)
	}
	list, err := f.s.PromotionStatementList(f.invitee, "invitee", 1, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("statements %d", len(list.Items))
	}
	assertL2JSON(t, list)
	detail, err := f.s.PromotionStatementDetails(f.invitee, statement.ID, 1, 15)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Items) == 0 {
		t.Fatal("missing detail rows")
	}
	assertL2JSON(t, detail)
	refunds, err := f.s.PromotionStatementRefunds(f.invitee, statement.ID, 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(refunds.Items) != 1 {
		t.Fatal("missing refund")
	}
	assertL2JSON(t, refunds)
	if _, err := f.s.ReadPromotionCapPolicy(f.invitee); err == nil {
		t.Fatal("L2 read cap policy")
	}
	if _, err := f.s.PromotionStatementList(f.invitee, "partner", 1, 12); err == nil {
		t.Fatal("L2 read parent statement")
	}
	for _, actor := range []*model.User{f.admin, f.partner} {
		if _, err := f.s.ReadPromotionCapPolicy(actor); err != nil {
			t.Fatal(err)
		}
	}
	admin, err := f.s.PromotionStatementDetails(f.admin, statement.ID, 1, 15)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(admin)
	if !strings.Contains(string(raw), `"unitPriceMicrocredits"`) {
		t.Fatal("admin lost full detail")
	}
	// Notice uses the host clock. Put fixture rates before it without altering business code.
	if err := f.db.Model(&model.PromotionRate{}).Where("1 = 1").Update("starts_at", time.Now().Add(-24*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	notice, err := f.s.ReadPromotionNotice(f.invitee)
	if err != nil {
		t.Fatal(err)
	}
	if assertL2JSON(t, notice)["role"] != "l2" {
		t.Fatal("missing notice role")
	}
	accepted, err := f.s.AcceptPromotionNotice(f.invitee, notice.Token, true)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.AcceptedAt == nil {
		t.Fatal("notice not accepted")
	}
	assertL2JSON(t, accepted)
	if err := f.db.Model(&model.PromotionRate{}).Where("partner_id = ?", "invitee").Update("rate_basis_points", 200).Error; err != nil {
		t.Fatal(err)
	}
	changed, err := f.s.ReadPromotionNotice(f.invitee)
	if err != nil {
		t.Fatal(err)
	}
	if changed.Token == notice.Token || changed.AcceptedAt != nil {
		t.Fatal("effective rule change did not invalidate acknowledgement")
	}
}

func TestPromotionAccessRolesAndOwnDownlines(t *testing.T) {
	f := newShareFixture(t)
	l1, err := f.s.PromotionAccessDetails(f.partner)
	if err != nil {
		t.Fatal(err)
	}
	if !l1.Enabled || l1.Role != "l1" || len(l1.Downlines) != 1 || l1.Downlines[0].PartnerID != "invitee" {
		t.Fatalf("L1 access %+v", l1)
	}
	l2, err := f.s.PromotionAccessDetails(f.invitee)
	if err != nil {
		t.Fatal(err)
	}
	if l2.Role != "l2" || l2.ParentPartnerID == nil || *l2.ParentPartnerID != "partner" || len(l2.Downlines) != 0 {
		t.Fatalf("L2 access %+v", l2)
	}
	if err := f.db.Model(&model.PromotionPartner{}).Where("user_id = ?", "invitee").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	l1, err = f.s.PromotionAccessDetails(f.partner)
	if err != nil {
		t.Fatal(err)
	}
	if len(l1.Downlines) != 0 {
		t.Fatal("disabled downline offered")
	}
	items, err := f.s.PromotionMyCustomers(f.partner)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.PartnerID == "partner" && (item.CanTransfer || item.DisabledReason == "") {
			t.Fatal("direct customer offered without active target")
		}
	}
}

func TestPromotionAccessPendingInvitationDoesNotEnable(t *testing.T) {
	f := newL2Fixture(t)
	if _, err := f.s.InvitePromotionLevel2(f.partner, PromotionL2InviteRequest{Account: "invitee", RateBasisPoints: 300, CapBasisPoints: 2000}); err != nil {
		t.Fatal(err)
	}
	view, err := f.s.PromotionAccessDetails(f.invitee)
	if err != nil {
		t.Fatal(err)
	}
	if view.Enabled || view.Role != "none" || view.PendingInvitationCount != 1 {
		t.Fatalf("pending access %+v", view)
	}
}
