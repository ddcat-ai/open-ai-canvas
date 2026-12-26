// 画布 Agent 的媒体生成：提交任务、等待结果、处理审批。
//
// 涉及扣费的 generate_media 必须先经用户审批（DecideCloudAgentApproval），
// 审批通过后才真正创建任务；用户直接在节点上生成时审批会被关闭为 superseded_by_node。

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// image_layer_split deliberately reuses the canonical media admission path.
// Keeping the alias at this boundary preserves one approval, billing and
// write-back implementation while exposing a task-specific Agent affordance.
func cloudAgentMediaCall(call cloudAgentCall) cloudAgentCall {
	if call.Function.Name != "image_layer_split" {
		return call
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err == nil {
		args["mode"] = "image"
		if raw, err := json.Marshal(args); err == nil {
			call.Function.Arguments = string(raw)
		}
	}
	return call
}

func (s *Service) enqueueCloudAgentTask(run *model.CloudAgentExecution, state *cloudAgentRuntime, req CreateTaskRequest, media *cloudAgentMediaPlan) error {
	remaining, err := s.cloudAgentRemainingBudget(run, state)
	if err != nil {
		return err
	}
	if remaining < 0 {
		return s.failCloudAgent(run, state, "Agent 累计预算已耗尽")
	}
	prepared, approvalID, generationID, handled, err := s.prepareCloudAgentMediaAdmission(run, state, &req, media)
	if handled || err != nil {
		return err
	}
	task, prepare, err := s.createCloudAgentTask(run, state, &req, media, remaining, approvalID, generationID)
	if err != nil {
		if media != nil {
			return s.cloudAgentMediaError(run, state, "admission", false, false, err)
		}
		return s.failCloudAgent(run, state, cloudAgentSafeToolError(err))
	}
	if err := s.finalizeCloudAgentTaskInput(run, state, &req, task, media, prepared); err != nil {
		return s.cloudAgentAdmissionError(run, state, media, err)
	}
	if prepare.Order != nil {
		task.BillingOrderID = prepare.Order.ID
	}
	policy, err := s.RuntimePolicy()
	if err != nil {
		return s.cloudAgentAdmissionError(run, state, media, err)
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	err = s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		if err := s.applyCloudAgentTaskAdmission(repo, run, state, req, media, prepared, task, prepare, policy, approvalID); err != nil {
			return err
		}
		return cloudAgentSave(current, state)
	})
	return s.handleCloudAgentTaskMutationError(run, media, err)
}

func (s *Service) cloudAgentRemainingBudget(run *model.CloudAgentExecution, state *cloudAgentRuntime) (int64, error) {
	orders, err := s.repo.BillingOrdersByTaskIDs(run.UserID, state.TaskIDs)
	if err != nil {
		return 0, err
	}
	remaining := int64(math.Floor(state.Request.Budget.MaxCredits * float64(CreditScale)))
	for _, order := range orders {
		remaining -= order.AmountMicrocredits
	}
	return remaining, nil
}

func (s *Service) cloudAgentAdmissionError(run *model.CloudAgentExecution, state *cloudAgentRuntime, media *cloudAgentMediaPlan, err error) error {
	if media != nil {
		return s.cloudAgentMediaError(run, state, "admission", false, false, err)
	}
	return err
}

func (s *Service) prepareCloudAgentMediaAdmission(run *model.CloudAgentExecution, state *cloudAgentRuntime, req *CreateTaskRequest, media *cloudAgentMediaPlan) (*cloudAgentPreparedMedia, string, string, bool, error) {
	if media == nil {
		return nil, "", "", false, nil
	}
	prepared := media.Prepared
	if prepared == nil && state.Approval != nil {
		prepared = state.Approval.Prepared
	}
	approvalID := ""
	if prepared != nil && state.Approval != nil && state.Approval.Prepared != nil &&
		(prepared == state.Approval.Prepared || (prepared.GenerationID != "" && prepared.GenerationID == state.Approval.Prepared.GenerationID)) {
		approvalID = state.Approval.ID
	}
	if prepared == nil {
		return nil, "", "", true, s.cloudAgentMediaError(run, state, "admission", false, false, creationConflict("缺少已批准的生成准备态，请重新申请审批；未提交任务"))
	}
	refs, err := cloudAgentPreparedReferences(s.repo, run.UserID, prepared)
	if err != nil {
		return nil, "", "", true, s.cloudAgentMediaError(run, state, "admission", false, false, err)
	}
	if req.Input == nil {
		req.Input = map[string]any{}
	}
	for _, field := range []string{"referenceImages", "referenceVideos", "referenceAudios"} {
		delete(req.Input, field)
	}
	for field, value := range refs {
		req.Input[field] = value
	}
	return prepared, approvalID, prepared.GenerationID, false, nil
}

