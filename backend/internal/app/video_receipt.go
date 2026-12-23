package app

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

// 同一份回执同时供任务交付、取消对账和计费日志使用。批量任务的选择权留给插件。
type videoReceipt struct {
	status        string
	url           string
	final         bool
	ark           bool
	usage         map[string]any
	discardMapped bool
}

// 旧接口仅凭 HTTP 成功无法确认任务完成。插件选出的结果还会由宿主核对解析后的任务状态。
func (r videoReceipt) billable(kind string, result *protocol.Result) bool {
	if !r.final || slices.Contains(model.VideoNonGenerationKinds(), kind) {
		return false
	}
	switch kind {
	case "cancel-query":
		return protocol.NormalizeStatus(r.status) == protocol.StatusSucceeded
	case "poll", "create":
		return result != nil || protocol.NormalizeStatus(r.status) == protocol.StatusSucceeded
	}
	return true
}

type videoReceiptFormat struct {
	ark, mediaList, gemini bool
	jimeng                 bool
	outputTask, taskList   bool
	plugin                 bool
	legacySeedance         bool
}

func videoFormatFor(providerID, path string) videoReceiptFormat {
	provider := model.ChannelInterfaceType(providerID)
	format := videoReceiptFormat{
		plugin:    providerID != "",
		ark:       model.IsVolcengineArkVideoProtocol(provider) || strings.Contains(path, "/contents/generations/tasks"),
		mediaList: provider == model.ChannelInterfaceNewAPIChannel2 || strings.Contains(path, "/v1/video/generations/"),
		gemini:    provider == model.ChannelInterfaceGeminiVeo,
		jimeng:    provider == model.ChannelInterfaceVolcengineJiMengVideo,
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
	media    bool
}

// 只有明确完成的任务才能忽略其他地址的素材状态。网关成功码和素材 URL
// 都不能证明生成成功，尤其是插件会把带 URL 的未知状态当成已交付时。
func videoTaskSucceeded(payload map[string]any, format videoReceiptFormat) bool {
	confirmed := func(fields map[string]any) bool {
		for _, key := range []string{"status", "state", "task_status"} {
			if status, ok := fields[key].(string); ok && protocol.NormalizeStatus(status) == protocol.StatusSucceeded {
				return true
			}
		}
		return false
	}
	task, _ := payload["task"].(map[string]any)
	output, _ := payload["output"].(map[string]any)
	return confirmed(payload) || confirmed(task) || (format.outputTask && confirmed(output)) ||
		(format.gemini && payload["done"] == true && payload["error"] == nil)
}

// 空地址只判断是否为素材。插件对列表和嵌套对象的地址优先级不同，核对用量时
// 以实际选中的地址为准，不能在宿主端按另一套优先级重新挑选。
func hasVideoMediaURL(fields map[string]any, selected string) bool {
	matches := func(value any) bool {
		url, _ := value.(string)
		url = strings.TrimSpace(url)
		return url != "" && (selected == "" || url == selected)
	}
	for _, key := range []string{"url", "uri", "video_url", "videoUrl", "output_url", "outputUrl", "result_url", "resultUrl", "file_url", "fileUrl", "download_url", "direct_url", "watermark_url"} {
		if matches(fields[key]) {
			return true
		}
	}
	metadata, _ := fields["metadata"].(map[string]any)
	return matches(metadata["url"]) || matches(metadata["direct_url"]) || matches(metadata["video_url"])
}

// 有些协议将地址放在 data.result，把同一素材的状态和用量放在 data。
// 只认单个对象的地址，不把整个 results 列表或参考素材当成一条成片。
func videoMediaFields(fields map[string]any) map[string]any {
	if hasVideoMediaURL(fields, "") {
		return fields
	}
	nested, _ := fields["result"].(map[string]any)
	if hasVideoMediaURL(nested, "") {
		return nested
	}
	return nil
}

// 没有插件选择结果时不能从多个候选素材中猜一个，多个输出也不能拿单个文件的明细结算。
func selectedVideoURL(result *protocol.Result) string {
	if result == nil || len(result.Videos) != 1 {
		return ""
	}
	return strings.TrimSpace(result.Videos[0].URL)
}

func videoReceiptLayers(payload map[string]any, requestID string, format videoReceiptFormat, taskSucceeded bool) ([]videoReceiptLayer, bool, error) {
	task, _ := payload["task"].(map[string]any)
	data, _ := payload["data"].(map[string]any)
	items, _ := payload["data"].([]any)
	// NewAPI 先选 data.task_id 或外层 task_id，再回退到 data.id、id。
	// 已有显式任务标识时，媒体对象上的 id 和网关 id 都不再是任务标识。
	dataID, _ := firstJSONString(data, "task_id", "taskId")
	outerID, _ := firstJSONString(payload, "task_id", "taskId")
	wrapper := format.mediaList && (dataID != "" || outerID != "")
	// 素材状态与 ID 的含义分开判断。用 id 回退识别任务时仍须校验 id。
	dataIDIsTask := !format.outputTask && (!format.mediaList || (dataID == "" && !(wrapper && hasVideoMediaURL(data, ""))))
	output, _ := payload["output"].(map[string]any)
	// data 对象和列表项共享素材语义，批量任务项的状态始终按任务校验。
	isDataMedia := func(fields map[string]any) bool {
		return !format.taskList && (taskSucceeded || format.mediaList) && videoMediaFields(fields) != nil
	}
	// 百炼的 output.task_id 标识任务，外层 id 和 data.id 可分别标识网关请求和素材。
	layers := []videoReceiptLayer{
		{fields: payload, idIsTask: !format.gemini && !wrapper && !format.outputTask},
		{fields: task, idIsTask: true},
		{fields: data, idIsTask: dataIDIsTask, media: isDataMedia(data)},
		{fields: output, idIsTask: format.ark, media: !format.outputTask && videoMediaFields(output) != nil},
	}
	layers = appendVideoMediaLayers(layers, payload, 3, true)
	layers = appendVideoMediaLayers(layers, task, 2, false)
	layers = appendVideoMediaLayers(layers, data, 2, false)
	layers = appendVideoMediaLayers(layers, output, 2, false)
	if format.gemini {
		response, _ := payload["response"].(map[string]any)
		layers = append(layers, videoReceiptLayer{fields: response})
		layers = appendVideoMediaLayers(layers, response, 3, false)
	}
	// 空数组不改变单任务语义。只有声明按任务筛选列表的协议能忽略其他任务项。
	selectedOnly := format.taskList && items != nil
	if len(items) > 0 {
		// 按协议取任务身份。百炼的网关 id、附加标签和媒体记录不改变 output 的归属。
		id, err := firstJSONString(payload, "task_id", "taskId", "id")
		switch {
		case format.outputTask:
			id, err = firstJSONString(output, "task_id", "taskId")
			id = firstNonEmpty(id, outerID)
		case format.gemini:
			id, err = firstJSONString(payload, "name")
		case task != nil && !format.mediaList:
			taskID, _ := firstJSONString(task, "task_id", "taskId", "id")
			id = firstNonEmpty(taskID, id)
		}
		if err != nil {
			return nil, false, errVideoReceiptID
		}
		selectedOnly = format.taskList || id == "" || id != requestID
		for _, item := range items {
			media, ok := item.(map[string]any)
			if !ok {
				// 普通单任务响应可以附带字符串标签，只有媒体列表才需要识别列表项。
				if format.mediaList || format.taskList {
					selectedOnly = true
				}
				continue
			}
			if format.taskList && (requestID == "" || media["id"] != requestID) {
				continue
			}
			itemID, _ := firstJSONString(media, "task_id", "taskId")
			isMedia := isDataMedia(media)
			asset := format.mediaList && (id != "" || itemID != "") && isMedia
			idIsTask := format.taskList || (!asset && !format.outputTask && (media["status"] != nil || media["usage"] != nil))
			layers = append(layers, videoReceiptLayer{fields: media, idIsTask: idIsTask, media: isMedia})
			layers = appendVideoMediaLayers(layers, media, 2, false)
		}
	}
	return layers, selectedOnly, nil
}

// 只遍历交付媒体的容器，不进入参考素材、输入参数或其他任务。素材 id 不代表任务 id。
func appendVideoMediaLayers(layers []videoReceiptLayer, parent map[string]any, depth int, root bool) []videoReceiptLayer {
	if depth == 0 || parent == nil {
		return layers
	}
	add := func(key string, child map[string]any) {
		media := key != "job" && key != "metadata" && videoMediaFields(child) != nil
		layers = append(layers, videoReceiptLayer{fields: child, media: media})
		layers = appendVideoMediaLayers(layers, child, depth-1, false)
	}
	for _, key := range []string{"result", "results", "video", "videos", "video_urls", "content", "metadata",
		"file", "files", "job", "outputs", "generateVideoResponse", "generatedSamples", "generatedVideos",
		"generate_video_response", "generated_samples", "generated_videos", "data", "output"} {
		// 顶层 data 要按任务筛选，output 对象有单独的任务 ID 语义。
		if root && key == "data" {
			continue
		}
		switch value := parent[key].(type) {
		case map[string]any:
			if !root || key != "output" {
				add(key, value)
			}
		case []any:
			for _, item := range value {
				if child, ok := item.(map[string]any); ok {
					add(key, child)
				}
			}
		}
	}
	return layers
}

func readVideoReceipt(payload map[string]any, requestID string, format videoReceiptFormat, result *protocol.Result) (videoReceipt, error) {
	if format.gemini {
		name, err := firstJSONString(payload, "name")
		if err != nil || (name != "" && requestID != "" && name != requestID) {
			return videoReceipt{}, errVideoReceiptID
		}
		requestID = firstNonEmpty(requestID, name)
	}
	taskSucceeded := videoTaskSucceeded(payload, format)
	layers, selectedOnly, err := videoReceiptLayers(payload, requestID, format, taskSucceeded)
	if err != nil {
		return videoReceipt{}, err
	}
	selected := selectedVideoURL(result)
	if !format.plugin && result == nil {
		selected = legacyVideoURL(payload, format)
	}
	sources, discardMapped := videoUsageSources(payload, requestID, format, result, selectedOnly, selected)
	var mapped map[string]any
	if result != nil {
		mapped = result.Usage
	}
	if err := checkVideoTaskIDs(requestID, layers, append(sources, mapped)); err != nil {
		return videoReceipt{}, err
	}
	receipt := videoReceipt{final: true, url: selected, ark: format.ark, discardMapped: discardMapped}
	if discardMapped {
		mapped = nil
	}
	if format.gemini {
		if done, _ := payload["done"].(bool); !done {
			return videoReceipt{status: "running"}, nil
		}
		if payload["error"] != nil {
			return videoReceipt{status: "failed"}, nil
		}
		receipt.status = "succeeded"
	}
	if format.jimeng {
		if _, _, failed := providerBusinessFailure(payload); failed {
			return videoReceipt{status: "failed"}, nil
		}
	}
	for i, layer := range layers {
		for _, key := range []string{"status", "state", "task_status"} {
			value, exists := layer.fields[key]
			if !exists {
				continue
			}
			// 即梦顶层 status=10000 是接口成功码，data.status 才是任务状态。
			if format.jimeng && i == 0 && key == "status" && normalizedProviderErrorCode(value) == "10000" &&
				volcengineVisualSuccessEnvelope(normalizedProviderErrorCode(payload["code"]), payload) {
				continue
			}
			// 部分网关把 HTTP 状态码和任务状态一起返回。
			if !format.ark && successfulHTTPStatus(value) {
				continue
			}
			status, _ := value.(string)
			status = strings.ToLower(strings.TrimSpace(status))
			// 文件就绪和其他素材的状态不改变所选任务的状态。显式任务状态始终校验。
			if layer.media && key != "task_status" {
				if status == "ready" || (taskSucceeded && selected != "" && !hasVideoMediaURL(videoMediaFields(layer.fields), selected)) {
					continue
				}
			}
			if format.jimeng && status == "not_found" {
				status = "failed"
			}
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
	if len(sources) == 0 {
		receipt.usage = mapped
		return receipt, nil
	}

	var raw map[string]any
	for _, usage := range sources {
		raw = supplementVideoUsage(raw, usage, format.ark)
	}
	receipt.usage = raw
	if result != nil && (result.UsageMapped || mapped != nil) {
		// 交付流程补入输出秒数后，日志仍需使用原始回执中精确的 Token。
		receipt.usage = supplementVideoUsage(mappedVideoUsage(mapped, raw), raw, format.ark)
	}
	return receipt, nil
}

// 先按协议确定任务范围，再统一按插件的交付地址筛选素材。无地址的任务用量
// 仍可用于整单，带地址的明细只能用于同一个输出。
func videoUsageSources(payload map[string]any, requestID string, format videoReceiptFormat, result *protocol.Result, selectedOnly bool, selected string) ([]map[string]any, bool) {
	data, _ := payload["data"].(map[string]any)
	output, _ := payload["output"].(map[string]any)
	items, _ := payload["data"].([]any)
	type container struct {
		fields map[string]any
		media  map[string]any
	}
	var containers []container
	add := func(fields map[string]any) {
		if fields == nil {
			return
		}
		containers = append(containers, container{fields, videoMediaFields(fields)})
		if nested, ok := fields["result"].(map[string]any); ok && nested["usage"] != nil && hasVideoMediaURL(nested, "") {
			containers = append(containers, container{nested, nested})
		}
	}
	if !selectedOnly {
		if task, _ := payload["task"].(map[string]any); task != nil && !format.mediaList {
			metadata, _ := task["metadata"].(map[string]any)
			add(task)
			add(metadata)
		} else {
			add(payload)
			add(data)
			add(output)
			if format.gemini {
				response, _ := payload["response"].(map[string]any)
				add(response)
			}
		}
	}
	if !format.taskList && (format.mediaList || len(items) == 1) {
		media, _ := data["data"].(map[string]any)
		if len(items) == 1 {
			media, _ = items[0].(map[string]any)
		}
		id, _ := firstJSONString(media, "task_id", "taskId")
		if videoMediaFields(media) != nil && (!selectedOnly || (requestID != "" && id == requestID)) {
			add(media)
		}
	}

	var sources []map[string]any
	var candidates []container
	for _, source := range containers {
		if source.media != nil {
			candidates = append(candidates, source)
		} else if usage, ok := source.fields["usage"].(map[string]any); ok {
			sources = append(sources, usage)
		}
	}
	for _, source := range candidates {
		usage, ok := source.fields["usage"].(map[string]any)
		if !ok {
			continue
		}
		// 插件未选中地址时可能还要请求独立下载接口，唯一的预览也不能作成片。
		// 插件已经选中唯一成片时，其他附加记录的数量不能抹掉该成片的实际用量。
		uniqueLegacy := format.mediaList && !format.plugin && result == nil && selected == "" && len(candidates) == 1 && len(items) <= 1
		if uniqueLegacy || (selected != "" && hasVideoMediaURL(source.media, selected)) {
			sources = append(sources, usage)
		}
	}
	return sources, result != nil && videoUsageIsOtherMedia(payload, result.UsageSource, selected)
}

// 映射可能选中列表中任一条记录，独立于上述原始用量的候选范围。
// 沿实际来源查找所属素材，不让预览的映射副本绕过地址核对。独立账单仍有效。
func videoUsageIsOtherMedia(payload map[string]any, source, selected string) bool {
	if !strings.HasSuffix(source, ".usage") {
		return false
	}
	parts := strings.Split(source, ".")
	if parts[0] != "response" {
		return false
	}
	var node any = payload
	var media map[string]any
	for _, part := range parts[1:] {
		switch fields := node.(type) {
		case map[string]any:
			if candidate := videoMediaFields(fields); candidate != nil {
				media = candidate
			}
			node = fields[part]
		case []any:
			index, err := strconv.Atoi(part)
			if err != nil || index < 0 || index >= len(fields) {
				return true
			}
			node = fields[index]
		default:
			return true
		}
	}
	return media != nil && (selected == "" || !hasVideoMediaURL(media, selected))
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

func checkVideoTaskIDs(expected string, layers []videoReceiptLayer, usages []map[string]any) error {
	check := func(object map[string]any, idIsTask bool) error {
		keys := []string{"task_id", "taskId"}
		if idIsTask {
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
		return nil
	}
	for _, layer := range layers {
		if err := check(layer.fields, layer.idIsTask); err != nil {
			return err
		}
	}
	for _, usage := range usages {
		if err := check(usage, false); err != nil {
			return err
		}
	}
	return nil
}

// 同一任务的完整视频分项优先于合计或文本用量。整组选择，不跨层拼凑输入和输出，
// 不覆盖已有的显式零值或格式错误的分项。输出时长独立选择。
func supplementVideoUsage(primary, secondary map[string]any, ark bool) map[string]any {
	if len(primary) == 0 {
		return secondary
	}
	if len(secondary) == 0 {
		return primary
	}
	source := primary
	_, _, kind := videoTokenUsage(primary, ark)
	input, output, nested := videoTokenUsage(secondary, ark)
	if model.VideoTokenPriority(nested) > model.VideoTokenPriority(kind) && canSupplementVideoTokens(primary, nested, input, output, ark) {
		source = secondary
	}
	duration := generatedVideoOutputSeconds(primary)
	if duration == 0 {
		duration = generatedVideoOutputSeconds(secondary)
	}
	if duration > 0 {
		source = maps.Clone(source)
		source["output_video_duration"] = duration
	}
	return source
}

func canSupplementVideoTokens(usage map[string]any, nested string, input, output int64, ark bool) bool {
	// 缺一项时只允许整组明细替代，不能将另一层的总量或单项当成缺失的部分。
	for _, key := range []string{"input_video_tokens", "output_video_tokens", "total_tokens", "completion_tokens", "output_tokens"} {
		value, present := usage[key]
		if !present || (ark && key == "output_tokens") {
			continue
		}
		n, valid := videoTokenCount(value)
		if !valid {
			return false
		}
		if (key == "input_video_tokens" || key == "output_video_tokens") && nested != model.VideoTokensDetail {
			return false
		}
		if n == 0 && ((key == "input_video_tokens" && input != 0) || (key == "output_video_tokens" && output != 0)) {
			return false
		}
	}
	return true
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

func normalizeVideoResult(body []byte, id string, meta protocol.Metadata, state *protocol.CreateResult) (*videoReceipt, error) {
	format := videoFormatFor(meta.ID, meta.Poll)
	payload, ok := decodeProviderResponsePayload(body)
	if !ok {
		return nil, nil
	}
	receipt, err := readVideoReceipt(payload, id, format, state.Result)
	if err != nil {
		return nil, err
	}
	// 网关把 HTTP 状态放在任务状态之前时，插件可能仅凭 URL 推断已完成。
	// 沿用内层明确的任务状态，让处理中任务继续轮询，且不携带临时地址或用量。
	if !receipt.final && (successfulHTTPStatus(payload["status"]) || successfulHTTPStatus(payload["state"])) &&
		(state.Status == protocol.StatusSucceeded || state.Status == protocol.StatusPending) {
		switch status := protocol.NormalizeStatus(receipt.status); status {
		case protocol.StatusPending, protocol.StatusProcessing, protocol.StatusFailed, protocol.StatusCancelled:
			state.Status, state.Result = status, nil
			return nil, nil
		}
	}
	if state.Status != protocol.StatusSucceeded {
		return nil, nil
	}
	if !receipt.final {
		return nil, errors.New("上游视频回执尚未确认任务成功")
	}
	receipt.status = firstNonEmpty(receipt.status, string(state.Status))
	if receipt.discardMapped {
		state.Result.Usage = nil
	}
	// 只补入已验证的输出秒数，不能把未映射的上游响应直接暴露到任务结果。
	if seconds := generatedVideoOutputSeconds(receipt.usage); seconds > 0 {
		if state.Result == nil {
			state.Result = &protocol.Result{}
		}
		setVideoOutputSeconds(state.Result, seconds)
	}
	return &receipt, nil
}

func setVideoOutputSeconds(result *protocol.Result, seconds float64) {
	if result.Usage == nil {
		result.Usage = make(map[string]any)
	}
	result.Usage["output_video_duration"] = seconds
}

// 只在结果接口已确认任务成功且媒体清单有效后补齐生成用量。下载日志仍用于排障，
// 不参与结算，也不增加轮询次数。恢复时可能只剩更正任务 ID 后单独保存的轮询记录。
func recordVideoManifestUsage(ctx context.Context, taskID string, receipt *videoReceipt) error {
	analytics, _ := ctx.Value(providerAnalyticsKey{}).(providerAnalyticsContext)
	if analytics.Service == nil || analytics.UserID == "" || analytics.BillingOrderID == "" || analytics.TaskID == "" || taskID == "" {
		return nil
	}
	if receipt == nil || !receipt.final {
		return nil
	}
	input, output, kind := videoTokenUsage(receipt.usage, receipt.ark)
	if kind == "" {
		return nil
	}
	probe := model.ApiCallLog{TaskID: analytics.TaskID, UserID: analytics.UserID, ChannelID: analytics.ChannelID,
		BillingOrderID: analytics.BillingOrderID, ProviderRequestID: taskID, Capability: "video", RequestKind: "download"}
	_, err := analytics.Service.repo.UpdateAsyncMediaAPICallRoot(probe, func(root *model.ApiCallLog) bool {
		if protocol.NormalizeStatus(root.ProviderStatus) != protocol.StatusSucceeded {
			return false
		}
		if root.UsageAvailable && model.VideoTokenPriority(kind) <= model.VideoTokenPriority(root.VideoTokenKind) {
			return false
		}
		root.UsageAvailable, root.VideoTokenKind = true, kind
		root.InputTokens, root.OutputTokens = input, output
		return true
	})
	return err
}
