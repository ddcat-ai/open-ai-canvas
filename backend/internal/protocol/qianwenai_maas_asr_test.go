package protocol

import (
	"context"
	"reflect"
	"testing"
)

func TestQianwenaiMaasASRPackage(t *testing.T) {
	const id = "qianwenai-maas-asr"
	const model = "qwen-audio-3.1-asr-flash"
	adapter := officialPackageAdapter(t, id+".yingce-plugin", id)
	meta := adapter.Metadata()
	if meta.Version != "2.0.0" || !meta.Kind.IsProcessing() || !reflect.DeepEqual(meta.Categories, []Capability{CapabilityAudio}) || meta.InputMedia["audio"].MaxDurationSeconds != 300 {
		t.Fatal("expected a short audio transcription profile")
	}
	ctx := context.Background()
	audio := MediaReference{Kind: "audio", DataURL: "data:audio/wav;base64,QUJD", MIMEType: "audio/wav"}
	request := GenerationRequest{Capability: CapabilityAudio, Model: model, Audios: []MediaReference{audio}}
	create, err := adapter.BuildCreate(ctx, RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	if create.Method != "POST" || create.Path != "/api/v1/services/aigc/multimodal-generation/generation" || !create.OriginPath || create.ContentType != "application/json" || create.Headers["X-DashScope-SSE"] != "disable" {
		t.Fatalf("unexpected Qianwen request: %+v", create)
	}
	body := manifestTestBody(t, create)
	if body["model"] != model || firstPathValue(body, "input.messages.0.content.0.input_audio.data") != audio.DataURL ||
		firstPathValue(body, "input.messages.0.content.0.type") != "input_audio" || firstPathValue(body, "input.messages.0.role") != "user" ||
		!reflect.DeepEqual(body["parameters"], map[string]any{"format": "wav"}) {
		t.Fatalf("unexpected Qianwen payload: %#v", body)
	}
	parsed, err := adapter.ParseCreate(ctx, []byte(`{"output":{"text":"完整转写","sentence":{"text":"转写"}},"usage":{"input_tokens":78,"output_tokens":16,"total_tokens":94}}`))
	if err != nil || parsed.Status != StatusSucceeded || parsed.Result == nil || parsed.Result.Text != "完整转写" || manifestInt(parsed.Result.Usage["input_tokens"]) != 78 || manifestInt(parsed.Result.Usage["output_tokens"]) != 16 {
		t.Fatalf("transcription or usage lost: %+v %v", parsed, err)
	}
	failure, err := adapter.ParseCreate(ctx, []byte(`{"code":"InvalidParameter","message":"bad audio"}`))
	if err != nil || failure.Status != StatusFailed || failure.Message != "bad audio" {
		t.Fatalf("business error lost: %+v %v", failure, err)
	}

	request.Audios = []MediaReference{{Kind: "audio", URL: "https://example.com/sample.mp3", MIMEType: "audio/mpeg"}}
	request.ProviderOptions = map[string]map[string]any{id: {"vocabulary": map[string]any{"影策": 5}, "speaker_diarization_enabled": true}}
	create, err = adapter.BuildCreate(ctx, RequestContext{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	body = manifestTestBody(t, create)
	if firstPathValue(body, "input.messages.0.content.0.input_audio.data") != request.Audios[0].URL ||
		!reflect.DeepEqual(body["parameters"], map[string]any{"format": "mp3", "vocabulary": map[string]any{"影策": float64(5)}, "speaker_diarization_enabled": true}) {
		t.Fatalf("URL and recognition options: %#v", body)
	}
	for name, change := range map[string]func(*GenerationRequest){
		"text-request": func(req *GenerationRequest) { req.Capability = CapabilityText },
		"wrong-model":  func(req *GenerationRequest) { req.Model = "qwen3-asr-flash" },
		"no-audio":     func(req *GenerationRequest) { req.Prompt = "not an audio"; req.Audios = nil },
		"multiple":     func(req *GenerationRequest) { req.Audios = []MediaReference{audio, audio} },
		"invalid":      func(req *GenerationRequest) { req.Audios[0].DataURL = "data:audio/wav;base64,NOTBASE64" },
		"too-long":     func(req *GenerationRequest) { req.Audios[0].Metadata = map[string]any{"durationMs": 300001} },
		"too-many-languages": func(req *GenerationRequest) {
			req.ProviderOptions = map[string]map[string]any{id: {"language_hints": []string{"zh", "en", "ru", "es", "fr"}}}
		},
		"speaker-and-language": func(req *GenerationRequest) {
			req.ProviderOptions = map[string]map[string]any{id: {"language_hints": []string{"zh"}, "speaker_diarization_enabled": true}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			req := GenerationRequest{Capability: CapabilityAudio, Model: model, Audios: []MediaReference{audio}}
			change(&req)
			if _, err := adapter.BuildCreate(ctx, RequestContext{Request: req}); err == nil {
				t.Fatal("invalid transcription request accepted")
			}
		})
	}
}
