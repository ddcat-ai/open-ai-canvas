package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type wp11Fixture struct {
	router *gin.Engine
	svc    *service.Service
	db     *gorm.DB
}

const wp11SessionToken = "wp11-token"

func newWP11Fixture(t *testing.T) *wp11Fixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: ":memory:"})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sqlite db handle: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatalf("migrate schema: %v", err)
	}
	now := time.Now()
	for _, user := range []*model.User{
		{ID: "wp11-admin", Username: "wp11-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive, CreatedAt: now},
		{ID: "wp11-user", Username: "wp11-user", Role: model.UserRoleUser, Status: model.UserStatusActive, CreatedAt: now},
	} {
		if err := db.Create(user).Error; err != nil {
			t.Fatalf("create user: %v", err)
		}
	}
	for _, session := range []*model.AuthSession{
		{ID: "wp11-admin-session", UserID: "wp11-admin", TokenHash: auth.HashToken(wp11SessionToken), ExpiresAt: now.Add(time.Hour)},
		{ID: "wp11-user-session", UserID: "wp11-user", TokenHash: auth.HashToken(wp11SessionToken), ExpiresAt: now.Add(time.Hour)},
	} {
		if err := db.Create(session).Error; err != nil {
			t.Fatalf("create session: %v", err)
		}
	}
	svc := service.New(repository.New(db), t.TempDir())
	previous := runtimeService
	ConfigureRuntime(svc)
	t.Cleanup(func() { ConfigureRuntime(previous) })

	router := gin.New()
	api := router.Group("/api")
	RegisterAnnouncementRoutes(api, svc)
	RegisterFeedbackRoutes(api, svc)
	registerAdminChannelRoutes(api, svc)
	registerAdminArkPortraitRoutes(api, svc)
	RegisterCanvasShareRoutes(api, svc)
	RegisterAgentRoutes(api, svc)
	RegisterAgentMemoryRoutes(api, svc)
	RegisterChannelModelRoutes(api, svc)
	RegisterBridgeRoutes(api, svc)
	RegisterTaskRoutes(api, svc)
	registerDramaRoutes(api, svc)
	RegisterSiteMetadataRoutes(router, svc)
	return &wp11Fixture{router: router, svc: svc, db: db}
}

func (f *wp11Fixture) request(actor, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if actor != "" {
		cookie := "wp11-" + actor + "-session." + wp11SessionToken
		req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: cookie})
	}
	res := httptest.NewRecorder()
	f.router.ServeHTTP(res, req)
	return res
}

