// 画布 Agent 工具调用的执行与结果回填。
//
// 只读工具可以在同一步内批量执行（advanceCloudAgentReadBatch），结果按参数哈希缓存；
// 写工具逐个执行，执行前后都会让相关读缓存失效，避免模型基于过期画布做决定。

package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func cloudAgentToolResult(runID string, state *cloudAgentRuntime, call cloudAgentCall, result any, err error) bool {
	payload := map[string]any{"toolName": call.Function.Name, "callId": call.ID, "arguments": call.Function.Arguments}
	if call.Function.Name == agenttool.SkillReadFile {
		var args struct {
			SkillID string `json:"skillId"`
			Path    string `json:"path"`
		}
		if json.Unmarshal([]byte(call.Function.Arguments), &args) == nil {
			payload["skillId"], payload["path"] = args.SkillID, args.Path
			if fields, ok := result.(map[string]any); ok && err == nil {
				if name, _ := fields["skillName"].(string); name != "" {
					payload["skillName"] = name
				}
			}
		}
	}
	kind := "tool_completed"
	if err != nil {
		detail, ok := result.(map[string]any)
		if !ok || detail == nil {
			detail = map[string]any{}
		}
		// 模型漏了必填字段（或参数不是对象）时，即便业务校验抛的是普通 AppError，也按
		// "参数契约错误"处理：把本轮实际暴露的 schema 回给模型，它才改得对。
		// 只在业务侧确实按参数问题拒绝（400/422）时套用：上游 5xx 或网络错误即便同时漏字段，
		// 也该算上游故障，别把锅扣到参数上。已分类的参数错误不再套壳，避免覆盖更精确的反馈。
		var appErr *AppError
		var existingArgumentErr *cloudAgentArgumentError
		if missing := cloudAgentMissingRequiredArguments(state.Canonical.Tools, call); len(missing) > 0 &&
			!errors.As(err, &existingArgumentErr) &&
			errors.As(err, &appErr) && appErr != nil && (appErr.Status == 400 || appErr.Status == 422) {
			err = &cloudAgentFieldArgumentError{
				error: &cloudAgentArgumentError{err},
				Field: strings.Join(missing, ","), Issue: "required",
			}
		}
		message := cloudAgentSafeToolError(err)
		detail["error"] = message
		var admissionErr *cloudAgentMediaAdmissionError
		if errors.As(err, &admissionErr) {
			detail["reason"], detail["nodeId"] = admissionErr.Reason, admissionErr.NodeID
		}
		var argumentErr *cloudAgentArgumentError
		if errors.As(err, &argumentErr) {
			detail["reason"] = "invalid_tool_arguments"
			var fieldErr *cloudAgentFieldArgumentError
			if errors.As(err, &fieldErr) {
				detail["field"], detail["issue"] = fieldErr.Field, fieldErr.Issue
				if fieldErr.AllowedValues != nil {
					detail["allowedValues"] = fieldErr.AllowedValues
				}
			}
			// Use this run's advertised contract, including its permission scope.
			for _, tool := range state.Canonical.Tools {
				function, _ := tool["function"].(map[string]any)
				if function["name"] == call.Function.Name {
					detail["parameters"] = function["parameters"]
					break
				}
			}
			detail["guidance"] = "本次调用未执行，请按 parameters 修正参数后重试，不要重复提交相同的错误参数"
			switch call.Function.Name {
			case agenttool.CanvasGetState:
				detail["exampleArguments"] = map[string]any{}
			case agenttool.CanvasApplyOps:
				if fieldErr != nil && (strings.HasSuffix(fieldErr.Field, ".fromHandleId") || strings.HasSuffix(fieldErr.Field, ".toHandleId")) {
					// 这里只提供纠正模板，不修改原调用。handle 放错节点时应换到分镜一端；
					// 行 ID 或格式错误则保持原方向，要求重新读取真实 rowId。
					sourceHandle := strings.HasSuffix(fieldErr.Field, ".fromHandleId")
					if fieldErr.Issue == "invalid_node_handle" {
						sourceHandle = !sourceHandle
					}
					op := map[string]any{"type": "connect_nodes", "id": "<new-edge-id>", "fromNodeId": "<asset-node-id>", "toNodeId": "<script-node-id>", "toHandleId": "row:<rowId-from-canvas_read_storyboard>"}
					if sourceHandle {
						op = map[string]any{"type": "connect_nodes", "id": "<new-edge-id>", "fromNodeId": "<script-node-id>", "toNodeId": "<output-image-or-video-node-id>", "fromHandleId": "row:<rowId-from-canvas_read_storyboard>"}
					}
					detail["guidance"] = message + "；本次连线未执行，示例仅是参数模板，节点 ID 和 rowId 必须来自最新读取结果"
					detail["exampleArguments"] = map[string]any{"snapshotHash": "<canvas_get_state.snapshotHash>", "ops": []any{op}}
				} else {
					detail["exampleArguments"] = map[string]any{"snapshotHash": "<canvas_get_state.snapshotHash>", "ops": []any{map[string]any{"type": "add_node", "id": "<new-node-id>", "nodeType": "text", "content": "<content>"}}}
				}
			case agenttool.GenerateMedia:
				var attempted struct {
					Mode, ChannelID, ChannelModelKey string
					ReferenceNodeIDs                 []string
				}
				_ = json.Unmarshal([]byte(call.Function.Arguments), &attempted)
				if !cloudAgentGenerationModeSupported(attempted.Mode) {
					attempted.Mode = "image"
				}
				example := map[string]any{"mode": attempted.Mode, "prompt": "<当前生成提示词>", "referenceNodeIds": []string{}}
				if len(attempted.ReferenceNodeIDs) > 0 {
					example["referenceNodeIds"] = []string{"<asset-node-id>"}
				}
				if attempted.ChannelID != "" || attempted.ChannelModelKey != "" {
					example["channelId"], example["channelModelKey"] = "<model_list.selection.channelId>", "<model_list.selection.channelModelKey>"
				} else {
					example["logicalModelId"] = "<model_list.selection.logicalModelId>"
				}
				detail["exampleArguments"] = example
			case agenttool.CanvasCreateStoryboard:
				detail["exampleArguments"] = map[string]any{"snapshotHash": "<canvas_get_state.snapshotHash>", "nodeId": "<new-script-id>", "title": "<分镜标题>", "rows": []any{map[string]any{"durationSeconds": 4, "imageGenerationPrompt": "<首帧画面>", "videoMotionPrompt": "<动作、运镜与声音>"}}}
			case agenttool.CanvasEditStoryboard:
				detail["exampleArguments"] = map[string]any{"snapshotHash": "<canvas_read_storyboard.nodeSnapshotHash>", "nodeId": "<script-node-id>", "action": "update", "rowId": "<row-id-from-canvas_read_storyboard>", "patch": map[string]any{"videoMotionPrompt": "<更新后的视频提示词>"}}
			case agenttool.CanvasBuildBoard:
				detail["exampleArguments"] = map[string]any{"snapshotHash": "<canvas_read_storyboard.canvasSnapshotHash>", "storyboardNodeId": "<script-node-id>", "keyframes": true, "videos": true}
			}
		}
		// 稳定归类 + 可行动字段：只加标注，不改任何放行/拒绝判定。
		// allowed 与执行器用的是同一份判定（cloudAgentToolAllowed 是纯函数，结果一致）。
		if class, retryable, requiredAction := cloudAgentToolErrorClass(state.Request, call, err, cloudAgentToolAllowed(state.Request, call.Function.Name)); class != "" {
			detail["errorClass"], detail["errorClassLabel"] = class, cloudAgentToolErrorLabel(class)
			detail["retryable"] = retryable
			if requiredAction != "" {
				detail["requiredAction"] = requiredAction
			}
			payload["errorClass"] = class
		}
		result = detail
		kind = "tool_failed"
		payload["text"] = message
	} else {
		payload["text"] = "工具执行成功"
	}
	if receipt, inspections, ok := cloudAgentImageInspectionResult(result); ok && err == nil {
		rawReceipt, _ := json.Marshal(receipt)
		payload["result"] = receipt
		state.event(runID, kind, payload)
		// tool 角色只接受字符串内容（四种上游图式都是纯文本），因此工具回执照常入历史，
		// 图片另起一条 user 消息携带，并显式标注为数据而非指令。
		state.Canonical.Messages = append(state.Canonical.Messages,
			map[string]any{"role": "tool", "tool_call_id": call.ID, "content": string(rawReceipt)})
		for _, inspection := range inspections {
			if strings.TrimSpace(inspection.ImageURL) != "" {
				cloudAgentStageImageInspection(state, inspection)
			}
		}
		// 一批里可能有多个调用（模型一次发起 parallel tool calls），上游要求
		// assistant(tool_calls) 之后紧跟每一个 tool_call_id 的 tool 消息，所以图片
		// 不能插在 tool 结果之间。只有本批最后一个调用执行完，才把整批缓冲合并成
		// 一条 user 消息追加在全部 tool 结果之后。
		if state.CallIndex+1 >= len(state.Calls) {
			cloudAgentFlushPendingImages(state)
		}
		state.CallIndex++
		state.Approval = nil
		// 看图是只读成功路径，不占自动纠错名额（那名额只给写/生成类工具的预执行参数错误）。
		return false
	}
	exhausted := cloudAgentTrackToolRepair(runID, state, call, result, err, payload)
	raw, _ := json.Marshal(result)
	payload["result"] = result
	if fields, ok := result.(map[string]any); ok && err == nil {
		// SSE/UI needs the read receipt, not another durable copy of skill text.
		if call.Function.Name == agenttool.SkillReadFile {
			receipt := maps.Clone(fields)
			delete(receipt, "content")
			payload["result"] = receipt
		} else if card, ok := fields["projectWorkflow"].(map[string]any); ok {
			receipt := maps.Clone(fields)
			cardReceipt := maps.Clone(card)
			delete(cardReceipt, "content")
			receipt["projectWorkflow"] = cardReceipt
			payload["result"] = receipt
		}
	}
	cloudAgentBoundToolEventPayload(call.Function.Name, payload, len(raw))
	state.event(runID, kind, payload)
	state.Canonical.Messages = append(state.Canonical.Messages, map[string]any{"role": "tool", "tool_call_id": call.ID, "content": string(raw)})
	if err == nil {
		cloudAgentCompactSupersededReadResult(state, call)
	}
	// Pi 直接接收工具结果，不经过旧调度器；末项不是看图时也必须补送本批图片。
	if state.CallIndex+1 >= len(state.Calls) {
		cloudAgentFlushPendingImages(state)
	}
	state.CallIndex++
	state.Approval = nil
	return exhausted
}

