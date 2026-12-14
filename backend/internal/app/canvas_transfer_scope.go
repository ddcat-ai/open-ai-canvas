package app

import (
	"net/url"
	"strings"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type transferScope struct {
	actorID  string
	teamID   string
	ownerKey string
}

func (scope transferScope) mediaPrefix() string {
	if scope.teamID == "" {
		return "/api/resources/"
	}
	return "/api/teams/" + url.PathEscape(scope.teamID) + "/workspace/resources/"
}

// HTTP 在读取大请求体前预检；各业务操作仍会再次校验，不能把入口检查当作最终授权。
func (s *Service) RequireCanvasTransferAccess(actorID, teamID string) error {
	_, err := s.canvasTransferScope(actorID, []string{teamID})
	return err
}

// 团队参数仅表示请求空间；真实成员和管理权限必须由服务端重新确认。
func (s *Service) canvasTransferScope(actorID string, teams []string) (transferScope, error) {
	scope := transferScope{actorID: actorID, ownerKey: actorID}
	if strings.TrimSpace(actorID) == "" {
		return scope, Unauthorized("请先登录")
	}
	if _, team := model.TeamIDFromContentKey(actorID); team {
		return scope, Forbidden("请通过已登录的团队空间操作画布迁移")
	}
	if len(teams) > 1 {
		return scope, BadAuthRequest("画布迁移空间无效")
	}
	if len(teams) == 1 {
		scope.teamID = teams[0]
	}
	if scope.teamID != "" {
		scope.ownerKey = model.TeamContentKey(scope.teamID)
		if err := scope.authorize(s.repo, false); err != nil {
			return scope, err
		}
	}
	return scope, nil
}

func (scope transferScope) authorize(repo *repository.Repository, lock bool) error {
	if scope.teamID == "" {
		return nil
	}
	if lock {
		if _, err := repo.LockTeam(scope.teamID); err != nil {
			return teamNotFound(err)
		}
	}
	_, err := teamMemberAccess(repo, scope.actorID, scope.teamID, true)
	return err
}

func (scope transferScope) write(repo *repository.Repository, fn func(*repository.Repository) error) error {
	return repo.Transaction(func(tx *repository.Repository) error {
		if err := scope.authorize(tx, true); err != nil {
			return err
		}
		return fn(tx)
	})
}

func (scope transferScope) storageWrite(repo *repository.Repository, fn func(*repository.Repository) error) error {
	// 与其他团队写入保持一致：先锁团队，再锁空间容量，避免权限变更与提交交叉。
	return scope.write(repo, func(tx *repository.Repository) error { return tx.WithCanvasTransferStorageLock(scope.ownerKey, fn) })
}
