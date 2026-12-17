package dramagon

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// 本文件的用例全部通过假 runner 验证参数数组与幂等语义，不真跑 docker。
// 票面 verify 用 `-run TestContainerDriver` 选中，因此用例名必须带这个前缀。

const (
	testName  = "dramagon-s10"
	testState = "docker:" + testName
	testImage = "alpine:3.20"
)

// fakeCall 记录一次命令调用：runner 收到的 ctx、可执行名与参数数组。
type fakeCall struct {
	ctx  context.Context
	name string
	args []string
}

// fakeResult 是假 runner 对一次调用的应答。
type fakeResult struct {
	stdout   string
	stderr   string
	exitCode int
	err      error
}

// fakeRunner 是可注入的命令执行器：记录调用，按 respond 应答。
type fakeRunner struct {
	calls   []fakeCall
	respond func(call fakeCall) fakeResult
}

func (f *fakeRunner) run(ctx context.Context, name string, args ...string) (string, string, int, error) {
	call := fakeCall{ctx: ctx, name: name, args: append([]string(nil), args...)}
	f.calls = append(f.calls, call)
	if f.respond == nil {
		return "", "", 0, nil
	}
	res := f.respond(call)
	return res.stdout, res.stderr, res.exitCode, res.err
}

func (f *fakeRunner) last() fakeCall {
	if len(f.calls) == 0 {
		return fakeCall{}
	}
	return f.calls[len(f.calls)-1]
}

func argIndex(args []string, want string) int {
	for i, arg := range args {
		if arg == want {
			return i
		}
	}
	return -1
}

func hasArg(args []string, want string) bool { return argIndex(args, want) >= 0 }

// hasFlagValue 断言 flag 后面紧跟 value，即 docker CLI 的 "flag 取值" 形式。
func hasFlagValue(args []string, flag, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == value {
			return true
		}
	}
	return false
}

func testSpec() ContainerSpec {
	return ContainerSpec{
		Name:       testName,
		Image:      testImage,
		Command:    []string{"sleep", "infinity"},
		Env:        map[string]string{"YINGCE_MODE": "s10"},
		Labels:     map[string]string{"yingce.ticket": "01-08"},
		WorkingDir: "/workspace",
	}
}

// TestContainerDriverCreateBuildsArgvWithInitAndWithoutAutoRemove 断言 Create 的参数数组。
//
// 反例：实现若漏 --init（容器内 PID 1 不回收子进程 → 僵尸）或带 --rm（stop 即销毁，
// Resume 无从谈起），本用例的 --init / 无 --rm 断言会失败；实现若拼 shell 字符串，
// 下面的 argv 断言同样失败。
func TestContainerDriverCreateBuildsArgvWithInitAndWithoutAutoRemove(t *testing.T) {
	runner := &fakeRunner{}
	driver := NewDockerDriver(runner.run)

	state, err := driver.Create(context.Background(), testSpec())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if state != testState {
		t.Fatalf("driverState = %q, want %q", state, testState)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("want exactly one docker invocation, got %d", len(runner.calls))
	}
	call := runner.last()
	if call.name != "docker" {
		t.Fatalf("runner binary = %q, want docker", call.name)
	}
	if call.ctx == nil {
		t.Fatal("runner must receive a non-nil ctx")
	}
	args := call.args
	if len(args) == 0 || args[0] != "run" {
		t.Fatalf("args[0] = %v, want run", args)
	}
	if !hasArg(args, "-d") {
		t.Error("args must contain -d (detached)")
	}
	if !hasArg(args, "--init") {
		t.Error("args must contain --init (容器内 PID 1 回收子进程，避免僵尸)")
	}
	if hasArg(args, "--rm") {
		t.Error("args must not contain --rm (Resume 要求 stop 后容器仍在)")
	}
	if !hasFlagValue(args, "--name", testName) {
		t.Errorf("args must contain --name %s, got %v", testName, args)
	}
	if !hasFlagValue(args, "--label", "yingce.ticket=01-08") {
		t.Errorf("args must contain --label yingce.ticket=01-08, got %v", args)
	}
	if !hasFlagValue(args, "-e", "YINGCE_MODE=s10") {
		t.Errorf("args must contain -e YINGCE_MODE=s10, got %v", args)
	}
	if !hasFlagValue(args, "-w", "/workspace") {
		t.Errorf("args must contain -w /workspace, got %v", args)
	}
	imageAt := argIndex(args, testImage)
	if imageAt < 0 {
		t.Fatalf("args must contain image %s, got %v", testImage, args)
	}
	if got := args[imageAt+1:]; !reflect.DeepEqual(got, []string{"sleep", "infinity"}) {
		t.Errorf("command after image = %v, want [sleep infinity]", got)
	}
	// 参数数组而非 shell 字符串：不得出现 sh -c，也不得把多个 flag 塞进一个元素。
	for _, arg := range args {
		if arg == "sh" || arg == "-c" || strings.Contains(arg, "sh -c") || strings.Contains(arg, "&&") {
			t.Errorf("args must be an argv slice, found shell-ish element %q", arg)
		}
	}
}

