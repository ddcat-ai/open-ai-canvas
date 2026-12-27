package protocol

import (
	"context"
	"testing"
)

func TestOpenAIAudioTranscriptionsPluginPackage(t *testing.T) {
	adapter := officialPackageAdapter(t, "openai-audio-transcriptions.yingce-plugin", "openai-audio-transcriptions")
	meta := adapter.Metadata()
	if meta.ID != "openai-audio-transcriptions" {
		t.Fatalf("unexpected provider id: %q", meta.ID)
	}
	if !hasCapability(meta.Categories, CapabilityAudio) {
		t.Fatalf("expected audio capability in metadata categories, got %v", meta.Categories)
	}
	if meta.RequiresPublicMediaURLs {
		t.Fatal("openai-audio-transcriptions should not require public media URLs")
	}

	// 缺少音视频素材时必须明确校验失败。
	if _, err := adapter.BuildCreate(context.Background(), RequestContext{
		BaseURL: "https://api.openai.com",
		Request: GenerationRequest{
			Capability: CapabilityAudio,
			Model:      "whisper-1",
		},
	}); err == nil {
		t.Fatal("expected validation error when neither audio nor video is provided")
	}

	// 音频上传（multipart/form-data）与可选参数映射。
	spec, err := adapter.BuildCreate(context.Background(), RequestContext{
		BaseURL: "https://api.openai.com",
		Request: GenerationRequest{
			Capability: CapabilityAudio,
			Model:      "whisper-1",
			Prompt:     "专有名词提示",
			Audios: []MediaReference{
				{
					URL:      "https://example.invalid/sample.ogg",
					Kind:     "audio",
					Name:     "sample.ogg",
					MIMEType: "audio/ogg",
				},
			},
			ProviderOptions: map[string]map[string]any{
				"openai-audio-transcriptions": {"language": "zh"},
			},
		},
	})
	if err != nil {
		t.Fatalf("BuildCreate() error = %v", err)
	}
	if spec.Path != "/v1/audio/transcriptions" || !spec.OriginPath || spec.ContentType != "multipart/form-data" {
		t.Fatalf("unexpected request spec: %+v", spec)
	}
	if len(spec.Files) != 1 || spec.Files[0].Name != "file" || spec.Files[0].Filename != "sample.ogg" {
		t.Fatalf("unexpected multipart files: %+v", spec.Files)
	}

	// 同步 JSON 响应解析。
	created, err := adapter.ParseCreate(context.Background(), []byte(`{
		"text": "你好，语音转文字测试",
		"duration": 3.4,
		"usage": {"type": "duration", "seconds": 4}
	}`))
	if err != nil {
		t.Fatalf("ParseCreate() error = %v", err)
	}
	if created.Status != StatusSucceeded || created.Result == nil || created.Result.Text != "你好，语音转文字测试" {
		t.Fatalf("unexpected parsed result: %#v", created)
	}

	// 上游错误响应保持失败语义。
	failed, err := adapter.ParseCreate(context.Background(), []byte(`{
		"error": {"code": "rate_limit_exceeded", "message": "too many requests"}
	}`))
	if err != nil {
		t.Fatalf("ParseCreate(error) error = %v", err)
	}
	if failed.Status != StatusFailed || failed.Message != "too many requests" {
		t.Fatalf("expected StatusFailed, got %#v", failed)
	}
}
