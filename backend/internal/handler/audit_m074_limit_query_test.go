// M074 回归测试：显式传入非法 limit 必须返回 400，不能静默回退到默认值。
package handler

import (
	"net/http"
	"testing"
)

func TestAuditM074AgentMemoriesRejectsInvalidLimit(t *testing.T) {
	f := newWP11Fixture(t)
	for _, path := range []string{
		"/api/agent/memories?limit=abc",
		"/api/agent/memories?limit=0",
		"/api/agent/memories?limit=501",
	} {
		res := f.request("user", http.MethodGet, path, "")
		if res.Code != http.StatusBadRequest {
			t.Fatalf("GET %s: want 400, got %d (%s)", path, res.Code, res.Body.String())
		}
	}
	if res := f.request("user", http.MethodGet, "/api/agent/memories?limit=10", ""); res.Code != http.StatusOK {
		t.Fatalf("valid limit rejected: %d (%s)", res.Code, res.Body.String())
	}
}

func TestAuditM074ParseLimitQueryRejectsInvalidValues(t *testing.T) {
	f := newWP11Fixture(t)
	RegisterAgentLessonAdminRoutes(f.router.Group("/api"), f.svc)
	if res := f.request("admin", http.MethodGet, "/api/admin/agent-lessons?limit=abc", ""); res.Code != http.StatusBadRequest {
		t.Fatalf("admin lessons invalid limit: want 400, got %d (%s)", res.Code, res.Body.String())
	}
	if res := f.request("admin", http.MethodGet, "/api/admin/agent-lessons?limit=10", ""); res.Code != http.StatusOK {
		t.Fatalf("admin lessons valid limit rejected: %d (%s)", res.Code, res.Body.String())
	}
}
