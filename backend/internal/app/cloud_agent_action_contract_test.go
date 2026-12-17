package app

import (
	"strings"
	"testing"

	agenttool "yingce/backend/internal/agent/tool"
)

func TestCloudAgentActionContractDetectsDirectDramaWrite(t *testing.T) {
	contract := cloudAgentActionContractFor("把刚才生成的小说直接写入短剧制作台", &CloudAgentPageContext{Kind: "workspace", PageID: "home"})
	if contract.RequiredTool != agenttool.DramaProjectCreate {
		t.Fatalf("required tool = %q", contract.RequiredTool)
	}
	if cloudAgentActionContractFor("帮我想一个短剧方向", &CloudAgentPageContext{Kind: "workspace", PageID: "home"}).RequiredTool != "" {
		t.Fatal("creative discussion was treated as an immediate write")
	}
}

func TestCloudAgentActionContractSeparatesQuestionsNegationsAndEpisodes(t *testing.T) {
	for _, prompt := range []string{
		"怎么创建短剧",
		"能不能直接写入短剧制作台",
		"不要创建短剧",
		"我想了解创建短剧的流程",
	} {
		if contract := cloudAgentActionContractFor(prompt, &CloudAgentPageContext{Kind: "workspace", PageID: "home"}); contract.RequiredTool != "" {
			t.Fatalf("prompt %q incorrectly required %s", prompt, contract.RequiredTool)
		}
	}
	if contract := cloudAgentActionContractFor("创建一个短剧项目", &CloudAgentPageContext{Kind: "workspace", PageID: "home"}); contract.RequiredTool != agenttool.DramaProjectCreate {
		t.Fatalf("project creation contract = %+v", contract)
	}
	if contract := cloudAgentActionContractFor("添加第三章正文", &CloudAgentPageContext{Kind: "drama", ProjectID: "project"}); contract.RequiredTool != agenttool.DramaEpisodeCreate {
		t.Fatalf("episode creation contract = %+v", contract)
	}
	if contract := cloudAgentActionContractFor("添加第三章正文", &CloudAgentPageContext{Kind: "workspace", PageID: "home"}); contract.RequiredTool != "" {
		t.Fatalf("episode creation escaped its drama page scope: %+v", contract)
	}
}

func TestCloudAgentActionContractRequiresARealToolReceipt(t *testing.T) {
	call := cloudAgentStoryboardCall(t, agenttool.DramaProjectCreate, "create", map[string]any{"title": "作品", "sourceText": "第一章 正文", "sourceFormat": "novel"})
	state := &cloudAgentRuntime{
		Request: CloudAgentRequest{ActionContract: cloudAgentActionContract{RequiredTool: agenttool.DramaProjectCreate}},
		Canonical: canonicalAgentRequest{Messages: []map[string]any{
			{"role": "assistant", "tool_calls": []map[string]any{{"id": call.ID, "function": map[string]any{"name": call.Function.Name, "arguments": call.Function.Arguments}}}},
			{"role": "tool", "tool_call_id": call.ID, "content": `{"status":"requested"}`},
		}},
	}
	if cloudAgentActionContractSatisfied(state) {
		t.Fatal("a requested but unapplied tool receipt satisfied the contract")
	}
	state.Canonical.Messages[1]["content"] = `{"status":"applied","projectId":"project-1"}`
	if !cloudAgentActionContractSatisfied(state) {
		t.Fatal("applied tool receipt did not satisfy the contract")
	}
}

