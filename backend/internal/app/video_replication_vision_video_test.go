package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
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
					if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture-key" || !strings.Contains(string(encoded), `"video_url":{"url":"https://media.example/full.mp4"}`) {
						t.Errorf("compatible video request: %s %s", r.URL.Path, encoded)
					}
					_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\":true}"}}]}`))
				}
			}))
			defer upstream.Close()
			profile := DefaultModelCapabilityConfigForModel(wire, "gemini-test")
			profile.Text.References.MaxVideos = 1
			cfg := ecommerceProviderConfig{TextTimeout: time.Second * 5, TextProvider: &providerConfig{InterfaceType: wire, BaseURL: upstream.URL, Model: "gemini-test", APIKey: "fixture-key", CapabilityConfig: profile}}
			if err := validateVideoReplicationVisionProtocol(cfg); err != nil {
				t.Fatal(err)
			}
			video := "data:video/mp4;base64,dmlkZW8="
			if wire == "a6api-chat" {
				video = "https://media.example/full.mp4"
			}
			var result map[string]any
			if err := svc.ecommerceMultimodalJSON(context.Background(), cfg, "test", "system", "watch", nil, []string{video}, &result); err != nil || result["ok"] != true || calls != 1 {
				t.Fatalf("result=%v calls=%d error=%v", result, calls, err)
			}
		})
	}
}

func TestVideoReplicationVisionProtocolsRespectModelCapabilities(t *testing.T) {
	for _, wire := range defaultNativeVideoProtocols {
		t.Run(wire, func(t *testing.T) {
			profile := DefaultModelCapabilityConfigForModel(wire, "gemini-test")
			profile.Text.References.MaxVideos = 1
			cfg := ecommerceProviderConfig{TextProvider: &providerConfig{InterfaceType: wire, CapabilityConfig: profile}}
			if err := validateVideoReplicationVisionProtocol(cfg); err != nil {
				t.Fatal(err)
			}
			if inline := videoReplicationUsesInlineMedia(cfg); inline != (wire == "chat-completion") {
				t.Fatalf("inline=%v for %s", inline, wire)
			}
			profile.Text.References.MaxVideos = 0
			if validateVideoReplicationVisionProtocol(cfg) == nil || videoReplicationUsesInlineMedia(cfg) {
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
		if validateVideoReplicationVisionProtocol(ecommerceProviderConfig{TextProvider: &providerConfig{InterfaceType: wire, CapabilityConfig: profile}}) == nil {
			t.Fatalf("accepted image-only or unavailable protocol %s", wire)
		}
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
