package dramagon

// 成员执行编排（票 01-13 T1）：宿主为每个成员起独立执行（独立 workspace 与独立模型），
// 成员只经 mailbox.Wait 取任务、经 Team.Report 回报。
//
// team.go 顶部三条不变量在本文件里保持不变：
//  1. 成员元数据仍是纯 string 字段——本文件不往 Member 上挂任何可调用引用；
//  2. 唯一出站通道仍是 mailbox——本文件新增的宿主投递（KindTaskDispatched）与成员派发
//     都只调用 mailbox.Post / Team.Assign / Team.Report，没有第二处跨成员调用点；
//  3. 没有「直接驱动某个成员」的执行入口——MemberExecutor 只由 RunTeam 的成员循环在
//     成员经 mailbox.Wait 取到自己的消息之后调用，宿主拿不到按成员 ID 直接起执行的入口。
//
// 等待纪律：每次 mailbox.Wait 都带超时（TeamRunOptions.WaitTimeout 必须为正）并受 ctx
// 取消约束，整轮另有 Deadline 上限——不存在无限等待。收敛后所有成员循环都退出，park 表
// 归零（TeamRunConverged 是这条判据的可断言形式）。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// KindTaskDispatched 是宿主编排器把初始任务投给 manager 的定向消息，Payload 是 Task。
// 它由宿主发出（From 是 teamHostID），不经 Team 的任务板——任务板只登记成员之间的派发。
const KindTaskDispatched = "task.dispatched"

// teamHostID 是宿主投递初始任务时使用的发送方标识：宿主不是成员，不占任务板。
const teamHostID = "host"

var (
	// ErrNoTeam 表示没有提供团队。
	ErrNoTeam = errors.New("dramagon: team run needs a team")
	// ErrNoExecutor 表示没有提供成员执行器。
	ErrNoExecutor = errors.New("dramagon: team run needs a member executor")
	// ErrNoManagerTask 表示宿主没有给出 manager 的初始任务。
	ErrNoManagerTask = errors.New("dramagon: team run needs a manager task")
	// ErrNoWaitTimeout 表示没有给正的等待超时（不许无限等）。
	ErrNoWaitTimeout = errors.New("dramagon: team run needs a positive wait timeout")
	// ErrNoDeadline 表示没有给正的收敛上限。
	ErrNoDeadline = errors.New("dramagon: team run needs a positive deadline")
	// ErrNoManager 表示团队里没有 manager 成员。
	ErrNoManager = errors.New("dramagon: team run needs a manager member")
	// ErrNoWorker 表示团队里没有 worker 成员。
	ErrNoWorker = errors.New("dramagon: team run needs a worker member")
	// ErrTeamRunNotConverged 表示整轮协作没有在上限内收敛。
	ErrTeamRunNotConverged = errors.New("dramagon: team run did not converge")
)

// MemberExecutor 是宿主为一个成员提供的独立执行能力：独立 workspace 与独立模型由宿主
// 在实现里保证（第一版由宿主按成员元数据起一次真实执行）。
//
// 它只有 RunTeam 的成员循环会调用，调用时机永远是「成员经 mailbox.Wait 取到自己的消息
// 之后」，因此它不是直驱成员的入口，成员之间也没有任何互相调用的通道。
type MemberExecutor interface {
	Execute(ctx context.Context, member Member, task Task) (string, error)
}

// TeamRunOptions 是一轮团队协作的宿主侧参数。
type TeamRunOptions struct {
	// ManagerTask 是宿主要交给 manager 的初始任务；它经 mailbox 投递给 manager。
	ManagerTask Task
	// WaitTimeout 是每次 mailbox.Wait 的超时，必须为正——不给「忘了传超时」留无限等待。
	WaitTimeout time.Duration
	// Deadline 是整轮协作的收敛上限，必须为正。
	Deadline time.Duration
}

// Delivery 记录一次投递给某个成员的消息（用于断言同一消息不被投递两次）。
type Delivery struct {
	MemberID  string `json:"memberId"`
	MessageID string `json:"messageId"`
	Kind      string `json:"kind"`
	From      string `json:"from"`
	To        string `json:"to"`
	TaskID    string `json:"taskId,omitempty"`
}

