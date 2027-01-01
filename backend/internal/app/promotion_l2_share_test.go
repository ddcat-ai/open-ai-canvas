package app

import (
	"math/big"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

// shareFixture: L1 "partner" p1=500 (5%), global cap 4000 (40%) enabled.
// L2 "invitee" p2=300, c2=2000 (accepted at base). "customer" is the L1's
// direct customer; "stranger" is the L2's customer. All timestamps sit in one
// Beijing month, the month both partners were created in.
type shareFixture struct {
	*l2Fixture
	base     time.Time
	month    string
	monthEnd time.Time
}

func newShareFixture(t *testing.T) *shareFixture {
	t.Helper()
	l := newL2Fixture(t)
	if err := l.db.AutoMigrate(&model.PromotionStatement{}, &model.PromotionSummary{}, &model.PromotionProof{}, &model.PromotionRefund{}, &model.PromotionJob{}, &model.PromotionPayoutAccount{}, &model.PromotionNoticeAcceptance{}); err != nil {
		t.Fatal(err)
	}
	// A fixed month: statement refreshes and approvals take "now" as a
	// parameter, so nothing depends on the real clock.
	base := l.now
	l.inviteAndAccept(t, 300, 2000)
	if err := l.s.BindPromotionCustomer(l.admin, PromotionBindingRequest{PartnerID: "invitee", UserID: "stranger", CustomerLabel: "L2 Co"}); err != nil {
		t.Fatal(err)
	}
	local := base.In(promotionTestZone)
	monthStart := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, promotionTestZone)
	f := &shareFixture{l2Fixture: l, base: base, month: monthStart.Format("2006-01"), monthEnd: monthStart.AddDate(0, 1, 0)}
	f.rebase(t)
	return f
}

// rebase moves every partner, binding, history and open rate start to the
// month start, and the cap policy just before it, so only a scenario's own
// changes matter. Safe to call again after adding partners.
func (f *shareFixture) rebase(t *testing.T) {
	t.Helper()
	l := f.l2Fixture
	monthStart := f.monthEnd.AddDate(0, -1, 0)
	for _, sql := range []string{
		"UPDATE promotion_partners SET created_at = ?",
		"UPDATE promotion_binding_histories SET starts_at = ?",
		"UPDATE promotion_bindings SET created_at = ?",
	} {
		if err := l.db.Exec(sql, monthStart.UTC()).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := l.db.Exec("UPDATE promotion_rates SET starts_at = ? WHERE ends_at IS NULL", monthStart.UTC()).Error; err != nil {
		t.Fatal(err)
	}
	if err := l.db.Exec("UPDATE promotion_cap_policies SET starts_at = ?, starts_at_ns = ?", monthStart.Add(-time.Hour).UTC(), monthStart.Add(-time.Hour).UnixNano()).Error; err != nil {
		t.Fatal(err)
	}
}

// retime moves the switch made by a real-clock partner setting (configure
// uses time.Now) to at, inside the fixture month.
func (f *shareFixture) retime(t *testing.T, partner string, at time.Time) {
	t.Helper()
	if err := f.db.Exec("UPDATE promotion_rates SET ends_at = ? WHERE partner_id = ? AND ends_at IS NOT NULL", at.UTC(), partner).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Exec("UPDATE promotion_rates SET starts_at = ? WHERE partner_id = ? AND ends_at IS NULL", at.UTC(), partner).Error; err != nil {
		t.Fatal(err)
	}
}

func (f *shareFixture) order(t *testing.T, id, user string, at time.Time, actual int64, cost *int64) {
	t.Helper()
	at = at.UTC()
	// 退款要回补订单所属的个人积分账户；旧实现靠 bundle 的 lockCreditAccount 隐式建户，这里显式建。
	if err := f.db.Where("user_id = ?", user).FirstOrCreate(&model.CreditAccount{UserID: user}).Error; err != nil {
		t.Fatal(err)
	}
	o := model.BillingOrder{ID: id, UserID: user, IdempotencyKey: id, Model: "Model A", Capability: "text", BillingMode: "fixed_request", UnitPriceMicrocredits: actual, MultiplierBasisPoints: 10000, Quantity: 1, ActualAmountMicrocredits: actual, Status: model.BillingStatusSettled, SettledAt: &at, SettledAtNS: at.UnixNano(), SettledCostMicrocredits: cost}
	if err := f.db.Create(&o).Error; err != nil {
		t.Fatal(err)
	}
}

func (f *shareFixture) refresh(t *testing.T, partner string) (*model.PromotionStatement, []model.PromotionSummary) {
	t.Helper()
	s, err := f.s.repo.RefreshPromotionMonth(partner, f.month, f.monthEnd.Add(time.Hour))
	if err != nil {
		t.Fatalf("refresh %s: %v", partner, err)
	}
	var rows []model.PromotionSummary
	if err := f.db.Where("statement_id = ?", s.ID).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Role != model.PromotionSummaryRoleDirect && row.Role != model.PromotionSummaryRoleDownlineShare {
			t.Fatalf("summary row without explicit role: %+v", row)
		}
	}
	return s, rows
}

