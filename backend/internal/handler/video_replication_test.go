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
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func TestVideoReplicationHTTPAuthenticationAndOwnership(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	for _, item := range []any{
		&model.SystemSetting{Key: "feature_availability", ValueJSON: `{"ecommerceEnabled":true,"videoWorkbenchEnabled":true,"ecommerceVideoEnabled":true}`},
		&model.User{ID: "video-user", Username: "video-user", Role: model.UserRoleUser, Status: model.UserStatusActive},
		&model.AuthSession{ID: "video-session", UserID: "video-user", TokenHash: auth.HashToken("http-test"), ExpiresAt: time.Now().Add(time.Hour)},
		&model.VideoReplicationProject{ID: "foreign-video", UserID: "other", Title: "private project", Status: model.VideoReplicationStatusDraft},
	} {
		if err := db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := service.New(repository.New(db), t.TempDir())
	router := gin.New()
	RegisterVideoReplicationRoutes(router.Group("/api"), svc)
	RegisterVideoReplicationAdminRoutes(router.Group("/api"), svc)
	for _, tc := range []struct {
		method, path string
		loggedIn     bool
		status       int
	}{
		{"GET", "/api/video-replication/projects", false, 401},
		{"POST", "/api/video-replication/projects", false, 401},
		{"PATCH", "/api/video-replication/projects/foreign-video/viral", false, 401},
		{"POST", "/api/video-replication/projects/foreign-video/viral-analyze", false, 401},
		{"POST", "/api/video-replication/projects/foreign-video/viral-preview", false, 401},
		{"POST", "/api/video-replication/projects/foreign-video/viral-generate", false, 401},
		{"PATCH", "/api/video-replication/projects/foreign-video/viral", true, 404},
		{"POST", "/api/video-replication/projects/foreign-video/viral-preview", true, 404},
		{"GET", "/api/admin/video-replication", true, 403},
		{"PUT", "/api/admin/video-replication", true, 403},
		{"GET", "/api/admin/video-replication/projects/foreign-video", true, 403},
		{"GET", "/api/video-replication/projects/foreign-video", true, 404},
		{"DELETE", "/api/video-replication/projects/foreign-video", true, 404},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			if tc.loggedIn {
				req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "video-session.http-test"})
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != tc.status {
				t.Fatalf("got %d want %d: %s", response.Code, tc.status, response.Body.String())
			}
			var body struct {
				Code int `json:"code"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Code == 0 {
				t.Fatalf("invalid error envelope: %s", response.Body.String())
			}
		})
	}
	var count int64
	if err := db.Model(&model.VideoReplicationProject{}).Where("id = ?", "foreign-video").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("foreign project mutated: %d %v", count, err)
	}
}
