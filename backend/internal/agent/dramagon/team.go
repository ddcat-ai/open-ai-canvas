package dramagon

// 团队编排（票 01-09 T1 / S11 团队模式）：manager / worker / peer 角色 + 共享任务板。
//
// 「成员之间不直连」（D-05）在代码结构上的保证，而不只是测试断言：
//  1. Team 只持有成员的纯数据元数据（Member 的字段全是 string），不持有 adapter
//     实例、会话句柄、channel 或函数指针——成员之间没有任何可调用的引用；
//  2. Team 唯一的出站通道是 mailbox：Assign / Report 除了更新宿主任务板之外只调用
//     mailbox.Post，没有第二处跨成员调用点；
//  3. Team 不提供「直接驱动某个成员」的执行入口，成员只能靠 mailbox.Wait 取消息。
//
// 共享任务板：宿主侧权威快照（Board），每次变更同时以 KindBoardUpdated 广播经
// mailbox 同步给所有订阅者，成员用 DecodeTask 从消息里还原任务状态。第一版不做 DSH
// ctx.agentTeams 深集成（票面：mailbox 已满足场景内协作，深集成在 deferred）。
//
// 生产入口说明（票 01-13 接线后）：宿主入口在 app 侧 —— `cloud_agent_team.go` 的
// startCloudAgentTeamRun 读任务级 `runConfig.team`（CloudAgentRunConfig.Team），建
// mailbox 与 Team，再用 team_run.go 的 RunTeam 为每个成员起独立执行。成员执行链路由宿主
// 提供（MemberExecutor），本包不持有 adapter 实例，也不提供按成员直驱的入口。团队模式
// 的画布 UI 仍在 CONTEXT deferred 清单里，本包只交付编排能力。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Role 是团队成员的角色。
type Role string

const (
	// RoleManager 派发任务并接收回报。
	RoleManager Role = "manager"
	// RoleWorker 领取任务并回报结果。
	RoleWorker Role = "worker"
	// RolePeer 与其它成员平级协作，不参与派发。
	RolePeer Role = "peer"
)

func (r Role) valid() bool { return r == RoleManager || r == RoleWorker || r == RolePeer }

// Member 是一个团队成员：独立 adapter 实例 + 独立工作空间 + 独立模型。
// 字段全是纯数据：成员不持有任何指向其它成员的可调用引用。
type Member struct {
	ID        string `json:"id"`
	Role      Role   `json:"role"`
	Adapter   string `json:"adapter"`
	Model     string `json:"model"`
	Workspace string `json:"workspace,omitempty"`
}

// TaskStatus 是任务状态闭集。
type TaskStatus string

const (
	// TaskPending 表示任务已登记但尚未派发。
	TaskPending TaskStatus = "pending"
	// TaskAssigned 表示已派发给 worker。
	TaskAssigned TaskStatus = "assigned"
	// TaskInProgress 表示 worker 正在处理。
	TaskInProgress TaskStatus = "in_progress"
	// TaskDone 表示已完成。
	TaskDone TaskStatus = "done"
	// TaskFailed 表示失败。
	TaskFailed TaskStatus = "failed"
)

func (s TaskStatus) reportable() bool {
	return s == TaskInProgress || s == TaskDone || s == TaskFailed
}

// Task 是共享任务板上的一条任务。
type Task struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Body      string     `json:"body,omitempty"`
	Status    TaskStatus `json:"status"`
	From      string     `json:"from,omitempty"`
	Assignee  string     `json:"assignee,omitempty"`
	Result    string     `json:"result,omitempty"`
	Error     string     `json:"error,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

// TaskResult 是 worker 对任务的回报。
type TaskResult struct {
	TaskID    string     `json:"taskId"`
	Status    TaskStatus `json:"status"`
	Output    string     `json:"output,omitempty"`
	Error     string     `json:"error,omitempty"`
	To        string     `json:"to,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
}

// mailbox 消息种类：前两个是定向消息，最后一个是任务板变更的广播。
const (
	// KindTaskAssigned 是 manager 派发给 worker 的定向消息，Payload 是 Task。
	KindTaskAssigned = "task.assigned"
	// KindTaskReported 是 worker 给派发者的定向回报，Payload 是 TaskResult。
	KindTaskReported = "task.reported"
	// KindBoardUpdated 是任务板变更广播（To 为空），Payload 是变更后的 Task。
	KindBoardUpdated = "board.updated"
)

