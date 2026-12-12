package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func TestEcommerceExecutionRegenerateHTTPBoundaries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(database.Models()...); err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{
		&model.User{ID: "regen-owner", Username: "regen-owner", Role: model.UserRoleUser, Status: model.UserStatusActive},
		&model.AuthSession{ID: "regen-session", UserID: "regen-owner", TokenHash: auth.HashToken("regen-token"), ExpiresAt: time.Now().Add(time.Hour)},
	} {
		if err := db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := service.New(repository.New(db), t.TempDir())
	t.Cleanup(func() { _ = svc.Close() })
	previous := runtimeService
	ConfigureRuntime(svc)
	t.Cleanup(func() { ConfigureRuntime(previous) })

	router := gin.New()
	RegisterEcommerceRoutes(router.Group("/api"), svc)

	send := func(body string, authenticated bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/ecommerce/projects/missing-project/execution/regenerate", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if authenticated {
			req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "regen-session.regen-token"})
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		return out
	}

	if out := send(`{"imageId":"img-1","prompt":"test"}`, false); out.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous regenerate status = %d, want 401: %s", out.Code, out.Body.String())
	}
	if out := send(`{invalid`, true); out.Code != http.StatusBadRequest {
		t.Fatalf("invalid json status = %d, want 400: %s", out.Code, out.Body.String())
	}
	// Default feature availability has ecommerce disabled in clean DB -> 403.
	if out := send(`{"imageId":"img-1","prompt":"test"}`, true); out.Code != http.StatusForbidden {
		t.Fatalf("disabled ecommerce regenerate status = %d, want 403: %s", out.Code, out.Body.String())
	}
}
