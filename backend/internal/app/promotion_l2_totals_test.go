package app

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// statementTotals is what an admin reviews on the L1 statement.
type statementTotals struct {
	pendingCount           int64
	pending, nominal, capR string
	downline               string
	downlinePending        bool
	commission             string
}

func totalsOf(s *model.PromotionStatement) statementTotals {
	return statementTotals{s.PendingOrderCount, s.PendingNumerator, s.NominalNumerator, s.CapReductionNumerator, s.DownlineNumerator, s.DownlinePending, s.CommissionNumerator}
}

func (f *shareFixture) approve(t *testing.T, partner string) error {
	t.Helper()
	s, _ := f.refresh(t, partner)
	_, err := f.s.repo.ApprovePromotionStatement("admin", s.ID, s.Version, f.monthEnd.Add(time.Hour))
	return err
}

// The three review scenarios, with one 10-yuan order (1e8 microcredits) on the
// L2's customer. p1=500, p2=300, c2=2000, global cap 4000.
func TestPromotionL2StatementTotalsOnlyCountDirectRows(t *testing.T) {
	const blocked = "仍有成本待核算的订单，请先补录成本并更新汇总"
	for _, c := range []struct {
		name       string
		capOff     bool
		cost       *int64
		want       statementTotals
		approveErr string
	}{
		// Unknown cost, cap on: the L1 total is pending (1 order, nominal 5e10);
		// the L2 share is pending too, which only sets the flag.
		{"unknown cost, cap on", false, nil,
			statementTotals{1, "50000000000", "50000000000", "0", "0", true, "0"}, blocked},
		// Cost 95M (gross 5M): L1 capped 5e10 → 2e10 (reduction 3e10);
		// L2 capped 3e10 → 1e10, deducted as -1e10. Net 1e10.
		{"both capped", false, cost(95_000_000),
			statementTotals{0, "0", "50000000000", "30000000000", "-10000000000", false, "10000000000"}, ""},
		// Cap off, unknown cost: L1 needs no cost (uncapped 5e10); the L2 share
		// still caps at c2 and needs cost, so only the flag blocks review.
		{"cap off, unknown cost", true, nil,
			statementTotals{0, "0", "50000000000", "0", "0", true, "50000000000"}, blocked},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newShareFixture(t)
			if c.capOff {
				if _, err := f.s.repo.SavePromotionCapPolicy("admin", false, 4000, 1, f.base.Add(time.Hour)); err != nil {
					t.Fatal(err)
				}
			}
			f.order(t, "l2", "stranger", f.base.Add(24*time.Hour), 100_000_000, c.cost)
			l1, _ := f.refresh(t, "partner")
			if got := totalsOf(l1); got != c.want {
				t.Fatalf("L1 totals\n got  %+v\n want %+v", got, c.want)
			}
			if l1.OrderCount != 1 || l1.ConsumptionMicrocredits != 100_000_000 {
				t.Fatalf("L1 counted the order twice: orders=%d consumption=%d", l1.OrderCount, l1.ConsumptionMicrocredits)
			}
			err := f.approve(t, "partner")
			if c.approveErr == "" && err != nil {
				t.Fatalf("L1 approval blocked: %v", err)
			}
			if c.approveErr != "" && (err == nil || err.Error() != c.approveErr) {
				t.Fatalf("L1 approval error = %v, want %q", err, c.approveErr)
			}
			// The L2 statement has no downline: its own pending count blocks it.
			l2, _ := f.refresh(t, "invitee")
			if l2.DownlinePending || l2.DownlineNumerator != "0" {
				t.Fatalf("L2 statement has downline totals %+v", totalsOf(l2))
			}
			if err := f.approve(t, "invitee"); (c.approveErr == "") != (err == nil) {
				t.Fatalf("L2 approval error = %v, blocked want %v", err, c.approveErr != "")
			}
		})
	}
}