const cloudAgentToolEventPayloadHeadroom = 8 << 10

// cloudAgentBoundToolEventPayload 保证 tool_completed/tool_failed 事件回执永远不会超过
// 单事件 128KiB 上限导致整轮检查点失败；完整结果已写入 Canonical.Messages 给模型消费。
func cloudAgentBoundToolEventPayload(toolName string, payload map[string]any, rawResultBytes int) {
	if payload == nil {
		return
	}
	limit := cloudAgentEventPayloadLimit - cloudAgentToolEventPayloadHeadroom
	if encoded, err := json.Marshal(payload); err == nil && len(encoded) <= limit {
		return
	}
	resultMap, _ := payload["result"].(map[string]any)
	if toolName == agenttool.ModelList && resultMap != nil {
		models := creationMaps(resultMap["models"])
		compactModels := make([]map[string]any, 0, len(models))
		for _, item := range models {
			compactModels = append(compactModels, map[string]any{
				"name":       item["name"],
				"capability": item["capability"],
				"selection":  item["selection"],
				"priceLabel": item["priceLabel"],
			})
		}
		payload["result"] = map[string]any{
			"source":            resultMap["source"],
			"modelCount":        len(models),
			"models":            compactModels,
			"truncatedForEvent": true,
			"resultBytes":       rawResultBytes,
		}
		if encoded, err := json.Marshal(payload); err == nil && len(encoded) <= limit {
			return
		}
	}
	receipt := map[string]any{"truncatedForEvent": true, "resultBytes": rawResultBytes}
	for _, key := range []string{"source", "snapshotHash", "mediaSnapshotHash", "totalNodes", "hasMore", "nextOffset", "canvasRevision", "modelCount"} {
		if value, exists := resultMap[key]; exists {
			receipt[key] = value
		}
	}
	payload["result"] = receipt
}

