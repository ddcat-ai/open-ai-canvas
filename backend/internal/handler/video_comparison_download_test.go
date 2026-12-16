package handler

import (
	"bytes"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/database"
	"yingce/backend/internal/logging"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func TestVideoComparisonFormAndLegacyClients(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	for _, item := range []any{
		&model.User{ID: "owner", Username: "owner", Email: "owner@example.invalid", Role: model.UserRoleUser, Status: model.UserStatusActive},
		&model.AuthSession{ID: "qa", UserID: "owner", TokenHash: auth.HashToken("test"), ExpiresAt: time.Now().Add(time.Hour)},
		&model.SystemSetting{Key: "feature_availability", ValueJSON: "{\"videoWorkbenchEnabled\":true}"},
	} {
		if err := db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	r := gin.New()
	svc := service.New(repository.New(db), t.TempDir())
	RegisterVideoReplicationRoutes(r.Group("/api"), svc)
	const marker = "?downloadId=0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		query, user, expected, site string
		auth                        bool
		want                        int
	}{
		{marker, "owner", "", "", false, 401},
		{marker, "other", "", "", true, 403},
		{marker, "owner", "other", "", true, 403},
		{marker, "owner", "", "cross-site", true, 403},
		{marker, "", "", "", true, 403},
		{"?downloadId=invalid", "owner", "", "", true, 400},
		{marker, "owner", "", "same-origin", true, 404},
		{"", "", "owner", "", true, 404},
	} {
		req := httptest.NewRequest("POST", "/api/video-replication/projects/missing/outputs/out/comparison-download"+tc.query, strings.NewReader("expectedUser="+tc.user))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Canvas-Expected-User", tc.expected)
		req.Header.Set("Sec-Fetch-Site", tc.site)
		if tc.auth {
			req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "qa.test"})
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.want || w.Header().Get("Content-Disposition") != "" || w.Header().Get("Set-Cookie") != "" || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body)
		}
	}
}

func TestVideoComparisonAttachmentAndInterruptedTransfer(t *testing.T) {
	d := comparisonAttachment("商品/复刻\r\n-对比.mp4")
	kind, params, err := mime.ParseMediaType(d)
	if err != nil || kind != "attachment" || params["filename"] != "商品-复刻---对比.mp4" {
		t.Fatal(d, err)
	}
	router := gin.New()
	router.Use(logging.Recovery())
	router.GET("/", func(c *gin.Context) {
		w := &comparisonHTTPWriter{dst: c.Writer, controller: http.NewResponseController(c.Writer)}
		if _, err := w.Write([]byte("first fragment")); err != nil {
			t.Error(err)
		}
		abortComparisonTransfer(w.controller)
	})
	ts := httptest.NewServer(router)
	defer ts.Close()
	r, err := ts.Client().Get(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	data, err := io.ReadAll(r.Body)
	if err == nil || !bytes.Equal(data, []byte("first fragment")) {
		t.Fatalf("expected incomplete transfer, got %q err %v", data, err)
	}
}
