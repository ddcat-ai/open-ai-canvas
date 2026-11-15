package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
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

func TestVideoInputCapabilityHTTPAuthorizationAndArchivedSetting(t *testing.T) {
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
	const legacyKey = "cloud_agent_native_video_protocols"
	const legacyJSON = `{"protocols":["retired-unknown-protocol"],"preserve":"archived verbatim"}`
	for _, row := range []any{
		&model.SystemSetting{Key: legacyKey, ValueJSON: legacyJSON},
		&model.User{ID: "cap-admin", Username: "cap-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive},
		&model.User{ID: "cap-user", Username: "cap-user", Role: model.UserRoleUser, Status: model.UserStatusActive},
		&model.AuthSession{ID: "cap-admin-session", UserID: "cap-admin", TokenHash: auth.HashToken("cap-token"), ExpiresAt: time.Now().Add(time.Hour)},
		&model.AuthSession{ID: "cap-user-session", UserID: "cap-user", TokenHash: auth.HashToken("cap-token"), ExpiresAt: time.Now().Add(time.Hour)},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	var before model.SystemSetting
	if err := db.Where("key = ?", legacyKey).First(&before).Error; err != nil {
		t.Fatal(err)
	}
	svc := service.New(repository.New(db), t.TempDir())
	router := gin.New()
	RegisterAdminRoutes(router.Group("/api"), svc)
	const path = "/api/admin/settings/native-video-protocols"
	for _, identity := range []struct {
		name, session string
		status        int
	}{
		{"anonymous", "", http.StatusUnauthorized},
		{"user", "cap-user-session", http.StatusForbidden},
		{"admin", "cap-admin-session", http.StatusOK},
	} {
		for _, method := range []string{http.MethodGet, http.MethodPatch, http.MethodDelete} {
			t.Run(identity.name+"/"+method, func(t *testing.T) {
				req := httptest.NewRequest(method, path, strings.NewReader(`{"protocols":["km-kemei-qwen-omni"]}`))
				req.Header.Set("Content-Type", "application/json")
				if identity.session != "" {
					req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: identity.session + ".cap-token"})
				}
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, req)
				want := identity.status
				if identity.name == "admin" && method != http.MethodGet {
					want = http.StatusGone
				}
				if recorder.Code != want {
					t.Fatalf("status = %d, want %d: %s", recorder.Code, want, recorder.Body.String())
				}
				var body struct {
					Code int `json:"code"`
					Data struct {
						Setting struct {
							Mode                 string `json:"mode"`
							LegacySettingPresent bool   `json:"legacySettingPresent"`
							Protocols            []struct {
								ID      string `json:"id"`
								Label   string `json:"label"`
								Enabled bool   `json:"enabled"`
								Video   struct {
									Transports         []string `json:"transports"`
									MimeTypes          []string `json:"mimeTypes"`
									IncludesAudio      bool     `json:"includesAudio"`
									MaxCount           int      `json:"maxCount"`
									MaxEncodedBytes    int64    `json:"maxEncodedBytes"`
									MaxDurationSeconds int      `json:"maxDurationSeconds"`
								} `json:"video"`
							} `json:"protocols"`
						} `json:"setting"`
					} `json:"data"`
				}
				if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if want != http.StatusOK {
					if body.Code == 0 {
						t.Fatalf("failure returned success envelope: %s", recorder.Body.String())
					}
				} else {
					setting := body.Data.Setting
					if body.Code != 0 || setting.Mode != "capabilities" || !setting.LegacySettingPresent {
						t.Fatalf("incorrect capability envelope: %s", recorder.Body.String())
					}
					found := false
					for _, item := range setting.Protocols {
						if item.ID != "km-kemei-qwen-omni" {
							continue
						}
						found = true
						if item.Label == "" || !item.Enabled || !item.Video.IncludesAudio || !slices.Contains(item.Video.Transports, "url") || !slices.Contains(item.Video.Transports, "data-uri") || !slices.Contains(item.Video.MimeTypes, "video/mp4") || item.Video.MaxCount != 64 || item.Video.MaxEncodedBytes != 9999999 || item.Video.MaxDurationSeconds != 7200 {
							t.Fatalf("incorrect Qwen capability: %+v", item)
						}
					}
					if !found {
						t.Fatalf("archived whitelist hid installed Qwen capability: %s", recorder.Body.String())
					}
				}
				var after model.SystemSetting
				if err := db.Where("key = ?", legacyKey).First(&after).Error; err != nil {
					t.Fatal(err)
				}
				if after.ValueJSON != legacyJSON || !after.UpdatedAt.Equal(before.UpdatedAt) {
					t.Fatalf("%s mutated archived setting: %+v", method, after)
				}
			})
		}
	}
}