func (s *Service) createCloudAgentTask(run *model.CloudAgentExecution, state *cloudAgentRuntime, req *CreateTaskRequest, media *cloudAgentMediaPlan, remaining int64, approvalID, generationID string) (*model.Task, *creationTaskPreparation, error) {
	prepare := &creationTaskPreparation{}
	req.admission = &taskAdmission{ID: cloudAgentID(run.UserID, fmt.Sprintf("%s:task:%d", run.ID, len(state.TaskIDs))), MaxCharge: remaining, AgentRunID: run.ID, GenerationID: generationID, ApprovalID: approvalID}
	req.creationPrepare = prepare
	task, err := s.CreateTask(run.UserID, *req)
	// Token 计费的模型步若仅因保守预估的 maxOutputTokens（如 16k）超出剩余积分被拒，
	// 逐档收紧本步 maxOutputTokens 适配剩余预算，避免已执行完任务的收尾回复被误杀。
	if err != nil && media == nil && req.Operation == cloudAgentStepOperation && strings.Contains(err.Error(), "超过本轮 Agent 积分上限") {
		currentMax := maxOutputTokens(req.Input)
		for _, capped := range []int64{4096, 2048, 1024, 512} {
			if currentMax > 0 && capped >= currentMax {
				continue
			}
			textOptions, _ := req.Input["textOptions"].(map[string]any)
			if textOptions == nil {
				textOptions = map[string]any{}
				req.Input["textOptions"] = textOptions
			}
			textOptions["maxOutputTokens"] = capped
			prepare = &creationTaskPreparation{}
			req.creationPrepare = prepare
			task, err = s.CreateTask(run.UserID, *req)
			if err == nil || !strings.Contains(err.Error(), "超过本轮 Agent 积分上限") {
				break
			}
		}
	}
	return task, prepare, err
}

func (s *Service) finalizeCloudAgentTaskInput(run *model.CloudAgentExecution, state *cloudAgentRuntime, req *CreateTaskRequest, task *model.Task, media *cloudAgentMediaPlan, prepared *cloudAgentPreparedMedia) error {
	var input map[string]any
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return err
	}
	if media != nil {
		requested, _ := req.Input["config"].(map[string]any)
		if cloudAgentPreparedSpecUnchanged(prepared, task) {
			// 解析结果与批准时固定的 ResolvedHash 一致，说明提交的规格就是用户批准的规格。
			// 此时再逐字段比较，比的只是"批准参数→任务配置"的二次换算，换算不对称就会误报，
			// 让模型重新申请、用户重复审批。哈希未覆盖的参考图同步开关仍单独核对。
			requested = map[string]any{"videoArkPrivateAssetUpload": requested["videoArkPrivateAssetUpload"]}
		}
		if err := validateCloudAgentResolvedMediaOptions(requested, input); err != nil {
			return err
		}
	}
	if err := s.protectTaskSecrets(input); err != nil {
		return err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	task.InputJSON = string(raw)
	return nil
}

func (s *Service) applyCloudAgentTaskAdmission(repo *repository.Repository, run *model.CloudAgentExecution, state *cloudAgentRuntime, req CreateTaskRequest, media *cloudAgentMediaPlan, prepared *cloudAgentPreparedMedia, task *model.Task, prepare *creationTaskPreparation, policy RuntimePolicySetting, approvalID string) error {
	if media != nil {
		canvas, err := repo.CanvasProjectForUser(run.UserID, state.Request.CanvasID)
		if err != nil {
			return err
		}
		doc, err := creationDocument(canvas.PayloadJSON)
		if err != nil {
			return err
		}
		if err := validateCloudAgentPreparedAdmission(repo, run.UserID, prepared, task, prepare.Order, doc, media.Args); err != nil {
			return err
		}
		if err := createCloudAgentMediaNode(repo, run.UserID, state.Request.CanvasID, media, task, policy, cloudAgentCanvasEventRecorder(run.ID, state)); err != nil {
			return err
		}
	}
	if err := s.createTaskWithStorageQuotaLocked(repo, task, prepare.Order, policy); err != nil {
		return err
	}
	if media != nil && prepared != nil {
		if err := transferCloudAgentPreparedLeases(repo, run, prepared, approvalID, task.ID); err != nil {
			return err
		}
	}
	if media != nil {
		// The prepared auto admission is single-use. Once the billed task and
		// draft node are committed, a later retry must observe the task state,
		// not reuse the old quote or create a second task.
		state.AutoPreparedMedia = nil
		state.AutoPreparedCallHash = ""
	}
	state.TaskIDs = append(state.TaskIDs, task.ID)
	if media != nil {
		state.MediaTaskID = task.ID
		state.Generations++
		state.VideoSeconds += media.Args.Duration
		toolName := "generate_media"
		if state.CallIndex >= 0 && state.CallIndex < len(state.Calls) && state.Calls[state.CallIndex].Function.Name != "" {
			toolName = state.Calls[state.CallIndex].Function.Name
		}
		state.event(run.ID, "generation_task_created", map[string]any{"toolName": toolName, "taskId": task.ID, "nodeId": media.Args.NodeID, "title": media.Args.Title, "mode": media.Args.Mode, "canvasId": state.Request.CanvasID, "referenceNodeIds": media.Args.ReferenceNodeIDs, "text": "媒体节点与引用连线已创建，生成任务已提交"})
	} else {
		state.ActiveTaskID = task.ID
		// 压缩调用不是本轮的一步：压完还要用压缩后的上下文继续步进，步数不该被它占掉。
		if state.ContextCompaction != nil && req.Operation == cloudAgentContextCompactionOperation {
			state.ContextCompaction.Status = "running"
		} else {
			state.Step++
		}
	}
	return nil
}

