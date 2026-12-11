package dramagon

// 票 01-09 T1 的验收测试：mailbox 宿主消息总线 + 团队编排。
// 不需要 DB、不 spawn 进程；所有 Wait 都带超时，防止测试挂死。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"
)

// waitForParked 等到至少 want 个 waiter 进入 park 状态，保证「先等待、后投递」的时序。
func waitForParked(t *testing.T, mb *Mailbox, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mb.mu.Lock()
		got := len(mb.parked)
		mb.mu.Unlock()
		if got >= want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("等待 %d 个 waiter park 超时", want)
}

func parkedCount(mb *Mailbox) int {
	mb.mu.Lock()
	defer mb.mu.Unlock()
	return len(mb.parked)
}

func messageIDs(msgs []Message) []string {
	out := make([]string, 0, len(msgs))
	for _, msg := range msgs {
		out = append(out, msg.ID)
	}
	return out
}

func findKind(msgs []Message, kind, to string) *Message {
	for i := range msgs {
		if msgs[i].Kind == kind && msgs[i].To == to {
			return &msgs[i]
		}
	}
	return nil
}

// 1. 单 waiter 收发：Subscribe → Post → Wait 返回 WakeDelivered 且 batch 含该消息。
func TestMailboxSingleWaiterDelivery(t *testing.T) {
	mb := NewMailbox()
	defer mb.Close()
	mb.Subscribe("worker")
	mb.Post(Message{ID: "m1", From: "manager", To: "worker", Kind: KindTaskAssigned, Payload: json.RawMessage(`{"n":1}`)})

	msgs, res := mb.Wait(context.Background(), "worker", time.Second)
	if res != WakeDelivered || len(msgs) != 1 {
		t.Fatalf("等待 = %v / %v，期望 delivered / 1 条", res, messageIDs(msgs))
	}
	got := msgs[0]
	if got.ID != "m1" || got.From != "manager" || got.To != "worker" || got.Kind != KindTaskAssigned {
		t.Fatalf("消息字段不符：%+v", got)
	}
	if string(got.Payload) != `{"n":1}` || got.CreatedAt.IsZero() {
		t.Fatalf("payload = %q，CreatedAt = %v", string(got.Payload), got.CreatedAt)
	}
	// 退订后不再投递，等待立刻是 Cancelled，且 waiter 不留在 park 表。
	mb.Unsubscribe("worker")
	if _, res := mb.Wait(context.Background(), "worker", 50*time.Millisecond); res != WakeCancelled {
		t.Fatalf("退订后等待结果 = %v，期望 %v", res, WakeCancelled)
	}
	if parkedCount(mb) != 0 {
		t.Fatalf("退订后仍有 %d 个 waiter 留在 park 表", parkedCount(mb))
	}
}

// 2. 共享 batch：一次 Post 唤醒全部 3 个 waiter，且三者共用同一份 batch。
//
// 反例注释：如果实现给每个 waiter 各发一份 batch 拷贝，这里会失败——三个 batch 的
// 底层数组不同（首元素地址不相等），或者长度 / 消息 ID 不一致。
func TestMailboxSharedBatchWakesAllWaiters(t *testing.T) {
	mb := NewMailbox()
	defer mb.Close()
	ids := []string{"w1", "w2", "w3"}
	for _, id := range ids {
		mb.Subscribe(id)
	}

	type wake struct {
		batch    Batch
		result   WakeResult
		subID    string
		firstMsg *Message
	}
	results := make([]wake, len(ids))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			<-start
			batch, res := mb.WaitBatch(context.Background(), id, 2*time.Second)
			results[i] = wake{batch: batch, result: res, subID: id}
			if len(batch.Messages) > 0 {
				results[i].firstMsg = &batch.Messages[0]
			}
		}(i, id)
	}
	close(start)
	waitForParked(t, mb, len(ids))
	mb.Post(Message{ID: "shared-1", From: "host", Kind: "ping"})
	wg.Wait()

	for _, got := range results {
		if got.result != WakeDelivered || len(got.batch.Messages) != 1 || got.batch.Messages[0].ID != "shared-1" {
			t.Fatalf("%s = %v / %v，期望 delivered / [shared-1]", got.subID, got.result, messageIDs(got.batch.Messages))
		}
		if got.batch.Replayed {
			t.Fatalf("%s 等待期间到达的消息不应标记为重放", got.subID)
		}
		if got.firstMsg == nil {
			t.Fatalf("%s 没有拿到消息", got.subID)
		}
	}
	// 三者共用同一份 batch：首元素地址相同，而不是每个 waiter 一份拷贝。
	if results[0].firstMsg != results[1].firstMsg || results[1].firstMsg != results[2].firstMsg {
		t.Fatal("三个 waiter 没有共用同一份 batch（各自拿到拷贝）")
	}
}

