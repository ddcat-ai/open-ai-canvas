package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVideoReplicationFullVideoProtocolRequests(t *testing.T) {
	for _, wire := range []string{"gemini-generate-content", "a6api-chat"} {
		t.Run(wire, func(t *testing.T) {
			svc, _ := mockEcommerceAgentService(t)
			svc.pluginRuntime = &pluginRuntime{registry: loadOfficialFallbackRegistry()}
			if _, ok := svc.protocolRegistry().Resolve(wire); !ok {
				t.Fatalf("official protocol %s is missing from fixture registry", wire)
			}
			t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
			video := "data:video/mp4;base64,dmlkZW8="
			if wire == "a6api-chat" {
				video = "https://media.example/full.mp4"
			}
			calls := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				encoded, _ := json.Marshal(body)
				if wire == "gemini-generate-content" {
					if r.URL.Path != "/v1beta/models/gemini-test:generateContent" || r.Header.Get("x-goog-api-key") != "fixture-key" || !strings.Contains(string(encoded), `"mimeType":"video/mp4"`) || !strings.Contains(string(encoded), `"data":"dmlkZW8="`) || strings.Contains(string(encoded), `"image_url"`) {
						t.Errorf("native video request: %s %s", r.URL.Path, encoded)
					}
					_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{\"ok\":true}"}]}}]}`))
				} else {
					if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture-key" || !strings.Contains(string(encoded), fmt.Sprintf(`"video_url":{"url":%q}`, video)) {
						t.Errorf("compatible video request: %s %s", r.URL.Path, encoded)
					}
					_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\":true}"}}]}`))
				}
			}))
			defer upstream.Close()
			profile := DefaultModelCapabilityConfigForModel(wire, "gemini-test")
			profile.Text.References.MaxVideos = 1
			cfg := ecommerceProviderConfig{TextTimeout: time.Second * 5, TextProvider: &providerConfig{InterfaceType: wire, BaseURL: upstream.URL, Model: "gemini-test", APIKey: "fixture-key", CapabilityConfig: profile, registry: svc.protocolRegistry()}}
			if err := svc.validateVideoReplicationVisionProtocol(cfg); err != nil {
				t.Fatal(err)
			}
			var result map[string]any
			if _, installed := svc.protocolRegistry().Resolve(wire); !installed {
				if err := svc.ecommerceMultimodalJSON(context.Background(), cfg, "test", "system", "watch", nil, []string{video}, &result); err == nil || calls != 0 {
					t.Fatalf("uninstalled protocol attempted a request: %v", err)
				}
				return
			}
			if err := svc.ecommerceMultimodalJSON(context.Background(), cfg, "test", "system", "watch", nil, []string{video}, &result); err != nil || result["ok"] != true || calls != 1 {
				t.Fatalf("result=%v calls=%d error=%v", result, calls, err)
			}
		})
	}
}

func TestVideoReplicationVisionProtocolsRespectModelCapabilities(t *testing.T) {
	svc := &Service{}
	for _, wire := range []string{"chat-completion", "openai-response", "gemini-generate-content", "wagaga-gemini", "a6api-chat", "km-kemei-qwen-omni"} {
		t.Run(wire, func(t *testing.T) {
			profile := DefaultModelCapabilityConfigForModel(wire, "gemini-test")
			profile.Text.References.MaxVideos = 1
			cfg := ecommerceProviderConfig{TextProvider: &providerConfig{InterfaceType: wire, CapabilityConfig: profile}}
			if err := svc.validateVideoReplicationVisionProtocol(cfg); err != nil {
				t.Fatal(err)
			}
			profile.Text.References.MaxVideos = 0
			if svc.validateVideoReplicationVisionProtocol(cfg) == nil {
				t.Fatal("accepted model without video capability")
			}
		})
	}
}

func TestVideoReplicationRejectsImageOnlyProtocol(t *testing.T) {
	for _, wire := range []string{"chat-completion", "apimart-gemini-vision", "claude-api", "gemini-multimodal-text", "apimart-gemini-video-text"} {
		profile := DefaultModelCapabilityConfigForModel(wire, "test")
		if wire != "chat-completion" {
			profile.Text.References.MaxVideos = 1
		}
		if (&Service{}).validateVideoReplicationVisionProtocol(ecommerceProviderConfig{TextProvider: &providerConfig{InterfaceType: wire, CapabilityConfig: profile}}) == nil {
			t.Fatalf("accepted image-only or unavailable protocol %s", wire)
		}
	}
}

