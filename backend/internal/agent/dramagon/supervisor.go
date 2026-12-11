package dramagon

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// 优雅阶梯、终止控制器与物理退出追踪在 termination.go；本文件只负责拉起、
// 有界收集输出、按阶梯终止并确认物理退出。

const (
	// SpawnErrorMarker 是 spawn 失败写进 stderr 的结构化标记前缀。
	SpawnErrorMarker = "dramagon-spawn-error"

	defaultHeadBytes = 64 << 10
	defaultTailBytes = 64 << 10
	exitPollInterval = 20 * time.Millisecond
)

// ErrNotStarted 表示还没 Start 就调用了终止 / 等待。
var ErrNotStarted = errors.New("dramagon: supervisor not started")

// SpawnErrorCode 是 spawn 失败的分类码，写进 stderr 标记行供调用方解析。
type SpawnErrorCode string

const (
	SpawnErrorInvalidConfig SpawnErrorCode = "invalid-config"
	SpawnErrorStartFailed   SpawnErrorCode = "start-failed"
	SpawnErrorNotFound      SpawnErrorCode = "executable-not-found"
	SpawnErrorPermission    SpawnErrorCode = "permission-denied"
	SpawnErrorIdentity      SpawnErrorCode = "identity-capture-failed"
)

// SpawnError 是 spawn 阶段的结构化失败。Error() 输出单行标记，形态照
// POSIX_PROVIDER_SUPERVISOR_SCRIPT 的结构化 stderr 标记。
type SpawnError struct {
	Code    SpawnErrorCode `json:"code"`
	Message string         `json:"message"`
	Err     error          `json:"-"`
}

func (e *SpawnError) Error() string { return FormatSpawnError(e.Code, e.Message) }

func (e *SpawnError) Unwrap() error { return e.Err }

// FormatSpawnError 生成单行标记：dramagon-spawn-error: <code>: <message>。
func FormatSpawnError(code SpawnErrorCode, message string) string {
	return SpawnErrorMarker + ": " + string(code) + ": " + sanitizeLine(message)
}

// ParseSpawnError 解析标记行，返回分类码与消息。
func ParseSpawnError(line string) (SpawnErrorCode, string, bool) {
	prefix := SpawnErrorMarker + ": "
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, prefix) {
		return "", "", false
	}
	rest := trimmed[len(prefix):]
	idx := strings.Index(rest, ": ")
	if idx < 0 {
		return "", "", false
	}
	return SpawnErrorCode(rest[:idx]), rest[idx+2:], true
}

// WriteSpawnError 把标记行写进 w（通常是 supervisor 自己的 stderr）。
func WriteSpawnError(w io.Writer, code SpawnErrorCode, err error) {
	if w == nil {
		return
	}
	message := ""
	if err != nil {
		message = err.Error()
	}
	_, _ = io.WriteString(w, FormatSpawnError(code, message)+"\n")
}

// ClassifyStartError 把 os/exec 的启动错误映射成分类码。
func ClassifyStartError(err error) SpawnErrorCode {
	switch {
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, os.ErrNotExist):
		return SpawnErrorNotFound
	case errors.Is(err, os.ErrPermission):
		return SpawnErrorPermission
	default:
		return SpawnErrorStartFailed
	}
}

func sanitizeLine(message string) string {
	flat := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(message)
	return strings.TrimSpace(flat)
}

func newSpawnError(code SpawnErrorCode, err error) *SpawnError {
	message := ""
	if err != nil {
		message = err.Error()
	}
	return &SpawnError{Code: code, Message: message, Err: err}
}

// Config 是 Supervisor 的启动配置。
type Config struct {
	Command           string
	Args              []string
	Env               []string
	Dir               string
	Stdout            io.Writer
	Stderr            io.Writer
	HeadBytes         int
	TailBytes         int
	Ladder            TerminationLadder
	OwnerPID          int
	OwnerPollInterval time.Duration
}

// SupervisorOutput 是 stdout / stderr 的有界快照。
type SupervisorOutput struct {
	Stdout OutputSnapshot `json:"stdout"`
	Stderr OutputSnapshot `json:"stderr"`
}

// TerminationStats 是终止控制器的观测值，供调用方和测试断言。
type TerminationStats struct {
	State      TerminationState `json:"state"`
	Sequences  int              `json:"sequences"`
	Attempts   int              `json:"attempts"`
	ForceKills int              `json:"forceKills"`
}

