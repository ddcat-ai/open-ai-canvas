package app

// 票 01-14 T3 的验收测试：policy 三实现在宿主链路上被真实消费。
//   - ContextAssembler → 请求构建：模型覆盖与装配校验
//   - Acceptance       → run 收尾：verdict 事件写回，三态可区分
//   - Recovery         → 失败终态：recovery_plan 事件写回
//
// 判据不依赖模型输出：这里只验证宿主链路把 policy 的结论写进事件流，不起进程、不调模型。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"yingce/backend/internal/agent/tool"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// policyVerdictEvents 读出 run 的全部事件里的 verdict / recovery_plan 事件。
func policyVerdictEvents(t *testing.T, s *Service, userID, runID string) []CloudAgentEvent {
	t.Helper()
	view, err := s.CloudAgentRun(userID, runID, CloudAgentRunViewOptions{FromStart: true, EventLimit: 500})
	if err != nil {
		t.Fatalf("读取 run 事件失败：%v", err)
	}
	out := make([]CloudAgentEvent, 0, 4)
	for _, event := range view.Events {
		if event.Type == "verdict" || event.Type == "recovery_plan" {
			out = append(out, event)
		}
	}
	return out
}

// policyMutateState 改运行状态并落检查点（测试用：只改本用例关心的字段）。
func policyMutateState(t *testing.T, s *Service, userID, runID string, mutate func(state *cloudAgentRuntime)) {
	t.Helper()
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		t.Fatalf("读取 run 失败：%v", err)
	}
	err = s.repo.MutateCloudAgent(userID, runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		state, decodeErr := cloudAgentDecode(current)
		if decodeErr != nil {
			return decodeErr
		}
		mutate(&state)
		return cloudAgentSave(current, &state)
	})
	if err != nil {
		t.Fatalf("改写运行状态失败：%v", err)
	}
}

// policyNewRunningRun 建一个可收尾的 run（助手响应计数置 1，模拟本轮已有真实回复）。
// 每个 run 用独立幂等键：同一幂等键会被重放成同一个 run，三态用例就分不出来了。
func policyNewRunningRun(t *testing.T, s *Service, mutate func(state *cloudAgentRuntime)) string {
	t.Helper()
	req := agentTestRequest()
	req.IdempotencyKey = fmt.Sprintf("policy-verdict-%s-%d", t.Name(), time.Now().UnixNano())
	run, err := s.CreateCloudAgentRun("user", req, "")
	if err != nil {
		t.Fatalf("创建 run 失败：%v", err)
	}
	policyMutateState(t, s, "user", run.ID, func(state *cloudAgentRuntime) {
		state.PiAssistantResponses = 1
		state.ActiveTaskID = ""
		if mutate != nil {
			mutate(state)
		}
	})
	return run.ID
}

// TestCloudAgentPolicyVerdictOnCompletion 断言 run 收尾必经 Acceptance，verdict 以事件写回。
func TestCloudAgentPolicyVerdictOnCompletion(t *testing.T) {
	s, _ := wiringTestService(t)
	runID := policyNewRunningRun(t, s, nil)

	if err := s.completeCloudAgentPiRun("user", runID); err != nil {
		t.Fatalf("收尾失败：%v", err)
	}
	execution, err := s.repo.CloudAgent("user", runID)
	if err != nil {
		t.Fatalf("读取 run 失败：%v", err)
	}
	if execution.Status != "completed" {
		t.Fatalf("验收通过后 run 应完成：status=%s failure=%s", execution.Status, execution.FailureMessage)
	}
	verdicts := policyVerdictEvents(t, s, "user", runID)
	if len(verdicts) != 1 || verdicts[0].Type != "verdict" {
		t.Fatalf("收尾必须写恰好一条 verdict 事件：%+v", verdicts)
	}
	payload := verdicts[0].Payload
	if payload["verdict"] != "accepted" || payload["accepted"] != true || payload["needsReview"] != false {
		t.Fatalf("verdict 载荷 = %+v，want accepted", payload)
	}
	if reason, _ := payload["reason"].(string); reason == "" {
		t.Fatalf("verdict 必须带理由：%+v", payload)
	}
}

