package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func dramaPresetTestAPI(t *testing.T) (*gorm.DB, *service.Service, func(string, string, string, any, int) json.RawMessage) {
	t.Helper()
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
	for _, userID := range []string{"owner", "reader"} {
		if err := db.Create(&model.User{ID: userID, Username: userID, Email: userID + "@example.invalid", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.AuthSession{ID: userID, UserID: userID, TokenHash: auth.HashToken("test"), ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	router := gin.New()
	svc := service.New(repository.New(db), t.TempDir())
	registerDramaRoutes(router.Group("/api"), svc)
	return db, svc, func(method, path, userID string, body any, status int) json.RawMessage {
		t.Helper()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/api/dramas"+path, bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		if userID != "" {
			req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: userID + ".test"})
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		var envelope struct {
			Code int             `json:"code"`
			Data json.RawMessage `json:"data"`
		}
		if recorder.Code != status || json.Unmarshal(recorder.Body.Bytes(), &envelope) != nil || (envelope.Code == 0) != (status == http.StatusOK) {
			t.Fatalf("%s %s (%s) = %d %s, want %d", method, path, userID, recorder.Code, recorder.Body.String(), status)
		}
		return envelope.Data
	}
}

func TestDramaSettingsPresetsAccountLibrary(t *testing.T) {
	_, _, request := dramaPresetTestAPI(t)
	call := func(method, path, userID string, body any, status int) json.RawMessage {
		t.Helper()
		return request(method, "/settings-presets"+path, userID, body, status)
	}
	type snapshot struct {
		ID                 string `json:"id"`
		Name               string `json:"name"`
		BudgetMicrocredits int64  `json:"budgetMicrocredits"`
		Settings           struct {
			ScriptSkill struct{ Path string }
			WorldNotes  string
		} `json:"settings"`
		UpdatedAt time.Time `json:"updatedAt"`
		CreatedAt time.Time `json:"createdAt"`
	}
	readPreset := func(data json.RawMessage) snapshot {
		t.Helper()
		var record snapshot
		if err := json.Unmarshal(data, &record); err != nil || record.ID == "" || record.CreatedAt.IsZero() || record.UpdatedAt.Before(record.CreatedAt) || bytes.Contains(data, []byte(`"userId"`)) {
			t.Fatalf("invalid preset response: %s", data)
		}
		return record
	}
	list := func(userID string) []snapshot {
		t.Helper()
		var data struct {
			Presets []snapshot `json:"presets"`
		}
		err := json.Unmarshal(call(http.MethodGet, "", userID, nil, http.StatusOK), &data)
		if err != nil || data.Presets == nil {
			t.Fatalf("expected an array, got %+v, %v", data, err)
		}
		return data.Presets
	}
	base := (production.Settings{AspectRatio: "16:9", EpisodeSeconds: 80}).Normalized()
	settings := gin.H{
		"aspectRatio": base.AspectRatio, "episodeSeconds": base.EpisodeSeconds, "styleName": base.StyleName, "stylePrompt": base.StylePrompt, "language": base.Language,
		"assets": base.Assets, "storyboard": base.Storyboard, "reviewMode": "every", "mediaMode": "manual", "referenceLimit": 0, "concurrency": 3,
		"worldNotes": "雪地街巷", "scriptSkill": gin.H{"skillId": "shared-director", "skillName": "导演", "path": "references/storyboard.md"},
		"models": gin.H{"text": gin.H{"logicalModelId": "another-installation", "priceLabel": "另行核价"}, "image": gin.H{}, "video": gin.H{}},
	}
	body := gin.H{"name": "  对白驱动  ", "settings": settings, "budgetMicrocredits": 12500}
	call(http.MethodGet, "", "", nil, http.StatusUnauthorized)
	call(http.MethodPost, "", "", body, http.StatusUnauthorized)
	first := readPreset(call(http.MethodPost, "", "owner", body, http.StatusOK))
	call(http.MethodPost, "", "owner", body, http.StatusConflict)
	body["name"] = "新版节奏"
	second := readPreset(call(http.MethodPost, "", "owner", body, http.StatusOK))
	if first.Name != "对白驱动" || first.BudgetMicrocredits != 12500 || first.Settings.WorldNotes != "雪地街巷" || first.Settings.ScriptSkill.Path != "references/storyboard.md" || first.ID == second.ID {
		t.Fatalf("snapshot changed or replaced: %+v, %+v", first, second)
	}
	if records := list("owner"); len(records) != 2 || records[0].ID != second.ID {
		t.Fatalf("presets not newest first: %+v", records)
	}
	if records := list("reader"); len(records) != 0 {
		t.Fatalf("other account's presets visible: %+v", records)
	}
	other := readPreset(call(http.MethodPost, "", "reader", body, http.StatusOK))
	if records := list("reader"); len(records) != 1 || records[0].ID != other.ID || other.ID == second.ID {
		t.Fatalf("shared name crossed accounts: %+v", records)
	}
	call(http.MethodPatch, "/"+first.ID, "reader", gin.H{"name": "越权"}, http.StatusNotFound)
	call(http.MethodDelete, "/"+first.ID, "reader", nil, http.StatusNotFound)
	call(http.MethodPatch, "/"+first.ID, "owner", gin.H{"name": "  "}, http.StatusBadRequest)
	call(http.MethodPatch, "/"+first.ID, "owner", gin.H{"name": " 新版节奏 "}, http.StatusConflict)
	call(http.MethodPatch, "/"+first.ID, "owner", gin.H{"name": "相机", "settings": settings}, http.StatusBadRequest)
	renamed := readPreset(call(http.MethodPatch, "/"+first.ID, "owner", gin.H{"name": "  对白·固定机位  "}, http.StatusOK))
	if renamed.Name != "对白·固定机位" || renamed.ID != first.ID || !renamed.CreatedAt.Equal(first.CreatedAt) || !renamed.UpdatedAt.After(first.UpdatedAt) || renamed.Settings != first.Settings || renamed.BudgetMicrocredits != first.BudgetMicrocredits || list("owner")[0].ID != first.ID {
		t.Fatalf("rename changed the wrong fields: %+v", renamed)
	}
	call(http.MethodPost, "", "owner", gin.H{"name": "x", "settings": settings}, http.StatusBadRequest)
	call(http.MethodPost, "", "owner", gin.H{"name": "x", "settings": gin.H{}, "budgetMicrocredits": 0}, http.StatusBadRequest)
	call(http.MethodPost, "", "owner", gin.H{"name": strings.Repeat("剧", 81), "settings": settings, "budgetMicrocredits": 0}, http.StatusBadRequest)
	call(http.MethodPost, "", "owner", gin.H{"name": "x", "settings": settings, "budgetMicrocredits": -1}, http.StatusBadRequest)
	call(http.MethodPost, "", "owner", gin.H{"name": "x", "settings": settings, "budgetMicrocredits": 0, "userId": "reader"}, http.StatusBadRequest)
	for key, invalid := range map[string]any{"episodeSeconds": 1210, "mediaMode": "unspecified", "worldNotes": strings.Repeat("字", 1501), "referenceLimit": nil, "models": gin.H{"text": gin.H{"apiKey": "invalid field"}, "image": gin.H{}, "video": gin.H{}}, "scriptSkill": gin.H{"skillId": "director", "skillName": "导演", "path": "../wrong.md"}} {
		previous := settings[key]
		settings[key] = invalid
		call(http.MethodPost, "", "owner", body, http.StatusBadRequest)
		settings[key] = previous
	}
	for _, key := range []string{"referenceLimit", "styleName", "models"} {
		previous := settings[key]
		delete(settings, key)
		call(http.MethodPost, "", "owner", body, http.StatusBadRequest)
		settings[key] = previous
	}
	if data := call(http.MethodDelete, "/"+first.ID, "owner", nil, http.StatusOK); string(data) != `{"deleted":true}` {
		t.Fatalf("unexpected delete response: %s", data)
	}
	call(http.MethodDelete, "/"+first.ID, "owner", nil, http.StatusNotFound)
	if records := list("owner"); len(records) != 1 || records[0].ID != second.ID {
		t.Fatalf("unexpected remaining records: %+v", records)
	}
}
