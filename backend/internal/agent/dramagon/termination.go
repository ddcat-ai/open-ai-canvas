package dramagon

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// 优雅阶梯四段（票面给定值）。每一段是「发出动作后最多等这么久」，不是固定 sleep。
const (
	StdinEndGrace = 1 * time.Second
	SigtermGrace  = 3 * time.Second
	SigkillGrace  = 1500 * time.Millisecond
	DrainGrace    = 1 * time.Second
	// MaxTerminationBudget 是四段之和的上限。超预算一律报错，不做静默截断：
	// 悄悄缩短 kill 预算的代价是留下孤儿进程，而孤儿只能靠人收拾。
	MaxTerminationBudget = 10 * time.Second
	// MaxTerminationAttempts 是终止控制器的重试上限（照 SessionTerminationController）。
	MaxTerminationAttempts = 2
)

// ErrLadderExceedsBudget 表示四段之和超过 MaxTerminationBudget。
var ErrLadderExceedsBudget = errors.New("dramagon: termination ladder exceeds budget")

// TerminationLadder 是优雅阶梯：stdin-end → SIGTERM → SIGKILL → drain。
type TerminationLadder struct {
	StdinEnd time.Duration `json:"stdinEnd"`
	Sigterm  time.Duration `json:"sigterm"`
	Sigkill  time.Duration `json:"sigkill"`
	Drain    time.Duration `json:"drain"`
}

// DefaultLadder 返回票面给定的四段常量。
func DefaultLadder() TerminationLadder {
	return TerminationLadder{
		StdinEnd: StdinEndGrace,
		Sigterm:  SigtermGrace,
		Sigkill:  SigkillGrace,
		Drain:    DrainGrace,
	}
}

// Total 是四段之和。
func (l TerminationLadder) Total() time.Duration {
	return l.StdinEnd + l.Sigterm + l.Sigkill + l.Drain
}

// Validate 校验阶梯：不允许负数，且四段之和不得超过 MaxTerminationBudget。
func (l TerminationLadder) Validate() error {
	if l.StdinEnd < 0 || l.Sigterm < 0 || l.Sigkill < 0 || l.Drain < 0 {
		return errors.New("dramagon: termination ladder has a negative stage")
	}
	if l.Total() > MaxTerminationBudget {
		return fmt.Errorf("%w: total %s > budget %s", ErrLadderExceedsBudget, l.Total(), MaxTerminationBudget)
	}
	return nil
}

// PhysicalExitTracker 分别追踪三个互不等价的信号：
//
//	killSent   我们发出了终止请求 —— 不代表进程死了
//	stdoutEOF  stdout 管道读到 EOF —— 可能只是进程自己关了 stdout
//	exited     cmd.Wait() 返回（已 reap）—— 这才算物理退出
type PhysicalExitTracker struct {
	mu        sync.Mutex
	killSent  bool
	stdoutEOF bool
	exited    bool
	exitCode  int
	exitErr   error
}

// MarkKillSent 记录「已发出终止请求」。
func (t *PhysicalExitTracker) MarkKillSent() {
	t.mu.Lock()
	t.killSent = true
	t.mu.Unlock()
}

// MarkStdoutEOF 记录 stdout 管道已 EOF。
func (t *PhysicalExitTracker) MarkStdoutEOF() {
	t.mu.Lock()
	t.stdoutEOF = true
	t.mu.Unlock()
}

// MarkExited 记录物理退出（只有 cmd.Wait 返回后才能调用）。
func (t *PhysicalExitTracker) MarkExited(code int, err error) {
	t.mu.Lock()
	t.exited = true
	t.exitCode = code
	t.exitErr = err
	t.mu.Unlock()
}

// KillSent 报告是否发出过终止请求。
func (t *PhysicalExitTracker) KillSent() bool { return t.flag(func() bool { return t.killSent }) }

// StdoutEOF 报告 stdout 管道是否已 EOF。
func (t *PhysicalExitTracker) StdoutEOF() bool { return t.flag(func() bool { return t.stdoutEOF }) }

// Exited 报告物理退出是否已确认（只有 Wait 返回才算）。
func (t *PhysicalExitTracker) Exited() bool { return t.flag(func() bool { return t.exited }) }