// 3①. 三值结果：超时未收到 → WakeTimedOut（不是错误，也不阻塞超过超时）。
//
// 反例注释：如果 Wait 没有超时（无限阻塞），这个用例会挂死而不是失败。
func TestMailboxWaitTimesOut(t *testing.T) {
	mb := NewMailbox()
	defer mb.Close()
	mb.Subscribe("idle")

	begin := time.Now()
	msgs, res := mb.Wait(context.Background(), "idle", 50*time.Millisecond)
	elapsed := time.Since(begin)

	if res != WakeTimedOut || len(msgs) != 0 {
		t.Fatalf("等待 = %v / %v，期望 timed_out / 空", res, messageIDs(msgs))
	}
	if elapsed > 2*time.Second {
		t.Fatalf("超时后仍未返回：%s", elapsed)
	}
	if parkedCount(mb) != 0 {
		t.Fatalf("超时返回后仍有 %d 个 waiter 留在 park 表", parkedCount(mb))
	}
}

// 3②. 三值结果：等待期间 ctx 取消 → WakeCancelled。
func TestMailboxWaitCancelledByContext(t *testing.T) {
	mb := NewMailbox()
	defer mb.Close()
	mb.Subscribe("idle")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	begin := time.Now()
	msgs, res := mb.Wait(ctx, "idle", 5*time.Second)
	elapsed := time.Since(begin)

	if res != WakeCancelled || len(msgs) != 0 {
		t.Fatalf("等待 = %v / %v，期望 cancelled / 空", res, messageIDs(msgs))
	}
	if elapsed > 2*time.Second {
		t.Fatalf("ctx 取消后仍未返回：%s", elapsed)
	}
}

