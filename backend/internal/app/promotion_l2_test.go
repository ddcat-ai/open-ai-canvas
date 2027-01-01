package app

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

var promotionTestZone = time.FixedZone("Asia/Shanghai", 8*3600)

// l2Fixture: L1 "partner" (rate 500 = 5%), global cap 4000 (40%), and two
// ordinary users "invitee" and "stranger". "customer" is bound to the L1.
type l2Fixture struct {
	*promotionSimulation
	invitee, stranger *model.User
	now               time.Time
}

func newL2Fixture(t *testing.T) *l2Fixture {
	t.Helper()
	f := newPromotionSimulation(t)
	if err := f.db.AutoMigrate(&model.PromotionCapPolicy{}, &model.PromotionInvitation{}, &model.PromotionRateChangeRequest{}, &model.PromotionBindingHistory{}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"CREATE UNIQUE INDEX IF NOT EXISTS idx_promotion_invitation_pending_invitee ON promotion_invitations (invitee_user_id) WHERE status = 'pending'",
		"CREATE UNIQUE INDEX IF NOT EXISTS idx_promotion_rate_change_pending_l2 ON promotion_rate_change_requests (l2_partner_id) WHERE status = 'pending'",
	} {
		if err := f.db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.s.repo.SavePromotionCapPolicy("admin", true, 4000, 0, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	l := &l2Fixture{promotionSimulation: f, now: time.Date(2026, 11, 3, 10, 0, 0, 0, promotionTestZone)}
	l.invitee = &model.User{ID: "invitee", Username: "invitee", Email: "invitee@example.com", Role: model.UserRoleUser, Status: model.UserStatusActive}
	l.stranger = &model.User{ID: "stranger", Username: "stranger", Role: model.UserRoleUser, Status: model.UserStatusActive}
	for _, u := range []*model.User{l.invitee, l.stranger} {
		if err := f.db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	l.setNow(t, l.now)
	return l
}

func (l *l2Fixture) setNow(t *testing.T, at time.Time) {
	t.Helper()
	previous := promotionL2Now
	promotionL2Now = func() time.Time { return at }
	t.Cleanup(func() { promotionL2Now = previous })
}

func (l *l2Fixture) inviteAndAccept(t *testing.T, rate, capBPS int64) *model.PromotionPartner {
	t.Helper()
	inv, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "invitee", RateBasisPoints: rate, CapBasisPoints: capBPS})
	if err != nil {
		t.Fatal(err)
	}
	p, err := l.s.AcceptPromotionInvitation(l.invitee, inv.ID)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (l *l2Fixture) rates(t *testing.T, partner string) []model.PromotionRate {
	t.Helper()
	var rows []model.PromotionRate
	if err := l.db.Where("partner_id = ?", partner).Order("starts_at").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

func (l *l2Fixture) audits(t *testing.T, action string) int64 {
	t.Helper()
	var n int64
	if err := l.db.Model(&model.PromotionAudit{}).Where("action = ?", action).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func expectErr(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || err.Error() != want {
		t.Fatalf("error = %v, want %q", err, want)
	}
}

func TestPromotionL2InviteDoesNotRevealAccounts(t *testing.T) {
	l := newL2Fixture(t)
	const hidden = "该账号暂时无法接受邀请"
	disabled := &model.User{ID: "disabled", Username: "disabled", Role: model.UserRoleUser, Status: model.UserStatusDisabled}
	admin2 := &model.User{ID: "admin2", Username: "admin2", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	for _, u := range []*model.User{disabled, admin2} {
		if err := l.db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Unknown account, the L1 itself, a bound customer, an existing partner
	// (the admin is not a partner, so make "stranger" one), disabled and
	// admin accounts: all answer with the same message.
	if err := l.s.ConfigurePromotionPartner(l.admin, PromotionPartnerRequest{UserID: "stranger", Enabled: false, RateBasisPoints: 100, Version: 0}); err != nil {
		t.Fatal(err)
	}
	for _, account := range []string{"nobody-here", "partner", "customer", "stranger", "disabled", "admin2"} {
		_, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: account, RateBasisPoints: 300, CapBasisPoints: 2000})
		expectErr(t, err, hidden)
	}
	if n := l.audits(t, "l2.invite"); n != 0 {
		t.Fatalf("failed invites wrote %d audits", n)
	}
	// Email lookup works the same as username, and a second pending invite for
	// the same user gets the same hidden answer.
	if _, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "INVITEE@example.com", RateBasisPoints: 300, CapBasisPoints: 2000}); err != nil {
		t.Fatal(err)
	}
	_, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "invitee", RateBasisPoints: 300, CapBasisPoints: 2000})
	expectErr(t, err, hidden)
	var pending int64
	l.db.Model(&model.PromotionInvitation{}).Where("invitee_user_id = ? AND status = ?", "invitee", model.PromotionInvitationPending).Count(&pending)
	if pending != 1 {
		t.Fatalf("pending invitations = %d, want 1", pending)
	}
}

