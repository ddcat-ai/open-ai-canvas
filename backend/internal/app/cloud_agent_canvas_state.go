package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/canvas/document"
	"yingce/backend/internal/repository"
)

type cloudAgentStructuredProjector func(value any, offset int, precise bool) (any, error)

var cloudAgentStructuredProjectors = map[string]cloudAgentStructuredProjector{
	"storyboard": func(value any, offset int, precise bool) (any, error) {
		storyboard, ok := value.(map[string]any)
		if !ok {
			return nil, nil
		}
		return cloudAgentStoryboardState(storyboard, offset, precise), nil
	},
	"batch_table": func(value any, offset int, precise bool) (any, error) {
		table, ok := value.(map[string]any)
		if !ok {
			return nil, nil
		}
		return cloudAgentBatchTableState(table, offset, precise), nil
	},
}

// cloudAgentNodeHash 为单节点内容编辑提供并发校验。跨节点的分镜绑定使用全画布快照。
func cloudAgentNodeHash(doc map[string]any, nodeID string) string {
	for _, node := range creationMaps(doc["nodes"]) {
		if stringValue(node["id"]) == nodeID {
			return creationHash(node)
		}
	}
	return ""
}

// cloudAgentNodeSnapshotMatches 接受两种版本号：旧的整画布哈希（画布完全未变）或
// 目标节点哈希（只有目标节点未变）。前者兼容已经发出、带整画布哈希的调用。
func cloudAgentNodeSnapshotMatches(doc map[string]any, nodeID, snapshotHash string) bool {
	if snapshotHash == "" {
		return false
	}
	if snapshotHash == cloudAgentCanvasHash(doc) {
		return true
	}
	node := cloudAgentNodeHash(doc, nodeID)
	return node != "" && node == snapshotHash
}

// Viewport autosaves must not invalidate approved content; node edits still do.
func cloudAgentCanvasHash(doc map[string]any) string {
	return document.SnapshotHash(doc)
}

// Generation uses the graph, not canvas presentation or autosave bookkeeping.
// Keep all node business fields (including unknown metadata) fail-closed, and
// keep the full canvas hash for mutations/undo and the database CAS.
func cloudAgentMediaContentHash(doc map[string]any) string {
	content := map[string]any{"connections": doc["connections"]}
	nodes := creationMaps(doc["nodes"])
	projected := make([]map[string]any, 0, len(nodes))
	for _, node := range nodes {
		item := make(map[string]any, len(node))
		for key, value := range node {
			switch key {
			case "position", "width", "height", "createdAt", "updatedAt":
			default:
				item[key] = value
			}
		}
		projected = append(projected, item)
	}
	content["nodes"] = projected
	return cloudAgentCanvasHash(content)
}

const cloudAgentReadPageBytes = 64 << 10

// A full related-component read is useful for answering questions such as
// "what feeds this shot and what does it feed?", but it must remain bounded so
// a densely connected canvas cannot turn one tool call into an unbounded
// context dump.
const cloudAgentRelatedNodeLimit = 256

func cloudAgentCanvasState(repo *repository.Repository, userID, canvasID string, doc map[string]any, offset int, ids []string, storyboardOffset int, connectionOffsets ...int) (any, error) {
	return cloudAgentCanvasStateSelected(cloudAgentCanvasStateRequest{
		repo: repo, userID: userID, canvasID: canvasID, doc: doc,
		offset: offset, ids: ids, storyboardOffset: storyboardOffset,
		connectionOffset: cloudAgentCanvasConnectionOffset(connectionOffsets),
	})
}

// cloudAgentCanvasStateWithFocus returns a bounded graph neighborhood around
// the requested nodes. It is deliberately separate from the legacy paginated
// reader so existing callers keep their exact pagination semantics.
func cloudAgentCanvasStateWithFocus(repo *repository.Repository, userID, canvasID string, doc map[string]any, offset int, focusNodeIDs []string, depth, storyboardOffset int, connectionOffsets ...int) (any, error) {
	return cloudAgentCanvasStateSelected(cloudAgentCanvasStateRequest{
		repo: repo, userID: userID, canvasID: canvasID, doc: doc,
		offset: offset, focusNodeIDs: focusNodeIDs, depth: depth,
		storyboardOffset: storyboardOffset,
		connectionOffset: cloudAgentCanvasConnectionOffset(connectionOffsets),
	})
}

