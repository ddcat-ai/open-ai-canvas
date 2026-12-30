package auth

import (
	"strings"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// permissiveTestHost 让单测可以覆盖管理员设置流程，但仍拒绝未登录用户。
type permissiveTestHost struct{ nopHost }

func (permissiveTestHost) RequireAdmin(user *model.User) error {
	if user == nil {
		return kernel.Unauthorized("请先登录")
	}
	return nil
}

func (permissiveTestHost) EncryptSecret(value string) (string, error) { return value, nil }
func (permissiveTestHost) DecryptSecret(value string) (string, error) { return value, nil }

type testBrandHost struct {
	permissiveTestHost
	name string
}

func (h testBrandHost) BrandName() string {
	if strings.TrimSpace(h.name) == "" {
		return DefaultBrandName
	}
	return h.name
}