func TestPromotionL2InviteRequiresLevel1AndLimits(t *testing.T) {
	l := newL2Fixture(t)
	// Over-limit parameters are rejected before any account lookup.
	_, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "nobody-here", RateBasisPoints: 501, CapBasisPoints: 2000})
	expectErr(t, err, "二级推广比例不能高于一级推广人自己的比例")
	_, err = l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "invitee", RateBasisPoints: 300, CapBasisPoints: 4001})
	expectErr(t, err, "二级封顶比例不能高于全局毛利封顶比例")
	// Non-partners cannot invite.
	_, err = l.s.InvitePromotionLevel2(l.stranger, PromotionL2InviteRequest{Account: "invitee", RateBasisPoints: 100, CapBasisPoints: 100})
	expectErr(t, err, "仅一级推广人可以管理二级推广人")
	// An L2 cannot invite further down.
	l.inviteAndAccept(t, 300, 2000)
	_, err = l.s.InvitePromotionLevel2(l.invitee, PromotionL2InviteRequest{Account: "stranger", RateBasisPoints: 100, CapBasisPoints: 100})
	expectErr(t, err, "仅一级推广人可以管理二级推广人")
}

func TestPromotionL2AcceptCreatesPartnerAndRate(t *testing.T) {
	l := newL2Fixture(t)
	p := l.inviteAndAccept(t, 300, 2000)
	var stored model.PromotionPartner
	if err := l.db.First(&stored, "user_id = ?", "invitee").Error; err != nil {
		t.Fatal(err)
	}
	if !stored.Enabled || stored.Level != 2 || stored.ParentPartnerID == nil || *stored.ParentPartnerID != "partner" || stored.RateBasisPoints != 300 || p.UserID != "invitee" {
		t.Fatalf("L2 partner %+v", stored)
	}
	rates := l.rates(t, "invitee")
	if len(rates) != 1 || rates[0].RateBasisPoints != 300 || rates[0].CapBasisPoints == nil || *rates[0].CapBasisPoints != 2000 || rates[0].EndsAt != nil || !rates[0].StartsAt.Equal(l.now) {
		t.Fatalf("first L2 rate %+v", rates)
	}
	var inv model.PromotionInvitation
	if err := l.db.First(&inv, "invitee_user_id = ?", "invitee").Error; err != nil || inv.Status != model.PromotionInvitationAccepted || inv.RespondedAt == nil {
		t.Fatalf("invitation %+v %v", inv, err)
	}
	if l.audits(t, "l2.invite") != 1 || l.audits(t, "l2.invite.accept") != 1 {
		t.Fatal("missing invite audits")
	}
	// The new L2 is a partner, so it cannot be bound as a customer.
	if err := l.s.BindPromotionCustomer(l.admin, PromotionBindingRequest{PartnerID: "partner", UserID: "invitee", CustomerLabel: "x"}); err == nil {
		t.Fatal("L2 bound as customer")
	}
}

