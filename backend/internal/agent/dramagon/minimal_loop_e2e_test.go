//go:build e2e

package dramagon

// 票面 TestDSHMinimalLoop 判据的 Go 形态落地（G-01-5）。
//
// 票 01-07 的 done 判据命令是：
//
//	go test -count=1 -v -tags e2e -run TestDSHMinimalLoop ./internal/agent/...
//
// 之前该命令解析到 0 个测试（对应文件从未创建），独立验收据此判 01-07 FAILED。
// 本文件补上同名入口。为什么同时存在 Node 形态（minimal_loop_e2e_test.mjs）：
// 事件翻译层的可注入断言面在 Node 侧（createDshAdapter 的 spawn 注入），Go 侧没有
// 等价注入点；「Go 拉起骨架」一段另有 basic.test.mjs 子进程用例与
// cloud_agent_run_config_wiring_test.go 覆盖。本文件用真实子进程补这条链的执行面。
//
// 环境门：YINGCE_DSH_E2E 未设置时，真实 dsh 子用例整体跳过（本机/CI 自动跳过；
// 本机 dsh 0.1.5-rc.2 headless 不认 --json，Node 22 下 launcher 静默空转，见票
// 01-07 报告）。但 SkeletonProtocolLoop 照常执行——用畸形 JSON 验证「拉起骨架 →
// 骨架应答 runtime_error」最小回路，不依赖 dsh，环境门未启用时本文件也有真断言在跑。
//
// 子进程纪律：context 到点取消即强杀进程树（Windows 走 taskkill /T，把骨架拉起的
// dsh 一起收），WaitDelay 保证管道不挂住 Wait，测试结束不留孤儿。

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

const dshE2ESkipReason = "需要 dsh ≥0.2.2-rc.5 + Node ≥24 + YINGCE_API_KEY；设 YINGCE_DSH_E2E=1 启用"

// runtimeEntrypoint 定位 node 可执行文件与同目录 runtime.mjs。定位顺序照
// internal/agent/runtime 的 probeRuntimeDir：环境变量 → 源码相对路径 → 工作目录。
func runtimeEntrypoint(t *testing.T) (string, string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skipf("node 不在 PATH: %v", err)
	}
	candidates := []string{os.Getenv("CANVAS_DRAMAGON_RUNTIME_DIR")}
	if _, thisFile, _, ok := runtime.Caller(0); ok {
		candidates = append(candidates, filepath.Dir(thisFile))
	}
	candidates = append(candidates, ".")
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		entry := filepath.Join(dir, "runtime.mjs")
		if info, err := os.Stat(entry); err == nil && !info.IsDir() {
			return node, entry
		}
	}
	t.Fatal("无法定位 runtime.mjs；设 CANVAS_DRAMAGON_RUNTIME_DIR")
	return "", ""
}

func kindOf(event map[string]any) string {
	if name, ok := event["event"].(string); ok {
		return name
	}
	return ""
}

func countKind(events []map[string]any, kind string) int {
	count := 0
	for _, event := range events {
		if kindOf(event) == kind {
			count++
		}
	}
	return count
}

func firstMessage(events []map[string]any, kind string) string {
	for _, event := range events {
		if kindOf(event) != kind {
			continue
		}
		if message, ok := event["message"].(string); ok {
			return message
		}
	}
	return ""
}

func kindsSummary(events []map[string]any) string {
	kinds := make([]string, 0, len(events))
	for _, event := range events {
		kinds = append(kinds, kindOf(event))
	}
	return strings.Join(kinds, ",")
}

