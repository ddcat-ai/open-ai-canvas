package repository

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

const (
	promotionLevel1 = 1
	promotionLevel2 = 2
)

// ErrPromotionInvitee is the single answer for every invitee-side failure:
// unknown account, ineligible account and an existing pending invitation all
// look the same, so an L1 cannot use invitations to enumerate platform users.
var ErrPromotionInvitee = errors.New("该账号暂时无法接受邀请")

// ErrPromotionInvitation covers invitations that do not exist, are no longer
// pending, or belong to someone else. Callers never learn which.
var ErrPromotionInvitation = errors.New("邀请不存在或已处理")

// ErrPromotionRateChange covers rate change requests that do not exist, are no
// longer pending, or belong to another L1.
var ErrPromotionRateChange = errors.New("参数申请不存在或已处理")

// lockPromotionUser takes the same user-row write lock as BindPromotionCustomer.
func lockPromotionUser(tx *gorm.DB, id string) error {
	result := tx.Model(&model.User{}).Where("id = ?", id).UpdateColumn("id", id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// lockPromotionUsers locks user rows in ascending ID order. Every promotion
// path that holds two user rows (binding, invitations, L2 rate changes,
// disabling) uses this order, so no two transactions wait on each other in a
// cycle. "Upper before lower" applies to partner and rate rows, not user rows.
func lockPromotionUsers(tx *gorm.DB, ids ...string) error {
	ordered := append([]string(nil), ids...)
	sort.Strings(ordered)
	for i, id := range ordered {
		if i > 0 && id == ordered[i-1] {
			continue
		}
		if err := lockPromotionUser(tx, id); err != nil {
			return err
		}
	}
	return nil
}

// lockPromotionPair locks an L1 and an L2 user row in the shared ID order.
func lockPromotionPair(tx *gorm.DB, parentID, childID string) error {
	return lockPromotionUsers(tx, parentID, childID)
}

// activeLevel1 returns an enabled level 1 partner, or a rule error.
func activeLevel1(tx *gorm.DB, partnerID string) (*model.PromotionPartner, error) {
	var partner model.PromotionPartner
	err := tx.First(&partner, "user_id = ?", partnerID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, promotionRule("仅已开通的一级推广人可以管理二级推广人")
	}
	if err != nil {
		return nil, err
	}
	if !partner.Enabled || partner.Level != promotionLevel1 || partner.ParentPartnerID != nil {
		return nil, promotionRule("仅已开通的一级推广人可以管理二级推广人")
	}
	return &partner, nil
}

// promotionGlobalCapBasisPoints is c1: L1 partners have no personal cap, so the
// global margin cap ceiling is the upper bound for every L2 cap.
// Unlike PromotionCapPolicy(), there is no 5000 default: without a configured
// rule an L2 cap has nothing to be bounded by, so L2 parameters are refused.
func promotionGlobalCapBasisPoints(tx *gorm.DB) (int64, error) {
	var policy model.PromotionCapPolicy
	err := tx.Order("version DESC").First(&policy).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, promotionRule("请先配置毛利封顶规则")
	}
	if err != nil {
		return 0, err
	}
	return policy.ProfitBasisPoints, nil
}

// validateLevel2Params enforces p2 <= p1 and c2 <= global cap.
func validateLevel2Params(tx *gorm.DB, parent *model.PromotionPartner, rate, capBPS int64) error {
	if rate < 0 || rate > 10000 || capBPS < 0 || capBPS > 10000 {
		return promotionRule("二级推广比例和封顶比例应在0%到100%之间")
	}
	if rate > parent.RateBasisPoints {
		return promotionRule("二级推广比例不能高于一级推广人自己的比例")
	}
	limit, err := promotionGlobalCapBasisPoints(tx)
	if err != nil {
		return err
	}
	if capBPS > limit {
		return promotionRule("二级封顶比例不能高于全局毛利封顶比例")
	}
	return nil
}

// promotionInviteeEligible: an active ordinary user that is neither a partner
// (enabled or not) nor bound as anyone's customer.
func promotionInviteeEligible(tx *gorm.DB, inviterID string, user *model.User) (bool, error) {
	if user.ID == inviterID || user.Status != model.UserStatusActive || user.Role != model.UserRoleUser {
		return false, nil
	}
	var count int64
	if err := tx.Model(&model.PromotionPartner{}).Where("user_id = ?", user.ID).Count(&count).Error; err != nil {
		return false, err
	}
	if count != 0 {
		return false, nil
	}
	if err := tx.Model(&model.PromotionBinding{}).Where("user_id = ?", user.ID).Count(&count).Error; err != nil {
		return false, err
	}
	return count == 0, nil
}

func isPromotionPendingConflict(err error, index, table string) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, index) || (strings.Contains(message, table) && (strings.Contains(message, "unique constraint") || strings.Contains(message, "duplicate key")))
}