func cloudAgentCanvasStateWithRelated(repo *repository.Repository, userID, canvasID string, doc map[string]any, offset int, focusNodeIDs []string, storyboardOffset int, connectionOffsets ...int) (any, error) {
	return cloudAgentCanvasStateSelected(cloudAgentCanvasStateRequest{
		repo: repo, userID: userID, canvasID: canvasID, doc: doc,
		offset: offset, focusNodeIDs: focusNodeIDs, includeRelated: true,
		storyboardOffset: storyboardOffset,
		connectionOffset: cloudAgentCanvasConnectionOffset(connectionOffsets),
	})
}

func cloudAgentCanvasConnectionOffset(offsets []int) int {
	if len(offsets) > 0 {
		return offsets[0]
	}
	return 0
}

type cloudAgentCanvasStateRequest struct {
	repo             *repository.Repository
	userID           string
	canvasID         string
	doc              map[string]any
	offset           int
	ids              []string
	focusNodeIDs     []string
	depth            int
	includeRelated   bool
	storyboardOffset int
	connectionOffset int
}

func (req cloudAgentCanvasStateRequest) validate() error {
	if req.offset < 0 || req.storyboardOffset < 0 || len(req.ids) > 8 || len(req.focusNodeIDs) > 8 || (len(req.ids) > 0 && len(req.focusNodeIDs) > 0) {
		return BadAuthRequest("画布读取分页参数无效")
	}
	if len(req.focusNodeIDs) > 0 && !req.includeRelated && (req.depth < 0 || req.depth > 3) {
		return BadAuthRequest("关联子图 depth 必须在 0 到 3 之间")
	}
	if req.includeRelated && len(req.focusNodeIDs) == 0 {
		return BadAuthRequest("includeRelated 只能与 focusNodeIds 一起使用")
	}
	if req.connectionOffset < 0 {
		return BadAuthRequest("连线分页参数无效")
	}
	return nil
}

func cloudAgentCanvasStateSelected(req cloudAgentCanvasStateRequest) (any, error) {
	if err := req.validate(); err != nil {
		return nil, err
	}
	readAt := time.Now()
	all := creationMaps(req.doc["nodes"])
	wanted, focus, nodeByID, err := cloudAgentCanvasStateTargets(req, all)
	if err != nil {
		return nil, err
	}
	selected, selectionTruncated := cloudAgentCanvasSelectSubgraph(req.doc, all, nodeByID, req.focusNodeIDs, focus, req.depth, req.includeRelated)
	selectedMode := len(focus) > 0
	candidateNodes := cloudAgentCanvasStateCandidates(all, req.ids, wanted, focus, selected)
	limit := 160
	if len(req.ids) > 0 || len(focus) > 0 {
		limit = 16000
	}
	nodes, included, next, pageBytes, err := cloudAgentCanvasStatePage(req, candidateNodes, focus, limit)
	if err != nil {
		return nil, err
	}
	edges, nextConnection, _ := cloudAgentCanvasStateEdges(req.doc, included, selectedMode, req.connectionOffset, pageBytes)
	result := cloudAgentCanvasStateResult(req, readAt, all, candidateNodes, nodes, edges, next, nextConnection, selectionTruncated)
	return result, nil
}

func cloudAgentCanvasStateTargets(req cloudAgentCanvasStateRequest, all []map[string]any) (map[string]bool, map[string]bool, map[string]map[string]any, error) {
	wanted := map[string]bool{}
	for _, id := range req.ids {
		wanted[id] = true
	}
	focus := map[string]bool{}
	for _, id := range req.focusNodeIDs {
		if id == "" || focus[id] {
			return nil, nil, nil, BadAuthRequest("关联子图 focusNodeIds 不能包含空值或重复节点")
		}
		focus[id] = true
	}
	nodeByID := make(map[string]map[string]any, len(all))
	for _, node := range all {
		if id := stringValue(node["id"]); id != "" {
			nodeByID[id] = node
		}
	}
	for id := range wanted {
		if nodeByID[id] == nil {
			return nil, nil, nil, BadAuthRequest("指定节点不在当前画布")
		}
	}
	for id := range focus {
		if nodeByID[id] == nil {
			return nil, nil, nil, BadAuthRequest("关联子图 focusNodeIds 中存在不在当前画布的节点")
		}
	}
	return wanted, focus, nodeByID, nil
}