// Supervisor 拉起并托管一个真实子进程：捕获身份、有界收集输出、按优雅阶梯终止。
type Supervisor struct {
	cfg      Config
	stdout   *OutputSink
	stderr   *OutputSink
	tracker  *PhysicalExitTracker
	ctrl     *TerminationController
	identity ProcessIdentity

	cmd     *exec.Cmd
	stdin   io.WriteCloser
	outPipe io.ReadCloser
	errPipe io.ReadCloser
	owner   *OwnerWatch

	copiesDone chan struct{}
	waitDone   chan struct{}
	waitOnce   sync.Once
	exitCode   int
	waitErr    error

	mu         sync.Mutex
	started    bool
	forceKills int
}

// NewSupervisor 校验配置并构造监督者。零值 Ladder 落到 DefaultLadder()。
func NewSupervisor(cfg Config) (*Supervisor, error) {
	if strings.TrimSpace(cfg.Command) == "" {
		return nil, newSpawnError(SpawnErrorInvalidConfig, errors.New("command is empty"))
	}
	if cfg.Ladder == (TerminationLadder{}) {
		cfg.Ladder = DefaultLadder()
	}
	if err := cfg.Ladder.Validate(); err != nil {
		return nil, err
	}
	if cfg.HeadBytes <= 0 {
		cfg.HeadBytes = defaultHeadBytes
	}
	if cfg.TailBytes <= 0 {
		cfg.TailBytes = defaultTailBytes
	}
	supervisor := &Supervisor{
		cfg:        cfg,
		stdout:     NewOutputSink(cfg.HeadBytes, cfg.TailBytes),
		stderr:     NewOutputSink(cfg.HeadBytes, cfg.TailBytes),
		tracker:    &PhysicalExitTracker{},
		copiesDone: make(chan struct{}),
		waitDone:   make(chan struct{}),
	}
	supervisor.ctrl = NewTerminationController(supervisor.terminateOnce)
	return supervisor, nil
}

// Start 拉起子进程并捕获身份。失败时返回 *SpawnError，并把标记行写进 cfg.Stderr。
func (s *Supervisor) Start() error {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return errors.New("dramagon: supervisor already started")
	}
	s.started = true
	s.mu.Unlock()

	cmd := exec.Command(s.cfg.Command, s.cfg.Args...)
	cmd.Dir = s.cfg.Dir
	if len(s.cfg.Env) > 0 {
		cmd.Env = append(os.Environ(), s.cfg.Env...)
	}
	platformConfigureCmd(cmd)

	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		return s.failSpawn(SpawnErrorStartFailed, err)
	}
	errPipe, err := cmd.StderrPipe()
	if err != nil {
		_ = outPipe.Close()
		return s.failSpawn(SpawnErrorStartFailed, err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = outPipe.Close()
		_ = errPipe.Close()
		return s.failSpawn(SpawnErrorStartFailed, err)
	}
	if err := cmd.Start(); err != nil {
		_ = outPipe.Close()
		_ = errPipe.Close()
		_ = stdin.Close()
		return s.failSpawn(ClassifyStartError(err), err)
	}
	s.cmd, s.stdin, s.outPipe, s.errPipe = cmd, stdin, outPipe, errPipe

	identity, err := CaptureIdentity(cmd.Process.Pid)
	if err != nil {
		// 身份拿不到就无法安全终止。进程是我们刚起的、句柄还在手里（PID 不可
		// 能被复用），所以这里直接强杀整树，不留孤儿；再用有界等待 reap，
		// Start 绝不能无限期卡在 Wait 上。
		_ = platformKillTree(cmd.Process.Pid, cmd.Process.Pid)
		_ = cmd.Process.Kill()
		reaped := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(reaped)
		}()
		select {
		case <-reaped:
		case <-time.After(SigkillGrace + DrainGrace):
		}
		return s.failSpawn(SpawnErrorIdentity, err)
	}
	s.identity = identity
	s.startCopies()
	if s.cfg.OwnerPID > 0 {
		s.owner = WatchOwner(s.cfg.OwnerPID, s.cfg.OwnerPollInterval, func() { _ = s.Terminate() })
	}
	return nil
}

// Terminate 走优雅阶梯；并发调用只执行一次。
func (s *Supervisor) Terminate() error { return s.ctrl.Terminate() }

// Identity 返回 Start 时捕获的四元组身份。
func (s *Supervisor) Identity() ProcessIdentity { return s.identity }

// Tracker 返回物理退出追踪器。
func (s *Supervisor) Tracker() *PhysicalExitTracker { return s.tracker }

// Snapshot 返回 stdout / stderr 的有界快照。
func (s *Supervisor) Snapshot() SupervisorOutput {
	return SupervisorOutput{Stdout: s.stdout.Snapshot(), Stderr: s.stderr.Snapshot()}
}