func transferCloudAgentPreparedLeases(repo *repository.Repository, run *model.CloudAgentExecution, prepared *cloudAgentPreparedMedia, approvalID, taskID string) error {
	if approvalID != "" {
		return repo.TransferCloudAgentResourceLeases(run.UserID, approvalID, "task:"+taskID, taskID, prepared.Quote.ExpiresAt)
	}
	// Auto execution has no approval owner to transfer from. Attach the
	// resource lease directly to the billed task before it can run.
	ids := make([]string, 0, len(prepared.ResourceSignatures))
	for id := range prepared.ResourceSignatures {
		ids = append(ids, id)
	}
	return repo.UpsertCloudAgentResourceLeases(run.UserID, run.ID, "task:"+taskID, ids, prepared.Quote.ExpiresAt)
}

func (s *Service) handleCloudAgentTaskMutationError(run *model.CloudAgentExecution, media *cloudAgentMediaPlan, err error) error {
	if err != nil && media != nil {
		// Rollback may have happened after checkpoint edits. Reload before recording
		// a tool failure; never turn a stale worker revision into a second result.
		latest, readErr := s.repo.CloudAgent(run.UserID, run.ID)
		if readErr != nil || latest.Revision != run.Revision {
			return err
		}
		fresh, decodeErr := cloudAgentDecode(latest)
		if decodeErr != nil {
			return decodeErr
		}
		return s.cloudAgentMediaError(latest, &fresh, "admission", false, false, err)
	}
	return err
}

func cloudAgentMediaAdmissionFailureMessage(err error) string {
	const generic = "工具执行失败，请检查输入或稍后重试"
	if detail := cloudAgentSafeToolError(err); detail != "" && detail != generic {
		return "媒体生成未通过准入：" + detail + "；未提交生成任务，请修正后重新发起"
	}
	return "媒体生成未通过准入，未提交生成任务；请检查模型、能力和预算后重新发起"
}

func (s *Service) cloudAgentMediaError(run *model.CloudAgentExecution, state *cloudAgentRuntime, phase string, submitted, terminal bool, err error) error {
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		if state.CallIndex < 0 || state.CallIndex >= len(state.Calls) {
			current.Status = "failed"
			state.event(run.ID, "run_failed", map[string]any{"text": "Agent 媒体调用状态无效，本轮已停止"})
			return cloudAgentSave(current, state)
		}
		if phase == "admission" && !submitted {
			// 工具结果里的原因会脱敏；原始原因只进服务端日志，排查准入失败时以它为准。
			log.Printf("[Agent] media admission rejected run=%s: %v", run.ID, err)
			err = cloudAgentWrapMediaAdmissionError(err)
		}
		toolName := state.Calls[state.CallIndex].Function.Name
		cloudAgentRecordToolResult(current, state, state.Calls[state.CallIndex], map[string]any{"phase": phase, "taskSubmitted": submitted}, err)
		// Any admission failure advances the call into the repair path. Do not let
		// a prepared quote from the failed attempt leak into the corrected call.
		state.AutoPreparedMedia = nil
		state.AutoPreparedCallHash = ""
		if submitted {
			state.MediaTaskID = ""
		}
		// Only explicitly typed argument errors, stale canvas snapshots and known
		// transient admission failures may continue into another model turn. A
		// transient failure is safe here because no billable task was submitted.
		continueAfterAdmissionError := false
		if phase == "admission" && !submitted {
			var argumentErr *cloudAgentArgumentError
			continueAfterAdmissionError = errors.As(err, &argumentErr)
			var admissionErr *cloudAgentMediaAdmissionError
			if errors.As(err, &admissionErr) && (admissionErr.Reason == "snapshot_conflict" || admissionErr.Retryable) {
				continueAfterAdmissionError = true
			}
		}
		if terminal || (phase == "admission" && !submitted && !continueAfterAdmissionError) {
			current.Status = "failed"
			message := "媒体生成准入失败，本轮已停止；请检查模型、能力和预算后由用户明确重试"
			reason := "tool_admission_failed"
			if terminal {
				message = "媒体任务已提交，但结果处理失败；任务不会自动重试"
				reason = "media_task_failed"
			} else {
				// Admission failures happen before a billable task is submitted. Keep the
				// concrete safe reason in the terminal event; the old generic sentence
				// made a correctable parameter/model problem indistinguishable from a
				// budget or provider rejection.
				message = cloudAgentMediaAdmissionFailureMessage(err)
			}
			current.FailureMessage = truncateRunes(message, 1000)
			cloudAgentDropInterjections(run.ID, "本轮已结束："+truncateRunes(message, 120), state)
			state.event(run.ID, "run_failed", map[string]any{"text": message, "reason": reason, "toolName": toolName})
		}
		return cloudAgentSave(current, state)
	})
}

