package handler

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

func TestAudioTranscriptionRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"text": "画一只戴墨镜的橘猫", "duration": 2.1})
	}))
	defer upstream.Close()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(
		&model.User{},
		&model.AuthSession{},
		&model.UserGroup{},
		&model.UserGroupChannel{},
		&model.UserGroupModelOverride{},
		&model.ModelChannel{},
		&model.ChannelModel{},
		&model.ChannelModelPriceTier{},
		&model.CreditAccount{},
		&model.BillingOrder{},
		&model.CreditLedgerEntry{},
		&model.SystemSetting{},
	); err != nil {
		t.Fatal(err)
	}
	db.Create(&model.User{ID: "u1", Username: "u1", Email: "u1@example.invalid", Role: model.UserRoleUser, Status: model.UserStatusActive})
	db.Create(&model.AuthSession{ID: "u1", UserID: "u1", TokenHash: auth.HashToken("fixture-session"), ExpiresAt: time.Now().Add(time.Hour)})

	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, ".settings-key"), []byte("0123456789abcdef0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := service.New(repository.New(db), dataDir)
	previousRuntime := runtimeService
	runtimeService = svc
	t.Cleanup(func() { runtimeService = previousRuntime })

	router := gin.New()
	RegisterAudioTranscriptionRoutes(router.Group("/api"), svc)

	getStatus := func(withCookie bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/audio/transcriptions/status", nil)
		if withCookie {
			req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "u1.fixture-session"})
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	makeUploadReq := func(withCookie bool, includeFile bool) *httptest.ResponseRecorder {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		if includeFile {
			part, _ := writer.CreateFormFile("file", "voice.ogg")
			_, _ = part.Write([]byte("OggS-test-bytes"))
		}
		_ = writer.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/audio/transcriptions", &body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		if withCookie {
			req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "u1.fixture-session"})
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 1. 未登录均返回 401。
	if rec := getStatus(false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anonymous status, got %d", rec.Code)
	}
	if rec := makeUploadReq(false, true); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anonymous upload, got %d", rec.Code)
	}

	// 2. 未配置模型时 status 返回 available=false，上传返回 503。
	statusRec := getStatus(true)
	if statusRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for status, got %d (%s)", statusRec.Code, statusRec.Body.String())
	}
	var statusPayload struct {
		Code int `json:"code"`
		Data struct {
			Available bool `json:"available"`
		} `json:"data"`
	}
	if err := json.Unmarshal(statusRec.Body.Bytes(), &statusPayload); err != nil || statusPayload.Code != 0 || statusPayload.Data.Available {
		t.Fatalf("unexpected initial status payload: %s", statusRec.Body.String())
	}
	if rec := makeUploadReq(true, false); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing file, got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := makeUploadReq(true, true); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when STT channel is not configured, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. 配置 0 积分免费档后，status 返回 available=true，上传返回 200 及转写文本。
	db.Create(&model.ModelChannel{
		ID:        "CH_1",
		Name:      "OpenAI",
		Scope:     model.ChannelScopeSystem,
		APIFormat: "openai",
		BaseURL:   upstream.URL,
		APIKey:    "sk-plain-test",
		Enabled:   true,
	})
	db.Create(&model.ChannelModel{
		ID:               "M_1",
		ChannelID:        "CH_1",
		ModelKey:         "whisper-1",
		ProviderModelKey: "whisper-1",
		Capability:       "audio",
		Protocol:         service.AudioTranscriptionProtocolID,
		PriceCurrency:    model.PriceCurrencyCredits,
		Enabled:          true,
		PriceVersion:     1,
	})
	db.Create(&model.ChannelModelPriceTier{
		ID:                    "T_1",
		ChannelModelID:        "M_1",
		SelectorKey:           "{}",
		SelectorJSON:          "{}",
		BillingMode:           "fixed_request",
		UnitPriceMicrocredits: 0,
		PriceConfigured:       true,
		Enabled:               true,
		PriceVersion:          1,
	})

	statusRec = getStatus(true)
	if err := json.Unmarshal(statusRec.Body.Bytes(), &statusPayload); err != nil || !statusPayload.Data.Available {
		t.Fatalf("expected available=true after config, got %s", statusRec.Body.String())
	}

	rec := makeUploadReq(true, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var payload struct {
		Code int `json:"code"`
		Data struct {
			Text  string `json:"text"`
			Model string `json:"model"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Code != 0 || payload.Data.Text != "画一只戴墨镜的橘猫" || payload.Data.Model != "whisper-1" {
		t.Fatalf("unexpected response payload: %+v", payload)
	}

	// 4. 后台改为收费（1 积分/次）且用户余额为 0 时返回 402。
	db.Model(&model.ChannelModelPriceTier{}).Where("id = ?", "T_1").Update("unit_price_microcredits", 1*service.CreditScale)
	if rec := makeUploadReq(true, true); rec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 when paid STT lacks credits, got %d (%s)", rec.Code, rec.Body.String())
	}
}