var (
	// ErrNoMailbox 表示没有提供 mailbox。
	ErrNoMailbox = errors.New("dramagon: team needs a mailbox")
	// ErrNoMembers 表示成员列表为空。
	ErrNoMembers = errors.New("dramagon: team needs at least one member")
	// ErrEmptyMemberID 表示成员 ID 为空。
	ErrEmptyMemberID = errors.New("dramagon: member id is required")
	// ErrDuplicateMember 表示成员 ID 重复。
	ErrDuplicateMember = errors.New("dramagon: duplicate member id")
	// ErrInvalidRole 表示角色不在闭集内。
	ErrInvalidRole = errors.New("dramagon: invalid member role")
	// ErrEmptyAdapter 表示成员没有指定 adapter。
	ErrEmptyAdapter = errors.New("dramagon: member adapter is required")
	// ErrUnknownMember 表示引用了不存在的成员。
	ErrUnknownMember = errors.New("dramagon: unknown member")
	// ErrNotManager 表示派发方不是 manager。
	ErrNotManager = errors.New("dramagon: only a manager can assign tasks")
	// ErrInvalidTask 表示任务本身不合法（空 ID 或自己派给自己）。
	ErrInvalidTask = errors.New("dramagon: invalid task")
	// ErrDuplicateTask 表示任务 ID 已存在。
	ErrDuplicateTask = errors.New("dramagon: duplicate task id")
	// ErrUnknownTask 表示回报的任务不在任务板上。
	ErrUnknownTask = errors.New("dramagon: unknown task")
	// ErrInvalidResult 表示回报本身不合法（空任务 ID 或状态不可回报）。
	ErrInvalidResult = errors.New("dramagon: invalid task result")
)

// Team 是宿主编排的团队：成员经 mailbox 协作，成员之间不直连。
type Team struct {
	mu        sync.Mutex
	mailbox   *Mailbox
	members   map[string]Member
	order     []string
	tasks     map[string]Task
	taskOrder []string
}

// NewTeam 校验成员并把每个成员登记为 mailbox 订阅者。
// 校验全部通过后才登记订阅，失败的构造不会留下半截订阅。
func NewTeam(mailbox *Mailbox, members ...Member) (*Team, error) {
	if mailbox == nil {
		return nil, ErrNoMailbox
	}
	if len(members) == 0 {
		return nil, ErrNoMembers
	}
	team := &Team{mailbox: mailbox, members: map[string]Member{}, tasks: map[string]Task{}}
	for _, member := range members {
		if member.ID == "" {
			return nil, ErrEmptyMemberID
		}
		if _, dup := team.members[member.ID]; dup {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateMember, member.ID)
		}
		if !member.Role.valid() {
			return nil, fmt.Errorf("%w: %q", ErrInvalidRole, string(member.Role))
		}
		if member.Adapter == "" {
			return nil, fmt.Errorf("%w: %s", ErrEmptyAdapter, member.ID)
		}
		team.members[member.ID] = member
		team.order = append(team.order, member.ID)
	}
	for _, id := range team.order {
		mailbox.Subscribe(id)
	}
	return team, nil
}

// Mailbox 返回团队使用的消息总线：成员只能经它收发消息。
func (t *Team) Mailbox() *Mailbox { return t.mailbox }

// Members 按登记顺序返回成员元数据副本。
func (t *Team) Members() []Member {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Member, 0, len(t.order))
	for _, id := range t.order {
		out = append(out, t.members[id])
	}
	return out
}

// Lookup 按 ID 查成员元数据。
func (t *Team) Lookup(id string) (Member, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	member, ok := t.members[id]
	return member, ok
}

