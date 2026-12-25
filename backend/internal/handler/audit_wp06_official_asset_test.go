package handler

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/service"
)

func TestOfficialAssetRoutesRejectOversizedJSONBody(t *testing.T) {
	env := setupOfficialAssetTestEnv(t)
	oversized := `{"title":"` + strings.Repeat("a", officialAssetJSONBodyLimit+1024) + `"}`
	cases := []struct {
		name   string
		method string
		path   string
		cookie string
	}{
		{"non-admin patch before service", http.MethodPatch, "/api/admin/official-assets/oa-draft", env.userCookie},
		{"admin patch", http.MethodPatch, "/api/admin/official-assets/oa-draft", env.adminCookie},
		{"admin create", http.MethodPost, "/api/admin/official-assets", env.adminCookie},
		{"admin sort", http.MethodPatch, "/api/admin/official-assets/oa-draft/sort", env.adminCookie},
		{"import to project", http.MethodPost, "/api/official-assets/oa-published-image/import-to-project", env.userCookie},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(oversized))
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: tc.cookie})
			rec := httptest.NewRecorder()
			env.router.ServeHTTP(rec, req)
			if rec.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("%s %s status = %d, want 413 (body: %s)", tc.method, tc.path, rec.Code, rec.Body.String())
			}
		})
	}

	// 正常小请求体不应受 64KB 限制影响（非管理员仍走 service 鉴权返回非 413）。
	small := httptest.NewRequest(http.MethodPatch, "/api/admin/official-assets/oa-draft", bytes.NewBufferString(`{"title":"合法小标题"}`))
	small.Header.Set("Content-Type", "application/json")
	small.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: env.userCookie})
	smallRec := httptest.NewRecorder()
	env.router.ServeHTTP(smallRec, small)
	if smallRec.Code == http.StatusRequestEntityTooLarge {
		t.Fatalf("small body was wrongly rejected as 413: %s", smallRec.Body.String())
	}
}