func cloudAgentMarkReadLoopNudge(state *cloudAgentRuntime, call cloudAgentCall, count int) {
	if state == nil || state.ReadLoopNudge {
		return
	}
	state.ReadLoopNudge = true
	state.ReadLoopToolName = call.Function.Name
	state.ReadLoopCount = max(1, count)
}

func cloudAgentApplyReadLoopNudge(canonical *canonicalAgentRequest, state *cloudAgentRuntime) {
	if state == nil || !state.ReadLoopNudge {
		return
	}
	toolName := state.ReadLoopToolName
	if toolName == "" {
		toolName = "只读工具"
	}
	canonical.Tools = cloudAgentToolsWithoutReadTools(canonical.Tools)
	// 提示只进入下一次模型输入，避免插入尚未收齐结果的工具批次或堆积历史。
	canonical.Messages = append(append([]map[string]any(nil), canonical.Messages...), cloudAgentRuntimeMessage(cloudAgentRuntimeContext{
		Kind:   cloudAgentContextReadLoop,
		Detail: fmt.Sprintf("%s 触发读取收敛（读取或回放计数 %d）；本次模型请求暂时不提供只读工具，运行状态仍为 running。", toolName, max(1, state.ReadLoopCount)),
	}))
}

// cloudAgentCompactSupersededReadResult bounds repeated snapshots without
// changing the transcript shape. A newer read with the same cache key makes an
// older canvas projection stale; keep the old tool message for provider pairing,
// but remove rereadable bodies while retaining hashes and execution facts.
func cloudAgentCompactSupersededReadResult(state *cloudAgentRuntime, current cloudAgentCall) {
	if state == nil || !cloudAgentReadToolCacheable(current.Function.Name) {
		return
	}
	if current.Function.Name != agenttool.CanvasGetState && current.Function.Name != agenttool.CanvasReadStoryboard && current.Function.Name != agenttool.PrevisSceneRead {
		return
	}
	currentKey := cloudAgentReadCacheKey(current)
	protected := make(map[string]bool, len(state.Calls))
	for _, call := range state.Calls {
		protected[call.ID] = true
	}
	callByID := make(map[string]cloudAgentCall)
	for _, message := range state.Canonical.Messages {
		if stringValue(message["role"]) != "assistant" {
			continue
		}
		for _, rawCall := range canonicalAgentToolCalls(message["tool_calls"]) {
			var call cloudAgentCall
			encoded, err := json.Marshal(rawCall)
			if err != nil || json.Unmarshal(encoded, &call) != nil || call.ID == "" {
				continue
			}
			callByID[call.ID] = call
		}
	}
	for _, message := range state.Canonical.Messages {
		if stringValue(message["role"]) != "tool" {
			continue
		}
		callID := stringValue(message["tool_call_id"])
		if callID == "" || callID == current.ID || protected[callID] {
			continue
		}
		prior, ok := callByID[callID]
		if !ok || prior.Function.Name != current.Function.Name || cloudAgentReadCacheKey(prior) != currentKey {
			continue
		}
		if compacted := cloudAgentCompactSupersededReadBody(stringValue(message["content"]), current.Function.Name); compacted != "" {
			message["content"] = compacted
		}
	}
}