func cloudAgentCanvasSelectSubgraph(doc map[string]any, all []map[string]any, nodeByID map[string]map[string]any, focusNodeIDs []string, focus map[string]bool, depth int, includeRelated bool) (map[string]bool, bool) {
	selected := map[string]bool{}
	if len(focus) == 0 {
		return selected, false
	}
	adjacency := make(map[string][]string, len(all))
	for _, edge := range creationMaps(doc["connections"]) {
		from, to := stringValue(edge["fromNodeId"]), stringValue(edge["toNodeId"])
		if nodeByID[from] == nil || nodeByID[to] == nil {
			continue
		}
		adjacency[from] = append(adjacency[from], to)
		adjacency[to] = append(adjacency[to], from)
	}
	frontier := make([]string, 0, len(focus))
	// Preserve the caller's focus order. This makes bounded results stable
	// and keeps the selected node itself ahead of its neighbours.
	for _, id := range focusNodeIDs {
		selected[id] = true
		frontier = append(frontier, id)
	}
	levels := depth
	if includeRelated {
		levels = len(all) + 1
	}
	truncated := false
	for level := 0; level < levels && len(frontier) > 0; level++ {
		next := make([]string, 0)
		for _, id := range frontier {
			for _, neighbor := range adjacency[id] {
				if selected[neighbor] {
					continue
				}
				if includeRelated && len(selected) >= cloudAgentRelatedNodeLimit {
					truncated = true
					continue
				}
				selected[neighbor] = true
				next = append(next, neighbor)
			}
		}
		frontier = next
	}
	return selected, truncated
}

func cloudAgentCanvasStateCandidates(all []map[string]any, ids []string, wanted, focus, selected map[string]bool) []map[string]any {
	selectedMode := len(focus) > 0
	candidateNodes := make([]map[string]any, 0, len(all))
	for _, node := range all {
		id := stringValue(node["id"])
		switch {
		case selectedMode && selected[id]:
			candidateNodes = append(candidateNodes, node)
		case !selectedMode && len(ids) > 0 && wanted[id]:
			candidateNodes = append(candidateNodes, node)
		case !selectedMode && len(ids) == 0:
			candidateNodes = append(candidateNodes, node)
		}
	}
	return candidateNodes
}

func cloudAgentCanvasStatePage(req cloudAgentCanvasStateRequest, candidateNodes []map[string]any, focus map[string]bool, limit int) ([]any, map[string]bool, int, int, error) {
	nodes := []any{}
	included := map[string]bool{}
	next := 0
	pageBytes := 1024
	for candidateIndex, node := range candidateNodes {
		if candidateIndex < req.offset {
			continue
		}
		id := stringValue(node["id"])
		if len(req.ids) == 0 && len(focus) == 0 && len(nodes) == 40 {
			next = candidateIndex
			break
		}
		precise := len(req.ids) > 0 || focus[id]
		item, unsupported, err := cloudAgentCanvasNodeItem(req, node, precise, limit)
		if err != nil {
			return nil, nil, 0, 0, err
		}
		body, err := json.Marshal(item)
		if err != nil {
			return nil, nil, 0, 0, err
		}
		budget := cloudAgentReadPageBytes
		if unsupported {
			budget -= 8 << 10
		}
		if pageBytes+len(body) > budget {
			if !unsupported && len(nodes) == 0 {
				return nil, nil, 0, 0, BadAuthRequest("节点详情超过单页读取预算，请使用节点对应的结构化分页工具")
			}
			next = candidateIndex
			break
		}
		pageBytes += len(body)
		nodes = append(nodes, item)
		included[id] = true
	}
	return nodes, included, next, pageBytes, nil
}

