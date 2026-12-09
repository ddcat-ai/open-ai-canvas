package app

// 票 01-13 T2 的验收测试：任务级团队配置 + 宿主编排入口。
// 成员执行器在测试里替换成假实现：不调模型、不起进程，只验证编排与持久化事实。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/agent/dramagon"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// teamMemberCall 记录一次成员执行（宿主侧收到的成员元数据与任务）。
type teamMemberCall struct {
	memberID  string
	role      string
	adapter   string
	model     string
	workspace string
	taskID    string
	taskBody  string
}

// withFakeTeamMemberRunner 把成员执行替换成假实现，返回调用记录读取函数。
func withFakeTeamMemberRunner(t *testing.T, outputs map[string]string, errs map[string]error) func() []teamMemberCall {
	t.Helper()
	var mu sync.Mutex
	calls := make([]teamMemberCall, 0, 2)
	previous := cloudAgentTeamMemberRunner
	cloudAgentTeamMemberRunner = func(_ *Service, _ context.Context, _ string, _ CloudAgentRequest, _ string, member dramagon.Member, task dramagon.Task) (string, error) {
		mu.Lock()
		calls = append(calls, teamMemberCall{
			memberID: member.ID, role: string(member.Role), adapter: member.Adapter, model: member.Model,
			workspace: member.Workspace, taskID: task.ID, taskBody: task.Body,
		})
		mu.Unlock()
		if err, ok := errs[member.ID]; ok && err != nil {
			return "", err
		}
		return outputs[member.ID], nil
	}
	t.Cleanup(func() { cloudAgentTeamMemberRunner = previous })
	return func() []teamMemberCall {
		mu.Lock()
		defer mu.Unlock()
		return append([]teamMemberCall(nil), calls...)
	}
}

func teamRunConfig() *CloudAgentRunConfig {
	return &CloudAgentRunConfig{Team: []CloudAgentTeamMember{
		{ID: "manager", Role: "manager", Adapter: "dsh", Model: "model-manager", Workspace: "wt-manager"},
		{ID: "worker", Role: "worker", Adapter: "claude-code", Model: "model-worker", Workspace: "wt-worker"},
	}}
}

func teamTestRequest() CloudAgentRequest {
	req := agentTestRequest()
	req.Prompt = "把一句话扩成两句"
	req.RunConfig = teamRunConfig()
	return req
}

// teamCanvasRunConfig 是「成员真的起 run」的团队配置：成员模型取测试目录里已有的模型
// （成员 run 走既有 run 链路，模型必须能解析）。
func teamCanvasRunConfig() *CloudAgentRunConfig {
	return &CloudAgentRunConfig{Team: []CloudAgentTeamMember{
		{ID: "manager", Role: "manager", Adapter: "dsh", Model: "text-test", Workspace: "wt-manager"},
		{ID: "worker", Role: "worker", Adapter: "claude-code", Model: "text-test", Workspace: "wt-worker"},
	}}
}

// teamCanvasTestRequest 是绑定画布、成员真的起 run 的团队请求。
func teamCanvasTestRequest() CloudAgentRequest {
	req := agentTestRequest()
	req.Prompt = "把一句话扩成两句"
	req.RunConfig = teamCanvasRunConfig()
	return req
}

// multiWorkerTestRequest 是一个 manager + 两个 worker 的团队请求。
func multiWorkerTestRequest() CloudAgentRequest {
	req := agentTestRequest()
	req.Prompt = "把一句话扩成两句"
	req.RunConfig = &CloudAgentRunConfig{Team: []CloudAgentTeamMember{
		{ID: "manager", Role: "manager", Adapter: "dsh", Model: "model-manager", Workspace: "wt-manager"},
		{ID: "worker-a", Role: "worker", Adapter: "claude-code", Model: "model-a", Workspace: "wt-a"},
		{ID: "worker-b", Role: "worker", Adapter: "codex", Model: "model-b", Workspace: "wt-b"},
	}}
	return req
}

