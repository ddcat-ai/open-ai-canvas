package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// The Agent uses the same public catalog as the composer, never a second routing policy.
func (s *Service) cloudAgentModelList(userID string, intent *ModelRequestIntent) (any, error) {
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	catalog, err := s.ModelCatalog(access, intent)
	if err != nil {
		return nil, err
	}
	logicalModels, err := s.PublicLogicalModels(access, intent)
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	for _, m := range logicalModels {
		if m.Available && cloudAgentGenerationModeSupported(normalizeCapability(m.Capability)) {
			if !cloudAgentVideoCatalogMatches(intent, m.CapabilitySpec.Operations, "") {
				continue
			}
			items = append(items, map[string]any{"name": m.Name, "capability": m.Capability, "selection": map[string]any{"logicalModelId": m.ID}, "priceLabel": m.PriceLabel, "priceTiers": cloudAgentPriceTiersWithCredits(m.PriceTiers), "options": compactAgentModelValue(m.CapabilitySpec), "profiles": compactAgentModelValue(m.CapabilityProfiles), "defaults": m.DefaultOptions})
		}
	}
	for _, channel := range catalog.Channels {
		for _, m := range channel.Models {
			if m.Available && cloudAgentGenerationModeSupported(normalizeCapability(m.Capability)) {
				if intent != nil && intent.Capability == "video" {
					video, _ := m.CapabilityConfig["video"].(map[string]any)
					if !cloudAgentVideoCatalogMatches(intent, stringSlice(video["operations"]), stringValue(video["defaultOperation"])) {
						continue
					}
				}
				items = append(items, map[string]any{"name": m.DisplayName, "capability": m.Capability, "selection": map[string]any{"channelId": channel.ID, "channelModelKey": m.ModelKey}, "priceLabel": m.PriceLabel, "priceTiers": cloudAgentChannelPriceTiersWithCredits(m.PriceTiers), "options": compactAgentModelValue(m.CapabilityConfig), "defaults": m.DefaultOptions})
			}
		}
	}
	for _, item := range items {
		selection := item["selection"].(map[string]any)
		arguments := map[string]any{"mode": normalizeCapability(stringValue(item["capability"]))}
		for key, value := range selection {
			arguments[key] = value
		}
		item["generationArguments"] = arguments
	}
	return map[string]any{
		"source": catalog.Source, "models": items, "intent": intent,
		"pricingUnit":        "credits",
		"pricingScale":       CreditScale,
		"pricingGuidance":    "所有价格字段 unitPriceMicrocredits 和 Token 单价均为微积分；1 积分 = 1,000,000 微积分。优先使用每个价格档的 priceCredits，不要自行猜测或移动小数点。报价、预算和用户回复统一使用 priceCredits / 积分。",
		"generationGuidance": "复制 generationArguments，补 prompt 和 referenceNodeIds 即可；续用草稿传 nodeId，新节点 ID/标题/连线交执行器。规格默认省略；用户本轮要求改变时传支持值与 configurationChange，其他已有配置继承。不要传 parameters、binding、count 或 image_to_image。",
	}, nil
}

func cloudAgentPriceTiersWithCredits(tiers []PublicLogicalModelPriceTier) []PublicLogicalModelPriceTier {
	result := make([]PublicLogicalModelPriceTier, len(tiers))
	copy(result, tiers)
	for i := range result {
		result[i].UnitPriceCredits = formatCreditAmount(result[i].UnitPriceMicrocredits)
		result[i].InputTokenPriceCredits = formatCreditAmount(result[i].InputTokenPriceMicrocredits)
		result[i].OutputTokenPriceCredits = formatCreditAmount(result[i].OutputTokenPriceMicrocredits)
		result[i].CachedTokenPriceCredits = formatCreditAmount(result[i].CachedTokenPriceMicrocredits)
		result[i].CacheWriteTokenPriceCredits = formatCreditAmount(result[i].CacheWriteTokenPriceMicrocredits)
	}
	return result
}

func cloudAgentChannelPriceTiersWithCredits(tiers []PublicChannelModelPriceTier) []PublicChannelModelPriceTier {
	result := make([]PublicChannelModelPriceTier, len(tiers))
	copy(result, tiers)
	for i := range result {
		result[i].UnitPriceCredits = formatCreditAmount(result[i].UnitPriceMicrocredits)
		result[i].InputTokenPriceCredits = formatCreditAmount(result[i].InputTokenPriceMicrocredits)
		result[i].OutputTokenPriceCredits = formatCreditAmount(result[i].OutputTokenPriceMicrocredits)
		result[i].CachedTokenPriceCredits = formatCreditAmount(result[i].CachedTokenPriceMicrocredits)
		result[i].CacheWriteTokenPriceCredits = formatCreditAmount(result[i].CacheWriteTokenPriceMicrocredits)
	}
	return result
}

// compactAgentModelValue 裁掉 model_list 中每个模型几十条冗余的 presets、未开启项和空值，
// 保留 Agent 选模与传参所需的真实能力取值，避免 70+ 模型时撑爆事件上限和上下文预算。
func compactAgentModelValue(raw any) any {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return raw
	}
	var decoded any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return raw
	}
	compacted, ok := compactAgentModelNode(decoded, "")
	if !ok {
		return map[string]any{}
	}
	return compacted
}

func compactAgentModelNode(value any, key string) (any, bool) {
	switch typed := value.(type) {
	case nil:
		return nil, false
	case string:
		if strings.TrimSpace(typed) == "" {
			return nil, false
		}
		return typed, true
	case []any:
		if len(typed) == 0 {
			return nil, false
		}
		if key == "presets" || key == "sizePresets" {
			return nil, false
		}
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			if next, ok := compactAgentModelNode(item, ""); ok {
				out = append(out, next)
			}
		}
		if len(out) == 0 {
			return nil, false
		}
		return out, true
	case map[string]any:
		if supported, exists := typed["supported"].(bool); exists && !supported {
			return nil, false
		}
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			if k == "presets" || k == "sizePresets" || k == "description" {
				continue
			}
			if next, ok := compactAgentModelNode(v, k); ok {
				out[k] = next
			}
		}
		if len(out) == 0 {
			return nil, false
		}
		return out, true
	default:
		return typed, true
	}
}

// Resolve actual canvas resources before filtering the shared catalog. Counts
// supplied by the model must not replace resource ownership/readiness checks.
func (s *Service) cloudAgentModelIntent(userID, canvasID, arguments string) (*ModelRequestIntent, error) {
	var a struct {
		Mode               string                        `json:"mode"`
		AudioMode          string                        `json:"audioMode"`
		AudioVoiceBindings []cloudAgentAudioVoiceBinding `json:"audioVoiceBindings"`
		ReferenceNodeIDs   []string                      `json:"referenceNodeIds"`
	}
	if err := decodeCloudAgentJSONObject(arguments, &a); err != nil {
		return nil, BadAuthRequest("模型查询参数无效")
	}
	if a.Mode == "" && len(a.ReferenceNodeIDs) == 0 {
		return nil, nil
	}
	if !cloudAgentGenerationModeSupported(a.Mode) || len(a.ReferenceNodeIDs) > 16 {
		return nil, BadAuthRequest("请指定支持的生成模式，参考节点最多16个")
	}
	canvas, err := s.repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return nil, err
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		return nil, err
	}
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return nil, err
	}
	refs := map[string]any{}
	seen := map[string]bool{}
	for _, id := range a.ReferenceNodeIDs {
		if id == "" || seen[id] || nodes[id] == nil {
			return nil, BadAuthRequest("参考节点不存在或重复")
		}
		seen[id] = true
		ref, field, err := cloudAgentMediaReference(s.repo, userID, nodes[id], a.Mode)
		if err != nil {
			return nil, err
		}
		list, _ := refs[field].([]any)
		refs[field] = append(list, ref)
	}
	if err := validateCloudAgentMediaReferences(a.Mode, refs, a.AudioMode, a.AudioVoiceBindings); err != nil {
		return nil, err
	}
	refs["mode"] = a.Mode
	operation := cloudAgentMediaOperation(a.Mode, refs)
	if a.Mode == "audio" && lenAnySlice(refs["referenceAudios"]) > 0 && a.AudioMode != "tts" {
		operation = "unified_edit"
	}
	if a.Mode == "video" {
		// 查询目录时尚未选择模型；先按真实输入筛选，再按各模型的操作合同匹配。
		operation = ""
	}
	intent := ModelRequestIntentFromTaskInput(refs, "canvas_"+a.Mode, operation)
	if a.Mode == "audio" {
		mode := a.AudioMode
		if mode == "" && lenAnySlice(refs["referenceAudios"]) > 0 {
			mode = "unified_edit"
		}
		if mode == "" {
			mode = "tts"
		}
		intent.Options["audioMode"] = mode
	}
	return &intent, nil
}