// TeamRunReport 是一轮协作的宿主侧收口事实。
type TeamRunReport struct {
	// Board 是收敛后的任务板快照。
	Board []Task `json:"board"`
	// Deliveries 是每个成员实际收到的全部消息。
	Deliveries []Delivery `json:"deliveries"`
	// Duplicates 是被同一成员收到两次的消息（正常实现下必须为空）。
	Duplicates []Delivery `json:"duplicates,omitempty"`
	// ParkedWaiters 是收口时仍停在 park 表里的 waiter 数（无泄漏时为 0）。
	ParkedWaiters int `json:"parkedWaiters"`
	// Converged 是收敛判据的结论：任务板全部终态且所有 waiter 已退出。
	Converged bool `json:"converged"`
}

// terminal 判断任务状态是否终态。
func (s TaskStatus) terminal() bool { return s == TaskDone || s == TaskFailed }

// Converged 判断共享任务板是否收敛：板上至少一条任务，且全部任务处于终态。
func (t *Team) Converged() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.taskOrder) == 0 {
		return false
	}
	for _, id := range t.taskOrder {
		if !t.tasks[id].Status.terminal() {
			return false
		}
	}
	return true
}

// ParkedWaiters 返回当前仍停在 park 表里的 waiter 数；收敛后必须为 0（无泄漏）。
func (t *Team) ParkedWaiters() int {
	t.mailbox.mu.Lock()
	defer t.mailbox.mu.Unlock()
	return len(t.mailbox.parked)
}

// TeamRunConverged 是收敛判据的可断言形式：任务板全部任务终态，且所有 waiter 已退出。
func TeamRunConverged(team *Team) bool {
	return team != nil && team.Converged() && team.ParkedWaiters() == 0
}

// RunTeam 由宿主编排一轮团队协作：为每个成员起独立执行，经 mailbox 把初始任务派给
// manager，manager 执行后经 Team.Assign 把子任务派给全部 worker，worker 各自执行后经
// Team.Report 回报，manager 经 mailbox 收到回报后整轮收敛。成员之间没有任何直接调用面。
//
// 返回的 report 在出错时同样非 nil：宿主据此把事实写进运行记录，再决定 run 终态。
func RunTeam(ctx context.Context, team *Team, executor MemberExecutor, opts TeamRunOptions) (*TeamRunReport, error) {
	if team == nil {
		return nil, ErrNoTeam
	}
	if executor == nil {
		return nil, ErrNoExecutor
	}
	if opts.ManagerTask.ID == "" {
		return nil, ErrNoManagerTask
	}
	if opts.WaitTimeout <= 0 {
		return nil, ErrNoWaitTimeout
	}
	if opts.Deadline <= 0 {
		return nil, ErrNoDeadline
	}
	roles, err := teamManagerAndWorkers(team)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, opts.Deadline)
	defer cancel()

	// 宿主把 manager 的初始任务经 mailbox 投出去（唯一出站通道）。
	payload, err := json.Marshal(opts.ManagerTask)
	if err != nil {
		return nil, err
	}
	team.mailbox.Post(Message{From: teamHostID, To: roles.manager.ID, Kind: KindTaskDispatched, Payload: payload})

	state := newTeamRunState(cancel)
	var wg sync.WaitGroup
	for _, member := range team.Members() {
		wg.Add(1)
		go func(member Member) {
			defer wg.Done()
			team.serveMember(runCtx, member, roles, executor, opts.WaitTimeout, state)
		}(member)
	}
	// 所有成员循环都退出后才收口：waiter 泄漏在这里被断言，而不是靠超时兜底。
	wg.Wait()

	report := &TeamRunReport{
		Board:         team.Board(),
		Deliveries:    state.deliveries(),
		Duplicates:    state.duplicates(),
		ParkedWaiters: team.ParkedWaiters(),
		Converged:     TeamRunConverged(team),
	}
	if abortErr := state.abortError(); abortErr != nil {
		return report, abortErr
	}
	if !report.Converged {
		if ctxErr := runCtx.Err(); ctxErr != nil {
			return report, fmt.Errorf("%w: %v", ErrTeamRunNotConverged, ctxErr)
		}
		return report, ErrTeamRunNotConverged
	}
	return report, nil
}

