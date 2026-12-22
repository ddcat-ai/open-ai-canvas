// 调用日志的费用估算与上游响应补全（请求 ID、视频 token、失败摘要）。

package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/eventstream"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func (s *Service) estimateCallCost(log *model.ApiCallLog) {
	if log.Status == model.ApiCallStatusFailed && !log.UsageAvailable {
		return
	}
	pricing, err := s.repo.ModelPricing(log.ChannelID, log.Model, log.Capability)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return
		}
		return
	}
	cost := int64(0)
	if log.Billable {
		cost = pricing.PerRequestMicros
	}
	cost += log.InputTokens * pricing.InputPerMillionMicros / 1_000_000
	cost += log.OutputTokens * pricing.OutputPerMillionMicros / 1_000_000
	cost += log.CachedTokens * pricing.CachedPerMillionMicros / 1_000_000
	cost += int64(log.MediaCount) * pricing.PerMediaMicros
	cost += int64(log.VideoSeconds) * pricing.PerVideoSecondMicros
	log.EstimatedCostMicros = cost
	log.CostAvailable = true
	log.Currency = pricing.Currency
}

func (s *Service) EnrichAPICallLog(log *model.ApiCallLog, responseBody []byte) {
	s.enrichProviderCallLog(log, responseBody, nil)
}

func (s *Service) enrichProviderCallLog(log *model.ApiCallLog, responseBody []byte, result *protocol.Result) {
	if log == nil {
		return
	}
	if log.ProviderRequestID == "" {
		log.ProviderRequestID = providerRequestIDFromPath(log.Path)
	}
	payloads := providerResponsePayloads(responseBody)
	for _, payload := range payloads {
		s.enrichAPICallLogPayload(log, payload, result)
	}
	s.enrichAPICallLogFailureSummary(log, responseBody)
}

func (s *Service) enrichAPICallLogFailureSummary(log *model.ApiCallLog, responseBody []byte) {
	if log.Status != model.ApiCallStatusFailed || log.StatusCode < 400 {
		return
	}
	userMessage := providerUserFacingErrorMessage(providerHTTPError{
		StatusCode: log.StatusCode,
		Body:       string(responseBody),
	})
	detail := strings.TrimSpace(log.Error)
	if detail == "" || detail == userMessage || strings.Contains(userMessage, "；上游："+detail) {
		log.Error = userMessage
		return
	}
	if strings.Contains(detail, userMessage) {
		return
	}
	log.Error = truncateRunes(userMessage+"；上游："+detail, 2_000)
}