type cloudAgentMediaArgs struct {
	imageCount                 *int
	ConfigurationChange        *cloudAgentMediaConfigurationChange `json:"configurationChange,omitempty"`
	Prepared                   *cloudAgentPreparedMedia            `json:"-"`
	DraftRunID                 string                              `json:"-"`
	CharacterVersions          map[string]string                   `json:"-"`
	CharacterLabels            []string                            `json:"-"`
	Mode                       string                              `json:"mode"`
	AudioMode                  string                              `json:"audioMode"`
	AudioVoiceBindings         []cloudAgentAudioVoiceBinding       `json:"audioVoiceBindings"`
	Prompt                     string                              `json:"prompt"`
	LogicalModelID             string                              `json:"logicalModelId"`
	ChannelID                  string                              `json:"channelId"`
	ChannelModelKey            string                              `json:"channelModelKey"`
	Duration                   int                                 `json:"durationSeconds"`
	Size                       string                              `json:"size"`
	ImageResolution            string                              `json:"imageResolution"`
	ImageParameters            string                              `json:"imageParameters,omitempty"`
	Quality                    string                              `json:"quality"`
	VideoGenerateAudio         *bool                               `json:"videoGenerateAudio"`
	VideoWatermark             *bool                               `json:"videoWatermark"`
	VideoArkPrivateAssetUpload *bool                               `json:"videoArkPrivateAssetUpload"`
	VideoStartFrameNodeID      string                              `json:"videoStartFrameNodeId"`
	VideoEndFrameNodeID        string                              `json:"videoEndFrameNodeId"`
	SnapshotHash               string                              `json:"snapshotHash"`
	NodeID                     string                              `json:"nodeId"`
	Title                      string                              `json:"title"`
	SourceNodeID               string                              `json:"sourceNodeId"`
	ReferenceNodeIDs           []string                            `json:"referenceNodeIds"`
	ReferenceTransientIDs      []string                            `json:"referenceTransientIds"`
	VideoTarget                *cloudAgentDramaVideoTarget         `json:"videoTarget,omitempty"`
	dramaVideo                 *cloudAgentDramaVideoBasis
	dramaService               *Service
}

type cloudAgentAudioVoiceBinding struct {
	CharacterNodeID string `json:"characterNodeId"`
	AudioNodeID     string `json:"audioNodeId"`
}

type cloudAgentMediaPlan struct {
	Args                cloudAgentMediaArgs
	CallID              string
	TransientReferences map[string]cloudAgentTransientReference
	// Prepared is populated by the auto path after its dry admission. Approval
	// mode keeps the same admission in state.Approval.Prepared.
	Prepared *cloudAgentPreparedMedia `json:"-"`
}

type cloudAgentStoryboardOutput struct {
	scriptID string
	rowID    string
}

func cloudAgentBoundStoryboardOutputs(doc map[string]any, a cloudAgentMediaArgs) []cloudAgentStoryboardOutput {
	if a.Mode != "image" && a.Mode != "video" {
		return nil
	}
	var outputs []cloudAgentStoryboardOutput
	for _, node := range creationMaps(doc["nodes"]) {
		if node["type"] != "script" {
			continue
		}
		metadata, _ := node["metadata"].(map[string]any)
		storyboard, _ := metadata["storyboard"].(map[string]any)
		for _, row := range creationMaps(storyboard["rows"]) {
			if rowID := stringValue(row["id"]); rowID != "" && row[a.Mode+"NodeId"] == a.NodeID {
				outputs = append(outputs, cloudAgentStoryboardOutput{stringValue(node["id"]), rowID})
			}
		}
	}
	return outputs
}

func cloudAgentMediaConnections(doc map[string]any, a cloudAgentMediaArgs) []map[string]any {
	type inputEdge struct {
		edge     map[string]any
		position int
	}
	edges := creationMaps(doc["connections"])
	incoming := map[string]inputEdge{}
	outputs := map[cloudAgentStoryboardOutput]bool{}
	linked := map[string]bool{}
	result := make([]map[string]any, 0, len(edges))
	for position, edge := range edges {
		if stringValue(edge["toNodeId"]) != a.NodeID {
			result = append(result, edge)
			continue
		}
		from := stringValue(edge["fromNodeId"])
		handle := stringValue(edge["fromHandleId"])
		rowID, rowHandle := strings.CutPrefix(handle, "row:")
		switch {
		case rowHandle || edge["relation"] == "storyboard-output":
			if rowHandle && rowID != "" {
				edge = maps.Clone(edge)
				edge["relation"], edge["storyboardRowId"] = "storyboard-output", rowID
			} else {
				rowID = stringValue(edge["storyboardRowId"])
			}
			outputs[cloudAgentStoryboardOutput{from, rowID}] = true
		case handle == "storyboard:context" || edge["relation"] == "batch-output":
		default:
			incoming[from] = inputEdge{edge, position}
			continue
		}
		linked[from] = true
		result = append(result, edge)
	}
	for _, output := range cloudAgentBoundStoryboardOutputs(doc, a) {
		if !outputs[output] {
			result = append(result, map[string]any{"fromNodeId": output.scriptID, "toNodeId": a.NodeID, "fromHandleId": "row:" + output.rowID, "relation": "storyboard-output", "storyboardRowId": output.rowID})
			outputs[output], linked[output.scriptID] = true, true
		}
	}
	var rowID string
	if len(outputs) == 1 {
		for key := range outputs {
			rowID = key.rowID
		}
	}
	lastPosition := -1
	for index, from := range append(slices.Clone(a.ReferenceNodeIDs), a.SourceNodeID) {
		if from == "" || linked[from] {
			continue
		}
		linked[from] = true
		input := incoming[from]
		edge := maps.Clone(input.edge)
		isReference := index < len(a.ReferenceNodeIDs)
		if edge == nil || (!isReference && edge["relation"] == "storyboard-asset-reference") {
			edge = map[string]any{"fromNodeId": from, "toNodeId": a.NodeID}
		}
		if isReference && rowID != "" && edge["relation"] == nil {
			edge["relation"], edge["storyboardRowId"] = "storyboard-asset-reference", rowID
		}
		if edge["id"] == nil {
			lastPosition = len(edges)
		} else if input.position < lastPosition {
			edge["id"] = "agent-" + newID()
			lastPosition = len(edges)
		} else {
			lastPosition = input.position
		}
		result = append(result, edge)
	}
	return result
}

type cloudAgentReferenceAdapter struct {
	PayloadField string
	MIMEMajor    string
}

// Provider payload fields are an adapter concern, not a canvas node-type
// allow-list. A new reference kind must register both a canvas capability and
// an upstream media adapter before it can cross this boundary.
var cloudAgentReferenceAdapters = map[string]cloudAgentReferenceAdapter{
	"image": {PayloadField: "referenceImages", MIMEMajor: "image"},
	"video": {PayloadField: "referenceVideos", MIMEMajor: "video"},
	"audio": {PayloadField: "referenceAudios", MIMEMajor: "audio"},
}

// This is the provider/task boundary, not a node allow-list. A canvas
// descriptor alone cannot activate a billing or provider operation: that
// operation must have an implemented adapter before it is exposed to Agent.
var cloudAgentGenerationAdapters = map[string]struct{}{
	"image": {}, "video": {}, "audio": {},
}

func (s *Service) cloudAgentMediaModelName(a cloudAgentMediaArgs) (string, error) {
	if !cloudAgentGenerationModeSupported(a.Mode) {
		return "", BadAuthRequest("生成模式当前不受 Agent 支持")
	}
	// 只把模型标识翻译成展示名，不做授权；授权在任务准入和账单预留中按用户分组完成。
	access, err := s.systemGroupAccess()
	if err != nil {
		return "", err
	}
	catalog, err := s.ModelCatalog(access, nil)
	if err != nil {
		return "", err
	}
	logicalModels, err := s.PublicLogicalModels(access, nil)
	if err != nil {
		return "", err
	}
	for _, m := range logicalModels {
		if a.LogicalModelID != "" && m.ID == a.LogicalModelID && m.Available && normalizeCapability(m.Capability) == normalizeCapability(a.Mode) {
			return m.Name, nil
		}
	}
	for _, channel := range catalog.Channels {
		if channel.ID != a.ChannelID {
			continue
		}
		for _, m := range channel.Models {
			if m.ModelKey == a.ChannelModelKey && m.Available && normalizeCapability(m.Capability) == normalizeCapability(a.Mode) {
				return m.DisplayName, nil
			}
		}
	}
	return "", BadAuthRequest("模型目录已变化，请重新读取目录并询问用户选择模型")
}

