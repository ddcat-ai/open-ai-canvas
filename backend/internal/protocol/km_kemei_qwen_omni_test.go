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

const kemeiOmniID = "km-kemei-qwen-omni"

func kemeiOmniRequest() GenerationRequest {
	return GenerationRequest{Capability: CapabilityText, Model: "qwen3.8-omni-flash", Prompt: "总结素材", Instructions: "请用中文回答"}
}

func TestKemeiQwenOmniPackageAndSourceMatch(t *testing.T) {
	root := filepath.Join("..", "..", "..", "plugin-packages")
	raw, err := os.ReadFile(filepath.Join(root, kemeiOmniID+".yingce-plugin"))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := ParsePluginPackage(raw)
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(filepath.Join(root, kemeiOmniID, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	if err := json.Unmarshal(source, &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(pkg.ManifestRaw, &b); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("package manifest differs from source")
	}
	p := pkg.Manifest.Contributes.Providers[0]
	if p.ID != kemeiOmniID || p.BaseURL != "https://ai.kemeitv.cn/v1" || p.Auth.Type != "bearer" || p.Auth.Field != "apiKey" || !reflect.DeepEqual(p.Capabilities, []Capability{CapabilityText}) || p.RequiresPublicMediaURLs {
		t.Fatalf("invalid protocol contract: %+v", p)
	}
	if !strings.Contains(pkg.Manifest.Metadata.Documentation, "input_audio") || len(pkg.Files["docs/interface.md"]) == 0 {
		t.Fatal("embedded interface documentation missing")
	}
}

func TestKemeiQwenOmniMixedInputsAndOptions(t *testing.T) {
	a := officialPackageAdapter(t, kemeiOmniID+".yingce-plugin", kemeiOmniID)
	r := kemeiOmniRequest()
	r.Messages = []Message{{Role: "user", Content: "之前的问题"}, {Role: "assistant", Content: "之前的回答"}}
	r.Images = []MediaReference{{DataURL: "data:image/png;base64,QUJD"}}
	r.Videos = []MediaReference{{DataURL: "data:video/mp4;base64,QUJD"}}
	r.Audios = []MediaReference{{URL: "https://media.example/voice.wav?sig=fixture#time"}}
	r.ProviderOptions = map[string]map[string]any{kemeiOmniID: {"stream": true, "temperature": 0.3, "reasoning_effort": "medium", "response_format": map[string]any{"type": "json_object"}}}
	r.Extra = map[string]any{"max_tokens": 256}
	spec, err := a.BuildCreate(context.Background(), RequestContext{Request: r})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Path != "/v1/chat/completions" || !spec.OriginPath || spec.Method != "POST" {
		t.Fatalf("wrong route: %+v", spec)
	}
	body := manifestTestBody(t, spec)
	if body["model"] != "qwen3.8-omni-flash" || body["stream"] != true || body["reasoning_effort"] != "medium" || body["max_tokens"] != float64(256) || body["temperature"] != 0.3 {
		t.Fatalf("wrong options: %#v", body)
	}
	if !reflect.DeepEqual(body["modalities"], []any{"text"}) || body["audio"] != nil || body["thinking_budget"] != nil || body["enable_audio"] != nil {
		t.Fatalf("incorrect output modalities: %#v", body)
	}
	if body["stream_options"].(map[string]any)["include_usage"] != true {
		t.Fatal("stream usage missing")
	}
	messages := body["messages"].([]any)
	if len(messages) != 4 {
		t.Fatalf("history lost: %#v", messages)
	}
	if messages[0].(map[string]any)["role"] != "system" || messages[0].(map[string]any)["content"] != "请用中文回答" || messages[2].(map[string]any)["content"] != "之前的回答" {
		t.Fatal("text history changed")
	}
	parts := messages[3].(map[string]any)["content"].([]any)
	if len(parts) != 4 {
		t.Fatalf("parts: %#v", parts)
	}
	if parts[1].(map[string]any)["image_url"].(map[string]any)["url"] != r.Images[0].DataURL || parts[2].(map[string]any)["video_url"].(map[string]any)["url"] != r.Videos[0].DataURL {
		t.Fatal("complete images/videos lost")
	}
	audio := parts[3].(map[string]any)
	if audio["type"] != "input_audio" || audio["input_audio"].(map[string]any)["data"] != r.Audios[0].URL || audio["input_audio"].(map[string]any)["format"] != "wav" {
		t.Fatalf("audio malformed: %#v", audio)
	}
}

func TestKemeiQwenOmniAudioFormatsAndHistory(t *testing.T) {
	a := officialPackageAdapter(t, kemeiOmniID+".yingce-plugin", kemeiOmniID)
	for _, tc := range []struct {
		name       string
		media      MediaReference
		options    map[string]any
		wantFormat string
	}{
		{"inline wav", MediaReference{DataURL: "data:audio/wav;base64,QUJD"}, nil, "wav"},
		{"inline mp3", MediaReference{DataURL: "data:audio/mpeg;base64,QUJD"}, nil, "mp3"},
		{"remote MIME", MediaReference{URL: "https://media.example/download?id=wav", MIMEType: "audio/mpeg"}, nil, "mp3"},
		{"remote extension", MediaReference{URL: "https://media.example/VOICE.MP3?sig=wav"}, nil, "mp3"},
		{"remote option", MediaReference{URL: "https://media.example/download?id=123"}, map[string]any{"audio_format": "wav"}, "wav"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := kemeiOmniRequest()
			r.Audios = []MediaReference{tc.media}
			r.ProviderOptions = map[string]map[string]any{kemeiOmniID: tc.options}
			spec, err := a.BuildCreate(context.Background(), RequestContext{Request: r})
			if err != nil {
				t.Fatal(err)
			}
			body := manifestTestBody(t, spec)
			parts := body["messages"].([]any)[1].(map[string]any)["content"].([]any)
			audio := parts[1].(map[string]any)["input_audio"].(map[string]any)
			if audio["format"] != tc.wantFormat {
				t.Fatalf("format: %#v", audio)
			}
		})
	}
	r := kemeiOmniRequest()
	r.Prompt = ""
	r.Messages = []Message{{Role: "user", Content: []any{map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": "QUJD", "format": "wav"}}, map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://media.example/a.png", "detail": "high"}}}}}
	spec, err := a.BuildCreate(context.Background(), RequestContext{Request: r})
	if err != nil {
		t.Fatal(err)
	}
	parts := manifestTestBody(t, spec)["messages"].([]any)[1].(map[string]any)["content"].([]any)
	if parts[0].(map[string]any)["input_audio"].(map[string]any)["data"] != "data:audio/wav;base64,QUJD" || parts[1].(map[string]any)["image_url"].(map[string]any)["detail"] != "high" {
		t.Fatalf("history lost: %#v", parts)
	}
}

