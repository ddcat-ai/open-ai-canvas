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
	taskActive    bool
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
	fields    map[string]any
	idIsTask  bool
	media     bool
	match     videoMatch
	taskUsage bool
	unbound   bool
	mapping   videoUsagePath
}

// 只追踪插件实际选中的 usage。每次进入容器消费一个路径段，原始和映射用量共用同一个归属判断。
// 独立的 billing 等自定义字段仍由协议解释，不按通用素材账单解析。
type videoUsagePath string

func (path videoUsagePath) child(key string) videoUsagePath {
	if head, rest, ok := strings.Cut(string(path), "."); ok && head == key {
		return videoUsagePath(rest)
	}
	return ""
}

func (path videoUsagePath) item(i int) videoUsagePath {
	if path == "" {
		return ""
	}
	return path.child(strconv.Itoa(i))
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
		if confirmed(data) && scope.delivery.match(data) != otherVideo {
			return true
		}
		// 列表中的标签、预览或另一条任务均不能证明交付成功。
		if !format.taskList {
			items, _ := payload["data"].([]any)
			for _, item := range items {
				fields, _ := item.(map[string]any)
				if confirmed(fields) && scope.delivery.match(fields) == deliveredVideo {
					return true
				}
			}
		}
	}
	return confirmed(payload) || confirmed(task) || (format.outputTask && confirmed(output)) ||
		(format.gemini && payload["done"] == true && payload["error"] == nil)
}

// 状态、任务归属和计费共用插件选中的交付清单。
type videoReceiptScope struct {
	delivery      videoDelivery
	taskSucceeded bool
	layers        []videoReceiptLayer
	sources       []map[string]any
	discardMapped bool
}

func (scope videoReceiptScope) isPreview(layer videoReceiptLayer) bool {
	return scope.taskSucceeded && scope.delivery.known && layer.match == otherVideo
}