func (s *Service) enrichAPICallLogPayload(log *model.ApiCallLog, payload map[string]any, result *protocol.Result) {
	nestedTaskID := ""
	if data, ok := payload["data"].(map[string]any); ok {
		if log.Capability == "video" && strings.Contains(log.Path, "/v1/video/generations") {
			if extracted, err := firstJSONString(data, "task_id", "taskId"); err == nil {
				nestedTaskID = extracted
			}
		}
		for key, value := range data {
			if _, exists := payload[key]; !exists {
				payload[key] = value
			}
		}
	}
	// Responses API 的终态 SSE 把实际响应（包括 usage）放在 response 字段中。
	if response, ok := payload["response"].(map[string]any); ok {
		for key, value := range response {
			if _, exists := payload[key]; !exists {
				payload[key] = value
			}
		}
	}
	if log.Status == model.ApiCallStatusFailed {
		errorCode, errorMessage := providerFailureDetails(payload)
		log.ErrorCode = errorCode
		if errorMessage != "" {
			log.Error = errorMessage
		}
	}
	arkVideo := log.Capability == "video" && strings.Contains(log.Path, "/contents/generations/tasks")
	usage, _ := payload["usage"].(map[string]any)
	// Anthropic 流式把输入与缓存用量放在 message_start.message.usage，message_delta 只补输出。
	if message, ok := payload["message"].(map[string]any); ok && usage == nil {
		usage, _ = message["usage"].(map[string]any)
	}
	if log.Capability == "video" {
		log.CachedTokens, log.CacheWriteTokens = 0, 0
		_, batch := payload["data"].([]any)
		if batch && (log.RequestKind == "poll" || log.RequestKind == "cancel-query") {
			// 批量轮询的顶层用量属于整批，只接受插件选中的任务。
			delete(payload, "usage")
			if result != nil {
				payload["usage"] = result.Usage
			}
		} else if result != nil && (result.UsageMapped || result.Usage != nil) {
			payload["usage"] = singleVideoTaskUsage(payload, result.Usage, log.ProviderRequestID, arkVideo)
		}
		if code, ok := payload["status"].(json.Number); ok && result != nil && !arkVideo {
			// 网关的 HTTP 状态码不代表任务状态，仍须检查内层状态和插件终态。
			if n, err := code.Int64(); err == nil && n >= 200 && n < 300 {
				delete(payload, "status")
			}
		}
		clearVideoTokenUsage(log)
		if status, final := videoUsageFinal(payload, arkVideo); final {
			log.InputTokens, log.OutputTokens, log.VideoTokenKind = videoTokenUsage(payload, arkVideo)
			if status != "" && log.VideoTokenKind != "" {
				log.ProviderStatus = status
			}
		}
		log.UsageAvailable = log.VideoTokenKind != ""
	} else if usage != nil {
		applyTextTokenUsage(log, usage)
	}
	if usageMetadata, ok := payload["usageMetadata"].(map[string]any); ok && log.Capability != "video" {
		inputTokens, inputAvailable := firstInt64Value(usageMetadata, "promptTokenCount")
		outputTokens, outputAvailable := firstInt64Value(usageMetadata, "candidatesTokenCount")
		if inputAvailable {
			log.InputTokens = inputTokens
		}
		if outputAvailable {
			log.OutputTokens = outputTokens
		}
		if inputAvailable || outputAvailable {
			log.UsageAvailable = true
		}
		log.CachedTokens = firstInt64(usageMetadata, "cachedContentTokenCount")
	}
	if log.ProviderRequestID == "" && log.RequestKind != "poll" && log.RequestKind != "cancel" {
		keys := []string{"task_id", "taskId", "id", "name"}
		if log.Capability == "text" {
			keys = append(keys, "request_id")
		}
		extracted, _ := firstJSONString(payload, keys...)
		log.ProviderRequestID = firstNonEmpty(nestedTaskID, extracted)
	}
	log.ProviderStatus = strings.ToLower(firstNonEmpty(stringField(payload, "status"), log.ProviderStatus))
	if providerStatus := protocol.NormalizeStatus(log.ProviderStatus); providerStatus == protocol.StatusFailed || providerStatus == protocol.StatusCancelled {
		log.Status = model.ApiCallStatusFailed
		errorCode, errorMessage := providerFailureDetails(payload)
		log.ErrorCode = firstNonEmpty(errorCode, log.ErrorCode)
		log.Error = firstNonEmpty(errorMessage, log.Error)
	}
	if log.Capability == "image" {
		if data, ok := payload["data"].([]any); ok {
			log.MediaCount = len(data)
		} else if images, ok := payload["images"].([]any); ok {
			log.MediaCount = len(images)
		}
	}
}

// applyTextTokenUsage 把各协议的文本 usage 归一为：InputTokens 含缓存命中和缓存写入，
// CachedTokens 是缓存命中，CacheWriteTokens 是缓存写入。结算按 InputTokens - CachedTokens - CacheWriteTokens 计普通输入。
//
// OpenAI 兼容协议的 prompt_tokens / input_tokens 已包含缓存；百炼和 OpenRouter 的缓存写入分别在
// prompt_tokens_details.cache_creation_input_tokens 与 cache_write_tokens。Anthropic 原生 usage 的
// input_tokens 不含 cache_read_input_tokens 和 cache_creation_input_tokens，这里补齐成总输入。
func applyTextTokenUsage(log *model.ApiCallLog, usage map[string]any) {
	inputTokens, inputAvailable := firstInt64Value(usage, "input_tokens", "prompt_tokens")
	outputTokens, outputAvailable := firstInt64Value(usage, "output_tokens", "completion_tokens")
	if outputAvailable {
		log.OutputTokens = outputTokens
	}
	if inputAvailable || outputAvailable {
		log.UsageAvailable = true
	}
	inputDetails, hasInputDetails := usage["input_tokens_details"].(map[string]any)
	promptDetails, hasPromptDetails := usage["prompt_tokens_details"].(map[string]any)
	if hasInputDetails {
		log.CachedTokens = firstInt64(inputDetails, "cached_tokens", "cache_read_input_tokens")
	}
	if hasPromptDetails && log.CachedTokens == 0 {
		log.CachedTokens = firstInt64(promptDetails, "cached_tokens", "cache_read_input_tokens")
	}
	if log.CachedTokens == 0 {
		log.CachedTokens = firstInt64(usage, "cached_tokens", "cache_read_input_tokens", "prompt_cache_hit_tokens")
	}
	for _, details := range []map[string]any{inputDetails, promptDetails} {
		if written, ok := firstInt64Value(details, "cache_creation_input_tokens", "cache_write_tokens"); ok {
			log.CacheWriteTokens = written
		}
	}
	_, hasPromptTokens := usage["prompt_tokens"]
	written, hasWrite := firstInt64Value(usage, "cache_creation_input_tokens")
	read, hasRead := firstInt64Value(usage, "cache_read_input_tokens")
	// 只有带 Anthropic 缓存字段、且没有 OpenAI prompt_tokens / input_tokens_details 的 usage 才按“不含缓存”补齐，
	// LiteLLM 等网关把 cache_creation_input_tokens 放在 prompt_tokens 旁时是否已计入并不一致，保持原口径。
	if inputAvailable && !hasPromptTokens && !hasInputDetails && (hasWrite || hasRead) {
		log.CachedTokens, log.CacheWriteTokens = read, written
		inputTokens += read + written
	}
	if inputAvailable {
		log.InputTokens = inputTokens
	}
}