func cloudAgentReferenceDescriptor(node map[string]any) (cloudAgentNodeCapability, cloudAgentReferenceAdapter, error) {
	descriptor, known := cloudAgentNodeCapabilityForNode(node)
	if !known || !descriptor.Connection.CanReference || descriptor.InputKind == "" {
		return cloudAgentNodeCapability{}, cloudAgentReferenceAdapter{}, BadAuthRequest("该节点不能作为媒体参考资产")
	}
	adapter, supported := cloudAgentReferenceAdapters[descriptor.InputKind]
	if !supported {
		return cloudAgentNodeCapability{}, cloudAgentReferenceAdapter{}, BadAuthRequest("该节点的参考输入类型尚未接入媒体生成")
	}
	return descriptor, adapter, nil
}

func cloudAgentReference(repo *repository.Repository, userID string, node map[string]any) (map[string]any, string, error) {
	descriptor, adapter, err := cloudAgentReferenceDescriptor(node)
	if err != nil {
		return nil, "", err
	}
	meta, _ := node["metadata"].(map[string]any)
	key := stringValue(meta["storageKey"])
	if !strings.HasPrefix(key, "resource:") {
		return nil, "", BadAuthRequest("参考资产尚未保存到账号资源库，请先上传；不能用外部地址代替")
	}
	resource, err := repo.ResourceForUser(userID, strings.TrimPrefix(key, "resource:"))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, "", BadAuthRequest("参考资产不存在或不属于当前用户")
		}
		return nil, "", err
	}
	if resource.Status != "ready" || !strings.HasPrefix(strings.ToLower(resource.MimeType), adapter.MIMEMajor+"/") {
		return nil, "", BadAuthRequest("参考资产尚未就绪或媒体类型不匹配")
	}
	return map[string]any{"id": node["id"], "name": node["title"], "storageKey": key, "type": resource.MimeType, "mimeType": resource.MimeType, "bytes": resource.Size, "width": resource.Width, "height": resource.Height, "durationMs": resource.DurationMs, "inputKind": descriptor.InputKind}, adapter.PayloadField, nil
}

// Shared by the read projection and generation admission. Ownership of an
// otherwise eligible draft remains a separate, transactional admission check.
func cloudAgentMediaTargetIssue(node map[string]any, nodeType string) (string, string) {
	meta, _ := node["metadata"].(map[string]any)
	switch {
	case meta["locked"] == true:
		return "target_locked", "目标节点已锁定，不能提交生成"
	case stringValue(meta["taskId"]) != "" || stringValue(meta["generationTaskId"]) != "":
		return "task_bound", "目标节点已关联任务，不能覆盖；可读取 generation 或 task_get 查询原任务状态和错误"
	case stringValue(node["type"]) != nodeType:
		return "target_type_mismatch", "目标节点类型与生成模式不匹配"
	case stringValue(meta["storageKey"]) != "" || stringValue(meta["content"]) != "":
		return "output_exists", "目标节点已有媒体产物，不能作为未提交草稿覆盖"
	case stringValue(meta["status"]) != "idle":
		return "target_not_idle", "目标节点不是空闲的未提交草稿，请读取节点及任务状态"
	}
	return "", ""
}

func cloudAgentMediaAdmissionRetryable(err error) bool {
	if err == nil {
		return false
	}
	var appErr *AppError
	if errors.As(err, &appErr) && appErr.Retryable {
		return true
	}
	var httpErr providerHTTPError
	if errors.As(err, &httpErr) {
		return httpErr.StatusCode >= 500 || httpErr.StatusCode == 429 || httpErr.StatusCode == 408
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var circuitErr providerCircuitOpenError
	return errors.As(err, &circuitErr)
}

type cloudAgentMediaAdmissionError struct {
	error
	Reason         string
	NodeID         string
	ErrorClass     string
	Retryable      bool
	RequiredAction string
}

func (e *cloudAgentMediaAdmissionError) Unwrap() error { return e.error }

// cloudAgentWrapMediaAdmissionError turns an untyped failure from the media
// admission boundary into an explicit failure classification. Only errors that
// are independently known to be transient may continue automatically; model,
// parameter, permission and budget errors remain terminal before submission.
func cloudAgentWrapMediaAdmissionError(err error) error {
	if err == nil {
		return nil
	}
	var argumentErr *cloudAgentArgumentError
	if errors.As(err, &argumentErr) {
		return err
	}
	var admissionErr *cloudAgentMediaAdmissionError
	if errors.As(err, &admissionErr) {
		return err
	}
	// 能力校验拒绝的参数可以由模型自己改正，见 cloud_agent_media_capability_error.go。
	if argument := cloudAgentMediaCapabilityArgumentError(err); argument != nil {
		return argument
	}
	retryable := cloudAgentMediaAdmissionRetryable(err)
	action := "report_to_user"
	if retryable {
		action = "retry"
	}
	return &cloudAgentMediaAdmissionError{
		error:          err,
		Reason:         "media_admission_failed",
		ErrorClass:     cloudAgentToolErrorAdmission,
		Retryable:      retryable,
		RequiredAction: action,
	}
}

func cloudAgentMediaDocument(repo *repository.Repository, userID, canvasID string, args *cloudAgentMediaArgs, transient ...map[string]cloudAgentTransientReference) (*model.CanvasProject, map[string]any, map[string]any, error) {
	canvas, err := repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return nil, nil, nil, err
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		return nil, nil, nil, err
	}
	return cloudAgentMediaDocumentInDoc(repo, canvas, doc, userID, canvasID, args, transient...)
}

