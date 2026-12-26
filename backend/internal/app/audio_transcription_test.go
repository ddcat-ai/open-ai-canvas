package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"yingce/backend/internal/model"
)

func TestTranscribeAudioPricingModesAndCatalogFilter(t *testing.T) {
	allowLoopbackProviderTest(t)

	var upstreamHits atomic.Int32
	var upstreamFail atomic.Bool
	var gotAuth string
	var gotModel string
	var gotFormat string
	var gotLanguage string
	var gotFilename string

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.NotFound(w, r)
			return
		}
		upstreamHits.Add(1)
		if upstreamFail.Load() {
			http.Error(w, `{"error":{"message":"upstream busy"}}`, http.StatusBadGateway)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotModel = r.FormValue("model")
		gotFormat = r.FormValue("response_format")
		gotLanguage = r.FormValue("language")
		f, fh, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer f.Close()
		gotFilename = fh.Filename
		_, _ = io.ReadAll(f)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"text":     "你好，测试语音转文字",
			"duration": 2.5,
		})
	}))
	defer upstream.Close()

	svc, db := newModelCatalogTestService(t)
	if err := db.AutoMigrate(
		&model.User{},
		&model.UserGroup{},
		&model.UserGroupChannel{},
		&model.UserGroupModelOverride{},
		&model.ChannelModelPriceTier{},
		&model.CreditAccount{},
		&model.BillingOrder{},
		&model.CreditLedgerEntry{},
	); err != nil {
		t.Fatal(err)
	}
	user := &model.User{ID: "u-stt-1", Username: "alice", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 未配置模型时 status=false，转写返回 503。
	status, err := svc.AudioTranscriptionStatus(user)
	if err != nil || status.Available {
		t.Fatalf("AudioTranscriptionStatus() = (%+v, %v), want available=false", status, err)
	}
	if _, err := svc.TranscribeAudio(context.Background(), user, AudioTranscriptionRequest{
		Data:        []byte("OggS-fake-audio"),
		Filename:    "voice.ogg",
		ContentType: "audio/ogg",
	}); err == nil {
		t.Fatal("expected 503 when no STT model is configured")
	}

	ch := model.ModelChannel{
		ID:        "CH_STT_1",
		Name:      "OpenAI Voice",
		Scope:     model.ChannelScopeSystem,
		APIFormat: "openai",
		BaseURL:   upstream.URL,
		APIKey:    "sk-test-stt-secret",
		Enabled:   true,
	}
	if err := db.Create(&ch).Error; err != nil {
		t.Fatal(err)
	}
	cm := model.ChannelModel{
		ID:               "MODEL_STT_1",
		ChannelID:        ch.ID,
		ModelKey:         "whisper-1",
		ProviderModelKey: "whisper-1",
		Capability:       "audio",
		Protocol:         model.ChannelInterfaceType(AudioTranscriptionProtocolID),
		PriceCurrency:    model.PriceCurrencyCredits,
		Enabled:          true,
		PriceVersion:     1,
	}
	if err := db.Create(&cm).Error; err != nil {
		t.Fatal(err)
	}

	// 2. 未配置有效价格档时，不默许免费，status 仍为 false。
	status, err = svc.AudioTranscriptionStatus(user)
	if err != nil || status.Available {
		t.Fatalf("expected available=false without configured price tier, got (%+v, %v)", status, err)
	}

	// 3. 管理员显式配置 0 积分（免费）：余额为 0 也可正常转写，且不产生扣费订单。
	tier := model.ChannelModelPriceTier{
		ID:                    "TIER_STT_1",
		ChannelModelID:        cm.ID,
		SelectorKey:           "{}",
		SelectorJSON:          "{}",
		BillingMode:           "fixed_request",
		UnitPriceMicrocredits: 0,
		PriceConfigured:       true,
		Enabled:               true,
		PriceVersion:          1,
	}
	if err := db.Create(&tier).Error; err != nil {
		t.Fatal(err)
	}

	status, err = svc.AudioTranscriptionStatus(user)
	if err != nil || !status.Available {
		t.Fatalf("AudioTranscriptionStatus() = (%+v, %v), want available=true", status, err)
	}

	// 公开目录必须过滤掉语音转文字模型，避免污染前台 TTS 列表。
	catalog, err := svc.publicSystemChannelCatalog(testGroupAccess(svc), nil)
	if err != nil {
		t.Fatalf("publicSystemChannelCatalog() error = %v", err)
	}
	for _, catCh := range catalog {
		for _, m := range catCh.Models {
			if m.ModelKey == "whisper-1" {
				t.Fatalf("expected STT model to be excluded from public catalog, got %+v", m)
			}
		}
	}

	res, err := svc.TranscribeAudio(context.Background(), user, AudioTranscriptionRequest{
		Data:        []byte("OggS-fake-audio-payload"),
		Filename:    "recording.ogg",
		ContentType: "audio/ogg;codecs=opus",
		Language:    "zh",
	})
	if err != nil {
		t.Fatalf("free TranscribeAudio() error = %v", err)
	}
	if res.Text != "你好，测试语音转文字" || res.Model != "whisper-1" {
		t.Fatalf("unexpected transcription result: %+v", res)
	}
	if gotAuth != "Bearer sk-test-stt-secret" || gotModel != "whisper-1" || gotFormat != "json" || gotLanguage != "zh" || !strings.HasSuffix(gotFilename, ".ogg") {
		t.Fatalf("unexpected upstream request: auth=%q model=%q format=%q lang=%q file=%q", gotAuth, gotModel, gotFormat, gotLanguage, gotFilename)
	}
	var orderCount int64
	db.Model(&model.BillingOrder{}).Count(&orderCount)
	if orderCount != 0 {
		t.Fatalf("expected 0 billing orders for 0-priced STT, got %d", orderCount)
	}

	// 4. 管理员调整为按次计费 2 积分/次：余额为 0 时直接拦截 402，不请求上游。
	if err := db.Model(&tier).Updates(map[string]any{
		"billing_mode":            "fixed_request",
		"unit_price_microcredits": 2 * CreditScale,
	}).Error; err != nil {
		t.Fatal(err)
	}
	hitsBefore := upstreamHits.Load()
	_, err = svc.TranscribeAudio(context.Background(), user, AudioTranscriptionRequest{
		Data:        []byte("OggS-fake-audio-payload"),
		Filename:    "recording.ogg",
		ContentType: "audio/ogg",
	})
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusPaymentRequired {
		t.Fatalf("expected HTTP 402 on insufficient credits, got %v", err)
	}
	if upstreamHits.Load() != hitsBefore {
		t.Fatal("upstream should not be called when user has insufficient credits")
	}

	// 充值 10 积分后，按次 2 积分应扣减至 8 积分。
	if err := db.Create(&model.CreditAccount{UserID: user.ID, AvailableMicrocredits: 10 * CreditScale}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.TranscribeAudio(context.Background(), user, AudioTranscriptionRequest{
		Data:        []byte("OggS-fake-audio-payload"),
		Filename:    "recording.ogg",
		ContentType: "audio/ogg",
	}); err != nil {
		t.Fatalf("paid fixed_request TranscribeAudio() error = %v", err)
	}
	var account model.CreditAccount
	if err := db.First(&account, "user_id = ?", user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if account.AvailableMicrocredits != 8*CreditScale || account.ReservedMicrocredits != 0 {
		t.Fatalf("after 2-credit fixed_request: available=%d reserved=%d, want available=%d reserved=0", account.AvailableMicrocredits, account.ReservedMicrocredits, 8*CreditScale)
	}

	// 上游失败时，预留的 2 积分必须自动退回（余额保持 8 积分）。
	upstreamFail.Store(true)
	if _, err := svc.TranscribeAudio(context.Background(), user, AudioTranscriptionRequest{
		Data:        []byte("OggS-fake-audio-payload"),
		Filename:    "recording.ogg",
		ContentType: "audio/ogg",
	}); err == nil {
		t.Fatal("expected error on upstream failure")
	}
	upstreamFail.Store(false)
	if err := db.First(&account, "user_id = ?", user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if account.AvailableMicrocredits != 8*CreditScale || account.ReservedMicrocredits != 0 {
		t.Fatalf("after failed upstream refund: available=%d reserved=%d, want available=%d reserved=0", account.AvailableMicrocredits, account.ReservedMicrocredits, 8*CreditScale)
	}

	// 5. 管理员调整为按秒计费 1 积分/秒：上传 2.5 秒 WAV 向上取整按 3 秒扣减 3 积分（8 -> 5）。
	if err := db.Model(&tier).Updates(map[string]any{
		"billing_mode":            "per_second",
		"unit_price_microcredits": 1 * CreditScale,
	}).Error; err != nil {
		t.Fatal(err)
	}
	wav2500ms := buildSilentWAVWithDurationMs(2500)
	if _, err := svc.TranscribeAudio(context.Background(), user, AudioTranscriptionRequest{
		Data:        wav2500ms,
		Filename:    "voice.wav",
		ContentType: "audio/wav",
	}); err != nil {
		t.Fatalf("paid per_second TranscribeAudio() error = %v", err)
	}
	if err := db.First(&account, "user_id = ?", user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if account.AvailableMicrocredits != 5*CreditScale || account.ReservedMicrocredits != 0 {
		t.Fatalf("after 2.5s (3s billed) at 1 credit/s: available=%d reserved=%d, want available=%d reserved=0", account.AvailableMicrocredits, account.ReservedMicrocredits, 5*CreditScale)
	}
}
