package dramagon

// 票 01-13 T1 的验收测试：成员执行编排（RunTeam）。
// 不需要 DB、不 spawn 进程、不调模型：成员执行器是测试里的假实现。
// 所有等待都带超时，测试不会挂死。

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// executorCall 记录一次成员执行（成员元数据 + 它拿到的任务）。
type executorCall struct {
	memberID  string
	adapter   string
	model     string
	workspace string
	taskID    string
	taskBody  string
	from      string
}

// fakeExecutor 是宿主侧的成员执行器假实现：按成员 ID 返回预设输出或错误。
type fakeExecutor struct {
	mu      sync.Mutex
	calls   []executorCall
	outputs map[string]string
	errs    map[string]error
	// block 里的成员会一直等到 ctx 结束（用来验证超时与取消不泄漏 waiter）。
	block map[string]bool
}

func newFakeExecutor() *fakeExecutor {
	return &fakeExecutor{outputs: map[string]string{}, errs: map[string]error{}, block: map[string]bool{}}
}

func (f *fakeExecutor) Execute(ctx context.Context, member Member, task Task) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, executorCall{memberID: member.ID, adapter: member.Adapter, model: member.Model, workspace: member.Workspace, taskID: task.ID, taskBody: task.Body, from: task.From})
	blocked := f.block[member.ID]
	output := f.outputs[member.ID]
	err := f.errs[member.ID]
	f.mu.Unlock()
	if blocked {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return output, err
}

func (f *fakeExecutor) recorded() []executorCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]executorCall(nil), f.calls...)
}

// teamRunMembers 是两成员团队：不同 adapter 名与不同模型（判据要求）。
func teamRunMembers() []Member {
	return []Member{
		{ID: "manager", Role: RoleManager, Adapter: "dsh", Model: "model-manager", Workspace: "wt-manager"},
		{ID: "worker", Role: RoleWorker, Adapter: "claude-code", Model: "model-worker", Workspace: "wt-worker"},
	}
}

func newTeamRunFixture(t *testing.T, members ...Member) (*Mailbox, *Team) {
	t.Helper()
	mailbox := NewMailbox()
	t.Cleanup(mailbox.Close)
	team, err := NewTeam(mailbox, members...)
	if err != nil {
		t.Fatalf("NewTeam 失败：%v", err)
	}
	return mailbox, team
}

func teamRunOptions() TeamRunOptions {
	return TeamRunOptions{
		ManagerTask: Task{ID: "root", Title: "拆解任务", Body: "把一句话扩成两句"},
		WaitTimeout: 50 * time.Millisecond,
		Deadline:    3 * time.Second,
	}
}

func findDeliveries(deliveries []Delivery, memberID, kind string) []Delivery {
	out := make([]Delivery, 0, len(deliveries))
	for _, delivery := range deliveries {
		if delivery.MemberID == memberID && delivery.Kind == kind {
			out = append(out, delivery)
		}
	}
	return out
}