func TestPromotionL2AcceptRechecksConditions(t *testing.T) {
	t.Run("parent rate lowered", func(t *testing.T) {
		l := newL2Fixture(t)
		inv, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "invitee", RateBasisPoints: 400, CapBasisPoints: 2000})
		if err != nil {
			t.Fatal(err)
		}
		l.configure(t, true, 300, 1)
		_, err = l.s.AcceptPromotionInvitation(l.invitee, inv.ID)
		expectErr(t, err, "二级推广比例不能高于一级推广人自己的比例")
	})
	t.Run("global cap lowered", func(t *testing.T) {
		l := newL2Fixture(t)
		inv, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "invitee", RateBasisPoints: 300, CapBasisPoints: 3500})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := l.s.repo.SavePromotionCapPolicy("admin", true, 3000, 1, time.Now()); err != nil {
			t.Fatal(err)
		}
		_, err = l.s.AcceptPromotionInvitation(l.invitee, inv.ID)
		expectErr(t, err, "二级封顶比例不能高于全局毛利封顶比例")
	})
	t.Run("parent disabled", func(t *testing.T) {
		l := newL2Fixture(t)
		inv, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "invitee", RateBasisPoints: 300, CapBasisPoints: 2000})
		if err != nil {
			t.Fatal(err)
		}
		l.configure(t, false, 500, 1)
		// Disabling an L1 now revokes its pending invitations in the same
		// transaction, so the invitee sees the invitation as gone.
		_, err = l.s.AcceptPromotionInvitation(l.invitee, inv.ID)
		expectErr(t, err, "邀请不存在或已处理")
		var stored model.PromotionInvitation
		if err := l.db.First(&stored, "id = ?", inv.ID).Error; err != nil || stored.Status != model.PromotionInvitationRevoked || stored.RevokedAt == nil {
			t.Fatalf("invitation after disabling the L1: %+v %v", stored, err)
		}
		var count int64
		l.db.Model(&model.PromotionPartner{}).Where("user_id = ?", "invitee").Count(&count)
		if count != 0 {
			t.Fatal("L2 created under a disabled L1")
		}
	})
	t.Run("invitee bound meanwhile", func(t *testing.T) {
		l := newL2Fixture(t)
		inv, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "invitee", RateBasisPoints: 300, CapBasisPoints: 2000})
		if err != nil {
			t.Fatal(err)
		}
		if err := l.s.BindPromotionCustomer(l.admin, PromotionBindingRequest{PartnerID: "partner", UserID: "invitee", CustomerLabel: "Co"}); err != nil {
			t.Fatal(err)
		}
		_, err = l.s.AcceptPromotionInvitation(l.invitee, inv.ID)
		expectErr(t, err, "当前账号已是推广人或客户，无法成为二级推广人")
	})
}

