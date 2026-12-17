package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeRuntime 用一个假的 runtime.mjs 替换真实 Dramagon 运行时，只验证 Go 侧的进程与输出处理。
func fakeRuntime(t *testing.T, script string) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "runtime.mjs"), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CANVAS_DRAMAGON_RUNTIME_DIR", dir)
	t.Setenv("YINGCE_AGENT_TEMP_DIR", filepath.Join(t.TempDir(), "runs"))
}

func TestSetProcessLimitDoesNotStopActiveWork(t *testing.T) {
	t.Cleanup(func() { SetProcessLimit(defaultAgentProcessLimit) })
	release, err := acquireAgentProcess(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	active, limit := SetProcessLimit(1)
	if active != 1 || limit != 1 {
		t.Fatalf("active=%d limit=%d, want active 1 and limit 1", active, limit)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := acquireAgentProcess(ctx); err == nil {
		t.Fatal("lowered limit still admitted another process")
	}
	release()
	SetProcessLimit(defaultAgentProcessLimit)
}

func TestProcessQueueIsBoundedAndCancellationReleasesWaiter(t *testing.T) {
	t.Setenv("YINGCE_AGENT_MAX_QUEUE", "1")
	SetProcessLimit(1)
	t.Cleanup(func() { SetProcessLimit(defaultAgentProcessLimit) })
	release, err := acquireAgentProcess(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	waited := make(chan error, 1)
	go func() {
		permit, err := acquireAgentProcess(ctx)
		if permit != nil {
			permit()
		}
		waited <- err
	}()
	deadline := time.Now().Add(time.Second)
	for {
		processGate.mu.Lock()
		waiting := processGate.waiting
		processGate.mu.Unlock()
		if waiting == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("first waiter did not enter the queue")
		}
		time.Sleep(time.Millisecond)
	}
	if permit, err := acquireAgentProcess(context.Background()); err == nil || !strings.Contains(err.Error(), "queue is full") {
		if permit != nil {
			permit()
		}
		t.Fatalf("full queue accepted another request: %v", err)
	}
	cancel()
	if err := <-waited; err != context.Canceled {
		t.Fatalf("queued cancellation returned %v", err)
	}
	processGate.mu.Lock()
	waiting := processGate.waiting
	processGate.mu.Unlock()
	if waiting != 0 {
		t.Fatalf("cancelled request leaked a queue slot: %d", waiting)
	}
}

func TestProcessDeploymentCapBoundsConfiguredConcurrency(t *testing.T) {
	t.Setenv("YINGCE_AGENT_SESSION_CAP", "2")
	t.Setenv("CANVAS_AGENT_MAX_PROCESSES", "30")
	gate := newAgentProcessGate()
	if gate.limit != 2 || gate.hardCap != 2 {
		t.Fatalf("deployment cap was ignored: limit=%d cap=%d", gate.limit, gate.hardCap)
	}
}

func noopBridge() Bridge {
	handler := func(context.Context, map[string]json.RawMessage) (any, error) { return map[string]any{"ok": true}, nil }
	return Bridge{Model: handler, Tool: handler, Event: handler}
}

// 回归：Wait 早于读完 stdout 时，大量输出后正常退出会被判成
// "read |0: file already closed"。
func TestRunDrainsStdoutBeforeWait(t *testing.T) {
	fakeRuntime(t, `
const line = JSON.stringify({ event: "progress", pad: "x".repeat(2048) }) + "\n";
for (let i = 0; i < 2000; i++) process.stdout.write(line);
process.stdout.write(JSON.stringify({ event: "settled" }) + "\n");
`)
	for i := 0; i < 5; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err := Run(ctx, ProcessRequest{Runtime: "dramagon", Model: json.RawMessage(`{"id":"m"}`)}, noopBridge())
		cancel()
		if err != nil {
			t.Fatalf("attempt %d: normal exit reported as failure: %v", i, err)
		}
	}
}

// runtime_error 之后仍要读到 EOF，并把该错误作为运行结果返回。
func TestRunReportsRuntimeErrorAfterDrainingOutput(t *testing.T) {
	fakeRuntime(t, `
process.stdout.write(JSON.stringify({ event: "runtime_error", message: "boom" }) + "\n");
const line = JSON.stringify({ event: "progress", pad: "x".repeat(2048) }) + "\n";
for (let i = 0; i < 500; i++) process.stdout.write(line);
process.exitCode = 1;
`)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := Run(ctx, ProcessRequest{Runtime: "dramagon", Model: json.RawMessage(`{"id":"m"}`)}, noopBridge())
	if err == nil || err.Error() != "boom" {
		t.Fatalf("want runtime_error message, got %v", err)
	}
}

func TestRunRequiresSettledBeforeEOF(t *testing.T) {
	for _, script := range []string{
		`for await (const chunk of process.stdin) {}`,
		`console.log('{"event":"progress"}'); process.exitCode = 7;`,
	} {
		fakeRuntime(t, script)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := Run(ctx, ProcessRequest{Runtime: "dramagon"}, noopBridge())
		cancel()
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("exit without settled: got %v", err)
		}
	}
}