// InvitePromotionLevel2 creates a pending invitation from an enabled L1 to the
// user behind account. Parameter and inviter checks run before the account is
// looked up; every invitee-side failure returns ErrPromotionInvitee.
func (r *Repository) InvitePromotionLevel2(inviterID, account string, rate, capBPS int64, now time.Time) (*model.PromotionInvitation, error) {
	var result model.PromotionInvitation
	err := r.db.Transaction(func(tx *gorm.DB) error {
		// Parameter and inviter checks run first so their errors never depend on
		// the invitee account. Both user rows are then locked in ID order and the
		// checks repeated under lock.
		parent, err := activeLevel1(tx, inviterID)
		if err != nil {
			return err
		}
		if err := validateLevel2Params(tx, parent, rate, capBPS); err != nil {
			return err
		}
		account = strings.TrimSpace(account)
		if account == "" {
			return ErrPromotionInvitee
		}
		var user model.User
		err = tx.Where("lower(username) = lower(?) OR lower(email) = lower(?)", account, account).First(&user).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrPromotionInvitee
		}
		if err != nil {
			return err
		}
		if err := lockPromotionUsers(tx, inviterID, user.ID); err != nil {
			return err
		}
		if parent, err = activeLevel1(tx, inviterID); err != nil {
			return err
		}
		if err := validateLevel2Params(tx, parent, rate, capBPS); err != nil {
			return err
		}
		if err := tx.First(&user, "id = ?", user.ID).Error; err != nil {
			return err
		}
		eligible, err := promotionInviteeEligible(tx, inviterID, &user)
		if err != nil {
			return err
		}
		if !eligible {
			return ErrPromotionInvitee
		}
		stamp := now.UTC()
		result = model.PromotionInvitation{ID: newRepositoryID(), InviterPartnerID: inviterID, InviteeUserID: user.ID, Status: model.PromotionInvitationPending, RateBasisPoints: rate, CapBasisPoints: capBPS, CreatedAt: stamp, UpdatedAt: stamp}
		if err := tx.Create(&result).Error; err != nil {
			if isPromotionPendingConflict(err, "idx_promotion_invitation_pending_invitee", "promotion_invitations") {
				return ErrPromotionInvitee
			}
			return err
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: inviterID, TargetID: result.ID, Action: "l2.invite", Detail: fmt.Sprintf("invitee=%s rateBPS=%d capBPS=%d", user.ID, rate, capBPS)}).Error
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// pendingInvitation loads a pending invitation owned by the given side.
func pendingInvitation(tx *gorm.DB, id, column, owner string) (*model.PromotionInvitation, error) {
	var invitation model.PromotionInvitation
	err := tx.First(&invitation, "id = ? AND "+column+" = ? AND status = ?", id, owner, model.PromotionInvitationPending).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrPromotionInvitation
	}
	return &invitation, err
}

func closeInvitation(tx *gorm.DB, invitation *model.PromotionInvitation, status string, now time.Time) error {
	stamp := now.UTC()
	updates := map[string]any{"status": status, "updated_at": stamp}
	if status == model.PromotionInvitationRevoked {
		updates["revoked_at"] = stamp
	} else {
		updates["responded_at"] = stamp
	}
	result := tx.Model(&model.PromotionInvitation{}).Where("id = ? AND status = ?", invitation.ID, model.PromotionInvitationPending).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrPromotionInvitation
	}
	return nil
}