func TestPromotionL2InvitationRevokeRejectAndScope(t *testing.T) {
	l := newL2Fixture(t)
	inv, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "invitee", RateBasisPoints: 300, CapBasisPoints: 2000})
	if err != nil {
		t.Fatal(err)
	}
	const gone = "邀请不存在或已处理"
	// Only the invitee can accept or reject; only the inviter can revoke.
	_, err = l.s.AcceptPromotionInvitation(l.stranger, inv.ID)
	expectErr(t, err, gone)
	expectErr(t, l.s.RejectPromotionInvitation(l.partner, inv.ID), gone)
	if err := l.s.RevokePromotionInvitation(l.invitee, inv.ID); err == nil {
		t.Fatal("invitee revoked")
	}
	if mine, err := l.s.PromotionMyInvitations(l.invitee); err != nil || len(mine) != 1 {
		t.Fatalf("invitee list %+v %v", mine, err)
	}
	if theirs, err := l.s.PromotionMyInvitations(l.stranger); err != nil || len(theirs) != 0 {
		t.Fatalf("stranger sees invitation %+v %v", theirs, err)
	}
	if err := l.s.RevokePromotionInvitation(l.partner, inv.ID); err != nil {
		t.Fatal(err)
	}
	_, err = l.s.AcceptPromotionInvitation(l.invitee, inv.ID)
	expectErr(t, err, gone)
	// After a revoke a fresh invitation is allowed, and the invitee can reject it.
	inv2, err := l.s.InvitePromotionLevel2(l.partner, PromotionL2InviteRequest{Account: "invitee", RateBasisPoints: 300, CapBasisPoints: 2000})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.s.RejectPromotionInvitation(l.invitee, inv2.ID); err != nil {
		t.Fatal(err)
	}
	expectErr(t, l.s.RevokePromotionInvitation(l.partner, inv2.ID), gone)
	var statuses []string
	l.db.Model(&model.PromotionInvitation{}).Order("created_at").Pluck("status", &statuses)
	if len(statuses) != 2 || statuses[0] != model.PromotionInvitationRevoked || statuses[1] != model.PromotionInvitationRejected {
		t.Fatalf("statuses %v", statuses)
	}
	if l.audits(t, "l2.invite.revoke") != 1 || l.audits(t, "l2.invite.reject") != 1 {
		t.Fatal("missing revoke/reject audits")
	}
}

func TestPromotionL2NextDayStart(t *testing.T) {
	cases := []struct{ at, want time.Time }{
		{time.Date(2026, 11, 3, 23, 59, 59, 0, promotionTestZone), time.Date(2026, 11, 4, 0, 0, 0, 0, promotionTestZone)},
		{time.Date(2026, 11, 4, 0, 1, 0, 0, promotionTestZone), time.Date(2026, 11, 5, 0, 0, 0, 0, promotionTestZone)},
		{time.Date(2026, 11, 4, 0, 0, 0, 0, promotionTestZone), time.Date(2026, 11, 5, 0, 0, 0, 0, promotionTestZone)},
		// 16:30 UTC is already 00:30 next day in Beijing.
		{time.Date(2026, 11, 3, 16, 30, 0, 0, time.UTC), time.Date(2026, 11, 5, 0, 0, 0, 0, promotionTestZone)},
		{time.Date(2026, 12, 31, 23, 59, 0, 0, promotionTestZone), time.Date(2027, 1, 1, 0, 0, 0, 0, promotionTestZone)},
	}
	for _, c := range cases {
		if got := promotionNextDayStartForTest(c.at); !got.Equal(c.want) {
			t.Fatalf("next day start of %s = %s, want %s", c.at, got, c.want)
		}
	}
}

func TestPromotionL2RateChangeApprovalTakesEffectNextBeijingMidnight(t *testing.T) {
	for _, c := range []struct {
		name       string
		reviewedAt time.Time
		effective  time.Time
	}{
		{"23:59", time.Date(2026, 11, 3, 23, 59, 0, 0, promotionTestZone), time.Date(2026, 11, 4, 0, 0, 0, 0, promotionTestZone)},
		{"00:01", time.Date(2026, 11, 4, 0, 1, 0, 0, promotionTestZone), time.Date(2026, 11, 5, 0, 0, 0, 0, promotionTestZone)},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newL2Fixture(t)
			l.inviteAndAccept(t, 300, 2000)
			l.setNow(t, c.reviewedAt.Add(-time.Hour))
			req, err := l.s.SubmitPromotionRateChange(l.partner, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 200, CapBasisPoints: 1000})
			if err != nil {
				t.Fatal(err)
			}
			// Submitting changes nothing yet.
			if rates := l.rates(t, "invitee"); len(rates) != 1 || rates[0].RateBasisPoints != 300 {
				t.Fatalf("rate changed before approval %+v", rates)
			}
			l.setNow(t, c.reviewedAt)
			done, err := l.s.ReviewPromotionRateChange(l.admin, req.ID, PromotionL2ReviewRequest{Approve: true, Note: "ok"})
			if err != nil {
				t.Fatal(err)
			}
			if done.Status != model.PromotionRateChangeApproved || done.EffectiveAt == nil || !done.EffectiveAt.Equal(c.effective) || done.ReviewerID != "admin" {
				t.Fatalf("approved request %+v", done)
			}
			rates := l.rates(t, "invitee")
			if len(rates) != 2 {
				t.Fatalf("rates %+v", rates)
			}
			old, next := rates[0], rates[1]
			if old.RateBasisPoints != 300 || old.EndsAt == nil || !old.EndsAt.Equal(c.effective) {
				t.Fatalf("old interval %+v", old)
			}
			if next.RateBasisPoints != 200 || next.CapBasisPoints == nil || *next.CapBasisPoints != 1000 || !next.StartsAt.Equal(c.effective) || next.EndsAt != nil {
				t.Fatalf("new interval %+v", next)
			}
			// Half-open, no overlap: one instant before midnight belongs to the old
			// rate, midnight itself to the new one.
			for at, want := range map[time.Time]int64{c.effective.Add(-time.Nanosecond): 300, c.effective: 200} {
				var matched []int64
				for _, r := range rates {
					if !at.Before(r.StartsAt) && (r.EndsAt == nil || at.Before(*r.EndsAt)) {
						matched = append(matched, r.RateBasisPoints)
					}
				}
				if len(matched) != 1 || matched[0] != want {
					t.Fatalf("at %s matched %v, want [%d]", at, matched, want)
				}
			}
		})
	}
}