func clearVideoTokenUsage(log *model.ApiCallLog) {
	log.UsageAvailable, log.VideoTokenKind = false, ""
	log.InputTokens, log.OutputTokens, log.CachedTokens, log.CacheWriteTokens = 0, 0, 0, 0
}

// 只补读能确认属于本次任务的用量。网关使用 task 时，外层 usage 可能是汇总值。
func singleVideoTaskUsage(payload, mapped map[string]any, requestID string, ark bool) map[string]any {
	if task, ok := payload["task"].(map[string]any); ok {
		raw, _ := task["usage"].(map[string]any)
		if len(raw) == 0 {
			metadata, _ := task["metadata"].(map[string]any)
			raw, _ = metadata["usage"].(map[string]any)
		}
		return mappedVideoUsage(mapped, raw)
	}
	raw, _ := payload["usage"].(map[string]any)
	if requestID == "" {
		return mappedVideoUsage(mapped, raw)
	}
	// 已映射的 Token 字段（包括零值或非法值）优先，不能用另一组用量覆盖。
	for key := range mapped {
		if strings.Contains(strings.ToLower(key), "tokens") {
			return mappedVideoUsage(mapped, raw)
		}
	}
	// 方舟插件也能解析 data 中的单任务结果，但默认只映射顶层 usage。
	if data, ok := payload["data"].(map[string]any); ok && ark {
		id, _ := firstJSONString(data, "id", "task_id", "taskId")
		if _, final := videoUsageFinal(data, true); final && id == requestID {
			nested, _ := data["usage"].(map[string]any)
			return nested
		}
	}
	// 只映射时长、尺寸的插件仍可返回显式的视频 Token 明细。
	if payload["data"] == nil && raw["input_video_tokens"] != nil && raw["output_video_tokens"] != nil {
		id, _ := firstJSONString(payload, "id", "task_id", "taskId")
		if id == requestID {
			return raw
		}
	}
	return mappedVideoUsage(mapped, raw)
}

// 用量来源由插件选择。使用同一字段的原始 JSON 数字，避免插件解码为 float64 后丢失整数精度。
func mappedVideoUsage(mapped, raw map[string]any) map[string]any {
	usage := maps.Clone(mapped)
	for key, value := range mapped {
		n, ok := value.(float64)
		number, present := raw[key].(json.Number)
		if ok && present {
			if decoded, err := number.Float64(); err == nil && decoded == n {
				usage[key] = number
			}
		}
	}
	return usage
}

func videoUsageFinal(payload map[string]any, arkProtocol bool) (string, bool) {
	// 普通 HTTP 回执也可能把任务状态放在 task 或 output 内。同步结果允许无状态。
	task, _ := payload["task"].(map[string]any)
	output, _ := payload["output"].(map[string]any)
	var terminal string
	for _, fields := range []map[string]any{payload, task, output} {
		for _, key := range []string{"status", "state", "task_status"} {
			if raw, exists := fields[key]; exists {
				status, _ := raw.(string)
				if protocol.NormalizeStatus(status) != protocol.StatusSucceeded || (arkProtocol && !strings.EqualFold(strings.TrimSpace(status), "succeeded")) {
					return "", false
				}
				terminal = status
			}
		}
	}
	return terminal, true
}

