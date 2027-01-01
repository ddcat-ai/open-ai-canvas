package app

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type PromotionL2InviteRequest struct {
	Account         string `json:"account"`
	RateBasisPoints int64  `json:"rateBasisPoints"`
	CapBasisPoints  int64  `json:"capBasisPoints"`
}

type PromotionL2RateRequest struct {
	L2PartnerID     string `json:"l2PartnerId"`
	RateBasisPoints int64  `json:"rateBasisPoints"`
	CapBasisPoints  int64  `json:"capBasisPoints"`
}

type PromotionL2ReviewRequest struct {
	Approve bool   `json:"approve"`
	Note    string `json:"note"`
}

// promotionL2Now is replaceable in tests so midnight scheduling is exact.
var promotionL2Now = time.Now

// isPromotionLockConflict recognizes PostgreSQL deadlock_detected (40P01) and
// serialization_failure (40001). The transaction was rolled back, so retrying
// is safe. SQLite serializes writers and never returns these codes.
func isPromotionLockConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "40P01" || pgErr.Code == "40001")
}

// promotionL2Error maps repository errors to the existing promotion style.
func promotionL2Error(err error) error {
	if err == nil {
		return nil
	}
	if isPromotionLockConflict(err) {
		return kernel.NewAppError(kernel.CodeConflict, "操作冲突，请重试")
	}
	for _, known := range []error{repository.ErrPromotionInvitee, repository.ErrPromotionInvitation, repository.ErrPromotionRateChange, repository.ErrPromotionBinding, repository.ErrPromotionConflict} {
		if errors.Is(err, known) {
			return BadAuthRequest(known.Error())
		}
	}
	var rule *repository.PromotionRuleError
	if errors.As(err, &rule) {
		return BadAuthRequest(rule.Message)
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return BadAuthRequest("用户不存在或推广资格未开启")
	}
	return err
}

func requireActiveUser(actor *model.User) error {
	if actor == nil {
		return Unauthorized("请先登录")
	}
	if actor.Status != model.UserStatusActive {
		return Forbidden("账号不可用")
	}
	return nil
}

// requirePromotionLevel1 lets only an enabled level 1 partner manage L2s.
func (s *Service) requirePromotionLevel1(actor *model.User) error {
	if err := requireActiveUser(actor); err != nil {
		return err
	}
	partner, err := s.repo.PromotionPartner(actor.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Forbidden("仅一级推广人可以管理二级推广人")
	}
	if err != nil {
		return err
	}
	if !partner.Enabled || partner.Level != 1 || partner.ParentPartnerID != nil {
		return Forbidden("仅一级推广人可以管理二级推广人")
	}
	return nil
}

func validL2Params(rate, capBPS int64) error {
	if rate < 0 || rate > 10000 || capBPS < 0 || capBPS > 10000 {
		return BadAuthRequest("二级推广比例和封顶比例应在0%到100%之间")
	}
	return nil
}

// InvitePromotionLevel2: L1 only. Unknown, ineligible and already-invited
// accounts all return the same error, so the response never reveals whether
// an account exists.
func (s *Service) InvitePromotionLevel2(actor *model.User, req PromotionL2InviteRequest) (*model.PromotionInvitation, error) {
	if err := s.requirePromotionLevel1(actor); err != nil {
		return nil, err
	}
	if err := validL2Params(req.RateBasisPoints, req.CapBasisPoints); err != nil {
		return nil, err
	}
	account := strings.TrimSpace(req.Account)
	if account == "" || utf8.RuneCountInString(account) > 120 {
		return nil, BadAuthRequest("请输入对方的用户名或邮箱")
	}
	invitation, err := s.repo.InvitePromotionLevel2(actor.ID, account, req.RateBasisPoints, req.CapBasisPoints, promotionL2Now())
	return invitation, promotionL2Error(err)
}