func (s *Service) advanceCloudAgentMedia(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if state.MediaTaskID != "" {
		task, err := s.repo.TaskForUser(run.UserID, state.MediaTaskID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return s.cloudAgentMediaError(run, state, "completion", true, true, BadAuthRequest("媒体任务不存在或已失去归属，结果未回写画布"))
		}
		if err != nil {
			return err
		}
		if task.Status == model.TaskStatusQueued || task.Status == model.TaskStatusRunning {
			return nil
		}
		policy, err := s.RuntimePolicy()
		if err != nil {
			return err
		}
		var target struct {
			NodeID string `json:"nodeId"`
		}
		if err := json.Unmarshal([]byte(call.Function.Arguments), &target); err != nil || validateCloudAgentID(target.NodeID, "生成节点ID", 80) != nil {
			return s.cloudAgentMediaError(run, state, "completion", true, true, BadAuthRequest("已提交媒体任务的目标节点记录无效，未回写画布"))
		}
		s.storageMu.Lock()
		defer s.storageMu.Unlock()
		return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
			before, readErr := repo.CanvasProjectForUser(run.UserID, state.Request.CanvasID)
			nodeID, writeErr := completeCloudAgentMediaNode(repo, run.UserID, state.Request.CanvasID, target.NodeID, task, policy)
			if writeErr != nil {
				var appErr *AppError
				if !errors.Is(writeErr, gorm.ErrRecordNotFound) && !(errors.As(writeErr, &appErr) && (appErr.Status == 400 || appErr.Status == 409)) {
					return writeErr // Retry persistence, never resubmit the billed generation.
				}
			}
			// A deleted canvas/node must still checkpoint the tool failure. Only
			// a matched node can have changed and require an atomic canvas delta.
			if nodeID != "" {
				if readErr != nil {
					return readErr
				}
				if err := emitCloudAgentCanvasChange(repo, run.ID, state, cloudAgentMutationInput{UserID: run.UserID, CanvasID: state.Request.CanvasID, BeforeJSON: before.PayloadJSON, Operation: "generate_media_complete"}); err != nil {
					return err
				}
			}
			result := map[string]any{"phase": "completion", "taskSubmitted": true, "taskId": task.ID, "nodeId": nodeID, "targetNodeId": target.NodeID, "status": task.Status}
			var toolErr error
			generationMessage := ""
			writebackMessage, writebackReason := "", ""
			if task.Status != model.TaskStatusSucceeded {
				generationMessage = truncateRunes(cloudAgentSafeMediaTaskError(task), 90)
				if !cloudAgentSafeUserMessage(generationMessage) {
					generationMessage = "媒体任务未成功"
				}
				result["generationError"] = generationMessage
				toolErr = BadAuthRequest("媒体任务未成功：" + generationMessage + "；请在任务中心查看任务详情，不会自动重试收费生成")
				result["summary"] = "媒体任务未成功；任务记录保留在任务中心"
			}
			if writeErr != nil {
				writebackMessage = truncateRunes(cloudAgentSafeToolError(writeErr), 60)
				writebackReason = "canvas_writeback_failed"
				var writeback *cloudAgentMediaWritebackError
				if errors.As(writeErr, &writeback) {
					writebackReason = writeback.reason
				}
				result["writebackError"], result["writebackReason"] = writebackMessage, writebackReason
				message := "媒体任务已成功，但画布回写未完成：" + writebackMessage
				if generationMessage != "" {
					message = "媒体任务未成功：" + generationMessage + "；任务状态也未回写画布：" + writebackMessage
				}
				toolErr = BadAuthRequest(message + "。请在任务中心查看详情，不会自动重试收费生成")
				result["summary"] = "画布回写未完成；任务记录保留在任务中心"
			}
			if task.Status == model.TaskStatusSucceeded && writeErr == nil {
				// Completion writes the generated asset into the canvas. Invalidate
				// the same-run snapshot cache just like ordinary canvas writes.
				cloudAgentInvalidateReadCache(state)
				result["summary"] = "生成结果已回写画布节点"
			}
			if writeErr != nil {
				recordTaskWritebackDiagnostic(task, target.NodeID, "failed", writebackReason, writeErr)
			} else {
				recordTaskWritebackDiagnostic(task, target.NodeID, "succeeded", "", nil)
			}
			if err := repo.UpdateTaskExecutionDiagnostic(run.UserID, task.ID, task.ExecutionDiagnosticJSON); err != nil {
				return err
			}
			// A billed generation failure is a tool result, not a dead run: the
			// model must still be able to tell the user what happened. Only a
			// canvas write that cannot land is terminal for the whole turn.
			if writeErr != nil {
				if current.Status != "cancelled" {
					current.Status = "failed"
				}
				current.FailureMessage = cloudAgentSafeToolError(toolErr)
				state.event(run.ID, "run_failed", map[string]any{
					"text": current.FailureMessage, "taskId": task.ID, "nodeId": target.NodeID,
					"reason": result["writebackReason"], "generationStatus": task.Status,
					"generationError": generationMessage, "writebackError": result["writebackError"],
				})
			}
			cloudAgentToolResult(run.ID, state, call, result, toolErr)
			state.MediaTaskID = ""
			return cloudAgentSave(current, state)
		})
	}
	req, plan, err := s.prepareCloudAgentMedia(run, state, call)
	if err != nil {
		return s.cloudAgentMediaError(run, state, "admission", false, false, err)
	}
	return s.enqueueCloudAgentTask(run, state, req, plan)
}