func TestKemeiQwenOmniRejectsUnsupportedPayloads(t *testing.T) {
	a := officialPackageAdapter(t, kemeiOmniID+".yingce-plugin", kemeiOmniID)
	for _, tc := range []struct {
		name   string
		modify func(*GenerationRequest)
	}{
		{"empty URL", func(r *GenerationRequest) { r.Videos = []MediaReference{{}} }},
		{"bad base64", func(r *GenerationRequest) { r.Images = []MediaReference{{DataURL: "data:image/png;base64,broken"}} }},
		{"gs URL", func(r *GenerationRequest) { r.Videos = []MediaReference{{URL: "gs://bucket/a.mp4"}} }},
		{"audio missing format", func(r *GenerationRequest) {
			r.Audios = []MediaReference{{URL: "https://media.example/download?id=wav"}}
		}},
		{"nonuser media", func(r *GenerationRequest) {
			r.Messages = []Message{{Role: "assistant", Content: []any{map[string]any{"type": "video_url", "video_url": map[string]any{"url": "https://media.example/a.mp4"}}}}}
		}},
		{"unknown content", func(r *GenerationRequest) {
			r.Messages = []Message{{Role: "user", Content: []any{map[string]any{"type": "unknown"}}}}
		}},
		{"audio output", func(r *GenerationRequest) {
			r.ProviderOptions[kemeiOmniID]["audio"] = map[string]any{"voice": "Cherry"}
		}},
		{"audio modality", func(r *GenerationRequest) { r.ProviderOptions[kemeiOmniID]["modalities"] = []any{"text", "audio"} }},
		{"thinking budget", func(r *GenerationRequest) { r.ProviderOptions[kemeiOmniID]["thinking_budget"] = 1000 }},
		{"invalid effort", func(r *GenerationRequest) { r.ProviderOptions[kemeiOmniID]["reasoning_effort"] = "invalid" }},
		{"wrong capability", func(r *GenerationRequest) { r.Capability = CapabilityVideo }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := kemeiOmniRequest()
			r.ProviderOptions = map[string]map[string]any{kemeiOmniID: {}}
			tc.modify(&r)
			if _, err := a.BuildCreate(context.Background(), RequestContext{Request: r}); err == nil {
				t.Fatal("invalid payload accepted")
			}
		})
	}
}