// sums returns commission numerators per role and customer, plus the totals.
func sums(t *testing.T, rows []model.PromotionSummary) map[string]string {
	t.Helper()
	acc := map[string]*big.Int{}
	add := func(k string, v *big.Int) {
		if acc[k] == nil {
			acc[k] = new(big.Int)
		}
		acc[k].Add(acc[k], v)
	}
	for _, row := range rows {
		n, ok := new(big.Int).SetString(row.CommissionNumerator, 10)
		if !ok {
			t.Fatalf("bad numerator %+v", row)
		}
		add(row.Role+"/"+row.CustomerID, n)
		add(row.Role, n)
	}
	out := map[string]string{}
	for k, v := range acc {
		out[k] = v.String()
	}
	return out
}

func cost(v int64) *int64 { return &v }

// expect checks the L1 and L2 statements and that their sum is the platform
// payout, which equals the L1 total as if no L2 existed.
func (f *shareFixture) expect(t *testing.T, l1Direct, l1Total, l2Share string) {
	t.Helper()
	l1, l1Rows := f.refresh(t, "partner")
	l2, l2Rows := f.refresh(t, "invitee")
	got := sums(t, l1Rows)
	zeroIfEmpty := func(v string) string {
		if v == "" {
			return "0"
		}
		return v
	}
	if zeroIfEmpty(got["direct/customer"]) != l1Direct {
		t.Fatalf("L1 direct customer = %s, want %s (%v)", got["direct/customer"], l1Direct, got)
	}
	if zeroIfEmpty(got["direct/stranger"]) != l1Total {
		t.Fatalf("L1 total on L2 customer = %s, want %s (%v)", got["direct/stranger"], l1Total, got)
	}
	wantShare := "0"
	if l2Share != "0" {
		wantShare = "-" + l2Share
	}
	if zeroIfEmpty(got["downline_share/stranger"]) != wantShare {
		t.Fatalf("L1 downline_share = %s, want %s (%v)", got["downline_share/stranger"], wantShare, got)
	}
	if l2.CommissionNumerator != l2Share {
		t.Fatalf("L2 statement = %s, want %s (%v)", l2.CommissionNumerator, l2Share, sums(t, l2Rows))
	}
	for _, row := range l2Rows {
		if row.Role != model.PromotionSummaryRoleDirect || row.CustomerID != "stranger" {
			t.Fatalf("L2 statement row %+v", row)
		}
	}
	direct, _ := new(big.Int).SetString(l1Direct, 10)
	total, _ := new(big.Int).SetString(l1Total, 10)
	share, _ := new(big.Int).SetString(l2Share, 10)
	wantL1 := new(big.Int).Add(direct, new(big.Int).Sub(total, share))
	if l1.CommissionNumerator != wantL1.String() {
		t.Fatalf("L1 statement net = %s, want %s", l1.CommissionNumerator, wantL1)
	}
	l1n, _ := new(big.Int).SetString(l1.CommissionNumerator, 10)
	l2n, _ := new(big.Int).SetString(l2.CommissionNumerator, 10)
	if platform := new(big.Int).Add(l1n, l2n); platform.Cmp(new(big.Int).Add(direct, total)) != 0 {
		t.Fatalf("platform payout %s, want %s (unchanged by the split)", platform, new(big.Int).Add(direct, total))
	}
}

