package protocol

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

func mimoProtocolAdapter(t *testing.T, id string) Adapter {
	t.Helper()
	return officialPackageAdapter(t, id+".yingce-plugin", id)
}

func TestXiaomiMiMoTextModelsAndRoutes(t *testing.T) {
	routes := map[string]string{"xiaomi-mimo-chat": "/v1/chat/completions", "xiaomi-mimo-responses": "/v1/responses", "xiaomi-mimo-anthropic": "/anthropic/v1/messages"}
	for id, path := range routes {
		for _, model := range []string{"mimo-v2.6-flash", "mimo-v2.6-pro", "mimo-v2.6-pro-ultraspeed"} {
			t.Run(id+"/"+model, func(t *testing.T) {
				options := map[string]any{"stream": false, "temperature": 0, "top_p": 0.1}
				maxKey := "max_tokens"
				if id == "xiaomi-mimo-responses" {
					options["reasoning"] = map[string]any{"effort": "none"}
					maxKey = "max_output_tokens"
				} else {
					options["thinking"] = map[string]any{"type": "disabled"}
					if id == "xiaomi-mimo-chat" {
						maxKey = "max_completion_tokens"
					}
				}
				options[maxKey] = 32
				request := GenerationRequest{Capability: CapabilityText, Model: model, Prompt: "fixture", ProviderOptions: map[string]map[string]any{id: options}}
				a := mimoProtocolAdapter(t, id)
				spec, err := a.BuildCreate(context.Background(), RequestContext{Request: request})
				if err != nil {
					t.Fatal(err)
				}
				body := manifestTestBody(t, spec)
				if spec.Path != path || !spec.OriginPath || spec.Method != "POST" || body["model"] != model {
					t.Fatalf("spec=%#v body=%#v", spec, body)
				}
				if body["stream"] != false || body["temperature"] != float64(0) || body[maxKey] != float64(32) {
					t.Fatalf("zero/false/limit lost: %#v", body)
				}
			})
		}
	}
}

func TestXiaomiMiMoResponsesAllTextBlocks(t *testing.T) {
	a := mimoProtocolAdapter(t, "xiaomi-mimo-responses")
	payload := []byte(`{"id":"resp-fixture","output":[{"type":"reasoning","summary":[{"type":"summary_text","text":"first "},{"type":"summary_text","text":"second"}]},{"type":"function_call","call_id":"call-1","name":"lookup","arguments":"{}"},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Hello "},{"type":"output_text","text":"world"}]},{"type":"message","content":[{"type":"output_text","text":"!"}]}],"usage":{"input_tokens":3,"output_tokens":5,"total_tokens":8}}`)
	result, err := a.ParseCreate(context.Background(), payload)
	if err != nil {
		t.Fatal(err)
	}
	if result.Result == nil || result.Result.Text != "Hello world!" || result.Result.Reasoning != "first second" {
		t.Fatalf("result=%#v", result.Result)
	}
}

func TestManifestResponseStringNestedFragments(t *testing.T) {
	value := map[string]any{"$literal": []any{[]any{" Hello", " "}, []any{[]any{"world"}, "! "}}}
	if got := manifestResponseString(value, nil); got != "Hello world!" {
		t.Fatalf("nested fragments=%q", got)
	}
}

