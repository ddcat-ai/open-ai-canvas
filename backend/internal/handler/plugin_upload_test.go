package handler

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

const pluginUploadOfficialID = "official-upload-fixture"

type pluginUploadFixture struct {
	router *gin.Engine
	db     *gorm.DB
	svc    *service.Service
	dir    string
}

func newPluginUploadFixture(t *testing.T) *pluginUploadFixture {
	t.Helper()
	official := pluginUploadPackage(t, map[string][]byte{
		"manifest.json": pluginUploadManifest(pluginUploadOfficialID, "1.0.0"),
	})
	return newPluginUploadFixtureWithOfficial(t, official)
}

func newPluginUploadFixtureWithOfficial(t *testing.T, official []byte) *pluginUploadFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	officialDir := filepath.Join(dir, "official")
	if err := os.MkdirAll(officialDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(officialDir, "official.yingce-plugin"), official, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CANVAS_OFFICIAL_PLUGIN_DIR", officialDir)
	t.Setenv("REDIS_URL", "")
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "fixture.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.AuthSession{}, &model.PluginPlatformState{}, &model.UserPluginState{}, &model.AdminAuditEvent{}, &model.ModelChannel{}, &model.SystemSetting{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	user := model.User{ID: "plugin-upload-admin", Username: "plugin-upload-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	session := model.AuthSession{ID: "plugin-upload-session", UserID: user.ID, TokenHash: auth.HashToken("fixture-token"), ExpiresAt: time.Now().Add(time.Hour)}
	if err := db.Create(&session).Error; err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(dir, "data")
	svc := service.New(repository.New(db), dataDir)
	t.Cleanup(func() { _ = svc.Close() })
	if err := svc.ValidateRuntime(); err != nil {
		t.Fatalf("fixture runtime: %v", err)
	}
	loadedOfficial := false
	for _, plugin := range svc.Plugins() {
		if plugin.Manifest.ID == pluginUploadOfficialID && plugin.Source == service.PluginOriginOfficial {
			loadedOfficial = true
		}
	}
	if !loadedOfficial {
		t.Fatal("fixture official plugin was not initialized")
	}
	router := gin.New()
	RegisterPluginRoutes(router.Group("/api"), svc)
	return &pluginUploadFixture{router: router, db: db, svc: svc, dir: dataDir}
}

func pluginUploadManifest(id, version string) []byte {
	return []byte(fmt.Sprintf(`{"apiVersion":"yingce.plugin/v1","id":%q,"version":%q,"name":"Upload regression","author":"Test","contributes":{"providers":[{"id":%q,"label":"Upload regression","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/tasks","fields":{"prompt":"request.prompt"}},"response":{"statusPaths":["status"]}}]}}`, id, version, id))
}

