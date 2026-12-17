package dramagon

// 宿主消息总线（票 01-09 T1 / S11 团队模式）。
//
// D-05：团队模式由宿主编排，Agent 之间不直接互调——一切经宿主 mailbox。本文件照
// Orca MessageWake 的形态实现：共享 batch + 三值等待结果。
//
// 共享 batch 的实现：
//   - 消息按目标分桶累积（To=="" 的广播一个桶，每个定向目标一个桶），桶内只追加；
//   - 一次 Post 唤醒所有匹配的 park waiter，它们在同一把锁内取走同一批——返回的是
//     batch 自己的切片，不是每个 waiter 一份拷贝（多个 waiter 共用同一底层数组）；
//   - batch 被取走即封存（seal）：之后到达的消息进新 batch；封存 batch 留在有界保留
//     窗口里，供晚到的 waiter 重放；
//   - 每个订阅者一个游标（已消费到的最大 batch 序号），保证同一 batch 对同一
//     subscriber 只给一次；Batch.Replayed 区分「首次投递」与「重放给晚到的 waiter」。
//
// 并发：所有状态都在同一把互斥锁内读写。waiter 的注册与「取一次」的检查在同一临界
// 区完成，因此不存在丢唤醒；唤醒用容量 1 的缓冲 channel + 非阻塞发送，锁内发送也不会
// 死锁。waiter 退出时由 defer 从 park 表移除，不泄漏。

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"sync"
	"time"
)

// MaxRetainedBatches 是封存 batch 的保留上限，超出后淘汰最旧的。
// 保留窗口只服务于「晚到 waiter 的重放」；正在 park 的 waiter 会被每次 Post 唤醒，
// 不会因为淘汰而丢消息。
const MaxRetainedBatches = 32

// WakeResult 是等待的三值结果（照 Orca 的 kept/gone/unknown 语义）。
type WakeResult int

const (
	// WakeDelivered 表示收到了消息。
	WakeDelivered WakeResult = iota
	// WakeTimedOut 表示超时未收到：不是错误，是正常的三值之一。
	WakeTimedOut
	// WakeCancelled 表示等待被取消（ctx 取消、mailbox 关闭或订阅者已退订）。
	WakeCancelled
)

// String 返回三值结果的名字，便于日志与断言。
func (r WakeResult) String() string {
	switch r {
	case WakeDelivered:
		return "delivered"
	case WakeTimedOut:
		return "timed_out"
	case WakeCancelled:
		return "cancelled"
	default:
		return "unknown"
	}
}