func cloudAgentCanvasNodeItem(req cloudAgentCanvasStateRequest, node map[string]any, precise bool, limit int) (map[string]any, bool, error) {
	id := stringValue(node["id"])
	meta, _ := node["metadata"].(map[string]any)
	item := map[string]any{"id": id, "type": stringValue(node["type"])}
	cloudAgentProjectNodeSummary(node, meta, item)
	descriptor, known := cloudAgentNodeCapabilityForNode(node)
	if !known {
		// Read visibility is not permission to mutate or use a node as a media reference.
		item["agentSupported"] = false
		item["agentUnsupportedReason"] = "仅展示基础信息；当前 Agent 不支持操作此类型节点"
		return item, true, nil
	}
	if descriptor.Variant != nil {
		// 变体节点（如角色卡）底层 type 仍是 text，用 kind 标明真实能力，避免当普通文本处理。
		item["kind"] = descriptor.Type
	}
	fields := descriptor.SummaryFields
	if precise {
		fields = descriptor.DetailFields
	}
	projected, err := cloudAgentProjectNodeFields(node, meta, descriptor, fields, limit, precise, req.storyboardOffset)
	if err != nil {
		return nil, false, err
	}
	for key, value := range projected {
		item[key] = value
	}
	cloudAgentAttachCharacterState(item, req, node, precise)
	cloudAgentAttachGenerationState(item, req, node, meta, descriptor, precise)
	cloudAgentAttachDraftRunState(item, req, meta)
	cloudAgentAttachOutputReference(item, req, node, descriptor)
	return item, false, nil
}

func cloudAgentProjectNodeSummary(node, meta, item map[string]any) {
	if title, ok := node["title"].(string); ok {
		item["title"] = truncateRunes(title, 300)
	}
	if _, bound := meta["dramaRef"].(map[string]any); bound {
		// 短剧投影节点只是投送时的快照，生成状态以短剧数据为准。
		item["dramaStatusSource"] = "drama_get_context"
	}
	if position, ok := node["position"].(map[string]any); ok {
		safePosition := map[string]any{}
		for _, axis := range []string{"x", "y"} {
			if value, ok := cloudAgentSafeNumber(position[axis]); ok {
				safePosition[axis] = value
			}
		}
		item["position"] = safePosition
	}
	for _, dimension := range []string{"width", "height"} {
		if value, ok := cloudAgentSafeNumber(node[dimension]); ok {
			item[dimension] = value
		}
	}
	if status, ok := meta["status"].(string); ok {
		item["status"] = truncateRunes(status, 40)
	}
}

func cloudAgentAttachCharacterState(item map[string]any, req cloudAgentCanvasStateRequest, node map[string]any, precise bool) {
	if !cloudAgentCharacterNode(node) {
		return
	}
	if req.repo == nil {
		item["character"] = map[string]any{"available": false, "issue": "角色资产读取服务不可用"}
		return
	}
	character, err := cloudAgentResolveCharacter(req.repo, req.userID, node)
	if err != nil {
		item["character"] = map[string]any{"available": false, "issue": cloudAgentSafeToolError(err)}
		return
	}
	characterView := character.read(precise)
	if precise {
		id := stringValue(node["id"])
		_, referenceErr := cloudAgentCharacterImageReference(req.repo, req.userID, id, character)
		characterView["imageReference"] = map[string]any{"ready": referenceErr == nil}
		if referenceErr != nil {
			characterView["imageReference"].(map[string]any)["issue"] = cloudAgentSafeToolError(referenceErr)
		}
		_, audioErr := cloudAgentCharacterAudioReference(req.repo, req.userID, id, character)
		characterView["audioReference"] = map[string]any{"ready": audioErr == nil}
		if audioErr != nil {
			characterView["audioReference"].(map[string]any)["issue"] = cloudAgentSafeToolError(audioErr)
		}
	}
	item["character"] = characterView
}