// 必需工具在本 run 不可用时不得留下契约：否则收尾闸会在模型没调用那个工具时把整轮判失败，
// 而模型这一轮根本拿不到该工具——成败取决于模型碰巧怎么回，是随机不是判据。
//
// 反例注释：如果去掉 cloudAgentActionContractForRun 的可用性判定，下面 read_only 的两行
// 会拿到 drama_project_create 并失败。
func TestCloudAgentActionContractClearedWhenRequiredToolUnavailable(t *testing.T) {
	// 真实触发文本：模型输出里带「短剧」+「立」（立刻）即被推导成创建短剧作品。
	prompt := "你是团队成员 worker（角色 worker）。\n任务：团队任务\n任务说明：趁现在灵感正盛，正是构思短剧开局的绝佳契机，请立刻着手搭起最抓人的那一幕。\n只回复最终结果本身（一句话即可），不要调用任何工具，不要复述任务。"
	if contract := cloudAgentActionContractFor(prompt, nil); contract.RequiredTool != agenttool.DramaProjectCreate {
		t.Fatalf("前置条件被破坏：这条提示词应推导出必需工具，实际 %+v", contract)
	}

	// read_only 的平台级 run：写工具不进工具集，契约必须被清掉。
	readOnly := CloudAgentRequest{Prompt: prompt, PermissionMode: "read_only"}
	if contract := cloudAgentActionContractForRun(readOnly); contract.RequiredTool != "" || contract.Label != "" {
		t.Fatalf("read_only run 不得留下不可满足的契约：%+v", contract)
	}
	// 同一提示词在可写 run 上契约原样保留：可用性判定不是无差别清空。
	writable := CloudAgentRequest{Prompt: prompt, PermissionMode: "auto"}
	if contract := cloudAgentActionContractForRun(writable); contract.RequiredTool != agenttool.DramaProjectCreate {
		t.Fatalf("工具可用时契约必须保留：%+v", contract)
	}
	// 短剧集工具需要短剧页面上下文：没有该上下文时同样不设契约。
	episode := CloudAgentRequest{Prompt: "添加第三章正文", PermissionMode: "auto", PageContext: &CloudAgentPageContext{Kind: "drama", ProjectID: "project"}}
	if contract := cloudAgentActionContractForRun(episode); contract.RequiredTool != agenttool.DramaEpisodeCreate {
		t.Fatalf("短剧页面上集工具可用，契约应保留：%+v", contract)
	}
	if contract := cloudAgentActionContractForRun(CloudAgentRequest{Prompt: "添加第三章正文", PermissionMode: "auto", PageContext: &CloudAgentPageContext{Kind: "workspace", PageID: "home"}}); contract.RequiredTool != "" {
		t.Fatalf("非短剧页面不得留下集工具契约：%+v", contract)
	}
	// 不推导契约的提示词不受影响。
	if contract := cloudAgentActionContractForRun(CloudAgentRequest{Prompt: "帮我想一个短剧方向", PermissionMode: "read_only"}); contract.RequiredTool != "" {
		t.Fatalf("讨论类提示词不应产生契约：%+v", contract)
	}
}

// actionContractDecode 读回运行状态（测试用）。
func actionContractDecode(t *testing.T, s *Service, runID string) cloudAgentRuntime {
	t.Helper()
	run, err := s.repo.CloudAgent("user", runID)
	if err != nil {
		t.Fatalf("读取 run 失败：%v", err)
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		t.Fatalf("解码运行状态失败：%v", err)
	}
	return state
}

// actionContractEvents 读出 run 的某一类事件。
func actionContractEvents(t *testing.T, s *Service, runID, kind string) []CloudAgentEvent {
	t.Helper()
	view, err := s.CloudAgentRun("user", runID, CloudAgentRunViewOptions{FromStart: true, EventLimit: 500})
	if err != nil {
		t.Fatalf("读取 run 事件失败：%v", err)
	}
	out := make([]CloudAgentEvent, 0, 4)
	for _, event := range view.Events {
		if event.Type == kind {
			out = append(out, event)
		}
	}
	return out
}