// completeCloudAgentTeamMemberRun 把成员 run 置为终态并写入助手回复（模拟成员真的跑完）。
func completeCloudAgentTeamMemberRun(s *Service, userID, runID, text string) error {
	execution, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return err
	}
	state, err := cloudAgentDecode(execution)
	if err != nil {
		return err
	}
	state.event(runID, "assistant_message", map[string]any{"text": text})
	return s.repo.MutateCloudAgent(userID, runID, execution.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		current.Status = "completed"
		return cloudAgentSave(current, &state)
	})
}

// waitCloudAgentTeamTerminal 轮询到 run 终态（团队编排写终态，不走单会话收尾）。
func waitCloudAgentTeamTerminal(t *testing.T, s *Service, userID, runID string) *model.CloudAgentExecution {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		run, err := s.repo.CloudAgent(userID, runID)
		if err != nil {
			t.Fatalf("读取团队 run 失败：%v", err)
		}
		if cloudAgentRunTerminal(run.Status) {
			return run
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("团队 run %s 未在上限内收敛", runID)
	return nil
}

// teamEvents 读出 run 的全部事件（按类型分组便于断言）。
func teamEvents(t *testing.T, s *Service, userID, runID string) []CloudAgentEvent {
	t.Helper()
	view, err := s.CloudAgentRun(userID, runID, CloudAgentRunViewOptions{FromStart: true, EventLimit: 500})
	if err != nil {
		t.Fatalf("读取团队 run 事件失败：%v", err)
	}
	return view.Events
}

func eventsOfKind(events []CloudAgentEvent, kind string) []CloudAgentEvent {
	out := make([]CloudAgentEvent, 0, len(events))
	for _, event := range events {
		if event.Type == kind {
			out = append(out, event)
		}
	}
	return out
}

// 1. 缺省零语义：请求体与今天逐字节一致（runConfig / team 键都不出现）。
func TestCloudAgentTeamDefaultRequestUnchanged(t *testing.T) {
	encoded, err := json.Marshal(CloudAgentRequest{})
	if err != nil {
		t.Fatalf("序列化缺省请求失败: %v", err)
	}
	if strings.Contains(string(encoded), "runConfig") || strings.Contains(string(encoded), "team") {
		t.Fatalf("缺省请求体不得出现 runConfig / team 键: %s", encoded)
	}
	// 显式配置只有 runtime 时，team 键同样不出现（omitempty）。
	explicit, err := json.Marshal(CloudAgentRequest{RunConfig: &CloudAgentRunConfig{Runtime: "dramagon"}})
	if err != nil {
		t.Fatalf("序列化显式配置失败: %v", err)
	}
	if !strings.Contains(string(explicit), `"runConfig":{"runtime":"dramagon"}`) {
		t.Fatalf("显式 runtime 的请求体 = %s, want 含 {\"runtime\":\"dramagon\"}", explicit)
	}
	if strings.Contains(string(explicit), "team") {
		t.Fatalf("未配置团队时不得出现 team 键: %s", explicit)
	}
	service := &Service{dataDir: t.TempDir()}
	config, err := service.ResolveRunConfig(CloudAgentRunConfig{})
	if err != nil {
		t.Fatalf("ResolveRunConfig(空配置) error = %v, want nil", err)
	}
	if !config.IsZero() {
		t.Fatalf("ResolveRunConfig(空配置) = %+v, want 零值配置", config)
	}
	members, err := service.ResolveTeamMembers(CloudAgentRunConfig{})
	if err != nil || members != nil {
		t.Fatalf("缺省团队配置应返回 nil 成员且无错误：%+v / %v", members, err)
	}
}

// 2. 团队配置校验：非法团队在建 run 之前被拒，合法团队归一化成 dramagon.Member。
func TestCloudAgentTeamConfigValidation(t *testing.T) {
	service := &Service{dataDir: t.TempDir()}
	valid := []CloudAgentTeamMember{
		{ID: "manager", Role: "manager", Adapter: "dsh", Model: "model-a", Workspace: "wt-manager"},
		{ID: "worker", Role: "worker", Adapter: "codex", Model: "model-b"},
	}
	members, err := service.ResolveTeamMembers(CloudAgentRunConfig{Team: valid})
	if err != nil {
		t.Fatalf("合法团队配置被拒：%v", err)
	}
	if len(members) != 2 || members[0].Role != dramagon.RoleManager || members[1].Role != dramagon.RoleWorker {
		t.Fatalf("成员归一化不符：%+v", members)
	}
	if members[0].Adapter == members[1].Adapter || members[0].Model == members[1].Model {
		t.Fatalf("两个成员应使用不同 adapter 与不同模型：%+v", members)
	}

	invalid := map[string][]CloudAgentTeamMember{
		"缺 manager": {{ID: "w", Role: "worker", Adapter: "codex", Model: "m"}},
		"缺 worker":  {{ID: "m", Role: "manager", Adapter: "dsh", Model: "m"}},
		"重复 ID":     {{ID: "m", Role: "manager", Adapter: "dsh", Model: "m"}, {ID: "m", Role: "worker", Adapter: "codex", Model: "m2"}},
		"非法角色":      {{ID: "m", Role: "boss", Adapter: "dsh", Model: "m"}, {ID: "w", Role: "worker", Adapter: "codex", Model: "m2"}},
		"空 adapter": {{ID: "m", Role: "manager", Model: "m"}, {ID: "w", Role: "worker", Adapter: "codex", Model: "m2"}},
		"空模型":       {{ID: "m", Role: "manager", Adapter: "dsh"}, {ID: "w", Role: "worker", Adapter: "codex", Model: "m2"}},
		"工作空间逃逸":    {{ID: "m", Role: "manager", Adapter: "dsh", Model: "m", Workspace: "../escape"}, {ID: "w", Role: "worker", Adapter: "codex", Model: "m2"}},
		"成员数超过安全上限": manyTeamMembers(service.cloudAgentTeamMaxMembers() + 1),
	}
	for name, team := range invalid {
		t.Run(name, func(t *testing.T) {
			if _, err := service.ResolveTeamMembers(CloudAgentRunConfig{Team: team}); err == nil {
				t.Fatalf("%s：非法团队配置必须被拒绝", name)
			}
			// ResolveRunConfig 与团队校验同源：非法团队不得拿到可用的零值配置继续走默认链路。
			if config, err := service.ResolveRunConfig(CloudAgentRunConfig{Team: team}); err == nil || !config.IsZero() {
				t.Fatalf("%s：ResolveRunConfig 必须报错并返回零值配置（got %+v / %v）", name, config, err)
			}
		})
	}
}

func manyTeamMembers(count int) []CloudAgentTeamMember {
	members := make([]CloudAgentTeamMember, 0, count)
	for i := 0; i < count; i++ {
		role := "worker"
		if i == 0 {
			role = "manager"
		}
		members = append(members, CloudAgentTeamMember{ID: "m" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Role: role, Adapter: "dsh", Model: "model"})
	}
	return members
}

// 3. 非法团队配置在建 run 之前被拒，不留下任何任务。
func TestCloudAgentTeamInvalidConfigRejectedBeforeCreatingRun(t *testing.T) {
	s, db := wiringTestService(t)
	req := agentTestRequest()
	req.RunConfig = &CloudAgentRunConfig{Team: []CloudAgentTeamMember{{ID: "solo", Role: "worker", Adapter: "codex", Model: "m"}}}
	if _, err := s.CreateCloudAgentRun("user", req, ""); err == nil {
		t.Fatal("缺 manager 的团队配置必须在建 run 前被拒绝")
	}
	var tasks int64
	if err := db.Model(&model.Task{}).Where("operation = ?", cloudAgentOperation).Count(&tasks).Error; err != nil {
		t.Fatalf("统计任务失败: %v", err)
	}
	if tasks != 0 {
		t.Fatalf("非法团队配置不得创建 run，got %d 个 cloud_agent 任务", tasks)
	}
}

//  4. Truth 1：带团队配置的 run 起两个成员（不同模型与工作空间）并经 mailbox 收敛，
//     消息无重复投递、等待无泄漏，run 终态由宿主写入。
func TestCloudAgentTeamRunCollaboratesViaMailbox(t *testing.T) {
	s, _ := wiringTestService(t)
	calls := withFakeTeamMemberRunner(t, map[string]string{"manager": "派给 worker 的活", "worker": "干完了"}, nil)

	run, err := s.CreateCloudAgentRun("user", teamTestRequest(), "")
	if err != nil {
		t.Fatalf("创建团队 run 失败：%v", err)
	}
	if !s.startCloudAgentTeamRun("user", run.ID) {
		t.Fatal("带团队配置的 run 必须由团队编排接管")
	}
	execution := waitCloudAgentTeamTerminal(t, s, "user", run.ID)
	if execution.Status != "completed" {
		t.Fatalf("团队 run 终态 = %q，want completed（failure=%q）", execution.Status, execution.FailureMessage)
	}

	// 两个成员各自独立执行一次：不同 adapter / 模型 / 工作空间。
	recorded := calls()
	if len(recorded) != 2 {
		t.Fatalf("成员执行次数 = %d，want 2：%+v", len(recorded), recorded)
	}
	if recorded[0].memberID != "manager" || recorded[1].memberID != "worker" {
		t.Fatalf("成员执行顺序不符：%+v", recorded)
	}
	if recorded[0].model == recorded[1].model || recorded[0].adapter == recorded[1].adapter || recorded[0].workspace == recorded[1].workspace {
		t.Fatalf("两个成员必须用不同 adapter / 模型 / 工作空间：%+v / %+v", recorded[0], recorded[1])
	}
	if recorded[1].taskBody != "派给 worker 的活" {
		t.Fatalf("worker 的任务正文应是 manager 的执行结果：%q", recorded[1].taskBody)
	}

	events := teamEvents(t, s, "user", run.ID)
	if len(eventsOfKind(events, "team_started")) != 1 {
		t.Fatalf("应恰好有一条 team_started 事件：%+v", events)
	}
	messages := eventsOfKind(events, "team_message")
	assigned, reported := 0, 0
	seen := map[string]int{}
	for _, event := range messages {
		memberID, _ := event.Payload["memberId"].(string)
		messageID, _ := event.Payload["messageId"].(string)
		kind, _ := event.Payload["kind"].(string)
		if messageID == "" {
			t.Fatalf("team_message 缺少 messageId：%+v", event.Payload)
		}
		seen[memberID+"\x00"+messageID]++
		if seen[memberID+"\x00"+messageID] > 1 {
			t.Fatalf("消息 %s 被成员 %s 收到两次", messageID, memberID)
		}
		switch kind {
		case dramagon.KindTaskAssigned:
			assigned++
		case dramagon.KindTaskReported:
			reported++
		}
	}
	if assigned == 0 || reported == 0 {
		t.Fatalf("应至少有 1 条 manager 派发与 1 条 worker 回报：assigned=%d reported=%d", assigned, reported)
	}

	completed := eventsOfKind(events, "team_completed")
	if len(completed) != 1 {
		t.Fatalf("应恰好有一条 team_completed 事件：%+v", events)
	}
	payload := completed[0].Payload
	if converged, _ := payload["converged"].(bool); !converged {
		t.Fatalf("任务板未收敛：%+v", payload)
	}
	if waiters, _ := payload["parkedWaiters"].(float64); waiters != 0 {
		t.Fatalf("收敛后仍有 %v 个 waiter 留在 park 表", payload["parkedWaiters"])
	}
	if duplicates, _ := payload["duplicates"].([]any); len(duplicates) != 0 {
		t.Fatalf("同一消息被重复投递：%+v", duplicates)
	}
	board, _ := payload["board"].([]any)
	if len(board) != 1 {
		t.Fatalf("任务板应只有一条任务：%+v", payload["board"])
	}
	task, _ := board[0].(map[string]any)
	if task["from"] != "manager" || task["assignee"] != "worker" || task["status"] != string(dramagon.TaskDone) || task["result"] != "干完了" {
		t.Fatalf("任务板状态不符：%+v", task)
	}
}

// 5. 调度分叉：带团队配置的 run 走团队编排、不起单会话；不带团队配置的 run 逐字保持今天行为。
func TestCloudAgentTeamCoordinatorRoutesTeamRun(t *testing.T) {
	s, _ := wiringTestService(t)
	calls := withFakeTeamMemberRunner(t, map[string]string{"manager": "派活", "worker": "完成"}, nil)

	teamRun, err := s.CreateCloudAgentRun("user", teamTestRequest(), "")
	if err != nil {
		t.Fatalf("创建团队 run 失败：%v", err)
	}
	// 生产漏斗：startCloudAgentPi 是 create / replay / recovery / resume 的唯一入口。
	s.disablePiRuntime = false
	s.startCloudAgentPi("user", teamRun.ID)
	execution := waitCloudAgentTeamTerminal(t, s, "user", teamRun.ID)
	if execution.Status != "completed" {
		t.Fatalf("团队 run 终态 = %q，want completed（failure=%q）", execution.Status, execution.FailureMessage)
	}
	if len(calls()) != 2 {
		t.Fatalf("团队 run 应由团队编排执行两个成员：%+v", calls())
	}

	// 不带团队配置：分叉必须返回 false，交给今天的单会话链路（这里只断言不接管）。
	plainRequest := agentTestRequest()
	plainRequest.IdempotencyKey = "agent-team-plain-key"
	plainRun, err := s.CreateCloudAgentRun("user", plainRequest, "")
	if err != nil {
		t.Fatalf("创建缺省 run 失败：%v", err)
	}
	if s.startCloudAgentTeamRun("user", plainRun.ID) {
		t.Fatal("不带团队配置的 run 不得被团队编排接管")
	}
	// 终态 run（含待清理）同样不接管：收尾仍走既有路径。
	if s.startCloudAgentTeamRun("user", teamRun.ID) {
		t.Fatal("终态 run 不得被团队编排再次接管")
	}
}

// 6. 成员执行失败：任务板收敛到 failed，宿主写失败终态，成员事实落进父 run。
func TestCloudAgentTeamMemberFailureWritesFailedRun(t *testing.T) {
	s, _ := wiringTestService(t)
	withFakeTeamMemberRunner(t, map[string]string{"manager": "派活"}, map[string]error{"worker": errors.New("模型不可用")})

	run, err := s.CreateCloudAgentRun("user", teamTestRequest(), "")
	if err != nil {
		t.Fatalf("创建团队 run 失败：%v", err)
	}
	if !s.startCloudAgentTeamRun("user", run.ID) {
		t.Fatal("带团队配置的 run 必须由团队编排接管")
	}
	execution := waitCloudAgentTeamTerminal(t, s, "user", run.ID)
	if execution.Status != "failed" {
		t.Fatalf("成员失败时 run 终态 = %q，want failed", execution.Status)
	}
	events := teamEvents(t, s, "user", run.ID)
	completed := eventsOfKind(events, "team_completed")
	if len(completed) != 1 {
		t.Fatalf("失败的一轮也应写出 team_completed：%+v", events)
	}
	board, _ := completed[0].Payload["board"].([]any)
	if len(board) != 1 {
		t.Fatalf("任务板应有一条失败任务：%+v", completed[0].Payload["board"])
	}
	task, _ := board[0].(map[string]any)
	if task["status"] != string(dramagon.TaskFailed) {
		t.Fatalf("任务板状态应为 failed：%+v", task)
	}
}

// 7. 进程重启后的恢复：续跑同一轮团队协作——已执行的成员按幂等键复用既有 run，
//
//	不重新执行、不重复计费；编排事实不重复写。
func TestCloudAgentTeamResumesAfterProcessRestart(t *testing.T) {
	s, db := wiringTestService(t)
	// 成员 run 由测试自己收尾：不启动真实运行时。
	s.disablePiRuntime = true
	// 成员执行器：真实建成员 run（走既有 run 链路）并把它置为终态。
	// 「重启前跑过一轮」的事实因此落在库里，续跑才有已执行的成员可复用。
	var mu sync.Mutex
	executed := 0
	previous := cloudAgentTeamMemberRunner
	cloudAgentTeamMemberRunner = func(s *Service, _ context.Context, userID string, parent CloudAgentRequest, parentRunID string, member dramagon.Member, task dramagon.Task) (string, error) {
		mu.Lock()
		executed++
		mu.Unlock()
		req := cloudAgentTeamMemberRequest(parent, parentRunID, member, task)
		run, err := s.CreateCloudAgentRun(userID, req, "")
		if err != nil {
			return "", err
		}
		text := member.ID + " 的结果"
		if err := completeCloudAgentTeamMemberRun(s, userID, run.ID, text); err != nil {
			return "", err
		}
		return text, nil
	}
	t.Cleanup(func() { cloudAgentTeamMemberRunner = previous })

	run, err := s.CreateCloudAgentRun("user", teamCanvasTestRequest(), "")
	if err != nil {
		t.Fatalf("创建团队 run 失败：%v", err)
	}
	if !s.startCloudAgentTeamRun("user", run.ID) {
		t.Fatal("带团队配置的 run 必须由团队编排接管")
	}
	execution := waitCloudAgentTeamTerminal(t, s, "user", run.ID)
	if execution.Status != "completed" {
		t.Fatalf("团队 run 终态 = %q，want completed（failure=%q）", execution.Status, execution.FailureMessage)
	}
	mu.Lock()
	executedBefore := executed
	mu.Unlock()
	if executedBefore == 0 {
		t.Fatal("第一轮没有执行任何成员")
	}
	var billsBefore, tasksBefore int64
	if err := db.Model(&model.BillingOrder{}).Count(&billsBefore).Error; err != nil {
		t.Fatalf("统计计费单失败：%v", err)
	}
	if err := db.Model(&model.Task{}).Where("operation = ?", cloudAgentOperation).Count(&tasksBefore).Error; err != nil {
		t.Fatalf("统计任务失败：%v", err)
	}

	// 模拟进程在整轮收尾前重启：父 run 还停在运行中，成员已经跑完。
	// 已写入的事件保留——续跑不得重复写同一件编排事实。
	if err := db.Model(&model.CloudAgentExecution{}).Where("id = ?", run.ID).Update("status", "running").Error; err != nil {
		t.Fatalf("重置父 run 状态失败：%v", err)
	}
	members, err := s.ResolveTeamMembers(*teamCanvasRunConfig())
	if err != nil {
		t.Fatalf("解析团队成员失败：%v", err)
	}
	if err := s.runCloudAgentTeamSession(context.Background(), "user", run.ID, members); err != nil {
		t.Fatalf("续跑失败：%v", err)
	}

	// 续跑不得重新执行已完成的成员。
	mu.Lock()
	executedAfter := executed
	mu.Unlock()
	if executedAfter != executedBefore {
		t.Fatalf("续跑重新执行了成员：%d → %d（已完成的成员必须按幂等键复用）", executedBefore, executedAfter)
	}
	// 续跑不得产生第二笔计费。
	var billsAfter, tasksAfter int64
	if err := db.Model(&model.BillingOrder{}).Count(&billsAfter).Error; err != nil {
		t.Fatalf("统计计费单失败：%v", err)
	}
	if err := db.Model(&model.Task{}).Where("operation = ?", cloudAgentOperation).Count(&tasksAfter).Error; err != nil {
		t.Fatalf("统计任务失败：%v", err)
	}
	if billsAfter != billsBefore {
		t.Fatalf("续跑产生了新的计费单：%d → %d（不得重复计费）", billsBefore, billsAfter)
	}
	if tasksAfter != tasksBefore {
		t.Fatalf("续跑创建了新的 Agent 任务：%d → %d（不得重新起执行）", tasksBefore, tasksAfter)
	}

	resumed, err := s.repo.CloudAgent("user", run.ID)
	if err != nil {
		t.Fatalf("读取父 run 失败：%v", err)
	}
	if resumed.Status != "completed" {
		t.Fatalf("续跑后父 run 终态 = %q，want completed", resumed.Status)
	}
	events := teamEvents(t, s, "user", run.ID)
	if len(eventsOfKind(events, "team_started")) != 1 {
		t.Fatalf("team_started 不得重复写：%+v", eventsOfKind(events, "team_started"))
	}
	if len(eventsOfKind(events, "team_completed")) != 1 {
		t.Fatalf("team_completed 不得重复写：%+v", eventsOfKind(events, "team_completed"))
	}
}

// 8. 成员拿到画布上下文：成员 run 受父 run 委派使用同一块画布（委派标识由服务端推导），
//
//	非委派的画布 run 仍然互斥（画布独占语义不被团队模式放宽）。
func TestCloudAgentTeamMemberRunsOnDelegatedCanvas(t *testing.T) {
	s, db := wiringTestService(t)
	// 成员 run 由测试自己收尾：不启动真实运行时。
	s.disablePiRuntime = true
	var mu sync.Mutex
	requests := make([]CloudAgentRequest, 0, 4)
	previous := cloudAgentTeamMemberRunner
	cloudAgentTeamMemberRunner = func(s *Service, _ context.Context, userID string, parent CloudAgentRequest, parentRunID string, member dramagon.Member, task dramagon.Task) (string, error) {
		req := cloudAgentTeamMemberRequest(parent, parentRunID, member, task)
		mu.Lock()
		requests = append(requests, req)
		mu.Unlock()
		run, err := s.CreateCloudAgentRun(userID, req, "")
		if err != nil {
			return "", err
		}
		text := member.ID + " 的结果"
		if err := completeCloudAgentTeamMemberRun(s, userID, run.ID, text); err != nil {
			return "", err
		}
		return text, nil
	}
	t.Cleanup(func() { cloudAgentTeamMemberRunner = previous })

	run, err := s.CreateCloudAgentRun("user", teamCanvasTestRequest(), "")
	if err != nil {
		t.Fatalf("创建团队 run 失败：%v", err)
	}
	// 父 run 占着画布时，非委派的画布 run 仍然被拒（互斥语义不变）。
	plain := agentTestRequest()
	plain.IdempotencyKey = "team-canvas-plain-key"
	if _, err := s.CreateCloudAgentRun("user", plain, ""); err == nil {
		t.Fatal("非团队路径的画布独占被放宽了")
	} else {
		var appErr *AppError
		if !errors.As(err, &appErr) || appErr.Reason != "canvas_agent_busy" {
			t.Fatalf("非委派画布 run 的拒绝原因 = %v，want canvas_agent_busy", err)
		}
	}

	if !s.startCloudAgentTeamRun("user", run.ID) {
		t.Fatal("带团队配置的 run 必须由团队编排接管")
	}
	execution := waitCloudAgentTeamTerminal(t, s, "user", run.ID)
	if execution.Status != "completed" {
		t.Fatalf("团队 run 终态 = %q，want completed（failure=%q）", execution.Status, execution.FailureMessage)
	}

	mu.Lock()
	captured := append([]CloudAgentRequest(nil), requests...)
	mu.Unlock()
	if len(captured) == 0 {
		t.Fatal("没有捕获到成员请求")
	}
	for _, req := range captured {
		if req.CanvasID != "agent-canvas" {
			t.Fatalf("成员 run 必须受委派使用父 run 的画布：canvasId=%q", req.CanvasID)
		}
		if len(req.ContextScope) == 0 || req.ContextScope[0] != "canvas" {
			t.Fatalf("成员 run 必须拿到画布上下文（否则没有画布读写工具）：contextScope=%v", req.ContextScope)
		}
		if req.teamDelegationParentID != run.ID {
			t.Fatalf("委派标识必须由服务端从父 run 推导：%q", req.teamDelegationParentID)
		}
	}
	// 委派标识不是请求体字段：调用方自报无效（请求体里带同名键也拿不到委派）。
	encoded, err := json.Marshal(map[string]any{"canvasId": "agent-canvas", "prompt": "x", "teamDelegationParentId": run.ID})
	if err != nil {
		t.Fatalf("序列化请求失败：%v", err)
	}
	var decoded CloudAgentRequest
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("解析请求失败：%v", err)
	}
	if decoded.teamDelegationParentID != "" {
		t.Fatalf("调用方自报的委派身份不得被接受：%q", decoded.teamDelegationParentID)
	}
	// 成员 run 真的落在同一块画布上。
	memberRunID := cloudAgentID("user", cloudAgentTeamMemberIdempotencyKey(run.ID, "manager", cloudAgentTeamRootTaskID(run.ID)))
	task, err := s.repo.TaskForUser("user", memberRunID)
	if err != nil {
		t.Fatalf("读取成员 run 失败：%v", err)
	}
	if task.ProjectID != "agent-canvas" {
		t.Fatalf("成员 run 必须绑定父 run 的画布：projectId=%q", task.ProjectID)
	}
	var canvasTasks int64
	if err := db.Model(&model.Task{}).Where("operation = ? AND project_id = ?", cloudAgentOperation, "agent-canvas").Count(&canvasTasks).Error; err != nil {
		t.Fatalf("统计画布上的 Agent 任务失败：%v", err)
	}
	if canvasTasks < 3 {
		t.Fatalf("画布上应有父 run 与两个成员 run，实际 %d 个", canvasTasks)
	}
}

