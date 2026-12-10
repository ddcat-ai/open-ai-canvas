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
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func TestViralPreparationDoesNotConsumeGenerationRateBudget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:viral-prepare-rate-%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	user := model.User{ID: "prepare-rate-user", Username: "prepare-rate-user", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.AuthSession{ID: "prepare-rate-session", UserID: user.ID, TokenHash: auth.HashToken("test-token"), ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	svc := service.New(repository.New(db), t.TempDir())
	previous := runtimeService
	runtimeService = svc
	t.Cleanup(func() { runtimeService = previous })
	router := gin.New()
	RegisterVideoReplicationRoutes(router.Group("/api"), svc)
	request := func(action string, authenticated bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/video-replication/projects/fixture/"+action, strings.NewReader("{"))
		req.Header.Set("Content-Type", "application/json")
		if authenticated {
			req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "prepare-rate-session.test-token"})
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	if rec := request("viral-prepare", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous prepare: %d %s", rec.Code, rec.Body.String())
	}
	policy, err := svc.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < policy.Request.TaskCreatePerMinute+1; i++ {
		if rec := request("viral-prepare", true); rec.Code != http.StatusBadRequest {
			t.Fatalf("prepare %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	for i := 0; i < policy.Request.TaskCreatePerMinute; i++ {
		if rec := request("viral-generate", true); rec.Code != http.StatusBadRequest {
			t.Fatalf("prepare consumed generation quota at %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	if rec := request("viral-generate", true); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("generation rate protection lost: %d %s", rec.Code, rec.Body.String())
	}
}
