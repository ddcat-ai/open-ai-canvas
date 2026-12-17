// Agent 协调器：负责启动/恢复 Agent 运行时进程，并通过 /model、/tool、/event
// 三个本地桥接把模型调用、工具执行和事件持久化交回 Go 业务层治理。
//
// 同一协调器的其余部分：
//   - cloud_agent_pi_request.go 组装运行时请求
//   - cloud_agent_pi_model.go   /model 桥：模型调用走平台文本任务
//   - cloud_agent_pi_bridge.go  /tool、/event 桥与消息转换

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// startCloudAgentPi 是唯一的生产入口
func (s *Service) startCloudAgentPi(userID, runID string) {
	if s == nil || s.disablePiRuntime || runID == "" {
		return
	}

	// 团队模式（票 01-13）：带任务级团队配置的 run 由宿主编排，不起单会话。
	// 不带团队配置时这里什么都不做，行为与今天逐字一致。
	if s.startCloudAgentTeamRun(userID, runID) {
		return
	}

	s.piRunnerMu.Lock()
	if s.piRunners == nil {
		s.piRunners = make(map[string]context.CancelFunc)
	}
	if s.piRunnersClosed {
		s.piRunnerMu.Unlock()
		return
	}

	// Recovery scans run periodically, and create/idempotency paths may also
	// request a start. A duplicate request must not cancel and restart the live
	// Pi session: both processes would then write the same run checkpoint and
	// session file concurrently.
	if _, exists := s.piRunners[runID]; exists {
		s.piRunnerMu.Unlock()
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.piRunners[runID] = cancel
	s.piRunnerWg.Add(1)
	s.piRunnerMu.Unlock()

	go func() {
		defer func() {
			s.piRunnerMu.Lock()
			delete(s.piRunners, runID)
			_, restart := s.piRunnerRestarts[runID]
			delete(s.piRunnerRestarts, runID)
			s.piRunnerMu.Unlock()
			// 先登记新会话再 Done，关闭流程等待时不会漏掉刚恢复的会话。
			if restart {
				s.startCloudAgentPi(userID, runID)
			}
			s.piRunnerWg.Done()
		}()

		if err := s.runCloudAgentPiSession(ctx, userID, runID); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("[Agent] session failed run=%s: %v", runID, err)
			s.failPiRunner(runID, userID, errors.New(cloudAgentUserFailureMessage(runID, err)))
		}
	}()
}

// resumeCloudAgentPi 用于审批后恢复运行。审批暂停的会话在中止后仍要刷新事件和
// 会话快照，用户很快批准时它可能还没退出；这时不能像普通重复启动那样丢弃，
// 而是登记一次重启，等旧会话退出后用已保存的恢复提示词继续。
func (s *Service) resumeCloudAgentPi(userID, runID string) {
	if s == nil || s.disablePiRuntime || runID == "" {
		return
	}
	s.piRunnerMu.Lock()
	if _, exists := s.piRunners[runID]; exists && !s.piRunnersClosed {
		if s.piRunnerRestarts == nil {
			s.piRunnerRestarts = make(map[string]struct{})
		}
		s.piRunnerRestarts[runID] = struct{}{}
		s.piRunnerMu.Unlock()
		return
	}
	s.piRunnerMu.Unlock()
	s.startCloudAgentPi(userID, runID)
}

// closeCloudAgentPiRunners cancels and joins every Pi session before the
// service's database and other dependencies are closed. Without the join, a
// test or graceful shutdown can close the repository while a child runtime is
// still persisting its final checkpoint.
func (s *Service) closeCloudAgentPiRunners() {
	if s == nil {
		return
	}

	s.piRunnerMu.Lock()
	if !s.piRunnersClosed {
		s.piRunnersClosed = true
	}
	cancels := make([]context.CancelFunc, 0, len(s.piRunners))
	for _, cancel := range s.piRunners {
		cancels = append(cancels, cancel)
	}
	s.piRunnerMu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
	s.piRunnerWg.Wait()
}