func resolveVideoReceiptScope(payload map[string]any, requestID string, format videoReceiptFormat, result *protocol.Result) (videoReceiptScope, error) {
	scope := videoReceiptScope{delivery: videoDeliveryFor(result)}
	var mapping videoUsagePath
	if result != nil && strings.HasSuffix(result.UsageSource, ".usage") {
		mapping = videoUsagePath(result.UsageSource).child("response")
		// 有明确来源时，只有同一条原始用量获准使用，映射副本才参与计费。
		scope.discardMapped = mapping != ""
	}
	legacy := !format.plugin && result == nil
	if legacy {
		address := videoAddressOf(legacyVideoURL(payload, format), false)
		scope.delivery = videoDelivery{single: address, known: address.value != ""}
	}
	scope.taskSucceeded = scope.videoTaskSucceeded(payload, format) || (result != nil && result.VideoTaskSucceeded)
	task, _ := payload["task"].(map[string]any)
	data, _ := payload["data"].(map[string]any)
	output, _ := payload["output"].(map[string]any)
	items, _ := payload["data"].([]any)
	// NewAPI 先选 data.task_id 或外层 task_id，再回退到 data.id、id。
	// 已有显式任务标识时，媒体对象上的 id 和网关 id 都不再是任务标识。
	dataID, _ := firstJSONString(data, "task_id", "taskId")
	outerID, _ := firstJSONString(payload, "task_id", "taskId")
	wrapper := format.mediaList && (dataID != "" || outerID != "")
	dataMatch := scope.delivery.match(data)
	dataAsset := wrapper && dataMatch != noVideoAddress
	dataIDIsTask := !format.outputTask && !dataAsset && (!format.mediaList || dataID == "")
	isDataMedia := func(match videoMatch) bool {
		return !format.taskList && (scope.taskSucceeded || (format.mediaList && !videoHTTPEnvelope(payload))) && match != noVideoAddress
	}

	id, err := firstJSONString(payload, "task_id", "taskId", "id")
	taskID, _ := firstJSONString(task, "task_id", "taskId", "id")
	batch := format.taskList && items != nil
	taskPrimary := false
	switch {
	case format.outputTask:
		id, err = firstJSONString(output, "task_id", "taskId")
		id = firstNonEmpty(id, outerID)
	case format.gemini:
		id, err = firstJSONString(payload, "name")
	case !batch && !format.mediaList && id == "" && taskID != "":
		id = taskID
		taskPrimary = true
	}
	if len(items) > 0 && err != nil {
		return videoReceiptScope{}, errVideoReceiptID
	}

	// 任务、素材和账单只展开一次。对所有交付项核对身份，即使它们不能单独作为账单。
	envelope := !batch
	useTask := !batch && len(task) != 0
	identified := id != "" && id == requestID
	outputMatch := scope.delivery.match(output)
	rootMatch := scope.delivery.match(payload)
	if format.gemini && rootMatch == otherVideo && scope.delivery.directMatch(payload) == noVideoAddress && scope.delivery.hasOutput(payload["response"], 3) {
		rootMatch = noVideoAddress
	}
	scope.addLayer(videoReceiptLayer{
		fields: payload, mapping: mapping,
		idIsTask: !format.gemini && !wrapper && !format.outputTask, match: rootMatch, taskUsage: true,
	}, 3, true)
	scope.addLayer(videoReceiptLayer{
		fields: data, mapping: mapping.child("data"),
		idIsTask: dataIDIsTask, media: isDataMedia(dataMatch), match: dataMatch, taskUsage: true,
	}, 2, false)
	scope.addLayer(videoReceiptLayer{
		fields: output, mapping: mapping.child("output"),
		idIsTask: format.ark, media: !format.outputTask && outputMatch != noVideoAddress, match: outputMatch, taskUsage: true,
	}, 2, false)
	if format.gemini || mapping.child("response") != "" {
		response, _ := payload["response"].(map[string]any)
		scope.addLayer(videoReceiptLayer{
			fields: response, mapping: mapping.child("response"),
			match: scope.delivery.match(response), taskUsage: true,
		}, 3, false)
	}
	envelopeEnd := len(scope.layers)
	boundMedia := 0
	for i, item := range items {
		itemMapping := mapping.child("data").item(i)
		media, ok := item.(map[string]any)
		if !ok || (batch && (requestID == "" || media["id"] != requestID)) {
			continue
		}
		itemID, _ := firstJSONString(media, "task_id", "taskId")
		match := scope.delivery.match(media)
		// 纯标签不改变单任务语义。批量查询只使用插件按任务 ID 选中的项。
		if !identified && (itemID != "" || media["id"] != nil || media["usage"] != nil || match != noVideoAddress) {
			envelope = false
			useTask = useTask && taskID != "" && taskID == requestID
		}
		isMedia := isDataMedia(match)
		asset := format.mediaList && (id != "" || itemID != "") && match != noVideoAddress
		idIsTask := batch || (!asset && !format.outputTask && (media["status"] != nil || media["usage"] != nil))
		bound := batch || identified || (requestID != "" && itemID == requestID)
		if bound && match != noVideoAddress {
			boundMedia++
		}
		scope.addLayer(videoReceiptLayer{
			fields: media, mapping: itemMapping,
			idIsTask: idIsTask, media: isMedia, match: match, taskUsage: batch, unbound: !bound,
		}, 2, false)
	}
	taskStart := len(scope.layers)
	scope.addLayer(videoReceiptLayer{
		fields: task, mapping: mapping.child("task"),
		idIsTask: true, match: scope.delivery.match(task), taskUsage: true,
	}, 2, false)
	// task 是唯一身份来源时优先使用其明细；其余情况优先使用协议本身的任务账单。
	first := 0
	if !envelope {
		first = envelopeEnd
	}
	if useTask && taskPrimary {
		scope.includeUsage(scope.layers[taskStart:], false, false)
	}
	// 未使用插件的接口没有列表选择契约，多个候选文件不能代表整单。
	last := taskStart
	if !format.plugin && boundMedia > 1 {
		last = envelopeEnd
	}
	scope.includeUsage(scope.layers[first:last], taskPrimary, format.mediaList && legacy)
	if useTask && !taskPrimary {
		scope.includeUsage(scope.layers[taskStart:], false, false)
	}
	var mapped map[string]any
	if result != nil && !scope.discardMapped {
		mapped = result.Usage
	}
	if err := scope.checkTaskIDs(requestID, mapped); err != nil {
		return videoReceiptScope{}, err
	}
	return scope, nil
}

// 插件可以在自定义字段里指定 usage。仅跟随明确引用的路径，不处理任意同级对象。
func (layer videoReceiptLayer) mappedChild(d videoDelivery, keys []string, root bool) (videoReceiptLayer, bool) {
	key, rest, nested := strings.Cut(string(layer.mapping), ".")
	if !nested || slices.Contains(keys, key) || (root && (key == "task" || key == "response")) {
		return videoReceiptLayer{}, false
	}
	value := layer.fields[key]
	items, list := value.([]any)
	if list {
		index, tail, ok := strings.Cut(rest, ".")
		i, err := strconv.Atoi(index)
		if !ok || err != nil || i < 0 || i >= len(items) {
			return videoReceiptLayer{}, false
		}
		value, rest = items[i], tail
	}
	fields, ok := value.(map[string]any)
	if !ok {
		return videoReceiptLayer{}, false
	}
	match := d.match(fields)
	if !list && match == noVideoAddress {
		match = layer.match
	}
	return videoReceiptLayer{
		fields: fields, mapping: videoUsagePath(rest), match: match, media: match != noVideoAddress,
		unbound: layer.unbound, taskUsage: !list && layer.taskUsage,
	}, true
}