// teamRoles 是本轮协作的执行角色：一个 manager 与若干 worker。
// worker 可以有多个——manager 把同一轮任务拆给每个 worker，各自在自己的成员循环里
// 独立执行；协作面仍然只有 mailbox（D-05 不变）。
type teamRoles struct {
	manager Member
	workers []Member
}

// teamManagerAndWorkers 取登记顺序里的第一个 manager 与全部 worker。
func teamManagerAndWorkers(team *Team) (teamRoles, error) {
	roles := teamRoles{}
	for _, member := range team.Members() {
		switch member.Role {
		case RoleManager:
			if roles.manager.ID == "" {
				roles.manager = member
			}
		case RoleWorker:
			roles.workers = append(roles.workers, member)
		}
	}
	if roles.manager.ID == "" {
		return roles, ErrNoManager
	}
	if len(roles.workers) == 0 {
		return roles, ErrNoWorker
	}
	return roles, nil
}

// serveMember 是单个成员的执行循环：只经 mailbox.Wait 取消息，收到自己的任务才执行。
func (t *Team) serveMember(ctx context.Context, member Member, roles teamRoles, executor MemberExecutor, waitTimeout time.Duration, state *teamRunState) {
	for {
		if ctx.Err() != nil {
			return
		}
		msgs, result := t.mailbox.Wait(ctx, member.ID, waitTimeout)
		switch result {
		case WakeDelivered:
			state.record(member.ID, msgs)
			for _, msg := range msgs {
				if err := t.handleMemberMessage(ctx, member, roles, executor, msg, state); err != nil {
					state.abort(err)
					return
				}
			}
			if state.settled(t, member) {
				return
			}
		case WakeTimedOut:
			// 超时不是错误：回到循环前先看任务板是否已经收敛。
			if state.settled(t, member) {
				return
			}
		default:
			// WakeCancelled：ctx 取消 / 总线关闭 / 已退订，成员循环到此为止。
			return
		}
	}
}

// handleMemberMessage 按消息种类决定这个成员要不要执行、要不要回报。
func (t *Team) handleMemberMessage(ctx context.Context, member Member, roles teamRoles, executor MemberExecutor, msg Message, state *teamRunState) error {
	switch msg.Kind {
	case KindTaskDispatched:
		if member.Role != RoleManager || msg.To != member.ID {
			return nil
		}
		task, err := DecodeTask(msg.Payload)
		if err != nil {
			return err
		}
		output, err := executor.Execute(ctx, member, task)
		if err != nil {
			// 初始任务不在任务板上，无从回报：整轮中止，宿主据此写 run 终态。
			return fmt.Errorf("manager %s 执行失败: %w", member.ID, err)
		}
		// manager 派发：经 Team.Assign 走 mailbox，成员之间不直连。
		// 每个 worker 各拿一条子任务（任务 ID 按 worker 派生，互不冲突），随后在各自的
		// 成员循环里并行执行。
		for _, worker := range roles.workers {
			assigned := Task{ID: assignedTaskID(task.ID, worker.ID), Title: task.Title, Body: output}
			if err := t.Assign(ctx, member.ID, worker.ID, assigned); err != nil {
				return err
			}
		}
		return nil
	case KindTaskAssigned:
		if msg.To != member.ID {
			return nil
		}
		task, err := DecodeTask(msg.Payload)
		if err != nil {
			return err
		}
		if err := t.Report(ctx, member.ID, TaskResult{TaskID: task.ID, Status: TaskInProgress}); err != nil {
			return err
		}
		output, execErr := executor.Execute(ctx, member, task)
		if execErr != nil {
			// 失败也是回报：任务板收敛到 failed，宿主据此写 run 终态。
			return t.Report(ctx, member.ID, TaskResult{TaskID: task.ID, Status: TaskFailed, Error: execErr.Error()})
		}
		return t.Report(ctx, member.ID, TaskResult{TaskID: task.ID, Status: TaskDone, Output: output})
	case KindTaskReported:
		if msg.To != member.ID {
			return nil
		}
		result, err := DecodeTaskResult(msg.Payload)
		if err != nil {
			return err
		}
		state.noteReport(member.ID, result)
		return nil
	case KindBoardUpdated:
		// 任务板广播：成员据此同步自己的任务板视图，不触发执行。
		_, err := DecodeTask(msg.Payload)
		return err
	default:
		// 未知种类不是本成员的执行面：忽略，不猜语义。
		return nil
	}
}

