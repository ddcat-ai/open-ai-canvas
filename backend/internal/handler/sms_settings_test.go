package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/goccy/go-yaml"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/sms"
)

func TestSmsSettingsRoutesRequireAdminAndReturnSecretFreeContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:"+kernel.NewID()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.AuthSession{}, &model.SystemSetting{}, &model.SMSChannel{}, &model.SMSRecord{}, &model.NotificationQuota{}, &model.PluginPlatformState{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	svc := service.New(repository.New(db), t.TempDir())
	previousRuntime := runtimeService
	ConfigureRuntime(svc)
	t.Cleanup(func() { runtimeService = previousRuntime })
	router := gin.New()
	registerNotificationRoutes(router.Group("/api"), svc)
	for _, user := range []model.User{
		{ID: "sms-admin", Username: "sms-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive},
		{ID: "sms-member", Username: "sms-member", Role: model.UserRoleUser, Status: model.UserStatusActive},
	} {
		if err := db.Create(&user).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.AuthSession{ID: "session-" + user.ID, UserID: user.ID, TokenHash: auth.HashToken("secret"), ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	request := func(method, path, body, user string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if user != "" {
			req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "session-" + user + ".secret"})
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/admin/settings/sms"},
		{http.MethodPatch, "/admin/settings/sms"},
		{http.MethodPost, "/admin/settings/sms/test"},
	} {
		if response := request(route.method, route.path, "{}", ""); response.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous %s %s: status=%d body=%s", route.method, route.path, response.Code, response.Body.String())
		}
		if response := request(route.method, route.path, "{}", "sms-member"); response.Code != http.StatusForbidden {
			t.Fatalf("member %s %s: status=%d body=%s", route.method, route.path, response.Code, response.Body.String())
		}
	}
	payload := `{"enabled":false,"provider":"aliyun","aliyun":{"accessKeyId":"demo-id","accessKeySecret":"never-echo-this"},"tencent":{},"risk":{"maxVerifyAttempts":3,"sendIntervalSeconds":90,"dailySendLimit":8}}`
	response := request(http.MethodPatch, "/admin/settings/sms", payload, "sms-admin")
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "never-echo-this") || strings.Contains(response.Body.String(), `"accessKeySecret"`) {
		t.Fatalf("save response: status=%d body=%s", response.Code, response.Body.String())
	}
	response = request(http.MethodGet, "/admin/settings/sms", "", "sms-admin")
	var envelope struct {
		Code int `json:"code"`
		Data struct {
			Setting sms.PublicSetting `json:"setting"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil || response.Code != http.StatusOK || envelope.Code != 0 ||
		envelope.Data.Setting.Enabled || !envelope.Data.Setting.Aliyun.HasAccessKeySecret || envelope.Data.Setting.Risk.SendIntervalSeconds != 90 {
		t.Fatalf("get contract: response=%s err=%v", response.Body.String(), err)
	}
	if response := request(http.MethodPatch, "/admin/settings/sms", `{"enabled":false,"provider":"aliyun","risk":{"maxVerifyAttempts":0,"sendIntervalSeconds":90,"dailySendLimit":8}}`, "sms-admin"); response.Code != http.StatusBadRequest {
		t.Fatalf("zero risk accepted: status=%d body=%s", response.Code, response.Body.String())
	}
	// An invalid phone is rejected before the test path can call any sender.
	if response := request(http.MethodPost, "/admin/settings/sms/test", `{"phone":"123","provider":"aliyun"}`, "sms-admin"); response.Code != http.StatusBadRequest {
		t.Fatalf("invalid test accepted: status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestSmsSettingsOpenAPISpecParsesAndDescribesRoutes(t *testing.T) {
	var document struct {
		Paths      map[string]map[string]any `yaml:"paths"`
		Components struct {
			Schemas map[string]any `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(openAPISpec, &document); err != nil {
		t.Fatalf("OpenAPI YAML invalid: %v", err)
	}
	for path, methods := range map[string][]string{
		"/admin/settings/sms":      {"get", "patch"},
		"/admin/settings/sms/test": {"post"},
	} {
		for _, method := range methods {
			if document.Paths[path][method] == nil {
				t.Fatalf("OpenAPI missing %s %s", method, path)
			}
		}
	}
	for _, schema := range []string{"SmsRisk", "SmsSettingWrite", "SmsTestWrite", "SmsSettingPublic", "SmsSettingEnvelope", "SmsRecord"} {
		if document.Components.Schemas[schema] == nil {
			t.Fatalf("OpenAPI missing schema %s", schema)
		}
	}
}
