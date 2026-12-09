package dramagon

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// 本文件用真实子进程验证，不 mock：测试二进制自己在 DRAMAGON_HELPER_ROLE 下
// 充当被托管进程（父 / 孙 / 叶 / 立刻退出 / owner）。所有用例都必须收干净
// 子进程，最后一个用例再整体查一遍有没有残留。
//
// 反例说明（改动实现时用来确认用例真的会失败）：
//   - 去掉 verifyBeforeKill（杀前确认身份）：TestSupervisorKillTreeRefusesMismatchedIdentity
//     会真的杀掉目标进程，用例失败。
//   - 去掉 Snapshot().Truncated 标记或把丢弃的中间段当成完整输出：
//     TestSupervisorOutputSinkMarksTruncation 失败。
//   - 把 killSent / stdoutEOF 当成物理退出：TestSupervisorPhysicalExitIsNotKillOrEOF 失败。
//   - 去掉 TerminationController 的 in-flight 单例：
//     TestSupervisorTerminationControllerRunsStepOnce 失败。

const (
	helperRoleEnv = "DRAMAGON_HELPER_ROLE"
	roleParent    = "parent" // 自己再拉起一个孙进程，然后阻塞
	roleLeaf      = "leaf"   // 只阻塞
	roleExit      = "exit"   // 打印一行后立刻退出
	roleOwner     = "owner"  // 充当 owner，被杀后 watchdog 应终止被托管进程

	// tamperedStartDelta 让 StartTime 偏离到任何平台的粒度之外（Linux tick /
	// macOS 秒 / Windows 毫秒都远大于 Resolution）。
	tamperedStartDelta = 1_000_000
)

func TestMain(m *testing.M) {
	if role := os.Getenv(helperRoleEnv); role != "" {
		os.Exit(runHelper(role))
	}
	os.Exit(m.Run())
}

func runHelper(role string) int {
	switch role {
	case roleParent:
		grand := exec.Command(os.Args[0])
		grand.Env = append(os.Environ(), helperRoleEnv+"="+roleLeaf)
		grand.Stdout = os.Stdout
		grand.Stderr = os.Stderr
		if err := grand.Start(); err != nil {
			fmt.Printf("helper-error:%v\n", err)
			return 3
		}
		fmt.Printf("self-pid:%d\ngrandchild-pid:%d\n", os.Getpid(), grand.Process.Pid)
		blockForever()
	case roleLeaf, roleOwner:
		fmt.Printf("self-pid:%d\n", os.Getpid())
		blockForever()
	case roleExit:
		fmt.Println("helper-exit")
		return 0
	}
	return 0
}

func blockForever() {
	for {
		time.Sleep(30 * time.Second)
	}
}

var (
	spawnedMu sync.Mutex
	spawned   []int
)

func trackPID(pid int) {
	spawnedMu.Lock()
	spawned = append(spawned, pid)
	spawnedMu.Unlock()
}

