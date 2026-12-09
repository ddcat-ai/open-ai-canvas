package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"

	_ "modernc.org/sqlite"
)

// TestAgentRuntimeHTTPAdminOnlyAndConfigRoundTrip 断言管理端 Agent 运行时接口：
// 只有管理员能读写；清单列出全部候选（含未接入候选）；非法配置给可读错误；
// 合法配置落库并在清单里回显。
func TestAgentRuntimeHTTPAdminOnlyAndConfigRoundTrip(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: "file:agent-runtime-routes?mode=memory&cache=shared"}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.User{}, &model.AuthSession{}, &model.ModelChannel{}, &model.ChannelModel{}, &model.ChannelModelPriceTier{}, &model.AgentRuntimeConfig{}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"admin", "user"} {
		role := model.UserRoleUser
		if id == "admin" {
			role = model.UserRoleAdmin
		}
		db.Create(&model.User{ID: id, Username: id, Email: id + "@example.invalid", Role: role, Status: model.UserStatusActive})
		db.Create(&model.AuthSession{ID: id, UserID: id, TokenHash: auth.HashToken("fixture-session"), ExpiresAt: time.Now().Add(time.Hour)})
	}
	db.Create(&model.ModelChannel{ID: "CHANNEL_000001", UserID: "admin", Scope: model.ChannelScopeSystem, Enabled: true, Name: "主渠道", BaseURL: "https://example.invalid/v1", APIKey: "key", APIFormat: "openai", ModelsJSON: `[]`})
	db.Create(&model.ChannelModel{ID: "CM_1", ChannelID: "CHANNEL_000001", ModelKey: "glm-5", DisplayName: "GLM 5", Enabled: true})
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, ".settings-key"), []byte("0123456789abcdef0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := service.New(repository.New(db), dataDir)
	previousRuntime := runtimeService
	runtimeService = svc
	t.Cleanup(func() { runtimeService = previousRuntime })
	router := gin.New()
	group := router.Group("/api")
	registerAdminAgentRuntimeRoutes(group, svc)
	call := func(actor, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if actor != "" {
			req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: actor + ".fixture-session"})
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}

	for _, spec := range []struct {
		actor string
		want  int
	}{{"", http.StatusUnauthorized}, {"user", http.StatusForbidden}} {
		if res := call(spec.actor, http.MethodGet, "/admin/agent-runtimes", ""); res.Code != spec.want {
			t.Fatalf("清单接口鉴权 %s: %d（%s）", spec.actor, res.Code, res.Body.String())
		}
		if res := call(spec.actor, http.MethodPatch, "/admin/agent-runtimes/dramagon", "{}"); res.Code != spec.want {
			t.Fatalf("配置接口鉴权 %s: %d（%s）", spec.actor, res.Code, res.Body.String())
		}
	}

	res := call("admin", http.MethodGet, "/admin/agent-runtimes", "")
	if res.Code != http.StatusOK {
		t.Fatal(res.Body.String())
	}
	var list struct {
		Data struct {
			Runtimes []struct {
				Key         string   `json:"key"`
				Type        string   `json:"type"`
				Integration string   `json:"integration"`
				Status      string   `json:"status"`
				Reason      string   `json:"reason"`
				Allowed     []string `json:"allowedModelKeys"`
			} `json:"runtimes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	byKey := map[string]int{}
	for index, item := range list.Data.Runtimes {
		byKey[item.Key] = index
	}
	for _, key := range []string{"dramagon", "dsh", "codex", "claude-code"} {
		if _, ok := byKey[key]; !ok {
			t.Fatalf("清单缺少执行 Agent %q：%s", key, res.Body.String())
		}
	}
	if list.Data.Runtimes[byKey["codex"]].Integration != "pending" {
		t.Fatalf("codex 接入状态不对：%s", res.Body.String())
	}
	if list.Data.Runtimes[byKey["dramagon"]].Type != "builtin" {
		t.Fatalf("dramagon 类型不对：%s", res.Body.String())
	}
	if list.Data.Runtimes[byKey["codex"]].Allowed == nil {
		t.Fatalf("允许模型范围必须序列化成数组：%s", res.Body.String())
	}

	// 非法配置：模型不属于该渠道 → 400 + 可读原因。
	res = call("admin", http.MethodPatch, "/admin/agent-runtimes/dramagon", `{"channelId":"CHANNEL_000001","defaultModelKey":"gpt-5"}`)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("非法模型应返回 400：%d %s", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), "不属于渠道") {
		t.Fatalf("非法模型的原因不可读：%s", res.Body.String())
	}

	// 合法配置：落库并回显。
	res = call("admin", http.MethodPatch, "/admin/agent-runtimes/dramagon", `{"enabled":true,"channelId":"CHANNEL_000001","defaultModelKey":"glm-5","allowedModelKeys":["glm-5"]}`)
	if res.Code != http.StatusOK {
		t.Fatalf("合法配置应返回 200：%d %s", res.Code, res.Body.String())
	}
	var patched struct {
		Data struct {
			Runtime struct {
				Key             string   `json:"key"`
				Status          string   `json:"status"`
				DefaultModelKey string   `json:"defaultModelKey"`
				Allowed         []string `json:"allowedModelKeys"`
			} `json:"runtime"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &patched); err != nil {
		t.Fatal(err)
	}
	if patched.Data.Runtime.DefaultModelKey != "glm-5" || len(patched.Data.Runtime.Allowed) != 1 {
		t.Fatalf("配置回显不对：%s", res.Body.String())
	}
	if patched.Data.Runtime.Status != "available" {
		t.Fatalf("配置齐备的 dramagon 状态 = %q（%s）", patched.Data.Runtime.Status, res.Body.String())
	}
	res = call("admin", http.MethodGet, "/admin/agent-runtimes", "")
	if !strings.Contains(res.Body.String(), `"defaultModelKey":"glm-5"`) {
		t.Fatalf("清单没有回显落库的配置：%s", res.Body.String())
	}
}