// 子进程只能拿到白名单环境变量，拿不到数据库连接等密钥。
func TestRunDoesNotLeakBackendEnvironment(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://secret")
	fakeRuntime(t, `
if (process.env.DATABASE_URL) {
  process.stdout.write(JSON.stringify({ event: "runtime_error", message: "leaked" }) + "\n");
  process.exitCode = 1;
} else {
  process.stdout.write(JSON.stringify({ event: "settled" }) + "\n");
}
`)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := Run(ctx, ProcessRequest{Runtime: "dramagon", Model: json.RawMessage(`{"id":"m"}`)}, noopBridge()); err != nil {
		if strings.Contains(err.Error(), "leaked") {
			t.Fatal("backend environment leaked into the Agent runtime")
		}
		t.Fatal(err)
	}
}

// fakeRuntimeEntry 写一个假的 runtime 入口：脚本把子进程环境 dump 到指定文件，
// 再发一条 settled 让宿主判成功。入口文件名可指定（注册表的第二个 key 指向
// 另一个文件，不能是同一个入口改名）。
func fakeRuntimeEntry(t *testing.T, entry string, script string) string {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, entry), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CANVAS_DRAMAGON_RUNTIME_DIR", dir)
	t.Setenv("YINGCE_AGENT_TEMP_DIR", filepath.Join(t.TempDir(), "runs"))
	return dir
}