// RevokePromotionInvitation: the inviting L1 only.
func (s *Service) RevokePromotionInvitation(actor *model.User, invitationID string) error {
	if err := s.requirePromotionLevel1(actor); err != nil {
		return err
	}
	return promotionL2Error(s.repo.RevokePromotionInvitation(actor.ID, strings.TrimSpace(invitationID), promotionL2Now()))
}

// AcceptPromotionInvitation: the invitee only.
func (s *Service) AcceptPromotionInvitation(actor *model.User, invitationID string) (*model.PromotionPartner, error) {
	if err := requireActiveUser(actor); err != nil {
		return nil, err
	}
	partner, err := s.repo.AcceptPromotionInvitation(actor.ID, strings.TrimSpace(invitationID), promotionL2Now())
	return partner, promotionL2Error(err)
}

// RejectPromotionInvitation: the invitee only.
func (s *Service) RejectPromotionInvitation(actor *model.User, invitationID string) error {
	if err := requireActiveUser(actor); err != nil {
		return err
	}
	return promotionL2Error(s.repo.RejectPromotionInvitation(actor.ID, strings.TrimSpace(invitationID), promotionL2Now()))
}

// PromotionMyInvitations: the invitee's own pending invitations.
func (s *Service) PromotionMyInvitations(actor *model.User) ([]model.PromotionInvitation, error) {
	if err := requireActiveUser(actor); err != nil {
		return nil, err
	}
	return s.repo.PromotionInvitationsForInvitee(actor.ID)
}

// PromotionSentInvitations: invitations the calling L1 has sent.
func (s *Service) PromotionSentInvitations(actor *model.User) ([]model.PromotionInvitation, error) {
	if err := s.requirePromotionLevel1(actor); err != nil {
		return nil, err
	}
	return s.repo.PromotionInvitationsByInviter(actor.ID)
}

// SubmitPromotionRateChange: L1 only, for its own L2. Takes effect only after
// admin approval, at the next Beijing midnight.
func (s *Service) SubmitPromotionRateChange(actor *model.User, req PromotionL2RateRequest) (*model.PromotionRateChangeRequest, error) {
	if err := s.requirePromotionLevel1(actor); err != nil {
		return nil, err
	}
	if err := validL2Params(req.RateBasisPoints, req.CapBasisPoints); err != nil {
		return nil, err
	}
	l2 := strings.TrimSpace(req.L2PartnerID)
	if l2 == "" {
		return nil, BadAuthRequest("请选择二级推广人")
	}
	request, err := s.repo.SubmitPromotionRateChange(actor.ID, l2, req.RateBasisPoints, req.CapBasisPoints, promotionL2Now())
	return request, promotionL2Error(err)
}

// WithdrawPromotionRateChange: the submitting L1 only.
func (s *Service) WithdrawPromotionRateChange(actor *model.User, requestID string) error {
	if err := s.requirePromotionLevel1(actor); err != nil {
		return err
	}
	return promotionL2Error(s.repo.WithdrawPromotionRateChange(actor.ID, strings.TrimSpace(requestID), promotionL2Now()))
}

// ReviewPromotionRateChange: admin only.
func (s *Service) ReviewPromotionRateChange(actor *model.User, requestID string, req PromotionL2ReviewRequest) (*model.PromotionRateChangeRequest, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	note := strings.TrimSpace(req.Note)
	if utf8.RuneCountInString(note) > 400 {
		return nil, BadAuthRequest("审批备注不超过400字")
	}
	request, err := s.repo.ReviewPromotionRateChange(actor.ID, strings.TrimSpace(requestID), req.Approve, note, promotionL2Now())
	return request, promotionL2Error(err)
}

// AdminPromotionRateChanges: admin only.
func (s *Service) AdminPromotionRateChanges(actor *model.User, status string) ([]model.PromotionRateChangeRequest, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	return s.repo.PromotionRateChangeRequests(strings.TrimSpace(status))
}

// DisablePromotionLevel2: admin only.
func (s *Service) DisablePromotionLevel2(actor *model.User, l2ID string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	return promotionL2Error(s.repo.DisablePromotionLevel2(actor.ID, strings.TrimSpace(l2ID), promotionL2Now()))
}