func TestPromotionL2StatementTotalsWithTwoLevel2Partners(t *testing.T) {
	f := newShareFixture(t)
	second := &model.User{ID: "invitee2", Username: "invitee2", Role: model.UserRoleUser, Status: model.UserStatusActive}
	client := &model.User{ID: "client2", Username: "client2", Role: model.UserRoleUser, Status: model.UserStatusActive}
	for _, u := range []*model.User{second, client} {
		if err := f.db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	inv, err := f.s.InvitePromotionLevel2(f.partner, PromotionL2InviteRequest{Account: "invitee2", RateBasisPoints: 100, CapBasisPoints: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.AcceptPromotionInvitation(second, inv.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.BindPromotionCustomer(f.admin, PromotionBindingRequest{PartnerID: "invitee2", UserID: "client2", CustomerLabel: "L2b Co"}); err != nil {
		t.Fatal(err)
	}
	f.rebase(t)
	at := f.base.Add(24 * time.Hour)
	f.order(t, "direct", "customer", at, 100_000_000, cost(10_000_000))
	f.order(t, "a", "stranger", at, 100_000_000, cost(10_000_000))
	f.order(t, "b", "client2", at, 100_000_000, cost(10_000_000))
	// Gross 90M each, nothing capped. L1 5e10 on every order = 1.5e11.
	// invitee 300 → 3e10; invitee2 100 → 1e10. Downline -4e10, net 1.1e11.
	l1, rows := f.refresh(t, "partner")
	want := statementTotals{0, "0", "150000000000", "0", "-40000000000", false, "110000000000"}
	if got := totalsOf(l1); got != want {
		t.Fatalf("L1 totals\n got  %+v\n want %+v", got, want)
	}
	if l1.OrderCount != 3 || l1.ConsumptionMicrocredits != 300_000_000 {
		t.Fatalf("L1 orders=%d consumption=%d, want 3 and 3e8", l1.OrderCount, l1.ConsumptionMicrocredits)
	}
	got := sums(t, rows)
	if got["downline_share/stranger"] != "-30000000000" || got["downline_share/client2"] != "-10000000000" {
		t.Fatalf("per-L2 deductions %v", got)
	}
	a, _ := f.refresh(t, "invitee")
	b, _ := f.refresh(t, "invitee2")
	if a.CommissionNumerator != "30000000000" || b.CommissionNumerator != "10000000000" || a.OrderCount != 1 || b.OrderCount != 1 {
		t.Fatalf("L2 statements a=%s/%d b=%s/%d", a.CommissionNumerator, a.OrderCount, b.CommissionNumerator, b.OrderCount)
	}
	for _, partner := range []string{"partner", "invitee", "invitee2"} {
		if err := f.approve(t, partner); err != nil {
			t.Fatalf("approve %s: %v", partner, err)
		}
	}
}

func TestPromotionL2RateWithoutCapIsInvalidHistory(t *testing.T) {
	f := newShareFixture(t)
	f.order(t, "l2", "stranger", f.base.Add(24*time.Hour), 100_000_000, cost(10_000_000))
	if err := f.db.Exec("UPDATE promotion_rates SET cap_basis_points = NULL WHERE partner_id = ?", "invitee").Error; err != nil {
		t.Fatal(err)
	}
	for _, partner := range []string{"partner", "invitee"} {
		_, err := f.s.repo.RefreshPromotionMonth(partner, f.month, f.monthEnd.Add(time.Hour))
		if err == nil || err.Error() != "推广比例历史无效" {
			t.Fatalf("%s refresh error = %v, want 推广比例历史无效", partner, err)
		}
	}
}

func TestPromotionL2RequiresConfiguredCapPolicy(t *testing.T) {
	const want = "请先配置毛利封顶规则"
	f := newShareFixture(t)
	req, err := f.s.SubmitPromotionRateChange(f.partner, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 200, CapBasisPoints: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.PromotionCapPolicy{}).Error; err != nil {
		t.Fatal(err)
	}
	_, err = f.s.InvitePromotionLevel2(f.partner, PromotionL2InviteRequest{Account: "stranger2", RateBasisPoints: 100, CapBasisPoints: 100})
	expectStatus(t, err, 400, want)
	_, err = f.s.ReviewPromotionRateChange(f.admin, req.ID, PromotionL2ReviewRequest{Approve: true})
	expectStatus(t, err, 400, want)
	// The L2 share has no global ratio to be bounded by: the statements stop.
	f.order(t, "l2", "stranger", f.base.Add(24*time.Hour), 100_000_000, cost(10_000_000))
	if _, err := f.s.repo.RefreshPromotionMonth("invitee", f.month, f.monthEnd.Add(time.Hour)); err == nil || err.Error() != want {
		t.Fatalf("L2 refresh without policy = %v, want %q", err, want)
	}
	// Level 1 alone keeps today's behaviour: no policy means uncapped.
	g := newShareFixture(t)
	if err := g.db.Exec("DELETE FROM promotion_rates WHERE partner_id = ?", "invitee").Error; err != nil {
		t.Fatal(err)
	}
	if err := g.db.Exec("DELETE FROM promotion_partners WHERE user_id = ?", "invitee").Error; err != nil {
		t.Fatal(err)
	}
	if err := g.db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.PromotionCapPolicy{}).Error; err != nil {
		t.Fatal(err)
	}
	g.order(t, "direct", "customer", g.base.Add(24*time.Hour), 100_000_000, cost(95_000_000))
	l1, _ := g.refresh(t, "partner")
	if l1.CommissionNumerator != "50000000000" || l1.CappedOrderCount != 0 || l1.PendingOrderCount != 0 {
		t.Fatalf("L1 without policy changed: %+v", totalsOf(l1))
	}
}

func TestPromotionBindLockConflictIsRetryable(t *testing.T) {
	for _, code := range []string{"40P01", "40001"} {
		expectStatus(t, promotionWriteError(&pgconn.PgError{Code: code}), 409, "操作冲突，请重试")
	}
	// Through the real binding entry: the database reports a deadlock.
	f := newPromotionSimulation(t)
	if err := f.db.AutoMigrate(&model.PromotionBindingHistory{}); err != nil {
		t.Fatal(err)
	}
	other := &model.User{ID: "other", Username: "other", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := f.db.Create(other).Error; err != nil {
		t.Fatal(err)
	}
	const name = "test:inject_deadlock"
	if err := f.db.Callback().Create().Before("gorm:create").Register(name, func(db *gorm.DB) {
		if db.Statement.Table == "promotion_bindings" {
			_ = db.AddError(&pgconn.PgError{Code: "40P01", Message: "deadlock detected"})
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.db.Callback().Create().Remove(name) })
	err := f.s.BindPromotionCustomer(f.admin, PromotionBindingRequest{PartnerID: "partner", UserID: "other", CustomerLabel: "Co"})
	expectStatus(t, err, 409, "操作冲突，请重试")
	var bound int64
	f.db.Model(&model.PromotionBinding{}).Where("user_id = ?", "other").Count(&bound)
	if bound != 0 {
		t.Fatal("binding written despite the conflict")
	}
}