// runRuntimeFeed 拉起真实骨架进程，喂一行请求，收集 stdout 的 JSONL 事件直到进程
// 退出。deadline 到点取消 context 并强杀进程树，用例以挂死失败，绝不无限等待。
func runRuntimeFeed(t *testing.T, node, entrypoint, requestLine string, envOverrides []string, deadline time.Duration) []map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	cmd := exec.CommandContext(ctx, node, entrypoint)
	cmd.Env = append(os.Environ(), envOverrides...)
	// context 取消在 Windows 上只杀直接子进程；骨架拉起的 dsh 要靠 taskkill /T 一起收。
	if runtime.GOOS == "windows" {
		cmd.Cancel = func() error {
			if cmd.Process == nil {
				return nil
			}
			return exec.Command("taskkill", "/pid", strconv.Itoa(cmd.Process.Pid), "/T", "/F").Run()
		}
	}
	cmd.WaitDelay = 5 * time.Second

	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		t.Fatalf("StdinPipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		t.Fatalf("StdoutPipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("拉起骨架进程: %v", err)
	}

	var waited bool
	wait := func() {
		if waited {
			return
		}
		waited = true
		cancel()
		_ = cmd.Wait()
	}
	t.Cleanup(wait)

	if _, err := stdin.Write([]byte(requestLine + "\n")); err != nil {
		t.Fatalf("写入请求: %v", err)
	}
	_ = stdin.Close()

	var events []map[string]any
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			wait()
			t.Fatalf("骨架 stdout 不是 JSONL: %v (line: %s)", err, line)
		}
		events = append(events, event)
	}
	if err := scanner.Err(); err != nil {
		wait()
		if ctx.Err() != nil {
			t.Fatalf("骨架 %v 内未给出终局事件（挂死），已强杀进程树", deadline)
		}
		t.Fatalf("读骨架 stdout: %v", err)
	}
	wait()
	return events
}

func TestDSHMinimalLoop(t *testing.T) {
	node, entrypoint := runtimeEntrypoint(t)
	const deadline = 60 * time.Second

	// 环境门未启用也有真断言：畸形 JSON 不依赖 dsh，验证「拉起骨架 → 骨架应答
	// runtime_error」的最小回路本身可用（被测对象就是同目录 runtime.mjs）。
	t.Run("SkeletonProtocolLoop", func(t *testing.T) {
		events := runRuntimeFeed(t, node, entrypoint, "{not json", nil, deadline)
		if countKind(events, "runtime_error") != 1 {
			t.Fatalf("期望恰好 1 个 runtime_error，实际: %s", kindsSummary(events))
		}
		if firstMessage(events, "runtime_error") == "" {
			t.Fatal("runtime_error 必须带 message")
		}
		if countKind(events, "settled") != 0 {
			t.Fatalf("协议错误路径不得回 settled: %s", kindsSummary(events))
		}
	})

	if os.Getenv("YINGCE_DSH_E2E") == "" {
		t.Skipf("真实 dsh 用例跳过: %s", dshE2ESkipReason)
		return
	}

	// 真实链路用例 1：骨架解析 adapter=dsh → dsh adapter spawn dsh → 事件回灌 → 终局。
	// 判据与 Node 形态一致：60s 内给出 settled 或 runtime_error（不挂死），两者不得
	// 同时出现；本机 Node 22 下 dsh launcher 空转会被 adapter 硬化转成 runtime_error。
	t.Run("RealDSHTerminalEvent", func(t *testing.T) {
		request := `{"adapter":"dsh","runtime":"dramagon","prompt":"用一句话说明你是谁"}`
		events := runRuntimeFeed(t, node, entrypoint, request, nil, deadline)
		settled, runtimeErr := countKind(events, "settled"), countKind(events, "runtime_error")
		if settled+runtimeErr == 0 {
			t.Fatalf("必须以 settled 或 runtime_error 收尾: %s", kindsSummary(events))
		}
		if settled > 0 && runtimeErr > 0 {
			t.Fatalf("settled 与 runtime_error 不得同时出现: %s", kindsSummary(events))
		}
		if runtimeErr > 0 && firstMessage(events, "runtime_error") == "" {
			t.Fatal("runtime_error 必须带 message")
		}
	})

	// 真实链路用例 2：dsh 不存在（子进程 PATH 置空 → 真实 ENOENT，假 spawn 覆盖不到）
	// → 骨架必须回 runtime_error 且含 spawn failed，绝不补 settled。
	t.Run("DSHMissingReportsSpawnFailed", func(t *testing.T) {
		request := `{"adapter":"dsh","runtime":"dramagon","prompt":"hi"}`
		events := runRuntimeFeed(t, node, entrypoint, request, []string{"PATH=", "PATHEXT="}, deadline)
		if countKind(events, "runtime_error") != 1 {
			t.Fatalf("期望恰好 1 个 runtime_error: %s", kindsSummary(events))
		}
		if message := firstMessage(events, "runtime_error"); !strings.Contains(message, "spawn failed") {
			t.Fatalf("runtime_error 应含 spawn failed，实际: %s", message)
		}
		if countKind(events, "settled") != 0 {
			t.Fatal("spawn 失败不得补 settled")
		}
	})
}