// Stats 返回终止控制器的观测值。
func (s *Supervisor) Stats() TerminationStats {
	stats := s.ctrl.Stats()
	s.mu.Lock()
	forceKills := s.forceKills
	s.mu.Unlock()
	return TerminationStats{
		State:      stats.state,
		Sequences:  stats.sequences,
		Attempts:   stats.attempts,
		ForceKills: forceKills,
	}
}

// Wait 等物理退出：先给输出管道留 drain 预算，再 cmd.Wait() reap。只有它返回
// 之后 tracker.Exited() 才为 true。
func (s *Supervisor) Wait() (int, error) {
	s.waitOnce.Do(func() {
		if s.cmd == nil {
			s.exitCode, s.waitErr = -1, ErrNotStarted
			close(s.waitDone)
			return
		}
		select {
		case <-s.copiesDone:
		case <-time.After(s.cfg.Ladder.Drain):
			// 管道被孙进程占着：不再等读，交给 cmd.Wait 关闭管道（可能丢尾部
			// 输出，但 drain 预算已经用完）。
			_ = s.outPipe.Close()
			_ = s.errPipe.Close()
			<-s.copiesDone
		}
		err := s.cmd.Wait()
		code := -1
		if s.cmd.ProcessState != nil {
			code = s.cmd.ProcessState.ExitCode()
		}
		s.exitCode, s.waitErr = code, err
		s.tracker.MarkExited(code, err)
		if s.owner != nil {
			s.owner.Stop()
		}
		close(s.waitDone)
	})
	<-s.waitDone
	return s.exitCode, s.waitErr
}

func (s *Supervisor) failSpawn(code SpawnErrorCode, err error) error {
	WriteSpawnError(s.cfg.Stderr, code, err)
	return newSpawnError(code, err)
}

func (s *Supervisor) startCopies() {
	var wg sync.WaitGroup
	wg.Add(2)
	go s.copyPipe(&wg, s.outPipe, s.stdout, s.cfg.Stdout, true)
	go s.copyPipe(&wg, s.errPipe, s.stderr, s.cfg.Stderr, false)
	go func() {
		wg.Wait()
		close(s.copiesDone)
	}()
}

func (s *Supervisor) copyPipe(wg *sync.WaitGroup, src io.Reader, sink *OutputSink, passthrough io.Writer, isStdout bool) {
	defer wg.Done()
	if passthrough == nil {
		passthrough = io.Discard
	}
	_, _ = io.Copy(io.MultiWriter(sink, passthrough), src)
	if isStdout {
		s.tracker.MarkStdoutEOF()
	}
}

// terminateOnce 跑一次完整阶梯。每一档都重新确认进程是否已经退出，退出即成功。
func (s *Supervisor) terminateOnce(attempt int) error {
	if s.cmd == nil {
		return ErrNotStarted
	}
	if !s.alive() {
		return nil
	}
	ladder := s.cfg.Ladder
	// 1) stdin-end：关掉 stdin，给进程自己收尾的机会。
	s.closeStdin()
	if s.waitForExit(ladder.StdinEnd) {
		return nil
	}
	// 2) SIGTERM：优雅信号发给整棵树。
	gracefulErr := s.graceful()
	if s.waitForExit(ladder.Sigterm) {
		return nil
	}
	// 3) SIGKILL：强杀整树，KillTree 内部再确认一次身份。
	forceErr := s.force()
	if s.waitForExit(ladder.Sigkill) {
		return nil
	}
	// 4) drain：最后一段预算留给退出确认。
	if s.waitForExit(ladder.Drain) {
		return nil
	}
	cause := forceErr
	if cause == nil {
		cause = gracefulErr
	}
	if cause == nil {
		cause = fmt.Errorf("pid %d still alive after the ladder", s.identity.PID)
	}
	return fmt.Errorf("dramagon: termination attempt %d failed: %w", attempt, cause)
}

func (s *Supervisor) alive() bool {
	alive, err := VerifyIdentity(s.identity)
	return err == nil && alive
}

func (s *Supervisor) waitForExit(budget time.Duration) bool {
	deadline := time.Now().Add(budget)
	for {
		if !s.alive() {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(exitPollInterval)
	}
}

func (s *Supervisor) closeStdin() {
	if s.stdin == nil {
		return
	}
	_ = s.stdin.Close()
}

func (s *Supervisor) graceful() error {
	if err := verifyBeforeKill(s.identity); err != nil {
		return err
	}
	s.tracker.MarkKillSent()
	return platformSignalTree(s.identity.PID, s.identity.PGID, false)
}

func (s *Supervisor) force() error {
	s.tracker.MarkKillSent()
	s.mu.Lock()
	s.forceKills++
	s.mu.Unlock()
	return KillTree(s.identity)
}