func TestPromotionL2RateChangeOnePendingWithdrawRejectAndLimits(t *testing.T) {
	l := newL2Fixture(t)
	l.inviteAndAccept(t, 300, 2000)
	_, err := l.s.SubmitPromotionRateChange(l.partner, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 600, CapBasisPoints: 2000})
	expectErr(t, err, "二级推广比例不能高于一级推广人自己的比例")
	_, err = l.s.SubmitPromotionRateChange(l.partner, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 300, CapBasisPoints: 2000})
	expectErr(t, err, "参数没有变化")
	first, err := l.s.SubmitPromotionRateChange(l.partner, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 400, CapBasisPoints: 2000})
	if err != nil {
		t.Fatal(err)
	}
	_, err = l.s.SubmitPromotionRateChange(l.partner, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 100, CapBasisPoints: 2000})
	expectErr(t, err, "该二级推广人已有待审批的参数申请")
	if err := l.s.WithdrawPromotionRateChange(l.partner, first.ID); err != nil {
		t.Fatal(err)
	}
	second, err := l.s.SubmitPromotionRateChange(l.partner, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 100, CapBasisPoints: 500})
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := l.s.ReviewPromotionRateChange(l.admin, second.ID, PromotionL2ReviewRequest{Approve: false, Note: "no"})
	if err != nil || rejected.Status != model.PromotionRateChangeRejected || rejected.EffectiveAt != nil {
		t.Fatalf("rejected %+v %v", rejected, err)
	}
	if rates := l.rates(t, "invitee"); len(rates) != 1 || rates[0].RateBasisPoints != 300 || rates[0].EndsAt != nil {
		t.Fatalf("rate changed after reject/withdraw %+v", rates)
	}
	// A closed request cannot be reviewed or withdrawn again.
	_, err = l.s.ReviewPromotionRateChange(l.admin, second.ID, PromotionL2ReviewRequest{Approve: true})
	expectErr(t, err, "参数申请不存在或已处理")
	expectErr(t, l.s.WithdrawPromotionRateChange(l.partner, first.ID), "参数申请不存在或已处理")
	// Approval re-checks limits: the parent lowered its rate after submission.
	third, err := l.s.SubmitPromotionRateChange(l.partner, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 450, CapBasisPoints: 2000})
	if err != nil {
		t.Fatal(err)
	}
	l.configure(t, true, 400, 1)
	_, err = l.s.ReviewPromotionRateChange(l.admin, third.ID, PromotionL2ReviewRequest{Approve: true})
	expectErr(t, err, "二级推广比例不能高于一级推广人自己的比例")
	for action, want := range map[string]int64{"l2.rate.submit": 3, "l2.rate.withdraw": 1, "l2.rate.reject": 1} {
		if got := l.audits(t, action); got != want {
			t.Fatalf("%s audits = %d, want %d", action, got, want)
		}
	}
}