// 收尾闸可用性兜底（票 01-20 T2）：必需工具在本 run 不可用时不得把整轮判失败，
// 改为按「无契约」收尾并留一条可读诊断。
//
// 反例说明：本用例单独存在会被「契约没满足就放行」的实现骗过——所以必须与
// TestCloudAgentActionContractFinalGateStillFailsWhenToolAvailableAndUncalled 成对存在。
func TestCloudAgentActionContractFinalGateSkipsUnavailableRequiredTool(t *testing.T) {
	s, _ := wiringTestService(t)
	s.disablePiRuntime = true
	runID := policyNewRunningRun(t, s, func(state *cloudAgentRuntime) {
		state.Request.PermissionMode = "read_only"
		state.Request.ActionContract = cloudAgentActionContract{RequiredTool: agenttool.DramaProjectCreate, Label: "创建短剧作品"}
	})

	// 前置：契约确实落库，且该工具在本 run 确实不可用（否则本用例测不到兜底）。
	before := actionContractDecode(t, s, runID)
	if before.Request.ActionContract.RequiredTool != agenttool.DramaProjectCreate {
		t.Fatalf("前置被破坏：契约未落库：%+v", before.Request.ActionContract)
	}
	if cloudAgentToolAllowed(before.Request, agenttool.DramaProjectCreate) {
		t.Fatal("前置被破坏：read_only run 上写工具必须不可用")
	}
	if cloudAgentActionContractSatisfied(&before) {
		t.Fatal("前置被破坏：模型没调工具时契约不得被满足")
	}

	if err := s.completeCloudAgentPiRun("user", runID); err != nil {
		t.Fatalf("收尾失败：%v", err)
	}
	execution, err := s.repo.CloudAgent("user", runID)
	if err != nil {
		t.Fatalf("读取 run 失败：%v", err)
	}
	if execution.Status == "failed" {
		t.Fatalf("必需工具不可用时不得把整轮判失败：status=%s failure=%s", execution.Status, execution.FailureMessage)
	}
	if execution.Status != "completed" {
		t.Fatalf("按无契约收尾应正常完成：status=%s failure=%s", execution.Status, execution.FailureMessage)
	}

	skipped := actionContractEvents(t, s, runID, "required_action_skipped")
	if len(skipped) != 1 {
		t.Fatalf("必须写恰好一条 required_action_skipped 诊断事件：%+v", skipped)
	}
	if skipped[0].Payload["reason"] != "required_tool_unavailable" {
		t.Fatalf("诊断事件 reason = %+v，want required_tool_unavailable", skipped[0].Payload)
	}
	if skipped[0].Payload["requiredTool"] != agenttool.DramaProjectCreate {
		t.Fatalf("诊断事件必须点名必需工具：%+v", skipped[0].Payload)
	}
	if failures := actionContractEvents(t, s, runID, "run_failed"); len(failures) != 0 {
		t.Fatalf("不得写 run_failed：%+v", failures)
	}
}

// 防「兜底被写成放宽」的反例：必需工具在本 run 可用、模型没调工具时，收尾闸必须
// 先催办一次，催办后仍无真实成功回执必须判失败——工具可用时严格性逐字不变。
func TestCloudAgentActionContractFinalGateStillFailsWhenToolAvailableAndUncalled(t *testing.T) {
	s, _ := wiringTestService(t)
	s.disablePiRuntime = true
	runID := policyNewRunningRun(t, s, func(state *cloudAgentRuntime) {
		state.Request.PermissionMode = "auto"
		state.Request.ActionContract = cloudAgentActionContract{RequiredTool: agenttool.DramaProjectCreate, Label: "创建短剧作品"}
	})

	// 前置：工具可用且契约未被满足。
	before := actionContractDecode(t, s, runID)
	if !cloudAgentToolAllowed(before.Request, agenttool.DramaProjectCreate) {
		t.Fatal("前置被破坏：可写 run 上该工具必须可用")
	}
	if cloudAgentActionContractSatisfied(&before) {
		t.Fatal("前置被破坏：模型没调工具时契约不得被满足")
	}

	// 第一步：先催办一次，不判失败。
	if err := s.completeCloudAgentPiRun("user", runID); err != nil {
		t.Fatalf("收尾失败：%v", err)
	}
	nudged := actionContractDecode(t, s, runID)
	if !nudged.RequiredActionNudged {
		t.Fatal("工具可用且模型没调工具时必须先催办")
	}
	if nudged.PiResumePrompt == "" {
		t.Fatal("催办必须写恢复提示词")
	}
	first, err := s.repo.CloudAgent("user", runID)
	if err != nil {
		t.Fatalf("读取 run 失败：%v", err)
	}
	if first.Status == "failed" {
		t.Fatalf("催办阶段不得直接判失败：status=%s failure=%s", first.Status, first.FailureMessage)
	}
	if skipped := actionContractEvents(t, s, runID, "required_action_skipped"); len(skipped) != 0 {
		t.Fatalf("工具可用时兜底不得生效：%+v", skipped)
	}

	// 第二步：催办后仍无真实回执 → 判失败。
	policyMutateState(t, s, "user", runID, func(state *cloudAgentRuntime) {
		state.PiResumePrompt = ""
		state.RequiredActionNudged = true
		state.PiAssistantResponses = 1
	})
	if err := s.completeCloudAgentPiRun("user", runID); err != nil {
		t.Fatalf("收尾失败：%v", err)
	}
	execution, err := s.repo.CloudAgent("user", runID)
	if err != nil {
		t.Fatalf("读取 run 失败：%v", err)
	}
	if execution.Status != "failed" {
		t.Fatalf("工具可用、催办后仍无真实回执必须判失败：status=%s", execution.Status)
	}
	if !strings.Contains(execution.FailureMessage, "用户要求的实际操作尚未完成") {
		t.Fatalf("失败理由必须说明必需操作未完成：%q", execution.FailureMessage)
	}
	failed := actionContractEvents(t, s, runID, "run_failed")
	if len(failed) != 1 || failed[0].Payload["reason"] != "required_action_not_completed" {
		t.Fatalf("必须写一条 reason=required_action_not_completed 的 run_failed：%+v", failed)
	}
}

