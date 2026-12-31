package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const contentModerationErrorCode = "sensitive_words_detected"

const contentModerationRetryMessage = "内容审核未通过，请修改提示词后重新生成；原任务不能直接重试"

type failureDetailCandidate struct {
	fields            map[string]any
	allowTypeFallback bool
}

// 只提取供应商明确返回的错误码和短消息，避免把完整响应或用户输入复制到调用日志。
func providerFailureDetails(payload map[string]any) (string, string) {
	candidates := make([]failureDetailCandidate, 0, 4)
	hasNestedContainer := false
	if nested, ok := payload["error"].(map[string]any); ok {
		hasNestedContainer = true
		candidates = append(candidates, failureDetailCandidate{fields: nested, allowTypeFallback: true})
	}
	if data, ok := payload["data"].(map[string]any); ok {
		hasNestedContainer = true
		// APIMart 等 {code:200,data:{status:"failed",error:{code,message}}} 信封把失败原因放在 data.error。
		if nested, ok := data["error"].(map[string]any); ok {
			candidates = append(candidates, failureDetailCandidate{fields: nested, allowTypeFallback: true})
		}
		candidates = append(candidates, failureDetailCandidate{fields: data, allowTypeFallback: false})
	}
	// 内层通常是供应商业务错误，外层 code 可能只是 HTTP 包装码。
	candidates = append(candidates, failureDetailCandidate{fields: payload, allowTypeFallback: !hasNestedContainer})
	code := ""
	message := ""
	for _, candidate := range candidates {
		if code == "" {
			code = normalizedProviderErrorCode(candidate.fields["code"])
		}
		if code == "" && candidate.allowTypeFallback {
			// OpenAI/Anthropic 兼容接口与 SSE 流内错误常只提供 error.type 而省略 code；
			// 仅在错误对象上回退读取，并忽略泛化的 "error"，避免误把任务信封 data.type 记成错误码。
			if errType := normalizedProviderErrorCode(candidate.fields["type"]); errType != "" && !strings.EqualFold(errType, "error") {
				code = errType
			}
		}
		if message == "" {
			// NewAPI 等中转站的异步任务失败原因放在 data.fail_reason，外层 message 为空；
			// WaveSpeed 把失败原因写成字符串 data.error。
			for _, key := range []string{"message", "msg", "error_message", "fail_reason", "error"} {
				if message = strings.TrimSpace(stringField(candidate.fields, key)); message != "" {
					break
				}
			}
		}
	}
	return code, truncateRunes(message, 500)
}

func providerResponseBusinessFailure(responseBody []byte) (string, string, bool) {
	if len(responseBody) == 0 {
		return "", "", false
	}
	// 火山单向语音合成把多帧 JSON 直接拼在同一个 HTTP 200 里。只解析第一帧会把后面的业务失败当成成功。
	decoder := json.NewDecoder(bytes.NewReader(responseBody))
	decoder.UseNumber()
	decoded := false
	for {
		var payload map[string]any
		err := decoder.Decode(&payload)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if !decoded {
				return "", "", false
			}
			break
		}
		decoded = true
		if payload == nil {
			continue
		}
		if code, message, failed := providerPayloadBusinessFailure(payload); failed {
			return code, message, true
		}
	}
	return "", "", false
}

func providerPayloadBusinessFailure(payload map[string]any) (string, string, bool) {
	if header, ok := payload["header"].(map[string]any); ok {
		// 只认火山语音合成这种明确的资源拒绝。header.code 在别的协议里可能是 HTTP 状态，不能一律当成业务失败。
		rawMessage := strings.TrimSpace(stringField(header, "message"))
		if speechResourceDeniedUserMessage(rawMessage) != "" {
			if code, message, failed := providerBusinessFailure(header); failed {
				return code, message, true
			}
			return "resource_not_granted", rawMessage, true
		}
	}
	if code, message, failed := providerBusinessFailure(payload); failed {
		return code, message, true
	}
	// DashScope 业务失败在 output 内
	if output, ok := payload["output"].(map[string]any); ok {
		return providerBusinessFailure(output)
	}
	return "", "", false
}

