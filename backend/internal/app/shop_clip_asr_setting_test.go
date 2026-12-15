package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func TestShopClipASRReusesSystemChannelIndependently(t *testing.T) {
	s, db := newTimelineTaskTestService(t)
	if err := s.EnsureDefaultUserGroup(); err != nil {
		t.Fatal(err)
	}
	s.pluginRuntime = &pluginRuntime{registry: loadOfficialFallbackRegistry()}
	t.Setenv(shopClipWhisperEnv, "")
	t.Setenv(whisperLangEnv, "")
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
		if r.Method != "POST" || r.URL.Path != "/v1/audio/transcriptions" || r.Header.Get("X-Clip-Test") != "channel" {
			t.Errorf("not using system channel: %s %s", r.Method, r.URL.Path)
		}
		lang := "zh"
		if call == 2 {
			lang = ""
		}
		if call == 3 {
			lang = "ja"
		}
		if r.FormValue("model") != "whisper-1" || r.FormValue("response_format") != "verbose_json" || r.FormValue("timestamp_granularities[]") != "segment" || r.FormValue("language") != lang {
			t.Errorf("unexpected multipart fields for request %d", call)
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil || string(data) != "test-audio" {
			t.Error("missing audio")
		}
		if call == 4 {
			http.Error(w, "private-upstream-detail", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"language":"zh","segments":[{"start":0,"end":1.25,"text":"第一句"},{"start":1.75,"end":3,"text":"第二句"}]}`)
	}))
	defer upstream.Close()
	admin := &model.User{ID: "admin", Username: "clip_admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	user := &model.User{ID: "member", Username: "clip_member", Role: model.UserRoleUser, Status: model.UserStatusActive}
	for _, item := range []any{admin, user, &model.ModelChannel{ID: "channel", Scope: model.ChannelScopeSystem, Enabled: true, Name: "语音渠道", BaseURL: upstream.URL + "/v1", HeadersJSON: `[{"name":"X-Clip-Test","value":"channel"}]`}} {
		if err := db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []model.ChannelModel{
		{ID: "selected", ModelKey: "local-alias", ProviderModelKey: "whisper-1", Enabled: true},
		{ID: "groq", ModelKey: "whisper-large-v3-turbo", Enabled: true},
		{ID: "plain-asr", ModelKey: "plain-asr", Enabled: true, Tags: []model.ChannelModelTag{{Text: "ASR"}}},
		{ID: "tts", ModelKey: "tts-1", Enabled: true},
		{ID: "disabled", ModelKey: "whisper-1", Enabled: false},
		{ID: "unpriced", ModelKey: "unpriced", ProviderModelKey: "whisper-1", Enabled: true},
		{ID: "text-only", ModelKey: "mimo-v2.5-asr", Enabled: true, Tags: []model.ChannelModelTag{{Text: "语音识别"}}},
	} {
		item.ChannelID = "channel"
		item.Capability = "audio"
		item.Protocol = model.ChannelInterfaceOpenAIAudio
		item.PriceConfigured = item.ID != "unpriced"
		if err := db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
		tier := &model.ChannelModelPriceTier{ID: "tier-" + item.ID, ChannelModelID: item.ID, SelectorKey: "{}", SelectorJSON: "{}", Resolution: "*", BillingMode: "per_second", PriceConfigured: item.PriceConfigured, Enabled: true, PriceVersion: 1, UnitPriceMicrocredits: 1}
		if err := db.Create(tier).Error; err != nil {
			t.Fatal(err)
		}
	}
	const original = `{"asr":{"mode":"vision"},"hotAnalysisCredits":0.5}`
	if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: original}); err != nil {
		t.Fatal(err)
	}
	before, err := s.AdminShopClipASR(admin)
	if err != nil || before.Source != "none" || len(before.Models) != 2 {
		t.Fatalf("options: %+v %v", before, err)
	}
	for _, id := range []string{"tts", "plain-asr", "text-only", "disabled", "unpriced", "missing", ""} {
		if _, err := s.UpdateShopClipASR(admin, &ShopClipASRInput{ChannelModelID: id, Language: "zh"}); err == nil {
			t.Fatalf("accepted %q", id)
		}
	}
	input := &ShopClipASRInput{ChannelModelID: "selected", Language: "zh"}
	if _, err := s.UpdateShopClipASR(user, input); err == nil {
		t.Fatal("non-admin update")
	}
	if _, err := s.AdminShopClipASR(user); err == nil {
		t.Fatal("non-admin read")
	}
	status, err := s.UpdateShopClipASR(admin, input)
	if err != nil || status.Source != "admin" || calls.Load() != 0 {
		t.Fatalf("selection %+v %v", status, err)
	}
	stored, err := s.repo.SystemSetting(shopClipASRKey)
	if err != nil || stored.ValueJSON != `{"channelModelId":"selected","language":"zh"}` {
		t.Fatal("unexpected persisted fields", err)
	}
	view, _ := json.Marshal(status)
	if strings.Contains(string(view), upstream.URL) || strings.Contains(string(view), "X-Clip-Test") {
		t.Fatal("channel details disclosed")
	}
	if tr, _ := s.shopClipTranscriberFor("no-such-user"); tr != nil {
		t.Fatal("missing user accepted")
	}
	path := filepath.Join(t.TempDir(), "sample.wav")
	if err := os.WriteFile(path, []byte("test-audio"), 0600); err != nil {
		t.Fatal(err)
	}
	invoke := func(tr videoReplicationTranscriber, reason string) {
		t.Helper()
		if tr == nil {
			t.Fatal(reason)
		}
		segments, lang, err := tr(context.Background(), path)
		if err != nil || lang != "zh" || len(segments) != 2 || segments[0].StartMs != 0 || segments[0].EndMs != 1250 || segments[1].StartMs != 1750 || segments[1].Text != "第二句" {
			t.Fatalf("transcribe %+v %v", segments, err)
		}
	}
	invoke(s.shopClipTranscriberFor(user.ID))
	if err := db.Model(&model.UserGroup{}).Where("code = ?", model.DefaultUserGroupCode).Update("all_channels", false).Error; err != nil {
		t.Fatal(err)
	}
	s.invalidateUserGroups()
	if tr, reason := s.shopClipTranscriberFor(user.ID); tr != nil || reason == "" {
		t.Fatal("user without channel access accepted")
	}
	if err := db.Model(&model.UserGroup{}).Where("code = ?", model.DefaultUserGroupCode).Update("all_channels", true).Error; err != nil {
		t.Fatal(err)
	}
	s.invalidateUserGroups()
	input.Language = "auto"
	if _, err := s.UpdateShopClipASR(admin, input); err != nil {
		t.Fatal(err)
	}
	invoke(s.shopClipTranscriberFor(user.ID))
	unchanged, err := s.repo.SystemSetting(videoReplicationSettingKey)
	if err != nil || unchanged.ValueJSON != original {
		t.Fatal("replication changed", err)
	}
	const inherited = `{"asr":{"mode":"model","language":"ja","model":{"channelModelId":"selected"}}}`
	if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: inherited}); err != nil {
		t.Fatal(err)
	}
	invoke(s.videoReplicationTranscriberFor(user.ID))
	input.Language = "zh"
	if _, err := s.UpdateShopClipASR(admin, input); err != nil {
		t.Fatal(err)
	}
	tr, reason := s.shopClipTranscriberFor(user.ID)
	if tr == nil {
		t.Fatal(reason)
	}
	if _, _, err := tr(context.Background(), path); err == nil || strings.Contains(err.Error(), "private-upstream-detail") {
		t.Fatal("unfiltered channel error", err)
	}
	t.Setenv(shopClipWhisperEnv, upstream.URL)
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", "selected").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if tr, reason := s.shopClipTranscriberFor(user.ID); tr != nil || reason == "" {
		t.Fatal("silently switched to another provider")
	}
	if st, err := s.AdminShopClipASR(admin); err != nil || st.Source != "unavailable" {
		t.Fatalf("disabled: %+v %v", st, err)
	}
	if st, err := s.UpdateShopClipASR(admin, nil); err != nil || st.Source != "inherited" || st.ChannelModelID != "" {
		t.Fatalf("reset: %+v %v", st, err)
	}
	if row, err := s.repo.SystemSetting(videoReplicationSettingKey); err != nil || row.ValueJSON != inherited || calls.Load() != 4 {
		t.Fatal("unexpected replication write or ASR call", err)
	}
}

func TestShopClipASRRequiresSegmentTimestamps(t *testing.T) {
	for _, body := range []string{`{"text":"仅返回文字"}`, `{"segments":[{"end":1,"text":"无起点"}]}`, `{"segments":[{"start":0,"text":"无终点"}]}`, `{"segments":[{"start":1,"end":0.2,"text":"倒序"}]}`, `{"segments":null}`} {
		if _, _, err := decodeShopClipASR([]byte(body)); err == nil || !strings.Contains(err.Error(), "时间戳") {
			t.Errorf("missing timestamps accepted: %s", body)
		}
	}
	if segments, _, err := decodeShopClipASR([]byte(`{"segments":[]}`)); err != nil || len(segments) != 0 {
		t.Fatal("silence misclassified", err)
	}
}

func TestShopClipASRProtocolRequiresSegmentSupport(t *testing.T) {
	meta := protocol.Metadata{ID: "custom", Create: "/v1/audio/transcriptions", Parameters: []protocol.Parameter{{Name: "timestamp_granularities[]", Values: []string{"segment"}}}}
	if !supportsClipSegments(meta, "custom-asr") {
		t.Fatal("explicit segment support ignored")
	}
	meta.Parameters[0].Values = []string{"word"}
	if supportsClipSegments(meta, "custom-asr") {
		t.Fatal("word-only ASR accepted")
	}
	meta.Create = "/audio/speech"
	meta.Parameters[0].Values = []string{"segment"}
	if supportsClipSegments(meta, "whisper-1") {
		t.Fatal("wrong protocol accepted by name")
	}
	meta.ID = "openai-audio"
	if supportsClipSegments(meta, "gpt-4o-transcribe") {
		t.Fatal("text-only output accepted")
	}
}