func cloudAgentAttachGenerationState(item map[string]any, req cloudAgentCanvasStateRequest, node, meta map[string]any, descriptor capability.Descriptor, precise bool) {
	if descriptor.GenerationMode == "" {
		return
	}
	generation := map[string]any{"taskStatus": "not_submitted"}
	if descriptor.GenerationMode == "audio" {
		generation["audio"] = cloudAgentAudioReferenceState(meta, req.doc)
	}
	if reason, issue := cloudAgentMediaTargetIssue(node, descriptor.Type); reason != "" {
		generation["submitBlockedReason"], generation["submitBlockedIssue"] = reason, issue
	}
	taskID := stringValue(meta["taskId"])
	if taskID == "" {
		taskID = stringValue(meta["generationTaskId"])
	}
	if taskID != "" {
		// Do not infer success/failure from stale canvas metadata.
		generation["taskStatus"] = "unavailable"
		task, err := req.repo.TaskForUser(req.userID, taskID)
		if err == nil && task.ProjectID == req.canvasID {
			if precise || task.Status != "succeeded" {
				for key, value := range cloudAgentTaskDiagnostic(req.repo, task) {
					generation[key] = value
				}
			} else {
				generation["taskId"] = task.ID
				generation["taskStatus"] = task.Status
			}
		}
	}
	if precise || len(generation) > 1 || generation["taskStatus"] != "not_submitted" {
		item["generation"] = generation
	}
}

func cloudAgentAttachDraftRunState(item map[string]any, req cloudAgentCanvasStateRequest, meta map[string]any) {
	draftRunID := stringValue(meta["agentDraftRunId"])
	if draftRunID == "" || stringValue(meta["taskId"]) != "" || stringValue(meta["generationTaskId"]) != "" {
		return
	}
	draft := map[string]any{"submitted": false, "requiresApproval": true, "ownerStatus": "unknown"}
	owner, err := req.repo.CloudAgent(req.userID, draftRunID)
	if err == nil && owner.CanvasID == req.canvasID {
		draft["ownerStatus"] = owner.Status
		draft["cleanupPending"] = owner.CleanupPending
	}
	item["generationDraft"] = draft
}

func cloudAgentAttachOutputReference(item map[string]any, req cloudAgentCanvasStateRequest, node map[string]any, descriptor capability.Descriptor) {
	// 角色卡的引用可用性在 character.imageReference/audioReference 中给出。
	if !descriptor.Connection.CanReference || cloudAgentCharacterNode(node) {
		return
	}
	ref, _, err := cloudAgentReference(req.repo, req.userID, node)
	outputReference := map[string]any{"ready": err == nil}
	item["outputReference"] = outputReference
	if err != nil {
		outputReference["issue"] = cloudAgentSafeToolError(err)
		return
	}
	// Provider references contain a storage key for task submission.
	// The model only needs the verified public characteristics; never
	// forward the provider payload or storage locator into the read tool.
	asset := map[string]any{}
	for _, field := range []string{"mimeType", "bytes", "width", "height", "durationMs", "inputKind"} {
		val := ref[field]
		if val == nil || val == "" || val == 0 || val == int64(0) {
			continue
		}
		asset[field] = val
	}
	if len(asset) > 0 {
		item["asset"] = asset
	}
}

func cloudAgentCanvasStateEdges(doc map[string]any, included map[string]bool, selectedMode bool, connectionOffset, pageBytes int) ([]any, int, int) {
	edges := []any{}
	nextConnection := 0
	for index, edge := range creationMaps(doc["connections"]) {
		if index < connectionOffset {
			continue
		}
		fromIncluded := included[stringValue(edge["fromNodeId"])]
		toIncluded := included[stringValue(edge["toNodeId"])]
		if (selectedMode && fromIncluded && toIncluded) || (!selectedMode && (fromIncluded || toIncluded)) {
			item := map[string]any{"id": edge["id"], "fromNodeId": edge["fromNodeId"], "toNodeId": edge["toNodeId"]}
			body, _ := json.Marshal(item)
			if pageBytes+len(body) > cloudAgentReadPageBytes {
				nextConnection = index
				break
			}
			pageBytes += len(body)
			edges = append(edges, item)
		}
	}
	return edges, nextConnection, pageBytes
}