func (s *Service) startApprovedCloudAgentMediaWaiter(userID, runID, mediaTaskID string) {
	if s == nil || runID == "" || mediaTaskID == "" {
		return
	}
	key := runID + ":" + mediaTaskID
	ctx, cancel := context.WithCancel(context.Background())

	s.approvedMediaMu.Lock()
	if s.approvedMediaClosed {
		s.approvedMediaMu.Unlock()
		cancel()
		return
	}
	if s.approvedMediaWaiters == nil {
		s.approvedMediaWaiters = make(map[string]context.CancelFunc)
	}
	if _, exists := s.approvedMediaWaiters[key]; exists {
		s.approvedMediaMu.Unlock()
		cancel()
		return
	}
	s.approvedMediaWaiters[key] = cancel
	s.approvedMediaWg.Add(1)
	s.approvedMediaMu.Unlock()

	go func() {
		defer func() {
			cancel()
			s.approvedMediaMu.Lock()
			delete(s.approvedMediaWaiters, key)
			s.approvedMediaMu.Unlock()
			s.approvedMediaWg.Done()
		}()

		if err := s.finishApprovedCloudAgentMedia(ctx, userID, runID, mediaTaskID); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("[Agent] approved media resume failed run=%s: %v", runID, err)
			s.failPiRunner(runID, userID, errors.New(cloudAgentUserFailureMessage(runID, err)))
		}
	}()
}

func (s *Service) closeApprovedCloudAgentMediaWaiters() {
	if s == nil {
		return
	}
	s.approvedMediaMu.Lock()
	s.approvedMediaClosed = true
	cancels := make([]context.CancelFunc, 0, len(s.approvedMediaWaiters))
	for _, cancel := range s.approvedMediaWaiters {
		cancels = append(cancels, cancel)
	}
	s.approvedMediaMu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
	s.approvedMediaWg.Wait()
}

func (s *Service) failPiRunner(runID, userID string, cause error) {
	if s == nil || s.repo == nil {
		return
	}
	for attempt := 0; attempt < 4; attempt++ {
		run, err := s.repo.CloudAgent(userID, runID)
		if err != nil {
			return
		}
		err = s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			if cloudAgentRunTerminal(current.Status) {
				return nil
			}
			current.Status = "failed"
			current.CleanupPending = true
			current.FailureMessage = cause.Error()
			state, decodeErr := cloudAgentDecode(current)
			if decodeErr == nil {
				state.LastError = cause.Error()
				cloudAgentDropInterjections(runID, "本轮已结束："+truncateRunes(cause.Error(), 120), &state)
				// 失败终态同样过 policy：验收写 verdict 事件，恢复规划写 recovery_plan 事件。
				// 两者都只判断不执行；判定不可用时只记日志，绝不能因此丢掉失败检查点。
				// 这两条写在 run_failed 之前：run_failed 必须仍是最后一条可操作的终态事件。
				if verdict, verdictErr := s.cloudAgentAcceptRun(context.Background(), runID, "", &state, false, cause.Error()); verdictErr == nil {
					state.event(runID, "verdict", cloudAgentVerdictPayload(verdict))
				} else {
					log.Printf("[Agent] acceptance unavailable run=%s: %v", runID, verdictErr)
				}
				if plan, planErr := s.cloudAgentPlanRecovery(context.Background(), userID, runID, cause, 1, cloudAgentStepBudgetExhausted(&state)); planErr == nil {
					state.event(runID, "recovery_plan", cloudAgentRecoveryPayload(plan))
				} else {
					log.Printf("[Agent] recovery plan unavailable run=%s: %v", runID, planErr)
				}
				payload := map[string]any{"text": cause.Error()}
				if agentModelErrorReason(cause) == agentModelFailureSubmission {
					payload["reason"], payload["taskId"] = string(agentModelFailureSubmission), state.ActiveTaskID
				}
				state.event(runID, "run_failed", payload)
				return cloudAgentSave(current, &state)
			}
			return nil
		})
		if agentStorageCapacityError(err) {
			err = s.repo.MarkCloudAgentFailed(userID, runID, run.Revision, cause.Error())
		}
		if !errors.Is(err, repository.ErrCreationConflict) {
			if err != nil {
				log.Printf("[Agent] failure checkpoint unavailable run=%s: %v", runID, err)
			}
			return
		}
	}
}

// cloudAgentRecordVerdict 给收尾路径补写验收结论。
//
// 形态与既有两处接线一致：cloudAgentAcceptRun 出结论，state.event(runID, "verdict", ...)
// 把结论写回事件流——宿主只提供它有权威状态的证据，不替策略层下结论。
//
// 验收不可用时只记日志：收尾检查点照常落盘（绝不因为验收不可用把收尾变成失败），
// 也不改写终态——终态由收尾路径自己决定。
func (s *Service) cloudAgentRecordVerdict(runID string, state *cloudAgentRuntime, success bool, failure string) {
	verdict, err := s.cloudAgentAcceptRun(context.Background(), runID, "", state, success, failure)
	if err != nil {
		log.Printf("[Agent] acceptance unavailable run=%s: %v", runID, err)
		return
	}
	state.event(runID, "verdict", cloudAgentVerdictPayload(verdict))
}

