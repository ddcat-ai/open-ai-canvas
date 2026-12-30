package app

import (
	"strings"
	"testing"
)

func TestProviderFailureDetailsReadsTopLevelModerationError(t *testing.T) {
	code, message := providerFailureDetails(map[string]any{
		"code":    contentModerationErrorCode,
		"message": "prompt rejected",
	})
	if code != contentModerationErrorCode {
		t.Fatalf("unexpected code: %q", code)
	}
	if message != "prompt rejected" {
		t.Fatalf("unexpected message: %q", message)
	}
}

func TestProviderFailureDetailsReadsNestedError(t *testing.T) {
	code, message := providerFailureDetails(map[string]any{
		"error": map[string]any{"code": "invalid_request", "message": "invalid size"},
	})
	if code != "invalid_request" || message != "invalid size" {
		t.Fatalf("unexpected failure details: code=%q message=%q", code, message)
	}
}

func TestProviderFailureDetailsPrefersNestedBusinessCode(t *testing.T) {
	code, message := providerFailureDetails(map[string]any{
		"code": float64(400),
		"data": map[string]any{"code": contentModerationErrorCode, "message": "prompt rejected"},
	})
	if code != contentModerationErrorCode || message != "prompt rejected" {
		t.Fatalf("unexpected wrapped failure details: code=%q message=%q", code, message)
	}
}

func TestContentModerationFailureRequiresExactProviderCode(t *testing.T) {
	if !isContentModerationFailure(`{"code":"sensitive_words_detected"}`) {
		t.Fatal("expected moderation error to be detected")
	}
	if isContentModerationFailure("上游 HTTP 400") {
		t.Fatal("generic HTTP 400 must remain retryable")
	}
}

func TestProviderPayloadBusinessFailureRecognizesStringErrorCode(t *testing.T) {
	code, message, failed := providerPayloadBusinessFailure(map[string]any{
		"code": "RequestParameterIsWrong",
		"data": nil,
		"msg":  "参数: prompt 的长度: 23142 大于最大长度 10000",
	})
	if !failed || code != "RequestParameterIsWrong" || message != "参数: prompt 的长度: 23142 大于最大长度 10000" {
		t.Fatalf("business failure = (%q, %q, %v)", code, message, failed)
	}
}

func TestProviderPayloadBusinessFailureAcceptsStringSuccessCode(t *testing.T) {
	if code, message, failed := providerPayloadBusinessFailure(map[string]any{"code": "Success", "data": map[string]any{"task_id": "task-1"}}); failed {
		t.Fatalf("success payload was marked failed: (%q, %q)", code, message)
	}
}

func TestProviderPayloadBusinessFailureReadsNestedOutputFailure(t *testing.T) {
	code, message, failed := providerPayloadBusinessFailure(map[string]any{
		"output": map[string]any{
			"code":        "InvalidParameter",
			"message":     "Input should be '1080P', '720P' or '480P': parameters.resolution",
			"task_id":     "e0d8c86d-4939-4f2e-93f7-e2cd10a07d58",
			"task_status": "FAILED",
		},
		"request_id": "c3c98e67-830d-9f1d-8a62-fff019ffa522",
	})
	if !failed || code != "InvalidParameter" {
		t.Fatalf("nested output failure = (%q, %q, %v)", code, message, failed)
	}
	if !strings.Contains(message, "parameters.resolution") {
		t.Fatalf("unexpected message: %q", message)
	}
}

func TestProviderResponseBusinessFailureExplainsDoubaoSpeechDenial(t *testing.T) {
	body := []byte(`{"code":0,"data":"AAAA"}{"header":{"code":45000030,"message":"[resource_id=volc.seedtts.default] requested resource not granted"}}`)
	code, message, failed := providerResponseBusinessFailure(body)
	if !failed || !strings.Contains(message, "requested resource not granted") {
		t.Fatalf("business failure = (%q, %q, %v)", code, message, failed)
	}
	if code != "45000030" && code != "4.500003e+07" {
		t.Fatalf("unexpected code %q", code)
	}
}