// RevokePromotionInvitation lets the inviting L1 withdraw its own pending invitation.
func (r *Repository) RevokePromotionInvitation(inviterID, invitationID string, now time.Time) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		invitation, err := pendingInvitation(tx, invitationID, "inviter_partner_id", inviterID)
		if err != nil {
			return err
		}
		if err := lockPromotionPair(tx, invitation.InviterPartnerID, invitation.InviteeUserID); err != nil {
			return err
		}
		if err := closeInvitation(tx, invitation, model.PromotionInvitationRevoked, now); err != nil {
			return err
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: inviterID, TargetID: invitation.ID, Action: "l2.invite.revoke", Detail: "invitee=" + invitation.InviteeUserID}).Error
	})
}

// RejectPromotionInvitation lets the invitee decline an invitation addressed to them.
func (r *Repository) RejectPromotionInvitation(inviteeID, invitationID string, now time.Time) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		invitation, err := pendingInvitation(tx, invitationID, "invitee_user_id", inviteeID)
		if err != nil {
			return err
		}
		if err := lockPromotionPair(tx, invitation.InviterPartnerID, invitation.InviteeUserID); err != nil {
			return err
		}
		if err := closeInvitation(tx, invitation, model.PromotionInvitationRejected, now); err != nil {
			return err
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: inviteeID, TargetID: invitation.ID, Action: "l2.invite.reject", Detail: "inviter=" + invitation.InviterPartnerID}).Error
	})
}