// cloudAgentHasVerdictEvent 报告这轮是否已经写过验收结论。
//
// 收尾路径可能叠加（失败终态之后还有压缩收尾），判过的轮次不重复写结论：事件流里出现
// 两条结论会让读者以为判了两次。只看已加载的窗口——结论总是写在收尾那一刻，落在最近
// 的事件里。
func cloudAgentHasVerdictEvent(state *cloudAgentRuntime) bool {
	if state == nil {
		return false
	}
	for _, event := range state.Events {
		if event.Type == "verdict" {
			return true
		}
	}
	return false
}

func (s *Service) stopCloudAgentPi(runID string) {
	s.piRunnerMu.Lock()
	cancel := s.piRunners[runID]
	s.piRunnerMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Service) recoverCloudAgentPiRunners() {
	if s == nil || s.repo == nil {
		return
	}

	cursor := ""
	for {
		runs, err := s.repo.ActiveCloudAgentsAfter(cursor, 50)
		if err != nil {
			log.Printf("[Agent] recovery scan failed: %v", err)
			return
		}

		for _, run := range runs {
			cursor = run.ID
			if run.Status == "waiting_user" {
				state, decodeErr := cloudAgentDecode(&run)
				if decodeErr == nil && cloudAgentPageObservationExpired(&run, &state, time.Now()) {
					if expireErr := s.expireCloudAgentPageObservation(&run, &state); expireErr != nil && !errors.Is(expireErr, repository.ErrCreationConflict) {
						log.Printf("[Agent] page observation timeout run=%s: %v", run.ID, expireErr)
					}
				}
				continue
			}
			if cloudAgentRunTerminal(run.Status) {
				// Cleanup is resumable after HTTP cancellation times out or a worker
				// exits. The terminal branch never starts a model/session again.
				if run.CleanupPending {
					s.startCloudAgentPi(run.UserID, run.ID)
				}
				continue
			}
			// 跳过等待状态
			if run.Status == "waiting_approval" || run.Status == "waiting_user" {
				continue
			}
			// 批准后的媒体任务仍在生成。进程重启后内存 waiter 已经消失，这里按
			// 持久化的任务 ID 重建；不能同时再启动一轮模型步骤。
			state, decodeErr := cloudAgentDecode(&run)
			if decodeErr == nil && state.MediaTaskID != "" {
				s.startApprovedCloudAgentMediaWaiter(run.UserID, run.ID, state.MediaTaskID)
				continue
			}
			// 批次执行器同理：按持久化的批次状态重新挂上，不另起模型步骤。
			if decodeErr == nil && cloudAgentMediaBatchActive(&state) {
				s.startCloudAgentMediaBatchRunner(run.UserID, run.ID)
				continue
			}
			s.startCloudAgentPi(run.UserID, run.ID)
		}

		if len(runs) < 50 {
			return
		}
	}
}

