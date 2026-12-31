package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/database"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

// TestTaskSubmissionPreservesServiceErrorSemantics covers the personal POST /tasks
// error projection: quota failures must keep the service status/code/reason instead
// of being flattened to 400 invalid_argument. It also guards the JSON binding error
// (still 400) and the existing team task failService projection.
func TestTaskSubmissionPreservesServiceErrorSemantics(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	db, err := database.Open(database.Config{Driver: "sqlite", DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(database.Models()...); err != nil {
		t.Fatal(err)
	}
	svc := service.New(repository.New(db), dir)
	previous := runtimeService
	ConfigureRuntime(svc)
	t.Cleanup(func() {
		ConfigureRuntime(previous)
		_ = svc.Close()
	})
	policy, err := svc.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	profile, err := json.Marshal(service.DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceOpenAIImage), "image-test"))
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []any{
		&model.SystemSetting{Key: "feature_availability", ValueJSON: `{"imageWorkbenchEnabled":true,"teamsEnabled":true,"creditsEnabled":true}`},
		&model.User{ID: "quota-http-user", Username: "quota-http-user", Email: "quota-http@example.invalid", Role: model.UserRoleUser, Status: model.UserStatusActive},
		&model.AuthSession{ID: "quota-http-session", UserID: "quota-http-user", TokenHash: auth.HashToken("test-token"), ExpiresAt: time.Now().Add(time.Hour)},
		&model.ModelChannel{ID: "image-channel", Scope: model.ChannelScopeSystem, Enabled: true, Name: "图像测试"},
		&model.ChannelModel{ID: "image-cm", ChannelID: "image-channel", ModelKey: "image-test", Capability: "image", Protocol: model.ChannelInterfaceOpenAIImage, CapabilityConfigJSON: string(profile), BillingMode: "fixed_request", UnitPriceMicrocredits: 100, PriceConfigured: true, Enabled: true},
		&model.ChannelModelPriceTier{ID: "image-tier", ChannelModelID: "image-cm", SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 100, PriceConfigured: true, Enabled: true},
		&model.Resource{ID: "full-storage", UserID: "quota-http-user", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "full-storage", Size: kernel.Gigabytes(policy.Resource.StoredFileGB)},
	} {
		if err := db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	router := gin.New()
	api := router.Group("/api")
	RegisterTaskRoutes(api, svc)
	RegisterTeamWorkspaceRoutes(api, svc)
	cookie := &http.Cookie{Name: service.SessionCookieName, Value: "quota-http-session.test-token"}
	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.AddCookie(cookie)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, request)
		return rec
	}
	type failureEnvelope struct {
		Code   int    `json:"code"`
		Reason string `json:"reason"`
		Msg    string `json:"msg"`
	}
	failure := func(rec *httptest.ResponseRecorder) failureEnvelope {
		t.Helper()
		var envelope failureEnvelope
		if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("decode failure envelope: %v: %s", err, rec.Body.String())
		}
		return envelope
	}

	t.Run("storage capacity image task keeps service reason", func(t *testing.T) {
		body, err := json.Marshal(service.CreateTaskRequest{
			Type: "canvas_image", Prompt: "生成一张测试图片",
			Input: map[string]any{
				"mode": "image", "prompt": "生成一张测试图片",
				"config": map[string]any{"channelId": "image-channel", "model": "image-test", "size": "1024x1024", "imageResolution": "1k"},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		rec := post("/api/tasks", string(body))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403: %s", rec.Code, rec.Body.String())
		}
		env := failure(rec)
		if env.Code != service.CodeQuotaExceeded || env.Reason != "storage_capacity_exceeded" {
			t.Fatalf("failure envelope = %+v, body=%s", env, rec.Body.String())
		}
		if !strings.Contains(env.Msg, "账号文件容量已达到") {
			t.Fatalf("message lost storage capacity detail: %s", rec.Body.String())
		}
	})

	t.Run("invalid json body still uses 400 fail", func(t *testing.T) {
		rec := post("/api/tasks", `{"type":`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
		}
		env := failure(rec)
		if env.Code != http.StatusBadRequest || env.Reason != "invalid_argument" {
			t.Fatalf("failure envelope = %+v, body=%s", env, rec.Body.String())
		}
	})

	t.Run("team task path keeps structured service error", func(t *testing.T) {
		rec := post("/api/teams/missing-team/workspace/tasks", `{}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403: %s", rec.Code, rec.Body.String())
		}
		env := failure(rec)
		if env.Code != http.StatusForbidden || env.Reason != "team_access_denied" {
			t.Fatalf("failure envelope = %+v, body=%s", env, rec.Body.String())
		}
	})
}