func pluginUploadPackage(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var data bytes.Buffer
	writer := zip.NewWriter(&data)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(files[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func (fixture *pluginUploadFixture) upload(t *testing.T, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", "fixture.yingce-plugin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/plugins", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	request.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "plugin-upload-session.fixture-token"})
	response := httptest.NewRecorder()
	fixture.router.ServeHTTP(response, request)
	return response
}

func TestPluginUploadHTTPClassifiesInvalidPackages(t *testing.T) {
	fixture := newPluginUploadFixture(t)
	beforePlugins, err := json.Marshal(fixture.svc.Plugins())
	if err != nil {
		t.Fatal(err)
	}
	beforePackage, _, err := fixture.svc.PluginPackage(pluginUploadOfficialID)
	if err != nil {
		t.Fatal(err)
	}
	const privateMarker = "private-upload-fixture-marker"
	missingEntry := []byte(`{"apiVersion":"yingce.plugin/v1","id":"missing-web-entry","version":"1.0.0","name":"Missing entry","entry":"web/` + privateMarker + `.js","runtime":{"web":"sandbox"},"contributes":{"commands":[{"id":"missing-web-entry/open","label":"Open"}]}}`)
	hostRuntime := []byte(`{"apiVersion":"yingce.plugin/v1","id":"uploaded-host-runtime","version":"1.0.0","name":"Uploaded host runtime","runtime":{"backend":"host:untrusted-payment"},"contributes":{"paymentProviders":[{"id":"untrusted-payment","label":"Untrusted Payment","icon":"brand:untrusted","checkoutMode":"redirect","expiryPolicy":{"defaultMinutes":30,"minMinutes":5,"maxMinutes":1440}}]}}`)
	invalidLayout := []byte(`{"apiVersion":"yingce.plugin/v2","id":"` + privateMarker + `","name":"Upload fixture","version":"1.0.0","contributes":{"providers":[{"id":"` + privateMarker + `","label":"Upload fixture","capabilities":["video"],"scopes":["admin.system-channel"],"videoReferences":{"layout":"unknown","token":"参考图{n}"},"create":{"method":"POST","path":"/videos"}}]}}`)
	for _, tt := range []struct {
		name   string
		data   []byte
		status int
		detail string
	}{
		{"empty", nil, http.StatusBadRequest, "插件包为空"},
		{"bad zip", []byte(privateMarker), http.StatusBadRequest, "无法读取插件 ZIP 包"},
		{"malformed manifest", pluginUploadPackage(t, map[string][]byte{"manifest.json": []byte(`{"` + privateMarker + `":`)}), http.StatusBadRequest, "manifest.json"},
		{"unsupported schema", pluginUploadPackage(t, map[string][]byte{"manifest.json": bytes.Replace(pluginUploadManifest("upload-fixture", "1.0.0"), []byte("yingce.plugin/v1"), []byte(privateMarker), 1)}), http.StatusBadRequest, "manifest.json"},
		{"unsupported reference layout", pluginUploadPackage(t, map[string][]byte{"manifest.json": invalidLayout}), http.StatusBadRequest, "videoReferences"},
		{"missing manifest", pluginUploadPackage(t, map[string][]byte{"README.md": []byte("No manifest")}), http.StatusBadRequest, "manifest.json"},
		{"missing web entry", pluginUploadPackage(t, map[string][]byte{"manifest.json": missingEntry}), http.StatusBadRequest, "manifest.json"},
		{"host runtime", pluginUploadPackage(t, map[string][]byte{"manifest.json": hostRuntime}), http.StatusBadRequest, "宿主内置执行器"},
		{"reserved application ID", pluginUploadPackage(t, map[string][]byte{"manifest.json": pluginUploadManifest("prompt-optimizer", "1.0.0")}), http.StatusConflict, "官方应用保留"},
		{"reserved payment ID", pluginUploadPackage(t, map[string][]byte{"manifest.json": pluginUploadManifest("official-payment-wechat-native", "1.0.0")}), http.StatusConflict, "系统支付插件保留"},
		{"official same version with different contents", pluginUploadPackage(t, map[string][]byte{"manifest.json": pluginUploadManifest(pluginUploadOfficialID, "1.0.0"), "README.md": []byte("Different package")}), http.StatusConflict, "内置插件不能通过上传覆盖"},
		{"official protocol overwrite", pluginUploadPackage(t, map[string][]byte{"manifest.json": pluginUploadManifest(pluginUploadOfficialID, "2.0.0")}), http.StatusConflict, "内置插件不能通过上传覆盖"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			response := fixture.upload(t, tt.data)
			envelope := decodeFailureEnvelope(t, response)
			if response.Code != tt.status || envelope.Code != tt.status || envelope.Msg == internalErrorMessage ||
				!strings.Contains(envelope.Msg, tt.detail) || strings.Contains(response.Body.String(), privateMarker) {
				t.Fatalf("upload failure: status=%d want=%d body=%s", response.Code, tt.status, response.Body.String())
			}
			wantReason := "invalid_argument"
			if tt.status == http.StatusConflict {
				wantReason = "conflict"
			}
			if envelope.Reason != wantReason {
				t.Fatalf("upload reason = %q want %q", envelope.Reason, wantReason)
			}
			afterPlugins, err := json.Marshal(fixture.svc.Plugins())
			if err != nil || !bytes.Equal(afterPlugins, beforePlugins) {
				t.Fatalf("rejected upload changed plugin list: %v", err)
			}
			afterPackage, _, err := fixture.svc.PluginPackage(pluginUploadOfficialID)
			if err != nil || !bytes.Equal(afterPackage, beforePackage) {
				t.Fatalf("rejected upload changed official package: %v", err)
			}
		})
	}
}

func (fixture *pluginUploadFixture) snapshot(t *testing.T) []byte {
	t.Helper()
	tables := make(map[string][]map[string]any)
	for _, table := range []string{"plugin_platform_states", "user_plugin_states", "admin_audit_events", "model_channels", "system_settings"} {
		var rows []map[string]any
		if err := fixture.db.Table(table).Order("rowid").Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		tables[table] = rows
	}
	type fileSnapshot struct {
		Data     []byte
		Modified time.Time
	}
	files := make(map[string]fileSnapshot)
	err := filepath.WalkDir(fixture.dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(fixture.dir, path)
		if err != nil {
			return err
		}
		files[relative] = fileSnapshot{Data: data, Modified: info.ModTime()}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := json.Marshal(struct {
		Plugins []service.PluginView
		Tables  map[string][]map[string]any
		Files   map[string]fileSnapshot
	}{Plugins: fixture.svc.Plugins(), Tables: tables, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func TestPluginUploadHTTPDuplicateOfficialPackageIsReadOnly(t *testing.T) {
	for _, tt := range []struct {
		name      string
		enabled   bool
		available bool
	}{
		{"enabled", true, true},
		{"globally disabled", false, false},
		{"platform unavailable", true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newPluginUploadFixture(t)
			if !tt.enabled {
				if _, err := fixture.svc.SetPluginEnabled(pluginUploadOfficialID, false); err != nil {
					t.Fatal(err)
				}
			}
			now := time.Date(2025, time.January, 2, 3, 4, 5, 0, time.UTC)
			for _, value := range []any{
				&model.PluginPlatformState{PluginID: pluginUploadOfficialID, Available: tt.available, UpdatedBy: "previous-admin", CreatedAt: now, UpdatedAt: now},
				&model.UserPluginState{ID: "previous-user-state", UserID: "previous-user", PluginID: pluginUploadOfficialID, Enabled: false, CreatedAt: now, UpdatedAt: now},
				&model.AdminAuditEvent{ID: "previous-audit", ActorUserID: "previous-admin", Action: "plugin.availability.update", TargetType: "plugin", TargetID: pluginUploadOfficialID, Summary: "Previous setting", MetadataJSON: `{"available":false}`, CreatedAt: now},
				&model.ModelChannel{ID: "configured-channel", Scope: model.ChannelScopeSystem, Name: "Configured channel", APIFormat: pluginUploadOfficialID, APIKey: "fixture-key", BaseURL: "https://fixture.invalid", HeadersJSON: `{"Fixture":"preserve"}`, ModelsJSON: `["configured-model"]`, CreatedAt: now, UpdatedAt: now},
				&model.SystemSetting{Key: "plugin-upload-fixture", ValueJSON: `{"setting":"preserve"}`, UpdatedBy: "previous-admin", CreatedAt: now, UpdatedAt: now},
			} {
				if err := fixture.db.Create(value).Error; err != nil {
					t.Fatal(err)
				}
			}
			for _, table := range []string{"plugin_platform_states", "admin_audit_events"} {
				statement := fmt.Sprintf("CREATE TRIGGER fail_duplicate_upload_%s BEFORE INSERT ON %s BEGIN SELECT RAISE(ABORT, 'duplicate upload must not write'); END", table, table)
				if err := fixture.db.Exec(statement).Error; err != nil {
					t.Fatal(err)
				}
			}
			data, _, err := fixture.svc.PluginPackage(pluginUploadOfficialID)
			if err != nil {
				t.Fatal(err)
			}
			var expected service.PluginView
			for _, plugin := range fixture.svc.Plugins() {
				if plugin.Manifest.ID == pluginUploadOfficialID {
					expected = plugin
				}
			}
			before := fixture.snapshot(t)
			for attempt := 0; attempt < 2; attempt++ {
				response := fixture.upload(t, data)
				var envelope struct {
					Code int `json:"code"`
					Data struct {
						Plugin struct {
							service.PluginView
							AlreadyInstalled bool `json:"alreadyInstalled"`
						} `json:"plugin"`
					} `json:"data"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
					t.Fatal(err)
				}
				if response.Code != http.StatusOK || envelope.Code != 0 || !envelope.Data.Plugin.AlreadyInstalled {
					t.Fatalf("duplicate official upload: status=%d body=%s", response.Code, response.Body.String())
				}
				gotJSON, err := json.Marshal(envelope.Data.Plugin.PluginView)
				if err != nil {
					t.Fatal(err)
				}
				expectedJSON, err := json.Marshal(expected)
				if err != nil || !bytes.Equal(gotJSON, expectedJSON) {
					t.Fatalf("duplicate upload did not return the existing view: %v", err)
				}
				if !bytes.Equal(before, fixture.snapshot(t)) {
					t.Fatal("duplicate official upload changed plugin files, timestamps, states, configuration, or audit history")
				}
			}
		})
	}
}

func TestPluginUploadHTTPDuplicateOfficialPackageRequiresValidCache(t *testing.T) {
	for _, damage := range []string{"missing", "corrupt"} {
		t.Run(damage, func(t *testing.T) {
			fixture := newPluginUploadFixture(t)
			data, _, err := fixture.svc.PluginPackage(pluginUploadOfficialID)
			if err != nil {
				t.Fatal(err)
			}
			packagePath := filepath.Join(fixture.dir, "plugin-packages", fmt.Sprintf("%x.yingce-plugin", sha256.Sum256(data)))
			if damage == "missing" {
				if err := os.Remove(packagePath); err != nil {
					t.Fatal(err)
				}
			} else {
				corrupt := append([]byte(nil), data...)
				corrupt[len(corrupt)-1] ^= 1
				if err := os.WriteFile(packagePath, corrupt, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := fixture.snapshot(t)
			response := fixture.upload(t, data)
			envelope := decodeFailureEnvelope(t, response)
			if response.Code != http.StatusInternalServerError || envelope.Msg != internalErrorMessage || envelope.Reason != "internal" ||
				strings.Contains(response.Body.String(), fixture.dir) || strings.Contains(response.Body.String(), "plugin-packages") {
				t.Fatalf("private cache failure: status=%d body=%s", response.Code, response.Body.String())
			}
			if !bytes.Equal(before, fixture.snapshot(t)) {
				t.Fatal("duplicate upload silently repaired or changed an invalid cache")
			}
		})
	}
}

func TestPluginUploadHTTPDuplicateInvalidOfficialPackageStaysRejected(t *testing.T) {
	var manifest map[string]any
	if err := json.Unmarshal(pluginUploadManifest(pluginUploadOfficialID, "1.0.0"), &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["contributes"].(map[string]any)["smsProviders"] = []map[string]string{{"id": "untrusted-sms", "label": "Untrusted SMS"}}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	data := pluginUploadPackage(t, map[string][]byte{"manifest.json": raw})
	fixture := newPluginUploadFixtureWithOfficial(t, data)
	foundInvalid := false
	for _, plugin := range fixture.svc.Plugins() {
		if plugin.Manifest.ID == pluginUploadOfficialID {
			foundInvalid = plugin.Status == "invalid"
		}
	}
	if !foundInvalid {
		t.Fatal("fixture plugin must already be invalid")
	}
	before := fixture.snapshot(t)
	response := fixture.upload(t, data)
	envelope := decodeFailureEnvelope(t, response)
	if response.Code != http.StatusConflict || envelope.Reason != "conflict" {
		t.Fatalf("invalid official package upload: status=%d body=%s", response.Code, response.Body.String())
	}
	if !bytes.Equal(before, fixture.snapshot(t)) {
		t.Fatal("invalid official package changed after rejected upload")
	}
}

func TestPluginUploadHTTPDuplicateDisabledPaymentPackageStaysRejected(t *testing.T) {
	manifest := []byte(`{"apiVersion":"yingce.plugin/v1","id":"official-upload-fixture","version":"1.0.0","name":"Disabled payment fixture","enabled":false,"runtime":{"backend":"trusted-backend"},"contributes":{"paymentProviders":[{"id":"disabled-payment","label":"Disabled Payment","icon":"brand:fixture","checkoutMode":"redirect","expiryPolicy":{"defaultMinutes":30,"minMinutes":5,"maxMinutes":1440}}]}}`)
	data := pluginUploadPackage(t, map[string][]byte{"manifest.json": manifest})
	fixture := newPluginUploadFixtureWithOfficial(t, data)
	foundDisabled := false
	for _, plugin := range fixture.svc.Plugins() {
		if plugin.Manifest.ID == pluginUploadOfficialID {
			foundDisabled = plugin.Status == "disabled" && len(plugin.Manifest.Contributes.PaymentProviders) > 0
		}
	}
	if !foundDisabled {
		t.Fatal("fixture payment plugin must already be disabled")
	}
	before := fixture.snapshot(t)
	response := fixture.upload(t, data)
	envelope := decodeFailureEnvelope(t, response)
	if response.Code != http.StatusConflict || envelope.Reason != "conflict" {
		t.Fatalf("disabled payment package upload: status=%d body=%s", response.Code, response.Body.String())
	}
	if !bytes.Equal(before, fixture.snapshot(t)) {
		t.Fatal("disabled payment package changed after rejected upload")
	}
}

func TestPluginUploadHTTPInstallsAndUpdatesCustomPlugin(t *testing.T) {
	fixture := newPluginUploadFixture(t)
	for _, version := range []string{"1.0.0", "2.0.0"} {
		data := pluginUploadPackage(t, map[string][]byte{"manifest.json": pluginUploadManifest("custom-upload-fixture", version)})
		response := fixture.upload(t, data)
		var envelope struct {
			Code int `json:"code"`
			Data struct {
				Plugin service.PluginView `json:"plugin"`
			} `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusOK || envelope.Code != 0 || envelope.Data.Plugin.Manifest.Version != version || envelope.Data.Plugin.Status != "enabled" ||
			envelope.Data.Plugin.AlreadyInstalled || strings.Contains(response.Body.String(), `"alreadyInstalled"`) {
			t.Fatalf("install %s: status=%d body=%s", version, response.Code, response.Body.String())
		}
		modified := pluginUploadPackage(t, map[string][]byte{
			"manifest.json": pluginUploadManifest("custom-upload-fixture", version),
			"README.md":     []byte("Different package"),
		})
		response = fixture.upload(t, modified)
		failure := decodeFailureEnvelope(t, response)
		if response.Code != http.StatusConflict || failure.Code != http.StatusConflict || failure.Reason != "conflict" {
			t.Fatalf("upload different package for %s: status=%d body=%s", version, response.Code, response.Body.String())
		}
		stored, _, err := fixture.svc.PluginPackage("custom-upload-fixture")
		if err != nil || !bytes.Equal(stored, data) {
			t.Fatalf("installed package differs after %s: %v", version, err)
		}
	}
	var state model.PluginPlatformState
	if err := fixture.db.First(&state, "plugin_id = ?", "custom-upload-fixture").Error; err != nil || !state.Available {
		t.Fatalf("installed platform state: %#v err=%v", state, err)
	}
}

func TestPluginUploadHTTPKeepsStorageFailuresPrivate(t *testing.T) {
	fixture := newPluginUploadFixture(t)
	packageDir := filepath.Join(fixture.dir, "plugin-packages")
	if err := os.Rename(packageDir, filepath.Join(fixture.dir, "plugin-packages-retained")); err != nil {
		t.Fatal(err)
	}
	// A file at the expected directory path forces I/O failure on every platform.
	if err := os.WriteFile(packageDir, []byte("private-upload-path-sentinel"), 0o600); err != nil {
		t.Fatal(err)
	}
	data := pluginUploadPackage(t, map[string][]byte{"manifest.json": pluginUploadManifest("storage-failure-fixture", "1.0.0")})
	response := fixture.upload(t, data)
	envelope := decodeFailureEnvelope(t, response)
	if response.Code != http.StatusInternalServerError || envelope.Msg != internalErrorMessage ||
		strings.Contains(response.Body.String(), fixture.dir) || strings.Contains(response.Body.String(), "plugin-packages") {
		t.Fatalf("private storage failure: status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestPluginUploadHTTPKeepsDatabaseFailuresPrivate(t *testing.T) {
	for _, table := range []string{"plugin_platform_states", "admin_audit_events"} {
		t.Run(table, func(t *testing.T) {
			fixture := newPluginUploadFixture(t)
			statement := fmt.Sprintf("CREATE TRIGGER fail_plugin_upload BEFORE INSERT ON %s BEGIN SELECT RAISE(ABORT, 'private-database-sentinel'); END", table)
			if err := fixture.db.Exec(statement).Error; err != nil {
				t.Fatal(err)
			}
			data := pluginUploadPackage(t, map[string][]byte{"manifest.json": pluginUploadManifest("database-failure-fixture", "1.0.0")})
			response := fixture.upload(t, data)
			envelope := decodeFailureEnvelope(t, response)
			if response.Code != http.StatusInternalServerError || envelope.Msg != internalErrorMessage || strings.Contains(response.Body.String(), "private-database-sentinel") {
				t.Fatalf("private database failure: status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}
}
