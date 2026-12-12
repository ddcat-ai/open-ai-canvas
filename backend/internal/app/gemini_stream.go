package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"yingce/backend/internal/eventstream"
	"yingce/backend/internal/protocol"
)

// The standard Gemini plugin parses JSON for both text and tool calls. Keep
// authentication, cancellation, raw usage capture and cache handling in the host.
func executeGeminiAware(ctx context.Context, in canvasGenerationInput, spec protocol.RequestSpec) ([]byte, error) {
	if !in.StreamText || in.Mode != "text" || in.Config.InterfaceType != officialGeminiAgentInterface || !strings.HasSuffix(spec.Path, ":generateContent") {
		return executeProtocolRequest(ctx, in.Config, spec)
	}
	spec.Path = strings.TrimSuffix(spec.Path, ":generateContent") + ":streamGenerateContent"
	q := make(map[string][]string, len(spec.Query)+1)
	for k, v := range spec.Query {
		q[k] = v
	}
	q["alt"] = []string{"sse"}
	spec.Query = q
	s := geminiSSE{emit: in.OnTextDelta, reason: in.OnReasoningDelta}
	data, mime, err := executeProtocolBinaryRequestWithConsumer(ctx, in.Config, spec, s.consume)
	if err != nil || !strings.Contains(strings.ToLower(mime), "event-stream") {
		return data, err
	}
	return s.finish()
}

type geminiSSE struct {
	decoder             eventstream.Decoder
	pending             strings.Builder
	emit, reason        func(string)
	err                 error
	terminal            bool
	parts               []any
	metadata, candidate map[string]any
}

func (s *geminiSSE) consume(mime string, chunk []byte) {
	if s.err == nil && strings.Contains(strings.ToLower(mime), "event-stream") {
		s.decoder.Feed(chunk, s.event)
	}
}
func (s *geminiSSE) event(_ string, raw string) {
	if s.err != nil || strings.TrimSpace(raw) == "" {
		return
	}
	if strings.TrimSpace(raw) == "[DONE]" {
		s.terminal = true
		return
	}
	var d map[string]any
	if e := json.Unmarshal([]byte(raw), &d); e != nil {
		s.err = e
		return
	}
	if e := validateTextPayload(d); e != nil {
		s.err = e
		return
	}
	if d["error"] != nil {
		s.err = errors.New("Gemini 流式请求失败")
		return
	}
	if s.metadata == nil {
		s.metadata = map[string]any{}
		s.candidate = map[string]any{}
	}
	for k, v := range d {
		if k != "candidates" {
			s.metadata[k] = v
		}
	}
	if feedback, ok := d["promptFeedback"].(map[string]any); ok && stringField(feedback, "blockReason") != "" {
		s.err = errors.New("Gemini 拒绝了此请求")
		return
	}
	candidates, _ := d["candidates"].([]any)
	if len(candidates) == 0 {
		return
	}
	c, _ := candidates[0].(map[string]any)
	if idx, ok := c["index"].(float64); ok && idx != 0 {
		return
	}
	for k, v := range c {
		if k != "content" {
			s.candidate[k] = v
		}
	}
	content, _ := c["content"].(map[string]any)
	ps, _ := content["parts"].([]any)
	for _, part := range ps {
		p, ok := part.(map[string]any)
		if !ok {
			continue
		}
		text, _ := p["text"].(string)
		if text != "" {
			cb := s.emit
			if p["thought"] == true {
				cb = s.reason
			}
			if cb != nil {
				cb(text)
			}
		}
		// Preserve tool calls and signed parts verbatim. Merge plain deltas so the
		// manifest does not trim the whitespace between adjacent tokens.
		if text != "" && len(p) == 1 {
			s.pending.WriteString(text)
			continue
		}
		s.flushText()
		s.parts = append(s.parts, p)
	}
	switch stringField(c, "finishReason") {
	case "", "FINISH_REASON_UNSPECIFIED":
	case "STOP", "MAX_TOKENS":
		s.terminal = true
	default:
		s.err = errors.New("Gemini 未正常完成生成：" + stringField(c, "finishReason"))
	}
}
func (s *geminiSSE) flushText() {
	if s.pending.Len() > 0 {
		s.parts = append(s.parts, map[string]any{"text": s.pending.String()})
		s.pending.Reset()
	}
}

func (s *geminiSSE) finish() ([]byte, error) {
	if s.err != nil {
		return nil, s.err
	}
	s.flushText()
	if !s.terminal || len(s.parts) == 0 {
		return nil, errors.New("Gemini 流式响应不完整或没有内容")
	}
	s.candidate["content"] = map[string]any{"role": "model", "parts": s.parts}
	s.metadata["candidates"] = []any{s.candidate}
	return json.Marshal(s.metadata)
}