// runCloudAgentPiSession 核心会话管理
func (s *Service) runCloudAgentPiSession(ctx context.Context, userID, runID string) error {
	// Terminal cleanup must also work when the runtime/input cannot be decoded.
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return fmt.Errorf("load run: %w", err)
	}
	if cloudAgentRunTerminal(run.Status) {
		return s.finishCloudAgentCleanup(ctx, run)
	}
	task, state, err := s.cloudAgentTask(userID, runID)
	if err != nil {
		return fmt.Errorf("load task: %w", err)
	}

	runtimeState, err := cloudAgentDecode(run)
	if err != nil {
		return fmt.Errorf("decode state: %w", err)
	}

	if err := s.RequireSkillAccess(userID); err != nil {
		return err
	}

	// 已批准的调用还没执行：只能由审批收尾执行一次，执行后它会带着结果恢复运行。
	// 这里开一轮模型会用原始提示词重跑用户请求，并和收尾争写检查点（见
	// cloud_agent_approval_followup.go）。决定请求还在处理时只退出，否则接手收尾。
	if cloudAgentApprovedCallPending(run, &runtimeState, "") {
		s.startCloudAgentApprovalFollowUp(userID, runID, runtimeState.Approval.ID)
		return nil
	}

	// 2. 解析输入
	input := map[string]any{}
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return fmt.Errorf("parse input: %w", err)
	}

	canonical := stateCanonicalFromInput(input)
	if len(canonical.Messages) == 0 {
		return fmt.Errorf("no initial messages")
	}

	// 3. 确定模型
	modelID := firstNonEmpty(state.Request.ChannelModelKey, state.Request.Model)
	if modelID == "" {
		return fmt.Errorf("no model specified")
	}

	// 4. 准备会话文件
	sessionJSONL, _ := input["piSessionJSONL"].(string)
	// ownSession 表示快照是本轮自己落库的，而不是续轮沿用的上一轮会话。
	ownSession := false
	if saved, sessionErr := s.repo.CloudAgentPiSession(userID, runID); sessionErr == nil && saved != nil && saved.SessionJSONL != "" {
		sessionJSONL = saved.SessionJSONL
		ownSession = true
	} else if sessionErr != nil && !errors.Is(sessionErr, gorm.ErrRecordNotFound) {
		return fmt.Errorf("load session: %w", sessionErr)
	}

	if err := s.RequireSkillAccess(userID); err != nil {
		return err
	}

	// 崩溃恢复：最后答案已写进会话快照、运行却没来得及标记完成。这一回合已经结束，
	// 直接收尾；再启动运行时会对同一提示词再调用一次模型、多扣一次费。
	// 例外：完成闸写下的插话续跑与待办催办提示词（completeCloudAgentPiRun）晚于快照里的
	// 最终回答，必须真正跑出去——清空收尾会让已标记送达的插话或催办永远到不了模型。
	if ownSession && cloudAgentPiTurnSettled(sessionJSONL, &runtimeState) {
		if !cloudAgentPiResumePromptDeliversInterjection(&runtimeState) && !cloudAgentPiResumePromptNudgesPlan(&runtimeState) {
			if runtimeState.PiResumePrompt != "" {
				if err := s.saveCloudAgentPiResumePrompt(userID, runID, ""); err != nil {
					return err
				}
			}
			return s.completeCloudAgentPiRun(userID, runID)
		}
	}

	// 5. 构建完整的 Pi 请求（核心重构）
	request, err := s.buildEnhancedPiRequest(ctx, EnhancedPiRequestParams{
		UserID:       userID,
		RunID:        runID,
		CanvasID:     state.Request.CanvasID,
		Prompt:       state.Request.Prompt,
		SystemPrompt: canonical.SystemPrompt,
		ModelID:      modelID,
		RuntimeState: &runtimeState,
		Canonical:    &canonical,
		SessionJSONL: sessionJSONL,
	})
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}

	// 6. 如果是恢复会话，使用恢复提示词
	if len(sessionJSONL) > 0 {
		request.Prompt = firstNonEmpty(runtimeState.PiResumePrompt, state.Request.Prompt)
	}

	// 7. 运行 Pi 会话
	var pausedForApproval atomic.Bool
	err = runCloudAgentPi(ctx, request, cloudAgentPiBridge{
		Model: func(callCtx context.Context, payload map[string]json.RawMessage) (any, error) {
			result, err := s.cloudAgentPiModel(callCtx, userID, runID, payload)
			// A model request can encounter durable approval state before the runtime
			// receives a /tool pause. Keep the admission guard and pause this session.
			if errors.Is(err, errCloudAgentAwaitingApproval) {
				pausedForApproval.Store(true)
				return map[string]any{"pause": true, "reason": "awaiting_approval"}, nil
			}
			return result, err
		},
		Tool: func(callCtx context.Context, payload map[string]json.RawMessage) (any, error) {
			result, err := s.cloudAgentPiTool(callCtx, userID, runID, payload)
			if paused, ok := result.(map[string]any); ok && paused["pause"] == true {
				pausedForApproval.Store(true)
			}
			return result, err
		},
		Event: func(callCtx context.Context, payload map[string]json.RawMessage) (any, error) {
			return s.cloudAgentPiEvent(callCtx, userID, runID, payload)
		},
	})
	if err != nil {
		// The runtime can abort a prompt before the in-process pause flag is set
		// (for example when the SDK races into a second model request). The durable
		// run state is authoritative: an approval/user wait owns the next action
		// and must never be converted into a terminal runtime failure.
		paused := pausedForApproval.Load() || s.cloudAgentRunPausedForInput(userID, runID)
		if paused {
			log.Printf("[Agent] session error after durable pause ignored run=%s: %v", runID, err)
			return nil
		}
		return err
	}

	// The same durable check covers a clean runtime exit after an asynchronous
	// abort, when the local atomic flag was not observed by this coordinator.
	if pausedForApproval.Load() || s.cloudAgentRunPausedForInput(userID, runID) {
		return nil
	}

	// 8. 清理恢复提示词
	if runtimeState.PiResumePrompt != "" {
		if err := s.saveCloudAgentPiResumePrompt(userID, runID, ""); err != nil {
			return err
		}
	}

	// 9. 完成运行
	return s.completeCloudAgentPiRun(userID, runID)
}