func cloudAgentCompactSupersededReadBody(content, toolName string) string {
	var result map[string]any
	if content == "" || json.Unmarshal([]byte(content), &result) != nil {
		return ""
	}
	removed := false
	switch toolName {
	case agenttool.CanvasGetState:
		if nodes, ok := result["nodes"].([]any); ok {
			facts := make([]map[string]any, 0, len(nodes))
			for _, value := range nodes {
				node, ok := value.(map[string]any)
				if !ok {
					continue
				}
				fact := map[string]any{"nodeId": node["id"]}
				for _, key := range []string{"generation", "generationDraft", "outputReference"} {
					if value, exists := node[key]; exists {
						fact[key] = value
					}
				}
				if len(fact) > 1 {
					facts = append(facts, fact)
				}
			}
			if len(facts) > 0 {
				result["observedFacts"] = facts
			}
			delete(result, "nodes")
			removed = true
		}
		if _, exists := result["connections"]; exists {
			delete(result, "connections")
			removed = true
		}
	case agenttool.CanvasReadStoryboard:
		if _, exists := result["rows"]; exists {
			delete(result, "rows")
			removed = true
		}
	case agenttool.PrevisSceneRead:
		for _, key := range []string{"content", "shots", "scenes"} {
			if _, exists := result[key]; exists {
				delete(result, key)
				removed = true
			}
		}
	}
	if !removed {
		return ""
	}
	result["contextCompacted"] = true
	result["guidance"] = "较新的同参读取已替代这份旧快照；需要正文时重新读取，不要依据旧快照重复提交写入。"
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) >= len(content) {
		return ""
	}
	return string(encoded)
}

// cloudAgentReadResultInContext reports whether the full cached result is still
// present in the canonical transcript. Context compaction deliberately removes old
// tool bodies, so a replay must restore the body once instead of returning a receipt
// that refers to history the model can no longer see.
func cloudAgentReadResultInContext(state *cloudAgentRuntime, result json.RawMessage) bool {
	if state == nil || len(result) == 0 {
		return false
	}
	// Unit-level callers may exercise the cache helper without constructing a
	// transcript. The real runtime always has the first tool message here.
	if len(state.Canonical.Messages) == 0 {
		return true
	}
	want := string(result)
	for _, message := range state.Canonical.Messages {
		if stringValue(message["role"]) == "tool" && stringValue(message["content"]) == want {
			return true
		}
	}
	return false
}

// cloudAgentBatchableReadTool identifies read calls that are independent of
// each other and safe to execute from one model tool-call response. Keeping
// this list limited to the cacheable read contract is important: mutations,
// approvals, user questions, media and vision calls remain ordered state
// transitions and must each retain their existing semantics.
func cloudAgentBatchableReadTool(name string) bool {
	return cloudAgentReadToolReadOnly(name)
}

func cloudAgentInvalidateReadCache(state *cloudAgentRuntime) {
	if state == nil {
		return
	}
	// Canvas writes invalidate only canvas projections. Skill documents,
	// profile preferences, and the model catalog do not change when a canvas is
	// edited, so retaining them avoids re-reading large unrelated tool results.
	for key := range state.ToolReadResults {
		if strings.HasPrefix(key, "canvas_get_state:") || strings.HasPrefix(key, "canvas_read_storyboard:") || strings.HasPrefix(key, "admin_channel_read:") {
			delete(state.ToolReadResults, key)
			delete(state.ToolReadReplays, key)
		}
	}
}

// advanceCloudAgentReadBatch executes consecutive independent reads from the
// same model response before returning to the scheduler. The previous path
// checkpointed after every read, which turned one parallel tool-call response
// into N scheduler/database transitions. Results still get one tool message
// per call, in the original order, so every provider contract remains valid.
func (s *Service) advanceCloudAgentReadBatch(run *model.CloudAgentExecution, state *cloudAgentRuntime) (bool, error) {
	if run == nil || state == nil || (run.Status != "running" && run.Status != "queued") {
		return true, nil
	}
	if state.CallIndex < 0 || state.CallIndex >= len(state.Calls) {
		return false, nil
	}
	type outcome struct {
		call   cloudAgentCall
		result any
		err    error
	}
	outcomes := make([]outcome, 0, len(state.Calls)-state.CallIndex)
	// Reads are collected before one checkpoint write. During collection, their
	// successful receipts are not in Canonical.Messages yet, so the regular cache
	// layer cannot see that an earlier call in this same batch already returned
	// the full body. Track those keys here to avoid appending the same large result
	// repeatedly when a model emits duplicate parallel reads.
	batchReadResults := make(map[string]bool, len(state.Calls)-state.CallIndex)
	for index := state.CallIndex; index < len(state.Calls); index++ {
		call := state.Calls[index]
		if !cloudAgentBatchableReadTool(call.Function.Name) || !cloudAgentToolAllowed(state.Request, call.Function.Name) {
			break
		}
		call = s.cloudAgentRefreshStepSnapshotHash(run, state, call)
		state.Calls[index] = call
		if call.Function.Name == agenttool.SkillReadFile || call.Function.Name == agenttool.ModelList {
			state.RuntimeRunID = run.ID
		}
		result, err := cloudAgentReadToolCached(s.repo, run.UserID, state, call, s)
		if err == nil {
			cacheKey := cloudAgentReadCacheKeyForState(s.repo, run.UserID, state, call)
			if batchReadResults[cacheKey] {
				// The first receipt will be appended before this one in the same
				// checkpoint transaction, so this acknowledgement is truthful even
				// though the canonical transcript has not been updated yet.
				result = map[string]any{
					"cacheReplay": true,
					"replayCount": state.ToolReadReplays[cacheKey],
					"message":     "该只读结果已在本批工具调用的前序结果中，请直接使用已有结果，不要再次读取",
				}
			} else {
				batchReadResults[cacheKey] = true
			}
		}
		outcomes = append(outcomes, outcome{call: call, result: result, err: err})
		var loopErr *cloudAgentReadLoopError
		if errors.As(err, &loopErr) {
			break
		}
	}
	if len(outcomes) == 0 {
		return false, nil
	}

	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	err := s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		for _, item := range outcomes {
			var readLoopErr *cloudAgentReadLoopError
			if errors.As(item.err, &readLoopErr) {
				// 只收敛触发护栏的读取；同批剩余调用仍由调度器处理，不能吞掉写操作。
				cloudAgentToolResult(current.ID, state, item.call, map[string]any{
					"readLoopGuard": true,
					"message":       "重复只读调用已软收敛，请使用已有结果继续；运行仍可继续",
				}, nil)
				cloudAgentMarkReadLoopNudge(state, item.call, readLoopErr.Count)
				break
			}
			cloudAgentRecordToolResult(current, state, item.call, item.result, item.err)
		}
		if state.ReadLoopNudge && len(outcomes) > 0 {
			state.event(run.ID, "read_loop_guard", map[string]any{
				"text":     "重复只读调用已软收敛，运行继续",
				"toolName": state.ReadLoopToolName, "readCount": state.ReadLoopCount,
			})
		}
		return cloudAgentSave(current, state)
	})
	return true, err
}