func videoTokenUsage(payload map[string]any, arkProtocol bool) (int64, int64, string) {
	usage, _ := payload["usage"].(map[string]any)
	// 只采信明确的视频输入字段。显式的零值与缺失值含义不同。
	rawInput, hasInput := usage["input_video_tokens"]
	rawOutput, hasOutput := usage["output_video_tokens"]
	input, validInput := videoTokenCount(rawInput)
	output, validOutput := videoTokenCount(rawOutput)
	if (hasInput && !validInput) || (hasOutput && !validOutput) {
		return 0, 0, ""
	}
	// 通用协议的 completion_tokens 和 output_tokens 是输出量；Ark 的 completion_tokens 是合计。
	if !arkProtocol && !hasOutput {
		rawOutput, hasOutput = usage["completion_tokens"]
		if !hasOutput {
			rawOutput, hasOutput = usage["output_tokens"]
		}
		if hasOutput {
			output, validOutput = videoTokenCount(rawOutput)
			if !validOutput || (output == 0 && !hasInput) {
				return 0, 0, ""
			}
			if !hasInput {
				// 通用输出不能与可能含文本的总量相减，推算参考视频输入。
				return 0, output, model.VideoTokensOutput
			}
		}
	}
	if hasInput && hasOutput {
		return input, output, model.VideoTokensDetail
	}
	rawTotal, hasTotal := usage["total_tokens"]
	if arkProtocol {
		if completion, ok := usage["completion_tokens"]; ok {
			rawTotal, hasTotal = completion, true
		}
	} else if hasTotal {
		// 通用回执混有文本、缓存等用量时，total_tokens 无法用来推算视频分项。
		for key := range usage {
			switch key {
			case "total_tokens", "input_video_tokens", "output_video_tokens":
				continue
			}
			if strings.Contains(strings.ToLower(key), "tokens") {
				hasTotal = false
				break
			}
		}
	}
	if !hasTotal {
		if hasOutput && output > 0 {
			return 0, output, model.VideoTokensOutput
		}
		return 0, 0, ""
	}
	total, valid := videoTokenCount(rawTotal)
	if !valid || total == 0 || input > total || output > total {
		return 0, 0, ""
	}
	if hasInput {
		return input, total - input, model.VideoTokensDetail
	}
	if hasOutput {
		return total - output, output, model.VideoTokensDetail
	}
	return 0, total, model.VideoTokensTotal
}

func videoTokenCount(value any) (int64, bool) {
	// 声明式插件通过 json.Unmarshal 解析，自浮点数恢复用量只接受精确整数范围。
	if n, ok := value.(float64); ok {
		return int64(n), n >= 0 && n < 1<<53 && n == float64(int64(n))
	}
	number, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	tokens, err := number.Int64()
	return tokens, err == nil && tokens >= 0
}

func providerResponsePayloads(responseBody []byte) []map[string]any {
	if len(responseBody) == 0 {
		return nil
	}
	if payload, ok := decodeProviderResponsePayload(responseBody); ok {
		return []map[string]any{payload}
	}

	// 流式文本的用量只出现在最后一个 SSE data 事件中，不能把整段响应当作 JSON。
	result := make([]map[string]any, 0)
	var decoder eventstream.Decoder
	decoder.Feed(responseBody, func(_, raw string) {
		if event, ok := decodeProviderResponsePayload([]byte(raw)); ok {
			result = append(result, event)
		}
	})
	return result
}

func decodeProviderResponsePayload(data []byte) (map[string]any, bool) {
	if !json.Valid(data) {
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var payload map[string]any
	err := decoder.Decode(&payload)
	return payload, err == nil && payload != nil
}

func providerRequestIDFromPath(path string) string {
	parts := strings.Split(strings.Trim(strings.TrimSpace(path), "/"), "/")
	for index := len(parts) - 1; index >= 0; index-- {
		part := strings.TrimSpace(parts[index])
		if part == "" || part == "content" || part == "download" {
			continue
		}
		if index > 0 && (parts[index-1] == "videos" || parts[index-1] == "tasks") {
			return part
		}
		break
	}
	return ""
}

func firstInt64(values map[string]any, keys ...string) int64 {
	value, _ := firstInt64Value(values, keys...)
	return value
}

func firstInt64Value(values map[string]any, keys ...string) (int64, bool) {
	for _, key := range keys {
		switch value := values[key].(type) {
		case float64:
			return int64(value), true
		case int64:
			return value, true
		case json.Number:
			parsed, err := value.Int64()
			return parsed, err == nil
		}
	}
	return 0, false
}