func (s *Service) cloudAgentRunPausedForInput(userID, runID string) bool {
	if s == nil || s.repo == nil || userID == "" || runID == "" {
		return false
	}
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return false
	}
	return run.Status == "waiting_approval" || run.Status == "waiting_user"
}

// cloudAgentPiTurnSettled 判断本轮是否已在会话里完整结束：本轮已有成功的助手回复，
// 没有挂着的任务或审批，且会话最后一条消息是不带工具调用的正常结束回复。
// 只能用于本轮自己落库的快照：运行时的事件按顺序提交，助手回复计数增长之前，
// 含本轮用户提示的快照已经落库，所以最后一条完成回复一定属于本轮。
// 续轮沿用的上一轮会话最后一条也是完成回复，不能据此收尾。
func cloudAgentPiTurnSettled(sessionJSONL string, state *cloudAgentRuntime) bool {
	if sessionJSONL == "" || state == nil || state.PiAssistantResponses == 0 {
		return false
	}
	if state.ActiveTaskID != "" || state.MediaTaskID != "" || state.Approval != nil || cloudAgentMediaBatchActive(state) {
		return false
	}
	lines := strings.Split(strings.TrimRight(sessionJSONL, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		var entry struct {
			Type    string `json:"type"`
			Message struct {
				Role       string `json:"role"`
				StopReason string `json:"stopReason"`
				Content    []struct {
					Type string `json:"type"`
				} `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal([]byte(lines[i]), &entry); err != nil {
			return false
		}
		if entry.Type != "message" {
			continue
		}
		if entry.Message.Role != "assistant" || entry.Message.StopReason != "stop" {
			return false
		}
		for _, block := range entry.Message.Content {
			if block.Type == "toolCall" {
				return false
			}
		}
		return true
	}
	return false
}

// completeCloudAgentPiRun 完成运行
func (s *Service) completeCloudAgentPiRun(userID, runID string) error {
	for attempt := 0; attempt < 4; attempt++ {
		run, err := s.repo.CloudAgent(userID, runID)
		if err != nil {
			return err
		}

		// 检查终止状态
		if cloudAgentRunTerminal(run.Status) || run.Status == "waiting_approval" || run.Status == "waiting_user" {
			return nil
		}

		state, err := cloudAgentDecode(run)
		if err != nil {
			return err
		}

		// 检查是否有未完成的任务
		if state.ActiveTaskID != "" || state.MediaTaskID != "" || state.Approval != nil || cloudAgentMediaBatchActive(&state) {
			return nil
		}

		// 验证：必须有真实的助手响应（防止伪装完成）
		if state.PiAssistantResponses == 0 {
			return fmt.Errorf("no assistant response, refusing to mark as completed")
		}

		// 收尾验收需要会话句柄：读得到就带上快照摘要，读不到按新会话处理（零值句柄）。
		sessionJSONL := ""
		if saved, sessionErr := s.repo.CloudAgentPiSession(userID, runID); sessionErr == nil && saved != nil {
			sessionJSONL = saved.SessionJSONL
		}

		// 原子更新状态与成功记忆候选。
		resumed := false
		err = s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, txRepo *repository.Repository) error {
			if cloudAgentRunTerminal(current.Status) || current.Status == "waiting_approval" || current.Status == "waiting_user" {
				return nil
			}

			// 运行自然结束但队列里还有插话：它们没赶上最后一次 /model 出队，模型是
			// 在看不到它们的情况下给出的回答。预算还开得起下一步时，把插话作为续跑
			// 提示词再走一步（运行时按恢复提示词拉起新会话）；开不起时如实退回。
			// 续跑消耗的仍是本轮剩余预算，不是替用户自动开新一轮。
			if len(state.PendingInterjections) > 0 {
				if limits, limitsErr := s.cloudAgentStepLimits(); limitsErr == nil {
					state.StepLimits = limits
				}
				if !cloudAgentStepBudgetExhausted(&state) {
					state.PiResumePrompt = cloudAgentPiInterjectionResumePrompt(runID, &state)
					resumed = true
					return cloudAgentSave(current, &state)
				}
				cloudAgentDropInterjections(runID, "本轮已达到模型调用上限", &state)
			}

			// 模型只回正文就停下、清单仍有未完成项（例如回复“准备提交生成…”却没发出调用）：
			// 与旧执行循环相同，用 pending_plan 催办一次，由模型执行、更新清单或说明阻塞。
			if pending := cloudAgentPendingPlanItems(state.Plan); len(pending) > 0 && !state.ActionNudged && !cloudAgentStepBudgetExhausted(&state) {
				state.ActionNudged = true
				state.PiResumePrompt = cloudAgentPiPlanNudgePrompt(&state, pending[0])
				resumed = true
				return cloudAgentSave(current, &state)
			}

			// 必需工具在本 run 不可用时按「无契约」收尾：可用性判定与建 run 侧的
			// cloudAgentActionContractForRun 同源（cloudAgentToolAllowed），修复前已落库或经
			// 其它路径进来的 run 仍带着模型这一轮拿不到的工具，照旧判失败就是随机失败。
			// 工具可用时两个闸原样严格：没调工具先催办，催办后仍无真实回执仍判失败。
			requiredTool := state.Request.ActionContract.RequiredTool
			requiredToolUnavailable := requiredTool != "" && !cloudAgentToolAllowed(state.Request, requiredTool)
			if requiredToolUnavailable {
				state.event(runID, "required_action_skipped", map[string]any{
					"text":         "必需工具 " + requiredTool + " 在本轮不可用，按无契约收尾",
					"reason":       "required_tool_unavailable",
					"requiredTool": requiredTool,
				})
			}
			if requiredTool != "" && !requiredToolUnavailable && !cloudAgentActionContractSatisfied(&state) && !state.RequiredActionNudged && !cloudAgentStepBudgetExhausted(&state) {
				state.RequiredActionNudged = true
				state.PiResumePrompt = cloudAgentPiRequiredActionNudge(&state)
				resumed = true
				return cloudAgentSave(current, &state)
			}
			if requiredTool != "" && !requiredToolUnavailable && !cloudAgentActionContractSatisfied(&state) {
				current.Status = "failed"
				current.FailureMessage = "用户要求的实际操作尚未完成，Agent 未获得真实成功回执"
				s.cloudAgentRecordVerdict(runID, &state, false, current.FailureMessage)
				state.event(runID, "run_failed", map[string]any{"text": current.FailureMessage, "reason": "required_action_not_completed"})
				return cloudAgentSave(current, &state)
			}

			// 收尾必经 policy 验收：verdict 以事件写回，三态（accepted / needs_review /
			// rejected）可从事件流区分。验收判 rejected（既不达标也不待确认）时本轮不标
			// 完成，按验收理由写失败终态——理由可直接展示给用户。
			//
			// 验收不可用不是收尾失败：只记日志，收尾检查点照常落盘（本轮已经答完，不能因为
			// 验收判定不可用把整轮判成失败），终态也不因此改写。
			verdict, verdictErr := s.cloudAgentAcceptRun(context.Background(), runID, sessionJSONL, &state, true, "")
			if verdictErr != nil {
				log.Printf("[Agent] acceptance unavailable run=%s: %v", runID, verdictErr)
			} else {
				state.event(runID, "verdict", cloudAgentVerdictPayload(verdict))
				if !verdict.Accepted && !verdict.NeedsReview {
					current.Status = "failed"
					current.FailureMessage = verdict.Reason
					state.event(runID, "run_failed", map[string]any{"text": verdict.Reason, "reason": "acceptance_rejected"})
					return cloudAgentSave(current, &state)
				}
			}

			current.Status = "completed"
			state.event(runID, "run_completed", map[string]any{
				"text":      "Agent 已完成",
				"timestamp": time.Now().Unix(),
			})

			return cloudAgentSave(current, &state)
		})

		if !errors.Is(err, repository.ErrCreationConflict) {
			if resumed && err == nil {
				s.resumeCloudAgentPi(userID, runID)
				return nil
			}
			return err
		}
	}

	return repository.ErrCreationConflict
}