// AcceptPromotionInvitation makes the invitee an L2 of the inviter. All
// conditions are checked again under lock; p2 and c2 take effect at once.
func (r *Repository) AcceptPromotionInvitation(inviteeID, invitationID string, now time.Time) (*model.PromotionPartner, error) {
	var result model.PromotionPartner
	err := r.db.Transaction(func(tx *gorm.DB) error {
		invitation, err := pendingInvitation(tx, invitationID, "invitee_user_id", inviteeID)
		if err != nil {
			return err
		}
		if err := lockPromotionPair(tx, invitation.InviterPartnerID, invitation.InviteeUserID); err != nil {
			return err
		}
		// Re-read after locking: a concurrent revoke may have won.
		if invitation, err = pendingInvitation(tx, invitationID, "invitee_user_id", inviteeID); err != nil {
			return err
		}
		parent, err := activeLevel1(tx, invitation.InviterPartnerID)
		if err != nil {
			return promotionRule("邀请人已不是有效的一级推广人，无法接受邀请")
		}
		var user model.User
		if err := tx.First(&user, "id = ?", inviteeID).Error; err != nil {
			return err
		}
		eligible, err := promotionInviteeEligible(tx, parent.UserID, &user)
		if err != nil {
			return err
		}
		if !eligible {
			return promotionRule("当前账号已是推广人或客户，无法成为二级推广人")
		}
		if err := validateLevel2Params(tx, parent, invitation.RateBasisPoints, invitation.CapBasisPoints); err != nil {
			return err
		}
		stamp := now.UTC()
		parentID := parent.UserID
		result = model.PromotionPartner{UserID: inviteeID, Enabled: true, RateBasisPoints: invitation.RateBasisPoints, Level: promotionLevel2, ParentPartnerID: &parentID, Version: 1, CreatedAt: stamp, UpdatedAt: stamp}
		if err := tx.Create(&result).Error; err != nil {
			return err
		}
		capBPS := invitation.CapBasisPoints
		if err := tx.Create(&model.PromotionRate{ID: newRepositoryID(), PartnerID: inviteeID, RateBasisPoints: invitation.RateBasisPoints, CapBasisPoints: &capBPS, StartsAt: stamp, ActorID: inviteeID}).Error; err != nil {
			return err
		}
		if err := closeInvitation(tx, invitation, model.PromotionInvitationAccepted, now); err != nil {
			return err
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: inviteeID, TargetID: invitation.ID, Action: "l2.invite.accept", Detail: fmt.Sprintf("parent=%s rateBPS=%d capBPS=%d", parentID, invitation.RateBasisPoints, capBPS)}).Error
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// promotionLevel2Of loads an L2 partner that belongs to parentID.
func promotionLevel2Of(tx *gorm.DB, parentID, childID string) (*model.PromotionPartner, error) {
	var partner model.PromotionPartner
	err := tx.First(&partner, "user_id = ? AND level = ? AND parent_partner_id = ?", childID, promotionLevel2, parentID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, promotionRule("该二级推广人不在你的名下")
	}
	return &partner, err
}

// latestPromotionRate is the newest rate interval, which may start in the
// future when an approved change has not taken effect yet.
func latestPromotionRate(tx *gorm.DB, partnerID string) (*model.PromotionRate, error) {
	var rate model.PromotionRate
	err := tx.Where("partner_id = ? AND ends_at IS NULL", partnerID).Order("starts_at DESC").First(&rate).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, promotionRule("该二级推广人没有有效比例")
	}
	return &rate, err
}

// SubmitPromotionRateChange records an L1's request to change one of its own
// L2's rate or cap. It does not change any rate until an admin approves it.
func (r *Repository) SubmitPromotionRateChange(l1ID, l2ID string, rate, capBPS int64, now time.Time) (*model.PromotionRateChangeRequest, error) {
	var result model.PromotionRateChangeRequest
	err := r.db.Transaction(func(tx *gorm.DB) error {
		// Ownership first: an unknown ID and someone else's L2 get the same
		// answer, and no foreign user row is ever locked.
		if _, err := promotionLevel2Of(tx, l1ID, l2ID); err != nil {
			return err
		}
		if err := lockPromotionPair(tx, l1ID, l2ID); err != nil {
			return err
		}
		parent, err := activeLevel1(tx, l1ID)
		if err != nil {
			return err
		}
		child, err := promotionLevel2Of(tx, l1ID, l2ID)
		if err != nil {
			return err
		}
		if !child.Enabled {
			return promotionRule("该二级推广人已停用，不能调整参数")
		}
		current, err := latestPromotionRate(tx, l2ID)
		if err != nil {
			return err
		}
		oldCap := int64(0)
		if current.CapBasisPoints != nil {
			oldCap = *current.CapBasisPoints
		}
		if current.RateBasisPoints == rate && oldCap == capBPS {
			return promotionRule("参数没有变化")
		}
		if err := validateLevel2Params(tx, parent, rate, capBPS); err != nil {
			return err
		}
		stamp := now.UTC()
		result = model.PromotionRateChangeRequest{ID: newRepositoryID(), L1PartnerID: l1ID, L2PartnerID: l2ID, OldRateBasisPoints: current.RateBasisPoints, NewRateBasisPoints: rate, OldCapBasisPoints: oldCap, NewCapBasisPoints: capBPS, Status: model.PromotionRateChangePending, CreatedAt: stamp, UpdatedAt: stamp}
		if err := tx.Create(&result).Error; err != nil {
			if isPromotionPendingConflict(err, "idx_promotion_rate_change_pending_l2", "promotion_rate_change_requests") {
				return promotionRule("该二级推广人已有待审批的参数申请")
			}
			return err
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: l1ID, TargetID: result.ID, Action: "l2.rate.submit", Detail: fmt.Sprintf("l2=%s rateBPS=%d->%d capBPS=%d->%d", l2ID, result.OldRateBasisPoints, rate, oldCap, capBPS)}).Error
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func pendingRateChange(tx *gorm.DB, id string) (*model.PromotionRateChangeRequest, error) {
	var request model.PromotionRateChangeRequest
	err := tx.First(&request, "id = ? AND status = ?", id, model.PromotionRateChangePending).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrPromotionRateChange
	}
	return &request, err
}

func closeRateChange(tx *gorm.DB, id string, updates map[string]any) error {
	result := tx.Model(&model.PromotionRateChangeRequest{}).Where("id = ? AND status = ?", id, model.PromotionRateChangePending).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrPromotionRateChange
	}
	return nil
}

// WithdrawPromotionRateChange lets the submitting L1 cancel its pending request.
func (r *Repository) WithdrawPromotionRateChange(l1ID, requestID string, now time.Time) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		request, err := pendingRateChange(tx, requestID)
		if err != nil {
			return err
		}
		if request.L1PartnerID != l1ID {
			return ErrPromotionRateChange
		}
		if _, err := promotionLevel2Of(tx, l1ID, request.L2PartnerID); err != nil {
			return ErrPromotionRateChange
		}
		if err := lockPromotionPair(tx, request.L1PartnerID, request.L2PartnerID); err != nil {
			return err
		}
		if err := closeRateChange(tx, request.ID, map[string]any{"status": model.PromotionRateChangeWithdrawn, "updated_at": now.UTC()}); err != nil {
			return err
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: l1ID, TargetID: request.ID, Action: "l2.rate.withdraw", Detail: "l2=" + request.L2PartnerID}).Error
	})
}

