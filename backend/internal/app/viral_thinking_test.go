package app

import "testing"

func TestViralThinkingOffIsScopedAndRespectsAdminContract(t *testing.T) {
	input := canvasGenerationInput{Config: providerConfig{Model: "qwen3.8-flash", BaseURL: qianwenPlanningTestURL}, TextOptions: canvasTextOptions{ThinkingLevel: ThinkingLevelOff}, Metadata: map[string]any{"source": "viral-script", "stage": "planning"}}
	body := map[string]any{}
	if !applyQianwenViralThinking(body, input, "chat-completion") || body["enable_thinking"] != false {
		t.Fatal("script off must reach official upstream")
	}
	input.Config.Model = "qwen3.8-omni-flash"
	input.Metadata["planningPhase"] = "structure"
	body = map[string]any{}
	if !applyQianwenViralThinking(body, input, "chat-completion") || body["reasoning_effort"] != "none" || len(body) != 1 {
		t.Fatalf("Omni structure request must explicitly disable reasoning: %v", body)
	}
	for _, mutate := range []func(*canvasGenerationInput){
		func(i *canvasGenerationInput) { i.TextOptions.ThinkingLevel = ThinkingIntentDeep },
		func(i *canvasGenerationInput) { i.Metadata = map[string]any{"source": "canvas"} },
		func(i *canvasGenerationInput) { i.Config.BaseURL = "https://another.example/v1" },
		func(i *canvasGenerationInput) { i.Config.Model = "qwen4-max" },
		func(i *canvasGenerationInput) {
			i.Config.CapabilityConfig = &ModelCapabilityConfig{Text: &TextCapabilityConfig{Thinking: &TextThinkingConfig{Mode: ThinkingModeAlways}}}
		},
	} {
		copy := input
		mutate(&copy)
		if applyQianwenViralThinking(map[string]any{}, copy, "chat-completion") {
			t.Fatal("unrelated or explicit configuration overridden")
		}
	}
}

const qianwenPlanningTestURL = "https://maas.qianwenaiapi.com/compatible-mode/v1"
