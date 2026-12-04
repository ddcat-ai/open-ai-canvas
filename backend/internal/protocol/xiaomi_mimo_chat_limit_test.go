package protocol

import (
	"context"
	"testing"
)

func TestXiaomiMiMoChatCanonicalOutputLimit(t *testing.T) {
	adapter := mimoProtocolAdapter(t, "xiaomi-mimo-chat")
	for _, tc := range []struct {
		name   string
		extra  map[string]any
		want   float64
		reject bool
	}{
		{"storyboard", map[string]any{"max_tokens": 16384, "max_output_tokens": 16384}, 16384, false},
		{"canonical", map[string]any{"max_output_tokens": 2048}, 2048, false},
		{"legacy", map[string]any{"max_tokens": 128}, 128, false},
		{"all equivalent", map[string]any{"max_tokens": 65536, "max_output_tokens": 65536, "max_completion_tokens": 65536}, 65536, false},
		{"conflict", map[string]any{"max_tokens": 128, "max_output_tokens": 8192}, 0, true},
		{"too large", map[string]any{"max_output_tokens": 131073}, 0, true},
		{"zero", map[string]any{"max_output_tokens": 0}, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := GenerationRequest{Capability: CapabilityText, Model: "mimo-v2.6-flash", Prompt: "fixture", Extra: tc.extra}
			spec, err := adapter.BuildCreate(context.Background(), RequestContext{Request: request})
			if tc.reject {
				if err == nil {
					t.Fatal("expected invalid limit to fail")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			body := manifestTestBody(t, spec)
			if body["max_completion_tokens"] != tc.want || body["max_tokens"] != nil || body["max_output_tokens"] != nil {
				t.Fatalf("unexpected outgoing token limits: %#v", body)
			}
		})
	}
}