// ExitCode 返回物理退出码与 Wait 的错误。
func (t *PhysicalExitTracker) ExitCode() (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.exitCode, t.exitErr
}

// Silent 报告进程是否已经「静默」：只有物理退出已确认（Wait 返回），或平台判据
// （Linux /proc、macOS ps、Windows 句柄信号态）显示它已不存在 / 已是 zombie，
// 才算。发出过 kill、stdout EOF 都不算。
func (t *PhysicalExitTracker) Silent(pid int) bool {
	if t.Exited() {
		return true
	}
	silent, err := platformSilent(pid)
	return err == nil && silent
}

func (t *PhysicalExitTracker) flag(read func() bool) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return read()
}

// TerminationState 是终止控制器的状态。
type TerminationState int

const (
	TerminationIdle TerminationState = iota
	TerminationRunning
	TerminationTerminated
	TerminationGaveUp
)

type controllerStats struct {
	state     TerminationState
	sequences int
	attempts  int
}

// TerminationController 保证终止只执行一次：同步抢占 + in-flight 单例 +
// 最多 MaxTerminationAttempts 次重试 + gaveUp 态。
type TerminationController struct {
	mu        sync.Mutex
	started   bool
	done      chan struct{}
	state     TerminationState
	sequences int
	attempts  int
	result    error
	step      func(attempt int) error
}

// NewTerminationController 用 step（执行一次完整阶梯）构造控制器。
func NewTerminationController(step func(attempt int) error) *TerminationController {
	return &TerminationController{state: TerminationIdle, step: step}
}

// Terminate 抢占式执行：第一个调用者同步拿到所有权并执行阶梯，其余调用者等
// in-flight 结果，绝不发出第二次 kill。gaveUp 之后重复调用只返回同一个错误。
func (c *TerminationController) Terminate() error {
	c.mu.Lock()
	if c.started {
		done := c.done
		c.mu.Unlock()
		<-done
		c.mu.Lock()
		result := c.result
		c.mu.Unlock()
		return result
	}
	c.started = true
	c.state = TerminationRunning
	c.sequences = 1
	c.done = make(chan struct{})
	c.mu.Unlock()

	err := c.run()

	c.mu.Lock()
	c.result = err
	if err != nil {
		c.state = TerminationGaveUp
	} else {
		c.state = TerminationTerminated
	}
	close(c.done)
	c.mu.Unlock()
	return err
}

func (c *TerminationController) run() error {
	if c.step == nil {
		return errors.New("dramagon: termination controller has no step")
	}
	var lastErr error
	for attempt := 1; attempt <= MaxTerminationAttempts; attempt++ {
		c.mu.Lock()
		c.attempts = attempt
		c.mu.Unlock()
		if err := c.step(attempt); err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	return fmt.Errorf("dramagon: termination gave up after %d attempts: %w", MaxTerminationAttempts, lastErr)
}

// Stats 返回控制器的状态、抢占次数与已用重试次数。
func (c *TerminationController) Stats() controllerStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return controllerStats{state: c.state, sequences: c.sequences, attempts: c.attempts}
}

// OwnerWatch 监视 owner 进程，owner 消失时回调一次。
type OwnerWatch struct {
	stopOnce sync.Once
	stopCh   chan struct{}
	done     chan struct{}
}

// WatchOwner 轮询 / 等待 owner 进程；owner 死亡时调用 onOwnerDead 后退出。
func WatchOwner(ownerPID int, interval time.Duration, onOwnerDead func()) *OwnerWatch {
	if interval <= 0 {
		interval = 100 * time.Millisecond
	}
	watch := &OwnerWatch{stopCh: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(watch.done)
		for {
			select {
			case <-watch.stopCh:
				return
			default:
			}
			exited, err := platformOwnerExited(ownerPID, interval)
			if err != nil || !exited {
				continue
			}
			if onOwnerDead != nil {
				onOwnerDead()
			}
			return
		}
	}()
	return watch
}

// Stop 停止监视并等待 goroutine 退出，可重复调用。
func (w *OwnerWatch) Stop() {
	if w == nil {
		return
	}
	w.stopOnce.Do(func() { close(w.stopCh) })
	<-w.done
}
