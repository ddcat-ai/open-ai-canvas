package dramagon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	// dockerBinary 是 docker CLI 可执行名。命令一律以参数数组执行，绝不拼 shell 字符串。
	dockerBinary = "docker"

	// driverStatePrefix 让 driverState 自描述（docker:<容器名>），宿主不解析。
	driverStatePrefix = "docker:"

	// specFingerprintLabel 在创建时写入 spec 指纹，用于 Create 幂等与 spec 漂移检测。
	specFingerprintLabel = "yingce.dramagon.spec"

	// inspectStatusFormat 一次 inspect 同时取状态与退出码。
	inspectStatusFormat = "{{.State.Status}}:{{.State.ExitCode}}"
)

// inspectFingerprintFormat 读取指纹 label；容器没有该 label 时模板输出空串。
var inspectFingerprintFormat = `{{index .Config.Labels "` + specFingerprintLabel + `"}}`

// containerNamePattern 是 docker 的容器命名规则。它同时是安全边界：名字以 '-'
// 开头会被 docker 当成 flag 解析，因此必须拒绝。
var containerNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// CommandRunner 执行一条外部命令，不经 shell。返回值语义：
//   - exitCode 是进程退出码；命令没能启动时为 -1 且 err 非 nil。
//   - err 只表达传输层失败（找不到可执行文件、ctx 到期），非零退出用 exitCode 表达。
type CommandRunner func(ctx context.Context, name string, args ...string) (stdout, stderr string, exitCode int, err error)

// DockerDriver 用 docker CLI 实现 ContainerDriver。
type DockerDriver struct {
	runner CommandRunner
	binary string
}

// 编译期确认实现满足契约。
var _ ContainerDriver = (*DockerDriver)(nil)

// NewDockerDriver 构造 driver；runner 为 nil 时使用真实的 exec.CommandContext 执行器。
func NewDockerDriver(runner CommandRunner) *DockerDriver {
	if runner == nil {
		runner = execCommandRunner
	}
	return &DockerDriver{runner: runner, binary: dockerBinary}
}

// execCommandRunner 是默认执行器：exec.CommandContext + 参数数组，ctx 到期即杀进程。
func execCommandRunner(ctx context.Context, name string, args ...string) (string, string, int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	exitCode := 0
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
			runErr = nil
		} else {
			exitCode = -1
		}
	}
	return stdout.String(), stderr.String(), exitCode, runErr
}

// Capabilities 声明 Docker driver 的能力：stop 保留文件系统、不做 pause、不做空闲自动 stop。
func (d *DockerDriver) Capabilities() DriverCapabilities {
	return DriverCapabilities{
		MemoryPause:     false,
		FSPersistOnStop: true,
		IdleStopMs:      0,
	}
}

// Create 执行 docker run -d --init ...；同名容器已存在时按 spec 指纹决定复用还是报冲突。
func (d *DockerDriver) Create(ctx context.Context, spec ContainerSpec) (string, error) {
	if err := spec.validate(); err != nil {
		return "", err
	}
	res := d.exec(ctx, spec.dockerRunArgs()...)
	failure := failureFor("create", res)
	if failure == nil {
		return encodeDriverState(spec.Name), nil
	}
	if failure.Code != ErrCodeAlreadyExists {
		return "", failure
	}
	return d.adoptExisting(ctx, spec)
}

// adoptExisting 处理 Create 的幂等路径：容器名已被占用时比对 spec 指纹。
// 指纹一致则复用（不重启，宿主按 Status 决定是否 Resume），否则报 AlreadyExists。
func (d *DockerDriver) adoptExisting(ctx context.Context, spec ContainerSpec) (string, error) {
	res := d.exec(ctx, "inspect", "--format", inspectFingerprintFormat, spec.Name)
	if failure := failureFor("create", res); failure != nil {
		return "", failure
	}
	if strings.TrimSpace(res.stdout) != spec.fingerprint() {
		return "", &DriverError{
			Code:   ErrCodeAlreadyExists,
			Op:     "create",
			Detail: "container name " + spec.Name + " is in use by a different spec",
		}
	}
	return encodeDriverState(spec.Name), nil
}