func cloudAgentMediaDocumentInDoc(repo *repository.Repository, canvas *model.CanvasProject, doc map[string]any, userID, canvasID string, args *cloudAgentMediaArgs, transient ...map[string]cloudAgentTransientReference) (*model.CanvasProject, map[string]any, map[string]any, error) {
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return nil, nil, nil, err
	}
	if err := cloudAgentResolveDramaVideo(repo, canvas, nodes, args); err != nil {
		return nil, nil, nil, err
	}
	unchanged := args.SnapshotHash != "" && (cloudAgentCanvasHash(doc) == args.SnapshotHash || cloudAgentMediaContentHash(doc) == args.SnapshotHash)
	if args.Prepared != nil {
		dependency, err := cloudAgentMediaDependencyHash(doc, *args)
		if err != nil {
			return nil, nil, nil, err
		}
		unchanged = dependency == args.Prepared.DependencyHash
	}
	if !unchanged {
		return nil, nil, nil, &cloudAgentMediaAdmissionError{
			error:  creationConflict("画布内容已变化，请重新读取画布并重新审批；未提交生成任务"),
			Reason: "snapshot_conflict",
			NodeID: args.NodeID,
		}
	}
	existing := nodes[args.NodeID]
	existingMeta, _ := existing["metadata"].(map[string]any)
	targetDescriptor, supported := cloudAgentNodeCapabilityForGenerationMode(args.Mode)
	if !supported {
		return nil, nil, nil, cloudAgentFieldError("mode", "invalid_value", "生成模式当前不受 Agent 支持；请使用工具 schema 中列出的模式")
	}
	if err := validateCloudAgentID(args.NodeID, "生成节点 ID", 80); err != nil {
		return nil, nil, nil, cloudAgentFieldError("nodeId", "invalid_value", cloudAgentSafeToolError(err))
	}
	if existing != nil {
		if reason, issue := cloudAgentMediaTargetIssue(existing, targetDescriptor.Type); reason != "" {
			return nil, nil, nil, &cloudAgentMediaAdmissionError{
				error:  BadAuthRequest(issue),
				Reason: reason,
				NodeID: args.NodeID,
			}
		}
		if args.DraftRunID == "" {
			return nil, nil, nil, BadAuthRequest("续用草稿缺少当前运行身份")
		}
		ownerID := stringValue(existingMeta["agentDraftRunId"])
		if ownerID != "" && ownerID != args.DraftRunID {
			owner, err := repo.CloudAgent(userID, ownerID)
			if err != nil {
				return nil, nil, nil, BadAuthRequest("无法确认草稿所属运行，请停止重试并检查原草稿")
			}
			if owner.CanvasID != canvasID || !cloudAgentRunTerminal(owner.Status) || owner.CleanupPending {
				return nil, nil, nil, BadAuthRequest("草稿仍由另一运行处理，请先完成或取消原运行；不要另建节点绕过审批")
			}
		}
	}
	if args.SourceNodeID != "" && nodes[args.SourceNodeID] == nil {
		return nil, nil, nil, cloudAgentFieldError("sourceNodeId", "not_found", "来源节点不在当前画布；请重新读取画布并使用真实文本节点 ID，或留空")
	}
	if source := nodes[args.SourceNodeID]; source != nil {
		descriptor, known := cloudAgentNodeCapabilityForNode(source)
		// 角色卡作为文本来源时只取其角色设定（由 cloudAgentMediaCharacters 校验非空）。
		if !known || !descriptor.Connection.CanSource || (descriptor.InputKind != "text" && descriptor.InputKind != "character") {
			return nil, nil, nil, cloudAgentFieldError("sourceNodeId", "invalid_value", "sourceNodeId 仅接受可作为文本输入的节点；媒体资产请放入 referenceNodeIds，并将 sourceNodeId 留空")
		}
	}
	// Keep the media entry point subject to the same graph admission policy as
	// canvas_apply_ops. The old implementation only checked that references
	// existed, which allowed invalid edges (for example frame -> image) to be
	// smuggled in through generate_media.
	plannedConnections := cloudAgentMediaConnections(doc, *args)
	prospectiveNodes := creationMaps(doc["nodes"])
	if existing == nil {
		prospectiveNodes = append(prospectiveNodes, map[string]any{"id": args.NodeID, "type": targetDescriptor.Type})
	}
	prospectiveConnections := make([]map[string]any, 0, len(plannedConnections))
	for _, edge := range plannedConnections {
		if edge["id"] != nil {
			prospectiveConnections = append(prospectiveConnections, edge)
		}
	}
	for _, edge := range plannedConnections {
		if edge["id"] != nil {
			continue
		}
		sourceID := stringValue(edge["fromNodeId"])
		if err := validateCloudAgentConnectionWithHandles(prospectiveNodes, sourceID, args.NodeID, stringValue(edge["fromHandleId"]), stringValue(edge["toHandleId"]), prospectiveConnections); err != nil {
			field := "nodeId"
			if index := slices.Index(args.ReferenceNodeIDs, sourceID); index >= 0 {
				field = fmt.Sprintf("referenceNodeIds[%d]", index)
			} else if sourceID == args.SourceNodeID {
				field = "sourceNodeId"
			}
			return nil, nil, nil, cloudAgentFieldError(field, "invalid_connection", cloudAgentSafeToolError(err))
		}
		prospectiveConnections = append(prospectiveConnections, edge)
	}
	if args.Prepared != nil {
		refs, err := cloudAgentPreparedReferences(repo, userID, args.Prepared)
		return canvas, doc, refs, err
	}
	refs := map[string]any{}
	seen := map[string]bool{}
	for i, id := range args.ReferenceNodeIDs {
		if id == "" || seen[id] || nodes[id] == nil {
			return nil, nil, nil, cloudAgentFieldError(fmt.Sprintf("referenceNodeIds[%d]", i), "invalid_value", "参考节点不存在或重复；请重新读取画布并只使用真实、唯一的媒体节点 ID")
		}
		seen[id] = true
		if !cloudAgentCharacterNode(nodes[id]) {
			if _, _, err := cloudAgentReferenceDescriptor(nodes[id]); err != nil {
				return nil, nil, nil, cloudAgentFieldError(fmt.Sprintf("referenceNodeIds[%d]", i), "invalid_value", "referenceNodeIds 仅接受受支持的媒体参考节点；文本来源请改用 sourceNodeId")
			}
		}
		ref, payloadField, e := cloudAgentMediaReference(repo, userID, nodes[id], args.Mode)
		if e != nil {
			return nil, nil, nil, e
		}
		list, _ := refs[payloadField].([]any)
		refs[payloadField] = append(list, ref)
	}
	if len(args.ReferenceTransientIDs) > 0 && len(transient) > 0 {
		available := map[string]cloudAgentTransientReference{}
		if len(transient) > 0 && transient[0] != nil {
			available = transient[0]
		}
		for i, id := range args.ReferenceTransientIDs {
			ref, ok := available[id]
			if !ok {
				return nil, nil, nil, BadAuthRequest("临时参考图不存在或已不可用，请重新渲染标注")
			}
			if !strings.HasPrefix(ref.MIMEType, "image/") {
				return nil, nil, nil, cloudAgentFieldError(fmt.Sprintf("referenceTransientIDs[%d]", i), "invalid_value", "临时参考图必须是图片；请使用图片参考或移除该 ID")
			}
			if ref.ResourceID == "" || time.Now().After(ref.ExpiresAt) {
				return nil, nil, nil, BadAuthRequest("临时参考图资源未就绪或已过期，请重新渲染标注")
			}
			resolved, _, err := cloudAgentReference(repo, userID, map[string]any{"id": ref.ID, "type": "image", "title": ref.Name, "metadata": map[string]any{"storageKey": "resource:" + ref.ResourceID}})
			if err != nil {
				return nil, nil, nil, err
			}
			list, _ := refs["referenceImages"].([]any)
			refs["referenceImages"] = append(list, resolved)
		}
	}
	return canvas, doc, refs, nil
}

func validateCloudAgentMediaArgs(a cloudAgentMediaArgs, state *cloudAgentRuntime) error {
	a.Mode = strings.ToLower(strings.TrimSpace(a.Mode))
	if err := validateCloudAgentMediaShape(a, state); err != nil {
		return err
	}
	return validateCloudAgentMediaBudget(a, state)
}

func validateCloudAgentMediaShape(a cloudAgentMediaArgs, state *cloudAgentRuntime) error {
	mode := strings.ToLower(strings.TrimSpace(a.Mode))
	if !cloudAgentGenerationModeSupported(mode) {
		return cloudAgentFieldError("mode", "invalid_value", "生成模式当前不受 Agent 支持；请使用工具 schema 中列出的模式")
	}
	a.Mode = mode
	if a.SnapshotHash == "" {
		return cloudAgentFieldError("snapshotHash", "required", "缺少画布快照，请先读取当前画布后重试")
	}
	if len(a.SnapshotHash) != 64 {
		return cloudAgentFieldError("snapshotHash", "invalid_value", "画布快照无效，请重新读取当前画布")
	}
	for _, r := range a.SnapshotHash {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return cloudAgentFieldError("snapshotHash", "invalid_value", "画布快照无效，请重新读取当前画布")
		}
	}
	if err := validateCloudAgentID(a.NodeID, "生成节点 ID", 80); err != nil {
		return cloudAgentFieldError("nodeId", "invalid_value", cloudAgentSafeToolError(err))
	}
	if a.SourceNodeID != "" {
		if err := validateCloudAgentID(a.SourceNodeID, "来源节点 ID", 80); err != nil {
			return cloudAgentFieldError("sourceNodeId", "invalid_value", cloudAgentSafeToolError(err))
		}
	}
	for i, id := range a.ReferenceNodeIDs {
		if err := validateCloudAgentID(id, "参考节点 ID", 80); err != nil {
			return cloudAgentFieldError(fmt.Sprintf("referenceNodeIds[%d]", i), "invalid_value", cloudAgentSafeToolError(err))
		}
	}
	if len(a.ReferenceTransientIDs) > 4 {
		return cloudAgentFieldError("referenceTransientIds", "item_count", "临时参考图最多 4 个，请减少引用数量")
	}
	for i, id := range a.ReferenceTransientIDs {
		if err := validateCloudAgentID(id, "临时参考图 ID", 120); err != nil {
			return cloudAgentFieldError(fmt.Sprintf("referenceTransientIds[%d]", i), "invalid_value", cloudAgentSafeToolError(err))
		}
	}
	if strings.TrimSpace(a.Prompt) == "" {
		return cloudAgentFieldError("prompt", "required", "生成提示词不能为空，请补充完整提示词")
	}
	if strings.TrimSpace(a.Title) == "" || utf8.RuneCountInString(a.Title) > 240 {
		return cloudAgentFieldError("title", "invalid_value", "生成节点标题不能为空且不能超过 240 个字符")
	}
	if utf8.RuneCountInString(a.Prompt) > 16000 {
		return cloudAgentFieldError("prompt", "length_exceeded", fmt.Sprintf("提示词共%d字符，超过16000字符上限；请先告知用户，不要擅自删改关键内容", utf8.RuneCountInString(a.Prompt)))
	}
	if a.Duration < 0 {
		return cloudAgentFieldError("durationSeconds", "invalid_value", "生成时长不能为负数，请传入非负整数")
	}
	switch mode {
	case "video":
		// 0 means omitted. The selected model's capability defaults are resolved
		// during task admission; an explicit unsupported value still fails there.
	case "image", "audio":
		if a.Duration != 0 {
			return cloudAgentFieldError("durationSeconds", "invalid_value", "只有视频生成允许设置 durationSeconds；图片或音频生成请省略该字段")
		}
		if a.VideoGenerateAudio != nil || a.VideoWatermark != nil || a.VideoArkPrivateAssetUpload != nil {
			return cloudAgentFieldError("videoGenerateAudio", "invalid_value", "视频参数仅适用于视频生成；图片或音频生成请省略该字段")
		}
	}
	if len(a.ReferenceNodeIDs) > 16 {
		return cloudAgentFieldError("referenceNodeIds", "item_count", "参考节点最多 16 个，请减少引用数量")
	}
	if a.SourceNodeID != "" {
		for i, id := range a.ReferenceNodeIDs {
			if id == a.SourceNodeID {
				return cloudAgentFieldError(fmt.Sprintf("referenceNodeIds[%d]", i), "duplicate", "sourceNodeId 与 referenceNodeIds 不能重复；媒体资产仅放入 referenceNodeIds，文本来源仅放入 sourceNodeId")
			}
		}
	}
	if state == nil {
		return BadAuthRequest("Agent 状态无效")
	}
	return nil
}

