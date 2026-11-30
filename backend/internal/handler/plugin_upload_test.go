package handler

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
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

func uploadTestPackage(t *testing.T, manifest string) []byte {
	t.Helper()
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	entry, err := archive.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAdminPluginMultipartUpload(t *testing.T) {
	const manifest = `{"apiVersion":"yingce.plugin/v2","id":"upload-fixture","name":"Upload fixture","version":"1.0.0","enabled":true,"contributes":{"providers":[{"id":"upload-fixture","label":"Upload fixture","capabilities":["video"],"scopes":["admin.system-channel"],"videoReferences":{"layout":"images","token":"参考图{n}"},"create":{"method":"POST","path":"/videos"}}]}}`
	const privateMarker = "private-fixture-marker"
	builtin := uploadTestPackage(t, manifest)
	officialDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(officialDir, "upload-fixture.yingce-plugin"), builtin, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CANVAS_OFFICIAL_PLUGIN_DIR", officialDir)
	dir := t.TempDir()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(dir, "plugin.db")})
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
	admin := model.User{ID: "plugin-admin", Username: "plugin-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.AuthSession{ID: "plugin-session", UserID: admin.ID, TokenHash: auth.HashToken("test-token"), ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	svc := service.New(repository.New(db), dir)
	t.Cleanup(func() { _ = svc.Close() })
	router := gin.New()
	RegisterPluginRoutes(router.Group("/api"), svc)

	upload := func(t *testing.T, data []byte, wantStatus int, wantReason string) string {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		file, err := form.CreateFormFile("file", "upload.yingce-plugin")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/plugins", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "plugin-session.test-token"})
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		var envelope struct {
			Code   int
			Reason string
			Msg    string
		}
		if err := json.Unmarshal(out.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		wantCode := wantStatus
		if wantStatus == http.StatusOK {
			wantCode = service.CodeOK
		}
		if out.Code != wantStatus || envelope.Code != wantCode || envelope.Reason != wantReason || envelope.Msg == "" || strings.Contains(out.Body.String(), privateMarker) {
			t.Fatalf("upload status %d, code %d, reason %q, msg %q", out.Code, envelope.Code, envelope.Reason, envelope.Msg)
		}
		return envelope.Msg
	}

	for name, data := range map[string][]byte{
		"empty": nil, "invalid zip": []byte(privateMarker),
		"malformed manifest": uploadTestPackage(t, `{"`+privateMarker+`":`),
		"unsupported schema": uploadTestPackage(t, strings.Replace(manifest, "yingce.plugin/v2", privateMarker, 1)),
	} {
		t.Run(name, func(t *testing.T) { upload(t, data, http.StatusBadRequest, "invalid_argument") })
	}
	invalidLayout := strings.ReplaceAll(strings.Replace(manifest, `"layout":"images"`, `"layout":"unknown"`, 1), "upload-fixture", privateMarker)
	if msg := upload(t, uploadTestPackage(t, invalidLayout), http.StatusBadRequest, "invalid_argument"); !strings.Contains(msg, "videoReferences") {
		t.Fatalf("unsupported reference layout message = %q", msg)
	}
	upload(t, builtin, http.StatusOK, "")
	upload(t, uploadTestPackage(t, strings.Replace(manifest, "1.0.0", "2.0.0", 1)), http.StatusConflict, "conflict")
	upload(t, uploadTestPackage(t, manifest+"\n"), http.StatusConflict, "conflict")
	for _, table := range []any{&model.PluginPlatformState{}, &model.AdminAuditEvent{}} {
		var count int64
		if err := db.Model(table).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("unexpected writes to %T: count=%d err=%v", table, count, err)
		}
	}
	active, _, err := svc.PluginPackage("upload-fixture")
	if err != nil || !bytes.Equal(active, builtin) {
		t.Fatalf("registered built-in package changed: %v", err)
	}
	custom := strings.ReplaceAll(manifest, "upload-fixture", "uploaded-request")
	upload(t, uploadTestPackage(t, custom), http.StatusOK, "")
	upload(t, uploadTestPackage(t, custom+"\n"), http.StatusConflict, "conflict")
}