func TestProviderPayloadBusinessFailureIgnoresOrdinaryHeader(t *testing.T) {
	if _, _, failed := providerPayloadBusinessFailure(map[string]any{
		"header": map[string]any{"code": float64(200), "message": "ok"},
		"data":   map[string]any{"audio": "AAAA"},
	}); failed {
		t.Fatal("ordinary header code was treated as a business failure")
	}
}

func TestProviderPayloadBusinessFailureIgnoresPendingOutput(t *testing.T) {
	if code, message, failed := providerPayloadBusinessFailure(map[string]any{
		"output":     map[string]any{"task_id": "task-1", "task_status": "PENDING"},
		"request_id": "req-1",
	}); failed {
		t.Fatalf("pending output marked failed: (%q, %q)", code, message)
	}
}

func TestProviderResponseBusinessFailureAcceptsHTTPStyleSuccessEnvelope(t *testing.T) {
	for _, body := range []string{
		`{"code":200,"data":[{"status":"submitted","task_id":"task_01M8NAQS7YG8FTK3BR7RW62G6C"}]}`,
		`{"code":200,"data":{"id":"task-1","status":"processing","progress":40}}`,
		`{"code":"200","data":{"id":"task-1","status":"completed","result":{"videos":[{"url":["https://example.com/v.mp4"]}]}}}`,
	} {
		if code, message, failed := providerResponseBusinessFailure([]byte(body)); failed {
			t.Fatalf("success envelope %s marked failed: (%q, %q)", body, code, message)
		}
	}
}

func TestProviderResponseBusinessFailureKeepsNonHTTPCodesAsFailures(t *testing.T) {
	for _, body := range []string{`{"code":400,"msg":"bad request"}`, `{"code":2001,"msg":"quota exceeded"}`, `{"code":200,"error":{"code":"invalid_request","message":"bad"}}`} {
		if _, _, failed := providerResponseBusinessFailure([]byte(body)); !failed {
			t.Fatalf("failure envelope %s was accepted", body)
		}
	}
}

func TestProviderFailureDetailsReadsAPIMartNestedTaskError(t *testing.T) {
	code, message := providerFailureDetails(map[string]any{
		"code": float64(200),
		"data": map[string]any{
			"id":     "task-1",
			"status": "failed",
			"error":  map[string]any{"code": float64(1001), "message": "内容审核未通过", "type": "moderation"},
		},
	})
	if code != "1001" || message != "内容审核未通过" {
		t.Fatalf("unexpected nested task failure details: code=%q message=%q", code, message)
	}
}

func TestProviderFailureDetailsReadsStringDataError(t *testing.T) {
	code, message := providerFailureDetails(map[string]any{
		"code": float64(200),
		"data": map[string]any{"id": "task-ws-fail", "status": "failed", "type": "video", "error": "content policy violation"},
	})
	if code != "" || message != "content policy violation" {
		t.Fatalf("unexpected string error details: code=%q message=%q", code, message)
	}
}

func TestProviderFailureDetailsFallsBackToErrorTypeAndErrorMessage(t *testing.T) {
	code, message := providerFailureDetails(map[string]any{
		"type": "error",
		"error": map[string]any{
			"type":          "upstream_error",
			"error_message": "bad gateway from upstream",
		},
	})
	if code != "upstream_error" || message != "bad gateway from upstream" {
		t.Fatalf("unexpected SSE error details: code=%q message=%q", code, message)
	}

	code, message = providerFailureDetails(map[string]any{
		"error": map[string]any{
			"type":    "error",
			"message": "generic failure",
		},
	})
	if code != "" || message != "generic failure" {
		t.Fatalf("generic type=error must be ignored, got code=%q message=%q", code, message)
	}

	code, message = providerFailureDetails(map[string]any{
		"code": float64(200),
		"data": map[string]any{
			"status": "failed",
			"error":  map[string]any{"type": "server_error", "message": "temporary upstream failure"},
		},
	})
	if code != "server_error" || message != "temporary upstream failure" {
		t.Fatalf("unexpected data.error type details: code=%q message=%q", code, message)
	}
}
