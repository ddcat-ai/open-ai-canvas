package app

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func teamError(status int, reason ErrorReason, message string) *AppError {
	err := NewAppError(status, message)
	err.Reason = reason
	return err
}

func teamNotFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return NotFound("团队内容不存在或不可访问")
	}
	return err
}

func teamMemberAccess(repo *repository.Repository, userID, teamID string, ownerOnly bool) (*model.TeamMembership, error) {
	member, err := repo.TeamMembershipForUser(teamID, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, teamError(http.StatusForbidden, "team_access_denied", "你没有访问该团队的权限")
	}
	if err != nil {
		return nil, err
	}
	if ownerOnly && member.Role != model.TeamOwner {
		return nil, teamError(http.StatusForbidden, "team_owner_required", "仅团队所有者可以执行此操作")
	}
	return member, nil
}

func (s *Service) requireTeamMember(userID, teamID string, ownerOnly bool) (*model.TeamMembership, error) {
	return teamMemberAccess(s.repo, userID, teamID, ownerOnly)
}

func (s *Service) WorkspaceContentKey(actorID, teamID string) (string, error) {
	if teamID == "" {
		return actorID, nil
	}
	if _, err := s.requireTeamMember(actorID, teamID, false); err != nil {
		return "", err
	}
	return model.TeamContentKey(teamID), nil
}

func (s *Service) withTeamWrite(userID, teamID string, ownerOnly bool, write func(*repository.Repository, *model.TeamMembership) error) error {
	return s.repo.Transaction(func(tx *repository.Repository) error {
		if _, err := tx.LockTeam(teamID); err != nil {
			return teamNotFound(err)
		}
		member, err := teamMemberAccess(tx, userID, teamID, ownerOnly)
		if err != nil {
			return err
		}
		return write(tx, member)
	})
}

func (s *Service) ListMyTeams(userID string) ([]repository.TeamSummary, error) {
	return s.repo.TeamsForUser(userID)
}

func (s *Service) GetTeam(userID, teamID string) (*repository.TeamSummary, error) {
	team, err := s.repo.TeamForUser(teamID, userID)
	return team, teamNotFound(err)
}

func (s *Service) CreateTeam(userID, name string) (*repository.TeamSummary, error) {
	return s.createTeamSpace(userID, "", name)
}

func (s *Service) CreateTeamGroup(userID, companyID, name string) (*repository.TeamSummary, error) {
	if companyID == "" {
		return nil, BadAuthRequest("请选择所属公司")
	}
	return s.createTeamSpace(userID, companyID, name)
}

func (s *Service) createTeamSpace(userID, companyID, name string) (*repository.TeamSummary, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return nil, BadAuthRequest("团队名称须为 1–80 个字符")
	}
	team := model.Team{ID: newID(), Name: name, OwnerUserID: userID, ParentID: companyID, Status: model.TeamActive}
	member := model.TeamMembership{ID: newID(), TeamID: team.ID, UserID: userID, Role: model.TeamOwner, Status: model.TeamActive}
	var parentName string
	err := s.repo.Transaction(func(tx *repository.Repository) error {
		if companyID != "" {
			parent, err := tx.LockTeam(companyID)
			if err != nil {
				return teamNotFound(err)
			}
			if _, err = teamMemberAccess(tx, userID, companyID, true); err != nil {
				return err
			}
			if parent.ParentID != "" {
				return BadAuthRequest("请在公司空间下创建小组")
			}
			parentName = parent.Name
		}
		user, err := tx.User(userID)
		if err != nil {
			return teamNotFound(err)
		}
		if user.Status != model.UserStatusActive {
			return Forbidden("账号状态不允许创建团队")
		}
		if err = tx.AddTeam(&team); err != nil {
			return err
		}
		if err = tx.AddTeamMembership(&member); err != nil {
			return err
		}
		return tx.OpenTeamWallets(team.ID, member.ID, true)
	})
	if err != nil {
		return nil, err
	}
	return &repository.TeamSummary{Team: team, ParentName: parentName, MembershipID: member.ID, Role: member.Role}, nil
}

func (s *Service) TeamMembers(userID, teamID string) ([]repository.TeamMemberView, error) {
	if _, err := s.requireTeamMember(userID, teamID, false); err != nil {
		return nil, err
	}
	return s.repo.ListTeamMembers(teamID)
}