// PromotionNextDayStart is the first Beijing midnight strictly after at.
func PromotionNextDayStart(at time.Time) time.Time {
	return promotionDayStart(at).Add(24 * time.Hour)
}

// ReviewPromotionRateChange is the admin decision. Approval re-checks the
// limits and schedules the new interval at the next Beijing midnight.
func (r *Repository) ReviewPromotionRateChange(adminID, requestID string, approve bool, note string, now time.Time) (*model.PromotionRateChangeRequest, error) {
	var result model.PromotionRateChangeRequest
	err := r.db.Transaction(func(tx *gorm.DB) error {
		request, err := pendingRateChange(tx, requestID)
		if err != nil {
			return err
		}
		if err := lockPromotionPair(tx, request.L1PartnerID, request.L2PartnerID); err != nil {
			return err
		}
		if request, err = pendingRateChange(tx, requestID); err != nil {
			return err
		}
		stamp := now.UTC()
		updates := map[string]any{"reviewer_id": adminID, "review_note": note, "reviewed_at": stamp, "updated_at": stamp}
		action := "l2.rate.reject"
		if !approve {
			updates["status"] = model.PromotionRateChangeRejected
		} else {
			action = "l2.rate.approve"
			parent, err := activeLevel1(tx, request.L1PartnerID)
			if err != nil {
				return promotionRule("申请人已不是有效的一级推广人，不能通过")
			}
			child, err := promotionLevel2Of(tx, request.L1PartnerID, request.L2PartnerID)
			if err != nil {
				return err
			}
			if !child.Enabled {
				return promotionRule("该二级推广人已停用，不能通过")
			}
			if err := validateLevel2Params(tx, parent, request.NewRateBasisPoints, request.NewCapBasisPoints); err != nil {
				return err
			}
			effective := PromotionNextDayStart(now)
			replaced, err := schedulePromotionRate(tx, child, request.NewRateBasisPoints, request.NewCapBasisPoints, effective, adminID)
			if err != nil {
				return err
			}
			if replaced {
				// The earlier approval for the same midnight never takes effect.
				if err := tx.Model(&model.PromotionRateChangeRequest{}).
					Where("l2_partner_id = ? AND status = ? AND effective_at = ? AND id <> ?", request.L2PartnerID, model.PromotionRateChangeApproved, effective, request.ID).
					Updates(map[string]any{"status": model.PromotionRateChangeSuperseded, "updated_at": stamp}).Error; err != nil {
					return err
				}
			}
			updates["status"] = model.PromotionRateChangeApproved
			updates["effective_at"] = effective
		}
		if err := closeRateChange(tx, request.ID, updates); err != nil {
			return err
		}
		if err := tx.First(&result, "id = ?", request.ID).Error; err != nil {
			return err
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: adminID, TargetID: request.ID, Action: action, Detail: truncatePromotionDetail(fmt.Sprintf("l2=%s rateBPS=%d capBPS=%d note=%s", request.L2PartnerID, request.NewRateBasisPoints, request.NewCapBasisPoints, note))}).Error
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// schedulePromotionRate closes the open interval at effective and appends the
// new one from effective. An interval that has not started yet (an earlier
// approval still waiting for its midnight) is replaced in place, so no
// zero-length or overlapping interval is ever written.
func schedulePromotionRate(tx *gorm.DB, child *model.PromotionPartner, rate, capBPS int64, effective time.Time, actorID string) (replaced bool, err error) {
	current, err := latestPromotionRate(tx, child.UserID)
	if err != nil {
		return false, err
	}
	if !current.StartsAt.Before(effective) {
		return true, tx.Model(&model.PromotionRate{}).Where("id = ?", current.ID).Updates(map[string]any{"rate_basis_points": rate, "cap_basis_points": capBPS, "actor_id": actorID}).Error
	}
	if err := tx.Model(&model.PromotionRate{}).Where("id = ? AND ends_at IS NULL", current.ID).Update("ends_at", effective).Error; err != nil {
		return false, err
	}
	return false, tx.Create(&model.PromotionRate{ID: newRepositoryID(), PartnerID: child.UserID, RateBasisPoints: rate, CapBasisPoints: &capBPS, StartsAt: effective, ActorID: actorID}).Error
}

// DisablePromotionLevel2 is admin-only: it disables an L2 and closes its open
// rate intervals at now, the same way disabling an L1 partner does.
func (r *Repository) DisablePromotionLevel2(adminID, l2ID string, now time.Time) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var child model.PromotionPartner
		err := tx.First(&child, "user_id = ? AND level = ?", l2ID, promotionLevel2).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return promotionRule("该用户不是二级推广人")
		}
		if err != nil {
			return err
		}
		if child.ParentPartnerID == nil {
			return promotionRule("二级推广人缺少上级")
		}
		if err := lockPromotionPair(tx, *child.ParentPartnerID, l2ID); err != nil {
			return err
		}
		if err := tx.First(&child, "user_id = ?", l2ID).Error; err != nil {
			return err
		}
		if !child.Enabled {
			return nil
		}
		stamp := now.UTC()
		if err := tx.Model(&model.PromotionPartner{}).Where("user_id = ? AND version = ?", l2ID, child.Version).
			Updates(map[string]any{"enabled": false, "version": child.Version + 1, "updated_at": stamp}).Error; err != nil {
			return err
		}
		// Every interval still running at stamp ends at stamp. That includes the
		// old interval of an approved-but-not-yet-effective change, whose ends_at
		// is already set to the coming midnight. A scheduled interval that has not
		// started is ended at its own start so it never takes effect. Times are
		// compared in Go because SQLite may store mixed offsets.
		var rates []model.PromotionRate
		if err := tx.Where("partner_id = ?", l2ID).Find(&rates).Error; err != nil {
			return err
		}
		for _, rate := range rates {
			if rate.EndsAt != nil && !rate.EndsAt.After(stamp) {
				continue
			}
			end := stamp
			if rate.StartsAt.After(stamp) {
				end = rate.StartsAt
			}
			if err := tx.Model(&model.PromotionRate{}).Where("id = ?", rate.ID).Update("ends_at", end).Error; err != nil {
				return err
			}
		}
		return tx.Create(&model.PromotionAudit{ID: newRepositoryID(), ActorID: adminID, TargetID: l2ID, Action: "l2.disable", Detail: fmt.Sprintf("parent=%s version=%d", *child.ParentPartnerID, child.Version+1)}).Error
	})
}