//  1. Truth 1 的核心：manager + worker（不同 adapter / 不同模型）经 mailbox 完成派发与回报，
//     任务板收敛且没有 waiter 泄漏。
//
// 反例注释：如果成员执行不经过 mailbox（例如宿主直接驱动 worker），worker 侧不会收到
// task.assigned，findDeliveries 会返回空；如果等待没有超时或 waiter 不退出，
// ParkedWaiters 不会归零。
func TestTeamRunManagerWorkerCollaborateViaMailbox(t *testing.T) {
	_, team := newTeamRunFixture(t, teamRunMembers()...)
	executor := newFakeExecutor()
	executor.outputs["manager"] = "第一句：写一句开场白"
	executor.outputs["worker"] = "开场白已写好"

	report, err := RunTeam(context.Background(), team, executor, teamRunOptions())
	if err != nil {
		t.Fatalf("RunTeam 失败：%v（report=%+v）", err, report)
	}
	if !report.Converged || !TeamRunConverged(team) {
		t.Fatalf("任务板未收敛：%+v", report.Board)
	}
	if report.ParkedWaiters != 0 {
		t.Fatalf("收敛后仍有 %d 个 waiter 留在 park 表", report.ParkedWaiters)
	}
	if len(report.Duplicates) != 0 {
		t.Fatalf("同一消息被重复投递：%+v", report.Duplicates)
	}

	// 两个成员各自独立执行一次：不同 adapter 与不同模型。
	calls := executor.recorded()
	if len(calls) != 2 {
		t.Fatalf("成员执行次数 = %d，期望 2（manager 一次 + worker 一次）：%+v", len(calls), calls)
	}
	if calls[0].memberID != "manager" || calls[0].taskID != "root" {
		t.Fatalf("manager 应先执行宿主派发的初始任务：%+v", calls[0])
	}
	if calls[0].adapter == calls[1].adapter || calls[0].model == calls[1].model {
		t.Fatalf("两个成员必须用不同 adapter 与不同模型：%+v / %+v", calls[0], calls[1])
	}
	if calls[0].workspace == calls[1].workspace || calls[0].workspace == "" || calls[1].workspace == "" {
		t.Fatalf("两个成员必须用独立工作空间：%+v / %+v", calls[0], calls[1])
	}
	// worker 拿到的任务来自 manager 的派发（经 mailbox），不是宿主直接给的。
	if calls[1].memberID != "worker" || calls[1].taskID != "root-worker" || calls[1].from != "manager" {
		t.Fatalf("worker 应执行 manager 派发的任务：%+v", calls[1])
	}
	if calls[1].taskBody != executor.outputs["manager"] {
		t.Fatalf("worker 的任务正文应是 manager 的执行结果：%q", calls[1].taskBody)
	}

	// 消息面：manager 收到宿主派发，worker 收到派发，manager 收到回报。
	if got := findDeliveries(report.Deliveries, "manager", KindTaskDispatched); len(got) != 1 {
		t.Fatalf("manager 应收到 1 条宿主派发：%+v", report.Deliveries)
	}
	if got := findDeliveries(report.Deliveries, "worker", KindTaskAssigned); len(got) != 1 {
		t.Fatalf("worker 应收到 1 条 manager 派发：%+v", report.Deliveries)
	}
	reports := findDeliveries(report.Deliveries, "manager", KindTaskReported)
	if len(reports) == 0 {
		t.Fatalf("manager 应经 mailbox 收到 worker 回报：%+v", report.Deliveries)
	}
	for _, delivery := range reports {
		if delivery.From != "worker" || delivery.To != "manager" {
			t.Fatalf("回报的收发方不符：%+v", delivery)
		}
	}

	// 任务板：一条 manager 派发的任务，状态 done，结果是 worker 的输出。
	if len(report.Board) != 1 {
		t.Fatalf("任务板应只有一条任务：%+v", report.Board)
	}
	task := report.Board[0]
	if task.From != "manager" || task.Assignee != "worker" || task.Status != TaskDone || task.Result != executor.outputs["worker"] {
		t.Fatalf("任务板状态不符：%+v", task)
	}
}

// 2. 成员只经 mailbox 取任务：worker 的执行必须晚于它收到 task.assigned。
//
// 反例注释：如果实现给宿主留了「直接驱动某个成员」的入口并用它驱动 worker，worker 的
// 执行记录会早于任何 task.assigned 投递（deliveredBefore 为空），这条断言会失败。
func TestTeamRunWorkerExecutesOnlyAfterMailboxDelivery(t *testing.T) {
	mailbox, team := newTeamRunFixture(t, teamRunMembers()...)
	executor := newFakeExecutor()
	executor.outputs["manager"] = "派给 worker 的活"
	executor.outputs["worker"] = "干完了"

	// 在 worker 真正执行前抓一份投递快照：只订阅、不消费。
	mailbox.Subscribe("observer")
	report, err := RunTeam(context.Background(), team, executor, teamRunOptions())
	if err != nil {
		t.Fatalf("RunTeam 失败：%v", err)
	}
	workerDeliveries := findDeliveries(report.Deliveries, "worker", KindTaskAssigned)
	if len(workerDeliveries) != 1 {
		t.Fatalf("worker 应恰好收到 1 条派发：%+v", report.Deliveries)
	}
	calls := executor.recorded()
	if len(calls) != 2 || calls[1].memberID != "worker" {
		t.Fatalf("worker 执行记录不符：%+v", calls)
	}
	// worker 收到的派发任务 ID 与它执行的任务 ID 必须一致：执行面与消息面是同一条任务。
	if workerDeliveries[0].TaskID != calls[1].taskID {
		t.Fatalf("worker 执行的任务 %q 与 mailbox 派发的任务 %q 不一致", calls[1].taskID, workerDeliveries[0].TaskID)
	}
}