func TestPromotionL2PermissionScope(t *testing.T) {
	l := newL2Fixture(t)
	l.inviteAndAccept(t, 300, 2000)
	// A second L1 cannot touch the first L1's L2.
	other := &model.User{ID: "other-l1", Username: "other-l1", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := l.db.Create(other).Error; err != nil {
		t.Fatal(err)
	}
	if err := l.s.ConfigurePromotionPartner(l.admin, PromotionPartnerRequest{UserID: "other-l1", Enabled: true, RateBasisPoints: 900, Version: 0}); err != nil {
		t.Fatal(err)
	}
	_, err := l.s.SubmitPromotionRateChange(other, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 100, CapBasisPoints: 100})
	expectErr(t, err, "该二级推广人不在你的名下")
	req, err := l.s.SubmitPromotionRateChange(l.partner, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 200, CapBasisPoints: 1000})
	if err != nil {
		t.Fatal(err)
	}
	expectErr(t, l.s.WithdrawPromotionRateChange(other, req.ID), "参数申请不存在或已处理")
	// The L2 itself cannot submit or review; partners cannot review or disable.
	ratesBefore := l.rates(t, "invitee")
	_, err = l.s.SubmitPromotionRateChange(l.invitee, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 100, CapBasisPoints: 100})
	expectStatus(t, err, 403, "仅一级推广人可以管理二级推广人")
	for _, actor := range []*model.User{l.partner, l.invitee, other} {
		_, err := l.s.ReviewPromotionRateChange(actor, req.ID, PromotionL2ReviewRequest{Approve: true})
		expectStatus(t, err, 403, "需要管理员权限")
		expectStatus(t, l.s.DisablePromotionLevel2(actor, "invitee"), 403, "需要管理员权限")
		_, err = l.s.AdminPromotionRateChanges(actor, "")
		expectStatus(t, err, 403, "需要管理员权限")
	}
	// The generic admin partner setting cannot bypass the L2 limits.
	err = l.s.ConfigurePromotionPartner(l.admin, PromotionPartnerRequest{UserID: "invitee", Enabled: true, RateBasisPoints: 9000, Version: 1})
	expectStatus(t, err, 400, "二级推广人的参数需通过二级参数申请调整")
	var stored model.PromotionPartner
	if err := l.db.First(&stored, "user_id = ?", "invitee").Error; err != nil || !stored.Enabled || stored.RateBasisPoints != 300 || stored.Version != 1 {
		t.Fatalf("L2 partner changed by rejected calls %+v %v", stored, err)
	}
	ratesAfter := l.rates(t, "invitee")
	if len(ratesAfter) != len(ratesBefore) {
		t.Fatalf("rates changed by rejected calls: %+v -> %+v", ratesBefore, ratesAfter)
	}
	for i := range ratesAfter {
		b, a := ratesBefore[i], ratesAfter[i]
		if a.ID != b.ID || a.RateBasisPoints != b.RateBasisPoints || *a.CapBasisPoints != *b.CapBasisPoints || !a.StartsAt.Equal(b.StartsAt) || (a.EndsAt == nil) != (b.EndsAt == nil) {
			t.Fatalf("rate %d changed by rejected calls: %+v -> %+v", i, b, a)
		}
	}
	if pending, err := l.s.AdminPromotionRateChanges(l.admin, model.PromotionRateChangePending); err != nil || len(pending) != 1 {
		t.Fatalf("admin pending list %+v %v", pending, err)
	}
}