func (s *Service) advanceCloudAgentTool(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	if run == nil || state == nil || (run.Status != "running" && run.Status != "queued") {
		return nil
	}
	if state.CallIndex < 0 || state.CallIndex >= len(state.Calls) {
		return s.failCloudAgent(run, state, "Agent 工具调用状态无效，本轮已停止")
	}
	if err := s.RequireSkillAccess(run.UserID); err != nil {
		return err
	}
	if err := s.refreshCloudAgentRoleAuthorization(run.UserID, state); err != nil {
		return err
	}
	call := state.Calls[state.CallIndex]
	if err := cloudAgentRequireSkillToolAccess(s.repo, run.UserID, call.Function.Name, s); err != nil {
		return err
	}
	call = s.cloudAgentRefreshStepSnapshotHash(run, state, call)
	state.Calls[state.CallIndex] = call
	if state.Approval != nil && state.Approval.Decision == "" {
		return nil
	}
	if state.Approval != nil && state.Approval.Decision != "" && state.Approval.CallHash != "" && state.Approval.CallHash != cloudAgentApprovalCallHash(call) {
		return s.terminateCloudAgent(run, "审批内容与待执行操作不一致，本轮已停止")
	}
	allowed := cloudAgentToolAllowed(state.Request, call.Function.Name)
	binding, _ := cloudAgentRegistry().Lookup(call.Function.Name)
	toolPolicy := agenttool.Of(call.Function.Name)
	// 媒体工具在所有模式下都进入审批；其他写入只在 request_approval 下审批。
	if allowed && toolPolicy.ApprovalRequired(state.Request.PermissionMode) && state.Approval == nil {
		return s.requestCloudAgentToolApproval(run, state, call, binding)
	}
	if allowed && call.Function.Name == agenttool.PlanUpdate && cloudAgentPlanRequiresFirstApproval(state, call) {
		if preview, ok := cloudAgentPlanApprovalPreview(call); ok {
			return s.requestCloudAgentPlanApproval(run, state, call, preview)
		}
	}
	if allowed && call.Function.Name == agenttool.GenerateMediaBatch && state.Approval != nil && state.Approval.Decision == "approve" {
		return s.startCloudAgentMediaBatch(run, state, call)
	}
	if allowed && cloudAgentMediaTool(call.Function.Name) && state.Approval != nil && state.Approval.Decision == "approve" {
		return s.advanceCloudAgentMedia(run, state, cloudAgentMediaCall(call))
	}
	if allowed && call.Function.Name == agenttool.MediaBatchControl {
		return s.advanceCloudAgentMediaBatchControl(run, state, call)
	}
	return s.executeCloudAgentTool(run, state, call, allowed, binding, toolPolicy)
}

func (s *Service) requestCloudAgentToolApproval(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, binding agenttool.Binding[cloudAgentToolHandler]) error {
	if call.Function.Name == agenttool.GenerateMediaBatch {
		return s.requestCloudAgentMediaBatchApproval(run, state, call)
	}
	var plan *cloudAgentMediaPlan
	var modelName string
	var mediaRequest CreateTaskRequest
	var preparedTask *model.Task
	var mediaPreparation *creationTaskPreparation
	policy, err := s.RuntimePolicy()
	if err != nil {
		return s.terminateCloudAgent(run, "Agent 运行策略不可用，本轮已停止")
	}
	if cloudAgentMediaTool(call.Function.Name) {
		mediaCall := cloudAgentMediaCall(call)
		req, prepared, err := s.prepareCloudAgentMedia(run, state, mediaCall)
		if err != nil {
			return s.cloudAgentMediaError(run, state, "admission", false, false, err)
		}
		mediaRequest, plan = req, prepared
		// A durable auto checkpoint already contains the exact admitted input and
		// quote. Reusing it avoids a second dry admission after a worker restart.
		if plan.Prepared == nil {
			preparedTask, mediaPreparation, err = s.admitPendingCloudAgentMedia(run, state, &req, prepared)
			if err != nil {
				return s.cloudAgentMediaError(run, state, "admission", false, false, err)
			}
			mediaRequest, plan = req, prepared
		}
		modelName, err = s.cloudAgentMediaModelName(plan.Args)
		if err != nil {
			return s.cloudAgentMediaError(run, state, "admission", false, false, err)
		}
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		return s.applyCloudAgentToolApproval(run, current, state, call, binding, policy, plan, modelName, mediaRequest, preparedTask, mediaPreparation, repo)
	})
}

