package protocol

import (
	"context"
	"strings"
	"testing"
)

func TestVolcengineArkAudioCreateTextAndReferenceAudio(t *testing.T) {
	adapter := officialPackageAdapter(t, "volcengine-ark-audio.yingce-plugin", "volcengine-ark-audio")

	textSpec, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Capability: CapabilityAudio,
		Model:      "doubao-seed-audio-1-5-261128",
		Prompt:     "你好，欢迎使用音频生成。",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if textSpec.Method != "POST" || textSpec.Path != "/api/v3/contents/generations" {
		t.Fatalf("create = %#v", textSpec)
	}
	textBody := manifestTestBody(t, textSpec)
	if textBody["model"] != "doubao-seed-audio-1-5-261128" || textBody["output_format"] != "wav" {
		t.Fatalf("text request = %#v", textBody)
	}
	textContent, ok := textBody["content"].([]any)
	if !ok || len(textContent) != 1 {
		t.Fatalf("content = %#v", textBody["content"])
	}
	item, _ := textContent[0].(map[string]any)
	if item["type"] != "text" || item["text"] != "你好，欢迎使用音频生成。" {
		t.Fatalf("text content = %#v", item)
	}
	if _, exists := textBody["audio_config"]; exists {
		t.Fatalf("text request must omit empty audio_config: %#v", textBody)
	}

	referenceSpec, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
		Capability: CapabilityAudio,
		Model:      "doubao-seed-audio-1-5-261128",
		Prompt:     "用参考音频的声音朗读这句话。",
		Audios:     []MediaReference{{Kind: "audio", URL: "https://cdn.example/voice.wav"}},
		Extra:      map[string]any{"audioFormat": "mp3", "audioSpeed": "1.5"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	referenceBody := manifestTestBody(t, referenceSpec)
	if referenceBody["output_format"] != "mp3" {
		t.Fatalf("output_format = %#v", referenceBody["output_format"])
	}
	referenceContent, ok := referenceBody["content"].([]any)
	if !ok || len(referenceContent) != 2 {
		t.Fatalf("content = %#v", referenceBody["content"])
	}
	reference, _ := referenceContent[1].(map[string]any)
	audioURL, _ := reference["audio_url"].(map[string]any)
	if reference["type"] != "audio_url" || reference["role"] != "reference_audio" || audioURL["url"] != "https://cdn.example/voice.wav" {
		t.Fatalf("reference content = %#v", reference)
	}
	audioConfig, _ := referenceBody["audio_config"].(map[string]any)
	if audioConfig["speech_rate"] != float64(50) {
		t.Fatalf("audio_config = %#v", audioConfig)
	}
}

func TestVolcengineArkAudioParsesSynchronousResult(t *testing.T) {
	adapter := officialPackageAdapter(t, "volcengine-ark-audio.yingce-plugin", "volcengine-ark-audio")
	result, err := adapter.ParseCreate(context.Background(), []byte(`{"id":"cgt-1","output_format":"wav","content":{"audios":[{"url":"https://ark.example/audio.wav"}]},"usage":{"duration_ms":6000,"final_duration_ms":6000}}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusSucceeded || result.Result == nil || len(result.Result.Audios) != 1 {
		t.Fatalf("result = %#v", result)
	}
	audio := result.Result.Audios[0]
	if audio.URL != "https://ark.example/audio.wav" || !audio.Ephemeral {
		t.Fatalf("audio = %#v", audio)
	}
	if result.Result.Usage["final_duration_ms"] != float64(6000) {
		t.Fatalf("usage = %#v", result.Result.Usage)
	}
}

func TestVolcengineArkAudioRejectsBusinessError(t *testing.T) {
	adapter := officialPackageAdapter(t, "volcengine-ark-audio.yingce-plugin", "volcengine-ark-audio")
	result, err := adapter.ParseCreate(context.Background(), []byte(`{"error":{"code":"InvalidParameter","message":"bad reference audio"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusFailed || !strings.Contains(result.Message, "bad reference audio") {
		t.Fatalf("result = %#v", result)
	}
}
