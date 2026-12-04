package handler

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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

func TestEcommerceTextDetectionHTTP(t *testing.T) {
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
	if err := db.AutoMigrate(&model.User{}, &model.AuthSession{}, &model.SystemSetting{}, &model.Resource{}); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 32, 32))); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "resources"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "resources", "test.png"), picture.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	for _, item := range []any{
		&model.User{ID: "owner", Username: "owner", Role: model.UserRoleUser, Status: model.UserStatusActive},
		&model.AuthSession{ID: "ocr-session", UserID: "owner", TokenHash: auth.HashToken("test-token"), ExpiresAt: time.Now().Add(time.Hour)},
		&model.SystemSetting{Key: "feature_availability", ValueJSON: `{"ecommerceEnabled":true}`},
		&model.Resource{ID: "owned", UserID: "owner", Kind: "image", Provider: "local", ObjectKey: "test.png", Status: model.ResourceStatusReady, Size: int64(picture.Len())},
		&model.Resource{ID: "foreign", UserID: "other", Kind: "image", Provider: "local", ObjectKey: "foreign.png", Status: model.ResourceStatusReady},
	} {
		if err := db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := service.New(repository.New(db), dataDir)
	t.Cleanup(func() { _ = svc.Close() })
	router := gin.New()
	RegisterEcommerceRoutes(router.Group("/api"), svc)
	call := func(body string, authenticated bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/ecommerce/detail/text-detection", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if authenticated {
			req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "ocr-session.test-token"})
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		return out
	}
	t.Run("native recognizer", func(t *testing.T) {
		if _, err := exec.LookPath("tesseract"); err != nil {
			t.Skip("tesseract not installed")
		}
		out := call(`{"resourceId":"owned"}`, true)
		if out.Code != http.StatusOK || !strings.Contains(out.Body.String(), `"width":32,"height":32,"regions":[]`) {
			t.Fatalf("blank image returned %d %s", out.Code, out.Body.String())
		}
	})
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		body          string
		authenticated bool
		status        int
		reason        string
	}{
		{`{"resourceId":"owned"}`, false, 401, ""},
		{`{}`, true, 400, ""},
		{`{"resourceId":"foreign"}`, true, 404, ""},
		{`{"resourceId":"absent"}`, true, 404, ""},
		{`{"resourceId":"owned"}`, true, 503, `"reason":"OCR_UNAVAILABLE"`},
	} {
		out := call(tc.body, tc.authenticated)
		if out.Code != tc.status || !strings.Contains(out.Body.String(), tc.reason) {
			t.Fatalf("%+v returned %d %s", tc, out.Code, out.Body.String())
		}
	}
}