func (s *Service) admitPendingCloudAgentMedia(run *model.CloudAgentExecution, state *cloudAgentRuntime, req *CreateTaskRequest, plan *cloudAgentMediaPlan) (*model.Task, *creationTaskPreparation, error) {
	// Dry admission validates the selected model and prompt limits without a task or charge.
	mediaPreparation := &creationTaskPreparation{}
	req.creationPrepare = mediaPreparation
	preparedTask, err := s.CreateTask(run.UserID, *req)
	if err != nil {
		return nil, nil, err
	}
	// Resolve model-owned defaults once during the dry admission. Both the
	// eventual task and the canvas draft must use this exact resolved input;
	// otherwise auto mode reports a false tool failure for omitted size or
	// duration and makes the model spend another turn repairing its own call.
	if err := applyCloudAgentResolvedMediaDefaults(req, plan, preparedTask); err != nil {
		return nil, nil, err
	}
	if err := validateCloudAgentMediaBudget(plan.Args, state); err != nil {
		return nil, nil, err
	}
	return preparedTask, mediaPreparation, nil
}

func (s *Service) applyCloudAgentToolApproval(run *model.CloudAgentExecution, current *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, binding agenttool.Binding[cloudAgentToolHandler], policy RuntimePolicySetting, plan *cloudAgentMediaPlan, modelName string, mediaRequest CreateTaskRequest, preparedTask *model.Task, mediaPreparation *creationTaskPreparation, repo *repository.Repository) error {
	var preview cloudAgentApprovalPreview
	var preparedMedia *cloudAgentPreparedMedia
	if plan != nil {
		var err error
		preview, preparedMedia, call, err = s.prepareCloudAgentApprovalPlan(run, state, call, plan, modelName, mediaRequest, preparedTask, mediaPreparation, policy, repo)
		if err != nil {
			return err
		}
		state.Calls[state.CallIndex] = call
	} else {
		var mutationErr error
		preview, mutationErr = previewCloudAgentToolApproval(repo, run.UserID, state.Request.PageContext, state.Request.CanvasID, call, binding, s)
		if mutationErr != nil {
			var argumentErr *cloudAgentArgumentError
			if errors.As(mutationErr, &argumentErr) {
				cloudAgentRecordToolResult(current, state, call, nil, mutationErr)
				return cloudAgentSave(current, state)
			}
			var appErr *AppError
			if errors.As(mutationErr, &appErr) && appErr != nil {
				return failCloudAgentAdmission(current, state, run.ID, mutationErr)
			}
			return mutationErr
		}
	}
	state.Approval = &cloudAgentApproval{ID: fmt.Sprintf("%s-%d-%d", run.ID, state.Step, state.CallIndex), Call: call, CallHash: cloudAgentApprovalCallHash(call), Preview: preview, ModelName: modelName, Prepared: preparedMedia}
	if preparedMedia != nil {
		if err := pinCloudAgentPreparedMedia(repo, run.UserID, run.ID, state.Approval.ID, preparedMedia); err != nil {
			return err
		}
	}
	// 走到这里说明模型已在回应上一条恢复提示词；新卡片要清掉它，批准后才会写入本次调用的结果，
	// 否则同一轮第二次及以后的审批都会把上一次的结果再发给模型。
	state.PiResumePrompt = ""
	current.Status = "waiting_approval"
	state.event(run.ID, "approval_requested", map[string]any{"approvalId": state.Approval.ID, "callId": call.ID, "toolName": call.Function.Name, "modelName": modelName, "arguments": json.RawMessage(call.Function.Arguments), "preview": preview, "prepared": preparedMedia.publicView(), "text": preview.Description})
	return cloudAgentSave(current, state)
}

func (s *Service) prepareCloudAgentApprovalPlan(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, plan *cloudAgentMediaPlan, modelName string, mediaRequest CreateTaskRequest, preparedTask *model.Task, mediaPreparation *creationTaskPreparation, policy RuntimePolicySetting, repo *repository.Repository) (cloudAgentApprovalPreview, *cloudAgentPreparedMedia, cloudAgentCall, error) {
	if plan.Prepared != nil && (mediaPreparation == nil || mediaPreparation.Order == nil || preparedTask == nil) {
		return cloudAgentApprovalPreview{}, nil, call, creationConflict("自动准备态已过期或不完整，请重新申请生成")
	}
	if err := createCloudAgentMediaNode(repo, run.UserID, state.Request.CanvasID, plan, nil, policy, cloudAgentCanvasEventRecorder(run.ID, state)); err != nil {
		return cloudAgentApprovalPreview{}, nil, call, err
	}
	canvas, err := repo.CanvasProjectForUser(run.UserID, state.Request.CanvasID)
	if err != nil {
		return cloudAgentApprovalPreview{}, nil, call, err
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		return cloudAgentApprovalPreview{}, nil, call, err
	}
	plan.Args.SnapshotHash = cloudAgentMediaContentHash(doc)
	raw, err := json.Marshal(plan.Args)
	if err != nil {
		return cloudAgentApprovalPreview{}, nil, call, err
	}
	call.Function.Arguments = string(raw)
	preview := cloudAgentMediaApprovalPreview(plan, modelName)
	preparedMedia, err := prepareCloudAgentMediaApproval(repo, run.UserID, doc, plan, mediaRequest, preparedTask, mediaPreparation.Order)
	if err != nil {
		return cloudAgentApprovalPreview{}, nil, call, err
	}
	return preview, preparedMedia, call, nil
}

