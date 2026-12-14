package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestStreamingAgentToolFailureDiagnostic(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	for _, tc := range []struct {
		name, arguments, finishReason, failure string
	}{
		{"output limit", `{"scope":"sensitive-marker`, "length", "output_limit"},
		{"output limit with one complete call", "{}", "length", "output_limit"},
		{"invalid tool JSON", `{"scope":"sensitive-marker`, "tool_calls", "invalid_tool_arguments"},
		{"stream interrupted", `{"scope":"sensitive-marker`, "", "stream_interrupted"},
		{"complete tool call", "{}", "tool_calls", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"test-call\",\"function\":{\"name\":\"canvas_get_state\",\"arguments\":%q}}]}}]}\n\n", tc.arguments)
				if tc.finishReason != "" {
					fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":%q}]}\n\ndata: {\"choices\":[],\"usage\":{\"completion_tokens\":63}}\n\ndata: [DONE]\n\n", tc.finishReason)
				}
			}))
			defer server.Close()
			result, err := postStreamingAgent(context.Background(), providerConfig{BaseURL: server.URL, APIKey: "local-test"}, "/chat/completions", map[string]any{"max_tokens": 64}, "chat-completion", nil)
			if tc.failure == "" {
				if err != nil || len(interfaceSlice(result["toolCalls"])) != 1 {
					t.Fatalf("complete tool call = %#v, err = %v", result, err)
				}
				return
			}
			if result != nil || err == nil {
				t.Fatalf("failed tool stream returned calls: result=%#v err=%v", result, err)
			}
			task := &model.Task{Operation: cloudAgentStepOperation, Status: model.TaskStatusFailed, Error: err.Error()}
			recordTaskDiagnostic(task, "execution", "provider_execution_failed", "unknown", "none", err)
			diagnostic := taskExecutionDiagnostic(task)
			if diagnostic == nil || diagnostic.AgentToolStream == nil {
				t.Fatalf("missing stream diagnostic: %s", task.ExecutionDiagnosticJSON)
			}
			stream := diagnostic.AgentToolStream
			if stream.Failure != tc.failure || stream.FinishReason != tc.finishReason || stream.MaxOutputTokens != 64 {
				t.Fatalf("stream diagnostic = %+v", stream)
			}
			if tc.finishReason == "" {
				if stream.CompletionTokens != nil {
					t.Fatalf("missing usage was recorded as %d", *stream.CompletionTokens)
				}
			} else if stream.CompletionTokens == nil || *stream.CompletionTokens != 63 || diagnostic.Code != string(agentModelFailureArguments) {
				t.Fatalf("usage or failure classification lost: %s", task.ExecutionDiagnosticJSON)
			}
			if strings.Contains(task.ExecutionDiagnosticJSON, "sensitive-marker") {
				t.Fatal("tool arguments leaked into task diagnostics")
			}
		})
	}
}

func TestCloudAgentTruncatedArgumentsContextUsesUpstreamLengthEvidence(t *testing.T) {
	for _, failure := range []string{"invalid_tool_arguments", agentToolStreamOutputLimit} {
		task := &model.Task{}
		diagnostic := model.TaskExecutionDiagnostic{AgentToolStream: &model.AgentToolStreamDiagnostic{Failure: failure}}
		raw, err := json.Marshal(diagnostic)
		if err != nil {
			t.Fatal(err)
		}
		task.ExecutionDiagnosticJSON = string(raw)
		correction := cloudAgentTruncatedArgumentsContext(task)
		if correction.Kind != cloudAgentContextTruncatedArguments || (correction.Detail != "") != (failure == agentToolStreamOutputLimit) {
			t.Fatalf("failure %q produced correction %+v", failure, correction)
		}
	}
}
