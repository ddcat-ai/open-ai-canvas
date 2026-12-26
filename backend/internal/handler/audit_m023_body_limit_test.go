// M023 回归测试：官方素材写路径必须在读入请求体前限制大小。
//
// 修复前 updateOfficialAssetHandler 用 io.ReadAll 整体读入请求体，
// 且其它 ShouldBindJSON 路由同样没有上限，任何登录用户都能在管理员
// 权限校验（service.UpdateOfficialAsset）之前把整个请求体读进内存。
package handler

import (
	"net/http"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func oversizedOfficialAssetBody() map[string]any {
	return map[string]any{"title": strings.Repeat("a", officialAssetJSONBodyLimit*2)}
}

func TestOfficialAssetBodyLimit(t *testing.T) {
	env := setupOfficialAssetTestEnv(t)

	cases := []struct {
		name   string
		method string
		path   string
		cookie string
	}{
		{"patch-non-admin", http.MethodPatch, "/api/admin/official-assets/oa-draft", env.userCookie},
		{"patch-admin", http.MethodPatch, "/api/admin/official-assets/oa-draft", env.adminCookie},
		{"create-non-admin", http.MethodPost, "/api/admin/official-assets", env.userCookie},
		{"sort-non-admin", http.MethodPatch, "/api/admin/official-assets/oa-draft/sort", env.userCookie},
		{"import-to-project", http.MethodPost, "/api/official-assets/oa-published-image/import-to-project", env.userCookie},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, envelope := env.call(t, tc.method, tc.path, oversizedOfficialAssetBody(), tc.cookie)
			if status != http.StatusRequestEntityTooLarge {
				t.Fatalf("oversized body: want %d, got %d (msg=%q)", http.StatusRequestEntityTooLarge, status, envelope.Msg)
			}
		})
	}

	t.Run("patch-oversized-does-not-reach-service", func(t *testing.T) {
		var asset model.OfficialAsset
		if err := env.db.First(&asset, "id = ?", "oa-draft").Error; err != nil {
			t.Fatal(err)
		}
		if asset.Title != "草稿图" {
			t.Fatalf("oversized patch must not modify asset, title=%q", asset.Title)
		}
	})

	t.Run("patch-within-limit-is-accepted", func(t *testing.T) {
		body := map[string]any{"title": strings.Repeat("a", officialAssetJSONBodyLimit-1024)}
		status, _ := env.call(t, http.MethodPatch, "/api/admin/official-assets/oa-draft", body, env.adminCookie)
		if status == http.StatusRequestEntityTooLarge {
			t.Fatalf("body under limit rejected with %d", status)
		}
	})
}