// Message 是一条宿主投递的消息。
type Message struct {
	ID        string          `json:"id"`
	From      string          `json:"from"`
	To        string          `json:"to,omitempty"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	CreatedAt time.Time       `json:"createdAt"`
}

// Batch 是一次唤醒交付的消息批。
type Batch struct {
	// Seq 是这批消息所属 batch 的序号（多批合并时取最大者）。
	Seq uint64
	// Messages 是交付的消息。只有一个 batch 待取时它是该 batch 的共享切片：
	// 多个 waiter 拿到同一底层数组，调用方必须只读（需要私有副本请自行 copy）。
	Messages []Message
	// Replayed 为 true 表示这是重放：batch 到达时该订阅者没有在等待。
	Replayed bool
}

// batch 是一个目标桶里累积的消息，seal 之后只读。
type batch struct {
	seq  uint64
	to   string
	msgs []Message
	// live 记录 batch 累积期间处于 park 状态的匹配订阅者：他们在消息到达时就在等，
	// 属于首次投递；不在表里的订阅者拿到的是重放。
	live map[string]bool
}

func (b *batch) matches(subscriberID string) bool { return b.to == "" || b.to == subscriberID }

// subscriberState 是一个订阅者的消费进度。
type subscriberState struct {
	cursor uint64
}

// waiter 是一次正在进行的等待。
type waiter struct {
	id     string
	notify chan struct{}
}

// parkOutcome 是 park 期间的四种退出原因。
type parkOutcome int

const (
	parkNotified parkOutcome = iota
	parkTimedOut
	parkCtxDone
	parkClosed
)

// Mailbox 是宿主侧的消息总线：Agent 之间不直连，一切经宿主（D-05）。
type Mailbox struct {
	mu       sync.Mutex
	subs     map[string]*subscriberState
	open     map[string]*batch
	sealed   []*batch
	parked   map[*waiter]struct{}
	closed   bool
	closedCh chan struct{}
	seq      uint64
	msgSeq   uint64
}

// NewMailbox 返回一个空总线。零值 Mailbox 也可用（内部惰性初始化）。
func NewMailbox() *Mailbox {
	m := &Mailbox{}
	m.mu.Lock()
	m.ensureLocked()
	m.mu.Unlock()
	return m
}

func (m *Mailbox) ensureLocked() {
	if m.subs == nil {
		m.subs = map[string]*subscriberState{}
	}
	if m.open == nil {
		m.open = map[string]*batch{}
	}
	if m.parked == nil {
		m.parked = map[*waiter]struct{}{}
	}
	if m.closedCh == nil {
		m.closedCh = make(chan struct{})
	}
}

// Subscribe 登记订阅者。重复登记保留已有游标（不会重新投递已消费的消息）；
// 关闭后登记是空操作。
func (m *Mailbox) Subscribe(subscriberID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	if m.closed || subscriberID == "" {
		return
	}
	if _, ok := m.subs[subscriberID]; !ok {
		m.subs[subscriberID] = &subscriberState{}
	}
}

// Unsubscribe 移除订阅者并唤醒它正在进行的等待（返回 WakeCancelled）。
// 退订后重新订阅会从游标 0 开始，即重放保留窗口里的 batch。
func (m *Mailbox) Unsubscribe(subscriberID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	delete(m.subs, subscriberID)
	for w := range m.parked {
		if w.id == subscriberID {
			signal(w)
		}
	}
}

// Post 投递一条消息并唤醒所有匹配的 waiter。ID 为空时自动分配，CreatedAt 为零值时
// 取当前时间；To 为空表示广播。关闭后的投递是空操作（不 panic、不入队）。
func (m *Mailbox) Post(msg Message) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	if m.closed {
		return
	}
	m.msgSeq++
	if msg.ID == "" {
		msg.ID = "msg-" + strconv.FormatUint(m.msgSeq, 10)
	}
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = time.Now()
	}
	b := m.open[msg.To]
	if b == nil {
		m.seq++
		b = &batch{seq: m.seq, to: msg.To, live: map[string]bool{}}
		m.open[msg.To] = b
	}
	b.msgs = append(b.msgs, msg)
	for w := range m.parked {
		if msg.To == "" || w.id == msg.To {
			b.live[w.id] = true
			signal(w)
		}
	}
}

// Close 关闭总线并唤醒所有 waiter（它们返回 WakeCancelled）。可重复调用。
// 关闭后 Post 是空操作、Wait 立即返回 WakeCancelled。
func (m *Mailbox) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	if m.closed {
		return
	}
	m.closed = true
	close(m.closedCh)
	for w := range m.parked {
		signal(w)
	}
}

// Wait 等待投递给 subscriberID 的消息，必须带超时与取消：
//   - 收到消息：返回该批消息与 WakeDelivered；
//   - 超时未收到：返回 nil 与 WakeTimedOut（不是错误）；
//   - ctx 取消 / 总线关闭 / 未订阅：返回 nil 与 WakeCancelled。
//
// timeout <= 0 表示只轮询一次（不 park），无消息即 WakeTimedOut——不给「忘了传超时」
// 变成无限等待的机会。超时退出前会在锁内最后取一次，避免与投递擦肩而过。
func (m *Mailbox) Wait(ctx context.Context, subscriberID string, timeout time.Duration) (batch []Message, result WakeResult) {
	out, res := m.WaitBatch(ctx, subscriberID, timeout)
	return out.Messages, res
}

// WaitBatch 与 Wait 相同，但额外返回 batch 序号与 Replayed 标记。
func (m *Mailbox) WaitBatch(ctx context.Context, subscriberID string, timeout time.Duration) (Batch, WakeResult) {
	if ctx == nil {
		ctx = context.Background()
	}
	var timeoutCh <-chan time.Time
	if timeout > 0 {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		timeoutCh = timer.C
	}
	expired := false
	for {
		m.mu.Lock()
		m.ensureLocked()
		if m.closed || ctx.Err() != nil {
			m.mu.Unlock()
			return Batch{}, WakeCancelled
		}
		state, ok := m.subs[subscriberID]
		if !ok {
			m.mu.Unlock()
			return Batch{}, WakeCancelled
		}
		if out, taken := m.takeLocked(subscriberID, state); taken {
			m.mu.Unlock()
			return out, WakeDelivered
		}
		if timeoutCh == nil || expired {
			m.mu.Unlock()
			return Batch{}, WakeTimedOut
		}
		// 注册与上面的「取一次」检查在同一临界区完成，因此不会丢唤醒。
		w := &waiter{id: subscriberID, notify: make(chan struct{}, 1)}
		m.parked[w] = struct{}{}
		closedCh := m.closedCh
		m.mu.Unlock()

		outcome := m.awaitParked(ctx, w, timeoutCh, closedCh)
		expired = outcome == parkTimedOut
	}
}

// awaitParked 阻塞到被唤醒 / 超时 / ctx 取消 / 总线关闭，返回退出原因。
// waiter 在返回时由 defer 从 park 表移除，不泄漏。
func (m *Mailbox) awaitParked(ctx context.Context, w *waiter, timeoutCh <-chan time.Time, closedCh <-chan struct{}) parkOutcome {
	defer m.unpark(w)
	select {
	case <-w.notify:
		return parkNotified
	case <-timeoutCh:
		return parkTimedOut
	case <-ctx.Done():
		return parkCtxDone
	case <-closedCh:
		return parkClosed
	}
}

func (m *Mailbox) unpark(w *waiter) {
	m.mu.Lock()
	delete(m.parked, w)
	m.mu.Unlock()
}

// takeLocked 取走该订阅者尚未消费的全部 batch（封存仍在累积的桶），并推进游标。
// 调用方必须持有 m.mu。
func (m *Mailbox) takeLocked(subscriberID string, state *subscriberState) (Batch, bool) {
	taken := make([]*batch, 0, 2)
	for _, b := range m.sealed {
		if b.seq > state.cursor && b.matches(subscriberID) {
			taken = append(taken, b)
		}
	}
	for _, key := range [2]string{"", subscriberID} {
		b, ok := m.open[key]
		if !ok || b.seq <= state.cursor || len(b.msgs) == 0 {
			continue
		}
		delete(m.open, key)
		m.sealed = append(m.sealed, b)
		taken = append(taken, b)
	}
	if len(taken) == 0 {
		return Batch{}, false
	}
	if len(m.sealed) > MaxRetainedBatches {
		m.sealed = m.sealed[len(m.sealed)-MaxRetainedBatches:]
	}
	sort.Slice(taken, func(i, j int) bool { return taken[i].seq < taken[j].seq })
	state.cursor = taken[len(taken)-1].seq
	return buildBatch(taken, subscriberID), true
}

// buildBatch 把取到的 batch 拼成交付结果。只有一个 batch 时直接返回它的共享切片；
// 多个 batch 时按序号升序拼接（此时每个 waiter 拿到自己的拼接副本）。
func buildBatch(taken []*batch, subscriberID string) Batch {
	newest := taken[len(taken)-1]
	if len(taken) == 1 {
		return Batch{Seq: newest.seq, Messages: newest.msgs, Replayed: !newest.live[subscriberID]}
	}
	total := 0
	replayed := false
	for _, b := range taken {
		total += len(b.msgs)
		if !b.live[subscriberID] {
			replayed = true
		}
	}
	merged := make([]Message, 0, total)
	for _, b := range taken {
		merged = append(merged, b.msgs...)
	}
	return Batch{Seq: newest.seq, Messages: merged, Replayed: replayed}
}

// signal 非阻塞唤醒：容量 1 的缓冲 channel 保证锁内发送不会死锁，也不会丢信号。
func signal(w *waiter) {
	select {
	case w.notify <- struct{}{}:
	default:
	}
}
