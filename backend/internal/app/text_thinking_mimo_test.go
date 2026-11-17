package app

import (
	"testing"
	"yingce/backend/internal/protocol"
)

func TestMiMoMessagesSamplingAndClaudeRestriction(t *testing.T) {
	for _, model := range []string{"mimo-v2.6-pro", "mimo-v2.6-flash", "mimo-v2.6-pro-ultraspeed", "claude-sonnet-4-6", "claude-opus-4-6"} {
		t.Run(model, func(t *testing.T) {
			body := map[string]interface{}{"model": model, "temperature": 0.0, "top_p": 0.2, "thinking": map[string]interface{}{"type": "disabled"}}
			input := canvasGenerationInput{Mode: "text", Config: providerConfig{Model: model}}
			applyTextThinking(body, input, protocol.TextWireClaude)
			mimo := model == "mimo-v2.6-pro" || model == "mimo-v2.6-flash" || model == "mimo-v2.6-pro-ultraspeed"
			if mimo {
				if body["temperature"] != 0.0 || body["top_p"] != 0.2 {
					t.Fatalf("MiMo sampling changed: %#v", body)
				}
			} else {
				if _, ok := body["temperature"]; ok {
					t.Fatalf("Claude temperature retained: %#v", body)
				}
				if _, ok := body["top_p"]; ok {
					t.Fatalf("Claude top_p retained: %#v", body)
				}
			}
		})
	}
}