func (s *Service) SearchTeamCandidates(userID, teamID, query string) ([]repository.TeamInviteCandidate, error) {
	if _, err := s.requireTeamMember(userID, teamID, true); err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	if query == "" || utf8.RuneCountInString(query) > 80 {
		return nil, BadAuthRequest("请输入账号或名称（最多 80 个字符）")
	}
	return s.repo.TeamCandidates(teamID, userID, query, time.Now())
}

func (s *Service) InviteTeamUser(userID, teamID, inviteeID string) (*repository.TeamInvitationView, error) {
	inviteeID = strings.TrimSpace(inviteeID)
	if inviteeID == "" || len(inviteeID) > 36 || userID == inviteeID {
		return nil, BadAuthRequest("请选择其他平台账号")
	}
	var result *repository.TeamInvitationView
	err := s.withTeamWrite(userID, teamID, true, func(tx *repository.Repository, _ *model.TeamMembership) error {
		eligible, err := tx.TeamInviteeEligible(teamID, inviteeID)
		if err != nil {
			return err
		}
		if !eligible {
			return teamError(409, "team_invitee_ineligible", "请选择可用账号。邀请加入小组前，对方需先加入所属公司。")
		}
		if _, err = tx.TeamMembershipForUser(teamID, inviteeID); err == nil {
			return teamError(409, "team_already_member", "该用户已是团队成员")
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		now := time.Now()
		if err = tx.ExpireTeamInvites(teamID, inviteeID, now); err != nil {
			return err
		}
		result, err = tx.PendingTeamInvitation(teamID, inviteeID)
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		invite := model.TeamInvitation{ID: newID(), TeamID: teamID, InviterUserID: userID, InviteeUserID: inviteeID, Status: model.InvitationPending, ExpiresAt: now.Add(7 * 24 * time.Hour)}
		if err = tx.AddTeamInvitation(&invite); err != nil {
			return err
		}
		result, err = tx.InvitationForTeam(teamID, invite.ID)
		return err
	})
	return result, err
}

func (s *Service) TeamInvitations(userID, teamID string) ([]repository.TeamInvitationView, error) {
	if _, err := s.requireTeamMember(userID, teamID, true); err != nil {
		return nil, err
	}
	rows, err := s.repo.InvitationsForTeam(teamID)
	now := time.Now()
	for i := range rows {
		if rows[i].Status == model.InvitationPending && !rows[i].ExpiresAt.After(now) {
			rows[i].Status = model.InvitationExpired
		}
	}
	return rows, err
}

func (s *Service) MyTeamInvitations(userID string) ([]repository.TeamInvitationView, error) {
	return s.repo.InvitationsForRecipient(userID, time.Now())
}

func (s *Service) ResolveTeamInvitation(userID, teamID, invitationID, decision string) (*repository.TeamInvitationView, error) {
	switch decision {
	case model.InvitationAccepted, model.InvitationRejected:
		invite, err := s.repo.InvitationForRecipient(invitationID, userID)
		if err != nil {
			return nil, teamNotFound(err)
		}
		teamID = invite.TeamID
	case model.InvitationRevoked:
	default:
		return nil, BadAuthRequest("邀请操作无效")
	}
	var result *repository.TeamInvitationView
	err := s.repo.Transaction(func(tx *repository.Repository) error {
		team, err := tx.LockTeam(teamID)
		if err != nil {
			return teamNotFound(err)
		}
		if decision == model.InvitationRevoked {
			if _, err = teamMemberAccess(tx, userID, teamID, true); err != nil {
				return err
			}
		}
		result, err = tx.InvitationForTeam(teamID, invitationID)
		if err != nil {
			return teamNotFound(err)
		}
		if decision != model.InvitationRevoked && result.InviteeUserID != userID {
			return NotFound("邀请不存在")
		}
		if result.Status == decision {
			return nil
		}
		now := time.Now()
		if result.Status == model.InvitationExpired || (result.Status == model.InvitationPending && !result.ExpiresAt.After(now)) {
			return teamError(409, "team_invitation_expired", "邀请已过期")
		}
		if result.Status != model.InvitationPending {
			return teamError(409, "team_invitation_resolved", "邀请已处理或已撤回")
		}
		if decision == model.InvitationAccepted {
			if team.Status != model.TeamActive {
				return Forbidden("该团队已停止接收成员")
			}
			if _, err = teamMemberAccess(tx, team.OwnerUserID, teamID, true); err != nil {
				return err
			}
			eligible, err := tx.TeamInviteeEligible(teamID, userID)
			if err != nil {
				return err
			}
			if !eligible {
				return Forbidden("账号或所属公司成员资格已失效")
			}
			member := model.TeamMembership{ID: newID(), TeamID: teamID, UserID: userID, Role: model.TeamMember, Status: model.TeamActive}
			if err = tx.AddTeamMembership(&member); err != nil {
				return err
			}
			if err = tx.OpenTeamWallets(teamID, member.ID, false); err != nil {
				return err
			}
		}
		if err = tx.ResolveTeamInvitation(invitationID, decision, now); err != nil {
			return err
		}
		result.Status = decision
		result.RespondedAt = &now
		return nil
	})
	return result, err
}

func (s *Service) EndTeamMembership(userID, teamID, targetID string, self bool) error {
	return s.withTeamWrite(userID, teamID, !self, func(tx *repository.Repository, actor *model.TeamMembership) error {
		target := actor
		if !self {
			var err error
			target, err = tx.ActiveTeamMemberByID(teamID, targetID)
			if err != nil {
				return teamNotFound(err)
			}
		}
		if target.Role == model.TeamOwner {
			return teamError(409, "team_owner_cannot_leave", "团队所有者不能直接退出，请先转让所有权或解散空间")
		}
		groups, err := tx.GroupsForDepartingMember(teamID, target.UserID)
		if err != nil {
			return err
		}
		now := time.Now()
		if err := tx.RevokeGroupInvitations(teamID, target.UserID, now); err != nil {
			return err
		}
		for _, membership := range append(groups, *target) {
			if err := tx.ReclaimDepartingTeamMember(membership.TeamID, membership.ID, userID); err != nil {
				return err
			}
			if err := tx.EndTeamMembership(membership.TeamID, membership.ID, now); err != nil {
				return err
			}
		}
		return nil
	})
}

type DisbandTeamResult struct {
	Deleted              bool     `json:"deleted"`
	DisbandedTeamIDs     []string `json:"disbandedTeamIds"`
	RefundedMicrocredits int64    `json:"refundedMicrocredits"`
}

func (s *Service) DisbandTeam(userID, teamID string) (*DisbandTeamResult, error) {
	var result *DisbandTeamResult
	err := s.repo.Transaction(func(tx *repository.Repository) error {
		team, err := tx.LockTeam(teamID)
		if err != nil {
			return teamNotFound(err)
		}
		if _, err := teamMemberAccess(tx, userID, teamID, true); err != nil {
			return err
		}
		var children []model.Team
		if team.ParentID == "" {
			children, err = tx.LockChildTeams(team.ID)
			if err != nil {
				return err
			}
		}
		allIDs := make([]string, 0, len(children)+1)
		for _, child := range children {
			allIDs = append(allIDs, child.ID)
		}
		allIDs = append(allIDs, team.ID)

		activeTasks, err := tx.TeamActiveTaskCount(allIDs)
		if err != nil {
			return err
		}
		if activeTasks > 0 {
			return teamError(http.StatusConflict, "team_delete_has_active_tasks", "存在正在排队或执行中的任务，请等待完成后再解散空间")
		}
		pendingOrders, err := tx.TeamPendingBillingOrderCount(allIDs)
		if err != nil {
			return err
		}
		if pendingOrders > 0 {
			return teamError(http.StatusConflict, "team_delete_has_pending_billing", "存在尚未结清或待核对的订单，暂时无法解散空间")
		}
		reservedAccounts, err := tx.TeamReservedCreditsCount(allIDs)
		if err != nil {
			return err
		}
		if reservedAccounts > 0 {
			return teamError(http.StatusConflict, "team_delete_has_reserved_credits", "存在冻结中的积分，暂时无法解散空间")
		}

		now := time.Now()
		for _, child := range children {
			if err := tx.ReclaimTeamCreditsForDisband(child.ID, userID); err != nil {
				return err
			}
			if _, err := tx.WithdrawTeamPoolForDisband(child.ID, team.ID, team.OwnerUserID, userID); err != nil {
				return err
			}
			if err := disbandTeamRecords(tx, child.ID, now); err != nil {
				return err
			}
		}
		if err := tx.ReclaimTeamCreditsForDisband(team.ID, userID); err != nil {
			return err
		}
		refunded, err := tx.WithdrawTeamPoolForDisband(team.ID, team.ParentID, team.OwnerUserID, userID)
		if err != nil {
			return err
		}
		if err := disbandTeamRecords(tx, team.ID, now); err != nil {
			return err
		}
		result = &DisbandTeamResult{Deleted: true, DisbandedTeamIDs: allIDs, RefundedMicrocredits: refunded}
		return nil
	})
	return result, err
}

func disbandTeamRecords(tx *repository.Repository, teamID string, now time.Time) error {
	if err := tx.FailPendingTeamAssetPublications(teamID, "团队已解散", now); err != nil {
		return err
	}
	if err := tx.RevokeTeamPendingInvitations(teamID, now); err != nil {
		return err
	}
	if err := tx.DisbandTeamMemberships(teamID, now); err != nil {
		return err
	}
	return tx.UpdateTeamStatus(teamID, model.TeamDeleted, now)
}

func (s *Service) TransferTeamOwnership(userID, teamID, targetMembershipID string) (*repository.TeamSummary, error) {
	targetMembershipID = strings.TrimSpace(targetMembershipID)
	if targetMembershipID == "" || len(targetMembershipID) > 36 {
		return nil, BadAuthRequest("请选择有效的新所有者")
	}
	var result *repository.TeamSummary
	err := s.repo.Transaction(func(tx *repository.Repository) error {
		team, err := tx.LockTeam(teamID)
		if err != nil {
			return teamNotFound(err)
		}
		actor, err := teamMemberAccess(tx, userID, teamID, true)
		if err != nil {
			return err
		}
		if team.ParentID != "" {
			return teamError(http.StatusConflict, "team_transfer_group_not_supported", "小组由所属公司统一管理，请在所属公司转让所有权")
		}
		target, err := tx.ActiveTeamMemberByID(teamID, targetMembershipID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return teamError(http.StatusConflict, "team_transfer_target_invalid", "请选择当前空间中的有效成员")
		}
		if err != nil {
			return err
		}
		if target.ID == actor.ID || target.UserID == userID || target.Role != model.TeamMember {
			return teamError(http.StatusConflict, "team_transfer_target_invalid", "请选择其他普通成员作为新所有者")
		}
		targetUser, err := tx.User(target.UserID)
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && targetUser.Status != model.UserStatusActive) {
			return teamError(http.StatusConflict, "team_transfer_target_invalid", "目标账号当前不可用")
		}
		if err != nil {
			return err
		}

		children, err := tx.LockChildTeams(team.ID)
		if err != nil {
			return err
		}
		now := time.Now()
		if err := tx.UpdateTeamOwner(team.ID, target.UserID, now); err != nil {
			return err
		}
		if err := tx.SetTeamMembershipRole(team.ID, actor.ID, model.TeamOwner, model.TeamMember); err != nil {
			return err
		}
		if err := tx.SetTeamMembershipRole(team.ID, target.ID, model.TeamMember, model.TeamOwner); err != nil {
			return err
		}
		if err := tx.RevokeUserTeamPendingInvitations(team.ID, target.UserID, now); err != nil {
			return err
		}

		for _, child := range children {
			if err := tx.UpdateTeamOwner(child.ID, target.UserID, now); err != nil {
				return err
			}
			oldGroupMember, err := tx.ActiveTeamMemberByUser(child.ID, userID)
			if err == nil {
				if oldGroupMember.Role == model.TeamOwner {
					if err := tx.SetTeamMembershipRole(child.ID, oldGroupMember.ID, model.TeamOwner, model.TeamMember); err != nil {
						return err
					}
				}
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			newGroupMember, err := tx.ActiveTeamMemberByUser(child.ID, target.UserID)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				added := model.TeamMembership{ID: newID(), TeamID: child.ID, UserID: target.UserID, Role: model.TeamOwner, Status: model.TeamActive}
				if err := tx.AddTeamMembership(&added); err != nil {
					return err
				}
				if err := tx.OpenTeamWallets(child.ID, added.ID, false); err != nil {
					return err
				}
			} else if err != nil {
				return err
			} else if newGroupMember.Role != model.TeamOwner {
				if err := tx.SetTeamMembershipRole(child.ID, newGroupMember.ID, newGroupMember.Role, model.TeamOwner); err != nil {
					return err
				}
			}
			if err := tx.RevokeUserTeamPendingInvitations(child.ID, target.UserID, now); err != nil {
				return err
			}
		}

		team.OwnerUserID = target.UserID
		team.UpdatedAt = now
		result = &repository.TeamSummary{Team: *team, MembershipID: actor.ID, Role: model.TeamMember}
		return nil
	})
	return result, err
}