// 3③. 三值结果：mailbox.Close() 唤醒所有 waiter → WakeCancelled；之后 Wait 也是 Cancelled。
func TestMailboxWaitCancelledByClose(t *testing.T) {
	mb := NewMailbox()
	mb.Subscribe("s1")
	mb.Subscribe("s2")

	done := make(chan WakeResult, 2)
	for _, id := range []string{"s1", "s2"} {
		go func(id string) {
			_, res := mb.Wait(context.Background(), id, 5*time.Second)
			done <- res
		}(id)
	}
	waitForParked(t, mb, 2)
	mb.Close()

	for i := 0; i < 2; i++ {
		select {
		case res := <-done:
			if res != WakeCancelled {
				t.Fatalf("Close 后 waiter 结果 = %v，期望 %v", res, WakeCancelled)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Close 之后 waiter 仍未被唤醒")
		}
	}
	// 关闭后投递是空操作，等待立刻 Cancelled（不投递保留的 batch）。
	mb.Post(Message{ID: "after-close", Kind: "ping"})
	if _, res := mb.Wait(context.Background(), "s1", time.Second); res != WakeCancelled {
		t.Fatalf("Close 之后 Wait 结果 = %v，期望 %v", res, WakeCancelled)
	}
	if parkedCount(mb) != 0 {
		t.Fatalf("Close 后仍有 %d 个 waiter 留在 park 表", parkedCount(mb))
	}
}

// 4. 不重复投递：同一 subscriber 第二次 Wait 拿不到第一批；晚到 waiter 标记为重放。
func TestMailboxNoDuplicateDeliveryAndReplayFlag(t *testing.T) {
	mb := NewMailbox()
	defer mb.Close()
	mb.Subscribe("early")

	type early struct {
		batch  Batch
		result WakeResult
	}
	got := make(chan early, 1)
	go func() {
		batch, res := mb.WaitBatch(context.Background(), "early", 2*time.Second)
		got <- early{batch: batch, result: res}
	}()
	waitForParked(t, mb, 1)
	mb.Post(Message{ID: "once", From: "host", Kind: "ping"})

	first := <-got
	if first.result != WakeDelivered || len(first.batch.Messages) != 1 || first.batch.Replayed {
		t.Fatalf("首次等待 = %v / %v / replayed=%v", first.result, messageIDs(first.batch.Messages), first.batch.Replayed)
	}
	// 同一 subscriber 连续第二次 Wait：游标已推进，拿不到第一批。
	if msgs, res := mb.Wait(context.Background(), "early", 50*time.Millisecond); res != WakeTimedOut || len(msgs) != 0 {
		t.Fatalf("第二次等待 = %v / %v，期望 timed_out / 空", res, messageIDs(msgs))
	}
	// 晚到的 waiter：拿到同一批，但标记为重放；之后再 Wait 同样拿不到。
	mb.Subscribe("late")
	late, lateRes := mb.WaitBatch(context.Background(), "late", time.Second)
	if lateRes != WakeDelivered || len(late.Messages) != 1 || late.Messages[0].ID != "once" {
		t.Fatalf("晚到 waiter = %v / %v，期望 delivered / [once]", lateRes, messageIDs(late.Messages))
	}
	if !late.Replayed {
		t.Fatal("晚到 waiter 拿到的 batch 应标记为重放")
	}
	if _, res := mb.Wait(context.Background(), "late", 50*time.Millisecond); res != WakeTimedOut {
		t.Fatalf("晚到 waiter 第二次等待 = %v，期望 %v", res, WakeTimedOut)
	}
}

// 5. 目标过滤：To 非空只投给目标 subscriber；To 空 = 广播。
func TestMailboxTargetFiltering(t *testing.T) {
	mb := NewMailbox()
	defer mb.Close()
	mb.Subscribe("w1")
	mb.Subscribe("w2")
	mb.Post(Message{ID: "direct", From: "manager", To: "w1", Kind: KindTaskAssigned})
	mb.Post(Message{ID: "bcast", From: "manager", Kind: KindBoardUpdated})

	w1, res1 := mb.Wait(context.Background(), "w1", time.Second)
	if res1 != WakeDelivered {
		t.Fatalf("w1 等待结果 = %v，期望 %v", res1, WakeDelivered)
	}
	if got := messageIDs(w1); len(got) != 2 || got[0] != "direct" || got[1] != "bcast" {
		t.Fatalf("w1 收到 %v，期望 [direct bcast]", got)
	}
	w2, res2 := mb.Wait(context.Background(), "w2", time.Second)
	if res2 != WakeDelivered {
		t.Fatalf("w2 等待结果 = %v，期望 %v", res2, WakeDelivered)
	}
	if got := messageIDs(w2); len(got) != 1 || got[0] != "bcast" {
		t.Fatalf("w2 收到 %v，期望只有广播 [bcast]", got)
	}
	// 定向给未订阅目标的消息不会漏给其它订阅者。
	mb.Post(Message{ID: "to-nobody", To: "ghost", Kind: KindTaskAssigned})
	if _, res := mb.Wait(context.Background(), "w1", 50*time.Millisecond); res != WakeTimedOut {
		t.Fatalf("定向给别人的消息不应投给 w1：%v", res)
	}
}

// 6. 并发安全：20 个 goroutine 各 Post 5 条 + 10 个 goroutine 各 Wait 两次。
// 在 -race 下必须不 panic、不死锁、不重复投递。
func TestMailboxConcurrentPostAndWait(t *testing.T) {
	mb := NewMailbox()
	defer mb.Close()

	const posters = 20
	const perPoster = 5
	const waiters = 10

	ids := make([]string, 0, waiters)
	for i := 0; i < waiters; i++ {
		id := fmt.Sprintf("sub-%02d", i)
		ids = append(ids, id)
		mb.Subscribe(id)
	}

	type waiterResult struct {
		delivered int
		seen      map[string]int
	}
	results := make([]waiterResult, waiters)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			out := waiterResult{seen: map[string]int{}}
			for round := 0; round < 2; round++ {
				msgs, res := mb.Wait(context.Background(), id, 2*time.Second)
				if res == WakeDelivered {
					out.delivered++
				}
				for _, msg := range msgs {
					if msg.ID == "" {
						t.Errorf("%s 收到空 ID 的消息", id)
						continue
					}
					out.seen[msg.ID]++
				}
			}
			results[i] = out
		}(i, id)
	}
	waitForParked(t, mb, waiters)

	for p := 0; p < posters; p++ {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			for n := 0; n < perPoster; n++ {
				mb.Post(Message{ID: fmt.Sprintf("p%02d-%d", p, n), From: "host", Kind: "ping"})
			}
		}(p)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("并发 Post/Wait 死锁或超时")
	}

	for i, got := range results {
		if got.delivered == 0 {
			t.Fatalf("%s 两次等待都没收到消息（并发投递丢失）", ids[i])
		}
		for id, count := range got.seen {
			if count > 1 {
				t.Fatalf("%s 重复收到消息 %s 共 %d 次", ids[i], id, count)
			}
		}
	}
	if parkedCount(mb) != 0 {
		t.Fatalf("并发结束后仍有 %d 个 waiter 留在 park 表", parkedCount(mb))
	}
}