func wp11ResponseMessage(t *testing.T, res *httptest.ResponseRecorder) string {
	t.Helper()
	var payload struct {
		Msg string `json:"msg"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v: %s", err, res.Body.String())
	}
	return payload.Msg
}

// 请求体上限：超限的 JSON 必须在解码前被 MaxBytesReader 截断，且不把解码器原文回显。
func TestWP11JSONBodyLimits(t *testing.T) {
	f := newWP11Fixture(t)
	huge := `{"text":"` + strings.Repeat("a", 1<<20) + `"}`
	for _, tc := range []struct {
		actor, method, path string
	}{
		{"user", http.MethodPost, "/api/announcements/read"},
		{"user", http.MethodPost, "/api/feedbacks"},
		{"admin", http.MethodPost, "/api/admin/channels"},
		{"admin", http.MethodPatch, "/api/admin/channels/ch-1"},
		{"admin", http.MethodPost, "/api/admin/announcements"},
		{"admin", http.MethodPatch, "/api/admin/announcements/an-1"},
		{"admin", http.MethodPost, "/api/admin/banner-announcements"},
		{"admin", http.MethodPut, "/api/admin/banner-announcements/bn-1"},
		{"user", http.MethodPost, "/api/ai/models"},
		{"user", http.MethodPost, "/api/bridge/device-authorizations/approve"},
		{"user", http.MethodPatch, "/api/bridge/devices/dev-1"},
		{"user", http.MethodPost, "/api/bridge/artifacts/upload-intent"},
		{"user", http.MethodPost, "/api/bridge/artifacts/art-1/grant-download"},
		{"user", http.MethodPost, "/api/bridge/session-grants"},
		{"user", http.MethodPost, "/api/bridge/jobs/job-1/cancel"},
		{"user", http.MethodPost, "/api/bridge/jobs/job-1/reconcile"},
	} {
		res := f.request(tc.actor, tc.method, tc.path, huge)
		if res.Code != http.StatusBadRequest && res.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s %s: got %d, want 400/413: %s", tc.method, tc.path, res.Code, res.Body.String())
		}
		if msg := wp11ResponseMessage(t, res); msg != "请求参数格式无效" {
			t.Fatalf("%s %s: msg = %q, want 请求参数格式无效", tc.method, tc.path, msg)
		}
	}
}

// 分页参数错误应返回 400，不能落入 failService 被当成 500。
func TestWP11ArkPortraitPaginationErrorsAreBadRequests(t *testing.T) {
	f := newWP11Fixture(t)
	for _, path := range []string{
		"/api/admin/ark-portraits/groups?page=0",
		"/api/admin/ark-portraits/groups?pageSize=abc",
		"/api/admin/ark-portraits/reviews?page=0",
		"/api/admin/ark-portraits/reviews?pageSize=abc",
	} {
		res := f.request("admin", http.MethodGet, path, "")
		if res.Code != http.StatusBadRequest {
			t.Fatalf("GET %s: got %d, want 400: %s", path, res.Code, res.Body.String())
		}
	}
}

// GET /tasks/:id：记录不存在 404，存储错误走 failService 得到通用 500 文案。
func TestWP11TaskDetailErrorMapping(t *testing.T) {
	f := newWP11Fixture(t)
	res := f.request("user", http.MethodGet, "/api/tasks/missing", "")
	if res.Code != http.StatusNotFound {
		t.Fatalf("missing task: got %d, want 404: %s", res.Code, res.Body.String())
	}
	if err := f.db.Migrator().DropTable(&model.Task{}); err != nil {
		t.Fatalf("drop tasks table: %v", err)
	}
	res = f.request("user", http.MethodGet, "/api/tasks/missing", "")
	if res.Code != http.StatusInternalServerError {
		t.Fatalf("storage error: got %d, want 500: %s", res.Code, res.Body.String())
	}
	body := res.Body.String()
	if strings.Contains(body, "no such table") || strings.Contains(body, "tasks") {
		t.Fatalf("storage error leaked into response: %s", body)
	}
	if msg := wp11ResponseMessage(t, res); msg != internalErrorMessage {
		t.Fatalf("storage error msg = %q, want %q", msg, internalErrorMessage)
	}
}

// 分享状态读取：只有 NotFound 才是 404，存储错误是 500。
func TestWP11CanvasShareErrorMapping(t *testing.T) {
	f := newWP11Fixture(t)
	res := f.request("user", http.MethodGet, "/api/canvas-projects/missing/share", "")
	if res.Code != http.StatusNotFound {
		t.Fatalf("missing canvas: got %d, want 404: %s", res.Code, res.Body.String())
	}
	if err := f.db.Migrator().DropTable(&model.CanvasProject{}); err != nil {
		t.Fatalf("drop canvas_projects table: %v", err)
	}
	res = f.request("user", http.MethodGet, "/api/canvas-projects/missing/share", "")
	if res.Code != http.StatusInternalServerError {
		t.Fatalf("storage error: got %d, want 500: %s", res.Code, res.Body.String())
	}
	if msg := wp11ResponseMessage(t, res); msg != internalErrorMessage {
		t.Fatalf("storage error msg = %q, want %q", msg, internalErrorMessage)
	}
}

// 非法 limit 必须 400，不能静默变默认值。
func TestWP11LimitQueryRejectsInvalidValues(t *testing.T) {
	f := newWP11Fixture(t)
	for _, path := range []string{
		"/api/agent/memories?limit=abc",
		"/api/agent/memories?limit=0",
		"/api/agent/memories?limit=501",
		"/api/bridge/jobs?limit=abc",
		"/api/bridge/artifacts?limit=abc",
	} {
		res := f.request("user", http.MethodGet, path, "")
		if res.Code != http.StatusBadRequest {
			t.Fatalf("GET %s: got %d, want 400: %s", path, res.Code, res.Body.String())
		}
	}
	res := f.request("user", http.MethodGet, "/api/agent/memories?limit=10", "")
	if res.Code != http.StatusOK {
		t.Fatalf("GET /api/agent/memories?limit=10: got %d, want 200: %s", res.Code, res.Body.String())
	}

	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		query   string
		want    int
		wantErr bool
	}{
		{"", 20, false},
		{"?limit=7", 7, false},
		{"?limit=50", 50, false},
		{"?limit=51", 0, true},
		{"?limit=0", 0, true},
		{"?limit=-1", 0, true},
		{"?limit=abc", 0, true},
	} {
		context, _ := gin.CreateTestContext(httptest.NewRecorder())
		context.Request = httptest.NewRequest(http.MethodGet, "/api/x"+tc.query, nil)
		got, err := parseLimitQuery(context, 20, 50)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Fatalf("parseLimitQuery(%q) = %d, %v; want %d, err=%v", tc.query, got, err, tc.want, tc.wantErr)
		}
	}
}

// JSON 解码错误不能回显 Go 结构体字段名 / 类型；decodeAgentJSON 也应统一错误文案。
func TestWP11BindErrorsDoNotEchoDecoderDetails(t *testing.T) {
	f := newWP11Fixture(t)
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPatch, "/api/agent/profile", `{"x":1}`},
		{http.MethodPost, "/api/agent/memories", `{"x":1}`},
		{http.MethodPatch, "/api/agent/profile", `{} {}`},
		{http.MethodPost, "/api/announcements/read", `{"announcementIds":"not-an-array"}`},
		{http.MethodPost, "/api/feedbacks", `{"title":123}`},
	} {
		res := f.request("user", tc.method, tc.path, tc.body)
		if res.Code != http.StatusBadRequest {
			t.Fatalf("%s %s: got %d, want 400: %s", tc.method, tc.path, res.Code, res.Body.String())
		}
		if msg := wp11ResponseMessage(t, res); msg != "请求参数格式无效" {
			t.Fatalf("%s %s: msg = %q, want 请求参数格式无效", tc.method, tc.path, msg)
		}
		body := res.Body.String()
		if strings.Contains(body, "Go struct") || strings.Contains(body, "cannot unmarshal") || strings.Contains(body, "json:") {
			t.Fatalf("%s %s: decoder detail leaked: %s", tc.method, tc.path, body)
		}
	}
}

// 剧情段序号校验统一走 dramaSegmentIndex，错误文案保持不变。
func TestWP11DramaSegmentIndexValidation(t *testing.T) {
	f := newWP11Fixture(t)
	for _, index := range []string{"abc", "-1"} {
		res := f.request("user", http.MethodPatch, "/api/dramas/d1/episodes/e1/segments/"+index, `{}`)
		if res.Code != http.StatusBadRequest {
			t.Fatalf("index %s: got %d, want 400: %s", index, res.Code, res.Body.String())
		}
		if msg := wp11ResponseMessage(t, res); msg != "剧情段序号无效" {
			t.Fatalf("index %s: msg = %q, want 剧情段序号无效", index, msg)
		}
	}
}

// requestPublicOrigin 不能信任 X-Forwarded-Host；配置了公共地址时优先使用配置值。
func TestWP11PublicOriginIgnoresForwardedHost(t *testing.T) {
	t.Setenv("CANVAS_PUBLIC_BASE_URL", "")
	f := newWP11Fixture(t)

	req := httptest.NewRequest(http.MethodGet, "/api/bridge/download/skill.md", nil)
	req.Host = "canvas.example.com"
	req.Header.Set("X-Forwarded-Host", "evil.example")
	req.Header.Set("X-Forwarded-Proto", "https")
	res := httptest.NewRecorder()
	f.router.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("skill.md: got %d: %s", res.Code, res.Body.String())
	}
	if strings.Contains(res.Body.String(), "evil.example") {
		t.Fatalf("X-Forwarded-Host was trusted: %s", res.Body.String())
	}
	if !strings.Contains(res.Body.String(), "https://canvas.example.com") {
		t.Fatalf("expected request host origin, got: %s", res.Body.String())
	}

	t.Setenv("CANVAS_PUBLIC_BASE_URL", "https://public.example.com/")
	context, _ := gin.CreateTestContext(httptest.NewRecorder())
	context.Request = httptest.NewRequest(http.MethodGet, "http://backend.internal:8080/x", nil)
	context.Request.Header.Set("X-Forwarded-Host", "evil.example")
	if got := requestPublicOrigin(context); got != "https://public.example.com" {
		t.Fatalf("requestPublicOrigin with configured base = %q, want https://public.example.com", got)
	}
}

// 未配置公共地址时，非法 X-Forwarded-Proto 不能进入 origin。
func TestWP11RequestOriginRejectsInvalidForwardedScheme(t *testing.T) {
	t.Setenv("CANVAS_PUBLIC_BASE_URL", "")
	context, _ := gin.CreateTestContext(httptest.NewRecorder())
	context.Request = httptest.NewRequest(http.MethodGet, "http://canvas.example.com/x", nil)
	context.Request.Header.Set("X-Forwarded-Proto", "javascript")
	if got := requestOrigin(context); got != "http://canvas.example.com" {
		t.Fatalf("requestOrigin = %q, want http://canvas.example.com", got)
	}
}