func cloudAgentCanvasStateResult(req cloudAgentCanvasStateRequest, readAt time.Time, all, candidateNodes []map[string]any, nodes, edges []any, next, nextConnection int, selectionTruncated bool) map[string]any {
	result := map[string]any{"snapshotHash": cloudAgentCanvasHash(req.doc), "mediaSnapshotHash": cloudAgentMediaContentHash(req.doc), "nodes": nodes, "connections": edges, "totalNodes": len(all), "nextOffset": next, "hasMore": next > 0, "nextConnectionOffset": nextConnection, "hasMoreConnections": nextConnection > 0, "pageByteBudget": cloudAgentReadPageBytes}
	// 读取来源与时间：画布是保存时的快照，短剧节点不随调度完成更新，状态要以 drama_get_context 为准。
	result["source"], result["readAt"] = "canvas_snapshot", readAt.Format(time.RFC3339)
	if req.repo != nil {
		if canvas, err := req.repo.CanvasProjectMetadataForUser(req.userID, req.canvasID); err == nil && canvas != nil {
			result["canvasRevision"] = canvas.Revision
		}
	}
	if len(req.focusNodeIDs) > 0 {
		result["totalSelectedNodes"] = len(candidateNodes)
		selection := map[string]any{"mode": "subgraph", "focusNodeIds": req.focusNodeIDs, "selectedNodes": len(candidateNodes)}
		if req.includeRelated {
			selection["relationMode"] = "all"
			selection["truncated"] = selectionTruncated
			selection["nodeLimit"] = cloudAgentRelatedNodeLimit
		} else {
			selection["depth"] = req.depth
		}
		result["selection"] = selection
	}
	return result
}

func cloudAgentSafeNumber(value any) (any, bool) {
	switch number := value.(type) {
	case float64, float32, int, int64:
		return number, true
	default:
		return nil, false
	}
}

// cloudAgentProjectNodeFields is the single projection path for both the
// initial run summary and canvas_get_state. Capability descriptors decide which
// fields exist; this function decides how those fields are safely represented.
// It deliberately never returns arbitrary metadata, URLs, storage keys or
// media payloads.
func cloudAgentProjectNodeFields(node, meta map[string]any, descriptor capability.Descriptor, fields []string, textLimit int, precise bool, structuredOffset int) (map[string]any, error) {
	projected := map[string]any{}
	for _, key := range fields {
		if descriptor.ProjectionKind != "" && key == descriptor.ProjectionField {
			projector, registered := cloudAgentStructuredProjectors[descriptor.ProjectionKind]
			if !registered {
				return nil, BadAuthRequest(fmt.Sprintf("节点 %s 的结构化读取能力未注册", descriptor.Label))
			}
			value, ok := cloudAgentProjectionValue(node, meta, descriptor.ProjectionField)
			if !ok {
				continue
			}
			structured, err := projector(value, structuredOffset, precise)
			if err != nil {
				return nil, BadAuthRequest(fmt.Sprintf("节点 %s 的结构化数据无法读取", descriptor.Label))
			}
			if structured != nil {
				projected[key] = structured
			}
			continue
		}
		var value any
		var ok bool
		if key == "prompt" && descriptor.GenerationMode != "" {
			value, ok = cloudAgentMediaPrompt(meta)
		} else {
			value, ok = node[key]
			if !ok {
				value, ok = meta[key]
			}
		}
		if !ok || (key == "content" && descriptor.GenerationMode != "") {
			continue
		}
		// Some older uploads persist only a resource URL in the text node. Do not
		// expose that locator as if it were the novel/script正文; the model must
		// call canvas_read_text, which authorizes and reads the owned resource.
		if key == "content" {
			if text, isString := value.(string); isString && assets.ResourceID(text) != "" {
				projected["contentAvailable"] = true
				projected["contentSource"] = "resource"
				continue
			}
		}
		if safe, truncated := cloudAgentSafeProjection(value, textLimit); safe != nil {
			projected[key] = safe
			if truncated {
				projected[key+"Truncated"] = true
			}
		}
	}
	return projected, nil
}