func (s *Service) DecideCloudAgentApproval(userID, id, approvalID, decision, reason string, mediaSettings ...*CloudAgentMediaSettings) error {
	// Resource leases are a protection mechanism only. Expiry cleanup is safe to
	// run on the control-plane path and never changes the approval decision.
	if err := s.repo.ReleaseExpiredCloudAgentResourceLeases(time.Now().UTC()); err != nil {
		return err
	}
	var settings *CloudAgentMediaSettings
	if len(mediaSettings) > 1 {
		return BadAuthRequest("只能提交一组生成参数")
	}
	if len(mediaSettings) == 1 {
		settings = mediaSettings[0]
	}
	if settings != nil && decision != "approve" {
		return BadAuthRequest("仅批准生成时可修改生成参数")
	}
	if decision != "approve" && decision != "reject" {
		return BadAuthRequest("无效审批决定")
	}
	if len(reason) > 2000 {
		return BadAuthRequest("审批理由过长")
	}
	if _, _, err := s.cloudAgentTask(userID, id); err != nil {
		return err
	}
	run, err := s.repo.CloudAgent(userID, id)
	if err != nil {
		return err
	}
	state, err := s.cloudAgentDecodeForExecution(run)
	if err != nil {
		return err
	}
	if previous, ok := state.Decisions[approvalID]; ok {
		if previous == decision && (settings == nil || state.DecisionSettings[approvalID] == creationHash(settings)) {
			return nil
		}
		return cloudAgentDecisionConflict(previous)
	}
	if run.Status != "waiting_approval" || state.Approval == nil || state.Approval.ID != approvalID {
		return creationConflict("审批不存在或已过期")
	}
	if policy := agenttool.Of(state.Approval.Call.Function.Name); policy.RequiresWorkspaceAdmin && !state.Request.WorkspaceAdmin {
		_ = s.terminateCloudAgent(run, "当前账号权限已变化，本次管理员操作已取消")
		return Forbidden("当前账号已无权执行该管理员操作")
	}
	// 批准后的收尾由本请求负责，先登记再落库：决定一落库运行就是 running，Pi 会话据登记
	// 让出执行权，不会抢在收尾前用原始提示词另起一轮。同一审批的并发请求只有一个能登记，
	// 其余只记录决定。见 cloud_agent_approval_followup.go。
	followUp := false
	if decision == "approve" {
		key := cloudAgentApprovalFollowUpKey(id, approvalID)
		if followUp = s.claimCloudAgentApprovalFollowUp(key); followUp {
			defer s.releaseCloudAgentApprovalFollowUp(key)
		}
	}
	// 只在记录审批决定的这次写入期间持锁：随后的工具执行（advanceCloudAgentTool）
	// 会自己获取 storageMu，持锁到函数返回会造成自锁。旧 Pi 会话退出前仍可能
	// 写入最后一个事件，因此审批决定采用重读后 CAS 重试。
	for attempt := 0; attempt < 8; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 20 * time.Millisecond)
			run, err = s.repo.CloudAgent(userID, id)
			if err != nil {
				return err
			}
			state, err = s.cloudAgentDecodeForExecution(run)
			if err != nil {
				return err
			}
			if previous, ok := state.Decisions[approvalID]; ok {
				if previous == decision && (settings == nil || state.DecisionSettings[approvalID] == creationHash(settings)) {
					// 并发的同一决定已经先落库：决定不再重写，收尾仍由登记方完成。
					err = nil
					break
				}
				return cloudAgentDecisionConflict(previous)
			}
			if run.Status != "waiting_approval" || state.Approval == nil || state.Approval.ID != approvalID {
				return creationConflict("审批不存在或已过期")
			}
		}
		err = func() error {
			s.storageMu.Lock()
			defer s.storageMu.Unlock()
			return s.repo.MutateCloudAgent(userID, id, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
				if settings != nil {
					if err := s.updateCloudAgentMediaApproval(repo, run, &state, *settings); err != nil {
						return err
					}
				}
				state.Approval.Decision = decision
				state.Approval.Reason = reason
				state.Decisions[approvalID] = decision
				if settings != nil {
					if state.DecisionSettings == nil {
						state.DecisionSettings = map[string]string{}
					}
					state.DecisionSettings[approvalID] = creationHash(settings)
				}
				if decision == "approve" && state.Approval.Prepared != nil {
					if state.DecisionPreparedHashes == nil {
						state.DecisionPreparedHashes = map[string]string{}
					}
					state.DecisionPreparedHashes[approvalID] = state.Approval.Prepared.Hash
				}
				if decision == "reject" {
					// Rejection is a user control-plane decision, not a failed tool
					// invocation. Make it terminal before the scheduler can advance the
					// pending call; no tool result, canvas mutation, generation task or
					// follow-up model request may be produced from this decision.
					rejectionText := "已拒绝本次操作，本次操作未执行。"
					rejectionEndText := "本轮已结束：已拒绝本次操作"
					if state.Approval != nil && cloudAgentMediaTool(state.Approval.Call.Function.Name) {
						rejectionText = "已拒绝本次生成，草稿节点仍保留在画布中；未提交任务、未产生扣费。你可以继续编辑后重新申请。"
						rejectionEndText = "本轮已结束：已拒绝本次生成"
					}
					current.Status = "rejected"
					current.FailureMessage = ""
					state.Approval = nil
					if state.MediaBatch != nil && state.MediaBatch.ID == approvalID {
						// 被拒绝的批次从未提交任务；草稿节点保留在画布上，批次状态直接丢弃。
						state.MediaBatch = nil
					}
					cloudAgentDropInterjections(id, rejectionEndText, &state)
					state.event(id, "approval_decided", map[string]any{
						"approvalId": approvalID,
						"decision":   decision,
						"reason":     reason,
						"text":       rejectionText,
					})
					if err := repo.ReleaseCloudAgentResourceLeases(userID, approvalID); err != nil {
						return err
					}
					return cloudAgentSave(current, &state)
				}
				current.Status = "running"
				payload := map[string]any{"approvalId": approvalID, "decision": decision, "arguments": json.RawMessage(state.Approval.Call.Function.Arguments), "preview": state.Approval.Preview, "modelName": state.Approval.ModelName}
				if state.Approval.Prepared != nil {
					payload["preparedHash"] = state.Approval.Prepared.Hash
					payload["generationId"] = state.Approval.Prepared.GenerationID
				}
				state.event(id, "approval_decided", payload)
				return cloudAgentSave(current, &state)
			})
		}()
		if !errors.Is(err, repository.ErrCreationConflict) {
			break
		}
	}
	if err != nil || decision != "approve" || !followUp {
		return err
	}
	return s.continueApprovedCloudAgentCall(userID, id, approvalID)
}