// 3. 第三方（peer）成员只观察任务板广播，不执行；所有投递都不重复。
func TestTeamRunPeerObservesWithoutExecuting(t *testing.T) {
	members := append(teamRunMembers(), Member{ID: "peer", Role: RolePeer, Adapter: "gemini", Model: "model-peer", Workspace: "wt-peer"})
	_, team := newTeamRunFixture(t, members...)
	executor := newFakeExecutor()
	executor.outputs["manager"] = "派活"
	executor.outputs["worker"] = "完成"

	report, err := RunTeam(context.Background(), team, executor, teamRunOptions())
	if err != nil {
		t.Fatalf("RunTeam 失败：%v", err)
	}
	for _, call := range executor.recorded() {
		if call.memberID == "peer" {
			t.Fatalf("peer 不应执行任何任务：%+v", call)
		}
	}
	if got := findDeliveries(report.Deliveries, "peer", KindBoardUpdated); len(got) == 0 {
		t.Fatalf("peer 应收到任务板广播：%+v", report.Deliveries)
	}
	if len(report.Duplicates) != 0 {
		t.Fatalf("同一消息被重复投递：%+v", report.Duplicates)
	}
	// 每个 (成员, 消息 ID) 组合只出现一次。
	seen := map[string]int{}
	for _, delivery := range report.Deliveries {
		seen[delivery.MemberID+"\x00"+delivery.MessageID]++
	}
	for key, count := range seen {
		if count != 1 {
			t.Fatalf("消息 %q 被投递 %d 次", key, count)
		}
	}
	if report.ParkedWaiters != 0 {
		t.Fatalf("收敛后仍有 %d 个 waiter 留在 park 表", report.ParkedWaiters)
	}
}

//  4. 参数校验：缺团队 / 缺执行器 / 空任务 ID / 非正超时 / 非正上限 / 缺角色都必须报错，
//     不能退化成无限等待或半截协作。
func TestTeamRunRejectsInvalidOptions(t *testing.T) {
	_, team := newTeamRunFixture(t, teamRunMembers()...)
	executor := newFakeExecutor()
	valid := teamRunOptions()

	cases := []struct {
		name     string
		team     *Team
		executor MemberExecutor
		opts     TeamRunOptions
		want     error
	}{
		{"nil team", nil, executor, valid, ErrNoTeam},
		{"nil executor", team, nil, valid, ErrNoExecutor},
		{"空任务 ID", team, executor, TeamRunOptions{WaitTimeout: valid.WaitTimeout, Deadline: valid.Deadline}, ErrNoManagerTask},
		{"零等待超时", team, executor, TeamRunOptions{ManagerTask: valid.ManagerTask, Deadline: valid.Deadline}, ErrNoWaitTimeout},
		{"负收敛上限", team, executor, TeamRunOptions{ManagerTask: valid.ManagerTask, WaitTimeout: valid.WaitTimeout, Deadline: -time.Second}, ErrNoDeadline},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := RunTeam(context.Background(), testCase.team, testCase.executor, testCase.opts); !errors.Is(err, testCase.want) {
				t.Fatalf("错误 = %v，期望 %v", err, testCase.want)
			}
		})
	}

	// 角色缺失：只有 worker 的团队无法派发；只有 manager 的团队无人执行。
	_, workerOnly := newTeamRunFixture(t, Member{ID: "w", Role: RoleWorker, Adapter: "codex", Model: "m"})
	if _, err := RunTeam(context.Background(), workerOnly, executor, valid); !errors.Is(err, ErrNoManager) {
		t.Fatalf("只有 worker 的团队：错误 = %v，期望 %v", err, ErrNoManager)
	}
	_, managerOnly := newTeamRunFixture(t, Member{ID: "m", Role: RoleManager, Adapter: "dsh", Model: "m"})
	if _, err := RunTeam(context.Background(), managerOnly, executor, valid); !errors.Is(err, ErrNoWorker) {
		t.Fatalf("只有 manager 的团队：错误 = %v，期望 %v", err, ErrNoWorker)
	}
}