// TestContainerDriverMapsFiveOperationsToDockerCLI 断言五操作到 docker 子命令的映射。
func TestContainerDriverMapsFiveOperationsToDockerCLI(t *testing.T) {
	cases := []struct {
		name string
		run  func(driver *DockerDriver) error
		want []string
	}{
		{
			name: "resume",
			run:  func(d *DockerDriver) error { return d.Resume(context.Background(), testState) },
			want: []string{"start", testName},
		},
		{
			name: "suspend",
			run:  func(d *DockerDriver) error { return d.Suspend(context.Background(), testState) },
			want: []string{"stop", testName},
		},
		{
			name: "destroy",
			run:  func(d *DockerDriver) error { return d.Destroy(context.Background(), testState) },
			want: []string{"rm", "-f", testName},
		},
		{
			name: "status",
			run: func(d *DockerDriver) error {
				_, err := d.Status(context.Background(), testState)
				return err
			},
			want: []string{"inspect", "--format", "{{.State.Status}}:{{.State.ExitCode}}", testName},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{respond: func(fakeCall) fakeResult {
				return fakeResult{stdout: "running:0"}
			}}
			driver := NewDockerDriver(runner.run)
			if err := tc.run(driver); err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if len(runner.calls) != 1 {
				t.Fatalf("want one invocation, got %d", len(runner.calls))
			}
			if got := runner.last().args; !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("%s args = %v, want %v", tc.name, got, tc.want)
			}
		})
	}

	// Create 是第五个操作：单独确认子命令与关键 flag。
	runner := &fakeRunner{}
	if _, err := NewDockerDriver(runner.run).Create(context.Background(), testSpec()); err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := runner.last().args[0]; got != "run" {
		t.Fatalf("create subcommand = %q, want run", got)
	}
}

// TestContainerDriverDestroyIsIdempotent 断言 Destroy 吞掉 not_found，其它失败照常上报。
//
// 反例：实现若不吞 not_found，前两个子用例（期望 nil）会失败。
func TestContainerDriverDestroyIsIdempotent(t *testing.T) {
	cases := []struct {
		name     string
		result   fakeResult
		wantCode DriverErrorCode
	}{
		{
			name:     "already removed",
			result:   fakeResult{stderr: "Error response from daemon: No such container: " + testName, exitCode: 1},
			wantCode: "",
		},
		{
			name:     "not found wording",
			result:   fakeResult{stderr: "Error response from daemon: removal of container " + testName + " failed: not found", exitCode: 1},
			wantCode: "",
		},
		{
			name:     "removed",
			result:   fakeResult{stdout: testName, exitCode: 0},
			wantCode: "",
		},
		{
			name:     "permission denied still fails",
			result:   fakeResult{stderr: "Got permission denied while trying to connect to the Docker daemon socket", exitCode: 1},
			wantCode: ErrCodePermissionDenied,
		},
		{
			name:     "daemon down still fails",
			result:   fakeResult{stderr: "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?", exitCode: 1},
			wantCode: ErrCodeDaemonUnreachable,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{respond: func(fakeCall) fakeResult { return tc.result }}
			err := NewDockerDriver(runner.run).Destroy(context.Background(), testState)
			if tc.wantCode == "" {
				if err != nil {
					t.Fatalf("Destroy must be idempotent, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("Destroy must surface non-not_found failures")
			}
			if !errors.Is(err, tc.wantCode) {
				t.Fatalf("errors.Is(err, %s) = false, err = %v", tc.wantCode, err)
			}
		})
	}
}

// TestContainerDriverClassifiesStderrIntoClosedErrorCodes 把 8 类 stderr 逐一喂给 runner。
func TestContainerDriverClassifiesStderrIntoClosedErrorCodes(t *testing.T) {
	cases := []struct {
		name   string
		stderr string
		want   DriverErrorCode
	}{
		{"not found", "Error response from daemon: No such container: " + testName, ErrCodeNotFound},
		{"already exists", `Error response from daemon: Conflict. The container name "/` + testName + `" is already in use by container "9f2c".`, ErrCodeAlreadyExists},
		{"image pull failed", "docker: Error response from daemon: pull access denied for " + testImage + ", repository does not exist or may require authorization.", ErrCodeImagePullFailed},
		{"daemon unreachable", "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?", ErrCodeDaemonUnreachable},
		{"invalid spec", "docker: invalid reference format.", ErrCodeInvalidSpec},
		{"timeout", "Error response from daemon: context deadline exceeded", ErrCodeTimeout},
		{"permission denied", "Got permission denied while trying to connect to the Docker daemon socket at unix:///var/run/docker.sock", ErrCodePermissionDenied},
		{"unknown", "something totally unexpected happened in the daemon", ErrCodeUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{respond: func(fakeCall) fakeResult {
				return fakeResult{stderr: tc.stderr, exitCode: 1}
			}}
			_, err := NewDockerDriver(runner.run).Status(context.Background(), testState)
			if err == nil {
				t.Fatal("want classified error, got nil")
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("errors.Is(err, %s) = false, err = %v", tc.want, err)
			}
			if got := CodeOf(err); got != tc.want {
				t.Fatalf("CodeOf = %s, want %s", got, tc.want)
			}
			if !strings.Contains(err.Error(), tc.stderr) {
				t.Fatalf("error must preserve raw stderr, got %q", err.Error())
			}
		})
	}
}