func (s *Service) finishApprovedCloudAgentMedia(ctx context.Context, userID, id, mediaTaskID string) error {
	mediaTask, err := s.waitCloudAgentTask(ctx, mediaTaskID)
	if err != nil && ctx.Err() != nil {
		// 服务停机或等待被取消：不能继续回写和恢复运行时，否则正在排空的进程会重新拉起 Agent。
		// MediaTaskID 仍保留在运行状态里，重启后 recoverCloudAgentPiRunners 会重新挂上等待。
		return ctx.Err()
	}
	if mediaTask == nil {
		// 失败的任务也要回写（记录工具失败并释放 MediaTaskID）；只有读不到任务才中止。
		if mediaTask, err = s.repo.Task(mediaTaskID); err != nil {
			return err
		}
	}
	if err = s.settleCloudAgentMedia(userID, id); err != nil {
		return err
	}
	latest, err := s.repo.CloudAgent(userID, id)
	if err != nil {
		return err
	}
	state, err := cloudAgentDecode(latest)
	if err != nil {
		return err
	}
	if mediaTask.Status != model.TaskStatusSucceeded {
		state.PiResumePrompt = "用户已批准该操作，但媒体任务未成功完成。请根据工具结果告知用户，不要重复提交该操作。"
	}
	return s.resumeCloudAgentAfterApproval(userID, id, &state)
}

// cloudAgentApprovalResumePrompt 构造审批恢复后的续跑提示。
//
// 线上评测（run ag7317ce5c seq 28→31）暴露的关键缺口：审批等待期间，模型历史里该调用
// 停留在「操作正在等待用户审批」占位上；批准后执行器虽已写入并追加了真实结果，但恢复
// 提示只有一句"已执行一次"——模型看不到结果里的新 snapshotHash / 节点状态，只会合理地
// 重发同参数调用，随后撞上自己第一次执行改变的快照（state_conflict）。把执行结果摘要
// 直接装进恢复提示，模型就有了继续操作所需的最新状态；同批排在审批之后被中止的调用也
// 一并说明，避免恢复后发出空回合。
func cloudAgentApprovalResumePrompt(state *cloudAgentRuntime) string {
	if reason, ok := cloudAgentLastAdmissionFailure(state); ok {
		prompt := "用户已批准刚才等待审批的生成，但提交前校验未通过：" + reason +
			"\n这次没有提交任务，也没有扣费。需要继续时按原因修正参数或重新读取后再调用一次，新的调用仍会等用户审批；不再需要就向用户说明原因。"
		if state.CallIndex < len(state.Calls) {
			prompt += " 你上一步同批发出的其余调用未被执行，仍需要请重发。"
		}
		return prompt
	}
	if receipt, ok := cloudAgentLastToolReceipt(state); ok {
		prompt := "用户已批准刚才等待审批的操作，已执行完成，结果如下：\n" + receipt +
			"\n该操作不要重复调用。结果里是目标对象的最新状态（含 snapshotHash）；继续写同一对象必须基于它，否则会因快照过期被拒绝。"
		if state.CallIndex < len(state.Calls) {
			prompt += " 你上一步同批发出的其余调用未被执行（每个审批周期只放行一个操作），仍需要请重发。"
		}
		return prompt
	}
	return "用户已批准刚才等待审批的操作。业务执行器已执行一次；请根据最新工具结果继续，不要重复调用该操作。"
}

