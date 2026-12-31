package main

import (
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"strings"
	"testing"
)

// 通配 CORS 不能与凭证鉴权同时生效：任意站点拿到回显的 Origin + Allow-Credentials
// 就能用受害者 Cookie 读取响应。
func TestCORSAdminWildcardNeverAllowsCredentials(t *testing.T) {
	t.Setenv("CANVAS_CORS_ORIGINS", "*")
	middleware, err := cors()
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware)
	router.GET("/api/tasks", func(c *gin.Context) { c.String(200, "ok") })

	request := httptest.NewRequest("GET", "/api/tasks", nil)
	request.Header.Set("Origin", "https://evil.example")
	out := httptest.NewRecorder()
	router.ServeHTTP(out, request)
	if out.Code != 200 {
		t.Fatalf("status=%d", out.Code)
	}
	if got := out.Header().Get("Access-Control-Allow-Credentials"); got != "" {
		t.Fatalf("wildcard policy leaked credentials to arbitrary origin: ACAC=%q", got)
	}
	if got := out.Header().Get("Access-Control-Allow-Origin"); got != "https://evil.example" {
		t.Fatalf("wildcard origin reflection changed: ACAO=%q", got)
	}
}

func TestCORSExplicitOriginKeepsCredentials(t *testing.T) {
	t.Setenv("CANVAS_CORS_ORIGINS", "https://app.example.com")
	middleware, err := cors()
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware)
	router.GET("/api/tasks", func(c *gin.Context) { c.String(200, "ok") })

	request := httptest.NewRequest("GET", "/api/tasks", nil)
	request.Header.Set("Origin", "https://app.example.com")
	out := httptest.NewRecorder()
	router.ServeHTTP(out, request)
	if got := out.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Fatalf("configured origin lost credentials support: ACAC=%q", got)
	}
	if got := out.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Fatalf("ACAO=%q", got)
	}
}

// 未配置来源时只允许本机回退，不能因为空配置退化成任意来源。
func TestCORSUnconfiguredRejectsForeignOrigin(t *testing.T) {
	t.Setenv("CANVAS_CORS_ORIGINS", "")
	middleware, err := cors()
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware)
	router.GET("/api/tasks", func(c *gin.Context) { c.String(200, "ok") })

	request := httptest.NewRequest("GET", "/api/tasks", nil)
	request.Header.Set("Origin", "https://evil.example")
	out := httptest.NewRecorder()
	router.ServeHTTP(out, request)
	if out.Code != 403 || !strings.Contains(out.Body.String(), "不允许的跨域来源") {
		t.Fatalf("unexpected status=%d body=%s", out.Code, out.Body.String())
	}
}