func TestPromotionL2ShareBasicAndCapStates(t *testing.T) {
	// 100,000,000 microcredits (10 yuan); numerators are microcredits × bps.
	for _, c := range []struct {
		name                  string
		cost                  int64
		l1Direct, l1Total, l2 string
	}{
		// gross 90M: L1 min(5e10, 3.6e11) = 5e10; L2 min(3e10, 1.8e11) = 3e10.
		{"uncapped by margin", 10_000_000, "50000000000", "50000000000", "30000000000"},
		// gross 5M: L1 min(5e10, 2e10) = 2e10; L2 min(3e10, 1e10) = 1e10.
		{"capped by margin", 95_000_000, "20000000000", "20000000000", "10000000000"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newShareFixture(t)
			at := f.base.Add(24 * time.Hour)
			f.order(t, "direct", "customer", at, 100_000_000, cost(c.cost))
			f.order(t, "l2", "stranger", at, 100_000_000, cost(c.cost))
			f.expect(t, c.l1Direct, c.l1Total, c.l2)
		})
	}
}

func TestPromotionL2ShareGlobalCapDisabledStillCapsL2(t *testing.T) {
	f := newShareFixture(t)
	off := f.base.Add(time.Hour)
	if _, err := f.s.repo.SavePromotionCapPolicy("admin", false, 4000, 1, off); err != nil {
		t.Fatal(err)
	}
	at := f.base.Add(24 * time.Hour)
	f.order(t, "direct", "customer", at, 100_000_000, cost(95_000_000))
	f.order(t, "l2", "stranger", at, 100_000_000, cost(95_000_000))
	// L1 uncapped: 5e10 each. L2 still capped at min(2000, 4000): min(3e10, 1e10) = 1e10.
	f.expect(t, "50000000000", "50000000000", "10000000000")
}