// Resume 执行 docker start；已运行的容器再 start 是空操作。
func (d *DockerDriver) Resume(ctx context.Context, driverState string) error {
	name, err := decodeDriverState("resume", driverState)
	if err != nil {
		return err
	}
	if failure := failureFor("resume", d.exec(ctx, "start", name)); failure != nil {
		return failure
	}
	return nil
}

// Suspend 执行 docker stop；已停止的容器再 stop 是空操作，文件系统保留。
func (d *DockerDriver) Suspend(ctx context.Context, driverState string) error {
	name, err := decodeDriverState("suspend", driverState)
	if err != nil {
		return err
	}
	if failure := failureFor("suspend", d.exec(ctx, "stop", name)); failure != nil {
		return failure
	}
	return nil
}

// Destroy 执行 docker rm -f。幂等：容器已不存在（not_found）时返回 nil。
func (d *DockerDriver) Destroy(ctx context.Context, driverState string) error {
	name, err := decodeDriverState("destroy", driverState)
	if err != nil {
		return err
	}
	failure := failureFor("destroy", d.exec(ctx, "rm", "-f", name))
	if failure == nil || failure.Code == ErrCodeNotFound {
		return nil
	}
	return failure
}

// Status 执行 docker inspect 并把 docker 状态映射到 ContainerState。
func (d *DockerDriver) Status(ctx context.Context, driverState string) (ContainerStatus, error) {
	name, err := decodeDriverState("status", driverState)
	if err != nil {
		return ContainerStatus{}, err
	}
	res := d.exec(ctx, "inspect", "--format", inspectStatusFormat, name)
	if failure := failureFor("status", res); failure != nil {
		return ContainerStatus{}, failure
	}
	return parseInspectStatus(res.stdout), nil
}

// dockerRunArgs 组装 docker run 的参数数组。
//
// 关键点：
//   - --init 必须有：容器内 PID 1 负责回收子进程，否则容器内进程退出会变僵尸。
//   - 不带 --rm：Resume 依赖容器在 stop 之后仍然存在。
//   - 不用 shell：每个 flag 与取值各占一个 argv 元素，取值里的空格与元字符不会被解释。
func (s ContainerSpec) dockerRunArgs() []string {
	args := []string{"run", "-d", "--init", "--name", s.Name}
	args = append(args, "--label", specFingerprintLabel+"="+s.fingerprint())
	for _, key := range slices.Sorted(maps.Keys(s.Labels)) {
		args = append(args, "--label", key+"="+s.Labels[key])
	}
	for _, key := range slices.Sorted(maps.Keys(s.Env)) {
		args = append(args, "-e", key+"="+s.Env[key])
	}
	if s.WorkingDir != "" {
		args = append(args, "-w", s.WorkingDir)
	}
	if s.Network != "" {
		args = append(args, "--network", s.Network)
	}
	for _, port := range s.Ports {
		args = append(args, "-p", port)
	}
	for _, volume := range s.Volumes {
		args = append(args, "-v", volume)
	}
	if s.Memory != "" {
		args = append(args, "--memory", s.Memory)
	}
	if s.CPUs != "" {
		args = append(args, "--cpus", s.CPUs)
	}
	if s.User != "" {
		args = append(args, "--user", s.User)
	}
	if s.StopTimeoutSeconds > 0 {
		args = append(args, "--stop-timeout", strconv.Itoa(s.StopTimeoutSeconds))
	}
	args = append(args, s.Image)
	return append(args, s.Command...)
}