func previewCloudAgentToolApproval(repo *repository.Repository, userID string, pageContext *CloudAgentPageContext, canvasID string, call cloudAgentCall, binding agenttool.Binding[cloudAgentToolHandler], service *Service) (cloudAgentApprovalPreview, error) {
	if binding.Handler.Preview == nil && binding.Handler.PagePreview == nil {
		return cloudAgentApprovalPreview{}, BadAuthRequest("工具缺少审批预演入口")
	}
	if binding.Handler.PagePreview != nil {
		return binding.Handler.PagePreview(repo, userID, pageContext, call, service)
	}
	return binding.Handler.Preview(repo, userID, canvasID, call)
}

func (s *Service) requestCloudAgentPlanApproval(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, preview cloudAgentApprovalPreview) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		approvalID := fmt.Sprintf("%s-%d-%d", run.ID, state.Step, state.CallIndex)
		state.Approval = &cloudAgentApproval{ID: approvalID, Call: call, CallHash: cloudAgentApprovalCallHash(call), Preview: preview}
		state.PiResumePrompt = ""
		current.Status = "waiting_approval"
		state.event(run.ID, "approval_requested", map[string]any{"approvalId": approvalID, "toolName": call.Function.Name, "arguments": json.RawMessage(call.Function.Arguments), "preview": preview, "text": preview.Description})
		return cloudAgentSave(current, state)
	})
}

func (s *Service) executeCloudAgentTool(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool, binding agenttool.Binding[cloudAgentToolHandler], toolPolicy agenttool.Policy) error {
	policy, err := s.RuntimePolicy()
	if err != nil {
		return s.terminateCloudAgent(run, "Agent 运行策略不可用，本轮已停止")
	}
	inspectionResult, inspectionErr := s.cloudAgentToolInspection(run, state, call, allowed, binding)
	skillResult, skillErr := s.cloudAgentToolOutsideTransaction(run, state, call, allowed, toolPolicy)
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	channelChanged := false
	checkpointErr := s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		return s.applyCloudAgentToolExecution(run, current, state, call, allowed, binding, toolPolicy, policy, inspectionResult, inspectionErr, skillResult, skillErr, &channelChanged, repo)
	})
	if checkpointErr == nil && channelChanged {
		s.invalidateRouteCatalog()
	}
	return checkpointErr
}

func (s *Service) cloudAgentToolInspection(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool, binding agenttool.Binding[cloudAgentToolHandler]) (any, error) {
	// 看图的资源与能力校验在写事务外完成；真实图片只在模型任务执行时读取。
	if !allowed || binding.Handler.Pipeline != cloudAgentToolVision {
		return nil, nil
	}
	result, err := s.prepareCloudAgentImageInspection(run.UserID, state.Request.CanvasID, state, call)
	if errors.Is(err, errCloudAgentImageInspectionBudget) {
		err = &cloudAgentReadLoopError{
			ToolName:   agenttool.CanvasInspectImage,
			Count:      state.cloudAgentImageInspectionCalls() + 1,
			Budget:     true,
			ReasonCode: "vision_read_budget_exceeded",
		}
	}
	return result, err
}

func (s *Service) cloudAgentToolOutsideTransaction(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool, toolPolicy agenttool.Policy) (any, error) {
	// Service-backed reads may open resources or use domain repositories.
	// Read before the checkpoint transaction to avoid nested DB reads on SQLite
	// and holding the write transaction open during storage IO.
	if !allowed || !toolPolicy.OutsideTransaction {
		return nil, nil
	}
	state.RuntimeRunID = run.ID
	if !toolPolicy.ReadOnly() {
		return cloudAgentReadTool(s.repo, run.UserID, state, call, s)
	}
	// 技能文件和模型目录都是稳定的只读结果。统一走检查点缓存，
	// 使重复调用不会再次访问文件系统/数据库，也不会把大结果重复
	// 写入后续模型上下文。
	return cloudAgentReadToolCached(s.repo, run.UserID, state, call, s)
}

