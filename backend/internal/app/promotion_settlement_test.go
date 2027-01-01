package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func promotionSettlementFixture(t *testing.T) (*promotionSimulation, time.Time, time.Time) {
	t.Helper()
	f := newPromotionSimulation(t)
	if err := f.db.AutoMigrate(&model.PromotionPayoutAccount{}, &model.PromotionNoticeAcceptance{}, &model.PromotionCapPolicy{}, &model.PromotionStatement{}, &model.PromotionSummary{}, &model.PromotionProof{}, &model.PromotionRefund{}, &model.PromotionJob{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	start, _, _ := promotionMonthBounds(now.In(time.FixedZone("CST", 8*3600)).AddDate(0, -1, 0).Format("2006-01"))
	f.month = start.In(time.FixedZone("CST", 8*3600)).Format("2006-01")
	for _, table := range []any{&model.PromotionPartner{}, &model.PromotionBinding{}} {
		if err := f.db.Model(table).Where("1 = 1").Update("created_at", start).Error; err != nil {
			t.Fatal(err)
		}
	}
	syncPromotionHistory(t, f.db)
	if err := f.db.Model(&model.PromotionRate{}).Where("partner_id = ?", "partner").Update("starts_at", start).Error; err != nil {
		t.Fatal(err)
	}
	return f, start, now
}

func settlementOrder(t *testing.T, f *promotionSimulation, id string, at time.Time, amount int64, modify func(*model.BillingOrder)) {
	t.Helper()
	o := model.BillingOrder{ID: id, UserID: "customer", IdempotencyKey: id, Model: "Model A", Capability: "video", BillingMode: "fixed_request", UnitPriceMicrocredits: 10_000_000, MultiplierBasisPoints: 8000, Quantity: 1, ActualAmountMicrocredits: amount, Status: model.BillingStatusSettled, SettledAt: &at, UsageSpecJSON: `{"vquality":"720p","videoSeconds":"5"}`}
	if modify != nil {
		modify(&o)
	}
	if err := f.db.Create(&o).Error; err != nil {
		t.Fatal(err)
	}
}

func settlementRefresh(t *testing.T, f *promotionSimulation, month string, now time.Time) *model.PromotionStatement {
	t.Helper()
	s, err := f.s.repo.RefreshPromotionMonth("partner", month, now)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPromotionSQLGroupingAndReadOnlyPages(t *testing.T) {
	f, start, now := promotionSettlementFixture(t)
	for i := 0; i < 1000; i++ {
		settlementOrder(t, f, fmt.Sprint(i), start.Add(time.Hour), 8_000_000, nil)
	}
	settlementOrder(t, f, "discount", start.Add(time.Hour), 9_000_000, func(o *model.BillingOrder) { o.MultiplierBasisPoints = 9000 })
	settlementOrder(t, f, "repriced", start.Add(time.Hour), 9_600_000, func(o *model.BillingOrder) { o.UnitPriceMicrocredits = 12_000_000 })
	settlementOrder(t, f, "spec", start.Add(time.Hour), 8_000_000, func(o *model.BillingOrder) { o.UsageSpecJSON = `{"vquality":"1080p","videoSeconds":"5"}` })
	settlementOrder(t, f, "actual", start.Add(time.Hour), 7_000_000, nil)
	for i, amount := range []int64{10_000, 20_000} {
		settlementOrder(t, f, fmt.Sprintf("token%d", i), start.Add(time.Hour), amount, func(o *model.BillingOrder) {
			o.Model = "Text"
			o.Capability = "text"
			o.BillingMode = "token"
			o.UsageSpecJSON = "{}"
			o.InputTokenPriceMicrocredits = 1_000_000
			o.OutputTokenPriceMicrocredits = 2_000_000
			o.InputTokens = int64(i+1) * 10
		})
	}
	s := settlementRefresh(t, f, f.month, now)
	rows, total, err := f.s.repo.PromotionSummaryPage(s.ID, 50, 0)
	if err != nil || total != 6 {
		t.Fatalf("groups=%d rows=%+v error=%v", total, rows, err)
	}
	foundFixed, foundToken := false, false
	for _, row := range rows {
		if row.OrderCount == 1000 {
			foundFixed = row.Microcredits == 8_000_000_000
		}
		if row.BillingMode == "token" {
			foundToken = row.OrderCount == 2 && row.Microcredits == 30_000 && row.InputTokens == 30
		}
	}
	if !foundFixed || !foundToken {
		t.Fatal("grouping lost fixed/token consumption")
	}
	if s.ConsumptionMicrocredits != 8_033_630_000 {
		t.Fatalf("total %d", s.ConsumptionMicrocredits)
	}
	if err := f.db.Migrator().DropTable(&model.BillingOrder{}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		page, err := f.s.PromotionStatementDetails(f.partner, s.ID, 1, 2)
		if err != nil || len(page.Items) != 2 || page.Total != 6 {
			t.Fatalf("stored-only read: %+v %v", page, err)
		}
		encoded, _ := json.Marshal(page)
		for _, secret := range []string{"partnerId", "customerId", "actorId", "settledAtNS", "apiKey"} {
			if strings.Contains(string(encoded), `"`+secret+`"`) {
				t.Fatalf("leaked %s", secret)
			}
		}
	}
	if _, err := f.s.PromotionStatementDetails(f.customer, s.ID, 1, 20); err == nil {
		t.Fatal("customer read")
	}
	if _, err := f.s.PromotionStatementDetails(f.partner, s.ID, 1, 51); err == nil {
		t.Fatal("unbounded page")
	}
	if _, err := f.s.RefreshPromotionStatement(f.partner, "partner", f.month); err == nil {
		t.Fatal("partner recomputed")
	}
}

func TestPromotionDailyIdempotencyAndRateNanoseconds(t *testing.T) {
	f, start, now := promotionSettlementFixture(t)
	boundary := start.Add(10*time.Hour + 123456789*time.Nanosecond)
	if err := f.db.Model(&model.PromotionRate{}).Where("partner_id = ?", "partner").Update("ends_at", boundary).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.PromotionRate{ID: "next", PartnerID: "partner", RateBasisPoints: 1000, StartsAt: boundary}).Error; err != nil {
		t.Fatal(err)
	}
	settlementOrder(t, f, "before", boundary.Add(-time.Nanosecond), 100_000_000, nil)
	settlementOrder(t, f, "after", boundary, 100_000_000, nil)
	for range 2 {
		if err := f.s.repo.RunPromotionDaily(now); err != nil {
			t.Fatal(err)
		}
	}
	list, _, err := f.s.repo.PromotionStatements("partner", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if s.Version != 1 {
			t.Fatalf("daily job repeated: %+v", s)
		}
		if s.Month == f.month && s.CommissionNumerator != "150000000000" {
			t.Fatalf("boundary total: %+v", s)
		}
	}
}

func TestPromotionMonthApprovalPaymentAndRefund(t *testing.T) {
	f, start, now := promotionSettlementFixture(t)
	settlementOrder(t, f, "paid-order", start.Add(time.Hour), 3_000_000, nil)
	s := settlementRefresh(t, f, f.month, now)
	if _, err := f.s.repo.ApprovePromotionStatement("admin", s.ID, s.Version+1, now); err == nil {
		t.Fatal("stale approval")
	}
	approved, err := f.s.repo.ApprovePromotionStatement("admin", s.ID, s.Version, now)
	if err != nil || approved.PayableCents != 1 || approved.CarryOutNumerator != "500000000" {
		t.Fatalf("approve %+v %v", approved, err)
	}
	if _, err := f.s.repo.ApprovePromotionStatement("admin", s.ID, s.Version, now); err == nil {
		t.Fatal("repeat approve")
	}
	proof := promotionTestProof(t)
	req := PromotionPaidRequest{PayoutAccountID: approvedTestPayout(t, f), Version: approved.Version, AmountCents: "2", PaidAt: now.Format(time.RFC3339), Method: "银行转账", Reference: "TEST-ONLY"}
	if _, err := f.s.RecordPromotionPayment(f.admin, s.ID, req, proof); err == nil {
		t.Fatal("overpayment")
	}
	req.AmountCents = "1"
	if _, err := f.s.RecordPromotionPayment(f.partner, s.ID, req, proof); err == nil {
		t.Fatal("partner writes payment")
	}
	paid, err := f.s.RecordPromotionPayment(f.admin, s.ID, req, proof)
	if err != nil || paid.Status != model.PromotionPaid || !paid.HasPaymentProof {
		t.Fatalf("paid %+v %v", paid, err)
	}
	if _, err := f.s.RecordPromotionPayment(f.admin, s.ID, req, proof); err == nil {
		t.Fatal("duplicate payment")
	}
	if data, err := f.s.ReadPromotionProof(f.partner, s.ID); err != nil || len(data.Data) == 0 {
		t.Fatalf("owner proof %v", err)
	}
	if _, err := f.s.ReadPromotionProof(f.customer, s.ID); err == nil {
		t.Fatal("customer proof")
	}
	other := &model.User{ID: "other", Status: model.UserStatusActive, Role: model.UserRoleUser}
	if _, err := f.s.ReadPromotionProof(other, s.ID); err == nil {
		t.Fatal("other partner proof")
	}
	before := f.account(t, "customer")
	for range 2 {
		ref, err := f.s.repo.RefundPromotionConsumption("admin", "partner", "paid-order", "request-1", "test refund", 1_000_000, now)
		if err != nil || ref.Month == f.month {
			t.Fatalf("refund %+v %v", ref, err)
		}
	}
	after := f.account(t, "customer")
	if after.AvailableMicrocredits-before.AvailableMicrocredits != 1_000_000 {
		t.Fatal("duplicate refund balance")
	}
	if _, err := f.s.repo.RefundPromotionConsumption("admin", "partner", "paid-order", "request-2", "too much", 3_000_000, now); err == nil {
		t.Fatal("over-refund")
	}
	unchanged := settlementRefresh(t, f, f.month, now.AddDate(0, 1, 0))
	if unchanged.Status != model.PromotionPaid || unchanged.CommissionNumerator != s.CommissionNumerator || unchanged.Version != paid.Version || !unchanged.HasPaymentProof {
		t.Fatal("frozen bill mutated")
	}
	currentMonth := now.In(time.FixedZone("CST", 8*3600)).Format("2006-01")
	pending := settlementRefresh(t, f, currentMonth, now)
	refundPage, err := f.s.PromotionStatementRefunds(f.partner, pending.ID, 1, 20)
	if err != nil || len(refundPage.Items) != 1 || refundPage.Items[0].Included || pending.AdjustmentNumerator != "0" {
		t.Fatalf("today refund must be pending: %+v %v", refundPage, err)
	}
	current := settlementRefresh(t, f, currentMonth, now.AddDate(0, 1, 0))
	refundPage, err = f.s.PromotionStatementRefunds(f.partner, current.ID, 1, 20)
	if err != nil || !refundPage.Items[0].Included {
		t.Fatalf("summarized refund missing: %+v %v", refundPage, err)
	}
	currentApproved, err := f.s.repo.ApprovePromotionStatement("admin", current.ID, current.Version, now.AddDate(0, 1, 0))
	if err != nil || currentApproved.AdjustmentNumerator != "-500000000" || currentApproved.CarryInNumerator != "500000000" || currentApproved.PayableCents != 0 || currentApproved.Status != model.PromotionCarried {
		t.Fatalf("carry+refund %+v %v", currentApproved, err)
	}
}

func TestPromotionPaymentOptionalProof(t *testing.T) {
	for _, withProof := range []bool{false, true} {
		t.Run(fmt.Sprintf("receipt=%t", withProof), func(t *testing.T) {
			f, start, now := promotionSettlementFixture(t)
			settlementOrder(t, f, "payment", start.Add(time.Hour), 100_000_000, nil)
			s := settlementRefresh(t, f, f.month, now)
			approved, err := f.s.ApprovePromotionMonth(f.admin, s.ID, s.Version)
			if err != nil {
				t.Fatal(err)
			}
			req := PromotionPaidRequest{PayoutAccountID: approvedTestPayout(t, f), Version: approved.Version, AmountCents: "50", PaidAt: now.Format(time.RFC3339), Method: "银行转账", Reference: "OPTIONAL-PROOF", Note: "本地测试"}
			if _, err := f.s.RecordPromotionPayment(f.partner, s.ID, req, nil); err == nil {
				t.Fatal("non-admin payment accepted without proof")
			}
			badAmount := req
			badAmount.AmountCents = "51"
			if _, err := f.s.RecordPromotionPayment(f.admin, s.ID, badAmount, nil); err == nil {
				t.Fatal("overpayment accepted without proof")
			}
			for _, invalid := range []*multipart.FileHeader{
				{Filename: "empty.png", Size: 0},
				{Filename: "large.png", Size: promotionProofMax + 1},
				promotionTestProofContent(t, []byte("invalid image content")),
			} {
				if _, err := f.s.RecordPromotionPayment(f.admin, s.ID, req, invalid); err == nil {
					t.Fatal("supplied invalid proof silently ignored")
				}
			}
			unchanged, err := f.s.repo.PromotionStatement(s.ID)
			if err != nil || unchanged.Status != model.PromotionApproved || unchanged.Version != approved.Version || unchanged.HasPaymentProof {
				t.Fatalf("rejected payment changed state: %+v %v", unchanged, err)
			}
			var header *multipart.FileHeader
			if withProof {
				header = promotionTestProof(t)
			}
			paid, err := f.s.RecordPromotionPayment(f.admin, s.ID, req, header)
			if err != nil || paid.Status != model.PromotionPaid || paid.PaidCents != 50 || paid.HasPaymentProof != withProof || paid.PaymentReference != req.Reference || paid.PaymentNote != req.Note {
				t.Fatalf("payment: %+v %v", paid, err)
			}
			if _, err := f.s.RecordPromotionPayment(f.admin, s.ID, req, nil); err == nil {
				t.Fatal("duplicate payment accepted without proof")
			}
			for _, actor := range []*model.User{f.admin, f.partner} {
				detail, err := f.s.PromotionStatementDetails(actor, s.ID, 1, 20)
				if err != nil || detail.Statement.HasPaymentProof != withProof || detail.Statement.Status != model.PromotionPaid {
					t.Fatalf("payment detail: %+v %v", detail, err)
				}
				list, err := f.s.PromotionStatementList(actor, "partner", 1, 20)
				if err != nil || len(list.Items) != 1 || list.Items[0].HasPaymentProof != withProof {
					t.Fatalf("payment list: %+v %v", list, err)
				}
				proof, err := f.s.ReadPromotionProof(actor, s.ID)
				if withProof {
					if err != nil || len(proof.Data) == 0 {
						t.Fatalf("missing uploaded receipt: %v", err)
					}
				} else {
					var appErr *AppError
					if !errors.As(err, &appErr) || appErr.Status != 404 || appErr.Message != "此账单未上传打款凭证" {
						t.Fatalf("missing receipt should return 404: %v", err)
					}
				}
			}
			var proofCount, auditCount int64
			if err := f.db.Model(&model.PromotionProof{}).Where("statement_id = ?", s.ID).Count(&proofCount).Error; err != nil {
				t.Fatal(err)
			}
			if err := f.db.Model(&model.PromotionAudit{}).Where("target_id = ? AND action = ?", s.ID, "statement.paid").Count(&auditCount).Error; err != nil {
				t.Fatal(err)
			}
			if (withProof && proofCount != 1) || (!withProof && proofCount != 0) || auditCount != 1 {
				t.Fatalf("proofs=%d audits=%d", proofCount, auditCount)
			}
		})
	}
}

func TestPromotionRefundBeforeCloseAndDrift(t *testing.T) {
	f, start, now := promotionSettlementFixture(t)
	settlementOrder(t, f, "original", start.Add(time.Hour), 100_000_000, nil)
	s := settlementRefresh(t, f, f.month, now)
	settlementOrder(t, f, "late", start.Add(2*time.Hour), 20_000_000, nil)
	if _, err := f.s.repo.ApprovePromotionStatement("admin", s.ID, s.Version, now); err == nil {
		t.Fatal("stale totals approved")
	}
	if _, err := f.s.repo.RefundPromotionConsumption("admin", "partner", "original", "partial", "test partial", 30_000_000, now); err != nil {
		t.Fatal(err)
	}
	s = settlementRefresh(t, f, f.month, now)
	if s.CommissionNumerator != "60000000000" || s.AdjustmentNumerator != "-15000000000" {
		t.Fatalf("refund totals %+v", s)
	}
	a, err := f.s.repo.ApprovePromotionStatement("admin", s.ID, s.Version, now)
	if err != nil || a.PayableCents != 45 {
		t.Fatalf("net cents %+v %v", a, err)
	}
	var proofs int64
	f.db.Model(&model.PromotionProof{}).Count(&proofs)
	if proofs != 0 {
		t.Fatal("proof created without payment")
	}
}

func TestPromotionProofValidation(t *testing.T) {
	if _, err := promotionProof(nil); err == nil {
		t.Fatal("nil proof")
	}
	if _, err := promotionProof(&multipart.FileHeader{Size: 3 * 1024 * 1024}); err == nil {
		t.Fatal("large proof")
	}
	good := promotionTestProof(t)
	if p, err := promotionProof(good); err != nil || p.MimeType != "image/png" || len(p.SHA256) != 64 {
		t.Fatalf("proof %+v %v", p, err)
	}
	f, _, _ := promotionSettlementFixture(t)
	if _, err := f.s.ApprovePromotionMonth(f.partner, "unknown", 1); err == nil {
		t.Fatal("non-admin approval")
	}
	if _, err := f.s.RefundPromotionOrder(f.customer, "partner", PromotionRefundRequest{}); err == nil {
		t.Fatal("non-admin refund")
	}
}

func TestPromotionRefreshBoundsAndCurrentMonthApproval(t *testing.T) {
	f, start, now := promotionSettlementFixture(t)
	for _, month := range []string{start.AddDate(0, -1, 0).Format("2006-01"), now.AddDate(0, 2, 0).Format("2006-01"), "2026-13"} {
		if _, err := f.s.repo.RefreshPromotionMonth("partner", month, now); err == nil {
			t.Fatalf("invalid month accepted: %s", month)
		}
	}
	month := now.In(time.FixedZone("CST", 8*3600)).Format("2006-01")
	s := settlementRefresh(t, f, month, now)
	if _, err := f.s.repo.ApprovePromotionStatement("admin", s.ID, s.Version, now); err == nil {
		t.Fatal("current month approved")
	}
}

func TestPromotionConcurrentSettlementOperations(t *testing.T) {
	f, start, now := promotionSettlementFixture(t)
	settlementOrder(t, f, "concurrent", start.Add(time.Hour), 100_000_000, nil)
	s := settlementRefresh(t, f, f.month, now)
	race := func(work func() error) int {
		results := make(chan error, 8)
		var ready sync.WaitGroup
		ready.Add(8)
		gate := make(chan struct{})
		for range 8 {
			go func() { ready.Done(); <-gate; results <- work() }()
		}
		ready.Wait()
		close(gate)
		successes := 0
		for range 8 {
			if <-results == nil {
				successes++
			}
		}
		return successes
	}
	if n := race(func() error { _, e := f.s.repo.ApprovePromotionStatement("admin", s.ID, s.Version, now); return e }); n != 1 {
		t.Fatalf("approval successes %d", n)
	}
	before := f.account(t, "customer")
	if n := race(func() error {
		_, e := f.s.repo.RefundPromotionConsumption("admin", "partner", "concurrent", "same-request", "same refund", 20_000_000, now)
		return e
	}); n != 8 {
		t.Fatalf("idempotent refund replies %d", n)
	}
	after := f.account(t, "customer")
	if after.AvailableMicrocredits-before.AvailableMicrocredits != 20_000_000 {
		t.Fatal("concurrent duplicate credits")
	}
	var count int64
	if err := f.db.Model(&model.PromotionRefund{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("refund records %d %v", count, err)
	}
}

func TestPromotionDailyFailureDoesNotBlockOtherPartner(t *testing.T) {
	f, start, now := promotionSettlementFixture(t)
	settlementOrder(t, f, "good", start.Add(time.Hour), 100_000_000, nil)
	bad := model.PromotionPartner{UserID: "aaa-bad", Enabled: true, CreatedAt: start}
	if err := f.db.Create(&bad).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.PromotionRate{ID: "bad-rate", PartnerID: bad.UserID, RateBasisPoints: 10001, StartsAt: start}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.s.repo.RunPromotionDaily(now); err == nil {
		t.Fatal("bad history not rejected")
	}
	var job model.PromotionJob
	if err := f.db.First(&job, "id = ?", "partner").Error; err != nil || job.CompletedDay == "" {
		t.Fatalf("healthy partner not completed: %+v %v", job, err)
	}
	var badJobs int64
	if err := f.db.Model(&model.PromotionJob{}).Where("id = ?", bad.UserID).Count(&badJobs).Error; err != nil || badJobs != 0 {
		t.Fatalf("failed transaction retained marker: %d %v", badJobs, err)
	}
	if err := f.db.Model(&model.PromotionRate{}).Where("id = ?", "bad-rate").Update("rate_basis_points", 500).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.s.repo.RunPromotionDaily(now); err != nil {
		t.Fatal(err)
	}
	list, _, err := f.s.repo.PromotionStatements("partner", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range list {
		if row.Version != 1 {
			t.Fatal("healthy partner reprocessed after another partner failure")
		}
	}
}

func promotionTestProof(t *testing.T) *multipart.FileHeader {
	t.Helper()
	var data bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.Set(0, 0, color.RGBA{R: 100, A: 255})
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return promotionTestProofContent(t, data.Bytes())
}

func promotionTestProofContent(t *testing.T, data []byte) *multipart.FileHeader {
	t.Helper()
	var content bytes.Buffer
	w := multipart.NewWriter(&content)
	p, err := w.CreateFormFile("proof", "test.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Write(data); err != nil {
		t.Fatal(err)
	}
	w.Close()
	req := httptest.NewRequest("POST", "/", &content)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if err := req.ParseMultipartForm(1024 * 1024); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { req.MultipartForm.RemoveAll() })
	return req.MultipartForm.File["proof"][0]
}