// validate 在触达 docker 之前拦截非法 spec。
//
// 取值安全：-e / --label / -w / -p / -v / --network 等 flag 的取值由 pflag 无条件
// 吞下（即使以 '-' 开头），只有 image 是位置参数，必须单独挡住 flag 注入。
func (s ContainerSpec) validate() error {
	if !containerNamePattern.MatchString(s.Name) {
		return &DriverError{
			Code:   ErrCodeInvalidSpec,
			Op:     "create",
			Detail: "name must match " + containerNamePattern.String(),
		}
	}
	if strings.TrimSpace(s.Image) == "" || strings.HasPrefix(s.Image, "-") {
		return &DriverError{
			Code:   ErrCodeInvalidSpec,
			Op:     "create",
			Detail: "image must be a non-empty reference that does not start with '-'",
		}
	}
	if err := validatePairs("env", s.Env); err != nil {
		return err
	}
	if err := validatePairs("label", s.Labels); err != nil {
		return err
	}
	if _, reserved := s.Labels[specFingerprintLabel]; reserved {
		return &DriverError{
			Code:   ErrCodeInvalidSpec,
			Op:     "create",
			Detail: "label " + specFingerprintLabel + " is reserved by the driver",
		}
	}
	return nil
}

// validatePairs 拒绝会让 "K=V" 被拆错的键，以及含换行的值。
func validatePairs(kind string, pairs map[string]string) error {
	for key, value := range pairs {
		if key == "" || strings.ContainsAny(key, "=\n\r") || strings.ContainsAny(value, "\n\r\x00") {
			return &DriverError{
				Code:   ErrCodeInvalidSpec,
				Op:     "create",
				Detail: kind + " entry has an empty key, a key containing '=', or a newline in key/value",
			}
		}
	}
	return nil
}