// TestContainerDriverStatusMapsDockerStates 断言 inspect 输出到 ContainerState 的映射。
func TestContainerDriverStatusMapsDockerStates(t *testing.T) {
	cases := []struct {
		name      string
		result    fakeResult
		wantState ContainerState
		wantExit  int
	}{
		{"running", fakeResult{stdout: "running:0\n"}, ContainerStateRunning, 0},
		{"exited with code", fakeResult{stdout: "exited:137\n"}, ContainerStateExited, 137},
		{"paused", fakeResult{stdout: "paused:0\n"}, ContainerStatePaused, 0},
		{"created", fakeResult{stdout: "created:0\n"}, ContainerStateCreated, 0},
		{"unparsable", fakeResult{stdout: "???\n"}, ContainerStateUnknown, -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{respond: func(fakeCall) fakeResult { return tc.result }}
			status, err := NewDockerDriver(runner.run).Status(context.Background(), testState)
			if err != nil {
				t.Fatalf("Status: %v", err)
			}
			if status.State != tc.wantState {
				t.Fatalf("State = %s, want %s", status.State, tc.wantState)
			}
			if status.ExitCode != tc.wantExit {
				t.Fatalf("ExitCode = %d, want %d", status.ExitCode, tc.wantExit)
			}
		})
	}

	t.Run("missing container", func(t *testing.T) {
		runner := &fakeRunner{respond: func(fakeCall) fakeResult {
			return fakeResult{stderr: "Error: No such object: " + testName, exitCode: 1}
		}}
		if _, err := NewDockerDriver(runner.run).Status(context.Background(), testState); !errors.Is(err, ErrCodeNotFound) {
			t.Fatalf("missing container must be ErrCodeNotFound, got %v", err)
		}
	})
}

// TestContainerDriverDriverStateRoundTripsOpaquely 断言宿主原样回传 driverState 即可工作。
func TestContainerDriverDriverStateRoundTripsOpaquely(t *testing.T) {
	runner := &fakeRunner{respond: func(fakeCall) fakeResult { return fakeResult{stdout: "running:0"} }}
	driver := NewDockerDriver(runner.run)

	state, err := driver.Create(context.Background(), testSpec())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if state != testState {
		t.Fatalf("driverState = %q, want %q", state, testState)
	}

	ops := []struct {
		name string
		run  func() error
	}{
		{"resume", func() error { return driver.Resume(context.Background(), state) }},
		{"suspend", func() error { return driver.Suspend(context.Background(), state) }},
		{"status", func() error { _, err := driver.Status(context.Background(), state); return err }},
		{"destroy", func() error { return driver.Destroy(context.Background(), state) }},
	}
	for _, op := range ops {
		before := len(runner.calls)
		if err := op.run(); err != nil {
			t.Fatalf("%s: %v", op.name, err)
		}
		call := runner.calls[len(runner.calls)-1]
		if len(runner.calls) != before+1 {
			t.Fatalf("%s must invoke docker exactly once", op.name)
		}
		if got := call.args[len(call.args)-1]; got != testName {
			t.Fatalf("%s must resolve container name %q from opaque driverState, got %q", op.name, testName, got)
		}
	}

	// 无法解码的 driverState 必须在触达 docker 之前被拒绝。
	// 注意：裸容器名本身是合法输入（宿主可能直接回传），因此这里只喂真正非法的值。
	for _, garbage := range []string{"", "docker:", "docker:--privileged", "has space"} {
		bad := &fakeRunner{}
		if err := NewDockerDriver(bad.run).Resume(context.Background(), garbage); !errors.Is(err, ErrCodeInvalidSpec) {
			t.Fatalf("driverState %q must be ErrCodeInvalidSpec, got %v", garbage, err)
		}
		if len(bad.calls) != 0 {
			t.Fatalf("driverState %q must not reach docker, got %d calls", garbage, len(bad.calls))
		}
	}
}