func TestVideoReplicationQwenOmniAnalyzesCompleteReferenceVideo(t *testing.T) {
	bin := requireVideoReplicationFFmpeg(t)
	svc, _ := mockEcommerceAgentService(t)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	config := ecommerceProviderConfig{TextProvider: &providerConfig{InterfaceType: "chat-completion", Model: "qwen3.8-omni-flash", APIKey: "fixture-key"}, TextTimeout: 5 * time.Second}
	svc.pluginRuntime = &pluginRuntime{registry: loadOfficialFallbackRegistry()}
	config.TextProvider.registry = svc.protocolRegistry()
	config.TextProvider.InterfaceType = "km-kemei-qwen-omni"
	config.TextProvider.CapabilityConfig = DefaultModelCapabilityConfigForModel(config.TextProvider.InterfaceType, config.TextProvider.Model)
	config.TextProvider.CapabilityConfig.Text.References.MaxVideos = 1
	if err := svc.validateVideoReplicationVisionProtocol(config); err != nil {
		t.Fatal(err)
	}
	_, _, budget, err := svc.videoReplicationInputBudget(config, 1)
	if err != nil {
		t.Fatal(err)
	}
	if base64.StdEncoding.EncodedLen(int(budget)) > 10_000_000 {
		t.Fatal("Qwen must receive the full encoded video within its size limit")
	}
	ctx := context.Background()
	source := filepath.Join(t.TempDir(), "reference.mp4")
	makeReplicationClip(t, bin, source, 2, 2, true)
	probe, err := probeVideoReplicationFile(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	video, err := prepareVideoReplicationVisionVideo(ctx, bin, source, probe, budget)
	if err != nil {
		t.Fatal(err)
	}
	cuts, err := detectVideoReplicationCuts(ctx, bin, source)
	if err != nil || len(cuts) != 1 {
		t.Fatalf("synthetic reference should have one cut: %v, %v", cuts, err)
	}
	analysis := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{{DurationMs: probe.DurationMs, HasAudio: true}}}
	for i, span := range videoReplicationSpans(cuts, probe.DurationMs) {
		analysis.Videos[0].Shots = append(analysis.Videos[0].Shots, VideoReplicationSourceShot{Index: i, StartMs: span.StartMs, EndMs: span.EndMs})
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model      string   `json:"model"`
			Stream     bool     `json:"stream"`
			Modalities []string `json:"modalities"`
			Messages   []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if r.URL.Path != "/v1/chat/completions" || body.Model != "qwen3.8-omni-flash" || !body.Stream || len(body.Modalities) != 1 || body.Modalities[0] != "text" {
			t.Errorf("unexpected Qwen request: path=%s model=%s stream=%v modalities=%v", r.URL.Path, body.Model, body.Stream, body.Modalities)
		}
		var parts []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			VideoURL struct {
				URL string `json:"url"`
			} `json:"video_url"`
		}
		if len(body.Messages) != 2 || body.Messages[1].Role != "user" || json.Unmarshal(body.Messages[1].Content, &parts) != nil || len(parts) != 2 {
			t.Error("expected the user prompt and one video in the Chat Completions request")
		} else if !strings.Contains(parts[0].Text, "V1-S2") || parts[1].Type != "video_url" || parts[1].VideoURL.URL != video {
			t.Error("request did not carry both shot ranges and the complete video")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		result := `{"summary":{"style":"冷调自然光","editingPace":"前快后慢"},"shots":[{"ref":"V1-S1","shotSize":"近景","camera":"推近"},{"ref":"V1-S2","shotSize":"特写","camera":"固定机位"}]}`
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]string{"content": result}}}})
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
	}))
	defer upstream.Close()
	config.TextProvider.BaseURL = upstream.URL
	var streamed strings.Builder
	ctx = withEcommerceOutputDelta(ctx, func(delta string) { streamed.WriteString(delta) })
	if err := svc.understandVideoReplicationShots(ctx, config, "reference-project", analysis, nil, nil, []string{video}, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(streamed.String(), "V1-S2") {
		t.Fatalf("missing structured shot output in streamed deltas: %q", streamed.String())
	}
	if analysis.Summary.Style != "冷调自然光" || analysis.Summary.EditingPace != "前快后慢" || analysis.Videos[0].Shots[1].Camera != "固定机位" || analysis.Videos[0].Shots[1].StartMs != cuts[0] {
		t.Fatalf("analysis did not preserve reference style, pace and camera timing: %+v", analysis)
	}
}

func TestVideoReplicationFullVideoPreservesTimelineAndAudio(t *testing.T) {
	bin := requireVideoReplicationFFmpeg(t)
	for _, audio := range []bool{true, false} {
		dir := t.TempDir()
		source := filepath.Join(dir, "input.mp4")
		makeReplicationClip(t, bin, source, 2, 2, audio)
		probe, err := probeVideoReplicationFile(context.Background(), source)
		if err != nil {
			t.Fatal(err)
		}
		data, err := prepareVideoReplicationVisionVideo(context.Background(), bin, source, probe, 3<<20)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(data, "data:video/mp4;base64,"))
		if err != nil {
			t.Fatal(err)
		}
		output := filepath.Join(dir, "normalized.mp4")
		if err := os.WriteFile(output, raw, 0600); err != nil {
			t.Fatal(err)
		}
		got, err := probeVideoReplicationFile(context.Background(), output)
		if err != nil || got.DurationMs < 3900 || got.HasAudio != audio || len(raw) > 3<<20 {
			t.Fatalf("probe=%+v size=%d error=%v", got, len(raw), err)
		}
		cuts, err := detectVideoReplicationCuts(context.Background(), bin, output)
		if err != nil || len(cuts) == 0 || cuts[0] < 1800 || cuts[0] > 2200 {
			t.Fatalf("temporal cut lost: %v %v", cuts, err)
		}
	}
}