// TestCloudAgentPolicyVerdictNeedsReview 断言「不确定」不是拒绝：带最后一次错误的成功收尾
// 判 needs_review，run 仍完成，verdict 三态可区分。
func TestCloudAgentPolicyVerdictNeedsReview(t *testing.T) {
	s, _ := wiringTestService(t)
	runID := policyNewRunningRun(t, s, func(state *cloudAgentRuntime) {
		state.LastError = "上游 500（已重试成功）"
	})

	if err := s.completeCloudAgentPiRun("user", runID); err != nil {
		t.Fatalf("收尾失败：%v", err)
	}
	execution, err := s.repo.CloudAgent("user", runID)
	if err != nil {
		t.Fatalf("读取 run 失败：%v", err)
	}
	if execution.Status != "completed" {
		t.Fatalf("needs_review 不是拒绝：status=%s", execution.Status)
	}
	verdicts := policyVerdictEvents(t, s, "user", runID)
	if len(verdicts) != 1 {
		t.Fatalf("收尾必须写恰好一条 verdict 事件：%+v", verdicts)
	}
	payload := verdicts[0].Payload
	if payload["verdict"] != "needs_review" || payload["accepted"] != false || payload["needsReview"] != true {
		t.Fatalf("verdict 载荷 = %+v，want needs_review", payload)
	}
}

// TestCloudAgentPolicyVerdictOnFailureWithRecoveryPlan 断言失败终态同样过 policy：
// verdict 判 rejected 且带可直接展示的理由，并写出恢复计划事件。
func TestCloudAgentPolicyVerdictOnFailureWithRecoveryPlan(t *testing.T) {
	s, _ := wiringTestService(t)
	runID := policyNewRunningRun(t, s, nil)

	s.failPiRunner(runID, "user", errors.New("上游 500"))

	execution, err := s.repo.CloudAgent("user", runID)
	if err != nil {
		t.Fatalf("读取 run 失败：%v", err)
	}
	if execution.Status != "failed" {
		t.Fatalf("失败终态 = %s，want failed", execution.Status)
	}
	events := policyVerdictEvents(t, s, "user", runID)
	var verdict, plan *CloudAgentEvent
	for index := range events {
		switch events[index].Type {
		case "verdict":
			verdict = &events[index]
		case "recovery_plan":
			plan = &events[index]
		}
	}
	if verdict == nil || plan == nil {
		t.Fatalf("失败终态必须同时写 verdict 与 recovery_plan：%+v", events)
	}
	if verdict.Payload["verdict"] != "rejected" || verdict.Payload["accepted"] != false || verdict.Payload["needsReview"] != false {
		t.Fatalf("失败 verdict 载荷 = %+v，want rejected", verdict.Payload)
	}
	if reason, _ := verdict.Payload["reason"].(string); reason != "上游 500" {
		t.Fatalf("拒绝理由必须可直接展示：%+v", verdict.Payload)
	}
	action, _ := plan.Payload["action"].(string)
	switch action {
	case "retry", "resume", "degrade", "none":
	default:
		t.Fatalf("恢复动作必须落在闭集内：%+v", plan.Payload)
	}
	if reason, _ := plan.Payload["reason"].(string); reason == "" {
		t.Fatalf("恢复计划必须带理由：%+v", plan.Payload)
	}
}

// TestCloudAgentPolicyVerdictStatesAreDistinguishable 把三条链路放在一起断言三态取值
// 两两不同——「验收只有成功一种取值」在这里会失败。
func TestCloudAgentPolicyVerdictStatesAreDistinguishable(t *testing.T) {
	s, _ := wiringTestService(t)

	acceptedRun := policyNewRunningRun(t, s, nil)
	if err := s.completeCloudAgentPiRun("user", acceptedRun); err != nil {
		t.Fatalf("收尾失败：%v", err)
	}
	uncertainRun := policyNewRunningRun(t, s, func(state *cloudAgentRuntime) { state.LastError = "上游 500" })
	if err := s.completeCloudAgentPiRun("user", uncertainRun); err != nil {
		t.Fatalf("收尾失败：%v", err)
	}
	rejectedRun := policyNewRunningRun(t, s, nil)
	s.failPiRunner(rejectedRun, "user", errors.New("上游 500"))

	states := map[string]bool{}
	for _, runID := range []string{acceptedRun, uncertainRun, rejectedRun} {
		events := policyVerdictEvents(t, s, "user", runID)
		if len(events) == 0 || events[0].Type != "verdict" {
			t.Fatalf("run %s 没有 verdict 事件：%+v", runID, events)
		}
		state, _ := events[0].Payload["verdict"].(string)
		states[state] = true
	}
	for _, want := range []string{"accepted", "needs_review", "rejected"} {
		if !states[want] {
			t.Fatalf("三态取值 %q 未出现：%+v", want, states)
		}
	}
	if len(states) != 3 {
		t.Fatalf("三态必须可区分：%+v", states)
	}
}