// TestContainerDriverCreateIsIdempotentAndDetectsSpecDrift 断言 Create 的幂等与冲突判定。
func TestContainerDriverCreateIsIdempotentAndDetectsSpecDrift(t *testing.T) {
	spec := testSpec()
	conflict := fakeResult{
		stderr:   `Error response from daemon: Conflict. The container name "/` + testName + `" is already in use by container "9f2c".`,
		exitCode: 1,
	}
	cases := []struct {
		name       string
		inspectOut string
		wantErr    DriverErrorCode
	}{
		{"same spec is adopted", spec.fingerprint(), ""},
		{"different spec conflicts", "0000deadbeef", ErrCodeAlreadyExists},
		{"foreign container conflicts", "", ErrCodeAlreadyExists},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{respond: func(call fakeCall) fakeResult {
				if call.args[0] == "run" {
					return conflict
				}
				return fakeResult{stdout: tc.inspectOut + "\n"}
			}}
			state, err := NewDockerDriver(runner.run).Create(context.Background(), spec)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Create must be idempotent for the same spec, got %v", err)
				}
				if state != testState {
					t.Fatalf("driverState = %q, want %q", state, testState)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("errors.Is(err, %s) = false, err = %v", tc.wantErr, err)
			}
		})
	}

	// 指纹 label 必须随 run 一起写入，幂等判定才成立。
	runner := &fakeRunner{}
	if _, err := NewDockerDriver(runner.run).Create(context.Background(), spec); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !hasFlagValue(runner.last().args, "--label", specFingerprintLabel+"="+spec.fingerprint()) {
		t.Fatalf("run args must carry the spec fingerprint label, got %v", runner.last().args)
	}
}