// assignedTaskID 由 manager 任务与 worker 标识派生出子任务 ID（确定性、唯一、可断言）。
func assignedTaskID(managerTaskID, workerID string) string {
	return managerTaskID + "-" + workerID
}

// teamRunState 是宿主侧的协作收口状态：投递记录、重复检测、回报收件箱与中止信号。
type teamRunState struct {
	mu            sync.Mutex
	seen          map[string]int
	ordered       []Delivery
	duplicateList []Delivery
	reports       map[string]map[string]struct{}
	abortErr      error
	abortSignal   func()
}

func newTeamRunState(abortSignal func()) *teamRunState {
	return &teamRunState{
		seen:        map[string]int{},
		reports:     map[string]map[string]struct{}{},
		abortSignal: abortSignal,
	}
}

// record 记下某个成员收到的一批消息，并按 (成员, 消息 ID) 检测重复投递。
func (s *teamRunState) record(memberID string, msgs []Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, msg := range msgs {
		delivery := Delivery{MemberID: memberID, MessageID: msg.ID, Kind: msg.Kind, From: msg.From, To: msg.To, TaskID: payloadTaskID(msg)}
		key := memberID + "\x00" + msg.ID
		s.seen[key]++
		if s.seen[key] > 1 {
			s.duplicateList = append(s.duplicateList, delivery)
		}
		s.ordered = append(s.ordered, delivery)
	}
}

// noteReport 记下成员（manager）经 mailbox 收到的回报。
func (s *teamRunState) noteReport(memberID string, result TaskResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reports[memberID] == nil {
		s.reports[memberID] = map[string]struct{}{}
	}
	s.reports[memberID][result.TaskID] = struct{}{}
}

// settled 判断这个成员循环是否可以退出：任务板已收敛，且 manager 已经收到板上每条任务的
// 回报（收 worker 回报是 manager 侧的职责，不能因为板终态就提前退出）。
func (s *teamRunState) settled(team *Team, member Member) bool {
	if !team.Converged() {
		return false
	}
	if member.Role != RoleManager {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	received := s.reports[member.ID]
	for _, task := range team.Board() {
		if _, ok := received[task.ID]; !ok {
			return false
		}
	}
	return true
}

func (s *teamRunState) deliveries() []Delivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Delivery(nil), s.ordered...)
}

func (s *teamRunState) duplicates() []Delivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.duplicateList) == 0 {
		return nil
	}
	return append([]Delivery(nil), s.duplicateList...)
}

func (s *teamRunState) abort(err error) {
	s.mu.Lock()
	if s.abortErr == nil {
		s.abortErr = err
	}
	signal := s.abortSignal
	s.mu.Unlock()
	if signal != nil {
		signal()
	}
}

func (s *teamRunState) abortError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.abortErr
}

// payloadTaskID 尽力从消息载荷里取任务 ID（取不到就留空，不影响投递记录本身）。
func payloadTaskID(msg Message) string {
	if len(msg.Payload) == 0 {
		return ""
	}
	if msg.Kind == KindTaskReported {
		if result, err := DecodeTaskResult(msg.Payload); err == nil {
			return result.TaskID
		}
		return ""
	}
	if task, err := DecodeTask(msg.Payload); err == nil {
		return task.ID
	}
	return ""
}