func TestXiaomiMiMoASRInputAndUsage(t *testing.T) {
	const id = "xiaomi-mimo-asr"
	a := mimoProtocolAdapter(t, id)
	req := GenerationRequest{Capability: CapabilityText, Model: "mimo-v2.5-asr", Audios: []MediaReference{{Kind: "audio", DataURL: "data:audio/wav;base64,QUJD", MIMEType: "audio/wav"}}, ProviderOptions: map[string]map[string]any{id: {"asr_options": map[string]any{"language": "zh"}, "stream": false}}}
	spec, err := a.BuildCreate(context.Background(), RequestContext{Request: req})
	if err != nil {
		t.Fatal(err)
	}
	body := manifestTestBody(t, spec)
	if spec.Path != "/v1/chat/completions" || body["asr_options"].(map[string]any)["language"] != "zh" {
		t.Fatalf("body=%#v", body)
	}
	messages := body["messages"].([]any)
	parts := messages[0].(map[string]any)["content"].([]any)
	part := parts[0].(map[string]any)
	if len(messages) != 1 || len(parts) != 1 || part["type"] != "input_audio" {
		t.Fatalf("messages=%#v", messages)
	}
	result, err := a.ParseCreate(context.Background(), []byte(`{"choices":[{"message":{"content":"识别结果"}}],"usage":{"seconds":4,"prompt_tokens":2,"completion_tokens":3,"total_tokens":5}}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.Result == nil || result.Result.Text != "识别结果" || result.Result.Usage["seconds"] != float64(4) {
		t.Fatalf("result=%#v", result.Result)
	}
	for _, audio := range []MediaReference{{}, {Kind: "audio", URL: "https://media.example/audio.wav", MIMEType: "audio/wav"}} {
		req.Audios = []MediaReference{audio}
		if _, err = a.BuildCreate(context.Background(), RequestContext{Request: req}); err == nil {
			t.Fatalf("invalid ASR input accepted: %#v", audio)
		}
	}
}

func TestXiaomiMiMoAudioModelsAndFormats(t *testing.T) {
	const id = "xiaomi-mimo-tts"
	a := mimoProtocolAdapter(t, id)
	for _, model := range []string{"mimo-v2.5-tts", "mimo-v2.5-tts-voiceclone", "mimo-v2.5-tts-voicedesign"} {
		for _, format := range []string{"wav", "mp3", "pcm", "pcm16"} {
			t.Run(model+"/"+format, func(t *testing.T) {
				audio := map[string]any{"format": format}
				messages := []any{map[string]any{"role": "assistant", "content": "fixture speech"}}
				if strings.HasSuffix(model, "voiceclone") {
					audio["voice"] = "data:audio/wav;base64,QUJD"
				} else if strings.HasSuffix(model, "voicedesign") {
					messages = append([]any{map[string]any{"role": "user", "content": "a calm voice"}}, messages...)
					audio["optimize_text_preview"] = false
				} else {
					audio["voice"] = "Mia"
				}
				req := GenerationRequest{Capability: CapabilityAudio, Model: model, ProviderOptions: map[string]map[string]any{id: {"messages": messages, "audio": audio, "stream": false}}}
				spec, err := a.BuildCreate(context.Background(), RequestContext{Request: req})
				if err != nil {
					t.Fatal(err)
				}
				body := manifestTestBody(t, spec)
				if body["stream"] != false || spec.Path != "/v1/chat/completions" {
					t.Fatalf("body=%#v", body)
				}
				response := fmt.Sprintf(`{"choices":[{"message":{"audio":{"id":"audio-fixture","data":%q},"final_text_preview":"spoken"}}],"usage":{"total_tokens":3}}`, base64.StdEncoding.EncodeToString([]byte("audio bytes")))
				result, err := a.(RequestAwareCreateParser).ParseCreateWithRequest(context.Background(), req, []byte(response))
				if err != nil {
					t.Fatal(err)
				}
				mime := "audio/wav"
				if format == "mp3" {
					mime = "audio/mpeg"
				} else if strings.HasPrefix(format, "pcm") {
					mime = "audio/pcm"
				}
				if result.Result == nil || len(result.Result.Audios) != 1 || !strings.HasPrefix(result.Result.Audios[0].DataURL, "data:"+mime+";base64,") || result.Result.Audios[0].MIMEType != mime {
					t.Fatalf("result=%#v", result.Result)
				}
			})
		}
	}
}

func TestXiaomiMiMoASREncodedLimit(t *testing.T) {
	const prefix = "data:audio/wav;base64,"
	const limit = 10_000_000
	id := "xiaomi-mimo-asr"
	a := mimoProtocolAdapter(t, id)
	payloadSize := ((limit - len(prefix)) / 4) * 4
	for _, extra := range []int{0, 4} {
		req := GenerationRequest{Capability: CapabilityText, Model: "mimo-v2.5-asr", Audios: []MediaReference{{Kind: "audio", MIMEType: "audio/wav", DataURL: prefix + strings.Repeat("A", payloadSize+extra)}}}
		_, err := a.BuildCreate(context.Background(), RequestContext{Request: req})
		if extra == 0 && err != nil {
			t.Fatalf("encoded audio below limit rejected: %v", err)
		}
		if extra > 0 && err == nil {
			t.Fatal("encoded audio above 10 MB accepted")
		}
	}
}

func TestXiaomiMiMoUnsupportedSettingsAndRetiredModels(t *testing.T) {
	cases := []struct {
		id, model string
		options   map[string]any
	}{
		{"xiaomi-mimo-chat", "mimo-v2.5-pro", nil},
		{"xiaomi-mimo-chat", "mimo-v2.6-pro", map[string]any{"reasoning_effort": "high"}},
		{"xiaomi-mimo-responses", "mimo-v2.6-flash", map[string]any{"previous_response_id": "resp-old"}},
		{"xiaomi-mimo-anthropic", "mimo-v2.6-pro", map[string]any{"top_k": 1}},
		{"xiaomi-mimo-tts", "mimo-v2.5-tts", map[string]any{"stream": true}},
	}
	for _, c := range cases {
		req := GenerationRequest{Capability: CapabilityText, Model: c.model, Prompt: "fixture", ProviderOptions: map[string]map[string]any{c.id: c.options}}
		if c.id == "xiaomi-mimo-tts" {
			req.Capability = CapabilityAudio
		}
		if _, err := mimoProtocolAdapter(t, c.id).BuildCreate(context.Background(), RequestContext{Request: req}); err == nil {
			t.Errorf("unsupported setting accepted: %#v", c)
		}
	}
}

func TestXiaomiMiMoTTSMapsPlatformDefaultVoice(t *testing.T) {
	adapter := mimoProtocolAdapter(t, "xiaomi-mimo-tts")
	tests := []struct {
		name, voice, want string
		wantErr           bool
	}{
		{name: "empty", voice: "", want: "mimo_default"},
		{name: "openai default", voice: "alloy", want: "mimo_default"},
		{name: "openai preset list", voice: "nova", want: "mimo_default"},
		{name: "official preset", voice: "冰糖", want: "冰糖"},
		{name: "unknown stays rejected", voice: "made-up", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := GenerationRequest{
				Capability: CapabilityAudio, Model: "mimo-v2.5-tts", Prompt: "你好",
				Extra: map[string]any{"audioVoice": test.voice, "audioFormat": "mp3", "audioSpeed": "1"},
			}
			spec, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request})
			if test.wantErr {
				if err == nil || !strings.Contains(err.Error(), "official preset voice") {
					t.Fatalf("BuildCreate() error = %v, want official preset voice rejection", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			body := manifestTestBody(t, spec)
			audio, ok := body["audio"].(map[string]any)
			if !ok || audio["voice"] != test.want {
				t.Fatalf("audio = %#v, want voice %q", body["audio"], test.want)
			}
			if audio["format"] != "mp3" {
				t.Fatalf("audio format = %#v", audio["format"])
			}
		})
	}
}
