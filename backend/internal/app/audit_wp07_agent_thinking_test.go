package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"yingce/backend/internal/protocol"
)

type wp07AgentTestAdapter struct {
	metadata protocol.Metadata
}

func (a wp07AgentTestAdapter) Metadata() protocol.Metadata { return a.metadata }

func (a wp07AgentTestAdapter) BuildCreate(context.Context, protocol.RequestContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{}, nil
}

func (a wp07AgentTestAdapter) ParseCreate(context.Context, []byte) (protocol.CreateResult, error) {
	return protocol.CreateResult{}, nil
}

func (a wp07AgentTestAdapter) BuildPoll(context.Context, protocol.PollContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{}, nil
}

func (a wp07AgentTestAdapter) ParsePoll(context.Context, protocol.PollContext, []byte) (protocol.PollResult, error) {
	return protocol.PollResult{}, nil
}

func (a wp07AgentTestAdapter) BuildCancel(context.Context, protocol.PollContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{}, nil
}

func (a wp07AgentTestAdapter) BuildAgent(context.Context, protocol.AgentRequestContext) (protocol.RequestSpec, error) {
	return protocol.RequestSpec{Method: http.MethodPost, Path: "/chat", ContentType: "application/json", Body: map[string]any{"model": "m"}}, nil
}

func (a wp07AgentTestAdapter) ParseAgent(context.Context, []byte) (protocol.AgentResult, error) {
	return protocol.AgentResult{Text: "ok"}, nil
}

func (a wp07AgentTestAdapter) AgentAvailable() bool { return true }

func TestDeclarativeAgentKnownWireAppliesThinkingOnce(t *testing.T) {
	allowLoopbackProviderTest(t)
	var captured map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&captured)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}]}`))
	}))
	defer server.Close()

	adapter := wp07AgentTestAdapter{metadata: protocol.Metadata{
		ID: "wp07-agent-wire", Version: "1.0.0", Name: "Test", Execution: "declarative",
		AgentWire: protocol.TextWireClaude, Enabled: true,
	}}
	registry, err := protocol.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}
	thinking := &TextThinkingConfig{
		Mode: ThinkingModeAlways, Levels: []string{ThinkingLevelMedium}, Default: ThinkingLevelMedium,
		Switch: ThinkingSwitchConfig{Kind: ThinkingSwitchThinkingType},
		// 未配置固定预算时按 max_tokens 比例计算；重复应用会按新的 max_tokens 再算一次。
		Intensity: ThinkingIntensityConfig{Kind: ThinkingIntensityBudget, Field: "thinking.budget_tokens"},
	}
	input := canvasGenerationInput{
		Mode: "text",
		Config: providerConfig{
			BaseURL: server.URL, APIKey: "test-key", Model: "m", InterfaceType: "wp07-agent-wire",
			CapabilityConfig: &ModelCapabilityConfig{Text: &TextCapabilityConfig{Thinking: thinking}},
		},
		TextOptions:   canvasTextOptions{ThinkingLevel: ThinkingLevelMedium},
		AgentRequests: &agentToolRequests{Canonical: &canonicalAgentRequest{Messages: []map[string]any{{"role": "user", "content": "hi"}}}},
	}
	if _, err := runDeclarativeAgentTask(withProtocolRegistry(context.Background(), registry), input, adapter); err != nil {
		t.Fatalf("runDeclarativeAgentTask() error = %v", err)
	}
	if captured == nil {
		t.Fatal("upstream did not receive a request")
	}
	thinkingBody, _ := captured["thinking"].(map[string]any)
	budget := intFromAny(thinkingBody["budget_tokens"])
	// 首次应用：limit 回退 16384，budget = 16384*0.4 = 6553。二次应用会变成 7577*0.4 = 3030。
	if budget != 6553 {
		t.Fatalf("thinking budget = %d, want 6553 (applyAgentThinking must run once); body=%#v", budget, captured)
	}
}