// cloudAgentLastAdmissionFailure 在历史末尾是"提交前就被拒绝"的工具结果时返回原因。
// 这种结果没有创建任务，不能套用"已执行一次、不要重复调用"的通用恢复提示。
func cloudAgentLastAdmissionFailure(state *cloudAgentRuntime) (string, bool) {
	if state == nil || len(state.Canonical.Messages) == 0 {
		return "", false
	}
	message := state.Canonical.Messages[len(state.Canonical.Messages)-1]
	if stringField(message, "role") != "tool" {
		return "", false
	}
	var result map[string]any
	if json.Unmarshal([]byte(stringField(message, "content")), &result) != nil {
		return "", false
	}
	reason := strings.TrimSpace(stringValue(result["error"]))
	if submitted, ok := result["taskSubmitted"].(bool); reason == "" || !ok || submitted || stringValue(result["phase"]) != "admission" {
		return "", false
	}
	return truncateRunes(reason, 240), true
}

// cloudAgentLastToolReceipt 取 canonical 历史末尾最近一条工具结果的可读摘要。
// 批准执行完成后它就是被批准调用的真实结果；拿不到时返回 false，调用方回退通用提示。
func cloudAgentLastToolReceipt(state *cloudAgentRuntime) (string, bool) {
	if state == nil {
		return "", false
	}
	for i := len(state.Canonical.Messages) - 1; i >= 0; i-- {
		message := state.Canonical.Messages[i]
		if stringField(message, "role") != "tool" {
			return "", false
		}
		content := strings.TrimSpace(stringField(message, "content"))
		if content == "" {
			continue
		}
		if cloudAgentToolContentIsError(content) {
			return "", false
		}
		return cloudAgentReceiptSummary(content), true
	}
	return "", false
}

const (
	// 单个长字段（预览、行数据等描述内容）截断后保留的长度；关键标识字段
	// （snapshotHash、nodeId、状态等）天然短于此值，整体保留。
	cloudAgentReceiptFieldLimit = 240
	// 回执摘要的总预算，防止大结果把恢复提示撑爆。
	cloudAgentReceiptTotalLimit = 1600
)

// cloudAgentReceiptSummary 生成保留关键标识的工具结果摘要。
//
// 不能对结果 JSON 做朴素前缀截断：字段顺序不保证 snapshotHash / nodeId 排在前面
// （批量画布操作的 preview、rows 可能很长，序列化时把快照挤出截断窗口），而恢复
// 提示恰恰要求模型基于回执里的最新快照继续——快照被截掉等于引导它带着旧快照撞锁。
// 摘要按字段组装：短字段（对象标识、执行状态、快照）无条件保留，长字段逐个截断；
// 总预算不够时按字典序丢弃长字段（并在 truncatedFields 里说明），关键标识永远在内。
// 非 JSON 的纯文本结果退化为整体截断。
func cloudAgentReceiptSummary(content string) string {
	var decoded map[string]any
	if json.Unmarshal([]byte(content), &decoded) != nil {
		return cloudAgentReceiptClip(content)
	}
	summary := make(map[string]any, len(decoded))
	var longKeys []string
	for key, value := range decoded {
		text, err := json.Marshal(value)
		if err == nil && utf8.RuneCountInString(string(text)) <= cloudAgentReceiptFieldLimit {
			summary[key] = value
		} else {
			longKeys = append(longKeys, key)
		}
	}
	sort.Strings(longKeys)
	var truncated []string
	for _, key := range longKeys {
		if raw, err := json.Marshal(summary); err == nil &&
			utf8.RuneCountInString(string(raw))+utf8.RuneCountInString(key)+cloudAgentReceiptFieldLimit+48 > cloudAgentReceiptTotalLimit {
			truncated = append(truncated, key)
			continue
		}
		var text string
		if value, ok := decoded[key].(string); ok {
			text = value
		} else if raw, err := json.Marshal(decoded[key]); err == nil {
			text = string(raw)
		}
		summary[key] = truncateRunes(text, cloudAgentReceiptFieldLimit) + "…（已截断；完整内容请用读取工具获取）"
	}
	if len(truncated) > 0 {
		summary["truncatedFields"] = strings.Join(truncated, ",") + "（完整内容请用读取工具获取）"
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		return cloudAgentReceiptClip(content)
	}
	if utf8.RuneCountInString(string(raw)) > cloudAgentReceiptTotalLimit {
		// 字段数量本身过多：整体截断兜底，提示模型自行重读。
		return cloudAgentReceiptClip(string(raw))
	}
	return string(raw)
}

func cloudAgentReceiptClip(content string) string {
	if utf8.RuneCountInString(content) <= cloudAgentReceiptTotalLimit {
		return content
	}
	return truncateRunes(content, cloudAgentReceiptTotalLimit) + "…（已截断；完整状态请用读取工具获取）"
}

