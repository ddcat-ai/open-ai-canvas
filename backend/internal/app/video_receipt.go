package app

import (
	"context"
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

// 旧接口仅凭 HTTP 成功无法确认任务完成。插件选出的结果还会由宿主核对解析后的任务状态。
func (r videoReceipt) billable(kind string, result *protocol.Result) bool {
	if !r.final {
		return false
	}
	switch kind {
	case "download", "upload", "cancel":
		return false
	case "cancel-query":
		return protocol.NormalizeStatus(r.status) == protocol.StatusSucceeded
	case "poll", "create":
		return result != nil || protocol.NormalizeStatus(r.status) == protocol.StatusSucceeded
	}
	return true
}

type videoReceiptFormat struct {
	ark, mediaList, gemini bool
	outputTask, taskList   bool
}

func videoFormatFor(providerID, path string) videoReceiptFormat {
	provider := model.ChannelInterfaceType(providerID)
	format := videoReceiptFormat{
		ark:       model.IsVolcengineArkVideoProtocol(provider) || strings.Contains(path, "/contents/generations/tasks"),
		mediaList: provider == model.ChannelInterfaceNewAPIChannel2 || strings.Contains(path, "/v1/video/generations/"),
		gemini:    provider == model.ChannelInterfaceGeminiVeo,
		taskList:  providerID == "kling-v4-official",
	}
	switch providerID {
	case "dashscope-happywan-video", "haryai-happywan", "dashscope-wan-video", "dashscope-wan3-video", "dashscope-minimax-video":
		format.outputTask = true
	}
	return format
}

var errVideoReceiptID = errors.New("上游回查返回了不匹配的任务 ID，请核对原任务")

// 明确区分任务 ID、网关的外层 ID 和输出素材 ID。所有层的显式 task_id 都要校验。
type videoReceiptLayer struct {
	fields   map[string]any
	idIsTask bool
}

func videoReceiptLayers(payload map[string]any, requestID string, format videoReceiptFormat) ([]videoReceiptLayer, bool, error) {
	task, _ := payload["task"].(map[string]any)
	data, _ := payload["data"].(map[string]any)
	items, _ := payload["data"].([]any)
	// NewAPI 在 data.task_id 存在时，外层 id 可能只标识网关请求。
	wrapper := format.mediaList && (data["task_id"] != nil || data["taskId"] != nil)
	output, _ := payload["output"].(map[string]any)
	// 百炼的 output.task_id 标识任务，外层 id 和 data.id 可分别标识网关请求和素材。
	layers := []videoReceiptLayer{{payload, !format.gemini && !wrapper && !format.outputTask}, {task, true}, {data, !format.outputTask}, {output, format.ark}}
	layers = appendVideoMediaLayers(layers, task, 2)
	layers = appendVideoMediaLayers(layers, output, 1)
	if format.gemini {
		response, _ := payload["response"].(map[string]any)
		layers = append(layers, videoReceiptLayer{fields: response})
	}
	layers = appendVideoMediaLayers(layers, data, 2)
	for _, key := range []string{"result", "video", "content", "metadata"} {
		if child, ok := payload[key].(map[string]any); ok {
			layers = append(layers, videoReceiptLayer{fields: child})
			layers = appendVideoMediaLayers(layers, child, 1)
		}
	}
	// 空数组不改变单任务语义。只有声明按任务筛选列表的协议能忽略其他任务项。
	selectedOnly := format.taskList && items != nil
	if len(items) > 0 {
		id, err := firstJSONString(payload, "task_id", "taskId", "id")
		if err != nil {
			return nil, false, errVideoReceiptID
		}
		selectedOnly = format.taskList || id == "" || id != requestID
		for _, item := range items {
			media, ok := item.(map[string]any)
			if !ok {
				selectedOnly = true
				continue
			}
			if format.taskList && (requestID == "" || media["id"] != requestID) {
				continue
			}
			layers = append(layers, videoReceiptLayer{media, format.taskList || (!format.outputTask && (media["status"] != nil || media["usage"] != nil))})
			layers = appendVideoMediaLayers(layers, media, 1)
		}
	}
	if err := checkVideoTaskIDs(requestID, format, layers); err != nil {
		return nil, false, err
	}
	return layers, selectedOnly, nil
}

// 旧接口会从 data 解包后再向下两层选取媒体，插件还会取 metadata.url。
// 只检查这些能提供结果的字段，素材自身的 id 不作为任务标识。
func appendVideoMediaLayers(layers []videoReceiptLayer, parent map[string]any, depth int) []videoReceiptLayer {
	if depth == 0 || parent == nil {
		return layers
	}
	for _, key := range []string{"result", "video", "content", "metadata", "data", "output"} {
		if nested, ok := parent[key].(map[string]any); ok {
			layers = append(layers, videoReceiptLayer{fields: nested})
			layers = appendVideoMediaLayers(layers, nested, depth-1)
		}
	}
	// Seedance 网关和批量任务可用 outputs 交付媒体。单项 id 标识素材，task_id 仍标识任务。
	outputs, _ := parent["outputs"].([]any)
	for _, item := range outputs {
		if output, ok := item.(map[string]any); ok {
			layers = append(layers, videoReceiptLayer{fields: output})
			layers = appendVideoMediaLayers(layers, output, depth-1)
		}
	}
	return layers
}

func readVideoReceipt(payload map[string]any, requestID string, format videoReceiptFormat, result *protocol.Result) (videoReceipt, error) {
	layers, selectedOnly, err := videoReceiptLayers(payload, requestID, format)
	if err != nil {
		return videoReceipt{}, err
	}
	receipt := videoReceipt{final: true}
	if format.gemini {
		name, err := firstJSONString(payload, "name")
		if err != nil || (name != "" && requestID != "" && name != requestID) {
			return videoReceipt{}, errVideoReceiptID
		}
		if done, _ := payload["done"].(bool); !done {
			return videoReceipt{status: "running"}, nil
		}
		if payload["error"] != nil {
			return videoReceipt{status: "failed"}, nil
		}
		receipt.status = "succeeded"
	}
	for _, layer := range layers {
		for _, key := range []string{"status", "state", "task_status"} {
			value, exists := layer.fields[key]
			if !exists {
				continue
			}
			// 部分网关把 HTTP 状态码和任务状态一起返回。
			if !format.ark && successfulHTTPStatus(value) {
				continue
			}
			status, _ := value.(string)
			status = strings.ToLower(strings.TrimSpace(status))
			if status == "" || (receipt.status != "" && protocol.NormalizeStatus(receipt.status) != protocol.NormalizeStatus(status)) {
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
	if selectedOnly {
		// 真正的批量查询只能使用插件为本任务选中的用量。
		if result != nil {
			receipt.usage = result.Usage
		}
		return receipt, nil
	}

	task, _ := payload["task"].(map[string]any)
	data, _ := payload["data"].(map[string]any)
	output, _ := payload["output"].(map[string]any)
	raw, _ := payload["usage"].(map[string]any)
	if task != nil {
		// 网关外层的 usage 可能属于整批任务。
		raw, _ = task["usage"].(map[string]any)
		metadata, _ := task["metadata"].(map[string]any)
		nested, _ := metadata["usage"].(map[string]any)
		raw = supplementVideoUsage(raw, nested)
	} else {
		// 仅在同一任务的回执内补齐。不能用另一层的合计覆盖已明确给出的分项。
		sources := []map[string]any{data, output}
		if format.gemini {
			response, _ := payload["response"].(map[string]any)
			sources = append(sources, response)
		}
		for _, source := range sources {
			nested, _ := source["usage"].(map[string]any)
			raw = supplementVideoUsage(raw, nested)
		}
	}
	receipt.usage = raw
	if result != nil && (result.UsageMapped || result.Usage != nil) {
		// 交付流程补入输出秒数后，日志仍需使用原始回执中精确的 Token。
		receipt.usage = supplementVideoUsage(mappedVideoUsage(result.Usage, raw), raw)
	}
	return receipt, nil
}

func successfulHTTPStatus(value any) bool {
	switch code := value.(type) {
	case json.Number:
		n, err := code.Int64()
		return err == nil && n >= 200 && n < 300
	case float64:
		return code >= 200 && code < 300 && code == float64(int(code))
	}
	return false
}

func checkVideoTaskIDs(expected string, format videoReceiptFormat, layers []videoReceiptLayer) error {
	for _, layer := range layers {
		object := layer.fields
		keys := []string{"task_id", "taskId"}
		if layer.idIsTask && (!format.mediaList || (object["task_id"] == nil && object["taskId"] == nil)) {
			keys = append(keys, "id")
		}
		for _, key := range keys {
			id, err := firstJSONString(object, key)
			if err != nil || (id != "" && expected != "" && id != expected) {
				return errVideoReceiptID
			}
			if id != "" {
				expected = id
			}
		}
	}
	return nil
}

// 同一任务的完整视频分项优先于合计或文本用量。整组选择，不跨层拼凑输入和输出，
// 不覆盖已有的显式零值或格式错误的分项。输出时长独立选择。
func supplementVideoUsage(primary, secondary map[string]any) map[string]any {
	if len(primary) == 0 {
		return secondary
	}
	if len(secondary) == 0 {
		return primary
	}
	_, hasInput := primary["input_video_tokens"]
	_, hasOutput := primary["output_video_tokens"]
	_, nestedInput := secondary["input_video_tokens"]
	_, nestedOutput := secondary["output_video_tokens"]
	preferDetail := !hasInput && !hasOutput && nestedInput && nestedOutput
	source := secondary
	if !preferDetail {
		for key := range primary {
			if strings.Contains(strings.ToLower(key), "tokens") {
				source = primary
				break
			}
		}
	}
	// 两个来源只各取一组字段，避免与另一层的合计或文本 Token 混算。
	duration, ok := primary["output_video_duration"]
	if !ok {
		duration, ok = secondary["output_video_duration"]
	}
	if ok {
		source = maps.Clone(source)
		source["output_video_duration"] = duration
	}
	return source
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
	format := videoFormatFor(meta.ID, meta.Poll)
	payload, ok := decodeProviderResponsePayload(body)
	if !ok {
		return nil
	}
	receipt, err := readVideoReceipt(payload, id, format, state.Result)
	if err != nil {
		return err
	}
	if state.Status != protocol.StatusSucceeded {
		return nil
	}
	if !receipt.final {
		return errors.New("上游视频回执尚未确认任务成功")
	}
	// 只补入已验证的输出秒数，不能把未映射的上游响应直接暴露到任务结果。
	if seconds := generatedVideoOutputSeconds(receipt.usage); seconds > 0 {
		if state.Result == nil {
			state.Result = &protocol.Result{}
		}
		setVideoOutputSeconds(state.Result, seconds)
	}
	return nil
}

func setVideoOutputSeconds(result *protocol.Result, seconds float64) {
	if result.Usage == nil {
		result.Usage = make(map[string]any)
	}
	result.Usage["output_video_duration"] = seconds
}

// 只在结果接口已确认任务成功且媒体清单有效后补齐生成用量。下载日志仍用于排障，
// 不参与结算，也不增加轮询次数。恢复时可能只剩更正任务 ID 后单独保存的轮询记录。
func recordVideoManifestUsage(ctx context.Context, taskID string, meta protocol.Metadata, body []byte, result *protocol.Result) error {
	analytics, _ := ctx.Value(providerAnalyticsKey{}).(providerAnalyticsContext)
	if analytics.Service == nil || analytics.UserID == "" || analytics.BillingOrderID == "" || analytics.TaskID == "" || taskID == "" {
		return nil
	}
	payload, ok := decodeProviderResponsePayload(body)
	if !ok {
		return nil
	}
	format := videoFormatFor(meta.ID, meta.Poll)
	receipt, err := readVideoReceipt(payload, taskID, format, result)
	if err != nil || !receipt.final {
		return err
	}
	input, output, kind := videoTokenUsage(receipt.usage, format.ark)
	if kind == "" {
		return nil
	}
	probe := model.ApiCallLog{TaskID: analytics.TaskID, UserID: analytics.UserID, ChannelID: analytics.ChannelID,
		BillingOrderID: analytics.BillingOrderID, ProviderRequestID: taskID, Capability: "video", RequestKind: "download"}
	_, err = analytics.Service.repo.UpdateAsyncMediaAPICallRoot(probe, func(root *model.ApiCallLog) bool {
		if protocol.NormalizeStatus(root.ProviderStatus) != protocol.StatusSucceeded {
			return false
		}
		if root.UsageAvailable && (root.VideoTokenKind == model.VideoTokensDetail || kind != model.VideoTokensDetail) {
			return false
		}
		root.UsageAvailable, root.VideoTokenKind = true, kind
		root.InputTokens, root.OutputTokens = input, output
		return true
	})
	return err
}