// 9. 多 worker：两个 worker 各自执行一轮，任务板上有两条子任务，整轮如实收口。
func TestCloudAgentTeamMultipleWorkersExecute(t *testing.T) {
	s, _ := wiringTestService(t)
	calls := withFakeTeamMemberRunner(t, map[string]string{
		"manager":  "派给每个 worker 的活",
		"worker-a": "worker-a 干完了",
		"worker-b": "worker-b 干完了",
	}, nil)

	run, err := s.CreateCloudAgentRun("user", multiWorkerTestRequest(), "")
	if err != nil {
		t.Fatalf("创建多 worker 团队 run 失败：%v", err)
	}
	if !s.startCloudAgentTeamRun("user", run.ID) {
		t.Fatal("带团队配置的 run 必须由团队编排接管")
	}
	execution := waitCloudAgentTeamTerminal(t, s, "user", run.ID)
	if execution.Status != "completed" {
		t.Fatalf("团队 run 终态 = %q，want completed（failure=%q）", execution.Status, execution.FailureMessage)
	}
	recorded := calls()
	if len(recorded) != 3 {
		t.Fatalf("成员执行次数 = %d，want 3（manager + 两个 worker）：%+v", len(recorded), recorded)
	}
	events := teamEvents(t, s, "user", run.ID)
	completed := eventsOfKind(events, "team_completed")
	if len(completed) != 1 {
		t.Fatalf("应恰好有一条 team_completed 事件：%+v", events)
	}
	board, _ := completed[0].Payload["board"].([]any)
	if len(board) != 2 {
		t.Fatalf("任务板应有两个 worker 各一条子任务：%+v", completed[0].Payload["board"])
	}
	assignees := map[string]bool{}
	for _, item := range board {
		task, _ := item.(map[string]any)
		if task["status"] != string(dramagon.TaskDone) {
			t.Fatalf("子任务状态应为 done：%+v", task)
		}
		assignees[fmt.Sprint(task["assignee"])] = true
	}
	if !assignees["worker-a"] || !assignees["worker-b"] {
		t.Fatalf("两个 worker 的子任务都应在板上：%+v", completed[0].Payload["board"])
	}
}