// TestCloudAgentPolicyVerdictAssemblerConsumedByRequestBuild 断言请求构建真的经过
// ContextAssembler：任务级模型覆盖由装配器应用，装配失败直接报错而不是发空上下文。
func TestCloudAgentPolicyVerdictAssemblerConsumedByRequestBuild(t *testing.T) {
	s, _ := wiringTestService(t)
	run, err := s.CreateCloudAgentRun("user", agentTestRequest(), "")
	if err != nil {
		t.Fatalf("创建 run 失败：%v", err)
	}
	task, state, err := s.cloudAgentTask("user", run.ID)
	if err != nil {
		t.Fatalf("读取 run 失败：%v", err)
	}
	execution, err := s.repo.CloudAgent("user", run.ID)
	if err != nil {
		t.Fatalf("读取执行记录失败：%v", err)
	}
	runtimeState, err := cloudAgentDecode(execution)
	if err != nil {
		t.Fatalf("解码执行记录失败：%v", err)
	}
	runtimeState.Request.RunConfig = &CloudAgentRunConfig{Model: "model-override"}
	input := map[string]any{}
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		t.Fatalf("解析任务输入失败：%v", err)
	}
	canonical := stateCanonicalFromInput(input)
	params := EnhancedPiRequestParams{
		UserID: "user", RunID: run.ID, CanvasID: state.Request.CanvasID,
		Prompt: state.Request.Prompt, SystemPrompt: canonical.SystemPrompt,
		ModelID:      firstNonEmpty(state.Request.ChannelModelKey, state.Request.Model),
		RuntimeState: &runtimeState, Canonical: &canonical,
	}

	request, err := s.buildEnhancedPiRequest(context.Background(), params)
	if err != nil {
		t.Fatalf("请求构建失败：%v", err)
	}
	var modelConfig map[string]any
	if err := json.Unmarshal(request.Model, &modelConfig); err != nil {
		t.Fatalf("解析模型配置失败：%v", err)
	}
	if modelConfig["id"] != "model-override" {
		t.Fatalf("任务级模型覆盖必须经装配器生效：%+v", modelConfig)
	}
	if request.Prompt != state.Request.Prompt || request.SystemPrompt != canonical.SystemPrompt {
		t.Fatalf("提示词必须来自装配结果：prompt=%q system=%q", request.Prompt, request.SystemPrompt)
	}

	// 装配失败（没有提示词）必须报错，而不是把空上下文发给 runtime。
	params.Prompt = "   "
	if _, err := s.buildEnhancedPiRequest(context.Background(), params); err == nil {
		t.Fatal("缺提示词的装配必须失败，不得静默降级成空上下文")
	}
}

// policyVerdictStates 读出 run 事件流里的验收结论（三态取值），按写入顺序。
func policyVerdictStates(t *testing.T, s *Service, userID, runID string) []string {
	t.Helper()
	states := make([]string, 0, 2)
	for _, event := range policyVerdictEvents(t, s, userID, runID) {
		if event.Type != "verdict" {
			continue
		}
		state, _ := event.Payload["verdict"].(string)
		states = append(states, state)
	}
	return states
}