func validateCloudAgentMediaBudget(a cloudAgentMediaArgs, state *cloudAgentRuntime) error {
	if state.Request.Budget.MaxGenerationTasks > 0 && state.Generations >= state.Request.Budget.MaxGenerationTasks {
		return BadAuthRequest("已达到本轮媒体生成次数上限")
	}
	if a.Mode == "video" && state.Request.Budget.MaxVideoSeconds > 0 && state.VideoSeconds > state.Request.Budget.MaxVideoSeconds-a.Duration {
		return BadAuthRequest("已超过本轮视频时长预算")
	}
	return nil
}

func validateCloudAgentMediaReferences(mode string, refs map[string]any, audioMode string, bindings []cloudAgentAudioVoiceBinding) error {
	imageCount := lenAnySlice(refs["referenceImages"])
	videoCount := lenAnySlice(refs["referenceVideos"])
	audioCount := lenAnySlice(refs["referenceAudios"])
	switch mode {
	case "image":
		if videoCount > 0 || audioCount > 0 {
			return cloudAgentFieldError("referenceNodeIds", "invalid_combination", "图片生成仅支持图片参考资产；请移除视频或音频引用")
		}
	case "audio":
		if audioMode != "" && audioMode != "tts" && audioMode != "unified_edit" {
			return cloudAgentFieldError("audioMode", "invalid_value", "音频模式仅支持 tts 或 unified_edit")
		}
		if audioMode == "tts" && audioCount > 0 {
			return cloudAgentFieldError("audioMode", "invalid_combination", "文本朗读不使用参考音频；请移除音频引用或改用全能配音，避免参考关系不明确")
		}
		if audioMode == "unified_edit" && audioCount == 0 {
			return cloudAgentFieldError("referenceNodeIds", "required", "全能配音必须连接参考音频；请先选择音频节点")
		}
		if audioMode != "unified_edit" && len(bindings) > 0 {
			return cloudAgentFieldError("audioVoiceBindings", "invalid_combination", "角色音色对应仅在明确的全能配音模式下使用")
		}
		if videoCount > 0 {
			return cloudAgentFieldError("referenceNodeIds", "invalid_combination", "音频生成不能使用参考视频；请移除视频引用")
		}
		if imageCount > 0 && audioCount > 0 {
			return cloudAgentFieldError("referenceNodeIds", "invalid_combination", "参考图片和参考音频不能同时使用；请只保留一种媒体类型")
		}
		if imageCount > 1 {
			return cloudAgentFieldError("referenceNodeIds", "item_count", "音频生成最多使用 1 张参考图片，请减少图片引用")
		}
		if audioCount > 3 {
			return cloudAgentFieldError("referenceNodeIds", "item_count", "音频生成最多使用 3 段参考音频，请减少音频引用")
		}
	case "video":
		// Video reference admission is completed against the selected model's
		// capability contract by CreateTask. Do not guess a provider operation here.
	default:
		return cloudAgentFieldError("mode", "invalid_value", "生成模式尚未实现媒体任务适配器；请使用工具 schema 中列出的模式")
	}
	return nil
}

func lenAnySlice(value any) int {
	switch items := value.(type) {
	case []any:
		return len(items)
	case []map[string]any:
		return len(items)
	default:
		return 0
	}
}

func cloudAgentMediaOperation(mode string, refs map[string]any) string {
	switch mode {
	case "video":
		if lenAnySlice(refs["referenceVideos"]) > 0 {
			return "reference_to_video"
		}
		if lenAnySlice(refs["referenceAudios"]) > 0 {
			return "audio_to_video"
		}
		if lenAnySlice(refs["referenceImages"]) > 0 {
			return "image_to_video"
		}
	case "image":
		if lenAnySlice(refs["referenceImages"]) > 0 {
			return "image_to_image"
		}
	}
	if mode == "image" || mode == "video" || mode == "audio" {
		return "text_to_" + mode
	}
	return ""
}

func (s *Service) fillCloudAgentMediaSnapshotHash(userID, canvasID string, a *cloudAgentMediaArgs) error {
	if a == nil || strings.TrimSpace(a.SnapshotHash) != "" {
		return nil
	}
	canvas, err := s.repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return err
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		return err
	}
	a.SnapshotHash = cloudAgentMediaContentHash(doc)
	return nil
}

// prepareCloudAgentMedia 根据当前运行、画布快照和工具调用解析生成参数及素材。
// 返回待审批的任务请求、草稿计划或校验错误；此阶段不提交收费任务。
func (s *Service) prepareCloudAgentMedia(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) (CreateTaskRequest, *cloudAgentMediaPlan, error) {
	a, err := decodeCloudAgentPrepareMediaArgs(run, state, call)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	titleOmitted, err := prepareCloudAgentMediaArgs(run, state, call, &a)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	if err := s.fillCloudAgentMediaSnapshotHash(run.UserID, state.Request.CanvasID, &a); err != nil {
		return CreateTaskRequest{}, nil, err
	}
	a.dramaService = s
	canvas, doc, refs, err := cloudAgentMediaDocument(s.repo, run.UserID, state.Request.CanvasID, &a, state.TransientReferences)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	if err := validateCloudAgentMediaShape(a, state); err != nil {
		return CreateTaskRequest{}, nil, err
	}
	if a.Prepared == nil && state.Approval == nil {
		if err := s.resolveCloudAgentMediaConfiguration(&a, state, call.Function.Arguments, doc, refs); err != nil {
			return CreateTaskRequest{}, nil, err
		}
		if titleOmitted {
			restoreCloudAgentMediaTitle(&a, doc)
		}
	} else if a.Prepared == nil {
		if err := s.normalizeCloudAgentImageOptions(&a, refs, true); err != nil {
			return CreateTaskRequest{}, nil, err
		}
	}
	// Validate materialized values as well as the original tool shape.
	if err := validateCloudAgentMediaShape(a, state); err != nil {
		return CreateTaskRequest{}, nil, err
	}
	if err := validateCloudAgentMediaBudget(a, state); err != nil {
		return CreateTaskRequest{}, nil, err
	}
	characters, err := resolveCloudAgentMediaCharacters(s, run, canvas, doc, &a)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	if a.Prepared != nil {
		if err := applyCloudAgentPreparedMediaPrompt(&a); err != nil {
			return CreateTaskRequest{}, nil, err
		}
	} else if err := composeCloudAgentMediaPrompt(&a, characters, refs); err != nil {
		return CreateTaskRequest{}, nil, err
	}
	config, metadata, err := cloudAgentBuildMediaConfig(a, refs)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	applyCloudAgentMediaVoice(a, characters, config, metadata)
	return finalizeCloudAgentMediaRequest(s, state, call, a, refs, config, metadata)
}