// 注册表必须登记第二个可解析的 runtime key，且它指向**真的另一种执行形态**：
// 另一个入口文件，不是同一个入口换名字（判据脚本明文拒绝这种冒充切换）。
func TestAgentRuntimeRegistryHasSecondKey(t *testing.T) {
	if len(runtimeRegistry) < 2 {
		t.Fatalf("runtime 注册表只有 %d 个 key：%v", len(runtimeRegistry), runtimeRegistry)
	}
	dramagon, err := resolveRuntime("dramagon")
	if err != nil {
		t.Fatalf("resolveRuntime(dramagon): %v", err)
	}
	dsh, err := resolveRuntime(DSHRuntimeKey)
	if err != nil {
		t.Fatalf("resolveRuntime(%s): %v", DSHRuntimeKey, err)
	}
	if dsh.entry == dramagon.entry {
		t.Fatalf("第二个 runtime 复用了同一个入口文件 %q：那是「同一 runtime 换 adapter」冒充切换", dsh.entry)
	}
	if dsh.entry != "runtime-dsh.mjs" {
		t.Fatalf("第二个 runtime 的入口 = %q，want runtime-dsh.mjs", dsh.entry)
	}
	// 入口文件必须真实存在：注册成功却拉不起文件是最难查的失败形态。
	dir, err := dsh.resolve()
	if err != nil {
		t.Fatalf("解析 DSH runtime 目录: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, dsh.entry)); err != nil {
		t.Fatalf("第二个 runtime 的入口文件不存在: %v", err)
	}
	// 未知标识仍然明确报错，不静默回退到默认实现。
	if _, err := resolveRuntime("nope"); err == nil {
		t.Fatal("未知 runtime 必须报错，不能静默回退")
	}
}

// DSH 形态的运行期事实经进程环境注入子进程，且子进程拿不到宿主环境的无关变量；
// 请求结构体里不出现 API Key 字段（密钥只走进程环境）。
func TestAgentRuntimeInjectsDshEnvWithoutHostEnv(t *testing.T) {
	dump := filepath.Join(t.TempDir(), "env.json")
	fakeRuntimeEntry(t, "runtime-dsh.mjs", `
import { writeFileSync } from "node:fs";
writeFileSync(`+strconv.Quote(dump)+`, JSON.stringify(process.env));
process.stdout.write(JSON.stringify({ event: "settled" }) + "\n");
`)
	t.Setenv("DATABASE_URL", "postgres://secret")
	t.Setenv("CANVAS_ADMIN_TOKEN", "host-secret")

	facts := &DSHRuntimeFacts{
		BackendOrigin:   "http://127.0.0.1:8080",
		SystemChannelID: "CHANNEL_000001",
		SystemModelID:   "glm-5",
		MCPBridgeCmd:    "/usr/local/bin/mcp-stdio",
		MCPBridgeArgs:   "",
		UserID:          "user-1",
		RunID:           "run-1",
	}
	request := ProcessRequest{Runtime: DSHRuntimeKey, DSH: facts}
	// 请求 JSON 里既不出现明文密钥，也不出现任何 API Key 字段。
	payload, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(payload)), "apikey") {
		t.Fatalf("请求 JSON 出现了 API Key 字段: %s", payload)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := RunWithSecrets(ctx, request, noopBridge(), RunSecrets{APIKey: "yck-plaintext"}); err != nil {
		t.Fatalf("DSH 形态运行失败: %v", err)
	}
	raw, err := os.ReadFile(dump)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("子进程环境 dump 不是 JSON 对象: %v", err)
	}
	expected := map[string]string{
		"YINGCE_BACKEND_ORIGIN":    "http://127.0.0.1:8080",
		"YINGCE_SYSTEM_CHANNEL_ID": "CHANNEL_000001",
		"YINGCE_SYSTEM_MODEL_ID":   "glm-5",
		"YINGCE_API_KEY":           "yck-plaintext",
		"YINGCE_MCP_BRIDGE_CMD":    "/usr/local/bin/mcp-stdio",
		"YINGCE_MCP_USER_ID":       "user-1",
		"YINGCE_MCP_RUN_ID":        "run-1",
	}
	for name, want := range expected {
		if env[name] != want {
			t.Fatalf("子进程环境 %s = %q，want %q", name, env[name], want)
		}
	}
	// 宿主环境的无关变量不得进子进程。
	for _, name := range []string{"DATABASE_URL", "CANVAS_ADMIN_TOKEN"} {
		if _, ok := env[name]; ok {
			t.Fatalf("宿主环境变量 %s 泄漏进了子进程", name)
		}
	}
}

// 默认执行体是上游既有行为的锚点：请求未点名执行体时上游跑的就是 pi。
// 把它改成 dramagon 这条断言立刻红——默认执行体不许在没有产品决定时被悄悄换掉。
func TestAgentRuntimeDefault(t *testing.T) {
	if got := DefaultRuntime(); got != "pi" {
		t.Fatalf("默认执行体是 %q，必须是 pi（上游既有行为：请求未点名执行体时跑的就是 pi）", got)
	}
	// 对外读口与解析路径必须同源：空标识解析到的就是默认执行体。
	kind, err := resolveRuntime("")
	if err != nil {
		t.Fatalf("resolveRuntime(\"\"): %v", err)
	}
	if kind.entry != runtimeRegistry[DefaultRuntime()].entry {
		t.Fatalf("空标识解析到 %q，与默认执行体 %q 不是同一个实现", kind.entry, DefaultRuntime())
	}
}