// TestContainerDriverPropagatesContextAndClassifiesTimeout 断言 ctx 透传与超时归类。
func TestContainerDriverPropagatesContextAndClassifiesTimeout(t *testing.T) {
	type ctxKey struct{}
	ctx := context.WithValue(context.Background(), ctxKey{}, "s10")

	runner := &fakeRunner{respond: func(fakeCall) fakeResult { return fakeResult{stdout: "running:0"} }}
	if _, err := NewDockerDriver(runner.run).Status(ctx, testState); err != nil {
		t.Fatalf("Status: %v", err)
	}
	call := runner.last()
	if call.ctx == nil {
		t.Fatal("runner must receive a non-nil ctx")
	}
	if got := call.ctx.Value(ctxKey{}); got != "s10" {
		t.Fatalf("runner must receive the caller ctx, got value %v", got)
	}

	// nil ctx 退化为 Background，而不是把 nil 交给 exec.CommandContext。
	nilCtxRunner := &fakeRunner{respond: func(fakeCall) fakeResult { return fakeResult{stdout: "running:0"} }}
	if _, err := NewDockerDriver(nilCtxRunner.run).Status(nil, testState); err != nil {
		t.Fatalf("Status with nil ctx: %v", err)
	}
	if nilCtxRunner.last().ctx == nil {
		t.Fatal("nil ctx must be normalized before reaching the runner")
	}

	// runner 报 ctx 到期 → ErrCodeTimeout，且 errors.Is 能穿透到底层错误。
	deadlineRunner := &fakeRunner{respond: func(fakeCall) fakeResult {
		return fakeResult{exitCode: -1, err: context.DeadlineExceeded}
	}}
	_, err := NewDockerDriver(deadlineRunner.run).Status(ctx, testState)
	if !errors.Is(err, ErrCodeTimeout) {
		t.Fatalf("deadline exceeded must be ErrCodeTimeout, got %v", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error chain must keep context.DeadlineExceeded, got %v", err)
	}

	// ctx 被取消不是超时，落兜底码但保留底层错误。
	cancelRunner := &fakeRunner{respond: func(fakeCall) fakeResult {
		return fakeResult{exitCode: -1, err: context.Canceled}
	}}
	if _, err := NewDockerDriver(cancelRunner.run).Status(ctx, testState); !errors.Is(err, ErrCodeUnknown) {
		t.Fatalf("canceled ctx must fall back to ErrCodeUnknown, got %v", err)
	}
}

// TestContainerDriverErrorCodeSetIsClosed 断言错误码集合恰好 8 个且互不重复。
func TestContainerDriverErrorCodeSetIsClosed(t *testing.T) {
	codes := AllDriverErrorCodes()
	if len(codes) != 8 {
		t.Fatalf("closed set must hold exactly 8 codes, got %d", len(codes))
	}
	seen := map[DriverErrorCode]bool{}
	for _, code := range codes {
		if code == "" {
			t.Fatal("error code must not be empty")
		}
		if seen[code] {
			t.Fatalf("duplicate error code %s", code)
		}
		seen[code] = true
	}
}

// TestContainerDriverRejectsInvalidSpecBeforeRunningDocker 断言非法 spec 不触达 docker。
func TestContainerDriverRejectsInvalidSpecBeforeRunningDocker(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(spec *ContainerSpec)
	}{
		{"empty name", func(s *ContainerSpec) { s.Name = "" }},
		{"name with space", func(s *ContainerSpec) { s.Name = "bad name" }},
		{"name that looks like a flag", func(s *ContainerSpec) { s.Name = "--privileged" }},
		{"empty image", func(s *ContainerSpec) { s.Image = "" }},
		{"image that looks like a flag", func(s *ContainerSpec) { s.Image = "--privileged" }},
		{"env key with equals", func(s *ContainerSpec) { s.Env = map[string]string{"A=B": "1"} }},
		{"reserved label", func(s *ContainerSpec) { s.Labels = map[string]string{specFingerprintLabel: "x"} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := testSpec()
			tc.mutate(&spec)
			runner := &fakeRunner{}
			if _, err := NewDockerDriver(runner.run).Create(context.Background(), spec); !errors.Is(err, ErrCodeInvalidSpec) {
				t.Fatalf("want ErrCodeInvalidSpec, got %v", err)
			}
			if len(runner.calls) != 0 {
				t.Fatalf("invalid spec must not reach docker, got %d calls", len(runner.calls))
			}
		})
	}
}

// TestContainerDriverEnvAndLabelArgsAreDeterministic 断言多键 map 的展开顺序稳定。
func TestContainerDriverEnvAndLabelArgsAreDeterministic(t *testing.T) {
	spec := testSpec()
	spec.Env = map[string]string{"B": "2", "A": "1", "C": "3"}
	spec.Labels = map[string]string{"z": "26", "a": "1"}

	runner := &fakeRunner{}
	if _, err := NewDockerDriver(runner.run).Create(context.Background(), spec); err != nil {
		t.Fatalf("Create: %v", err)
	}
	args := runner.last().args
	wantEnv := []string{"-e", "A=1", "-e", "B=2", "-e", "C=3"}
	wantLabel := []string{"--label", "a=1", "--label", "z=26"}
	if !containsSubsequence(args, wantEnv) {
		t.Fatalf("env args must be sorted as %v, got %v", wantEnv, args)
	}
	if !containsSubsequence(args, wantLabel) {
		t.Fatalf("label args must be sorted as %v, got %v", wantLabel, args)
	}
}

func containsSubsequence(args, want []string) bool {
	for start := 0; start+len(want) <= len(args); start++ {
		if reflect.DeepEqual(args[start:start+len(want)], want) {
			return true
		}
	}
	return false
}

// TestContainerDriverCapabilitiesDeclareDockerLimits 断言能力标志位与实现一致。
func TestContainerDriverCapabilitiesDeclareDockerLimits(t *testing.T) {
	runner := &fakeRunner{}
	got := NewDockerDriver(runner.run).Capabilities()
	if got.MemoryPause {
		t.Error("MemoryPause must be false: Suspend 用 stop，不保留内存")
	}
	if !got.FSPersistOnStop {
		t.Error("FSPersistOnStop must be true: 不带 --rm，stop 后文件系统保留")
	}
	if got.IdleStopMs != 0 {
		t.Errorf("IdleStopMs = %d, want 0 (driver 不做空闲自动 stop)", got.IdleStopMs)
	}
}
