package app

import (
	"fmt"
	"math/big"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func signedRefundFixture(t *testing.T, enabled bool, pending bool) *shareFixture {
	t.Helper()
	f := newShareFixture(t)
	for id, rate := range map[string]int64{"partner": 1000, "invitee": 900} {
		if err := f.db.Model(&model.PromotionRate{}).Where("partner_id = ?", id).Update("rate_basis_points", rate).Error; err != nil {
			t.Fatal(err)
		}
		if err := f.db.Model(&model.PromotionPartner{}).Where("user_id = ?", id).Update("rate_basis_points", rate).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.Model(&model.PromotionCapPolicy{}).Where("1 = 1").Update("enabled", enabled).Error; err != nil {
		t.Fatal(err)
	}
	c := cost(60_000_000)
	if pending {
		c = nil
	}
	f.order(t, "signed", "stranger", f.base.Add(24*time.Hour), 100_000_000, c)
	return f
}

func signedRefundState(t *testing.T, f *shareFixture) string {
	t.Helper()
	var account model.CreditAccount
	var order model.BillingOrder
	if err := f.db.First(&account, "user_id = ?", "stranger").Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.First(&order, "id = ?", "signed").Error; err != nil {
		t.Fatal(err)
	}
	var rows, ledger, audits int64
	f.db.Model(&model.PromotionRefund{}).Count(&rows)
	f.db.Model(&model.CreditLedgerEntry{}).Count(&ledger)
	f.db.Model(&model.PromotionAudit{}).Count(&audits)
	return fmt.Sprint(account.AvailableMicrocredits, ":", account.Version, ":", order.SettledRefundMicrocredits, ":", rows, ":", ledger, ":", audits)
}

func assertSignedEvent(t *testing.T, f *shareFixture, request, net, share string, pending bool) {
	t.Helper()
	var a, b model.PromotionRefund
	if err := f.db.First(&a, "request_id = ?", request).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.First(&b, "request_id = ?", "l2:"+a.ID).Error; err != nil {
		t.Fatal(err)
	}
	if a.PartnerID != "partner" || b.PartnerID != "invitee" || a.CommissionNumerator != net || b.CommissionNumerator != share || a.CalculationPending != pending || b.CalculationPending != pending {
		t.Fatalf("event: %+v / %+v", a, b)
	}
}

func assertSignedStatements(t *testing.T, f *shareFixture, month string, a, b int64) {
	t.Helper()
	sum := new(big.Int)
	for i, id := range []string{"partner", "invitee"} {
		s, err := f.s.repo.RefreshPromotionMonth(id, month, f.monthEnd.Add(48*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		want := a
		if i == 1 {
			want = b
		}
		if s.AdjustmentNumerator != fmt.Sprint(want) {
			t.Fatalf("%s adjustment %s want %d", id, s.AdjustmentNumerator, want)
		}
		v, err := promotionStatementView(*s)
		if err != nil {
			t.Fatal(err)
		}
		if v.AdjustmentYuan != new(big.Rat).SetFrac(big.NewInt(want), big.NewInt(100_000_000_000)).FloatString(11) {
			t.Fatalf("signed output: %+v", v)
		}
		n, ok := new(big.Int).SetString(s.CommissionNumerator, 10)
		if !ok {
			t.Fatal(s.CommissionNumerator)
		}
		sum.Add(sum, n)
		sum.Add(sum, big.NewInt(want))
	}
	if month == f.month && sum.String() != fmt.Sprint(100_000_000_000+a+b) {
		t.Fatal("conservation", sum)
	}
}

func TestPromotionL2SignedRefundSequence(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			f := signedRefundFixture(t, enabled, false)
			var initial model.CreditAccount
			f.db.First(&initial, "user_id = ?", "stranger")
			for i, amount := range []int64{5_000_000, 5_000_000, 90_000_000} {
				request := fmt.Sprintf("signed-%d", i)
				row, err := f.refund(t, "partner", "signed", request, amount)
				if err != nil {
					t.Fatal(err)
				}
				net, share := "-5000000000", "10000000000"
				adj1, adj2 := int64(5_000_000_000*(i+1)), int64(-10_000_000_000*(i+1))
				if i == 2 {
					net, share = "30000000000", "60000000000"
					adj1, adj2 = -20_000_000_000, -80_000_000_000
				}
				assertSignedEvent(t, f, request, net, share, false)
				assertSignedStatements(t, f, f.month, adj1, adj2)
				before := signedRefundState(t, f)
				replay, err := f.refund(t, "partner", "signed", request, amount)
				if err != nil || replay.ID != row.ID {
					t.Fatal("replay", err)
				}
				if signedRefundState(t, f) != before {
					t.Fatal("replay wrote")
				}
				var account model.CreditAccount
				f.db.First(&account, "user_id = ?", "stranger")
				refunded := int64((i + 1) * 5_000_000)
				if i == 2 {
					refunded = 100_000_000
				}
				if account.AvailableMicrocredits != initial.AvailableMicrocredits+refunded {
					t.Fatal("credit refund", account)
				}
				var count int64
				f.db.Model(&model.PromotionRefund{}).Count(&count)
				if count != int64(2*(i+1)) {
					t.Fatal("pair count", count)
				}
			}
		})
	}
}

func TestPromotionL2SignedRefundCostResolution(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			f := signedRefundFixture(t, enabled, true)
			for i := 0; i < 2; i++ {
				request := fmt.Sprintf("pending-%d", i)
				// Distinct event times preserve cumulative ordering without relying on random IDs.
				_, err := f.s.repo.RefundPromotionConsumption("admin", "partner", "signed", request, "refund", 5_000_000, f.monthEnd.Add(time.Duration(i+2)*time.Hour))
				if err != nil {
					t.Fatal(err)
				}
				assertSignedEvent(t, f, request, "0", "0", true)
			}
			var before model.CreditAccount
			f.db.First(&before, "user_id = ?", "stranger")
			var ledgerBefore int64
			f.db.Model(&model.CreditLedgerEntry{}).Count(&ledgerBefore)
			if err := f.s.repo.ResolvePromotionCost("admin", "partner", "signed", "invoice", 60_000_000, f.monthEnd.Add(4*time.Hour)); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				assertSignedEvent(t, f, fmt.Sprintf("pending-%d", i), "-5000000000", "10000000000", false)
			}
			assertSignedStatements(t, f, f.month, 10_000_000_000, -20_000_000_000)
			// Resolution may add its audit, but must not credit the customer a second time.
			var account model.CreditAccount
			f.db.First(&account, "user_id = ?", "stranger")
			var ledgerAfter int64
			f.db.Model(&model.CreditLedgerEntry{}).Count(&ledgerAfter)
			if account.AvailableMicrocredits != before.AvailableMicrocredits || account.Version != before.Version || ledgerAfter != ledgerBefore {
				t.Fatal("cost resolution credited twice")
			}
		})
	}
}

