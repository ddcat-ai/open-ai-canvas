//go:build e2e

package dramagon

// 容器 driver 的真实生命周期验证（票 02-12）。
//
// 为什么必须真跑 docker：同包的 container_docker_test.go 用假 runner 断言参数数组，
// 证明不了「容器真的起来了、真的带 --init、真的没有残留、重复调用真的幂等」。
// 本文件对真实 docker 跑一遍 Create / Suspend / Resume / Destroy / Status 五个操作，
// 每条断言都读 docker 的真实输出（inspect / ps / exec）。
//
// 可判别性：本文件带 //go:build e2e，不带 -tags e2e 的 go test 会把它排除出构建，
// 于是同包既有的假 runner 用例会把退出码凑绿——新 e2e 即使写错也能「绿」。
// 因此判「跑没跑过」要看输出里有没有 `--- PASS: TestContainerLifecycle`，
// 不能只看退出码，也不能只看包级 `ok ` 那一行。
//
// 环境门：docker CLI 或守护进程不可用时整体 t.Skip 并写明原因。跳过＝未验证，
// 不等于通过——用例名不变，区别只在输出里是 `--- SKIP:` 还是 `--- PASS:`。

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const (
	// lifecycleImage 与同包单元测试用同一张镜像，e2e 不另造一份镜像依赖。
	lifecycleImage = "alpine:3.20"

	// lifecycleNamePrefix 让残留检查能按前缀圈定本用例建的容器。
	lifecycleNamePrefix = "yingce-e2e-lifecycle-"

	// lifecycleCommand 让容器内持续产生子进程：子进程退出后若没人回收，
	// 就会在容器 PID 命名空间里留下 Z 状态僵尸进程（无 --init 时必然如此）。
	lifecycleCommand = "while true; do sleep 1; done"

	// lifecycleTimeout 是整条生命周期的超时上限。真实 docker 拉镜像可能偏慢，
	// 但用例不该无限等待。
	lifecycleTimeout = 3 * time.Minute
)

// TestContainerLifecycle 对真实 docker 跑一遍容器五操作，逐条断言：
// 容器带 --init、Suspend/Resume/Destroy 重复调用幂等、同名不同 spec 报冲突、
// 容器内无僵尸进程、销毁后宿主无容器残留。
func TestContainerLifecycle(t *testing.T) {
	requireDockerReachable(t)

	ctx, cancel := context.WithTimeout(context.Background(), lifecycleTimeout)
	defer cancel()

	name := fmt.Sprintf("%s%d-%d", lifecycleNamePrefix, os.Getpid(), time.Now().UnixNano())
	spec := ContainerSpec{
		Name:    name,
		Image:   lifecycleImage,
		Command: []string{"sh", "-c", lifecycleCommand},
	}

	// nil runner → 真实 exec 执行器（本用例不注入假 runner）。
	driver := NewDockerDriver(nil)

	// 收尾兜底：任何断言失败都不许把容器留在宿主上。
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), time.Minute)
		defer cleanupCancel()
		_, _ = exec.CommandContext(cleanupCtx, "docker", "rm", "-f", name).CombinedOutput()
	})

	// ---- Create ----
	state, err := driver.Create(ctx, spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if state != encodeDriverState(name) {
		t.Fatalf("driverState = %q, want %q", state, encodeDriverState(name))
	}

	// --init 必须真的生效。两条独立证据：docker 自己记的 HostConfig.Init，
	// 以及容器内 PID 1 的进程名（没有 init 时 PID 1 就是业务进程 sh）。
	if got := dockerStdout(t, ctx, "inspect", "--format", "{{.HostConfig.Init}}", name); got != "true" {
		t.Fatalf("容器未带 --init：HostConfig.Init = %q", got)
	}
	if got := dockerStdout(t, ctx, "exec", name, "cat", "/proc/1/comm"); got != "docker-init" {
		t.Fatalf("容器内 PID 1 不是 init 进程：/proc/1/comm = %q", got)
	}

	// ---- Status ----
	status, err := driver.Status(ctx, state)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status.State != ContainerStateRunning {
		t.Fatalf("Status.State = %q, want %q", status.State, ContainerStateRunning)
	}

	// ---- Suspend（docker stop）：重复调用必须幂等 ----
	if err := driver.Suspend(ctx, state); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
	if err := driver.Suspend(ctx, state); err != nil {
		t.Fatalf("Suspend 第二次（幂等）: %v", err)
	}
	status, err = driver.Status(ctx, state)
	if err != nil {
		t.Fatalf("Status（Suspend 后）: %v", err)
	}
	// docker 的 stop 与进程自然退出在 inspect 上都呈现 exited，driver 映射成
	// ContainerStateExited；「已挂起」与「已退出」在 Status 上不可区分，
	// 宿主要区分得自己记状态（见 SUMMARY 的事实记录）。
	if status.State != ContainerStateExited {
		t.Fatalf("Suspend 后 Status.State = %q, want %q", status.State, ContainerStateExited)
	}
	// Suspend 之后容器仍在：文件系统保留是 Resume 的前提（driver 不带 --rm）。
	if got := dockerStdout(t, ctx, "ps", "-a", "--filter", "name="+name, "--format", "{{.Names}}"); got != name {
		t.Fatalf("Suspend 后容器应仍在（文件系统保留），docker ps -a 实际: %q", got)
	}

	// ---- Resume（docker start）：重复调用必须幂等 ----
	if err := driver.Resume(ctx, state); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if err := driver.Resume(ctx, state); err != nil {
		t.Fatalf("Resume 第二次（幂等）: %v", err)
	}
	status, err = driver.Status(ctx, state)
	if err != nil {
		t.Fatalf("Status（Resume 后）: %v", err)
	}
	if status.State != ContainerStateRunning {
		t.Fatalf("Resume 后 Status.State = %q, want %q", status.State, ContainerStateRunning)
	}

	// ---- Create 幂等：同名同 spec 复用同一个容器，且不得把它重启 ----
	startedBefore := dockerStdout(t, ctx, "inspect", "--format", "{{.State.StartedAt}}", name)
	stateAgain, err := driver.Create(ctx, spec)
	if err != nil {
		t.Fatalf("Create 重复调用（幂等）: %v", err)
	}
	if stateAgain != state {
		t.Fatalf("Create 重复调用返回的 driverState = %q, want %q", stateAgain, state)
	}
	if startedAfter := dockerStdout(t, ctx, "inspect", "--format", "{{.State.StartedAt}}", name); startedAfter != startedBefore {
		t.Fatalf("Create 重复调用不得重启容器：StartedAt %q → %q", startedBefore, startedAfter)
	}

	// ---- 同名不同 spec：必须报 AlreadyExists，且不得动到原容器 ----
	drift := spec
	drift.Command = []string{"sh", "-c", "echo drift"}
	if _, err := driver.Create(ctx, drift); err == nil {
		t.Fatal("同名不同 spec 必须报错")
	} else if code := CodeOf(err); code != ErrCodeAlreadyExists {
		t.Fatalf("同名不同 spec 的错误码 = %q, want %q（err: %v）", code, ErrCodeAlreadyExists, err)
	}

	// ---- 容器内无僵尸进程 ----
	if zombies := containerZombiePIDs(t, ctx, name); len(zombies) > 0 {
		t.Fatalf("容器内出现僵尸进程（Z 状态）: %v", zombies)
	}

	// ---- Destroy：销毁后宿主上不得有残留容器 ----
	if err := driver.Destroy(ctx, state); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if got := dockerStdout(t, ctx, "ps", "-a", "--filter", "name="+name, "--format", "{{.Names}}"); got != "" {
		t.Fatalf("Destroy 后仍有容器残留，docker ps -a 实际: %q", got)
	}
	// 重复 Destroy 必须吞掉 not_found（幂等）。
	if err := driver.Destroy(ctx, state); err != nil {
		t.Fatalf("Destroy 第二次（幂等）: %v", err)
	}
	// 容器已不存在时 Status 必须报 not_found。
	if _, err := driver.Status(ctx, state); err == nil {
		t.Fatal("容器已销毁，Status 必须报错")
	} else if code := CodeOf(err); code != ErrCodeNotFound {
		t.Fatalf("容器已销毁时 Status 的错误码 = %q, want %q（err: %v）", code, ErrCodeNotFound, err)
	}
	// 容器已不存在时 Suspend / Resume 必须报 not_found：幂等约定只覆盖「已处于目标状态」，
	// 只有 Destroy 吞 not_found（销毁这个动作本身可重放）。
	if err := driver.Suspend(ctx, state); err == nil {
		t.Fatal("容器已销毁，Suspend 必须报错")
	} else if code := CodeOf(err); code != ErrCodeNotFound {
		t.Fatalf("容器已销毁时 Suspend 的错误码 = %q, want %q（err: %v）", code, ErrCodeNotFound, err)
	}
	if err := driver.Resume(ctx, state); err == nil {
		t.Fatal("容器已销毁，Resume 必须报错")
	} else if code := CodeOf(err); code != ErrCodeNotFound {
		t.Fatalf("容器已销毁时 Resume 的错误码 = %q, want %q（err: %v）", code, ErrCodeNotFound, err)
	}
}

