package protocol

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func testVideoInputCapability() MediaInputCapability {
	return MediaInputCapability{Transports: []string{"url", "data-uri"}, MIMETypes: []string{"video/mp4"}, MaxCount: 1, MaxBytes: 3, MaxEncodedBytes: int64(len("data:video/mp4;base64,QUJD")), MaxDurationSeconds: 2, IncludesAudio: true}
}

func TestValidateMediaInputCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		mutate     func(*MediaInputCapability)
	}{
		{"unknown kind", "document", func(c *MediaInputCapability) {}},
		{"missing transports", "video", func(c *MediaInputCapability) { c.Transports = nil }},
		{"missing MIME", "video", func(c *MediaInputCapability) { c.MIMETypes = nil }},
		{"negative count", "video", func(c *MediaInputCapability) { c.MaxCount = -1 }},
		{"negative bytes", "video", func(c *MediaInputCapability) { c.MaxBytes = -1 }},
		{"negative encoded bytes", "video", func(c *MediaInputCapability) { c.MaxEncodedBytes = -1 }},
		{"negative duration", "video", func(c *MediaInputCapability) { c.MaxDurationSeconds = -1 }},
		{"unknown transport", "video", func(c *MediaInputCapability) { c.Transports = []string{"file"} }},
		{"duplicate transport", "video", func(c *MediaInputCapability) { c.Transports = []string{"url", "url"} }},
		{"wildcard MIME", "video", func(c *MediaInputCapability) { c.MIMETypes = []string{"video/*"} }},
		{"wrong MIME kind", "video", func(c *MediaInputCapability) { c.MIMETypes = []string{"audio/mp4"} }},
		{"MIME parameters", "video", func(c *MediaInputCapability) { c.MIMETypes = []string{"video/mp4; codecs=h264"} }},
		{"duplicate MIME", "video", func(c *MediaInputCapability) { c.MIMETypes = []string{"video/mp4", "video/mp4"} }},
		{"audio flag on image", "image", func(c *MediaInputCapability) { c.MIMETypes = []string{"image/png"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testVideoInputCapability()
			tc.mutate(&c)
			if ValidateMediaInputCapabilities(map[string]MediaInputCapability{tc.kind: c}) == nil {
				t.Fatal("invalid contract accepted")
			}
		})
	}
	if err := ValidateMediaInputCapabilities(map[string]MediaInputCapability{"video": testVideoInputCapability()}); err != nil {
		t.Fatal(err)
	}
}

func TestValidateTextMediaInputsLimitsAndReferences(t *testing.T) {
	for _, tc := range []struct {
		name   string
		media  MediaReference
		modify func(*MediaInputCapability)
		want   string
	}{
		{name: "boundary", media: MediaReference{DataURL: "data:video/mp4;base64,QUJD", Metadata: map[string]any{"durationMs": 2000}}},
		{name: "empty", media: MediaReference{}, want: "invalid"},
		{name: "invalid Base64", media: MediaReference{DataURL: "data:video/mp4;base64,%%%"}, want: "invalid"},
		{name: "MIME mismatch", media: MediaReference{DataURL: "data:video/webm;base64,QUJD"}, want: "MIME"},
		{name: "explicit MIME mismatch", media: MediaReference{DataURL: "data:video/mp4;base64,QUJD", MIMEType: "video/webm"}, want: "invalid"},
		{name: "unknown URL MIME", media: MediaReference{URL: "https://media.example/download"}, want: "MIME"},
		{name: "URL MIME", media: MediaReference{URL: "https://media.example/download", MIMEType: "video/mp4"}},
		{name: "URL extension", media: MediaReference{URL: "https://media.example/CLIP.MP4?sig=fixture"}},
		{name: "URL bytes", media: MediaReference{URL: "https://media.example/clip.mp4", Metadata: map[string]any{"sizeBytes": 4}}, want: "maxBytes"},
		{name: "duration fractional excess", media: MediaReference{URL: "https://media.example/clip.mp4", Metadata: map[string]any{"durationMs": 2001}}, want: "maxDurationSeconds"},
		{name: "raw bytes", media: MediaReference{DataURL: "data:video/mp4;base64,QUJD"}, modify: func(c *MediaInputCapability) { c.MaxBytes = 2 }, want: "maxBytes"},
		{name: "full encoded URI", media: MediaReference{DataURL: "data:video/mp4;base64,QUJD"}, modify: func(c *MediaInputCapability) { c.MaxEncodedBytes-- }, want: "maxEncodedBytes"},
		{name: "transport", media: MediaReference{DataURL: "data:video/mp4;base64,QUJD"}, modify: func(c *MediaInputCapability) { c.Transports = []string{"url"} }, want: "transport"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testVideoInputCapability()
			if tc.modify != nil {
				tc.modify(&c)
			}
			err := ValidateTextMediaInputs(GenerationRequest{Capability: CapabilityText, Videos: []MediaReference{tc.media}}, map[string]MediaInputCapability{"video": c})
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %s", err, tc.want)
			}
		})
	}
}