// fingerprint 是 spec 的稳定摘要，写入 label 后用于幂等复用与漂移检测。
func (s ContainerSpec) fingerprint() string {
	parts := []string{
		"image=" + s.Image,
		"command=" + strings.Join(s.Command, "\x1f"),
		"workdir=" + s.WorkingDir,
		"network=" + s.Network,
		"ports=" + strings.Join(s.Ports, "\x1f"),
		"volumes=" + strings.Join(s.Volumes, "\x1f"),
		"memory=" + s.Memory,
		"cpus=" + s.CPUs,
		"user=" + s.User,
		"stopTimeout=" + strconv.Itoa(s.StopTimeoutSeconds),
	}
	for _, key := range slices.Sorted(maps.Keys(s.Env)) {
		parts = append(parts, "env."+key+"="+s.Env[key])
	}
	for _, key := range slices.Sorted(maps.Keys(s.Labels)) {
		parts = append(parts, "label."+key+"="+s.Labels[key])
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// commandResult 是一次命令执行的原始结果，分类前不做任何改写。
type commandResult struct {
	stdout   string
	stderr   string
	exitCode int
	runErr   error
	ctxErr   error
}

func (r commandResult) ok() bool { return r.runErr == nil && r.exitCode == 0 }

// detail 汇总可读细节：优先原始 stderr，其次底层错误，最后退出码。
func (r commandResult) detail() string {
	parts := []string{}
	if text := strings.TrimSpace(r.stderr); text != "" {
		parts = append(parts, text)
	}
	if r.runErr != nil {
		parts = append(parts, r.runErr.Error())
	}
	if len(parts) == 0 {
		parts = append(parts, "exit code "+strconv.Itoa(r.exitCode))
	}
	return strings.Join(parts, ": ")
}

// exec 调用注入的执行器；ctx 为 nil 时退化为 Background，避免把 nil 交给 exec。
func (d *DockerDriver) exec(ctx context.Context, args ...string) commandResult {
	if ctx == nil {
		ctx = context.Background()
	}
	stdout, stderr, exitCode, runErr := d.runner(ctx, d.binary, args...)
	return commandResult{stdout: stdout, stderr: stderr, exitCode: exitCode, runErr: runErr, ctxErr: ctx.Err()}
}

// failureFor 把一次失败执行归类成封闭错误码；成功返回 nil。
func failureFor(op string, res commandResult) *DriverError {
	if res.ok() {
		return nil
	}
	if code := classifyStderr(res.stderr); code != ErrCodeUnknown {
		return &DriverError{Code: code, Op: op, Detail: strings.TrimSpace(res.stderr), Err: res.runErr}
	}
	switch {
	case errors.Is(res.ctxErr, context.DeadlineExceeded), errors.Is(res.runErr, context.DeadlineExceeded):
		return &DriverError{Code: ErrCodeTimeout, Op: op, Detail: res.detail(), Err: res.runErr}
	case errors.Is(res.runErr, exec.ErrNotFound):
		return &DriverError{Code: ErrCodeDaemonUnreachable, Op: op, Detail: res.detail(), Err: res.runErr}
	default:
		return &DriverError{Code: ErrCodeUnknown, Op: op, Detail: res.detail(), Err: res.runErr}
	}
}

// dockerStderrRules 是 stderr 文本到错误码的有序规则表：靠前的规则优先，
// 因此镜像拉取类（可能同时含 access denied / not found）必须排在权限与 not_found 之前。
var dockerStderrRules = []struct {
	code     DriverErrorCode
	patterns []string
}{
	{ErrCodeImagePullFailed, []string{
		"pull access denied", "manifest unknown", "repository does not exist",
		"insufficient_scope", "unauthorized", "no such image", "failed to resolve reference",
	}},
	{ErrCodeAlreadyExists, []string{
		"already in use", "is already in use by container",
	}},
	{ErrCodePermissionDenied, []string{
		"permission denied", "access denied", "forbidden",
	}},
	{ErrCodeDaemonUnreachable, []string{
		"cannot connect to the docker daemon", "is the docker daemon running",
		"docker daemon is not running",
	}},
	{ErrCodeTimeout, []string{
		"context deadline exceeded", "deadline exceeded", "timed out", "timeout",
	}},
	{ErrCodeInvalidSpec, []string{
		"invalid reference format", "unknown flag", "no such flag", "invalid argument",
	}},
	{ErrCodeNotFound, []string{
		"no such container", "no such object", "container not found", "not found",
	}},
}

// classifyStderr 把 docker 的 stderr 文本映射到封闭错误码；无法识别返回 ErrCodeUnknown。
func classifyStderr(stderr string) DriverErrorCode {
	text := strings.ToLower(strings.TrimSpace(stderr))
	if text == "" {
		return ErrCodeUnknown
	}
	for _, rule := range dockerStderrRules {
		for _, pattern := range rule.patterns {
			if strings.Contains(text, pattern) {
				return rule.code
			}
		}
	}
	return ErrCodeUnknown
}

// parseInspectStatus 解析 "<status>:<exitCode>"；格式不对时状态为 unknown、退出码 -1。
func parseInspectStatus(raw string) ContainerStatus {
	text := strings.TrimSpace(raw)
	status, code, found := strings.Cut(text, ":")
	if !found {
		return ContainerStatus{State: ContainerStateUnknown, ExitCode: -1, Reason: text}
	}
	exitCode, err := strconv.Atoi(strings.TrimSpace(code))
	if err != nil {
		exitCode = -1
	}
	return ContainerStatus{State: mapDockerState(status), ExitCode: exitCode, Reason: strings.TrimSpace(status)}
}

// mapDockerState 把 docker inspect 的状态文本映射到宿主状态闭集。
func mapDockerState(status string) ContainerState {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "created":
		return ContainerStateCreated
	case "running", "restarting":
		return ContainerStateRunning
	case "paused":
		return ContainerStatePaused
	case "exited", "dead":
		return ContainerStateExited
	case "removing":
		return ContainerStateStopped
	default:
		return ContainerStateUnknown
	}
}

// encodeDriverState 编码 driverState；宿主不解析它。
func encodeDriverState(name string) string { return driverStatePrefix + name }

// decodeDriverState 解码 driverState 并校验容器名；容忍宿主直接回传裸容器名。
func decodeDriverState(op, driverState string) (string, error) {
	name := strings.TrimPrefix(strings.TrimSpace(driverState), driverStatePrefix)
	if !containerNamePattern.MatchString(name) {
		return "", &DriverError{
			Code:   ErrCodeInvalidSpec,
			Op:     op,
			Detail: "driverState does not carry a valid container name",
		}
	}
	return name, nil
}