// requireDockerReachable 是环境门：docker CLI 或守护进程不可用时跳过并写明原因。
func requireDockerReachable(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skipf("docker CLI 不在 PATH：%v（跳过＝未验证，不等于通过）", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "version", "--format", "{{.Server.Version}}").CombinedOutput()
	if err != nil {
		t.Skipf("docker 守护进程不可达：%v %s（跳过＝未验证，不等于通过）", err, strings.TrimSpace(string(out)))
	}
}

// dockerOutput 跑一条 docker 命令，返回 stdout 与 stderr；错误原样交回调用方判断。
func dockerOutput(ctx context.Context, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()), err
}

// dockerStdout 跑一条必须成功的 docker 命令并返回 stdout；失败即用例失败。
func dockerStdout(t *testing.T, ctx context.Context, args ...string) string {
	t.Helper()
	stdout, stderr, err := dockerOutput(ctx, args...)
	if err != nil {
		t.Fatalf("docker %s：%v %s", strings.Join(args, " "), err, stderr)
	}
	return stdout
}

// containerZombiePIDs 列出容器内处于 Z 状态（僵尸）的进程号。
//
// 判据读容器自己的 /proc：/proc/<pid>/stat 的第二个字段是带括号的进程名，
// 状态字符在最后一个 ")" 之后——用最长匹配剥前缀，进程名里含 ") " 也不会读错。
func containerZombiePIDs(t *testing.T, ctx context.Context, name string) []string {
	t.Helper()
	const scan = `for f in /proc/[0-9]*/stat; do
  [ -r "$f" ] || continue
  line=$(cat "$f" 2>/dev/null) || continue
  rest=${line##*) }
  [ "${rest%% *}" = "Z" ] || continue
  pid=${f#/proc/}
  echo ${pid%/stat}
done`
	stdout, stderr, err := dockerOutput(ctx, "exec", name, "sh", "-c", scan)
	if err != nil {
		t.Fatalf("扫容器内僵尸进程：%v %s", err, stderr)
	}
	zombies := []string{}
	for _, line := range strings.Split(stdout, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			zombies = append(zombies, line)
		}
	}
	return zombies
}