func TestPromotionL2DisableClosesRates(t *testing.T) {
	l := newL2Fixture(t)
	l.inviteAndAccept(t, 300, 2000)
	// An approved change waiting for midnight must never take effect after disabling.
	req, err := l.s.SubmitPromotionRateChange(l.partner, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 200, CapBasisPoints: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.s.ReviewPromotionRateChange(l.admin, req.ID, PromotionL2ReviewRequest{Approve: true}); err != nil {
		t.Fatal(err)
	}
	disableAt := l.now.Add(2 * time.Hour)
	l.setNow(t, disableAt)
	if err := l.s.DisablePromotionLevel2(l.admin, "invitee"); err != nil {
		t.Fatal(err)
	}
	var stored model.PromotionPartner
	if err := l.db.First(&stored, "user_id = ?", "invitee").Error; err != nil || stored.Enabled || stored.Version != 2 {
		t.Fatalf("disabled L2 %+v %v", stored, err)
	}
	for _, r := range l.rates(t, "invitee") {
		if r.EndsAt == nil {
			t.Fatalf("open rate after disable %+v", r)
		}
		if r.StartsAt.Before(disableAt) && !r.EndsAt.Equal(disableAt) {
			t.Fatalf("running rate not closed at disable time %+v", r)
		}
		if r.StartsAt.After(disableAt) && !r.EndsAt.Equal(r.StartsAt) {
			t.Fatalf("scheduled rate can still take effect %+v", r)
		}
	}
	if l.audits(t, "l2.disable") != 1 {
		t.Fatal("missing disable audit")
	}
	// Disabled L2: no new rate changes; disabling again is a no-op; an L1
	// cannot be disabled through the L2 entry.
	_, err = l.s.SubmitPromotionRateChange(l.partner, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 100, CapBasisPoints: 100})
	expectErr(t, err, "该二级推广人已停用，不能调整参数")
	if err := l.s.DisablePromotionLevel2(l.admin, "invitee"); err != nil {
		t.Fatal(err)
	}
	expectErr(t, l.s.DisablePromotionLevel2(l.admin, "partner"), "该用户不是二级推广人")
}

func promotionNextDayStartForTest(at time.Time) time.Time {
	return repository.PromotionNextDayStart(at)
}

// expectStatus asserts the HTTP status carried by the app error and its message.
func expectStatus(t *testing.T, err error, status int, message string) {
	t.Helper()
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Status != status || appErr.Message != message {
		t.Fatalf("error = %#v, want status %d %q", err, status, message)
	}
}

