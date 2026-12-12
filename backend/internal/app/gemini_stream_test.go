package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/protocol"
)

func TestNativeGeminiTextStream(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	reg := loadOfficialFallbackRegistry()
	a, ok := reg.Resolve(officialGeminiAgentInterface)
	if !ok {
		t.Fatal("plugin")
	}
	ctx := withProtocolRegistry(context.Background(), reg)
	sample := "data: " + `{"candidates":[{"content":{"parts":[{"thought":true,"text":"summary"},{"text":"OK "}]}}]}` + "\r\n\r\ndata: " + `{"candidates":[{"content":{"parts":[{"text":"12345"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":45,"candidatesTokenCount":8,"thoughtsTokenCount":37,"totalTokenCount":90}}` + "\n\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test" {
			t.Error("auth")
		}
		if r.URL.Path == "/v1beta/models/gemini-test:generateContent" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"candidates":[{"content":{"parts":[{"text":"once"}]}}]}`)
			return
		}
		if r.URL.RequestURI() != "/v1beta/models/gemini-test:streamGenerateContent?alt=sse" || r.Header.Get("Accept") != "text/event-stream" {
			t.Error(r.URL)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, x := range []string{sample[:47], sample[47:130], sample[130:]} {
			fmt.Fprint(w, x)
			w.(http.Flusher).Flush()
		}
	}))
	defer srv.Close()
	for _, st := range []bool{false, true} {
		var got, thought string
		in := canvasGenerationInput{Mode: "text", Prompt: "hello", StreamText: st, Config: providerConfig{InterfaceType: officialGeminiAgentInterface, APIKey: "test", Model: "gemini-test", BaseURL: srv.URL + "/v1"}, OnTextDelta: func(x string) { got += x }, OnReasoningDelta: func(x string) { thought += x }}
		spec, e := a.BuildCreate(ctx, protocol.RequestContext{Request: protocol.GenerationRequest{Capability: "text", Model: in.Config.Model, Prompt: in.Prompt}})
		if e != nil {
			t.Fatal(e)
		}
		data, _, e := executeProtocolCreateRequest(ctx, in, spec)
		if e != nil {
			t.Fatal(e)
		}
		if st && !strings.Contains(string(data), `"thoughtsTokenCount":37`) {
			t.Fatal("missing usage metadata")
		}
		res, e := a.ParseCreate(ctx, data)
		if e != nil || res.Result == nil {
			t.Fatal(e)
		}
		if st && (got != "OK 12345" || res.Result.Text != got || thought != "summary") {
			t.Fatal(got, thought, res.Result.Text)
		}
		if !st && (got != "" || res.Result.Text != "once") {
			t.Fatal("nonstream")
		}
	}
	for _, raw := range []string{sample[:130], `data: {"error":{"message":"bad"}}` + "\n\n", `data: {"candidates":[{"finishReason":"SAFETY"}]}` + "\n\n"} {
		var s geminiSSE
		s.consume("text/event-stream", []byte(raw))
		if _, e := s.finish(); e == nil {
			t.Fatal("accepted incomplete")
		}
	}
	var tools geminiSSE
	tools.consume("text/event-stream", []byte(`data: {"candidates":[{"content":{"parts":[{"functionCall":{"name":"foo","args":{"n":2}},"thoughtSignature":"sig"}]},"finishReason":"STOP"}]}`+"\n\n"))
	x, e := tools.finish()
	if e != nil || !strings.Contains(string(x), "sig") {
		t.Fatal("tool call")
	}
}