func TestValidateTextMediaInputsHistoryDedupAndLegacy(t *testing.T) {
	video := MediaReference{Kind: "video", DataURL: "data:video/mp4;base64,QUJD"}
	contract := map[string]MediaInputCapability{"video": testVideoInputCapability()}
	request := GenerationRequest{Capability: CapabilityText, Videos: []MediaReference{video}, Inputs: []MediaReference{video}}
	if err := ValidateTextMediaInputs(request, contract); err != nil {
		t.Fatal("duplicated typed/fallback input:", err)
	}
	request.Videos[0].Metadata = map[string]any{"durationMs": 2001}
	if err := ValidateTextMediaInputs(request, contract); err == nil || !strings.Contains(err.Error(), "maxDurationSeconds") {
		t.Fatalf("fallback input erased primary metadata: %v", err)
	}
	request.Videos[0].Metadata = nil
	request.Messages = []Message{{Role: "user", Content: []any{map[string]any{"type": "video_url", "video_url": map[string]any{"url": video.DataURL}}}}}
	if err := ValidateTextMediaInputs(request, contract); err == nil || !strings.Contains(err.Error(), "maxCount") {
		t.Fatalf("history not counted: %v", err)
	}
	if err := ValidateTextMediaInputs(request, nil); err == nil {
		t.Fatal("undeclared history video accepted")
	}
	if err := ValidateTextMediaInputs(GenerationRequest{Capability: CapabilityText, Images: []MediaReference{{}}, Audios: []MediaReference{{}}}, nil); err != nil {
		t.Fatal("legacy image/audio changed:", err)
	}
	if err := ValidateTextMediaInputs(GenerationRequest{Capability: CapabilityVideo, Videos: []MediaReference{video}}, nil); err != nil {
		t.Fatal("non-text validation changed:", err)
	}
	audio := map[string]MediaInputCapability{"audio": {Transports: []string{"url", "data-uri"}, MIMETypes: []string{"audio/wav"}, MaxBytes: 3}}
	for _, value := range []string{"QUJD", "data:audio/wav;base64,QUJD", "https://media.example/download"} {
		request = GenerationRequest{Capability: CapabilityText, Messages: []Message{{Role: "user", Content: []any{map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": value, "format": "wav"}}}}}}
		if err := ValidateTextMediaInputs(request, audio); err != nil {
			t.Fatalf("history audio %s: %v", value, err)
		}
	}
}

func TestTextMediaAudioFormatNamespaceAndPriority(t *testing.T) {
	capabilities := map[string]MediaInputCapability{"audio": {Transports: []string{"url"}, MIMETypes: []string{"audio/flac"}}}
	request := GenerationRequest{Capability: CapabilityText, Audios: []MediaReference{{URL: "https://media.example/download"}}, ProviderOptions: map[string]map[string]any{"selected": {"audio_format": "flac"}, "other": {"audio_format": "wav"}}}
	if err := ValidateTextMediaInputs(request, capabilities, "selected"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateTextMediaInputs(request, capabilities, "other"); err == nil {
		t.Fatal("another namespace altered the selected contract")
	}
	if err := ValidateTextMediaInputs(request, capabilities); err == nil {
		t.Fatal("unselected namespace used")
	}
	request.Audios[0].URL = "https://media.example/clip.wav"
	if err := ValidateTextMediaInputs(request, capabilities, "selected"); err != nil {
		t.Fatal("configured format must precede extension:", err)
	}
	request.Audios[0].MIMEType = "audio/wav"
	if err := ValidateTextMediaInputs(request, capabilities, "selected"); err == nil {
		t.Fatal("configured format overrode explicit MIME")
	}
	adapter := officialPackageAdapter(t, "km-kemei-qwen-omni.yingce-plugin", "km-kemei-qwen-omni")
	for _, format := range []string{"wav", "mp3", "flac", "aac", "ogg", "opus", "mp4", "amr", "3gp", "3gpp", "webm"} {
		r := GenerationRequest{Capability: CapabilityText, Model: "qwen3.8-omni-flash", Audios: []MediaReference{{URL: "https://media.example/download"}}, ProviderOptions: map[string]map[string]any{"km-kemei-qwen-omni": {"audio_format": format}, "other": {"audio_format": "invalid"}}}
		if _, err := adapter.BuildCreate(context.Background(), RequestContext{Request: r}); err != nil {
			t.Fatalf("existing Qwen format %s: %v", format, err)
		}
	}
}

func TestMediaContractNormalizationAndNewProviderID(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", "openai-chat-completions", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err = json.Unmarshal(source, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.Contributes.Providers[0].ID = "future-video-provider"
	manifest.Contributes.Providers[0].InputMedia = map[string]MediaInputCapability{"video": testVideoInputCapability()}
	if err = ValidateManifest(manifest); err != nil {
		t.Fatal(err)
	}
	adapter, err := loadDeclarativeManifestProvider(manifest, 0)
	if err != nil {
		t.Fatal(err)
	}
	original := manifest.Contributes.Providers[0].InputMedia["video"]
	original.Transports[0] = "invalid"
	original.MIMETypes[0] = "video/webm"
	metadata := adapter.Metadata()
	c := metadata.InputMedia["video"]
	c.Transports[0] = "invalid"
	metadata.InputMedia["video"] = c
	if !reflect.DeepEqual(adapter.Metadata().InputMedia["video"], testVideoInputCapability()) {
		t.Fatal("input contract aliases manifest or returned metadata")
	}
	request := GenerationRequest{Capability: CapabilityText, Inputs: []MediaReference{{Kind: "video", DataURL: "data:video/mp4;base64,QUJD"}}}
	spec, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(spec.Body)
	if !strings.Contains(string(encoded), "video_url") {
		t.Fatalf("Inputs-only media lost: %s", encoded)
	}
}

func TestOfficialVideoInputContractsAndArtifactParity(t *testing.T) {
	for _, id := range []string{"openai-chat-completions", "openai-responses", "google-gemini-generate-content", "wagaga-gemini", "a6api", "km-kemei-qwen-omni", "vertex-gemini", "dashscope-qwen-native", "aws-bedrock-converse", "wagaga-glm-chat"} {
		t.Run(id, func(t *testing.T) {
			root := filepath.Join("..", "..", "..", "plugin-packages")
			source, err := os.ReadFile(filepath.Join(root, id, "manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(root, id+".yingce-plugin"))
			if err != nil {
				t.Fatal(err)
			}
			pkg, err := ParsePluginPackage(raw)
			if err != nil {
				t.Fatal(err)
			}
			var a, b any
			if err = json.Unmarshal(source, &a); err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(pkg.ManifestRaw, &b); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(a, b) {
				t.Fatal("source/package manifest mismatch")
			}
			for _, provider := range pkg.Manifest.Contributes.Providers {
				if !containsCapability(provider.Capabilities, CapabilityText) {
					continue
				}
				c, ok := provider.InputMedia["video"]
				if !ok || len(c.Transports) == 0 {
					t.Fatal("video contract missing")
				}
				if id == "km-kemei-qwen-omni" && (c.MaxEncodedBytes != 9999999 || !c.IncludesAudio || pkg.Manifest.Metadata.Version != "1.1.0") {
					t.Fatalf("Qwen contract: %+v", c)
				}
			}
		})
	}
}

func TestAgentTextMediaContractsPreserveToolWire(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", "openai-chat-completions", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(source, &manifest); err != nil {
		t.Fatal(err)
	}
	provider := &manifest.Contributes.Providers[0]
	provider.InputMedia = map[string]MediaInputCapability{"video": testVideoInputCapability()}
	adapter, err := loadDeclarativeManifestProvider(manifest, 0)
	if err != nil {
		t.Fatal(err)
	}
	messages := []any{
		map[string]any{"role": "user", "content": []any{map[string]any{"type": "video_url", "video_url": map[string]any{"url": "data:video/mp4;base64,QUJD"}, "metadata": map[string]any{"durationMs": 2000}}}},
		map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{"id": "call-preserve", "type": "function", "function": map[string]any{"name": "inspect", "arguments": "{}"}}}},
		map[string]any{"role": "tool", "tool_call_id": "call-preserve", "content": "result", "name": "inspect"},
	}
	chat := map[string]any{"messages": messages, "tools": []any{map[string]any{"type": "function", "function": map[string]any{"name": "inspect"}}}, "tool_choice": "auto", "stream": true}
	request := AgentRequestContext{Model: "future-model", Request: map[string]any{"chatCompletion": chat}}
	spec, err := adapter.(AgentAdapter).BuildAgent(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	body := manifestTestBody(t, spec)
	wantMessages, _ := json.Marshal(messages)
	gotMessages, _ := json.Marshal(body["messages"])
	if string(wantMessages) != string(gotMessages) || !reflect.DeepEqual(body["tools"], chat["tools"]) {
		t.Fatalf("tool wire changed: %#v", body)
	}
	provider.InputMedia = nil
	undeclared, err := loadDeclarativeManifestProvider(manifest, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := undeclared.(AgentAdapter).BuildAgent(context.Background(), request); err == nil {
		t.Fatal("raw agent history bypassed video declaration")
	}
	media := messages[0].(map[string]any)["content"].([]any)[0].(map[string]any)
	media["metadata"] = map[string]any{"durationMs": 2001}
	if _, err := adapter.(AgentAdapter).BuildAgent(context.Background(), request); err == nil || !strings.Contains(err.Error(), "maxDurationSeconds") {
		t.Fatalf("raw agent duration bypassed: %v", err)
	}
	media["metadata"] = nil
	media["video_url"] = map[string]any{"url": "data:video/mp4;base64,QUJDRA=="}
	if _, err := adapter.(AgentAdapter).BuildAgent(context.Background(), request); err == nil {
		t.Fatal("raw agent bytes bypassed")
	}
	media["video_url"] = map[string]any{"url": "data:video/mp4;base64,%%%"}
	if _, err := adapter.(AgentAdapter).BuildAgent(context.Background(), request); err == nil {
		t.Fatal("invalid raw agent media accepted")
	}
}

func TestDeclaredChatAudioWire(t *testing.T) {
	for _, id := range []string{"openai-chat-completions", "a6api"} {
		t.Run(id, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", id+".yingce-plugin"))
			if err != nil {
				t.Fatal(err)
			}
			pkg, err := ParsePluginPackage(raw)
			if err != nil {
				t.Fatal(err)
			}
			adapter := officialPackageAdapter(t, id+".yingce-plugin", pkg.Manifest.Contributes.Providers[0].ID)
			for _, history := range []bool{false, true} {
				request := GenerationRequest{Capability: CapabilityText, Model: "audio", Prompt: "transcribe"}
				if history {
					request.Messages = []Message{{Role: "user", Content: []any{map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": "data:audio/wav;base64,QUJD", "format": "wav"}}}}}
				} else {
					request.Audios = []MediaReference{{DataURL: "data:audio/wav;base64,QUJD"}}
				}
				spec, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request})
				if err != nil {
					t.Fatal(err)
				}
				encoded, _ := json.Marshal(spec.Body)
				if !strings.Contains(string(encoded), `"input_audio":{"data":"QUJD","format":"wav"}`) || strings.Contains(string(encoded), `"audio_url"`) {
					t.Fatalf("bad standard Chat audio: %s", encoded)
				}
			}
			_, err = adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{Capability: CapabilityText, Audios: []MediaReference{{URL: "https://media.example/a.wav"}}}})
			if err == nil {
				t.Fatal("undeclared URL audio accepted")
			}
		})
	}
}

func TestWagagaGeminiPreservesHistoricalAndInputsOnlyVideo(t *testing.T) {
	adapter := officialPackageAdapter(t, "wagaga-gemini.yingce-plugin", "wagaga-gemini")
	request := GenerationRequest{Capability: CapabilityText, Model: "gemini", Inputs: []MediaReference{{Kind: "video", DataURL: "data:video/mp4;base64,QUJD"}}, Messages: []Message{{Role: "user", Content: []any{map[string]any{"type": "video_url", "video_url": map[string]any{"url": "data:video/mp4;base64,REVG"}}}}, {Role: "assistant", Content: "earlier"}}}
	spec, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(spec.Body)
	if !strings.Contains(string(encoded), `"data":"QUJD"`) || !strings.Contains(string(encoded), `"data":"REVG"`) {
		t.Fatalf("video lost: %s", encoded)
	}
}
