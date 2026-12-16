package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func TestVideoReplicationMatchTimeoutAndRetry(t *testing.T) {
	f := newVideoReplicationCostFixture(t)
	cfg := replicationMatchConfig(f.cfg("vision-test"))
	if cfg.TextTimeout != 5*time.Minute || replicationMatchBudget > videoReplicationAnalysisTimeout-6*time.Minute {
		t.Fatal("missing downstream time budget")
	}
	cfg.TextTimeout = 350 * time.Millisecond
	f.reply.Store(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		for _, part := range []string{"AAAB", "AAAC", "AAAD", "彩虹小马", "投影", "包装"} {
			if !strings.Contains(string(data), part) {
				t.Errorf("lost %s on request %d", part, f.calls.Load())
			}
		}
		if f.calls.Load() == 1 {
			select {
			case <-r.Context().Done():
			case <-time.After(1200 * time.Millisecond):
			}
			return
		}
		videoReplicationVoiceBudgetReply(w, VideoReplicationStructure{NewSubject: "彩虹小马"})
	})
	var progress []string
	m := replicationMatchSession{svc: f.svc, cfg: cfg, projectID: "proj-1", system: "匹配", images: []string{"data:image/jpeg;base64,AAAB", "data:image/jpeg;base64,AAAC", "data:image/jpeg;base64,AAAD"}, progress: func(s string, i int) {
		progress = append(progress, s)
		if i != 85 {
			t.Error("progress", i)
		}
	}}
	ctx := withVideoReplicationCostScope(context.Background(), "owner", "proj-1")
	out, err := m.request(ctx, "彩虹小马投影与包装")
	if err != nil || out.NewSubject != "彩虹小马" || f.calls.Load() != 2 || len(progress) != 1 || !strings.Contains(progress[0], "重新匹配") {
		t.Fatalf("result=%+v, %v, %d calls, %v", out, err, f.calls.Load(), progress)
	}
	logs := f.logs(t)
	if len(logs) != 2 || logs[0].Status != "failed" || logs[1].Status != "succeeded" {
		t.Fatalf("expected two separately metered attempts, got %d", len(logs))
	}
	for _, o := range f.orders(t) {
		if o.ActualAmountMicrocredits != 0 || o.ReservedAmountMicrocredits != 0 {
			t.Error("user charged")
		}
	}
	var n int64
	if err := f.db.Model(&model.Task{}).Count(&n).Error; err != nil || n != 0 {
		t.Fatal("unexpected generation", n, err)
	}
	// A later semantic correction shares the same retry quota.
	f.reply.Store(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) })
	if _, err := m.request(ctx, "纠正结果"); err == nil || f.calls.Load() != 3 {
		t.Fatal("unexpected retry after exhausting allowance", err, f.calls.Load())
	}
}

func TestVideoReplicationMatchCancelAndErrors(t *testing.T) {
	for _, err := range []error{context.Canceled, errors.New("malformed JSON"), providerHTTPError{StatusCode: 400, Body: "timeout"}, providerHTTPError{StatusCode: 401}, providerHTTPError{StatusCode: 403}, providerHTTPError{StatusCode: 422}} {
		if replicationMatchRetryable(err) {
			t.Fatalf("unexpected retry for %v", err)
		}
	}
	for _, err := range []error{&url.Error{Op: "Post", URL: "https://example.invalid", Err: context.DeadlineExceeded}, io.ErrUnexpectedEOF, providerHTTPError{StatusCode: 429}, providerHTTPError{StatusCode: 504}} {
		if !replicationMatchRetryable(err) {
			t.Fatalf("missing retry for %v", err)
		}
	}
	f := newVideoReplicationCostFixture(t)
	f.reply.Store(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	m := replicationMatchSession{svc: f.svc, cfg: f.cfg("vision-test"), projectID: "proj-1"}
	if _, err := m.request(ctx, "match"); err == nil || f.calls.Load() != 1 {
		t.Fatal("retry-after exceeds budget", err, f.calls.Load())
	}
	cancel()
	if _, err := m.request(ctx, "match"); !errors.Is(err, context.Canceled) || f.calls.Load() != 1 {
		t.Fatal("cancel ignored", err)
	}
}

func TestVideoReplicationMatchThinking(t *testing.T) {
	cfg := replicationMatchConfig(ecommerceProviderConfig{})
	in := canvasGenerationInput{Config: providerConfig{BaseURL: "https://maas.qianwenaiapi.com/compatible-mode/v1", Model: "qwen3.8-omni-flash"}, Metadata: cfg.TextMetadata, TextOptions: canvasTextOptions{ThinkingLevel: cfg.TextThinkingLevel}}
	body := map[string]any{}
	if !applyQianwenViralThinking(body, in, protocol.TextWireChatCompletion) || body["reasoning_effort"] != "none" {
		t.Fatal(body)
	}
	in.Metadata["stage"] = "planning"
	if applyQianwenViralThinking(map[string]any{}, in, protocol.TextWireChatCompletion) {
		t.Fatal("wrong scope")
	}
	in.Metadata["stage"] = "structure"
	in.Config.BaseURL = "https://example.invalid"
	if applyQianwenViralThinking(map[string]any{}, in, protocol.TextWireChatCompletion) {
		t.Fatal("wrong host")
	}
}