// 7. Truth 1 的核心：manager + worker（不同 CLI / 不同模型）经 mailbox 完成一个任务。
func TestMailboxTeamManagerWorkerCollaboration(t *testing.T) {
	mb := NewMailbox()
	defer mb.Close()
	ctx := context.Background()

	team, err := NewTeam(mb,
		Member{ID: "manager", Role: RoleManager, Adapter: "claude-code", Model: "model-a", Workspace: "wt-manager"},
		Member{ID: "worker", Role: RoleWorker, Adapter: "codex", Model: "model-b", Workspace: "wt-worker"},
	)
	if err != nil {
		t.Fatalf("NewTeam 失败：%v", err)
	}
	members := team.Members()
	if len(members) != 2 || members[0].Adapter == members[1].Adapter || members[0].Model == members[1].Model {
		t.Fatalf("两个成员应使用不同 adapter 与不同模型：%+v", members)
	}

	if err := team.Assign(ctx, "manager", "worker", Task{ID: "t1", Title: "实现 mailbox", Body: "按票面实现"}); err != nil {
		t.Fatalf("Assign 失败：%v", err)
	}
	// worker 侧经 mailbox 收到任务。
	msgs, res := mb.Wait(ctx, "worker", 2*time.Second)
	if res != WakeDelivered {
		t.Fatalf("worker 等待结果 = %v，期望 %v", res, WakeDelivered)
	}
	assigned := findKind(msgs, KindTaskAssigned, "worker")
	if assigned == nil {
		t.Fatalf("worker 没有收到派发消息：%+v", msgs)
	}
	task, err := DecodeTask(assigned.Payload)
	if err != nil {
		t.Fatalf("解析派发任务失败：%v", err)
	}
	if task.ID != "t1" || task.Assignee != "worker" || task.From != "manager" || task.Status != TaskAssigned {
		t.Fatalf("派发任务内容不符：%+v", task)
	}

	// worker 回报结果，manager 侧经 mailbox 收到。
	if err := team.Report(ctx, "worker", TaskResult{TaskID: "t1", Status: TaskDone, Output: "已实现"}); err != nil {
		t.Fatalf("Report 失败：%v", err)
	}
	msgs, res = mb.Wait(ctx, "manager", 2*time.Second)
	if res != WakeDelivered {
		t.Fatalf("manager 等待结果 = %v，期望 %v", res, WakeDelivered)
	}
	reported := findKind(msgs, KindTaskReported, "manager")
	if reported == nil {
		t.Fatalf("manager 没有收到回报消息：%+v", msgs)
	}
	result, err := DecodeTaskResult(reported.Payload)
	if err != nil {
		t.Fatalf("解析回报失败：%v", err)
	}
	if result.TaskID != "t1" || result.Status != TaskDone || result.Output != "已实现" {
		t.Fatalf("回报内容不符：%+v", result)
	}
	// 共享任务板：任务在板上且状态已更新。
	board := team.Board()
	if len(board) != 1 || board[0].ID != "t1" || board[0].Status != TaskDone || board[0].Result != "已实现" {
		t.Fatalf("任务板状态不符：%+v", board)
	}
}