// TestCloudAgentPolicyVerdictCoversEveryFinalizationPath 表驱动守住「每条收尾路径都有
// 验收结论」：逐条触发收尾路径，断言事件流里有 verdict 事件，且三态取值符合该路径的
// 语义（成功收尾 accepted，失败收尾 rejected）。
//
// 判据是行为性的（真跑收尾路径再读事件流），不是源码扫描：把某条路径的接线删掉，
// 对应行会红。表里的路径与 .planning/02-08-SUMMARY.md 的收尾路径清单一一对应。
func TestCloudAgentPolicyVerdictCoversEveryFinalizationPath(t *testing.T) {
	for _, testCase := range []struct {
		name        string
		wantVerdict string
		trigger     func(t *testing.T) (*Service, string)
	}{
		{
			name:        "完成终态",
			wantVerdict: "accepted",
			trigger: func(t *testing.T) (*Service, string) {
				s, _ := wiringTestService(t)
				runID := policyNewRunningRun(t, s, nil)
				if err := s.completeCloudAgentPiRun("user", runID); err != nil {
					t.Fatalf("收尾失败：%v", err)
				}
				return s, runID
			},
		},
		{
			name:        "失败终态",
			wantVerdict: "rejected",
			trigger: func(t *testing.T) (*Service, string) {
				s, _ := wiringTestService(t)
				runID := policyNewRunningRun(t, s, nil)
				s.failPiRunner(runID, "user", errors.New("上游 500"))
				return s, runID
			},
		},
		{
			name:        "必需动作未完成",
			wantVerdict: "rejected",
			trigger: func(t *testing.T) (*Service, string) {
				s, _ := wiringTestService(t)
				s.disablePiRuntime = true
				runID := policyNewRunningRun(t, s, func(state *cloudAgentRuntime) {
					state.Request.PermissionMode = "auto"
					state.Request.ActionContract = cloudAgentActionContract{RequiredTool: tool.DramaProjectCreate, Label: "创建短剧作品"}
				})
				// 第一次收尾只催办，第二次才判失败。
				if err := s.completeCloudAgentPiRun("user", runID); err != nil {
					t.Fatalf("收尾失败：%v", err)
				}
				policyMutateState(t, s, "user", runID, func(state *cloudAgentRuntime) {
					state.PiResumePrompt = ""
					state.RequiredActionNudged = true
				})
				if err := s.completeCloudAgentPiRun("user", runID); err != nil {
					t.Fatalf("收尾失败：%v", err)
				}
				return s, runID
			},
		},
		{
			name:        "最终回答后插话续步",
			wantVerdict: "accepted",
			trigger: func(t *testing.T) (*Service, string) {
				s, db, root := interjectionPiRoot(t)
				run, state := agentInterjectionState(t, s, root.ID)
				run.Status = "running"
				state.Request.Budget.MaxSteps = 1
				state.Step = 1
				state.PiAssistantResponses = 1
				state.Canonical.Messages = []map[string]any{
					{"role": "user", "content": "分析剧情"},
					{"role": "assistant", "content": "好的"},
				}
				interjectionSaveState(t, s, db, run, &state)
				s.settleCloudAgentPiFinalAnswer("user", root.ID)
				return s, root.ID
			},
		},
		{
			name:        "ask_user 提问收尾",
			wantVerdict: "accepted",
			trigger: func(t *testing.T) (*Service, string) {
				s, _ := wiringTestService(t)
				runID := policyNewRunningRun(t, s, func(state *cloudAgentRuntime) {
					call := cloudAgentCall{ID: "ask-1"}
					call.Function.Name = "ask_user"
					call.Function.Arguments = `{"question":"用哪个模型？","options":[{"label":"A"},{"label":"B"}]}`
					state.Calls = []cloudAgentCall{call}
					state.CallIndex = 0
				})
				run, err := s.repo.CloudAgent("user", runID)
				if err != nil {
					t.Fatalf("读取 run 失败：%v", err)
				}
				state, err := cloudAgentDecode(run)
				if err != nil {
					t.Fatalf("解码运行状态失败：%v", err)
				}
				if err := s.advanceCloudAgentTool(run, &state); err != nil {
					t.Fatalf("推进工具调用失败：%v", err)
				}
				return s, runID
			},
		},
		{
			name:        "压缩收尾（本轮被压成完成）",
			wantVerdict: "accepted",
			trigger: func(t *testing.T) (*Service, string) {
				s, _, root := reliableAgentRoot(t)
				run, state := decodeCloudAgentCompactionState(t, s, root.ID)
				state.Canonical.Messages = []map[string]any{{"role": "user", "content": "继续"}, {"role": "assistant", "content": "好的"}}
				state.ContextCompaction = &cloudAgentContextCompaction{Status: "requested", TurnCount: 2}
				state.ActiveTaskID = ""
				run = saveCloudAgentCompactionState(t, s, run, &state)
				run, state = decodeCloudAgentCompactionState(t, s, run.ID)
				if err := s.persistCloudAgentContextCheckpoint(run, &state, cloudAgentFallbackCheckpoint(&state), "manual", ""); err != nil {
					t.Fatalf("落压缩检查点失败：%v", err)
				}
				return s, root.ID
			},
		},
		{
			name:        "压缩中断保底收尾",
			wantVerdict: "rejected",
			trigger: func(t *testing.T) (*Service, string) {
				s, db, root := reliableAgentRoot(t)
				run, state := decodeCloudAgentCompactionState(t, s, root.ID)
				state.Canonical.Messages = []map[string]any{{"role": "user", "content": "继续"}, {"role": "assistant", "content": "好的"}}
				state.ContextCompaction = &cloudAgentContextCompaction{Status: "requested", Resume: true, TurnCount: 2}
				state.ActiveTaskID = ""
				run = saveCloudAgentCompactionState(t, s, run, &state)
				if err := db.Model(&model.CloudAgentExecution{}).Where("id = ?", root.ID).Update("status", "failed").Error; err != nil {
					t.Fatal(err)
				}
				run, state = decodeCloudAgentCompactionState(t, s, run.ID)
				if err := s.finalizeCloudAgentInterruptedCompaction(run, &state, "本轮在压缩期间结束，已使用服务端保底检查点"); err != nil {
					t.Fatalf("压缩中断收尾失败：%v", err)
				}
				return s, root.ID
			},
		},
		{
			name:        "共享失败收尾",
			wantVerdict: "rejected",
			trigger: func(t *testing.T) (*Service, string) {
				s, _ := wiringTestService(t)
				runID := policyNewRunningRun(t, s, nil)
				run, err := s.repo.CloudAgent("user", runID)
				if err != nil {
					t.Fatalf("读取 run 失败：%v", err)
				}
				state, err := cloudAgentDecode(run)
				if err != nil {
					t.Fatalf("解码运行状态失败：%v", err)
				}
				if err := s.failCloudAgent(run, &state, "达到模型调用上限，本轮已停止"); err != nil {
					t.Fatalf("失败收尾失败：%v", err)
				}
				return s, runID
			},
		},
		{
			name:        "页面观察超时",
			wantVerdict: "rejected",
			trigger: func(t *testing.T) (*Service, string) {
				s, _, _, _ := creationTestService(t)
				root, err := s.CreateCloudAgentRun("user", cloudAgentDramaPageRequest(&CloudAgentPageContext{Kind: "workspace", PageID: "home"}, "page-observation-timeout", "auto"), "")
				if err != nil {
					t.Fatalf("创建 run 失败：%v", err)
				}
				run, err := s.repo.CloudAgent("user", root.ID)
				if err != nil {
					t.Fatalf("读取 run 失败：%v", err)
				}
				call := cloudAgentStoryboardCall(t, tool.WorkspaceControl, "timeout-call", map[string]any{"action": "inspect"})
				state, err := cloudAgentDecode(run)
				if err != nil {
					t.Fatalf("解码运行状态失败：%v", err)
				}
				state.Canonical.Messages = []map[string]any{
					{"role": "assistant", "tool_calls": []map[string]any{{"id": call.ID, "function": map[string]any{"name": call.Function.Name, "arguments": call.Function.Arguments}}}},
					{"role": "tool", "tool_call_id": call.ID, "content": `{"status":"requested","control":{"action":"inspect"}}`},
				}
				state.PendingPageObservation = &cloudAgentPageObservation{CallID: call.ID, Tool: tool.WorkspaceControl, RequestedAt: time.Now().Add(-cloudAgentPageObservationTimeout - time.Second)}
				if err := s.repo.MutateCloudAgent("user", root.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
					current.Status = "waiting_user"
					return cloudAgentSave(current, &state)
				}); err != nil {
					t.Fatalf("摆进等待回执状态失败：%v", err)
				}
				run, err = s.repo.CloudAgent("user", root.ID)
				if err != nil {
					t.Fatalf("读取 run 失败：%v", err)
				}
				state, err = cloudAgentDecode(run)
				if err != nil {
					t.Fatalf("解码运行状态失败：%v", err)
				}
				if err := s.expireCloudAgentPageObservation(run, &state); err != nil {
					t.Fatalf("页面观察超时收尾失败：%v", err)
				}
				return s, root.ID
			},
		},
		{
			name:        "媒体失败收尾",
			wantVerdict: "rejected",
			trigger: func(t *testing.T) (*Service, string) {
				s, _, args := agentMediaFixture(t)
				run, state := agentMediaRun(t, s, args, "request_approval")
				state.Calls, state.CallIndex = []cloudAgentCall{agentMediaCall(args)}, 0
				if err := s.cloudAgentMediaError(run, &state, "admission", false, false, errors.New("上游拒绝")); err != nil {
					t.Fatalf("媒体失败收尾失败：%v", err)
				}
				return s, run.ID
			},
		},
		{
			name:        "用户取消收尾",
			wantVerdict: "rejected",
			trigger: func(t *testing.T) (*Service, string) {
				s, _, args := agentMediaFixture(t)
				s.closeApprovedCloudAgentMediaWaiters()
				run, _ := agentMediaRun(t, s, args, "request_approval")
				if err := s.CancelCloudAgent(context.Background(), "user", run.ID); err != nil {
					t.Fatalf("取消失败：%v", err)
				}
				return s, run.ID
			},
		},
		{
			name:        "宿主停机（terminate 路径）",
			wantVerdict: "rejected",
			trigger: func(t *testing.T) (*Service, string) {
				s, _ := wiringTestService(t)
				runID := policyNewRunningRun(t, s, nil)
				run, err := s.repo.CloudAgent("user", runID)
				if err != nil {
					t.Fatalf("读取 run 失败：%v", err)
				}
				state, decodeErr := cloudAgentDecode(run)
				if decodeErr != nil {
					t.Fatalf("解码运行态失败：%v", decodeErr)
				}
				if err := s.terminateCloudAgent(run, &state, "宿主停机，本轮已停止"); err != nil {
					t.Fatalf("停机失败：%v", err)
				}
				return s, runID
			},
		},
		{
			name:        "团队终态（失败）",
			wantVerdict: "rejected",
			trigger: func(t *testing.T) (*Service, string) {
				s, _ := wiringTestService(t)
				runID := policyNewRunningRun(t, s, nil)
				if err := s.mutateCloudAgentTeamRun("user", runID, "failed", "团队编排失败", nil); err != nil {
					t.Fatalf("写团队终态失败：%v", err)
				}
				return s, runID
			},
		},
		{
			name:        "团队终态（完成）",
			wantVerdict: "accepted",
			trigger: func(t *testing.T) (*Service, string) {
				s, _ := wiringTestService(t)
				runID := policyNewRunningRun(t, s, nil)
				if err := s.mutateCloudAgentTeamRun("user", runID, "completed", "", nil); err != nil {
					t.Fatalf("写团队终态失败：%v", err)
				}
				return s, runID
			},
		},
		{
			name:        "调度完成收尾",
			wantVerdict: "accepted",
			trigger: func(t *testing.T) (*Service, string) {
				s, db, root := reliableAgentRoot(t)
				run, state := decodeCloudAgentCompactionState(t, s, root.ID)
				task := model.Task{ID: "task-done", UserID: "user", ProjectID: state.Request.CanvasID, Operation: cloudAgentOperation, Status: model.TaskStatusSucceeded, ResultJSON: `{"text":"好的"}`}
				if err := db.Create(&task).Error; err != nil {
					t.Fatal(err)
				}
				state.ActiveTaskID = task.ID
				state.TaskIDs = []string{task.ID}
				state.Step = 1
				run = saveCloudAgentCompactionState(t, s, run, &state)
				if err := s.advanceCloudAgent(run); err != nil {
					t.Fatalf("推进失败：%v", err)
				}
				return s, root.ID
			},
		},
		{
			// 工具纠偏耗尽（清单第 16 行）：修正后的画布写入一直不合规，纠偏预算用尽后判死。
			name:        "工具纠偏耗尽",
			wantVerdict: "rejected",
			trigger: func(t *testing.T) (*Service, string) {
				s, db, _, _ := creationTestService(t)
				canvas := model.CanvasProject{ID: "agent-canvas", UserID: "user", PayloadJSON: `{"nodes":[],"connections":[]}`}
				if err := db.Create(&canvas).Error; err != nil {
					t.Fatal(err)
				}
				req := agentTestRequest()
				req.PermissionMode = "auto"
				// 独立幂等键：同一幂等键会被重放成同一个 run，这条路径要自己的 run。
				req.IdempotencyKey = fmt.Sprintf("policy-verdict-tool-repair-%d", time.Now().UnixNano())
				root, err := s.CreateCloudAgentRun("user", req, "")
				if err != nil {
					t.Fatalf("创建 run 失败：%v", err)
				}
				doc, _ := creationDocument(canvas.PayloadJSON)
				hash := cloudAgentCanvasHash(doc)
				bad := `{"snapshotHash":"` + hash + `","ops":[{"id":"note","nodeType":"text"}]}`
				load := func() (*model.CloudAgentExecution, cloudAgentRuntime) {
					t.Helper()
					run, err := s.repo.CloudAgent("user", root.ID)
					if err != nil {
						t.Fatalf("读取 run 失败：%v", err)
					}
					state, err := cloudAgentDecode(run)
					if err != nil {
						t.Fatalf("解码运行态失败：%v", err)
					}
					return run, state
				}
				advance := func() {
					t.Helper()
					if err := s.advanceCloudAgentByID("user", root.ID); err != nil {
						t.Fatalf("推进失败：%v", err)
					}
				}
				inject := func(id, tool, args string) {
					t.Helper()
					_, state := load()
					if state.ActiveTaskID == "" {
						t.Fatal("缺少续接任务")
					}
					call := cloudAgentCall{ID: id}
					call.Function.Name, call.Function.Arguments = tool, args
					body, _ := json.Marshal(map[string]any{"toolCalls": []cloudAgentCall{call}})
					if err := db.Model(&model.Task{}).Where("id = ?", state.ActiveTaskID).Updates(map[string]any{"status": model.TaskStatusSucceeded, "result_json": string(body)}).Error; err != nil {
						t.Fatal(err)
					}
					// 两步推进：先吃掉这次工具结果，再排下一轮模型任务（缺一次就没有续接任务）。
					advance()
					advance()
				}
				for attempt := 1; attempt <= cloudAgentToolAttemptLimit; attempt++ {
					inject(fmt.Sprintf("bad-%d", attempt), "canvas_apply_ops", bad)
					advance()
					if attempt == cloudAgentToolAttemptLimit {
						break
					}
					// 纠偏流程要求重新读一次画布再改：快照哈希变了才允许下一次写入。
					inject(fmt.Sprintf("read-%d", attempt), "canvas_get_state", `{}`)
					advance()
				}
				return s, root.ID
			},
		},
		{
			// 工具准入失败（清单第 17 行）：写入前置校验拒绝，run 直接判死。
			name:        "工具准入失败",
			wantVerdict: "rejected",
			trigger: func(t *testing.T) (*Service, string) {
				s, _ := wiringTestService(t)
				runID := policyNewRunningRun(t, s, nil)
				run, err := s.repo.CloudAgent("user", runID)
				if err != nil {
					t.Fatalf("读取 run 失败：%v", err)
				}
				state, decodeErr := cloudAgentDecode(run)
				if decodeErr != nil {
					t.Fatalf("解码运行态失败：%v", decodeErr)
				}
				// 准入失败在同一个检查点事务里落终态与事件（与生产路径同形）。
				err = s.repo.MutateCloudAgent("user", runID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
					return s.failCloudAgentAdmission(current, &state, runID, errors.New("工具准入失败：画布写入被拒"))
				})
				if err != nil {
					t.Fatalf("写准入失败终态失败：%v", err)
				}
				return s, runID
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			s, runID := testCase.trigger(t)
			states := policyVerdictStates(t, s, "user", runID)
			if len(states) == 0 {
				t.Fatalf("收尾路径 %q 没有写 verdict 事件", testCase.name)
			}
			last := states[len(states)-1]
			if last != testCase.wantVerdict {
				t.Fatalf("收尾路径 %q 的 verdict = %q，want %q（全部结论：%+v）", testCase.name, last, testCase.wantVerdict, states)
			}
		})
	}
}