func cloudAgentMediaPrompt(meta map[string]any) (string, bool) {
	if generationSpec, ok := meta["generationSpec"].(map[string]any); ok {
		if prompt, ok := generationSpec["prompt"].(string); ok {
			return prompt, true
		}
	}
	if prompt, ok := meta["composerContent"].(string); ok {
		return prompt, true
	}
	if prompt, ok := meta["prompt"].(string); ok {
		return prompt, true
	}
	return "", false
}

func cloudAgentProjectionValue(node, meta map[string]any, path string) (any, bool) {
	parts := strings.Split(path, ".")
	for _, root := range []map[string]any{node, meta} {
		var current any = root
		found := true
		for _, part := range parts {
			object, ok := current.(map[string]any)
			if !ok {
				found = false
				break
			}
			current, ok = object[part]
			if !ok {
				found = false
				break
			}
		}
		if found {
			return current, true
		}
	}
	return nil, false
}

func cloudAgentSafeProjection(value any, textLimit int) (any, bool) {
	switch typed := value.(type) {
	case string:
		text := truncateRunes(typed, textLimit)
		return text, len([]rune(typed)) > textLimit
	case float64, float32, int, int64, bool:
		return typed, false
	case []string:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			items = append(items, truncateRunes(item, min(textLimit, 200)))
		}
		return items, false
	case []any:
		items := make([]any, 0, min(len(typed), 32))
		for _, item := range typed[:min(len(typed), 32)] {
			safe, _ := cloudAgentSafeProjection(item, min(textLimit, 200))
			if safe != nil {
				items = append(items, safe)
			}
		}
		return items, len(typed) > len(items)
	default:
		return nil, false
	}
}

// Summaries locate a shot; a precise node read returns one full row at a time.
// Only narrative fields and canvas IDs are exposed, never arbitrary metadata.
func cloudAgentStoryboardState(storyboard map[string]any, offset int, precise bool) map[string]any {
	all := creationMaps(storyboard["rows"])
	count, textLimit := 20, 200
	if precise {
		count, textLimit = 1, 16000
	}
	rows := []any{}
	next := 0
	for i, row := range all {
		if i < offset {
			continue
		}
		if len(rows) == count {
			next = i
			break
		}
		item := map[string]any{}
		fields := []string{"id", "shotNumber", "durationSeconds", "plotDescription", "imageNodeId", "videoNodeId", "continuityFromRowId"}
		if precise {
			fields = append(fields, "videoMotionPrompt", "imageGenerationPrompt", "dialogue", "narrativeIntent", "viewerPOV", "performanceBlocking", "shotSize", "emotion", "lightingAndAtmosphere", "audioEffects", "camera", "motion", "timeBeats", "mustHave", "optionalDetails", "continuityOut", "negativePrompt")
		}
		budget := 24000
		for _, key := range fields {
			switch value := row[key].(type) {
			case string:
				if budget <= 0 {
					continue
				}
				text := truncateRunes(value, min(textLimit, budget))
				budget = max(0, budget-len([]rune(text)))
				item[key] = text
				if text != value {
					item[key+"Truncated"] = true
				}
			case float64:
				item[key] = value
			}
		}
		for collection, keys := range map[string][]string{
			"assetBindings": {"nodeId", "role", "priority"},
			"characters":    {"characterName", "characterAssetId", "characterVersionId", "characterImageNodeId"},
		} {
			values := []any{}
			entries := creationMaps(row[collection])
			for _, entry := range entries[:min(len(entries), 16)] {
				value := map[string]any{}
				for _, key := range keys {
					if text, ok := entry[key].(string); ok {
						value[key] = truncateRunes(text, 200)
					} else if number, ok := entry[key].(float64); ok {
						value[key] = number
					}
				}
				values = append(values, value)
			}
			item[collection] = values
			item[collection+"Truncated"] = len(entries) > 16
		}
		rows = append(rows, item)
	}
	return map[string]any{"rows": rows, "totalRows": len(all), "nextOffset": next, "hasMore": next > 0}
}