func (s *Service) resumeCloudAgentAfterApproval(userID, id string, state *cloudAgentRuntime) error {
	if state.PiResumePrompt == "" {
		state.PiResumePrompt = cloudAgentApprovalResumePrompt(state)
	}
	if err := s.saveCloudAgentPiResumePrompt(userID, id, state.PiResumePrompt); err != nil {
		return err
	}
	s.resumeCloudAgentPi(userID, id)
	return nil
}

// saveCloudAgentPiResumePrompt 只合并恢复提示词，不覆盖其它并发写入的字段。
func (s *Service) saveCloudAgentPiResumePrompt(userID, id, prompt string) error {
	for attempt := 0; attempt < 8; attempt++ {
		run, err := s.repo.CloudAgent(userID, id)
		if err != nil {
			return err
		}
		err = s.repo.MutateCloudAgent(userID, id, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			fresh, err := cloudAgentDecode(current)
			if err != nil {
				return err
			}
			fresh.PiResumePrompt = prompt
			return cloudAgentSave(current, &fresh)
		})
		if !errors.Is(err, repository.ErrCreationConflict) {
			return err
		}
	}
	return repository.ErrCreationConflict
}

func (s *Service) CancelCloudAgent(ctx context.Context, userID, id string) error {
	// Cancellation is a control-plane operation. It must remain available even
	// when the user-facing runtime blob is damaged, so authenticate/authorize
	// from the task row first instead of calling CloudAgentRun up front.
	task, err := s.repo.TaskForUser(userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return kernel.NotFound("Agent 运行不存在")
		}
		return err
	}
	if task.Operation != cloudAgentOperation {
		return kernel.NotFound("Agent 运行不存在")
	}
	run, err := s.repo.CloudAgent(userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// Legacy root tasks may not have an execution row yet. The normal read
		// path validates the signed/deterministic task identity before creating it.
		if _, err = s.CloudAgentRun(userID, id); err != nil {
			return err
		}
		run, err = s.repo.CloudAgent(userID, id)
	}
	if err != nil {
		return err
	}
	if run.Status == "completed" || (run.Status == "failed" && !run.CleanupPending) {
		return nil
	}
	// 取消是用户操作，不能因为运行时正在并发写事件就失败：冲突时重读最新 revision 重试。
	for attempt := 0; run.Status != "failed" && attempt < 8; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 20 * time.Millisecond)
			if run, err = s.repo.CloudAgent(userID, id); err != nil {
				return err
			}
			if run.Status == "completed" || (run.Status == "failed" && !run.CleanupPending) {
				return nil
			}
		}
		// Persist intent independently of the transcript. Retrying also repairs
		// legacy cancelled rows that crashed before cancelling their children.
		state, decodeErr := cloudAgentDecode(run)
		mediaContinues := false
		if decodeErr == nil && state.MediaTaskID != "" {
			if mediaTask, readErr := s.repo.TaskForUser(userID, state.MediaTaskID); readErr == nil {
				mediaContinues = s.cloudAgentMediaContinuesAfterStop(&model.CloudAgentExecution{Status: "cancelled"}, mediaTask)
			}
		}
		err = s.repo.MutateCloudAgent(userID, id, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			firstCancellation := current.Status != "cancelled"
			current.Status = "cancelled"
			current.CleanupPending = true
			if decodeErr == nil {
				current.CanvasID, current.ActiveTaskID, current.MediaTaskID = state.Request.CanvasID, state.ActiveTaskID, state.MediaTaskID
				if firstCancellation {
					text := "已停止本轮，正在取消尚未提交的任务"
					if mediaContinues {
						text = "已停止本轮，Agent 不再继续操作；已提交的生成任务已开始计费，会继续完成并回写画布"
					}
					state.event(id, "run_cancelled", map[string]any{"source": "user_request", "activeTaskId": state.ActiveTaskID, "mediaTaskId": state.MediaTaskID, "mediaContinues": mediaContinues, "text": text})
					cloudAgentDropInterjections(id, "本轮已结束：用户已取消本轮", &state)
					if saveErr := cloudAgentSave(current, &state); saveErr != nil {
						// Cancellation must still work if the transcript is oversized.
						log.Printf("[cloud-agent] cancellation event unavailable for run %s: checkpoint rejected", id)
					}
				}
			} else {
				log.Printf("[cloud-agent] cancellation event unavailable for run %s: invalid transcript", id)
			}
			return nil
		})
		if agentStorageCapacityError(err) {
			// Stopping a run must not require more transcript quota.
			err = s.repo.MarkCloudAgentCancelled(userID, id, run.Revision)
		}
		if errors.Is(err, repository.ErrCreationConflict) {
			continue
		}
		if err != nil {
			return err
		}
		break
	}
	if errors.Is(err, repository.ErrCreationConflict) {
		return err
	}
	// Publish cancellation before interrupting the process. A dying runner must
	// observe the durable terminal state rather than mark this user stop failed.
	s.stopCloudAgentPi(id)
	latest, err := s.repo.CloudAgent(userID, id)
	if err != nil {
		return err
	}
	return s.finishCloudAgentCleanup(ctx, latest)
}
