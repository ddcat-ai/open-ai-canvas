package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func TestKemeiQwenOmniEcommerceFullVideo(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	const providerID = "km-kemei-qwen-omni"
	svc, _ := mockEcommerceAgentService(t)
	svc.pluginRuntime = &pluginRuntime{registry: loadOfficialFallbackRegistry()}
	calls := 0
	video := "data:video/mp4;base64,dmlkZW8="
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Errorf("incorrect upstream route or auth: %s", r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		encoded, _ := json.Marshal(body)
		if !strings.Contains(string(encoded), `"video_url":{"url":"`+video+`"}`) || strings.Contains(string(encoded), `"image_url"`) || !reflect.DeepEqual(body["modalities"], []any{"text"}) {
			t.Errorf("video timeline must stay intact: %s", encoded)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\":true}"}}]}`))
	}))
	defer upstream.Close()
	profile := DefaultModelCapabilityConfigForModel(providerID, "qwen3.8-omni-flash")
	profile.Text.References.MaxVideos = 1
	cfg := ecommerceProviderConfig{TextTimeout: 30 * time.Second, TextProvider: &providerConfig{InterfaceType: providerID, BaseURL: upstream.URL, Model: "qwen3.8-omni-flash", APIKey: "fixture-key", CapabilityConfig: profile, registry: svc.pluginRuntime.registry}}
	if err := svc.validateVideoReplicationVisionProtocol(cfg); err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := svc.ecommerceMultimodalJSON(context.Background(), cfg, "test", "system", "watch", nil, []string{video}, &result); err != nil || result["ok"] != true || calls != 1 {
		t.Fatalf("result=%v calls=%d error=%v", result, calls, err)
	}
}

func TestKemeiQwenOmniInstalledTextTasks(t *testing.T) {
	allowLoopbackProviderTest(t)
	const providerID = "km-kemei-qwen-omni"
	packagePath := filepath.Join("..", "..", "..", "plugin-packages", providerID+".yingce-plugin")
	packageData, err := os.ReadFile(packagePath)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := protocol.ParsePluginPackage(packageData)
	if err != nil {
		t.Fatal(err)
	}
	// Finish package reconciliation before starting request deadlines: a fresh
	// runtime can spend more than five seconds loading the official catalog.
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	installed := false
	for _, item := range center.list() {
		if item.Manifest.ID == pkg.Manifest.Metadata.ID {
			installed = true
			if item.Status != "enabled" || item.Source != PluginOriginOfficial || item.SHA256 == "" {
				t.Fatalf("installed official package = %#v", item)
			}
		}
	}
	if !installed {
		t.Fatal("the shipped Qwen Omni package was not installed by the real runtime")
	}
	registry := center.registrySnapshot()
	if !registry.IsCapability(providerID, protocol.CapabilityText) {
		t.Fatal("installed Qwen Omni provider does not expose text capability")
	}
	for _, capability := range []protocol.Capability{protocol.CapabilityImage, protocol.CapabilityVideo, protocol.CapabilityAudio} {
		if registry.IsCapability(providerID, capability) {
			t.Fatalf("text-only output provider unexpectedly exposes %s generation", capability)
		}
	}

	const prompt = "Describe every supplied reference, including the video soundtrack."
	const imageURL = "https://media.example.test/reference.png"
	const imageData = "data:image/png;base64,aW1hZ2U="
	const videoURL = "https://media.example.test/full-video-with-audio.mp4"
	const videoData = "data:video/mp4;base64,dmlkZW8="
	const audioData = "data:audio/wav;base64,YXVkaW8="
	const audioURL = "https://media.example.test/recording.mp3?download=1"
	imageBlock := func(value string) any {
		return map[string]any{"type": "image_url", "image_url": map[string]any{"url": value}}
	}
	videoBlock := func(value string) any {
		return map[string]any{"type": "video_url", "video_url": map[string]any{"url": value}}
	}
	audioBlock := func(value, format string) any {
		return map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": value, "format": format}}
	}
	tools := []any{map[string]any{"type": "function", "function": map[string]any{
		"name": "describe_scene", "description": "Describe the supplied scene",
		"parameters": map[string]any{"type": "object", "properties": map[string]any{"summary": map[string]any{"type": "string"}}, "required": []any{"summary"}},
	}}}
	for _, tc := range []struct {
		name    string
		images  []providerMedia
		videos  []providerMedia
		audios  []providerMedia
		options map[string]any
		blocks  []any
	}{
		{name: "text"},
		{name: "images_url_and_data_uri", images: []providerMedia{{URL: imageURL}, {DataURL: imageData, MimeType: "image/png"}}, blocks: []any{imageBlock(imageURL), imageBlock(imageData)}},
		{name: "full_video_url", videos: []providerMedia{{URL: videoURL, MimeType: "video/mp4"}}, blocks: []any{videoBlock(videoURL)}},
		{name: "full_video_data_uri", videos: []providerMedia{{DataURL: videoData, MimeType: "video/mp4"}}, blocks: []any{videoBlock(videoData)}},
		{name: "audio_full_data_uri", audios: []providerMedia{{DataURL: audioData, MimeType: "audio/wav"}}, blocks: []any{audioBlock(audioData, "wav")}},
		{name: "audio_http_url_extension", audios: []providerMedia{{URL: audioURL}}, blocks: []any{audioBlock(audioURL, "mp3")}},
		{name: "audio_http_url_mime_priority", audios: []providerMedia{{URL: audioURL, MimeType: "audio/wav"}}, blocks: []any{audioBlock(audioURL, "wav")}},
		{name: "audio_http_url_configured_format", audios: []providerMedia{{URL: "https://media.example.test/audio"}}, options: map[string]any{"audio_format": "flac"}, blocks: []any{audioBlock("https://media.example.test/audio", "flac")}},
		{name: "mixed_media_tools_and_reasoning", images: []providerMedia{{URL: imageURL}}, videos: []providerMedia{{URL: videoURL}}, audios: []providerMedia{{DataURL: audioData, MimeType: "audio/wav"}, {URL: audioURL}},
			options: map[string]any{"reasoning_effort": "high", "tools": tools, "tool_choice": "auto", "parallel_tool_calls": true},
			blocks:  []any{imageBlock(imageURL), videoBlock(videoURL), audioBlock(audioData, "wav"), audioBlock(audioURL, "mp3")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bodies := make(chan map[string]any, 2)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assertKemeiQwenOmniHTTP(t, r)
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					http.Error(w, "invalid JSON", http.StatusBadRequest)
					return
				}
				bodies <- body
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"id":"omni-json","choices":[{"message":{"role":"assistant","content":"The video contains speech and a scene.","reasoning_content":"Compared all inputs."},"finish_reason":"stop"}],"usage":{"prompt_tokens":17,"completion_tokens":9,"total_tokens":26}}`)
			}))
			defer server.Close()
			input := canvasGenerationInput{Mode: "text", Prompt: prompt,
				Config:          providerConfig{BaseURL: server.URL + "/ignored/base/v1", APIKey: "omni-test-key", Model: "qwen3.8-omni-flash", InterfaceType: providerID},
				ReferenceImages: tc.images, ReferenceVideos: tc.videos, ReferenceAudios: tc.audios,
				Metadata: map[string]any{"providerOptions": map[string]any{providerID: tc.options}},
			}
			ctx, cancel := context.WithTimeout(withProtocolRegistry(context.Background(), registry), 30*time.Second)
			defer cancel()
			result, err := runTextTask(ctx, input)
			if err != nil || result["text"] != "The video contains speech and a scene." || result["mode"] != "text" {
				t.Fatalf("real declarative text task result = %#v, error = %v", result, err)
			}
			if len(bodies) != 1 {
				t.Fatalf("upstream calls = %d, want exactly one", len(bodies))
			}
			body := <-bodies
			assertKemeiQwenOmniBody(t, body, false)
			effort := "none"
			if configured, ok := tc.options["reasoning_effort"].(string); ok {
				effort = configured
			}
			if body["reasoning_effort"] != effort {
				t.Errorf("reasoning_effort = %#v, want %q", body["reasoning_effort"], effort)
			}
			messages, ok := body["messages"].([]any)
			if !ok || len(messages) != 1 {
				t.Fatalf("messages = %#v, want one user message", body["messages"])
			}
			message, _ := messages[0].(map[string]any)
			if message["role"] != "user" {
				t.Fatalf("user message = %#v", message)
			}
			content := message["content"]
			wantBlocks := append([]any{map[string]any{"type": "text", "text": prompt}}, tc.blocks...)
			if !(len(tc.blocks) == 0 && content == prompt) && !reflect.DeepEqual(content, wantBlocks) {
				t.Fatalf("native multimodal content = %#v, want %#v", content, wantBlocks)
			}
			if tc.options["tools"] != nil {
				for _, field := range []string{"tools", "tool_choice", "parallel_tool_calls"} {
					if !reflect.DeepEqual(body[field], tc.options[field]) {
						t.Errorf("%s = %#v, want %#v", field, body[field], tc.options[field])
					}
				}
			}
		})
	}

	t.Run("real_sse_parser_and_usage_log", func(t *testing.T) {
		// Use the existing SQLite log fixture; all setup happens outside the
		// network deadline, including migrations and runtime initialization.
		svc, db := generationLogService(t)
		svc.pluginRuntime = center
		var mu sync.Mutex
		var text, reasoning strings.Builder
		textReceived := make(chan struct{}, 1)
		var captured map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assertKemeiQwenOmniHTTP(t, r)
			if r.Header.Get("Accept") != "text/event-stream" {
				t.Errorf("Accept = %q", r.Header.Get("Accept"))
			}
			if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
				t.Error(err)
				return
			}
			assertKemeiQwenOmniBody(t, captured, true)
			options, _ := captured["stream_options"].(map[string]any)
			if options["include_usage"] != true {
				t.Error("stream request did not ask for the terminal usage chunk")
			}
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			fmt.Fprint(w, "data: {\"id\":\"omni-stream\",\"choices\":[{\"delta\":{\"reasoning_content\":\"Inspect soundtrack.\"}}]}\n\n")
			fmt.Fprint(w, "data: {\"id\":\"omni-stream\",\"choices\":[{\"delta\":{\"content\":\"The scene\"}}]}\n\n")
			w.(http.Flusher).Flush()
			select {
			case <-textReceived:
			case <-time.After(10 * time.Second):
				t.Error("real SSE parser did not emit text before upstream completed")
			}
			fmt.Fprint(w, "data: {\"id\":\"omni-stream\",\"choices\":[{\"delta\":{\"content\":\" has speech.\"},\"finish_reason\":\"stop\"}]}\n\n")
			fmt.Fprint(w, "data: {\"id\":\"omni-stream\",\"choices\":[],\"usage\":{\"prompt_tokens\":21,\"completion_tokens\":8,\"total_tokens\":29,\"prompt_tokens_details\":{\"cached_tokens\":3}}}\n\ndata: [DONE]\n\n")
		}))
		defer server.Close()
		input := canvasGenerationInput{Mode: "text", Prompt: prompt, StreamText: true,
			Config:          providerConfig{BaseURL: server.URL + "/ignored/base", APIKey: "omni-test-key", Model: "qwen3.8-omni-flash", InterfaceType: providerID},
			ReferenceVideos: []providerMedia{{URL: videoURL, MimeType: "video/mp4"}},
			OnTextDelta: func(delta string) {
				mu.Lock()
				text.WriteString(delta)
				mu.Unlock()
				select {
				case textReceived <- struct{}{}:
				default:
				}
			},
			OnReasoningDelta: func(delta string) {
				mu.Lock()
				reasoning.WriteString(delta)
				mu.Unlock()
			},
		}
		ctx, cancel := context.WithTimeout(withProtocolRegistry(context.Background(), registry), 30*time.Second)
		defer cancel()
		ctx = withProviderAnalytics(ctx, svc, model.Task{UserID: "omni-log-user", Type: "canvas_text", Model: input.Config.Model})
		result, err := runTextTask(ctx, input)
		if err != nil || result["text"] != "The scene has speech." || result["reasoning"] != "Inspect soundtrack." {
			t.Fatalf("stream task result = %#v, error = %v", result, err)
		}
		mu.Lock()
		defer mu.Unlock()
		if text.String() != "The scene has speech." || reasoning.String() != "Inspect soundtrack." {
			t.Fatalf("parser callbacks: text=%q reasoning=%q", text.String(), reasoning.String())
		}
		var logs []model.ApiCallLog
		if err := db.Where("user_id = ?", "omni-log-user").Find(&logs).Error; err != nil {
			t.Fatal(err)
		}
		if len(logs) != 1 {
			t.Fatalf("HTTP request logs = %d, want one", len(logs))
		}
		entry := logs[0]
		if entry.Status != model.ApiCallStatusSucceeded || entry.Path != "/v1/chat/completions" || !entry.UsageAvailable || entry.InputTokens != 21 || entry.OutputTokens != 8 || entry.CachedTokens != 3 {
			t.Fatalf("real SSE usage log = %#v", entry)
		}
	})
}

func assertKemeiQwenOmniHTTP(t *testing.T, r *http.Request) {
	t.Helper()
	if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" || r.URL.RawQuery != "" {
		t.Errorf("originPath request = %s %s, want POST /v1/chat/completions", r.Method, r.URL.RequestURI())
	}
	if r.Header.Get("Authorization") != "Bearer omni-test-key" {
		t.Errorf("Authorization = %q, want test Bearer token", r.Header.Get("Authorization"))
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		t.Errorf("Content-Type = %q", r.Header.Get("Content-Type"))
	}
}

func assertKemeiQwenOmniBody(t *testing.T, body map[string]any, stream bool) {
	t.Helper()
	if body["model"] != "qwen3.8-omni-flash" || body["stream"] != stream {
		t.Errorf("model/stream mapping = %#v", body)
	}
	if !reflect.DeepEqual(body["modalities"], []any{"text"}) {
		t.Errorf("modalities = %#v, want text output only", body["modalities"])
	}
}
