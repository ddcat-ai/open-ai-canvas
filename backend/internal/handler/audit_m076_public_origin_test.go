// M076 回归测试：对外 origin 不信任客户端伪造的 X-Forwarded-Host。
package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAuditM076SkillDownloadIgnoresForwardedHost(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("CANVAS_PUBLIC_BASE_URL", "")
	router := gin.New()
	RegisterBridgeRoutes(router.Group("/api"), nil)

	req := httptest.NewRequest(http.MethodGet, "/api/bridge/download/skill.md", nil)
	req.Host = "canvas.example"
	req.Header.Set("X-Forwarded-Host", "evil.example")
	req.Header.Set("X-Forwarded-Proto", "https")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("skill.md status = %d", res.Code)
	}
	body := res.Body.String()
	if strings.Contains(body, "evil.example") {
		t.Fatalf("skill.md trusted X-Forwarded-Host: %s", body)
	}
	if !strings.Contains(body, "https://canvas.example") {
		t.Fatalf("skill.md missing request host origin: %s", body)
	}
}

func TestAuditM076PublicOriginPrefersConfiguredBaseURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("CANVAS_PUBLIC_BASE_URL", "https://public.example/")
	router := gin.New()
	RegisterBridgeRoutes(router.Group("/api"), nil)

	req := httptest.NewRequest(http.MethodGet, "/api/bridge/download/skill.md", nil)
	req.Host = "canvas.example"
	req.Header.Set("X-Forwarded-Host", "evil.example")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	body := res.Body.String()
	if strings.Contains(body, "evil.example") || strings.Contains(body, "canvas.example") {
		t.Fatalf("configured public origin not used: %s", body)
	}
	if !strings.Contains(body, "https://public.example") {
		t.Fatalf("skill.md missing configured origin: %s", body)
	}
}