func decodeCloudAgentPrepareMediaArgs(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) (cloudAgentMediaArgs, error) {
	var a cloudAgentMediaArgs
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &a); err != nil {
		return a, cloudAgentJSONArgumentError(err)
	}
	a.Mode = strings.ToLower(strings.TrimSpace(a.Mode))
	if cloudAgentModelSelectionProvided(call.Function.Arguments) || run == nil || state == nil {
		if err := validateCloudAgentModelSelection(call.Function.Arguments, a); err != nil {
			return a, err
		}
	}
	if run == nil || state == nil {
		return a, BadAuthRequest("Agent 状态无效")
	}
	return a, nil
}

func prepareCloudAgentMediaArgs(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, a *cloudAgentMediaArgs) (bool, error) {
	if a.NodeID == "" {
		if call.ID == "" {
			return false, cloudAgentFieldError("nodeId", "required", "缺少工具调用身份，不能创建生成节点")
		}
		a.NodeID = cloudAgentID(run.UserID, run.ID+":media-node:"+call.ID)
	}
	titleOmitted := a.Title == ""
	if titleOmitted {
		a.Title = map[string]string{"image": "图片创作", "video": "视频创作", "audio": "音频创作"}[a.Mode]
	}
	a.DraftRunID = run.ID
	if state.Approval != nil && state.Approval.Prepared != nil &&
		state.Approval.CallHash == cloudAgentApprovalCallHash(call) {
		a.Prepared = state.Approval.Prepared
	} else if state.AutoPreparedMedia != nil &&
		state.AutoPreparedCallHash == cloudAgentApprovalCallHash(call) &&
		time.Now().Before(state.AutoPreparedMedia.Quote.ExpiresAt) {
		a.Prepared = state.AutoPreparedMedia
	}
	return titleOmitted, nil
}

func restoreCloudAgentMediaTitle(a *cloudAgentMediaArgs, doc map[string]any) {
	for _, node := range creationMaps(doc["nodes"]) {
		if stringValue(node["id"]) == a.NodeID && stringValue(node["title"]) != "" {
			a.Title = stringValue(node["title"])
		}
	}
}

func resolveCloudAgentMediaCharacters(s *Service, run *model.CloudAgentExecution, canvas *model.CanvasProject, doc map[string]any, a *cloudAgentMediaArgs) (map[string]*cloudAgentCharacter, error) {
	characters, err := cloudAgentMediaCharacters(s.repo, run.UserID, doc, *a)
	if err != nil {
		return nil, err
	}
	a.CharacterVersions = map[string]string{}
	for _, id := range append(append([]string{}, a.ReferenceNodeIDs...), a.SourceNodeID) {
		if character := characters[id]; character != nil {
			a.CharacterVersions[id] = character.Card.VersionID
			a.CharacterLabels = append(a.CharacterLabels, fmt.Sprintf("%s（第%d版）", character.Name, character.Card.Version))
		}
	}
	return characters, nil
}

func applyCloudAgentPreparedMediaPrompt(a *cloudAgentMediaArgs) error {
	a.Prompt = stringValue(a.Prepared.Input["prompt"])
	if preparedConfig, ok := a.Prepared.Input["config"].(map[string]any); ok && a.AudioMode == "" {
		a.AudioMode = stringValue(preparedConfig["audioMode"])
	}
	if len(a.AudioVoiceBindings) == 0 {
		if encoded, marshalErr := json.Marshal(a.Prepared.Input["audioVoiceBindings"]); marshalErr == nil {
			if unmarshalErr := json.Unmarshal(encoded, &a.AudioVoiceBindings); unmarshalErr != nil {
				return cloudAgentFieldError("audioVoiceBindings", "invalid_value", "已批准的角色音色对应无法恢复，请重新审批")
			}
		}
	}
	return nil
}

func composeCloudAgentMediaPrompt(a *cloudAgentMediaArgs, characters map[string]*cloudAgentCharacter, refs map[string]any) error {
	for _, id := range append(append([]string{}, a.ReferenceNodeIDs...), a.SourceNodeID) {
		if character := characters[id]; character != nil {
			if text := character.prompt(); text != "" {
				a.Prompt += "\n\n" + text
			}
		}
	}
	if utf8.RuneCountInString(a.Prompt) > 16000 {
		return BadAuthRequest("角色卡设定与生成提示词合计超过16000字符，请精简后重新提交")
	}
	var err error
	a.Prompt, err = cloudAgentMediaReferencePrompt(a.Prompt, refs)
	if err != nil {
		return err
	}
	if a.Mode == "audio" {
		a.Prompt, err = compileCloudAgentAudioVoiceBindings(a.Prompt, a.AudioVoiceBindings, refs)
		if err != nil {
			return err
		}
	}
	return nil
}

func cloudAgentBuildMediaConfig(a cloudAgentMediaArgs, refs map[string]any) (map[string]any, map[string]any, error) {
	spec, err := cloudAgentGenerationSpec(a, refs, nil)
	if err != nil {
		return nil, nil, err
	}
	config := spec.Options.TaskConfig()
	if a.Mode == "image" && a.Prepared != nil {
		approvedConfig, _ := a.Prepared.Input["config"].(map[string]any)
		if count, declared := approvedConfig["count"]; declared {
			config["count"] = count
		}
	}
	if a.ChannelID != "" {
		config["channelId"], config["channelModelKey"], config["model"] = a.ChannelID, a.ChannelModelKey, a.ChannelModelKey
	}
	if a.Mode == "video" && a.VideoArkPrivateAssetUpload != nil {
		config["videoArkPrivateAssetUpload"] = strconv.FormatBool(*a.VideoArkPrivateAssetUpload)
	}
	metadata := map[string]any{"nodeId": a.NodeID, "source": "cloud_agent"}
	if a.Mode == "audio" && len(a.AudioVoiceBindings) > 0 {
		metadata["audioVoiceBindings"] = a.AudioVoiceBindings
	}
	// 首尾帧是结构化输入，不能只写进提示词；复用画布提交任务时的字段。
	if a.VideoStartFrameNodeID != "" {
		metadata["videoStartFrameNodeId"] = a.VideoStartFrameNodeID
	}
	if a.VideoEndFrameNodeID != "" {
		metadata["videoEndFrameNodeId"] = a.VideoEndFrameNodeID
	}
	if len(a.CharacterVersions) > 0 {
		resolvedVersions := make([]string, 0, len(a.CharacterVersions))
		for id, versionID := range a.CharacterVersions {
			resolvedVersions = append(resolvedVersions, id+":"+versionID)
		}
		metadata["resolvedCharacterVersions"] = resolvedVersions
	}
	return config, metadata, nil
}

func applyCloudAgentMediaVoice(a cloudAgentMediaArgs, characters map[string]*cloudAgentCharacter, config, metadata map[string]any) {
	if a.Mode != "audio" {
		return
	}
	for _, id := range append(append([]string{}, a.ReferenceNodeIDs...), a.SourceNodeID) {
		character := characters[id]
		if character == nil || character.Card.Voice == nil {
			continue
		}
		voice := character.Card.Voice
		voiceKey := strings.TrimSpace(voice.Profile.VoiceKey)
		if voiceKey == "" {
			continue
		}
		if a.AudioMode != "unified_edit" && strings.TrimSpace(stringValue(config["audioVoice"])) == "" {
			config["audioVoice"] = voiceKey
		}
		if strings.TrimSpace(stringValue(config["audioInstructions"])) == "" && strings.TrimSpace(voice.Instructions) != "" {
			config["audioInstructions"] = truncateRunes(voice.Instructions, 2000)
		}
		metadata["resolvedCharacterVoiceKey"] = voiceKey
		break
	}
}