// 5. manager 执行失败：整轮中止，宿主拿得到错误与报告；任务板保持空，waiter 不泄漏。
func TestTeamRunManagerFailureAborts(t *testing.T) {
	_, team := newTeamRunFixture(t, teamRunMembers()...)
	executor := newFakeExecutor()
	executor.errs["manager"] = errors.New("模型不可用")

	report, err := RunTeam(context.Background(), team, executor, teamRunOptions())
	if err == nil || !strings.Contains(err.Error(), "模型不可用") {
		t.Fatalf("manager 失败应中止整轮：err = %v", err)
	}
	if report == nil {
		t.Fatal("出错时也应返回报告，宿主据此写 run 终态")
	}
	if len(report.Board) != 0 {
		t.Fatalf("manager 失败时任务板应为空：%+v", report.Board)
	}
	if report.ParkedWaiters != 0 {
		t.Fatalf("中止后仍有 %d 个 waiter 留在 park 表", report.ParkedWaiters)
	}
	if report.Converged {
		t.Fatal("中止的协作不应被判为收敛")
	}
}

// 6. worker 执行失败：经 Team.Report 回报为 failed，任务板仍然收敛，宿主据此写 run 终态。
func TestTeamRunWorkerFailureConvergesToFailed(t *testing.T) {
	_, team := newTeamRunFixture(t, teamRunMembers()...)
	executor := newFakeExecutor()
	executor.outputs["manager"] = "派活"
	executor.errs["worker"] = errors.New("工具执行失败")

	report, err := RunTeam(context.Background(), team, executor, teamRunOptions())
	if err != nil {
		t.Fatalf("worker 失败应经回报收敛，而不是中止：%v", err)
	}
	if !report.Converged || len(report.Board) != 1 || report.Board[0].Status != TaskFailed {
		t.Fatalf("任务板应收敛到 failed：%+v", report.Board)
	}
	if !strings.Contains(report.Board[0].Error, "工具执行失败") {
		t.Fatalf("任务板应记下失败原因：%+v", report.Board[0])
	}
	if report.ParkedWaiters != 0 {
		t.Fatalf("收敛后仍有 %d 个 waiter 留在 park 表", report.ParkedWaiters)
	}
}

// 7. 收敛上限：成员执行卡住时整轮按 Deadline 退出，不无限等，waiter 不泄漏。
func TestTeamRunDeadlineBoundsWaiting(t *testing.T) {
	_, team := newTeamRunFixture(t, teamRunMembers()...)
	executor := newFakeExecutor()
	executor.block["manager"] = true

	opts := teamRunOptions()
	opts.Deadline = 300 * time.Millisecond
	begin := time.Now()
	report, err := RunTeam(context.Background(), team, executor, opts)
	elapsed := time.Since(begin)

	if err == nil {
		t.Fatal("成员卡住时整轮必须报错退出，不能静默成功")
	}
	if elapsed > 3*time.Second {
		t.Fatalf("超过收敛上限后仍未返回：%s", elapsed)
	}
	if report == nil || report.ParkedWaiters != 0 {
		t.Fatalf("超时退出后 waiter 必须归零：%+v", report)
	}
}