func TestKemeiQwenOmniResponseAndAgent(t *testing.T) {
	a := officialPackageAdapter(t, kemeiOmniID+".yingce-plugin", kemeiOmniID)
	r := kemeiOmniRequest()
	spec, err := a.BuildCreate(context.Background(), RequestContext{Request: r})
	if err != nil {
		t.Fatal(err)
	}
	body := manifestTestBody(t, spec)
	if body["stream"] != false || body["reasoning_effort"] != "none" {
		t.Fatalf("defaults: %#v", body)
	}
	response, err := a.ParseCreate(context.Background(), []byte(`{"choices":[{"message":{"content":"总结结果","reasoning_content":"推理过程"}}],"usage":{"prompt_tokens":21,"completion_tokens":8,"prompt_tokens_details":{"audio_tokens":5}}}`))
	if err != nil || response.Status != StatusSucceeded || response.Result.Text != "总结结果" || response.Result.Reasoning != "推理过程" || response.Result.Usage == nil {
		t.Fatalf("response: %+v %v", response, err)
	}
	for _, raw := range []string{`{"error":{"code":"invalid_request","message":"bad parameter"}}`, `{"error":{"message":"bad parameter"}}`} {
		failed, err := a.ParseCreate(context.Background(), []byte(raw))
		if err == nil && failed.Status != StatusFailed {
			t.Fatalf("error became success: %+v", failed)
		}
	}
	agent := a.(AgentAdapter)
	rawMessage := []any{map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"id": "call_1", "type": "function", "function": map[string]any{"name": "inspect", "arguments": "{}"}}}}, map[string]any{"role": "tool", "tool_call_id": "call_1", "content": "ok"}}
	spec, err = agent.BuildAgent(context.Background(), AgentRequestContext{Model: r.Model, Request: map[string]any{"chatCompletion": map[string]any{"messages": rawMessage, "stream": true, "reasoning_effort": "high", "tools": []any{map[string]any{"type": "function", "function": map[string]any{"name": "inspect"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	body = manifestTestBody(t, spec)
	if !reflect.DeepEqual(body["messages"], rawMessage) || body["stream"] != true || body["reasoning_effort"] != "high" || body["tools"] == nil {
		t.Fatalf("agent wire changed: %#v", body)
	}
	parsed, err := agent.ParseAgent(context.Background(), []byte(`{"choices":[{"message":{"tool_calls":[{"id":"call_1","function":{"name":"inspect","arguments":"{}"}}]}}]}`))
	if err != nil || len(parsed.ToolCalls) != 1 || parsed.ToolCalls[0].ID != "call_1" || parsed.ToolCalls[0].Name != "inspect" {
		t.Fatalf("tool call: %+v %v", parsed, err)
	}
}