func TestPromotionL2SignedRefundClosedMonth(t *testing.T) {
	f := signedRefundFixture(t, true, false)
	for _, id := range []string{"partner", "invitee"} {
		if err := f.approve(t, id); err != nil {
			t.Fatal(err)
		}
	}
	row, err := f.refund(t, "partner", "signed", "closed", 5_000_000)
	if err != nil {
		t.Fatal(err)
	}
	next := f.monthEnd.Format("2006-01")
	if row.Month != next || row.OriginalMonth != f.month {
		t.Fatal("month", row)
	}
	assertSignedEvent(t, f, "closed", "-5000000000", "10000000000", false)
	assertSignedStatements(t, f, next, 5_000_000_000, -10_000_000_000)
	var old []model.PromotionStatement
	f.db.Where("month = ?", f.month).Find(&old)
	for _, s := range old {
		if s.Status == model.PromotionDraft || s.AdjustmentNumerator != "0" {
			t.Fatal("closed statement changed", s)
		}
	}
	// The existing rule rejects a refund when both original and target month are closed.
	for _, id := range []string{"partner", "invitee"} {
		update := f.db.Model(&model.PromotionStatement{}).Where("partner_id = ? AND month = ?", id, next).Update("status", model.PromotionApproved)
		if update.Error != nil || update.RowsAffected != 1 {
			t.Fatalf("close target %s/%s: %d %v", id, next, update.RowsAffected, update.Error)
		}
	}
	before := signedRefundState(t, f)
	if _, err := f.refund(t, "partner", "signed", "both-closed", 5_000_000); err == nil || err.Error() != "退款调整账期已关闭" {
		t.Fatal("closed rule", err)
	}
	if signedRefundState(t, f) != before {
		t.Fatal("rejected refund wrote")
	}
}

func TestPromotionL2SignedRefundFullLimit(t *testing.T) {
	f := signedRefundFixture(t, true, false)
	row, err := f.refund(t, "partner", "signed", "full", 100_000_000)
	if err != nil {
		t.Fatal(err)
	}
	before := signedRefundState(t, f)
	if _, err := f.refund(t, "partner", "signed", "extra", 1); err == nil || err.Error() != "退款超出剩余实际扣款或订单未完成" {
		t.Fatal("limit", err)
	}
	if signedRefundState(t, f) != before {
		t.Fatal("over refund wrote")
	}
	replay, err := f.refund(t, "partner", "signed", "full", 100_000_000)
	if err != nil || replay.ID != row.ID {
		t.Fatal("replay", err)
	}
	if signedRefundState(t, f) != before {
		t.Fatal("full replay wrote")
	}
}