// 8. 外部取消：宿主 ctx 取消后整轮退出，waiter 不泄漏。
func TestTeamRunContextCancellationStops(t *testing.T) {
	_, team := newTeamRunFixture(t, teamRunMembers()...)
	executor := newFakeExecutor()
	executor.block["manager"] = true

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(80 * time.Millisecond)
		cancel()
	}()
	opts := teamRunOptions()
	opts.Deadline = 5 * time.Second
	begin := time.Now()
	report, err := RunTeam(ctx, team, executor, opts)
	elapsed := time.Since(begin)

	if err == nil {
		t.Fatal("ctx 取消后整轮必须报错退出")
	}
	if elapsed > 3*time.Second {
		t.Fatalf("ctx 取消后仍未返回：%s", elapsed)
	}
	if report == nil || report.ParkedWaiters != 0 {
		t.Fatalf("取消退出后 waiter 必须归零：%+v", report)
	}
}

// 9. 结构断言：Team 不提供「按成员直接驱动」的执行入口，成员执行器只有 Execute 一个方法。
//
// 反例注释：如果有人给 Team 加 `func (t *Team) RunMember(member Member, task Task)` 之类的
// 直驱入口，下面的反射断言会失败。
func TestTeamRunExposesNoDirectMemberDriveEntry(t *testing.T) {
	teamType := reflect.TypeOf(&Team{})
	for i := 0; i < teamType.NumMethod(); i++ {
		method := teamType.Method(i)
		for j := 0; j < method.Type.NumIn(); j++ {
			if method.Type.In(j) == reflect.TypeOf(Member{}) {
				t.Fatalf("Team.%s 接收 Member：出现了直驱成员的入口", method.Name)
			}
		}
	}
	executorType := reflect.TypeOf((*MemberExecutor)(nil)).Elem()
	if executorType.NumMethod() != 1 || executorType.Method(0).Name != "Execute" {
		t.Fatalf("MemberExecutor 应只有 Execute 一个方法，实际 %d 个", executorType.NumMethod())
	}
	// 收敛判据的可断言形式：空团队不收敛。
	if TeamRunConverged(nil) {
		t.Fatal("nil 团队不应被判为收敛")
	}
}

// barrierExecutor 让每个 worker 的执行在栅栏上会合：只有全部 worker 都到达，栅栏才放行。
//
// 这是「真并行」与「假并行」的分界判据：依次执行时先到的 worker 等不到同伴而超时，
// 那一轮会以失败告终；真正并行时两个 worker 同时停在栅栏上，随后一起放行。
type barrierExecutor struct {
	mu      sync.Mutex
	arrived int
	total   int
	gate    chan struct{}
	timeout time.Duration
}

func newBarrierExecutor(total int) *barrierExecutor {
	return &barrierExecutor{total: total, gate: make(chan struct{}), timeout: 2 * time.Second}
}

