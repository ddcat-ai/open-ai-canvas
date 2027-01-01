package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func approvedTestPayout(t *testing.T, f *promotionSimulation) string {
	t.Helper()
	row, err := f.s.SubmitPromotionPayout(f.partner, PromotionPayoutRequest{Method: "bank", Holder: "模拟收款人", Account: "6222000000000000", Bank: "模拟银行"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.ReviewPromotionPayout(f.admin, f.partner.ID, row.ID, "approved", ""); err != nil {
		t.Fatal(err)
	}
	return row.ID
}

func TestPromotionPayoutReviewAndIsolation(t *testing.T) {
	f, _, _ := promotionSettlementFixture(t)
	req := PromotionPayoutRequest{Method: "bank", Holder: "模拟收款人", Account: "6222000000000000", Bank: "模拟银行"}
	if _, err := f.s.SubmitPromotionPayout(f.customer, req, nil); err == nil {
		t.Fatal("customer submitted")
	}
	row, err := f.s.SubmitPromotionPayout(f.partner, req, nil)
	if err != nil || row.Status != "pending" {
		t.Fatalf("submit: %+v %v", row, err)
	}
	if _, err := f.s.ReadPromotionPayout(f.customer, f.partner.ID, row.ID, false); err == nil {
		t.Fatal("customer read")
	}
	other := &model.User{ID: "other", Status: model.UserStatusActive}
	if _, err := f.s.ReadPromotionPayout(other, f.partner.ID, row.ID, true); err == nil {
		t.Fatal("other read image")
	}
	if _, err := f.s.ReviewPromotionPayout(f.partner, f.partner.ID, row.ID, "approved", ""); err == nil {
		t.Fatal("self approved")
	}
	if _, err := f.s.ReviewPromotionPayout(f.admin, f.partner.ID, row.ID, "rejected", ""); err == nil {
		t.Fatal("empty rejection")
	}
	if _, err := f.s.ReviewPromotionPayout(f.admin, f.partner.ID, row.ID, "rejected", "请核对账号"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SubmitPromotionPayout(f.partner, req, nil); err == nil {
		t.Fatal("stale revision allowed")
	}
	req.Version = row.Version
	next, err := f.s.SubmitPromotionPayout(f.partner, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.ReviewPromotionPayout(f.admin, f.partner.ID, row.ID, "approved", ""); err == nil {
		t.Fatal("reviewed superseded data")
	}
	if _, err := f.s.ReviewPromotionPayout(f.admin, f.partner.ID, next.ID, "approved", ""); err != nil {
		t.Fatal(err)
	}
	old, err := f.s.ReadPromotionPayout(f.partner, f.partner.ID, row.ID, false)
	if err != nil || old.ReviewNote != "请核对账号" {
		t.Fatal("history lost", err)
	}
}

func TestPromotionPayoutPaymentRequiresCurrentApproval(t *testing.T) {
	f, start, now := promotionSettlementFixture(t)
	settlementOrder(t, f, "payout-charge", start.Add(time.Hour), 100_000_000, nil)
	statement := settlementRefresh(t, f, f.month, now)
	approved, err := f.s.repo.ApprovePromotionStatement(f.admin.ID, statement.ID, statement.Version, now)
	if err != nil {
		t.Fatal(err)
	}
	payment := repository.PromotionPayment{Version: approved.Version, AmountCents: approved.PayableCents, PaidAt: now, Method: "银行转账", Reference: "SIM"}
	if _, err := f.s.repo.PayPromotionStatement(f.admin.ID, statement.ID, payment, now); err == nil {
		t.Fatal("paid without account")
	}
	payment.PayoutAccountID = approvedTestPayout(t, f)
	next, err := f.s.SubmitPromotionPayout(f.partner, PromotionPayoutRequest{Version: 1, Method: "alipay", Holder: "模拟收款人", Account: "simulation@example.invalid"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.repo.PayPromotionStatement(f.admin.ID, statement.ID, payment, now); err == nil {
		t.Fatal("paid stale approved account")
	}
	payment.PayoutAccountID = next.ID
	if _, err := f.s.repo.PayPromotionStatement(f.admin.ID, statement.ID, payment, now); err == nil {
		t.Fatal("paid pending account")
	}
	if _, err := f.s.ReviewPromotionPayout(f.admin, f.partner.ID, next.ID, "approved", ""); err != nil {
		t.Fatal(err)
	}
	paid, err := f.s.repo.PayPromotionStatement(f.admin.ID, statement.ID, payment, now)
	if err != nil || paid.PayoutAccountID != next.ID {
		t.Fatal("payment account missing", err)
	}
}

func TestPromotionNoticeConfirmationVersionAndScope(t *testing.T) {
	f, _, now := promotionSettlementFixture(t)
	if _, err := f.s.ReadPromotionNotice(f.customer); err == nil {
		t.Fatal("customer notice")
	}
	n, err := f.s.ReadPromotionNotice(f.partner)
	if err != nil {
		t.Fatal(err)
	}
	if n.AcceptedAt != nil || n.CapEnabled {
		t.Fatal("initial state")
	}
	if _, err := f.s.AcceptPromotionNotice(f.partner, n.Token, false); err == nil {
		t.Fatal("unchecked accepted")
	}
	accepted, err := f.s.AcceptPromotionNotice(f.partner, n.Token, true)
	if err != nil || accepted.AcceptedAt == nil {
		t.Fatal("accept failed", err)
	}
	if _, err := f.s.repo.SavePromotionCapPolicy(f.admin.ID, true, 3500, 0, now); err != nil {
		t.Fatal(err)
	}
	changed, err := f.s.ReadPromotionNotice(f.partner)
	if err != nil || changed.AcceptedAt != nil || changed.ProfitBasisPoints != 3500 || changed.Token == n.Token {
		t.Fatal("cap change not acknowledged", err)
	}
	if _, err := f.s.AcceptPromotionNotice(f.partner, n.Token, true); err == nil {
		t.Fatal("stale notice accepted")
	}
	p, _ := f.s.repo.PromotionPartner(f.partner.ID)
	if err := f.s.ConfigurePromotionPartner(f.admin, PromotionPartnerRequest{UserID: p.UserID, Enabled: true, Version: p.Version, RateBasisPoints: 750}); err != nil {
		t.Fatal(err)
	}
	updated, err := f.s.ReadPromotionNotice(f.partner)
	if err != nil || updated.RateBasisPoints != 750 || updated.Token == changed.Token {
		t.Fatal("personal rate unchanged", err)
	}
	if _, err := f.s.AcceptPromotionNotice(f.partner, updated.Token, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.AcceptPromotionNotice(f.partner, updated.Token, true); err != nil {
		t.Fatal(err)
	}
	var count int64
	f.db.Model(&model.PromotionNoticeAcceptance{}).Where("partner_id = ?", f.partner.ID).Count(&count)
	if count != 2 {
		t.Fatalf("duplicate acknowledgments: %d", count)
	}
}

func TestPromotionPayoutImagePrivacy(t *testing.T) {
	f, _, _ := promotionSettlementFixture(t)
	created, err := f.s.SubmitPromotionPayout(f.partner, PromotionPayoutRequest{Method: "wechat", Holder: "模拟收款人"}, promotionTestProof(t))
	if err != nil || !created.HasImage || len(created.ImageData) != 0 {
		t.Fatal("QR submission", err)
	}
	stored, err := f.s.ReadPromotionPayout(f.admin, f.partner.ID, created.ID, true)
	if err != nil || len(stored.ImageData) == 0 {
		t.Fatal("private image unavailable", err)
	}
	metadata, err := f.s.ReadPromotionPayout(f.partner, f.partner.ID, created.ID, false)
	if err != nil || len(metadata.ImageData) != 0 {
		t.Fatal("image loaded into metadata", err)
	}
	if _, err := f.s.SubmitPromotionPayout(f.partner, PromotionPayoutRequest{Version: 1, Method: "wechat", Holder: "模拟"}, promotionTestProofContent(t, []byte("not an image"))); err == nil {
		t.Fatal("invalid image accepted")
	}
	// Only metadata may be returned by JSON, even when internal image bytes are loaded.
	row := model.PromotionPayoutAccount{ImageData: []byte("private-image"), HasImage: true}
	data, _ := json.Marshal(row)
	if strings.Contains(string(data), "private-image") || strings.Contains(string(data), "ImageData") {
		t.Fatal("image leaked in JSON")
	}
	if _, err := f.s.SubmitPromotionPayout(f.partner, PromotionPayoutRequest{Method: "wechat", Holder: "模拟"}, nil); err == nil {
		t.Fatal("empty QR and account")
	}
	if _, err := f.s.SubmitPromotionPayout(f.partner, PromotionPayoutRequest{Method: "bank", Holder: "模拟", Account: "bad", Bank: "银行"}, nil); err == nil {
		t.Fatal("bad bank account")
	}
}
