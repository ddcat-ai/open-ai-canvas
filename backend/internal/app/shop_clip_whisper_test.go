package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"yingce/backend/internal/model"
)

func TestShopClipWhisperSettingsDriveOnlyClipRequests(t *testing.T) {
	s, db := newTimelineTaskTestService(t)
	admin := &model.User{ID: "clip-admin", Role: model.UserRoleAdmin}
	const before = `{"asr":{"mode":"vision"},"hotAnalysisCredits":0.5}`
	if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: before}); err != nil {
		t.Fatal(err)
	}
	var health, calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			if r.Method != "GET" || r.ContentLength > 0 {
				t.Error("health must not send audio")
			}
			health.Add(1)
			w.Write([]byte(`{"status":"ok"}`))
		case "/api/inference":
			calls.Add(1)
			if r.Method != "POST" || r.FormValue("language") != "zh" || r.FormValue("response_format") != "verbose_json" || !strings.Contains(r.FormValue("prompt"), "简体中文") {
				t.Error("invalid Whisper request")
			}
			f, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}
			f.Close()
			w.Write([]byte(`{"language":"chinese","segments":[{"start":0.34,"end":1.63,"text":"中文商品"}]}`))
		case "/unready/health":
			http.Error(w, "private upstream details", 503)
		case "/unready/inference":
			http.Error(w, "private upstream details", 500)
		default:
			t.Errorf("unexpected endpoint: %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	t.Setenv(shopClipWhisperEnv, server.URL+"/server")
	t.Setenv(whisperLangEnv, "http://127.0.0.1:1")
	input := ShopClipWhisperInput{BaseURL: " " + server.URL + "/api/inference/ ", Language: "zh"}
	if _, err := s.TestShopClipWhisper(context.Background(), admin, input); err != nil {
		t.Fatal(err)
	}
	initial, err := s.AdminShopClipWhisper(admin)
	if err != nil || initial.Source != "environment" || initial.BaseURL != "" || health.Load() != 1 || calls.Load() != 0 {
		t.Fatalf("test persisted draft or sent audio: %+v %v", initial, err)
	}
	saved, err := s.UpdateShopClipWhisper(admin, &input)
	if err != nil || saved.BaseURL != server.URL+"/api" || saved.Source != "admin" || !saved.HasEnvironment || saved.Language != "zh" {
		t.Fatalf("save: %+v %v", saved, err)
	}
	if got, err := s.AdminShopClipWhisper(admin); err != nil || got != saved {
		t.Fatal("saved setting not durable")
	}
	tr, reason := s.shopClipTranscriberFor("member")
	if tr == nil {
		t.Fatal(reason)
	}
	file := filepath.Join(t.TempDir(), "voice.wav")
	if err := os.WriteFile(file, []byte("RIFF"), 0600); err != nil {
		t.Fatal(err)
	}
	segs, _, err := tr(context.Background(), file)
	if err != nil || len(segs) != 1 || segs[0].StartMs != 340 || segs[0].EndMs != 1630 || calls.Load() != 1 {
		t.Fatalf("transcribe: %+v %v", segs, err)
	}
	wrong := ShopClipWhisperInput{BaseURL: server.URL + "/unready", Language: "auto"}
	if _, err := s.TestShopClipWhisper(context.Background(), admin, wrong); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatalf("health error leaked: %v", err)
	}
	if _, err = s.UpdateShopClipWhisper(admin, &wrong); err != nil {
		t.Fatal(err)
	}
	tr, reason = s.shopClipTranscriberFor("member")
	if tr == nil {
		t.Fatal(reason)
	}
	if _, _, err := tr(context.Background(), file); err == nil || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), server.URL) {
		t.Fatalf("response leaked: %v", err)
	}
	if _, err := s.UpdateShopClipWhisper(admin, &ShopClipWhisperInput{Language: "en"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := s.shopClipWhisper()
	if err != nil || cfg.Source != "admin" || cfg.Language != "en" {
		t.Fatal("language-only override not saved")
	}
	endpoint, err := cfg.endpoint()
	if err != nil || endpoint != server.URL+"/server" {
		t.Fatal("language-only override did not use server address")
	}
	if restored, err := s.UpdateShopClipWhisper(admin, nil); err != nil || restored != initial {
		t.Fatalf("reset: %+v %v", restored, err)
	}
	original, err := s.repo.SystemSetting(videoReplicationSettingKey)
	if err != nil || original.ValueJSON != before || os.Getenv(whisperLangEnv) != "http://127.0.0.1:1" {
		t.Fatal("shared configuration changed")
	}
	var n int64
	if err := db.Table("admin_audit_events").Where("action LIKE ?", "shop_clip_whisper.%").Count(&n).Error; err != nil || n != 4 {
		t.Fatalf("audits %d %v", n, err)
	}
}

func TestShopClipWhisperInvalidOverridesCannotFallBack(t *testing.T) {
	s, _ := newTimelineTaskTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	t.Setenv(shopClipWhisperEnv, "")
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "")
	for _, url := range []string{"", "/inference", "http://127.0.0.1:8082", "https://127.0.0.1:8082", "http://localhost", "file:///abc", "https://x:secret@example.com", "https://example.com?key=secret", "https://example.com/#secret"} {
		input := ShopClipWhisperInput{BaseURL: url, Language: "auto"}
		if _, err := s.UpdateShopClipWhisper(admin, &input); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("bad URL error: %v", err)
		}
	}
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	t.Setenv(shopClipWhisperEnv, "http://127.0.0.1:8082")
	if _, err := s.UpdateShopClipWhisper(admin, &ShopClipWhisperInput{Language: "invalid"}); err == nil {
		t.Fatal("invalid language accepted")
	}
	for _, user := range []*model.User{nil, {ID: "member", Role: model.UserRoleUser}} {
		if _, err := s.AdminShopClipWhisper(user); err == nil {
			t.Fatal("non-admin read")
		}
		if _, err := s.UpdateShopClipWhisper(user, nil); err == nil {
			t.Fatal("non-admin write")
		}
		if _, err := s.TestShopClipWhisper(context.Background(), user, ShopClipWhisperInput{Language: "zh"}); err == nil {
			t.Fatal("non-admin test")
		}
	}
	if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: shopClipWhisperKey, ValueJSON: "null"}); err != nil {
		t.Fatal(err)
	}
	if tr, reason := s.shopClipTranscriberFor("member"); tr != nil || reason == "" {
		t.Fatal("corrupted config fell back to environment")
	}
	if _, err := s.UpdateShopClipWhisper(admin, nil); err != nil {
		t.Fatal(err)
	}
}