func TestPromotionL2ShareUsesEffectiveRateAndCap(t *testing.T) {
	t.Run("p1 lowered below p2", func(t *testing.T) {
		f := newShareFixture(t)
		f.configure(t, true, 200, 1)
		f.retime(t, "partner", f.base.Add(time.Hour))
		at := f.base.Add(24 * time.Hour)
		f.order(t, "l2", "stranger", at, 100_000_000, cost(10_000_000))
		// p1 = 200 → L1 2e10; p2_eff = min(300, 200) = 200 → L2 2e10.
		f.expect(t, "0", "20000000000", "20000000000")
	})
	t.Run("global cap lowered below c2", func(t *testing.T) {
		f := newShareFixture(t)
		if _, err := f.s.repo.SavePromotionCapPolicy("admin", true, 1500, 1, f.base.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		at := f.base.Add(24 * time.Hour)
		f.order(t, "l2", "stranger", at, 100_000_000, cost(50_000_000))
		// gross 50M. L1 min(5e10, 50M×1500 = 7.5e10) = 5e10.
		// c2_eff = min(2000, 1500) = 1500: L2 min(3e10, 7.5e10) = 3e10.
		f.expect(t, "0", "50000000000", "30000000000")
		f2 := newShareFixture(t)
		if _, err := f2.s.repo.SavePromotionCapPolicy("admin", true, 1500, 1, f2.base.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		f2.order(t, "l2", "stranger", f2.base.Add(24*time.Hour), 100_000_000, cost(90_000_000))
		// gross 10M. L1 min(5e10, 1.5e10) = 1.5e10; L2 min(3e10, 10M×1500) = 1.5e10 (c2 = 2000 would give 2e10).
		f2.expect(t, "0", "15000000000", "15000000000")
	})
}

func TestPromotionL2ShareFrozenWhenL1DisabledAndFullWhenL2Disabled(t *testing.T) {
	t.Run("L1 disabled", func(t *testing.T) {
		f := newShareFixture(t)
		f.configure(t, false, 500, 1)
		f.retime(t, "partner", f.base.Add(time.Hour))
		at := f.base.Add(24 * time.Hour)
		f.order(t, "direct", "customer", at, 100_000_000, cost(10_000_000))
		f.order(t, "l2", "stranger", at, 100_000_000, cost(10_000_000))
		f.expect(t, "0", "0", "0")
	})
	t.Run("L2 disabled", func(t *testing.T) {
		f := newShareFixture(t)
		f.setNow(t, f.base.Add(time.Hour))
		if err := f.s.DisablePromotionLevel2(f.admin, "invitee"); err != nil {
			t.Fatal(err)
		}
		at := f.base.Add(24 * time.Hour)
		f.order(t, "l2", "stranger", at, 100_000_000, cost(10_000_000))
		// L2 share 0; L1 keeps the full 5e10 on the L2's customer.
		f.expect(t, "0", "50000000000", "0")
	})
}

func TestPromotionL2ShareSwitchesAtApprovedMidnight(t *testing.T) {
	f := newShareFixture(t)
	local := f.base.In(promotionTestZone)
	submitAt := time.Date(local.Year(), local.Month(), local.Day(), 22, 0, 0, 0, promotionTestZone)
	if !submitAt.After(f.base) {
		submitAt = submitAt.Add(24 * time.Hour)
	}
	f.setNow(t, submitAt)
	req, err := f.s.SubmitPromotionRateChange(f.partner, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 100, CapBasisPoints: 2000})
	if err != nil {
		t.Fatal(err)
	}
	f.setNow(t, submitAt.Add(90*time.Minute)) // 23:30 Beijing
	done, err := f.s.ReviewPromotionRateChange(f.admin, req.ID, PromotionL2ReviewRequest{Approve: true})
	if err != nil {
		t.Fatal(err)
	}
	midnight := *done.EffectiveAt
	if midnight.In(promotionTestZone).Format("2006-01") != f.month {
		t.Skip("approved midnight falls in the next month; scenario needs a mid-month day")
	}
	f.order(t, "before", "stranger", midnight.Add(-time.Nanosecond), 100_000_000, cost(10_000_000))
	f.order(t, "after", "stranger", midnight, 100_000_000, cost(10_000_000))
	// L1 5e10 each = 1e11. L2: old 300 → 3e10, new 100 → 1e10, sum 4e10.
	f.expect(t, "0", "100000000000", "40000000000")
	_, rows := f.refresh(t, "invitee")
	byRate := map[int64]int64{}
	for _, row := range rows {
		byRate[row.RateBasisPoints] += row.OrderCount
	}
	if byRate[300] != 1 || byRate[100] != 1 {
		t.Fatalf("L2 rows by rate %v, want one order at 300 and one at 100", byRate)
	}
}

func TestPromotionL2ShareRoundingCarriesSeparately(t *testing.T) {
	f := newShareFixture(t)
	at := f.base.Add(24 * time.Hour)
	// 1,234,567 microcredits, no cost: L1 1234567×500, L2 1234567×300.
	f.order(t, "l2", "stranger", at, 1_234_567, cost(0))
	f.expect(t, "0", "617283500", "370370100")
	approve := func(partner string) *model.PromotionStatement {
		t.Helper()
		s, _ := f.refresh(t, partner)
		got, err := f.s.repo.ApprovePromotionStatement("admin", s.ID, s.Version, f.monthEnd.Add(time.Hour))
		if err != nil {
			t.Fatalf("approve %s: %v", partner, err)
		}
		return got
	}
	l1, l2 := approve("partner"), approve("invitee")
	// 1e9 numerator units = one cent. Each level floors to cents and carries
	// the remainder into the next month on its own.
	cents := func(s *model.PromotionStatement) *big.Int {
		return new(big.Int).Mul(big.NewInt(s.PayableCents), big.NewInt(1_000_000_000))
	}
	carry := func(s *model.PromotionStatement) *big.Int {
		v, ok := new(big.Int).SetString(s.CarryOutNumerator, 10)
		if !ok {
			t.Fatalf("carry %q", s.CarryOutNumerator)
		}
		return v
	}
	for name, s := range map[string]*model.PromotionStatement{"L1": l1, "L2": l2} {
		n, _ := new(big.Int).SetString(s.CommissionNumerator, 10)
		if back := new(big.Int).Add(cents(s), carry(s)); back.Cmp(n) != 0 {
			t.Fatalf("%s payable+carry = %s, want %s", name, back, n)
		}
	}
	total := new(big.Int).Add(new(big.Int).Add(cents(l1), carry(l1)), new(big.Int).Add(cents(l2), carry(l2)))
	if total.String() != "617283500" {
		t.Fatalf("month total %s, want 617283500 (L1 total, unchanged by the split)", total)
	}
}
