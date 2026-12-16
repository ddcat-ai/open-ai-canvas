package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
)

func TestVideoInputAgentFailureDoesNotFallbackToFrames(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	svc, db := mockEcommerceAgentService(t)
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	svc.pluginRuntime = &pluginRuntime{registry: loadOfficialFallbackRegistry()}
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		encoded, _ := json.Marshal(body)
		if !strings.Contains(string(encoded), `"video_url":{"url":"data:video/mp4;base64,dmlkZW8="}`) || strings.Contains(string(encoded), `"image_url"`) {
			t.Errorf("agent must send the owned full video: %s", encoded)
		}
		http.Error(w, "upstream native video failure", http.StatusGatewayTimeout)
	}))
	defer upstream.Close()
	channel := model.ModelChannel{ID: "no-fallback-channel", Scope: model.ChannelScopeSystem, Enabled: true, Name: "Local video test", BaseURL: upstream.URL, APIKey: "fixture-key", APIFormat: "openai"}
	selected := model.ChannelModel{ID: "no-fallback-model", ChannelID: channel.ID, ModelKey: "qwen3.8-omni-flash", ProviderModelKey: "qwen3.8-omni-flash", Capability: "text", Protocol: model.ChannelInterfaceType("km-kemei-qwen-omni"), Enabled: true, PriceConfigured: true}
	profile := DefaultModelCapabilityConfigForModel(string(selected.Protocol), selected.ModelKey)
	profile.Text.References.MaxVideos = 1
	profile.Text.References.MaxImages = 1
	profile.MediaTransport = &ReferenceMediaTransport{Video: "base64"}
	selected.CapabilityConfigJSON = mustEncodeModelCapabilityConfig(t, profile)
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.SaveChannelModel(&selected); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(svc.dataDir, "resources"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svc.dataDir, "resources", "full.mp4"), []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&model.Resource{ID: "owned-full-video", UserID: "owner", Kind: "video", Status: model.ResourceStatusReady, MimeType: "video/mp4", Provider: "local", ObjectKey: "full.mp4", Size: 5, DurationMs: 4000},
		&model.CanvasProject{ID: "owned-video-canvas", UserID: "owner", PayloadJSON: `{"nodes":[{"id":"video-node","type":"video","title":"Full video","metadata":{"storageKey":"resource:owned-full-video","status":"ready"}}],"edges":[]}`},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "owned-video-canvas", ChannelID: channel.ID, ChannelModelKey: selected.ModelKey, Model: selected.ModelKey}}
	var call cloudAgentCall
	call.Function.Name = "analyze_video"
	call.Function.Arguments = `{"nodeId":"video-node"}`
	result, err := cloudAgentAnalyzeVideo(svc.repo, "owner", state, call, svc)
	if err == nil || result != nil {
		t.Fatalf("native failure must reach caller: result=%v error=%v", result, err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("agent provider calls = %d, want exactly 1 without frame fallback: %v", got, err)
	}
}

func TestVideoInputUnderstandShotsFailureDoesNotRetry(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	for _, failure := range []string{"gateway_timeout", "request_deadline"} {
		t.Run(failure, func(t *testing.T) {
			svc, _ := mockEcommerceAgentService(t)
			svc.pluginRuntime = &pluginRuntime{registry: loadOfficialFallbackRegistry()}
			var calls atomic.Int32
			const video = "data:video/mp4;base64,dmlkZW8="
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				encoded, _ := json.Marshal(body)
				if r.URL.Path != "/v1/chat/completions" || !strings.Contains(string(encoded), `"video_url":{"url":"`+video+`"}`) || strings.Contains(string(encoded), `"image_url"`) || !strings.Contains(string(encoded), "V1-S1") {
					t.Errorf("expected full video and shot timing in native request: %s %s", r.URL.Path, encoded)
				}
				if failure == "request_deadline" {
					select {
					case <-r.Context().Done():
					case <-time.After(2 * time.Second):
					}
					return
				}
				http.Error(w, "upstream video understanding timed out", http.StatusGatewayTimeout)
			}))
			defer upstream.Close()
			profile := DefaultModelCapabilityConfigForModel("km-kemei-qwen-omni", "qwen3.8-omni-flash")
			profile.Text.References.MaxVideos = 1
			timeout := 5 * time.Second
			if failure == "request_deadline" {
				timeout = 200 * time.Millisecond
			}
			cfg := ecommerceProviderConfig{TextTimeout: timeout, TextProvider: &providerConfig{
				InterfaceType: "km-kemei-qwen-omni", BaseURL: upstream.URL, Model: "qwen3.8-omni-flash", APIKey: "fixture-key", CapabilityConfig: profile,
			}}
			analysis := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{{
				Name: "four-second-reference.mp4", Primary: true, DurationMs: 4000, HasAudio: true,
				Shots: []VideoReplicationSourceShot{{Index: 0, StartMs: 0, EndMs: 4000}},
			}}}
			err := svc.understandVideoReplicationShots(context.Background(), cfg, "no-retry-project", analysis, nil, nil, []string{video}, false)
			if err == nil {
				t.Fatal("upstream failure was swallowed")
			}
			if failure == "gateway_timeout" && !strings.Contains(err.Error(), "upstream video understanding timed out") {
				t.Fatalf("expected upstream 504 error detail, got %v", err)
			}
			if failure == "request_deadline" && !strings.Contains(strings.ToLower(err.Error()), "deadline") && !strings.Contains(strings.ToLower(err.Error()), "timeout") {
				t.Fatalf("expected request timeout, got %v", err)
			}
			if got := calls.Load(); got != 1 {
				t.Fatalf("billable video request count = %d, want exactly 1; error = %v", got, err)
			}
		})
	}
}