func finalizeCloudAgentMediaRequest(s *Service, state *cloudAgentRuntime, call cloudAgentCall, a cloudAgentMediaArgs, refs, config, metadata map[string]any) (CreateTaskRequest, *cloudAgentMediaPlan, error) {
	input := refs
	input["mode"], input["prompt"], input["config"] = a.Mode, a.Prompt, config
	if a.Mode == "audio" && len(a.AudioVoiceBindings) > 0 {
		input["audioVoiceBindings"] = a.AudioVoiceBindings
	}
	if err := validateCloudAgentMediaReferences(a.Mode, refs, a.AudioMode, a.AudioVoiceBindings); err != nil {
		return CreateTaskRequest{}, nil, err
	}
	operation, err := s.resolveCloudAgentMediaOperation(a, refs)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	if operation == "" {
		return CreateTaskRequest{}, nil, BadAuthRequest("生成模式尚未实现媒体任务适配器")
	}
	if a.Mode == "video" {
		metadata["videoEditOperation"] = operation
	}
	input["metadata"] = metadata
	transientSnapshot := map[string]cloudAgentTransientReference{}
	for id, ref := range state.TransientReferences {
		transientSnapshot[id] = ref
	}
	return CreateTaskRequest{ProjectID: state.Request.CanvasID, Type: "canvas_" + a.Mode, Operation: operation, Prompt: a.Prompt, LogicalModelID: a.LogicalModelID, Model: a.ChannelModelKey, Input: input}, &cloudAgentMediaPlan{Args: a, CallID: call.ID, TransientReferences: transientSnapshot, Prepared: a.Prepared}, nil
}

// applyCloudAgentResolvedMediaDefaults makes the result of the dry admission
// explicit in both the plan and the request that will be submitted. The
// regular task admission already owns default resolution; this helper only
// mirrors that resolved contract back to the Agent state so auto execution does
// not need to fail once for size/duration and then ask the model to repair it.
func applyCloudAgentResolvedMediaDefaults(req *CreateTaskRequest, plan *cloudAgentMediaPlan, task *model.Task) error {
	if req == nil || plan == nil || task == nil {
		return BadAuthRequest("媒体生成准入结果无效，未提交生成任务")
	}
	var input map[string]any
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return err
	}
	config, ok := input["config"].(map[string]any)
	if !ok {
		return BadAuthRequest("媒体生成未解析出模型配置，未提交生成任务")
	}
	// Compare against intent, not req.Input: task admission may normalize that
	// map in place. Never erase an explicit or inherited choice before checking.
	requested := cloudAgentMediaOptions(plan.Args).TaskConfig()
	if plan.Args.VideoArkPrivateAssetUpload != nil {
		requested["videoArkPrivateAssetUpload"] = strconv.FormatBool(*plan.Args.VideoArkPrivateAssetUpload)
	}
	if err := validateCloudAgentResolvedMediaOptions(requested, input); err != nil {
		return err
	}
	if plan.Args.Mode == "image" {
		options, _ := input["capabilityOptions"].(map[string]any)
		if count := firstNonEmpty(stringValue(options["count"]), stringValue(config["count"])); count != "" && count != "1" {
			return BadAuthRequest(cloudAgentSingleImageOnly)
		}
	}

	plan.Args.Size = stringValue(config["size"])
	if plan.Args.Mode == "image" {
		plan.Args.Quality = stringValue(config["quality"])
		plan.Args.ImageResolution = stringValue(config["imageResolution"])
	}
	if plan.Args.Mode == "video" {
		plan.Args.Quality = stringValue(config["vquality"])
		if raw := stringValue(config["videoSeconds"]); raw != "" {
			seconds, err := strconv.Atoi(raw)
			if err != nil || seconds < 0 {
				return BadAuthRequest("模型目录返回的默认视频时长无效，未提交生成任务")
			}
			plan.Args.Duration = seconds
		}
		if raw := stringValue(config["videoGenerateAudio"]); raw != "" {
			audio, err := strconv.ParseBool(raw)
			if err != nil {
				return BadAuthRequest("模型目录返回的默认音频参数无效，未提交生成任务")
			}
			plan.Args.VideoGenerateAudio = &audio
		}
		if raw := stringValue(config["videoWatermark"]); raw != "" {
			watermark, err := strconv.ParseBool(raw)
			if err != nil {
				return BadAuthRequest("模型目录返回的默认水印参数无效，未提交生成任务")
			}
			plan.Args.VideoWatermark = &watermark
		}
		if raw := stringValue(config["videoArkPrivateAssetUpload"]); raw != "" {
			privateUpload, err := strconv.ParseBool(raw)
			if err != nil {
				return BadAuthRequest("模型目录返回的默认参考图同步参数无效，未提交生成任务")
			}
			plan.Args.VideoArkPrivateAssetUpload = &privateUpload
		}
	}
	plan.Args.Prepared = nil
	req.Input = input
	req.Prompt = stringValue(input["prompt"])
	return nil
}

func saveCloudAgentDocument(repo *repository.Repository, project *model.CanvasProject, doc map[string]any, policy RuntimePolicySetting) error {
	doc["updatedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	usage, err := repo.UserStorageUsage(project.UserID)
	if err != nil {
		return err
	}
	if err = validateStructuredStorageQuotaWithPolicy(usage, "canvas", false, int64(len(raw)-len(project.PayloadJSON)), policy.Resource); err != nil {
		return err
	}
	beforeDoc, err := creationDocument(project.PayloadJSON)
	if err != nil {
		return err
	}
	operations := canvas.DiffCanvasDocuments(beforeDoc, doc)
	if len(operations) == 0 {
		return nil
	}
	baseRevision := project.Revision
	request := canvas.CanvasOperationsRequest{BaseRevision: &baseRevision, Operations: operations, TrustedServerMutation: true}
	request.MutationID = "agent-canvas:" + project.ID + ":" + canvas.CanvasOperationsDigest(request)
	_, err = canvas.New(repo, nil).ApplyUserCanvasOperations(project.UserID, project.ID, request)
	if err != nil {
		return err
	}
	latest, err := repo.CanvasProjectForUser(project.UserID, project.ID)
	if err != nil {
		return err
	}
	*project = *latest
	persistedDoc, err := creationDocument(latest.PayloadJSON)
	if err != nil {
		return err
	}
	for key := range doc {
		delete(doc, key)
	}
	for key, value := range persistedDoc {
		doc[key] = value
	}
	return nil
}

// createCloudAgentMediaNode 为指定用户的画布保存计划中的媒体节点及引用连线。
// task 为空时保存待审批草稿，否则绑定已创建任务；policy 校验配额，recorder 可记录撤销事件。
// 返回保存错误；提交生成时由调用方放在任务、计费和 Agent 检查点的同一个事务中执行。
// cloudAgentMediaNodeDimensions 按目标输出的宽高比给生成节点定框：横版以 720 为宽
// 基准（与图片/视频节点默认 720x405 一致），竖版以 640 为高基准（沿用原 9:16 特判
// 的 360x640），方形取 540。size 接受比例（9:16）与像素（1536x2752）两种写法——
// 不同模型目录声明的形式不同；auto、空或解析失败时返回 false，由调用方保留默认框。
// 仅草稿/生成中阶段的占位比例由此决定；任务成功回写时仍按产物实际宽高修正。
func cloudAgentMediaNodeDimensions(size string) (float64, float64, bool) {
	width, height, ok := parseCloudAgentMediaAspectRatio(size)
	if !ok {
		return 0, 0, false
	}
	switch {
	case width > height:
		return 720, 720 * height / width, true
	case width < height:
		return 640 * width / height, 640, true
	default:
		return 540, 540, true
	}
}

func parseCloudAgentMediaAspectRatio(size string) (float64, float64, bool) {
	normalized := strings.ToLower(strings.TrimSpace(size))
	if normalized == "" || normalized == "auto" {
		return 0, 0, false
	}
	for _, sep := range []string{":", "x", "×"} {
		index := strings.Index(normalized, sep)
		if index <= 0 || index == len(normalized)-len(sep) {
			continue
		}
		width, widthErr := strconv.ParseFloat(strings.TrimSpace(normalized[:index]), 64)
		height, heightErr := strconv.ParseFloat(strings.TrimSpace(normalized[index+len(sep):]), 64)
		if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 || width > 7680 || height > 7680 {
			return 0, 0, false
		}
		return width, height, true
	}
	return 0, 0, false
}

func createCloudAgentMediaNode(repo *repository.Repository, userID, canvasID string, plan *cloudAgentMediaPlan, task *model.Task, policy RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) error {
	a := plan.Args
	canvas, doc, refs, err := cloudAgentMediaDocument(repo, userID, canvasID, &a, plan.TransientReferences)
	if err != nil {
		return err
	}
	return applyCloudAgentMediaNodeDoc(repo, canvas, doc, refs, a, userID, canvasID, plan, task, policy, recorder...)
}

// createCloudAgentMediaDraftBatch 在同一画布文档会话里依次写入多条草稿，每条仍独立保存与记录撤销回执，
// 但避免每条草稿重复整画布查询和 JSON 解析。saveCloudAgentDocument 每次保存后会原地同步 canvas 与 doc。
func createCloudAgentMediaDraftBatch(repo *repository.Repository, userID, canvasID string, plans []*cloudAgentMediaPlan, policy RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) error {
	canvas, err := repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return err
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		return err
	}
	for _, plan := range plans {
		a := plan.Args
		a.SnapshotHash = cloudAgentMediaContentHash(doc)
		entryCanvas, entryDoc, refs, err := cloudAgentMediaDocumentInDoc(repo, canvas, doc, userID, canvasID, &a, plan.TransientReferences)
		if err != nil {
			return err
		}
		if err := applyCloudAgentMediaNodeDoc(repo, entryCanvas, entryDoc, refs, a, userID, canvasID, plan, nil, policy, recorder...); err != nil {
			return err
		}
	}
	return nil
}

