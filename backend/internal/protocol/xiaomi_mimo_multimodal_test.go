package protocol

import (
	"context"
	"testing"
)

func TestXiaomiMiMoCanonicalMultimodalWire(t *testing.T) {
	for _, id := range []string{"xiaomi-mimo-chat", "xiaomi-mimo-responses", "xiaomi-mimo-anthropic"} {
		t.Run(id, func(t *testing.T) {
			req := GenerationRequest{Capability: CapabilityText, Model: "mimo-v2.6-pro", Prompt: "describe", Images: []MediaReference{{Kind: "image", DataURL: "data:image/png;base64,QUJD", MIMEType: "image/png"}}, Audios: []MediaReference{{Kind: "audio", DataURL: "data:audio/mpeg;base64,QUJD", MIMEType: "audio/mpeg"}}, Videos: []MediaReference{{Kind: "video", DataURL: "data:video/mp4;base64,QUJD", MIMEType: "video/mp4"}}}
			spec, err := mimoProtocolAdapter(t, id).BuildCreate(context.Background(), RequestContext{Request: req})
			if err != nil {
				t.Fatal(err)
			}
			body := manifestTestBody(t, spec)
			key := "messages"
			if id == "xiaomi-mimo-responses" {
				key = "input"
			}
			messages := body[key].([]any)
			parts := messages[len(messages)-1].(map[string]any)["content"].([]any)
			if len(parts) != 4 {
				t.Fatalf("parts=%#v", parts)
			}
			expected := []string{"text", "image_url", "video_url", "input_audio"}
			if id == "xiaomi-mimo-responses" {
				expected = []string{"input_text", "input_image", "input_video", "input_audio"}
			}
			if id == "xiaomi-mimo-anthropic" {
				expected = []string{"text", "image", "video", "audio"}
			}
			for i, kind := range expected {
				part := parts[i].(map[string]any)
				if part["type"] != kind {
					t.Fatalf("part %d=%#v", i, part)
				}
				if i == 0 {
					continue
				}
				if id == "xiaomi-mimo-anthropic" {
					source := part["source"].(map[string]any)
					if source["type"] != "base64" || source["data"] != "QUJD" {
						t.Fatalf("source=%#v", source)
					}
				}
				if id == "xiaomi-mimo-responses" && i == 3 && part["audio_url"] != "data:audio/mpeg;base64,QUJD" {
					t.Fatalf("Responses audio=%#v", part)
				}
				if id == "xiaomi-mimo-chat" && i == 3 && part["input_audio"].(map[string]any)["data"] != "data:audio/mpeg;base64,QUJD" {
					t.Fatalf("Chat audio=%#v", part)
				}
			}
		})
	}
}
