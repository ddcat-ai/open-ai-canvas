package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestTranscribeAudioStatusSuccessAndCatalogFilter(t *testing.T) {
	allowLoopbackProviderTest(t)

	var gotAuth string
	var gotModel string
	var gotFormat string
	var gotLanguage string
	var gotFilename string
	var gotFileBytes []byte

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.NotFound(w, r)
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
		gotFileBytes, _ = io.ReadAll(f)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"text":     "你好，测试语音转文字",
			"duration": 1.25,
		})
	}))
	defer upstream.Close()

	svc, db := newModelCatalogTestService(t)
	if err := db.AutoMigrate(&model.User{}, &model.ChannelModelPriceTier{}); err != nil {
		t.Fatal(err)
	}
	user := &model.User{ID: "u-stt-1", Username: "alice", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}

	// 未配置时状态应为不可用，直接转写返回 503。
	status, err := svc.AudioTranscriptionStatus(user)
	if err != nil {
		t.Fatalf("AudioTranscriptionStatus() error = %v", err)
	}
	if status.Available {
		t.Fatal("expected available=false before STT model is configured")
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
		Enabled:          true,
		PriceVersion:     1,
	}
	if err := db.Create(&cm).Error; err != nil {
		t.Fatal(err)
	}

	// 配置并启用后状态变为可用。
	status, err = svc.AudioTranscriptionStatus(user)
	if err != nil || !status.Available {
		t.Fatalf("AudioTranscriptionStatus() = (%+v, %v), want available=true", status, err)
	}

	// 公开模型目录必须过滤掉语音转文字模型，避免混入 TTS 音频生成下拉框。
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

	// 正常转写请求。
	res, err := svc.TranscribeAudio(context.Background(), user, AudioTranscriptionRequest{
		Data:        []byte("OggS-fake-audio-payload"),
		Filename:    "recording.ogg",
		ContentType: "audio/ogg;codecs=opus",
		Language:    "zh",
	})
	if err != nil {
		t.Fatalf("TranscribeAudio() error = %v", err)
	}
	if res.Text != "你好，测试语音转文字" || res.Model != "whisper-1" || res.Duration != 1.25 {
		t.Fatalf("unexpected transcription result: %+v", res)
	}
	if gotAuth != "Bearer sk-test-stt-secret" {
		t.Fatalf("unexpected Authorization header: %q", gotAuth)
	}
	if gotModel != "whisper-1" || gotFormat != "json" || gotLanguage != "zh" {
		t.Fatalf("unexpected form fields: model=%q format=%q lang=%q", gotModel, gotFormat, gotLanguage)
	}
	if !strings.HasSuffix(gotFilename, ".ogg") || string(gotFileBytes) != "OggS-fake-audio-payload" {
		t.Fatalf("unexpected uploaded file: name=%q len=%d", gotFilename, len(gotFileBytes))
	}
}