func applyCloudAgentMediaNodeDoc(repo *repository.Repository, canvas *model.CanvasProject, doc map[string]any, refs map[string]any, a cloudAgentMediaArgs, userID, canvasID string, plan *cloudAgentMediaPlan, task *model.Task, policy RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) error {
	beforeJSON := canvas.PayloadJSON
	beforeHash := cloudAgentCanvasHash(doc)
	nodes := creationMaps(doc["nodes"])
	x, y := 80.0, 80.0
	for _, node := range nodes {
		position, _ := node["position"].(map[string]any)
		nx, _ := position["x"].(float64)
		width, _ := node["width"].(float64)
		if nx+width+80 > x {
			x = nx + width + 80
		}
		if stringValue(node["id"]) == a.SourceNodeID {
			y, _ = position["y"].(float64)
		}
	}
	var input struct {
		Config map[string]any `json:"config"`
	}
	if task != nil {
		if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
			return err
		}
	}
	spec, err := cloudAgentGenerationSpec(a, refs, input.Config)
	if err != nil {
		return err
	}
	meta, err := spec.NodeMetadata()
	if err != nil {
		return err
	}
	meta["status"], meta["agentDraftRunId"], meta["referenceNodeIds"] = "idle", a.DraftRunID, a.ReferenceNodeIDs
	if a.Mode == "video" {
		meta["videoStartFrameNodeId"], meta["videoEndFrameNodeId"] = a.VideoStartFrameNodeID, a.VideoEndFrameNodeID
		if a.dramaVideo != nil {
			meta["dramaRef"] = a.dramaVideo.Binding
		}
	}
	meta["prompt"] = cloudAgentMediaComposerPrompt(a.Prompt, refs)
	meta["composerContent"] = meta["prompt"]
	if a.Mode == "audio" && len(a.AudioVoiceBindings) > 0 {
		meta["audioVoiceBindings"] = a.AudioVoiceBindings
	}
	if task != nil {
		meta["status"], meta["taskId"], meta["taskStatus"] = "loading", task.ID, "queued"
		delete(meta, "agentDraftRunId")
	}
	descriptor, supported := cloudAgentNodeCapabilityForGenerationMode(a.Mode)
	if !supported || !cloudAgentGenerationModeSupported(a.Mode) {
		return BadAuthRequest("生成模式当前不受 Agent 支持")
	}
	node := creationAddedNode(CreationCanvasOp{Type: "add_node", ID: a.NodeID, NodeType: descriptor.Type, Title: a.Title, X: &x, Y: &y, Metadata: meta})
	if width, height, ok := cloudAgentMediaNodeDimensions(a.Size); ok {
		node["width"], node["height"] = width, height
	}
	replaced := false
	for _, existing := range nodes {
		if stringValue(existing["id"]) == a.NodeID {
			existing["metadata"] = meta
			if task == nil {
				existing["title"] = a.Title
			}
			replaced = true
			break
		}
	}
	if !replaced {
		nodes = append(nodes, node)
	}
	doc["nodes"] = nodes
	edges := cloudAgentMediaConnections(doc, a)
	for _, edge := range edges {
		if edge["id"] == nil {
			edge["id"] = "agent-" + newID()
		}
	}
	doc["connections"] = edges
	if err := saveCloudAgentDocument(repo, canvas, doc, policy); err != nil {
		return err
	}
	if len(recorder) > 0 && recorder[0] != nil {
		stepID := plan.CallID
		if stepID == "" {
			stepID = a.NodeID
		}
		operation := "generate_media_draft"
		preview := cloudAgentMediaApprovalPreview(plan, "")
		if task != nil {
			operation = "generate_media_submit"
			preview = cloudAgentMediaSubmittedPreview(preview)
		}
		return recorder[0](repo, cloudAgentMutationInput{
			RunID:              a.DraftRunID,
			UserID:             userID,
			CanvasID:           canvasID,
			StepID:             stepID,
			Operation:          operation,
			BeforeSnapshotHash: beforeHash,
			AfterSnapshotHash:  cloudAgentCanvasHash(doc),
			BeforeJSON:         beforeJSON,
			HasSubmittedTask:   task != nil,
			Preview:            &preview,
		})
	}
	return nil
}

type cloudAgentMediaWritebackError struct {
	error
	reason string
}

func (e *cloudAgentMediaWritebackError) Unwrap() error { return e.error }

func completeCloudAgentMediaNode(repo *repository.Repository, userID, canvasID, targetNodeID string, task *model.Task, policy RuntimePolicySetting) (string, error) {
	if validateCloudAgentID(targetNodeID, "生成节点ID", 80) != nil {
		return "", &cloudAgentMediaWritebackError{error: creationConflict("任务缺少有效的目标节点记录，未回写画布"), reason: "target_node_unknown"}
	}
	canvas, err := repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", &cloudAgentMediaWritebackError{error: creationConflict("目标画布不存在或已不可访问，未回写任务状态"), reason: "canvas_unavailable"}
		}
		return "", err
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		return "", err
	}
	for _, node := range creationMaps(doc["nodes"]) {
		if stringValue(node["id"]) != targetNodeID {
			continue
		}
		meta, _ := node["metadata"].(map[string]any)
		if stringValue(meta["taskId"]) != task.ID {
			return "", &cloudAgentMediaWritebackError{error: creationConflict("目标节点的任务绑定已变化，未覆盖现有内容"), reason: "task_binding_changed"}
		}
		meta["taskStatus"] = string(task.Status)
		meta["status"] = "error"
		meta["errorDetails"] = cloudAgentSafeMediaTaskError(task)
		if task.Status == model.TaskStatusSucceeded {
			id, _ := taskOutputResource(task.ResultJSON, task.Type)
			resource, e := repo.ResourceForUser(userID, id)
			if e != nil || resource.Status != "ready" || !strings.HasPrefix(resource.MimeType, stringValue(node["type"])+"/") {
				meta["status"] = "error"
				meta["errorDetails"] = "生成结果没有可用的账号资源，未写入媒体地址"
				if saveErr := saveCloudAgentDocument(repo, canvas, doc, policy); saveErr != nil {
					return stringValue(node["id"]), saveErr
				}
				return stringValue(node["id"]), &cloudAgentMediaWritebackError{error: BadAuthRequest("生成结果没有可用的账号资源，未写入媒体地址"), reason: "result_resource_unavailable"}
			}
			meta["content"], meta["storageKey"], meta["status"] = resourceFileURL(id), "resource:"+id, "success"
			// 完成交易已登记的首个产物，与 Agent 回写的首个资源共用身份。
			assetID := generationMediaAssetID(task.ID, 0)
			delete(meta, "assetId")
			if _, err := repo.AssetForUser(userID, assetID); err == nil {
				meta["assetId"] = assetID
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return "", err
			}
			meta["naturalWidth"], meta["naturalHeight"] = resource.Width, resource.Height
			if resource.Width > 0 && resource.Height > 0 {
				if width, ok := node["width"].(float64); ok && width > 0 {
					node["height"] = width * float64(resource.Height) / float64(resource.Width)
				}
			}
			delete(meta, "errorDetails")
		}
		return stringValue(node["id"]), saveCloudAgentDocument(repo, canvas, doc, policy)
	}
	return "", &cloudAgentMediaWritebackError{error: creationConflict("目标生成节点不存在，未重建节点；任务记录仍保留在任务中心"), reason: "target_node_missing"}
}