func spawnedPIDs() []int {
	spawnedMu.Lock()
	defer spawnedMu.Unlock()
	return append([]int(nil), spawned...)
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *syncBuffer) waitFor(t *testing.T, needle string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if body := b.String(); strings.Contains(body, needle) {
			return body
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q in child output: %q", needle, b.String())
	return ""
}

func parsePID(t *testing.T, body, key string) int {
	t.Helper()
	marker := key + ":"
	idx := strings.Index(body, marker)
	if idx < 0 {
		t.Fatalf("missing %s in %q", key, body)
	}
	rest := body[idx+len(marker):]
	end := strings.IndexAny(rest, "\r\n")
	if end < 0 {
		end = len(rest)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(rest[:end]))
	if err != nil {
		t.Fatalf("bad pid for %s: %v", key, err)
	}
	return pid
}

func fastLadder() TerminationLadder {
	return TerminationLadder{
		StdinEnd: 100 * time.Millisecond,
		Sigterm:  200 * time.Millisecond,
		Sigkill:  500 * time.Millisecond,
		Drain:    200 * time.Millisecond,
	}
}

func startHelper(t *testing.T, role string, tune func(*Config)) (*Supervisor, *syncBuffer) {
	t.Helper()
	out := &syncBuffer{}
	cfg := Config{
		Command: os.Args[0],
		Env:     []string{helperRoleEnv + "=" + role},
		Stdout:  out,
		Ladder:  fastLadder(),
	}
	if tune != nil {
		tune(&cfg)
	}
	supervisor, err := NewSupervisor(cfg)
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	if err := supervisor.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	trackPID(supervisor.Identity().PID)
	t.Cleanup(func() {
		_ = supervisor.Terminate()
		if supervisor.cmd != nil && supervisor.alive() {
			// 兜底：Terminate 放弃时不能让清理把整个测试套件挂住。
			_ = supervisor.cmd.Process.Kill()
		}
		_, _ = supervisor.Wait()
	})
	return supervisor, out
}

func waitDead(t *testing.T, identity ProcessIdentity, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if alive, err := VerifyIdentity(identity); err == nil && !alive {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("pid %d is still alive after %s", identity.PID, timeout)
}

// TestSupervisorTerminateKillsWholeTree：kill 一个 run 后不能留下孙进程。
func TestSupervisorTerminateKillsWholeTree(t *testing.T) {
	supervisor, out := startHelper(t, roleParent, nil)
	body := out.waitFor(t, "grandchild-pid:", 15*time.Second)
	childPID := parsePID(t, body, "self-pid")
	grandPID := parsePID(t, body, "grandchild-pid")
	trackPID(grandPID)

	if childPID != supervisor.Identity().PID {
		t.Fatalf("child pid mismatch: helper=%d supervisor=%d", childPID, supervisor.Identity().PID)
	}
	grandID, err := CaptureIdentity(grandPID)
	if err != nil {
		t.Fatalf("capture grandchild identity: %v", err)
	}
	if alive, _ := VerifyIdentity(grandID); !alive {
		t.Fatal("grandchild must be alive before Terminate")
	}

	if err := supervisor.Terminate(); err != nil {
		t.Fatalf("Terminate: %v", err)
	}
	_, _ = supervisor.Wait()

	waitDead(t, supervisor.Identity(), 5*time.Second)
	waitDead(t, grandID, 5*time.Second)
	if !supervisor.Tracker().Exited() {
		t.Fatal("physical exit must be confirmed by Wait")
	}
}

// TestSupervisorKillTreeRefusesMismatchedIdentity：PID 复用不能误杀。
func TestSupervisorKillTreeRefusesMismatchedIdentity(t *testing.T) {
	selfID, err := CaptureIdentity(os.Getpid())
	if err != nil {
		t.Fatalf("capture self identity: %v", err)
	}
	tampered := selfID
	tampered.StartTime = selfID.StartTime - tamperedStartDelta
	if err := KillTree(tampered); !errors.Is(err, ErrRefusedToKill) {
		t.Fatalf("want ErrRefusedToKill for a reused pid, got %v", err)
	}
	if alive, _ := VerifyIdentity(selfID); !alive {
		t.Fatal("self must survive a refused kill")
	}

	supervisor, _ := startHelper(t, roleLeaf, nil)
	childID := supervisor.Identity()
	tamperedChild := childID
	tamperedChild.StartTime = childID.StartTime - tamperedStartDelta
	if err := KillTree(tamperedChild); !errors.Is(err, ErrRefusedToKill) {
		t.Fatalf("want ErrRefusedToKill for a reused pid, got %v", err)
	}
	if alive, _ := VerifyIdentity(childID); !alive {
		t.Fatal("child was killed through a mismatched identity (pid reuse mis-kill)")
	}

	// BootID 为空说明身份无法证明来自本次开机，同样必须拒绝。
	stale := childID
	stale.BootID = ""
	if err := KillTree(stale); !errors.Is(err, ErrRefusedToKill) {
		t.Fatalf("want ErrRefusedToKill for an identity without boot id, got %v", err)
	}
	if alive, _ := VerifyIdentity(childID); !alive {
		t.Fatal("child was killed through a stale identity")
	}
}

// TestSupervisorReadFailureIsNotDeath：读失败 ≠ 死。
func TestSupervisorReadFailureIsNotDeath(t *testing.T) {
	selfID, err := CaptureIdentity(os.Getpid())
	if err != nil {
		t.Fatalf("capture self identity: %v", err)
	}
	if alive, verifyErr := VerifyIdentity(selfID); verifyErr != nil || !alive {
		t.Fatalf("current process must verify as alive: alive=%v err=%v", alive, verifyErr)
	}

	// ESRCH / 复用路径：已退出并 reap 的子进程，旧身份必须判死。
	exited, _ := startHelper(t, roleExit, nil)
	exitedID := exited.Identity()
	if _, waitErr := exited.Wait(); waitErr != nil {
		t.Fatalf("helper should exit cleanly: %v", waitErr)
	}
	if alive, verifyErr := VerifyIdentity(exitedID); verifyErr != nil || alive {
		t.Fatalf("reaped process must verify as dead: alive=%v err=%v", alive, verifyErr)
	}
	// PID 可能已被别人复用：此时 CaptureIdentity 成功但拿到的是别人的身份，
	// 旧身份依然必须判死 —— 这正是「PID 不是身份」。
	captured, captureErr := CaptureIdentity(exitedID.PID)
	switch {
	case captureErr == nil:
		if captured.StartTime == exitedID.StartTime && captured.BootID == exitedID.BootID {
			t.Fatalf("a reaped pid must not come back with the same identity: %+v", captured)
		}
		t.Logf("pid %d was reused by another process; old identity still verifies as dead", exitedID.PID)
	case errors.Is(captureErr, ErrProcessNotFound):
		t.Logf("pid %d is gone (ESRCH path)", exitedID.PID)
	default:
		t.Fatalf("capture of a reaped pid must fail with ErrProcessNotFound, got %v", captureErr)
	}

	// EACCES 路径：存在但无权读的进程必须当活，且拒绝 kill。
	pid, ok := findUnreadablePID()
	if !ok {
		t.Log("no unreadable process on this host: EACCES path not covered here")
		return
	}
	t.Logf("using unreadable pid %d for the read-failure case", pid)
	fabricated := ProcessIdentity{PID: pid, StartTime: 1, Resolution: 1, PGID: 0, BootID: "fabricated"}
	if alive, verifyErr := VerifyIdentity(fabricated); verifyErr != nil || !alive {
		t.Fatalf("read failure must be treated as alive: alive=%v err=%v", alive, verifyErr)
	}
	if err := KillTree(fabricated); !errors.Is(err, ErrRefusedToKill) {
		t.Fatalf("unreadable identity must be refused, got %v", err)
	}
}

// findUnreadablePID 找一个「存在但读不到身份」的进程。构造不出时返回 false。
func findUnreadablePID() (int, bool) {
	for _, pid := range []int{4, 1} {
		probe, err := platformProbe(pid)
		if err == nil && probe.exists && probe.unreadable {
			return pid, true
		}
	}
	return 0, false
}

// TestSupervisorOutputSinkMarksTruncation：截断必须显式标记。
func TestSupervisorOutputSinkMarksTruncation(t *testing.T) {
	const headBytes, tailBytes = 16, 8
	sink := NewOutputSink(headBytes, tailBytes)

	small := "hello\n"
	if _, err := sink.Write([]byte(small)); err != nil {
		t.Fatalf("write small: %v", err)
	}
	snap := sink.Snapshot()
	if snap.Truncated {
		t.Fatal("a small write must not be truncated")
	}
	if snap.Head != small || snap.Tail != "" {
		t.Fatalf("small write must stay whole: head=%q tail=%q", snap.Head, snap.Tail)
	}
	if snap.TotalBytes != int64(len(small)) || snap.Lines != 1 {
		t.Fatalf("want total=%d lines=1, got total=%d lines=%d", len(small), snap.TotalBytes, snap.Lines)
	}

	big := bytes.Repeat([]byte("0123456789abcdef"), 8)
	if _, err := sink.Write(big); err != nil {
		t.Fatalf("write big: %v", err)
	}
	snap = sink.Snapshot()
	if !snap.Truncated {
		t.Fatal("overflowing head+tail must set Truncated")
	}
	if len(snap.Head) != headBytes || len(snap.Tail) != tailBytes {
		t.Fatalf("want head=%d tail=%d bytes, got head=%d tail=%d", headBytes, tailBytes, len(snap.Head), len(snap.Tail))
	}
	stream := small + string(big)
	if !strings.HasPrefix(stream, snap.Head) {
		t.Fatalf("head must be the stream prefix, got %q", snap.Head)
	}
	if !strings.HasSuffix(stream, snap.Tail) {
		t.Fatalf("tail must be the stream suffix, got %q", snap.Tail)
	}
	if snap.TotalBytes != int64(len(stream)) {
		t.Fatalf("TotalBytes must count dropped bytes: want %d got %d", len(stream), snap.TotalBytes)
	}
	body, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	if !strings.Contains(string(body), `"truncated":true`) {
		t.Fatalf("serialized snapshot must expose truncated: %s", body)
	}
}

// TestSupervisorLadderConstantsAndBudget：阶梯四常量与总预算校验。
func TestSupervisorLadderConstantsAndBudget(t *testing.T) {
	if StdinEndGrace != 1*time.Second {
		t.Fatalf("stdin-end grace must be 1s, got %s", StdinEndGrace)
	}
	if SigtermGrace != 3*time.Second {
		t.Fatalf("sigterm grace must be 3s, got %s", SigtermGrace)
	}
	if SigkillGrace != 1500*time.Millisecond {
		t.Fatalf("sigkill grace must be 1.5s, got %s", SigkillGrace)
	}
	if DrainGrace != 1*time.Second {
		t.Fatalf("drain grace must be 1s, got %s", DrainGrace)
	}

	ladder := DefaultLadder()
	if ladder.Total() != 6500*time.Millisecond {
		t.Fatalf("default ladder total must be 6.5s, got %s", ladder.Total())
	}
	if err := ladder.Validate(); err != nil {
		t.Fatalf("default ladder must validate: %v", err)
	}

	over := ladder
	over.Sigterm = MaxTerminationBudget
	if err := over.Validate(); !errors.Is(err, ErrLadderExceedsBudget) {
		t.Fatalf("over-budget ladder must fail with ErrLadderExceedsBudget, got %v", err)
	}
	negative := ladder
	negative.Drain = -time.Millisecond
	if err := negative.Validate(); err == nil {
		t.Fatal("negative stage must fail validation")
	}
	if _, err := NewSupervisor(Config{Command: os.Args[0], Ladder: over}); !errors.Is(err, ErrLadderExceedsBudget) {
		t.Fatalf("NewSupervisor must reject an over-budget ladder, got %v", err)
	}
	supervisor, err := NewSupervisor(Config{Command: os.Args[0]})
	if err != nil {
		t.Fatalf("NewSupervisor with a zero ladder: %v", err)
	}
	if supervisor.cfg.Ladder != DefaultLadder() {
		t.Fatalf("zero ladder must fall back to the defaults, got %+v", supervisor.cfg.Ladder)
	}
}

// TestSupervisorConcurrentTerminateRunsOnce：并发 Terminate 只执行一次。
func TestSupervisorConcurrentTerminateRunsOnce(t *testing.T) {
	supervisor, _ := startHelper(t, roleLeaf, nil)
	const callers = 8
	errs := make([]error, callers)
	gate := make(chan struct{})
	var wg sync.WaitGroup
	for index := 0; index < callers; index++ {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			<-gate
			errs[slot] = supervisor.Terminate()
		}(index)
	}
	close(gate)
	wg.Wait()

	for index, err := range errs {
		if err != nil {
			t.Fatalf("caller %d: %v", index, err)
		}
	}
	stats := supervisor.Stats()
	if stats.Sequences != 1 {
		t.Fatalf("want exactly one termination sequence, got %d", stats.Sequences)
	}
	if stats.State != TerminationTerminated {
		t.Fatalf("want state terminated, got %d", stats.State)
	}
	if stats.ForceKills > MaxTerminationAttempts {
		t.Fatalf("force kills %d exceed the attempt budget %d", stats.ForceKills, MaxTerminationAttempts)
	}
	waitDead(t, supervisor.Identity(), 5*time.Second)
}

// TestSupervisorTerminationControllerRunsStepOnce：控制器层面的确定性断言。
func TestSupervisorTerminationControllerRunsStepOnce(t *testing.T) {
	var calls int32
	controller := NewTerminationController(func(int) error {
		atomic.AddInt32(&calls, 1)
		time.Sleep(50 * time.Millisecond) // 让并发调用真的重叠
		return nil
	})
	const callers = 8
	gate := make(chan struct{})
	var wg sync.WaitGroup
	for index := 0; index < callers; index++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			_ = controller.Terminate()
		}()
	}
	close(gate)
	wg.Wait()

	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("step must run exactly once, ran %d times", got)
	}
	stats := controller.Stats()
	if stats.sequences != 1 || stats.state != TerminationTerminated {
		t.Fatalf("want one sequence in state terminated, got %+v", stats)
	}
}