func providerBusinessFailure(payload map[string]any) (string, string, bool) {
	if errorValue, ok := payload["error"].(map[string]any); ok {
		code, message := providerFailureDetails(map[string]any{"error": errorValue})
		if code != "" || message != "" {
			return code, message, true
		}
	}
	if errorValue, ok := payload["error"].(string); ok && strings.TrimSpace(errorValue) != "" {
		// {"error":"rate limited"} 也是失败；providerFailureDetails 会从字符串 error 取消息。
		code, message := providerFailureDetails(payload)
		if message == "" {
			message = strings.TrimSpace(errorValue)
		}
		return code, message, true
	}

	code := providerBusinessFailureCode(payload["code"])
	if code != "" && code != "0" &&
		code != "success" && code != "succeeded" &&
		code != "ok" && !httpStyleSuccessCode(code) && !volcengineVisualSuccessEnvelope(code, payload) {
		code, message := providerFailureDetails(payload)
		return code, message, true
	}

	status := strings.ToLower(strings.TrimSpace(fmt.Sprint(payload["task_status"])))
	switch status {
	case "failed", "failure", "error", "expired":
		code, message := providerFailureDetails(payload)
		if code == "" {
			code = "task_failed"
		}
		return code, message, true
	}

	return "", "", false
}

// providerBusinessFailureCode 只接受字符串或数字 code；布尔、对象等类型不是业务错误码，
// 不能经 fmt.Sprint 变成 "false"/"map[...]" 后把成功响应误判为失败。
func providerBusinessFailureCode(value any) string {
	switch current := value.(type) {
	case string:
		return strings.ToLower(strings.TrimSpace(current))
	case json.Number:
		return strings.ToLower(strings.TrimSpace(current.String()))
	case float64:
		if current != 0 {
			return strconv.FormatFloat(current, 'f', -1, 64)
		}
		return "0"
	case int:
		return strconv.Itoa(current)
	case int64:
		return strconv.FormatInt(current, 10)
	default:
		return ""
	}
}

// httpStyleSuccessCode 识别 APIMart、WaveSpeed 等把 HTTP 状态码写进信封的成功响应（code=200 等 2xx）。
// 只接受三位数 2xx，2001 之类的供应商业务码仍按失败处理；失败终态由 data.status 另行识别。
func httpStyleSuccessCode(code string) bool {
	return len(code) == 3 && code[0] == '2' && code[1] >= '0' && code[1] <= '9' && code[2] >= '0' && code[2] <= '9'
}

// volcengineVisualSuccessEnvelope 识别火山视觉 OpenAPI（即梦等）的成功信封：code=10000 且 message=Success。
// 只放行这一组合，其他协议里的 10000 仍按业务失败处理。
func volcengineVisualSuccessEnvelope(code string, payload map[string]any) bool {
	return code == "10000" && strings.EqualFold(strings.TrimSpace(stringField(payload, "message")), "success")
}

func normalizedProviderErrorCode(value any) string {
	var code string
	switch current := value.(type) {
	case string:
		code = current
	case fmt.Stringer:
		code = current.String()
	case float64:
		if current != 0 {
			code = fmt.Sprintf("%g", current)
		}
	case int:
		if current != 0 {
			code = fmt.Sprintf("%d", current)
		}
	case int64:
		if current != 0 {
			code = fmt.Sprintf("%d", current)
		}
	}
	code = strings.TrimSpace(code)
	// 外层 code=success / 200 只是信封成功，失败终态在 data.status 里；它不能被记成错误码。
	switch strings.ToLower(code) {
	case "0", "success", "succeeded", "ok":
		return ""
	}
	if httpStyleSuccessCode(code) {
		return ""
	}
	return truncateRunes(code, 80)
}

func isContentModerationFailure(value string) bool {
	return strings.Contains(strings.ToLower(value), contentModerationErrorCode)
}
