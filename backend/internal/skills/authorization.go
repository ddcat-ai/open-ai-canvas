package skills

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// currentActiveUser 读取当前持久化账号，拒绝未登录、已删除和已停用账号。
// 权限判断永远看数据库当前值，不信任调用方缓存的角色。
func (s *Service) currentActiveUser(userID string) (*model.User, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	user, err := s.repo.User(userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.Unauthorized("用户不存在，请重新登录")
	}
	if err != nil {
		return nil, err
	}
	if user.Status != model.UserStatusActive {
		return nil, kernel.Forbidden("账号已停用")
	}
	return user, nil
}

// RequireReader 是技能读取与使用的最小权限边界：任意有效登录用户可读公开技能或本人技能。
// 私有技能仍由 visibleSkill 做归属校验，不会因为登录而放开。
func (s *Service) RequireReader(userID string) error {
	_, err := s.currentActiveUser(userID)
	return err
}

// IsAdministrator checks current persisted authorization, never a caller's cached role.
// Active ordinary users are not administrators; missing and disabled accounts are errors.
func (s *Service) IsAdministrator(userID string) (bool, error) {
	user, err := s.currentActiveUser(userID)
	if err != nil {
		return false, err
	}
	return user.Role == model.UserRoleAdmin, nil
}

// RequireAdministrator is the shared boundary for skill writes: install, add/remove,
// edit, delete, upload, sync and category management.
func (s *Service) RequireAdministrator(userID string) error {
	admin, err := s.IsAdministrator(userID)
	if err != nil {
		return err
	}
	if !admin {
		return kernel.Forbidden("只有管理员可以安装和管理技能")
	}
	return nil
}

func (s *Service) requireSkillAdmin(actor *model.User) error {
	if actor == nil {
		return kernel.Unauthorized("请先登录")
	}
	return s.RequireAdministrator(actor.ID)
}