// TestSupervisorTerminationControllerGivesUpAfterTwoAttempts：最多两次 + gaveUp。
func TestSupervisorTerminationControllerGivesUpAfterTwoAttempts(t *testing.T) {
	var calls int32
	controller := NewTerminationController(func(int) error {
		atomic.AddInt32(&calls, 1)
		return errors.New("boom")
	})
	if err := controller.Terminate(); err == nil {
		t.Fatal("a failing step must surface an error")
	}
	if got := atomic.LoadInt32(&calls); got != MaxTerminationAttempts {
		t.Fatalf("want %d attempts, got %d", MaxTerminationAttempts, got)
	}
	if state := controller.Stats().state; state != TerminationGaveUp {
		t.Fatalf("want gaveUp state, got %d", state)
	}
	_ = controller.Terminate()
	if got := atomic.LoadInt32(&calls); got != MaxTerminationAttempts {
		t.Fatalf("gaveUp must not retry, ran %d times", got)
	}
}

// TestSupervisorPhysicalExitIsNotKillOrEOF：物理退出 ≠ 发了 kill ≠ stdout EOF。
func TestSupervisorPhysicalExitIsNotKillOrEOF(t *testing.T) {
	tracker := &PhysicalExitTracker{}
	tracker.MarkKillSent()
	tracker.MarkStdoutEOF()
	if tracker.Exited() {
		t.Fatal("kill + stdout EOF must not count as physical exit")
	}
	if tracker.Silent(os.Getpid()) {
		t.Fatal("a live process must not be reported as silent")
	}

	supervisor, _ := startHelper(t, roleExit, nil)
	if supervisor.Tracker().Exited() {
		t.Fatal("exited must stay false before Wait")
	}
	code, err := supervisor.Wait()
	if err != nil {
		t.Fatalf("helper should exit cleanly: %v", err)
	}
	if code != 0 {
		t.Fatalf("want exit code 0, got %d", code)
	}
	after := supervisor.Tracker()
	if !after.Exited() || !after.StdoutEOF() || after.KillSent() {
		t.Fatalf("want exited+stdoutEOF without kill, got exited=%v eof=%v kill=%v",
			after.Exited(), after.StdoutEOF(), after.KillSent())
	}
	if !after.Silent(supervisor.Identity().PID) {
		t.Fatal("a reaped process must be silent")
	}
	if got, _ := after.ExitCode(); got != 0 {
		t.Fatalf("tracker exit code must be 0, got %d", got)
	}
}

