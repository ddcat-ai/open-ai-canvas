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
func (scope videoReceiptScope) videoTaskSucceeded(payload map[string]any, format videoReceiptFormat) bool {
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
	// 网关的数值状态会遮住插件按顺序读取的 data.status。只接受任务或交付结果的明确成功。
	if !format.ark && videoHTTPEnvelope(payload) {
		data, _ := payload["data"].(map[string]any)
		if confirmed(data) && (videoMediaFields(data) == nil || scope.delivers(data)) {
			return true
		}
	}
	return confirmed(payload) || confirmed(task) || (format.outputTask && confirmed(output)) ||
		(format.gemini && payload["done"] == true && payload["error"] == nil)
}

// 空过滤器只判断是否为素材。插件对列表和嵌套对象的地址优先级不同，核对用量时
// 以实际选中的地址为准，不能在宿主端按另一套优先级重新挑选。
func hasVideoMediaURL(fields map[string]any, accept func(string) bool) bool {
	matches := func(value any) bool {
		url, _ := value.(string)
		url = strings.TrimSpace(url)
		return url != "" && (accept == nil || accept(url))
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
	if hasVideoMediaURL(fields, nil) {
		return fields
	}
	nested, _ := fields["result"].(map[string]any)
	if hasVideoMediaURL(nested, nil) {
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

// 状态、任务归属和计费共用插件选中的成片。没有唯一交付地址时只接受整单用量。
type videoReceiptScope struct {
	selected      string
	multiple      map[string]bool
	taskSucceeded bool
	layers        []videoReceiptLayer
	sources       []map[string]any
	discardMapped bool
}

// 每条交付记录都要核对身份和状态，包括列表中的重复地址。只有单条交付可使用素材用量。
func (scope videoReceiptScope) delivers(fields map[string]any) bool {
	return hasVideoMediaURL(videoMediaFields(fields), func(url string) bool {
		return scope.selected == url || scope.multiple[url]
	})
}

func (scope videoReceiptScope) isPreview(fields map[string]any) bool {
	// 存在没有地址的交付项时，不能断定另一条记录只是预览。
	known := scope.selected != "" || (len(scope.multiple) > 0 && !scope.multiple[""])
	return scope.taskSucceeded && known && !scope.delivers(fields)
}

func (scope videoReceiptScope) singleDelivery(fields map[string]any) bool {
	return scope.selected != "" && scope.delivers(fields)
}

func resolveVideoReceiptScope(payload map[string]any, requestID string, format videoReceiptFormat, result *protocol.Result) (videoReceiptScope, error) {
	scope := videoReceiptScope{selected: selectedVideoURL(result)}
	if !format.plugin && result == nil {
		scope.selected = legacyVideoURL(payload, format)
	}
	if result != nil && len(result.Videos) > 1 {
		scope.multiple = make(map[string]bool, len(result.Videos))
		for _, video := range result.Videos {
			scope.multiple[strings.TrimSpace(video.URL)] = true
		}
	}
	scope.taskSucceeded = scope.videoTaskSucceeded(payload, format) || (result != nil && result.VideoTaskSucceeded)
	task, _ := payload["task"].(map[string]any)
	data, _ := payload["data"].(map[string]any)
	items, _ := payload["data"].([]any)
	// NewAPI 先选 data.task_id 或外层 task_id，再回退到 data.id、id。
	// 已有显式任务标识时，媒体对象上的 id 和网关 id 都不再是任务标识。
	dataID, _ := firstJSONString(data, "task_id", "taskId")
	outerID, _ := firstJSONString(payload, "task_id", "taskId")
	wrapper := format.mediaList && (dataID != "" || outerID != "")
	// 素材状态与 ID 的含义分开判断。用 id 回退识别任务时仍须校验 id。
	dataIDIsTask := !format.outputTask && (!format.mediaList || (dataID == "" && !(wrapper && hasVideoMediaURL(data, nil))))
	output, _ := payload["output"].(map[string]any)
	// data 对象和列表项共享素材语义，批量任务项的状态始终按任务校验。
	isDataMedia := func(fields map[string]any) bool {
		return !format.taskList && (scope.taskSucceeded || format.mediaList) && videoMediaFields(fields) != nil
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
	response, _ := payload["response"].(map[string]any)
	if format.gemini {
		layers = append(layers, videoReceiptLayer{fields: response})
		layers = appendVideoMediaLayers(layers, response, 3, false)
	}

	// 协议决定任务身份。仅附带同一任务 ID 的 task 不应遮住原有账单，反之亦然。
	id, err := firstJSONString(payload, "task_id", "taskId", "id")
	taskFields := []map[string]any{payload, data, output}
	taskID, _ := firstJSONString(task, "task_id", "taskId", "id")
	batch := format.taskList && items != nil
	taskPrimary := false
	switch {
	case format.outputTask:
		id, err = firstJSONString(output, "task_id", "taskId")
		id = firstNonEmpty(id, outerID)
	case format.gemini:
		id, err = firstJSONString(payload, "name")
		taskFields = append(taskFields, response)
	case batch:
		// 批量任务只认插件按任务 ID 映射的那一项。
		taskFields = nil
	case !format.mediaList && id == "" && taskID != "":
		id = taskID
		taskPrimary = true
	}

	useTask := !batch && len(task) != 0
	var mediaFields []map[string]any
	if format.mediaList {
		if nested, ok := data["data"].(map[string]any); ok && videoMediaFields(nested) != nil {
			mediaFields = append(mediaFields, nested)
		}
	}
	if len(items) > 0 {
		if err != nil {
			return videoReceiptScope{}, errVideoReceiptID
		}
		identified := id != "" && id == requestID
		for _, item := range items {
			media, ok := item.(map[string]any)
			if !ok || (format.taskList && (requestID == "" || media["id"] != requestID)) {
				continue
			}
			itemID, _ := firstJSONString(media, "task_id", "taskId")
			// 只有存在真实任务或媒体记录时才需要排除无归属的网关合计。纯标签不改变单任务语义。
			hasMedia := videoMediaFields(media) != nil
			if !identified && (itemID != "" || media["id"] != nil || media["usage"] != nil || hasMedia) {
				taskFields = nil
				useTask = useTask && taskID != "" && taskID == requestID
			}
			isMedia := isDataMedia(media)
			asset := format.mediaList && (id != "" || itemID != "") && isMedia
			idIsTask := format.taskList || (!asset && !format.outputTask && (media["status"] != nil || media["usage"] != nil))
			layers = append(layers, videoReceiptLayer{fields: media, idIsTask: idIsTask, media: isMedia})
			layers = appendVideoMediaLayers(layers, media, 2, false)
			if format.taskList || !hasMedia {
				continue
			}
			if !identified && (requestID == "" || itemID != requestID) {
				continue
			}
			mediaFields = append(mediaFields, media)
		}
	}
	// 旧接口没有插件提供的选中结果，不能把多个文件的局部用量视作整单。
	if format.plugin || len(mediaFields) <= 1 {
		taskFields = append(taskFields, mediaFields...)
	}
	scope.layers = layers
	scope.sources = scope.usageSources(taskFields, videoUsageOptions{
		allowUniqueLegacy: format.mediaList && !format.plugin && result == nil,
		requireTaskID:     taskPrimary,
	})
	if useTask {
		scope.includeTaskUsage(task, taskPrimary)
	}
	var mapped map[string]any
	if result != nil {
		mapped = result.Usage
		scope.discardMapped = scope.usageIsOtherMedia(payload, result.UsageSource)
	}
	if err := scope.checkTaskIDs(requestID, mapped); err != nil {
		return videoReceiptScope{}, err
	}
	return scope, nil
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
	scope, err := resolveVideoReceiptScope(payload, requestID, format, result)
	if err != nil {
		return videoReceipt{}, err
	}
	receipt := videoReceipt{final: true, url: scope.selected, ark: format.ark, discardMapped: scope.discardMapped}
	var mapped map[string]any
	if result != nil && !scope.discardMapped {
		mapped = result.Usage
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
	for i, layer := range scope.layers {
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
				if status == "ready" || scope.isPreview(layer.fields) {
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
	if receipt.status == "" && scope.taskSucceeded {
		receipt.status = string(protocol.StatusSucceeded)
	}
	if len(scope.sources) == 0 {
		receipt.usage = mapped
		return receipt, nil
	}

	var raw map[string]any
	for _, usage := range scope.sources {
		raw = supplementVideoUsage(raw, usage, format.ark)
	}
	receipt.usage = raw
	if result != nil && (result.UsageMapped || mapped != nil) {
		// 交付流程补入输出秒数后，日志仍需使用原始回执中精确的 Token。
		receipt.usage = supplementVideoUsage(mappedVideoUsage(mapped, raw), raw, format.ark)
	}
	return receipt, nil
}

// task 是唯一任务身份来源时优先使用其明细，否则只补充协议选中的账单。
// 两组用量都要核对任务 ID，预览的 metadata 不能作为整单用量。
func (scope *videoReceiptScope) includeTaskUsage(task map[string]any, primary bool) {
	fields := []map[string]any{task}
	if videoMediaFields(task) == nil || scope.singleDelivery(task) {
		metadata, _ := task["metadata"].(map[string]any)
		fields = append(fields, metadata)
	}
	nested := scope.usageSources(fields, videoUsageOptions{})
	if primary {
		scope.sources = append(nested, scope.sources...)
	} else {
		scope.sources = append(scope.sources, nested...)
	}
}

type videoUsageOptions struct {
	allowUniqueLegacy bool
	requireTaskID     bool
}

// 无地址的任务用量可用于整单，带地址的明细只能用于同一个输出。
// 保留所有选中来源以核对任务 ID，即使另一层已提供完整的明细。
func (scope videoReceiptScope) usageSources(fields []map[string]any, options videoUsageOptions) []map[string]any {
	var sources []map[string]any
	var candidates []map[string]any
	for _, parent := range fields {
		if parent == nil {
			continue
		}
		if videoMediaFields(parent) != nil {
			candidates = append(candidates, parent)
		} else if usage, ok := parent["usage"].(map[string]any); ok {
			// 只有 task 内标识了本次任务时，外层无归属的网关合计不能补入其账单。
			id, err := firstJSONString(usage, "task_id", "taskId")
			if !options.requireTaskID || id != "" || err != nil {
				sources = append(sources, usage)
			}
		}
		if nested, ok := parent["result"].(map[string]any); ok && nested["usage"] != nil && hasVideoMediaURL(nested, nil) {
			candidates = append(candidates, nested)
		}
		// 文件清单只能补充已选中地址的用量，不能用一条预览猜测整单。
		if scope.selected != "" {
			if file, ok := parent["file"].(map[string]any); ok {
				candidates = append(candidates, file)
			}
			files, _ := parent["files"].([]any)
			for _, item := range files {
				if file, ok := item.(map[string]any); ok {
					candidates = append(candidates, file)
				}
			}
		}
	}
	for _, source := range candidates {
		usage, ok := source["usage"].(map[string]any)
		if !ok {
			continue
		}
		uniqueLegacy := options.allowUniqueLegacy && scope.selected == "" && len(candidates) == 1
		if uniqueLegacy || scope.singleDelivery(source) {
			sources = append(sources, usage)
		}
	}
	return sources
}

// 映射可能选中列表中任一条记录，独立于上述原始用量的候选范围。
// 沿实际来源查找所属素材，不让预览的映射副本绕过地址核对。独立账单仍有效。
func (scope videoReceiptScope) usageIsOtherMedia(payload map[string]any, source string) bool {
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
	return media != nil && !scope.singleDelivery(media)
}

func videoHTTPEnvelope(payload map[string]any) bool {
	return successfulHTTPStatus(payload["status"]) || successfulHTTPStatus(payload["state"])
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

func (scope videoReceiptScope) checkTaskIDs(expected string, mapped map[string]any) error {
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
	for _, layer := range scope.layers {
		if err := check(layer.fields, layer.idIsTask); err != nil {
			return err
		}
		// 缺少任务标识的列表项可能不能作为账单，但成片自身显式的错单用量仍须拒绝。
		if scope.delivers(layer.fields) {
			if usage, ok := layer.fields["usage"].(map[string]any); ok {
				if err := check(usage, false); err != nil {
					return err
				}
			}
		}
	}
	for _, usage := range scope.sources {
		if err := check(usage, false); err != nil {
			return err
		}
	}
	return check(mapped, false)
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
	if !receipt.final && videoHTTPEnvelope(payload) &&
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