// Two approvals on the same Beijing day target the same midnight: the second
// replaces the scheduled interval in place, and the first request is marked
// superseded instead of still reading "approved, effective at midnight".
func TestPromotionL2SecondApprovalSameDaySupersedesFirst(t *testing.T) {
	l := newL2Fixture(t)
	l.inviteAndAccept(t, 300, 2000)
	midnight := time.Date(2026, 11, 4, 0, 0, 0, 0, promotionTestZone)
	l.setNow(t, time.Date(2026, 11, 3, 22, 0, 0, 0, promotionTestZone))
	first, err := l.s.SubmitPromotionRateChange(l.partner, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 200, CapBasisPoints: 1000})
	if err != nil {
		t.Fatal(err)
	}
	l.setNow(t, time.Date(2026, 11, 3, 23, 0, 0, 0, promotionTestZone))
	if _, err := l.s.ReviewPromotionRateChange(l.admin, first.ID, PromotionL2ReviewRequest{Approve: true}); err != nil {
		t.Fatal(err)
	}
	second, err := l.s.SubmitPromotionRateChange(l.partner, PromotionL2RateRequest{L2PartnerID: "invitee", RateBasisPoints: 150, CapBasisPoints: 800})
	if err != nil {
		t.Fatal(err)
	}
	l.setNow(t, time.Date(2026, 11, 3, 23, 30, 0, 0, promotionTestZone))
	done, err := l.s.ReviewPromotionRateChange(l.admin, second.ID, PromotionL2ReviewRequest{Approve: true})
	if err != nil || done.Status != model.PromotionRateChangeApproved || !done.EffectiveAt.Equal(midnight) {
		t.Fatalf("second approval %+v %v", done, err)
	}
	rates := l.rates(t, "invitee")
	if len(rates) != 2 {
		t.Fatalf("rates %+v, want exactly two intervals", rates)
	}
	if old := rates[0]; old.RateBasisPoints != 300 || old.EndsAt == nil || !old.EndsAt.Equal(midnight) {
		t.Fatalf("old interval %+v", old)
	}
	if next := rates[1]; next.RateBasisPoints != 150 || next.CapBasisPoints == nil || *next.CapBasisPoints != 800 || !next.StartsAt.Equal(midnight) || next.EndsAt != nil {
		t.Fatalf("new interval %+v, want the second approval's parameters", next)
	}
	for at, want := range map[time.Time]int64{midnight.Add(-time.Nanosecond): 300, midnight: 150, midnight.Add(time.Nanosecond): 150} {
		var matched []int64
		for _, r := range rates {
			if !at.Before(r.StartsAt) && (r.EndsAt == nil || at.Before(*r.EndsAt)) {
				matched = append(matched, r.RateBasisPoints)
			}
		}
		if len(matched) != 1 || matched[0] != want {
			t.Fatalf("at %s matched %v, want [%d]", at, matched, want)
		}
	}
	var stored model.PromotionRateChangeRequest
	if err := l.db.First(&stored, "id = ?", first.ID).Error; err != nil || stored.Status != model.PromotionRateChangeSuperseded {
		t.Fatalf("first request %+v %v, want status superseded", stored, err)
	}
	if superseded, err := l.s.AdminPromotionRateChanges(l.admin, model.PromotionRateChangeApproved); err != nil || len(superseded) != 1 || superseded[0].ID != second.ID {
		t.Fatalf("approved list %+v %v, want only the second request", superseded, err)
	}
}

// An unknown L2 ID and another L1's L2 give the same answer; no row is locked
// or written for either.
func TestPromotionL2RateChangeChecksOwnershipBeforeLocking(t *testing.T) {
	l := newL2Fixture(t)
	l.inviteAndAccept(t, 300, 2000)
	other := &model.User{ID: "other-l1", Username: "other-l1", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := l.db.Create(other).Error; err != nil {
		t.Fatal(err)
	}
	if err := l.s.ConfigurePromotionPartner(l.admin, PromotionPartnerRequest{UserID: "other-l1", Enabled: true, RateBasisPoints: 900, Version: 0}); err != nil {
		t.Fatal(err)
	}
	var before model.User
	if err := l.db.First(&before, "id = ?", "invitee").Error; err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"no-such-user", "invitee", "stranger"} {
		_, err := l.s.SubmitPromotionRateChange(other, PromotionL2RateRequest{L2PartnerID: target, RateBasisPoints: 100, CapBasisPoints: 100})
		expectStatus(t, err, 400, "该二级推广人不在你的名下")
	}
	var after model.User
	if err := l.db.First(&after, "id = ?", "invitee").Error; err != nil || !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("foreign L2 user row touched: %v -> %v %v", before.UpdatedAt, after.UpdatedAt, err)
	}
	var requests int64
	l.db.Model(&model.PromotionRateChangeRequest{}).Count(&requests)
	if requests != 0 {
		t.Fatalf("rejected submissions wrote %d requests", requests)
	}
}

func TestPromotionL2LockConflictIsRetryable(t *testing.T) {
	for _, code := range []string{"40P01", "40001"} {
		err := promotionL2Error(fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: code, Message: "deadlock"}))
		expectStatus(t, err, 409, "操作冲突，请重试")
	}
	if err := promotionL2Error(&pgconn.PgError{Code: "23505"}); errors.Is(err, nil) {
		t.Fatal("unexpected nil")
	} else if _, ok := err.(*pgconn.PgError); !ok {
		t.Fatalf("non-lock pg error should pass through, got %#v", err)
	}
}