// 8. 成员不直连：Assign 产生的消息必须出现在总线里——连一个不是团队成员的第三方订阅者
// 都能看到任务板广播。若实现让成员持有彼此引用直调，这里会收不到消息。
func TestMailboxTeamMembersCommunicateOnlyViaMailbox(t *testing.T) {
	mb := NewMailbox()
	defer mb.Close()
	ctx := context.Background()

	team, err := NewTeam(mb,
		Member{ID: "manager", Role: RoleManager, Adapter: "claude-code", Model: "model-a"},
		Member{ID: "worker", Role: RoleWorker, Adapter: "codex", Model: "model-b"},
	)
	if err != nil {
		t.Fatalf("NewTeam 失败：%v", err)
	}
	mb.Subscribe("observer") // 第三方：不是团队成员

	if err := team.Assign(ctx, "manager", "worker", Task{ID: "t1", Title: "实现 mailbox"}); err != nil {
		t.Fatalf("Assign 失败：%v", err)
	}
	msgs, res := mb.Wait(ctx, "observer", 2*time.Second)
	if res != WakeDelivered {
		t.Fatalf("第三方订阅者等待结果 = %v，期望 %v（消息没有走总线）", res, WakeDelivered)
	}
	if len(msgs) != 1 || msgs[0].Kind != KindBoardUpdated || msgs[0].From != "manager" || msgs[0].To != "" {
		t.Fatalf("第三方应只看到未定向的任务板广播：%+v", msgs)
	}
	boardTask, err := DecodeTask(msgs[0].Payload)
	if err != nil {
		t.Fatalf("解析广播任务失败：%v", err)
	}
	if boardTask.ID != "t1" || boardTask.Assignee != "worker" {
		t.Fatalf("广播里的任务快照不符：%+v", boardTask)
	}
}

// 8b. 结构断言：成员只持有纯数据，Team 不导出字段、内部也没有 mailbox 之外的通道。
func TestMailboxTeamMembersHoldNoCrossReferences(t *testing.T) {
	memberType := reflect.TypeOf(Member{})
	for i := 0; i < memberType.NumField(); i++ {
		field := memberType.Field(i)
		switch field.Type.Kind() {
		case reflect.Func, reflect.Chan, reflect.Interface, reflect.Ptr, reflect.Map, reflect.Slice, reflect.UnsafePointer:
			t.Fatalf("Member.%s 的类型 %s 可承载引用，成员之间可能直连", field.Name, field.Type)
		}
	}
	teamType := reflect.TypeOf(Team{})
	for i := 0; i < teamType.NumField(); i++ {
		field := teamType.Field(i)
		if field.IsExported() {
			t.Fatalf("Team.%s 被导出，外部可绕过 mailbox 直接操作内部状态", field.Name)
		}
		if field.Type.Kind() == reflect.Chan {
			t.Fatalf("Team.%s 是 channel：成员之间出现了 mailbox 之外的通道", field.Name)
		}
	}
}

