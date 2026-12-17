package app

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func TestShopClipQianwenASRProtocolCheck(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", qianwenASRProtocol+".yingce-plugin"))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := protocol.ParsePluginPackage(data)
	if err != nil {
		t.Fatal(err)
	}
	check := RequestProtocolCheck{
		Manifest: pkg.ManifestRaw,
		Request: protocol.GenerationRequest{
			Capability: protocol.CapabilityAudio, Model: "qwen-audio-3.1-asr-flash",
			Audios: []protocol.MediaReference{{Kind: "audio", URL: "https://example.com/speech.wav", MIMEType: "audio/wav"}},
		},
		Phase:    "create",
		Response: json.RawMessage(`{"output":{"sentence":{"sentence_id":1,"begin_time":0,"end_time":1500,"sentence_end":true,"text":"示例"}}}`),
	}
	if _, err := checkDeclarativeRequestProtocol(context.Background(), check); err != nil {
		t.Fatalf("transcript sample rejected: %v", err)
	}
	check.Response = json.RawMessage(`{"output":{"audio_url":"https://example.com/generated.mp3"}}`)
	if _, err := checkDeclarativeRequestProtocol(context.Background(), check); err == nil {
		t.Fatal("a generated audio file cannot substitute for transcription text")
	}
}

func TestShopClipQianwenASRAudioRelease(t *testing.T) {
	s, db := newChannelModelTestService(t)
	runtime, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.pluginRuntime = runtime
	registry := s.protocolRegistry()
	legacy, err := protocol.LoadManifest([]byte(`{
		"apiVersion":"yingce.plugin/v2","id":"qianwenai-maas-asr","name":"旧版转写","version":"1.0.0",
		"contributes":{"providers":[{"id":"qianwenai-maas-asr","label":"旧版转写","capabilities":["text"],
			"scopes":["admin.system-channel"],"create":{"method":"POST","path":"/transcribe"},
			"response":{"text":{"$ref":"response.output.text"}}}]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterRelease(qianwenASRProtocol, "1.0.0", "old", false, true, []protocol.Adapter{legacy}, nil); err != nil {
		t.Fatal(err)
	}
	var digest string
	for _, capability := range []string{"", "audio", "text"} {
		found := false
		for _, item := range s.PluginProviderCatalog("admin.system-channel", capability, false) {
			if item.ID != qianwenASRProtocol {
				continue
			}
			found = true
			if len(item.Releases) != 1 || !item.Releases[0].Current || item.Releases[0].Version != "2.0.0" || !reflect.DeepEqual(item.Categories, []protocol.Capability{protocol.CapabilityAudio}) {
				t.Fatalf("unexpected ASR catalog for %q: %v, %v", capability, item.Categories, item.Releases)
			}
			digest = item.Releases[0].SHA256
		}
		if found != (capability != "text") {
			t.Fatalf("unexpected ASR availability for %q: %t", capability, found)
		}
	}
	if _, err := registry.BoundRelease(qianwenASRProtocol, "old"); err != nil {
		t.Fatalf("existing binding lost: %v", err)
	}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	channel := model.ModelChannel{ID: "asr", UserID: admin.ID, Scope: model.ChannelScopeSystem, Enabled: true, Name: "ASR", BaseURL: "https://example.com", ModelsJSON: `[]`}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	req := ChannelModelRequest{
		ModelKey: "clip-asr", ProviderModelKey: "qwen-audio-3.1-asr-flash",
		Capability: "audio", Protocol: qianwenASRProtocol, ProtocolRelease: digest,
		BillingMode: "token", PriceConfigured: true, InputTokenPriceMicrocredits: 1, OutputTokenPriceMicrocredits: 2,
	}
	saved, err := s.SaveAdminChannelModel(admin, channel.ID, "", req)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Capability != "audio" || saved.ProtocolRelease != digest || saved.BillingMode != "token" || saved.CapabilityConfigJSON != "" {
		t.Fatalf("unexpected ASR model binding: %+v", saved)
	}
	req.ProtocolRelease = "old"
	if _, err := s.SaveAdminChannelModel(admin, channel.ID, saved.ID, req); err == nil || !strings.Contains(err.Error(), "模型能力与请求协议不匹配") {
		t.Fatalf("audio binding accepted a text release or failed for the wrong reason: %v", err)
	}
}

func TestShopClipQianwenASRChannel(t *testing.T) {
	f := newVideoReplicationCostFixture(t)
	s := f.svc
	if err := f.db.AutoMigrate(database.Models()...); err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureDefaultUserGroup(); err != nil {
		t.Fatal(err)
	}
	const modelID = "qwen-audio-3.1-asr-flash"
	const original = `{"asr":{"mode":"vision"},"hotAnalysisCredits":0.5}`
	if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: original}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.ModelChannel{}).Where("id = ?", "ch-1").Updates(map[string]any{
		"base_url": f.upstream.URL + "/compatible-mode/v1", "api_key": "fixture-key",
		"headers_json": `[{"name":"X-Clip-Test","value":"channel"}]`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	// 使用已有 Token 价格档，音频渠道无需文本能力配置。
	if err := f.db.Model(&model.ChannelModel{}).Where("id = ?", "cm-text").Updates(map[string]any{
		"capability": "audio", "model_key": "clip-asr", "protocol": qianwenASRProtocol, "provider_model_key": modelID,
	}).Error; err != nil {
		t.Fatal(err)
	}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	input := ShopClipASRInput{ChannelModelID: "cm-text", Language: "zh"}
	status, err := s.UpdateShopClipASR(admin, &input)
	if err != nil || status.Source != "admin" || len(status.Models) != 1 || status.Models[0].ID != input.ChannelModelID || f.calls.Load() != 0 {
		t.Fatalf("admin ASR selection = %+v, calls=%d, error=%v", status, f.calls.Load(), err)
	}
	if supportsClipSegments(protocol.Metadata{ID: qianwenASRProtocol, Categories: []protocol.Capability{protocol.CapabilityText}}, modelID) ||
		supportsClipSegments(protocol.Metadata{ID: qianwenASRProtocol, Categories: []protocol.Capability{protocol.CapabilityAudio}}, "qwen-audio-3.1-asr-flash-filetrans") || supportsClipSegments(protocol.Metadata{ID: "chat-completion"}, modelID) {
		t.Fatal("model name and protocol must both match")
	}
	path := filepath.Join(t.TempDir(), "sample.wav")
	wav := mimoWAVFixture()
	binary.LittleEndian.PutUint32(wav[24:], 16000)
	binary.LittleEndian.PutUint32(wav[28:], 32000)
	if err := os.WriteFile(path, wav, 0600); err != nil {
		t.Fatal(err)
	}
	f.reply.Store(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/services/aigc/multimodal-generation/generation" || r.Header.Get("Authorization") != "Bearer fixture-key" || r.Header.Get("X-Clip-Test") != "channel" || r.Header.Get("X-DashScope-SSE") != "enable" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("wrong route, credentials or protocol headers: %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		params := map[string]any{"format": "wav", "sample_rate": "16000"}
		if f.calls.Load() == 1 {
			params["language_hints"] = []any{"zh"}
			params["vocabulary"] = map[string]any{"祺元": float64(4), "316L": float64(4)}
		}
		audio := map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(wav)}}
		message := map[string]any{"role": "user", "content": []any{audio}}
		expected := map[string]any{"model": modelID, "parameters": params, "input": map[string]any{"messages": []any{message}}}
		if !reflect.DeepEqual(body, expected) {
			t.Errorf("unexpected upstream payload: %#v", body)
		}
		switch f.calls.Load() {
		case 1:
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			for _, frame := range []string{
				`{"output":{"sentence":{"sentence_id":1,"begin_time":0,"end_time":null,"text":"未定","sentence_end":false}}}`,
				`{"output":{"sentence":{"sentence_id":1,"begin_time":0,"end_time":1250,"text":"第一句","sentence_end":true}}}`,
				`{"output":{"text":"第一句第二句","sentence":{"sentence_id":2,"begin_time":1420,"end_time":3001,"text":"第二句","sentence_end":true}},"usage":{"input_tokens":78,"output_tokens":16,"total_tokens":94,"duration":4},"request_id":"asr-local"}`,
			} {
				_, _ = io.WriteString(w, "data: "+frame+"\r\n\r\n")
			}
		case 2:
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"output":{"sentence":{"sentence_id":1,"begin_time":120,"end_time":6228,"text":"自动识别","sentence_end":true}}}`)
		case 3:
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"code":"InvalidParameter","message":"private-upstream-error","request_id":"asr-failed"}`+"\n\n")
		default:
			http.Error(w, "private-upstream-error", http.StatusBadRequest)
		}
	})
	plan, err := shopClipCreatePlan(ShopClipCreateRequest{
		Title: "本次商品", Mode: "koubo", ReferenceText: "请勿整段发送给语音渠道", ASRHotwords: []string{" 祺元 ", "祺元", "316L"},
	})
	if err != nil || !reflect.DeepEqual(plan.ASRHotwords, []string{"祺元", "316L"}) {
		t.Fatalf("hotwords %+v %v", plan.ASRHotwords, err)
	}
	transcribe, reason := s.shopClipTranscriberFor("owner", plan.ASRHotwords...)
	if transcribe == nil {
		t.Fatal(reason)
	}
	ctx := withVideoReplicationCostScope(context.Background(), "owner", "clip-qianwen")
	segments, _, err := transcribe(ctx, path)
	want := []timelineTranscriptionSegment{{StartMs: 0, EndMs: 1250, Text: "第一句"}, {StartMs: 1420, EndMs: 3001, Text: "第二句"}}
	if err != nil || !reflect.DeepEqual(segments, want) {
		t.Fatalf("segments=%+v err=%v", segments, err)
	}
	logs := f.logs(t)
	orders := f.orders(t)
	if len(logs) != 1 || logs[0].Capability != "audio" || logs[0].ProviderRequestID != "asr-local" || logs[0].InputTokens != 78 || logs[0].OutputTokens != 16 || !logs[0].UsageAvailable {
		t.Fatalf("missing ASR usage, logs=%d", len(logs))
	}
	if len(orders) != 1 || orders[0].Capability != "audio" || orders[0].CostBillingMode != "token" || orderCost(t, orders[0]) != 284 || orders[0].ActualAmountMicrocredits != 0 || orders[0].Status != model.BillingStatusSettled {
		t.Fatalf("unexpected platform billing: %+v", orders)
	}
	input.Language = "auto"
	if _, err := s.UpdateShopClipASR(admin, &input); err != nil {
		t.Fatal(err)
	}
	transcribe, reason = s.shopClipTranscriberFor("owner")
	if transcribe == nil {
		t.Fatal(reason)
	}
	segments, _, err = transcribe(context.Background(), path)
	if err != nil || len(segments) != 1 || segments[0].StartMs != 120 || segments[0].EndMs != 6228 {
		t.Fatalf("single result: %+v %v", segments, err)
	}
	if _, _, err = transcribe(ctx, path); err != errClipASRRequest {
		t.Fatalf("unexpected streaming failure: %v", err)
	}
	logs, orders = f.logs(t), f.orders(t)
	if len(logs) != 2 || len(orders) != 2 {
		t.Fatalf("expected two metered requests, got %d logs and %d orders", len(logs), len(orders))
	}
	if logs[1].Status != model.ApiCallStatusFailed || logs[1].ErrorCode != "InvalidParameter" || orders[1].Status != model.BillingStatusRefunded {
		t.Fatalf("failed stream without usage: status=%v code=%s order=%s", logs[1].Status, logs[1].ErrorCode, orders[1].Status)
	}
	if _, _, err = transcribe(context.Background(), path); err != errClipASRRequest || f.calls.Load() != 4 {
		t.Fatalf("unexpected retry or unmasked error: %d %v", f.calls.Load(), err)
	}
	if stored, err := s.repo.SystemSetting(videoReplicationSettingKey); err != nil || stored.ValueJSON != original {
		t.Fatal("replication setting changed", err)
	}
}

func TestShopClipQianwenASRTimestamps(t *testing.T) {
	const first = `{"sentence_id":1,"begin_time":0,"end_time":1000,"sentence_end":true,"text":"一"}`
	const second = `{"sentence_id":2,"begin_time":1250,"end_time":2420,"sentence_end":true,"text":"二"}`
	snapshot := `{"output":{"sentence":` + second + `,"sentences":[` + first + `,` + second + `]}}`
	got, err := decodeClipQianwenASR([]byte(snapshot), "application/json")
	if err != nil || len(got) != 2 || got[0].Text != "一" || got[1].StartMs != 1250 {
		t.Fatalf("snapshot: %+v %v", got, err)
	}
	for _, body := range []string{
		`{"output":{"text":"纯文字"}}`,
		`{"output":{"sentence":{"sentence_id":1,"text":"尾句","begin_time":0,"end_time":null,"sentence_end":false}}}`,
		`{"output":{"sentence":{"sentence_id":1,"text":"缺少起点","end_time":1000,"sentence_end":true}}}`,
		`{"output":{"sentence":{"sentence_id":1,"text":"逆序","begin_time":100,"end_time":99,"sentence_end":true}}}`,
		`{"output":{"sentence":` + second + `}}`,
		`{"code":"InvalidParameter","message":"private-upstream-error"}`,
		"data: {\"output\":{\"sentence\":" + first + "}}\n\ndata: {\"code\":\"BadRequest\",\"message\":\"private-upstream-error\"}\n\n",
	} {
		contentType := "application/json"
		if strings.HasPrefix(body, "data:") {
			contentType = "text/event-stream"
		}
		if result, err := decodeClipQianwenASR([]byte(body), contentType); err == nil || len(result) > 0 || strings.Contains(err.Error(), "private-upstream-error") {
			t.Fatalf("invalid response: %+v %v", result, err)
		}
	}
}
