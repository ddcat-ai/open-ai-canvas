package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

func TestFailBindMasksGoStructDecodeDetails(t *testing.T) {
	gin.SetMode(gin.TestMode)

	type samplePayload struct {
		InternalSecretCount int `json:"count"`
	}

	router := gin.New()
	router.POST("/bind-test", func(c *gin.Context) {
		var body samplePayload
		if err := c.ShouldBindJSON(&body); err != nil {
			failBind(c, err)
			return
		}
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodPost, "/bind-test", bytes.NewBufferString(`{"count":"not-a-number"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "samplePayload") || strings.Contains(body, "InternalSecretCount") || strings.Contains(body, "cannot unmarshal") {
		t.Fatalf("raw JSON bind details leaked to client: %s", body)
	}
	if !strings.Contains(body, "请求参数格式无效") {
		t.Fatalf("response missing sanitized message: %s", body)
	}
}

func TestDecodeStrictJSONRespectsLimitAndRejectsUnknownFields(t *testing.T) {
	gin.SetMode(gin.TestMode)

	type samplePayload struct {
		Text string `json:"text"`
	}

	router := gin.New()
	router.POST("/strict", func(c *gin.Context) {
		var body samplePayload
		if err := decodeStrictJSON(c, &body, 64); err != nil {
			failBind(c, err)
			return
		}
		ok(c, body)
	})

	for _, tc := range []struct {
		name       string
		payload    string
		wantStatus int
	}{
		{"valid", `{"text":"hello"}`, http.StatusOK},
		{"unknownField", `{"text":"hello","extra":1}`, http.StatusBadRequest},
		{"trailingObject", `{"text":"hello"}{}`, http.StatusBadRequest},
		{"exceedsLimit", `{"text":"` + strings.Repeat("a", 80) + `"}`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/strict", bytes.NewBufferString(tc.payload))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantStatus == http.StatusBadRequest && strings.Contains(rec.Body.String(), "json:") {
				t.Fatalf("decoder detail leaked: %s", rec.Body.String())
			}
		})
	}
}

func TestFailServiceProjectsEcommerceAgentError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, tc := range []struct {
		code       string
		wantStatus int
	}{
		{"INVALID_INPUT", http.StatusBadRequest},
		{"INSUFFICIENT_CREDITS", http.StatusPaymentRequired},
		{"UPSTREAM_ERROR", http.StatusBadGateway},
		{"UNAVAILABLE", http.StatusServiceUnavailable},
	} {
		t.Run(tc.code, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			failService(c, &service.EcommerceAgentError{Code: tc.code, Message: "测试错误"})
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			var body struct {
				Code   int    `json:"code"`
				Msg    string `json:"msg"`
				Reason string `json:"reason"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("unmarshal response: %v", err)
			}
			if body.Code != tc.wantStatus || body.Reason != tc.code || body.Msg != "测试错误" {
				t.Fatalf("body = %+v, want status/code=%d reason=%s", body, tc.wantStatus, tc.code)
			}
		})
	}
}