// 只遍历交付容器，不进入参考素材、请求参数或其他任务。仅 metadata 可沿用所属素材的地址。
func (scope *videoReceiptScope) addLayer(layer videoReceiptLayer, depth int, root bool) {
	if layer.fields == nil {
		return
	}
	scope.layers = append(scope.layers, layer)
	keys := videoReceiptChildren
	if depth == 0 {
		keys = nil
	}
	if child, ok := layer.mappedChild(scope.delivery, keys, root); ok {
		scope.addLayer(child, 0, false)
	}
	add := func(key string, child map[string]any, mapping videoUsagePath) {
		match := scope.delivery.match(child)
		media := key == "file" || key == "files" || (key != "job" && match != noVideoAddress)
		if key == "metadata" && match == noVideoAddress {
			match = layer.match
			media = layer.media || match != noVideoAddress
		}
		scope.addLayer(videoReceiptLayer{fields: child, mapping: mapping, media: media, match: match,
			unbound: layer.unbound, taskUsage: layer.taskUsage && key == "metadata",
		}, depth-1, false)
	}
	for _, key := range keys {
		// 顶层 data 要按任务筛选，output 对象有单独的任务 ID 语义。
		if root && key == "data" {
			continue
		}
		switch value := layer.fields[key].(type) {
		case map[string]any:
			if !root || key != "output" {
				add(key, value, layer.mapping.child(key))
			}
		case []any:
			for i, item := range value {
				if child, ok := item.(map[string]any); ok {
					add(key, child, layer.mapping.child(key).item(i))
				}
			}
		}
	}
}

// 先核对各层显式任务状态，再核对成片。临时文件的完成或失败均不能结束轮询。
func (receipt *videoReceipt) readStatus(scope videoReceiptScope, format videoReceiptFormat, payload map[string]any) error {
	apply := func(status string) error {
		normalized := protocol.NormalizeStatus(status)
		if status == "" || (receipt.status != "" && protocol.NormalizeStatus(receipt.status) != normalized) {
			return errors.New("上游视频回执的任务状态不一致")
		}
		receipt.status = status
		receipt.final = normalized == protocol.StatusSucceeded
		return nil
	}
	var mediaStatuses []string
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
			if format.jimeng && status == "not_found" {
				status = "failed"
			}
			if layer.media && key != "task_status" {
				if status != "ready" && !scope.isPreview(layer) {
					mediaStatuses = append(mediaStatuses, status)
				}
				continue
			}
			if err := apply(status); err != nil {
				return err
			}
		}
	}
	switch protocol.NormalizeStatus(receipt.status) {
	case protocol.StatusPending, protocol.StatusProcessing:
		receipt.taskActive = true
		return nil
	}
	for _, status := range mediaStatuses {
		if err := apply(status); err != nil {
			return err
		}
	}
	return nil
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
	receipt := videoReceipt{final: true, url: scope.delivery.url(), ark: format.ark, discardMapped: scope.discardMapped}
	var mapped map[string]any
	if result != nil && !scope.discardMapped {
		mapped = result.Usage
	}
	if format.gemini {
		if done, _ := payload["done"].(bool); !done {
			return videoReceipt{status: "running", taskActive: true}, nil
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
	if err := receipt.readStatus(scope, format, payload); err != nil {
		return videoReceipt{}, err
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

// 先收整单用量，再补实际交付的单条素材。多条输出只用整单账单。
// 仅旧接口允许在没有插件选择时，从唯一的候选素材中补入用量。
func (scope *videoReceiptScope) includeUsage(layers []videoReceiptLayer, requireTaskID, allowUniqueLegacy bool) {
	var assets []map[string]any
	var candidate map[string]any
	candidates := 0
	for _, layer := range layers {
		if layer.unbound {
			continue
		}
		usage, ok := layer.fields["usage"].(map[string]any)
		if allowUniqueLegacy && layer.match != noVideoAddress && (layer.taskUsage || ok) {
			candidate = usage
			candidates++
		}
		if !ok {
			continue
		}
		switch {
		case layer.match == deliveredVideo && scope.delivery.single.value != "":
			assets = append(assets, usage)
		case layer.match == noVideoAddress && layer.taskUsage:
			if requireTaskID {
				// task 是唯一任务标识时，外层无归属的网关合计不能补入其账单。
				if id, err := firstJSONString(usage, "task_id", "taskId"); id == "" && err == nil {
					continue
				}
			}
			scope.sources = append(scope.sources, usage)
		default:
			continue
		}
		if layer.mapping == "usage" {
			scope.discardMapped = false
		}
	}
	if !scope.delivery.known && candidates == 1 && candidate != nil {
		scope.sources = append(scope.sources, candidate)
	}
	scope.sources = append(scope.sources, assets...)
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
		if layer.match == deliveredVideo {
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
	// 插件可能因临时地址或 HTTP 成功码推断已完成。以明确的任务状态为准，
	// 处理中不保留临时地址或中途用量，也不覆盖插件已识别的失败或取消。
	if !receipt.final && (receipt.taskActive || videoHTTPEnvelope(payload)) &&
		state.Status != protocol.StatusFailed && state.Status != protocol.StatusCancelled {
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
