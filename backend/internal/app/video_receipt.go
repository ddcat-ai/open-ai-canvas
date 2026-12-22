package app

import (
	"encoding/json"
	"errors"
	"maps"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

// 同一份回执同时供任务交付、取消对账和计费日志使用。批量任务的选择权留给插件。
type videoReceipt struct {
	status string
	final  bool
	usage  map[string]any
}

func readVideoReceipt(payload map[string]any, requestID string, ark bool, result *protocol.Result) (videoReceipt, error) {
	task, _ := payload["task"].(map[string]any)
	output, _ := payload["output"].(map[string]any)
	data, _ := payload["data"].(map[string]any)
	_, batch := payload["data"].([]any)
	fields := []map[string]any{payload, task, output}
	if ark {
		// 方舟从不同层分别选择 id、status 和 video_url。不能只校验第一个非空 ID。
		if err := checkArkTaskIDs(requestID, payload, data, task, output); err != nil {
			return videoReceipt{}, err
		}
		fields = append(fields, data)
	}
	receipt := videoReceipt{final: true}
	for _, object := range fields {
		for _, key := range []string{"status", "state", "task_status"} {
			value, exists := object[key]
			if !exists {
				continue
			}
			// 部分网关把 HTTP 状态码和任务状态一起返回。
			if code, ok := value.(json.Number); ok && result != nil && !ark {
				if n, err := code.Int64(); err == nil && n >= 200 && n < 300 {
					continue
				}
			}
			status, _ := value.(string)
			status = strings.ToLower(strings.TrimSpace(status))
			if ark && (status == "" || (receipt.status != "" && protocol.NormalizeStatus(receipt.status) != protocol.NormalizeStatus(status))) {
				return videoReceipt{}, errors.New("上游视频回执的任务状态不一致")
			}
			receipt.status = status
			if protocol.NormalizeStatus(status) != protocol.StatusSucceeded {
				receipt.final = false
			}
		}
	}
	if !receipt.final {
		return receipt, nil
	}
	if batch {
		if result != nil {
			receipt.usage = result.Usage
		}
		return receipt, nil
	}

	raw, _ := payload["usage"].(map[string]any)
	if task != nil {
		// 网关外层的 usage 可能属于整批任务。
		raw, _ = task["usage"].(map[string]any)
		if len(raw) == 0 {
			metadata, _ := task["metadata"].(map[string]any)
			raw, _ = metadata["usage"].(map[string]any)
		}
	}
	if result != nil && (result.UsageMapped || result.Usage != nil) {
		receipt.usage = mappedVideoUsage(result.Usage, raw)
		// 只映射时长或尺寸的单任务插件仍可提供部分视频用量。保留整组 Token 字段用于校验混合用量。
		id, _ := firstJSONString(payload, "id", "task_id", "taskId")
		if !ark && task == nil && payload["data"] == nil && requestID != "" && id == requestID {
			receipt.usage = supplementVideoUsage(receipt.usage, raw)
		}
	} else {
		receipt.usage = raw
	}
	if ark {
		nested, _ := data["usage"].(map[string]any)
		receipt.usage = supplementVideoUsage(receipt.usage, raw)
		receipt.usage = supplementVideoUsage(receipt.usage, nested)
	}
	return receipt, nil
}

func checkArkTaskIDs(expected string, objects ...map[string]any) error {
	for _, object := range objects {
		for _, key := range []string{"id", "task_id", "taskId"} {
			id, err := firstJSONString(object, key)
			if err != nil || (id != "" && expected != "" && id != expected) {
				return errors.New("上游回查返回了不匹配的任务 ID，请核对原任务")
			}
			if id != "" {
				expected = id
			}
		}
	}
	return nil
}

// 已映射的 Token 必须整组优先，包括零值和非法值。输出时长独立选择，不用合计时长代替。
func supplementVideoUsage(mapped, raw map[string]any) map[string]any {
	if len(raw) == 0 {
		return mapped
	}
	hasTokens := false
	for key := range mapped {
		if strings.Contains(strings.ToLower(key), "tokens") {
			hasTokens = true
			break
		}
	}
	var usage map[string]any
	for key, value := range raw {
		if key == "output_video_duration" {
			if _, exists := mapped[key]; exists {
				continue
			}
		} else if hasTokens || !strings.Contains(strings.ToLower(key), "tokens") {
			continue
		}
		if usage == nil {
			usage = make(map[string]any, len(mapped)+1)
			maps.Copy(usage, mapped)
		}
		usage[key] = value
	}
	if usage == nil {
		return mapped
	}
	return usage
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

func normalizeVideoResult(body []byte, id string, meta protocol.Metadata, state *protocol.CreateResult) error {
	ark := model.IsVolcengineArkVideoProtocol(model.ChannelInterfaceType(meta.ID))
	payload, ok := decodeProviderResponsePayload(body)
	if !ok {
		return nil
	}
	receipt, err := readVideoReceipt(payload, id, ark, state.Result)
	if err != nil {
		return err
	}
	if state.Status != protocol.StatusSucceeded {
		return nil
	}
	if !receipt.final && ark {
		return errors.New("上游视频回执尚未确认任务成功")
	}
	// 只补入已验证的输出秒数，不能把未映射的上游响应直接暴露到任务结果。
	if seconds := generatedVideoOutputSeconds(receipt.usage); seconds > 0 {
		if state.Result == nil {
			state.Result = &protocol.Result{}
		}
		if state.Result.Usage == nil {
			state.Result.Usage = make(map[string]any)
		}
		state.Result.Usage["output_video_duration"] = seconds
	}
	return nil
}