// TestSupervisorSpawnErrorMarkerIsParseable：spawn 失败要能被解析分类。
func TestSupervisorSpawnErrorMarkerIsParseable(t *testing.T) {
	errBuf := &syncBuffer{}
	supervisor, err := NewSupervisor(Config{
		Command: "dramagon-no-such-binary-xyz",
		Stderr:  errBuf,
		Ladder:  fastLadder(),
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	startErr := supervisor.Start()
	if startErr == nil {
		t.Fatal("want a spawn failure")
	}
	var spawnErr *SpawnError
	if !errors.As(startErr, &spawnErr) {
		t.Fatalf("want *SpawnError, got %T: %v", startErr, startErr)
	}
	if spawnErr.Code != SpawnErrorNotFound {
		t.Fatalf("want code %s, got %s", SpawnErrorNotFound, spawnErr.Code)
	}
	code, message, ok := ParseSpawnError(errBuf.String())
	if !ok || code != SpawnErrorNotFound || message == "" {
		t.Fatalf("stderr marker must be parseable, got %q", errBuf.String())
	}
	if _, _, ok := ParseSpawnError(startErr.Error()); !ok {
		t.Fatalf("SpawnError.Error() must be a marker line, got %q", startErr.Error())
	}
	if _, err := NewSupervisor(Config{}); err == nil {
		t.Fatal("an empty command must be rejected")
	}
	if _, _, ok := ParseSpawnError("some unrelated stderr line"); ok {
		t.Fatal("unrelated lines must not parse as a spawn marker")
	}
}

// TestSupervisorOwnerDeathTerminatesChild：owner 死后不能留下孤儿。
func TestSupervisorOwnerDeathTerminatesChild(t *testing.T) {
	owner := exec.Command(os.Args[0])
	owner.Env = append(os.Environ(), helperRoleEnv+"="+roleOwner)
	owner.Stdout = io.Discard
	owner.Stderr = io.Discard
	if err := owner.Start(); err != nil {
		t.Fatalf("start owner: %v", err)
	}
	trackPID(owner.Process.Pid)
	t.Cleanup(func() {
		_ = owner.Process.Kill()
		_ = owner.Wait()
	})

	supervisor, _ := startHelper(t, roleLeaf, func(cfg *Config) {
		cfg.OwnerPID = owner.Process.Pid
		cfg.OwnerPollInterval = 50 * time.Millisecond
	})
	childID := supervisor.Identity()

	if err := owner.Process.Kill(); err != nil {
		t.Fatalf("kill owner: %v", err)
	}
	_ = owner.Wait()

	waitDead(t, childID, 15*time.Second)
	if !supervisor.Tracker().KillSent() {
		t.Fatal("the owner watchdog must have issued a termination request")
	}
}

// TestSupervisorNoLeftoverProcesses：所有用例收干净子进程（必须放在文件最后）。
func TestSupervisorNoLeftoverProcesses(t *testing.T) {
	pids := spawnedPIDs()
	if len(pids) == 0 {
		t.Log("no tracked pids: run the whole package to exercise this check")
	}
	for _, pid := range pids {
		probe, err := platformProbe(pid)
		if err != nil {
			t.Logf("pid %d could not be probed: %v", pid, err)
			continue
		}
		if probe.exists && !probe.exited {
			t.Fatalf("leftover process %d is still alive", pid)
		}
	}
}