// Batch-table projection exposes only the fields rendered by the component.
// Result URLs, task IDs, storage keys and arbitrary metadata remain private.
func cloudAgentBatchTableState(table map[string]any, offset int, precise bool) map[string]any {
	operation := stringValue(table["operation"])
	if operation != "creative" {
		operation = "try_on"
	}
	concurrency := 10
	if value, ok := cloudAgentInteger(table["concurrency"]); ok && (value == 1 || value == 5 || value == 10) {
		concurrency = value
	}
	columns := []any{}
	for index, column := range creationMaps(table["referenceColumns"])[:min(len(creationMaps(table["referenceColumns"])), 6)] {
		id, label := truncateRunes(stringValue(column["id"]), 120), truncateRunes(stringValue(column["label"]), 120)
		if id != "" && label != "" {
			columns = append(columns, map[string]any{"id": id, "label": label, "mentionToken": fmt.Sprintf("@参考图%d", index+1)})
		}
	}
	if len(columns) == 0 {
		columns = defaultCloudAgentBatchReferenceColumns()
	}

	globalPrompt := strings.TrimSpace(stringValue(table["globalPrompt"]))
	all := creationMaps(table["rows"])
	count, textLimit := 20, 240
	if precise {
		count, textLimit = 20, 16000
	}
	rows := []any{}
	next := 0
	ready, enabled, missingPrompt, missingReferences, outputLinked := 0, 0, 0, 0, 0
	for _, row := range all {
		rowEnabled, _ := row["enabled"].(bool)
		prompt := strings.TrimSpace(stringValue(row["prompt"]))
		effectivePrompt := globalPrompt
		if effectivePrompt == "" {
			effectivePrompt = prompt
		}
		inputs := cloudAgentBatchInputIDs(row["inputNodeIds"], len(columns))
		if rowEnabled {
			enabled++
			if effectivePrompt == "" {
				missingPrompt++
			}
			minimumInputs := 1
			if operation == "try_on" {
				minimumInputs = 2
			}
			if len(inputs) < minimumInputs {
				missingReferences++
			}
			if effectivePrompt != "" && len(inputs) >= minimumInputs {
				ready++
			}
		}
		if stringValue(row["outputNodeId"]) != "" {
			outputLinked++
		}
	}
	for index, row := range all {
		if index < offset {
			continue
		}
		if len(rows) == count {
			next = index
			break
		}
		item := map[string]any{
			"id":           truncateRunes(stringValue(row["id"]), 120),
			"enabled":      row["enabled"] == true,
			"inputNodeIds": cloudAgentBatchInputIDs(row["inputNodeIds"], len(columns)),
		}
		prompt := stringValue(row["prompt"])
		item["prompt"] = truncateRunes(prompt, textLimit)
		if len([]rune(prompt)) > textLimit {
			item["promptTruncated"] = true
		}
		if outputNodeID := truncateRunes(stringValue(row["outputNodeId"]), 120); outputNodeID != "" {
			item["outputNodeId"] = outputNodeID
		}
		rows = append(rows, item)
	}
	projected := map[string]any{
		"operation": operation, "concurrency": concurrency, "referenceColumns": columns,
		"rows": rows, "totalRows": len(all), "nextOffset": next, "hasMore": next > 0,
		"generationPreview": map[string]any{
			"enabledRows": enabled, "readyRows": ready, "missingPromptRows": missingPrompt,
			"missingReferenceRows": missingReferences, "outputLinkedRows": outputLinked,
		},
	}
	if globalPrompt != "" {
		projected["globalPrompt"] = truncateRunes(globalPrompt, textLimit)
		if len([]rune(globalPrompt)) > textLimit {
			projected["globalPromptTruncated"] = true
		}
	}
	return projected
}

func cloudAgentBatchInputIDs(value any, limit int) []any {
	if limit <= 0 || limit > 6 {
		limit = 6
	}
	items, _ := value.([]any)
	out := make([]any, 0, min(len(items), limit))
	seen := map[string]bool{}
	for _, item := range items {
		id := truncateRunes(stringValue(item), 120)
		if id == "" || seen[id] || len(out) == limit {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func cloudAgentInteger(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case int64:
		return int(number), int64(int(number)) == number
	case float64:
		integer := int(number)
		return integer, float64(integer) == number
	default:
		return 0, false
	}
}