// 工具可用且模型调了工具（真实成功回执）时正常收尾：兜底不介入、闸也不误判。
func TestCloudAgentActionContractFinalGateCompletesWithAppliedToolReceipt(t *testing.T) {
	s, _ := wiringTestService(t)
	s.disablePiRuntime = true
	call := cloudAgentStoryboardCall(t, agenttool.DramaProjectCreate, "create", map[string]any{"title": "作品", "sourceText": "第一章 正文", "sourceFormat": "novel"})
	runID := policyNewRunningRun(t, s, func(state *cloudAgentRuntime) {
		state.Request.PermissionMode = "auto"
		state.Request.ActionContract = cloudAgentActionContract{RequiredTool: agenttool.DramaProjectCreate, Label: "创建短剧作品"}
		state.Canonical.Messages = []map[string]any{
			{"role": "assistant", "tool_calls": []map[string]any{{"id": call.ID, "function": map[string]any{"name": call.Function.Name, "arguments": call.Function.Arguments}}}},
			{"role": "tool", "tool_call_id": call.ID, "content": `{"status":"applied","projectId":"project-1"}`},
		}
	})

	// 前置：工具可用，且 applied 回执确实满足契约。
	before := actionContractDecode(t, s, runID)
	if !cloudAgentToolAllowed(before.Request, agenttool.DramaProjectCreate) {
		t.Fatal("前置被破坏：可写 run 上该工具必须可用")
	}
	if !cloudAgentActionContractSatisfied(&before) {
		t.Fatal("前置被破坏：applied 回执必须满足契约")
	}

	if err := s.completeCloudAgentPiRun("user", runID); err != nil {
		t.Fatalf("收尾失败：%v", err)
	}
	execution, err := s.repo.CloudAgent("user", runID)
	if err != nil {
		t.Fatalf("读取 run 失败：%v", err)
	}
	if execution.Status != "completed" {
		t.Fatalf("工具可用且已拿到真实成功回执必须正常收尾：status=%s failure=%s", execution.Status, execution.FailureMessage)
	}
	if skipped := actionContractEvents(t, s, runID, "required_action_skipped"); len(skipped) != 0 {
		t.Fatalf("契约已被满足时兜底不得生效：%+v", skipped)
	}
	if failed := actionContractEvents(t, s, runID, "run_failed"); len(failed) != 0 {
		t.Fatalf("不得写 run_failed：%+v", failed)
	}
}
