package protocol

import (
    "context"
    "os"
    "path/filepath"
    "testing"
)

func TestOfficialWagagaGLMChatProfile(t *testing.T) {
    data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", "wagaga-glm-chat.yingce-plugin"))
    if err != nil {
        t.Fatal(err)
    }
    pkg, err := ParsePluginPackage(data)
    if err != nil {
        t.Fatal(err)
    }
    provider := pkg.Manifest.Contributes.Providers[0]
    if provider.ID != "wagaga-glm-chat" || provider.BaseURL != "https://api.lk888.ai" || provider.Auth.Type != "bearer" || !provider.RequiresPublicMediaURLs {
        t.Fatalf("WagaAI GLM provider metadata = %#v", provider)
    }

    adapter := officialPackageAdapter(t, "wagaga-glm-chat.yingce-plugin", "wagaga-glm-chat")
    spec, err := adapter.BuildCreate(context.Background(), RequestContext{Request: GenerationRequest{
        Capability: CapabilityText,
        Model:      "glm-5.3-flash",
        Instructions: "只输出简洁结果",
        Messages: []Message{{
            Role: "user",
            Content: []any{
                map[string]any{"type": "text", "text": "描述这张图和视频"},
                map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://cdn.example/ref.png"}},
                map[string]any{"type": "video_url", "video_url": map[string]any{"url": "https://cdn.example/ref.mp4"}},
            },
        }},
        ProviderOptions: map[string]map[string]any{
            "wagaga-glm-chat": {"temperature": 0.2, "stream": false},
        },
        Extra: map[string]any{"max_tokens": 256},
    }})
    if err != nil {
        t.Fatal(err)
    }
    body := manifestTestBody(t, spec)
    if spec.Method != "POST" || spec.Path != "/v1/chat/completions" || body["model"] != "glm-5.3-flash" {
        t.Fatalf("WagaAI request = %#v, body = %#v", spec, body)
    }
    if body["max_tokens"] != float64(256) || body["temperature"] != float64(0.2) {
        t.Fatalf("WagaAI optional params = %#v", body)
    }
    messages, ok := body["messages"].([]any)
    if !ok || len(messages) != 2 {
        t.Fatalf("WagaAI messages = %#v", body["messages"])
    }
    var content []any
    for _, raw := range messages {
        message, _ := raw.(map[string]any)
        if message["role"] == "user" {
            content, _ = message["content"].([]any)
        }
    }
    if len(content) != 3 || content[1].(map[string]any)["type"] != "image_url" || content[2].(map[string]any)["type"] != "video_url" {
        t.Fatalf("WagaAI multimodal content = %#v", content)
    }

    result, err := adapter.ParseCreate(context.Background(), []byte(`{"choices":[{"message":{"content":"画面是一只猫","reasoning_content":"先识别主体"}}],"usage":{"prompt_tokens":12,"completion_tokens":4,"total_tokens":16}}`))
    if err != nil {
        t.Fatal(err)
    }
    if result.Status != StatusSucceeded || result.Result == nil || result.Result.Text != "画面是一只猫" || result.Result.Reasoning != "先识别主体" {
        t.Fatalf("WagaAI response = %#v", result)
    }
    if result.Result.Usage == nil || result.Result.Usage["total_tokens"] != float64(16) {
        t.Fatalf("WagaAI usage = %#v", result.Result.Usage)
    }

    agent, ok := adapter.(AgentAdapter)
    if !ok || !adapter.(AgentCapability).AgentAvailable() {
        t.Fatal("WagaAI protocol is missing agent support")
    }
    agentSpec, err := agent.BuildAgent(context.Background(), AgentRequestContext{
        Model: "glm-5.3-flash",
        Request: map[string]any{
            "chatCompletion": map[string]any{
                "messages": []any{map[string]any{"role": "user", "content": "read canvas"}},
                "tools":    []any{map[string]any{"type": "function"}},
            },
        },
    })
    if err != nil {
        t.Fatal(err)
    }
    if agentSpec.Path != "/v1/chat/completions" {
        t.Fatalf("WagaAI agent path = %q", agentSpec.Path)
    }
    agentResult, err := agent.ParseAgent(context.Background(), []byte(`{"choices":[{"message":{"content":"done","tool_calls":[{"id":"call-waga","function":{"name":"canvas_get_state","arguments":"{\"scope\":\"all\"}"}}]}}]}`))
    if err != nil {
        t.Fatal(err)
    }
    if len(agentResult.ToolCalls) != 1 || agentResult.ToolCalls[0].ID != "call-waga" || agentResult.ToolCalls[0].Name != "canvas_get_state" {
        t.Fatalf("WagaAI agent result = %#v", agentResult)
    }
}