func (s *Service) applyCloudAgentToolExecution(run *model.CloudAgentExecution, current *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool, binding agenttool.Binding[cloudAgentToolHandler], toolPolicy agenttool.Policy, policy RuntimePolicySetting, inspectionResult any, inspectionErr error, skillResult any, skillErr error, channelChanged *bool, repo *repository.Repository) error {
	result, toolErr, changed := s.cloudAgentExecuteToolSwitch(run, state, call, allowed, binding, toolPolicy, policy, inspectionResult, inspectionErr, skillResult, skillErr, repo)
	*channelChanged = changed
	if toolErr == nil && cloudAgentWrite(call.Function.Name) {
		// A successful canvas mutation changes the read model. Do not replay a
		// pre-mutation canvas snapshot later in the same Agent run.
		cloudAgentInvalidateReadCache(state)
	}
	var readLoopErr *cloudAgentReadLoopError
	if errors.As(toolErr, &readLoopErr) {
		cloudAgentRecordToolResult(current, state, call, map[string]any{
			"readLoopGuard": true,
			"message":       "重复只读调用已软收敛，请使用已有结果继续；运行仍可继续",
		}, nil)
		cloudAgentMarkReadLoopNudge(state, call, readLoopErr.Count)
		state.event(run.ID, "read_loop_guard", map[string]any{
			"text":     "重复只读调用已软收敛，运行继续",
			"toolName": call.Function.Name, "readCount": readLoopErr.Count,
		})
		return cloudAgentSave(current, state)
	}
	if call.Function.Name == agenttool.PlanUpdate && toolErr == nil {
		state.event(run.ID, "plan_updated", map[string]any{"items": state.Plan, "pendingTitles": cloudAgentPendingPlanItems(state.Plan)})
	}
	if call.Function.Name == agenttool.AskUser && toolErr == nil {
		return finishCloudAgentAskUser(run, current, state, call, result)
	}
	cloudAgentRecordToolResult(current, state, call, result, toolErr)
	cloudAgentApplyPageObservation(run, current, state, call, result, toolErr)
	if state.ReadLoopNudge {
		state.event(run.ID, "read_loop_guard", map[string]any{
			"text":     "重复只读调用已软收敛，运行继续",
			"toolName": state.ReadLoopToolName, "readCount": state.ReadLoopCount,
		})
	}
	return cloudAgentSave(current, state)
}

func (s *Service) cloudAgentExecuteToolSwitch(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool, binding agenttool.Binding[cloudAgentToolHandler], toolPolicy agenttool.Policy, policy RuntimePolicySetting, inspectionResult any, inspectionErr error, skillResult any, skillErr error, repo *repository.Repository) (any, error, bool) {
	var result any
	var toolErr error
	channelChanged := false
	switch {
	case !allowed:
		// 幻觉出来的工具名与"真被权限挡住"要分开反馈：前者模型根本不该发这个调用，
		// 后者是授权边界问题。两者仍然一律拒绝，只是给模型的下一步更明确。
		if !cloudAgentPlatformToolNames()[call.Function.Name] {
			toolErr = BadAuthRequest("模型调用了不存在的工具「" + truncateRunes(call.Function.Name, 60) + "」，本轮已拒绝；请只使用本轮工具表里列出的工具")
		} else {
			toolErr = BadAuthRequest("工具未获本轮权限授权")
		}
	case toolPolicy.OutsideTransaction:
		// Network and other external side effects must never run while the
		// checkpoint transaction is open. MCP uses its Read-shaped executor
		// above to perform durable admission and receipt claiming first.
		result, toolErr = skillResult, skillErr
	case binding.Handler.Pipeline == cloudAgentToolVision:
		result, toolErr = inspectionResult, inspectionErr
		if toolErr == nil && inspectionResult != nil {
			if _, inspections, ok := cloudAgentImageInspectionResult(inspectionResult); ok {
				for _, inspection := range inspections {
					state.markCanvasImageInspection(stringValue(inspection.Receipt["nodeId"]), strings.TrimSpace(inspection.ImageURL) != "")
					if inspection.CacheKey != "" {
						if state.ImageInspectionReads == nil {
							state.ImageInspectionReads = map[string]int{}
						}
						state.ImageInspectionReads[inspection.CacheKey]++
					}
				}
			}
		}
	case binding.Handler.PageWrite != nil:
		if toolPolicy.RequiresWorkspace || toolPolicy.RequiresWorkspaceAdmin {
			toolErr = authorizeAgentWorkspaceSource(repo, run.UserID, state.Request)
		}
		if toolErr == nil {
			result, toolErr = binding.Handler.PageWrite(repo, run.UserID, state.Request.PageContext, call, s)
		}
		channelChanged = toolErr == nil && call.Function.Name == agenttool.AdminChannelUpdate
	case binding.Handler.Write != nil:
		result, toolErr = binding.Handler.Write(repo, run.UserID, state.Request.CanvasID, call, policy, cloudAgentCanvasEventRecorder(run.ID, state))
	default:
		result, toolErr = cloudAgentReadToolCached(repo, run.UserID, state, call)
	}
	return result, toolErr, channelChanged
}

func finishCloudAgentAskUser(run *model.CloudAgentExecution, current *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, result any) error {
	payload, _ := result.(map[string]any)
	if payload["phase"] == "question" {
		state.event(run.ID, "user_question", payload)
		cloudAgentRecordToolResult(current, state, call, result, nil)
		skipRemainingCloudAgentCalls(run.ID, state)
		current.Status = "completed"
		return cloudAgentSave(current, state)
	}
	// The server-side round limit turns further questions into a normal
	// tool result so the model must continue with safe defaults.
	cloudAgentRecordToolResult(current, state, call, result, nil)
	return cloudAgentSave(current, state)
}

func cloudAgentApplyPageObservation(run *model.CloudAgentExecution, current *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, result any, toolErr error) {
	if toolErr == nil && cloudAgentPageObservationRequired(call, result) {
		state.PendingPageObservation = &cloudAgentPageObservation{
			CallID:      call.ID,
			Tool:        call.Function.Name,
			RequestedAt: time.Now(),
		}
		current.Status = "waiting_user"
		state.event(run.ID, "page_observation_requested", map[string]any{
			"toolName": call.Function.Name,
			"callId":   call.ID,
			"text":     "等待浏览器回传页面结果",
		})
	}
}