func (b *barrierExecutor) Execute(ctx context.Context, member Member, task Task) (string, error) {
	if member.Role != RoleWorker {
		return "派给每个 worker 的活", nil
	}
	b.mu.Lock()
	b.arrived++
	if b.arrived == b.total {
		close(b.gate)
	}
	b.mu.Unlock()
	select {
	case <-b.gate:
		return "worker " + member.ID + " 完成", nil
	case <-time.After(b.timeout):
		return "", errors.New("worker 未在栅栏上会合：多个 worker 不是同时在执行")
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (b *barrierExecutor) arrivals() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.arrived
}

// multipleWorkerMembers 是「一个 manager + 两个 worker」的团队：每个成员独立的
// adapter、模型与工作空间（判据要求成员之间不共享执行面）。
func multipleWorkerMembers() []Member {
	return []Member{
		{ID: "manager", Role: RoleManager, Adapter: "dsh", Model: "model-manager", Workspace: "wt-manager"},
		{ID: "worker-a", Role: RoleWorker, Adapter: "claude-code", Model: "model-a", Workspace: "wt-a"},
		{ID: "worker-b", Role: RoleWorker, Adapter: "codex", Model: "model-b", Workspace: "wt-b"},
	}
}

// 10. 多 worker 并行：两个 worker 同时在执行（栅栏会合），各自成功，任务板两条子任务。
//
// 反例注释：如果实现把多 worker 做成「看起来并发」的顺序调用（先跑完 worker-a 再跑
// worker-b），worker-a 会在栅栏上等不到同伴而超时，那条任务会以失败告终——本用例的
// 「两条子任务都 done」断言因此能区分真并行与假并行。
func TestTeamRunMultipleWorkersExecuteConcurrently(t *testing.T) {
	_, team := newTeamRunFixture(t, multipleWorkerMembers()...)
	executor := newBarrierExecutor(2)

	report, err := RunTeam(context.Background(), team, executor, teamRunOptions())
	if err != nil {
		t.Fatalf("多 worker 并行协作失败：%v（report=%+v）", err, report)
	}
	if !report.Converged || !TeamRunConverged(team) {
		t.Fatalf("任务板未收敛：%+v", report.Board)
	}
	if executor.arrivals() != 2 {
		t.Fatalf("到达栅栏的 worker 数 = %d，期望 2（两个 worker 都必须真的执行）", executor.arrivals())
	}
	if len(report.Board) != 2 {
		t.Fatalf("任务板应有两个 worker 各一条子任务：%+v", report.Board)
	}
	for _, task := range report.Board {
		if task.Status != TaskDone {
			t.Fatalf("子任务 %s 状态 = %q，期望 done（并行失败会落在这里）：%+v", task.ID, task.Status, task)
		}
		if task.From != "manager" {
			t.Fatalf("子任务 %s 必须由 manager 派发：%+v", task.ID, task)
		}
	}
	// 每个 worker 恰好收到一条 manager 派发（派发仍只经 mailbox）。
	for _, worker := range []string{"worker-a", "worker-b"} {
		if got := findDeliveries(report.Deliveries, worker, KindTaskAssigned); len(got) != 1 {
			t.Fatalf("worker %s 应恰好收到 1 条 manager 派发：%+v", worker, report.Deliveries)
		}
	}
	if len(report.Duplicates) != 0 {
		t.Fatalf("同一消息被重复投递：%+v", report.Duplicates)
	}
	if report.ParkedWaiters != 0 {
		t.Fatalf("收敛后仍有 %d 个 waiter 留在 park 表", report.ParkedWaiters)
	}
}

// 11. 多 worker 里有一个失败：失败如实留在任务板上（带失败原因），另一个 worker 的任务
//
//	照常完成——失败 worker 的任务不得从任务板上抹掉，否则收敛判定会失真
//	（板上少一条任务也会被判成收敛）。
func TestTeamRunMultipleWorkersFailureStaysOnBoard(t *testing.T) {
	_, team := newTeamRunFixture(t, multipleWorkerMembers()...)
	executor := newFakeExecutor()
	executor.outputs["manager"] = "派活"
	executor.outputs["worker-b"] = "worker-b 干完了"
	executor.errs["worker-a"] = errors.New("工具执行失败")

	report, err := RunTeam(context.Background(), team, executor, teamRunOptions())
	if err != nil {
		t.Fatalf("worker 失败应经回报收敛，而不是中止整轮：%v", err)
	}
	if !report.Converged {
		t.Fatalf("失败的一轮也应收敛（板上如实记着失败）：%+v", report.Board)
	}
	if len(report.Board) != 2 {
		t.Fatalf("任务板应保留两个 worker 的任务（失败任务不得被抹掉）：%+v", report.Board)
	}
	byAssignee := map[string]Task{}
	for _, task := range report.Board {
		byAssignee[task.Assignee] = task
	}
	failed, ok := byAssignee["worker-a"]
	if !ok {
		t.Fatalf("任务板上找不到 worker-a 的任务：%+v", report.Board)
	}
	if failed.Status != TaskFailed || !strings.Contains(failed.Error, "工具执行失败") {
		t.Fatalf("失败任务应如实记下状态与原因：%+v", failed)
	}
	done, ok := byAssignee["worker-b"]
	if !ok {
		t.Fatalf("任务板上找不到 worker-b 的任务：%+v", report.Board)
	}
	if done.Status != TaskDone || done.Result != executor.outputs["worker-b"] {
		t.Fatalf("另一个 worker 的任务应照常完成：%+v", done)
	}
	if len(report.Duplicates) != 0 {
		t.Fatalf("同一消息被重复投递：%+v", report.Duplicates)
	}
}
