package handler

import (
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

func TestVideoReplicationIdentificationRoute(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	defer sqlDB.Close()
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	for _, item := range []any{
		&model.User{ID: "owner", Username: "owner", Role: model.UserRoleUser, Status: model.UserStatusActive},
		&model.AuthSession{ID: "ident", UserID: "owner", TokenHash: auth.HashToken("test"), ExpiresAt: time.Now().Add(time.Hour)},
		&model.SystemSetting{Key: "feature_availability", ValueJSON: `{"ecommerceEnabled":true,"ecommerceVideoEnabled":true,"videoWorkbenchEnabled":true}`},
		&model.Resource{ID: "foreign", UserID: "other", Kind: "image", Status: model.ResourceStatusReady, MimeType: "image/jpeg", Provider: "local"},
	} {
		if err := db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := service.New(repository.New(db), t.TempDir())
	defer svc.Close()
	old := runtimeService
	ConfigureRuntime(svc)
	defer ConfigureRuntime(old)
	r := gin.New()
	RegisterVideoReplicationRoutes(r.Group("/api"), svc)
	post := func(user, body string, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/video-replication/product-identification", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if user != "" {
			req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "ident.test"})
			req.Header.Set("X-Canvas-Expected-User", user)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%d expected %d: %s", w.Code, want, w.Body)
		}
	}
	const request = `{"kind":"product","resourceId":"foreign","apparel":true}`
	post("", request, 401)
	post("other", request, 403)
	post("owner", `{"kind":"source","resourceId":"foreign","prompt":"不应接受"}`, 400)
	for range 11 {
		post("owner", request, 404)
	}
	post("owner", request, 429)
}