// Assign 由 manager 派发任务给 worker；经 mailbox 投递，不直连。
// 任务板更新后同时以 KindBoardUpdated 广播，任何订阅者（含非成员的观察者）都能看到。
func (t *Team) Assign(ctx context.Context, fromID, toID string, task Task) error {
	if err := ctxErr(ctx); err != nil {
		return err
	}
	if task.ID == "" {
		return fmt.Errorf("%w: empty id", ErrInvalidTask)
	}
	t.mu.Lock()
	from, ok := t.members[fromID]
	if !ok {
		t.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrUnknownMember, fromID)
	}
	if from.Role != RoleManager {
		t.mu.Unlock()
		return fmt.Errorf("%w: %s is %q", ErrNotManager, fromID, string(from.Role))
	}
	if _, ok := t.members[toID]; !ok {
		t.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrUnknownMember, toID)
	}
	if fromID == toID {
		t.mu.Unlock()
		return fmt.Errorf("%w: %s cannot assign to itself", ErrInvalidTask, fromID)
	}
	if _, dup := t.tasks[task.ID]; dup {
		t.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrDuplicateTask, task.ID)
	}
	now := time.Now()
	task.From = fromID
	task.Assignee = toID
	task.Status = TaskAssigned
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	}
	task.UpdatedAt = now
	payload, err := json.Marshal(task)
	if err != nil {
		t.mu.Unlock()
		return err
	}
	t.tasks[task.ID] = task
	t.taskOrder = append(t.taskOrder, task.ID)
	t.mu.Unlock()

	// 唯一出站通道：定向给 worker + 广播任务板变更。
	t.mailbox.Post(Message{From: fromID, To: toID, Kind: KindTaskAssigned, Payload: payload})
	t.mailbox.Post(Message{From: fromID, Kind: KindBoardUpdated, Payload: payload})
	return nil
}

// Report 由 worker 回报结果；经 mailbox 投递，不直连。
// 回报目标取 result.To，缺省回给任务的派发者；任务板同步广播。
func (t *Team) Report(ctx context.Context, fromID string, result TaskResult) error {
	if err := ctxErr(ctx); err != nil {
		return err
	}
	if result.TaskID == "" {
		return fmt.Errorf("%w: empty task id", ErrInvalidResult)
	}
	if !result.Status.reportable() {
		return fmt.Errorf("%w: status %q is not reportable", ErrInvalidResult, string(result.Status))
	}
	t.mu.Lock()
	if _, ok := t.members[fromID]; !ok {
		t.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrUnknownMember, fromID)
	}
	task, ok := t.tasks[result.TaskID]
	if !ok {
		t.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrUnknownTask, result.TaskID)
	}
	to := result.To
	if to == "" {
		to = task.From
	}
	if _, ok := t.members[to]; !ok {
		t.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrUnknownMember, to)
	}
	now := time.Now()
	if result.CreatedAt.IsZero() {
		result.CreatedAt = now
	}
	resultPayload, err := json.Marshal(result)
	if err != nil {
		t.mu.Unlock()
		return err
	}
	task.Status = result.Status
	task.Result = result.Output
	task.Error = result.Error
	task.UpdatedAt = now
	taskPayload, err := json.Marshal(task)
	if err != nil {
		t.mu.Unlock()
		return err
	}
	t.tasks[task.ID] = task
	t.mu.Unlock()

	// 唯一出站通道：定向给派发者 + 广播任务板变更。
	t.mailbox.Post(Message{From: fromID, To: to, Kind: KindTaskReported, Payload: resultPayload})
	t.mailbox.Post(Message{From: fromID, Kind: KindBoardUpdated, Payload: taskPayload})
	return nil
}

// Board 返回共享任务板的当前状态快照（按登记顺序）。
func (t *Team) Board() []Task {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Task, 0, len(t.taskOrder))
	for _, id := range t.taskOrder {
		out = append(out, t.tasks[id])
	}
	return out
}

// DecodeTask 从 mailbox 消息的 Payload 还原任务（成员据此同步自己的任务板视图）。
func DecodeTask(payload json.RawMessage) (Task, error) {
	var task Task
	if len(payload) == 0 {
		return task, fmt.Errorf("%w: empty payload", ErrInvalidTask)
	}
	if err := json.Unmarshal(payload, &task); err != nil {
		return Task{}, fmt.Errorf("%w: %v", ErrInvalidTask, err)
	}
	return task, nil
}

// DecodeTaskResult 从 mailbox 消息的 Payload 还原回报。
func DecodeTaskResult(payload json.RawMessage) (TaskResult, error) {
	var result TaskResult
	if len(payload) == 0 {
		return result, fmt.Errorf("%w: empty payload", ErrInvalidResult)
	}
	if err := json.Unmarshal(payload, &result); err != nil {
		return TaskResult{}, fmt.Errorf("%w: %v", ErrInvalidResult, err)
	}
	return result, nil
}

func ctxErr(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}
