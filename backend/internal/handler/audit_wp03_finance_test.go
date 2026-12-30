package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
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
)

func TestFinanceAdminRoutesRejectOversizedJSONWith413(t *testing.T) {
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
	if err := db.AutoMigrate(
		&model.User{}, &model.AuthSession{}, &model.SystemSetting{}, &model.AdminAuditEvent{},
	); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{ID: "user-1", Username: "user1", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.AuthSession{ID: "sess-1", UserID: "user-1", TokenHash: auth.HashToken("wp03-token"), ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}

	svc := service.New(repository.New(db), t.TempDir())
	t.Cleanup(func() { _ = svc.Close() })
	router := gin.New()
	RegisterFinanceRoutes(router.Group("/api"), svc)

	routes := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPatch, "/api/admin/settings/linuxdo", `{"clientId":"` + strings.Repeat("a", 64<<10) + `"}`},
		{http.MethodPatch, "/api/admin/settings/registration", `{"note":"` + strings.Repeat("a", 64<<10) + `"}`},
		{http.MethodPatch, "/api/admin/settings/credits", `{"note":"` + strings.Repeat("a", 64<<10) + `"}`},
		{http.MethodPatch, "/api/admin/settings/billing-auto-refund", `{"note":"` + strings.Repeat("a", 64<<10) + `"}`},
		{http.MethodPatch, "/api/admin/settings/email", `{"note":"` + strings.Repeat("a", 64<<10) + `"}`},
		{http.MethodPatch, "/api/admin/channels/ch/models/m/enabled", `{"enabled":true,"note":"` + strings.Repeat("a", 64<<10) + `"}`},
		{http.MethodPatch, "/api/admin/channels/ch/models/m/sort", `{"sortOrder":1,"note":"` + strings.Repeat("a", 64<<10) + `"}`},
		{http.MethodPost, "/api/admin/users/user-1/credits/adjust", `{"amountMicrocredits":1,"note":"` + strings.Repeat("a", 64<<10) + `"}`},
		{http.MethodPost, "/api/admin/billing-orders/b-1/resolve", `{"action":"refund","note":"` + strings.Repeat("a", 64<<10) + `"}`},
	}
	for _, tc := range routes {
		t.Run(fmt.Sprintf("%s %s", tc.method, tc.path), func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "sess-1.wp03-token"})
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("oversized body got status %d, want 413 (body=%s)", w.Code, w.Body.String()[:min(200, len(w.Body.String()))])
			}
		})
	}
}