// 9. NewTeam 校验：空成员列表 / 重复 ID / 非法 Role / 空 Adapter / 空 ID / nil mailbox。
func TestMailboxNewTeamValidation(t *testing.T) {
	valid := Member{ID: "m", Role: RoleManager, Adapter: "claude-code", Model: "model-a"}
	cases := []struct {
		name    string
		mailbox *Mailbox
		members []Member
		want    error
	}{
		{name: "nil mailbox", members: []Member{valid}, want: ErrNoMailbox},
		{name: "no members", mailbox: NewMailbox(), want: ErrNoMembers},
		{name: "empty id", mailbox: NewMailbox(), members: []Member{{Role: RoleWorker, Adapter: "codex"}}, want: ErrEmptyMemberID},
		{name: "duplicate id", mailbox: NewMailbox(), members: []Member{valid, {ID: "m", Role: RoleWorker, Adapter: "codex"}}, want: ErrDuplicateMember},
		{name: "invalid role", mailbox: NewMailbox(), members: []Member{{ID: "x", Role: Role("boss"), Adapter: "codex"}}, want: ErrInvalidRole},
		{name: "empty adapter", mailbox: NewMailbox(), members: []Member{{ID: "x", Role: RoleWorker}}, want: ErrEmptyAdapter},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			team, err := NewTeam(tc.mailbox, tc.members...)
			if !errors.Is(err, tc.want) {
				t.Fatalf("错误 = %v，期望 %v", err, tc.want)
			}
			if team != nil {
				t.Fatal("校验失败时不应返回 team")
			}
		})
	}

	// 校验失败的构造不留下订阅；成功的构造会登记订阅。
	mb := NewMailbox()
	defer mb.Close()
	if _, err := NewTeam(mb, Member{ID: "bad", Role: Role("boss"), Adapter: "codex"}); !errors.Is(err, ErrInvalidRole) {
		t.Fatalf("非法角色应报错：%v", err)
	}
	if _, res := mb.Wait(context.Background(), "bad", 50*time.Millisecond); res != WakeCancelled {
		t.Fatalf("校验失败的成员不应被订阅：%v", res)
	}
	team, err := NewTeam(mb, valid, Member{ID: "w", Role: RoleWorker, Adapter: "codex", Model: "model-b"})
	if err != nil {
		t.Fatalf("NewTeam 失败：%v", err)
	}
	if _, res := mb.Wait(context.Background(), "w", 50*time.Millisecond); res != WakeTimedOut {
		t.Fatalf("成员应已订阅（无消息应超时而不是取消）：%v", res)
	}
	if _, ok := team.Lookup("m"); !ok {
		t.Fatal("Lookup 应能查到成员")
	}
}

// 派发只由 manager 发起；任务 ID 不能重复；回报必须指向已知任务与可回报状态。
func TestMailboxTeamAssignGuards(t *testing.T) {
	mb := NewMailbox()
	defer mb.Close()
	ctx := context.Background()
	team, err := NewTeam(mb,
		Member{ID: "manager", Role: RoleManager, Adapter: "claude-code", Model: "model-a"},
		Member{ID: "worker", Role: RoleWorker, Adapter: "codex", Model: "model-b"},
		Member{ID: "peer", Role: RolePeer, Adapter: "gemini", Model: "model-c"},
	)
	if err != nil {
		t.Fatalf("NewTeam 失败：%v", err)
	}
	if err := team.Assign(ctx, "manager", "worker", Task{ID: "t1", Title: "正常"}); err != nil {
		t.Fatalf("Assign 失败：%v", err)
	}
	guards := []struct {
		name string
		run  func() error
		want error
	}{
		{"非 manager 派发", func() error { return team.Assign(ctx, "worker", "peer", Task{ID: "t2", Title: "越权"}) }, ErrNotManager},
		{"派给未知成员", func() error { return team.Assign(ctx, "manager", "ghost", Task{ID: "t2", Title: "未知"}) }, ErrUnknownMember},
		{"空任务 ID", func() error { return team.Assign(ctx, "manager", "worker", Task{Title: "空 ID"}) }, ErrInvalidTask},
		{"重复任务 ID", func() error { return team.Assign(ctx, "manager", "worker", Task{ID: "t1", Title: "重复"}) }, ErrDuplicateTask},
		{"不可回报的状态", func() error { return team.Report(ctx, "worker", TaskResult{TaskID: "t1", Status: TaskPending}) }, ErrInvalidResult},
		{"回报未知任务", func() error { return team.Report(ctx, "worker", TaskResult{TaskID: "ghost", Status: TaskDone}) }, ErrUnknownTask},
	}
	for _, guard := range guards {
		if err := guard.run(); !errors.Is(err, guard.want) {
			t.Fatalf("%s：错误 = %v，期望 %v", guard.name, err, guard.want)
		}
	}
	if board := team.Board(); len(board) != 1 || board[0].Status != TaskAssigned {
		t.Fatalf("任务板应只有一条 assigned 任务：%+v", board)
	}
}