// PromotionInvitationsForInvitee lists the pending invitations addressed to a user.
func (r *Repository) PromotionInvitationsForInvitee(inviteeID string) ([]model.PromotionInvitation, error) {
	items := []model.PromotionInvitation{}
	err := r.db.Where("invitee_user_id = ? AND status = ?", inviteeID, model.PromotionInvitationPending).Order("created_at DESC").Find(&items).Error
	return items, err
}

// PromotionInvitationsByInviter lists every invitation an L1 has sent.
func (r *Repository) PromotionInvitationsByInviter(inviterID string) ([]model.PromotionInvitation, error) {
	items := []model.PromotionInvitation{}
	err := r.db.Where("inviter_partner_id = ?", inviterID).Order("created_at DESC").Find(&items).Error
	return items, err
}

// PromotionRateChangeRequests lists requests, optionally filtered by status.
func (r *Repository) PromotionRateChangeRequests(status string) ([]model.PromotionRateChangeRequest, error) {
	items := []model.PromotionRateChangeRequest{}
	q := r.db.Order("created_at DESC")
	if status != "" {
		q = q.Where("status = ?", status)
	}
	return items, q.Find(&items).Error
}

func truncatePromotionDetail(detail string) string {
	runes := []rune(detail)
	if len(runes) > 500 {
		return string(runes[:500])
	}
	return detail
}
