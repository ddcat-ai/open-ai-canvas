package runtime

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestAgentRuntimeRegistryListsBuiltinAndPendingCandidates 断言候选清单同时包含
// 内置执行体与 CLI 型候选，且尚未接入的候选也在清单里（接入状态由字段表达，
// 不靠「不列出」表达）。
func TestAgentRuntimeRegistryListsBuiltinAndPendingCandidates(t *testing.T) {
	descriptors := ListRuntimeDescriptors()
	byKey := map[string]RuntimeDescriptor{}
	for _, descriptor := range descriptors {
		if _, exists := byKey[descriptor.Key]; exists {
			t.Fatalf("候选清单里出现重复 key %q", descriptor.Key)
		}
		byKey[descriptor.Key] = descriptor
	}
	builtin, ok := byKey["dramagon"]
	if !ok {
		t.Fatal("候选清单缺少内置执行体 dramagon")
	}
	if builtin.Type != RuntimeTypeBuiltin {
		t.Fatalf("dramagon.Type = %q, want builtin", builtin.Type)
	}
	if builtin.Integration != RuntimeIntegrationReady {
		t.Fatalf("dramagon.Integration = %q, want ready", builtin.Integration)
	}
	if builtin.CLICommand != "" {
		t.Fatalf("内置执行体不应依赖外部 CLI：%q", builtin.CLICommand)
	}
	for _, key := range []string{"dsh", "codex", "claude-code"} {
		descriptor, exists := byKey[key]
		if !exists {
			t.Fatalf("候选清单缺少 CLI 型候选 %q", key)
		}
		if descriptor.Type != RuntimeTypeCLI {
			t.Fatalf("%s.Type = %q, want cli", key, descriptor.Type)
		}
		if descriptor.CLICommand == "" {
			t.Fatalf("%s 没有声明依赖的 CLI 命令", key)
		}
	}
	pending := 0
	for _, descriptor := range descriptors {
		if descriptor.Integration == RuntimeIntegrationPending {
			pending++
		}
	}
	if pending == 0 {
		t.Fatal("候选清单里没有任何未接入候选，接入状态无法被字段表达")
	}
	// 内置执行体排在 CLI 型之前：清单按「内置 / CLI」分组呈现。
	for index := 1; index < len(descriptors); index++ {
		if descriptors[index-1].Type == RuntimeTypeCLI && descriptors[index].Type == RuntimeTypeBuiltin {
			t.Fatal("候选清单没有把内置执行体排在 CLI 型之前")
		}
	}
}

// TestAgentRuntimeRegistryPendingCandidatesAreNotResolvableRuntimes 断言候选清单与
// 可解析的 runtime 注册表各守其位：
//   - 已接入的执行体（内置或 CLI 型）必须能被 resolveRuntime 解析：CLI 型接入生产
//     路径后有**自己的入口**（DSH 执行体就是注册表里的第二个 key），选中即切到那个
//     执行形态；
//   - 尚未接入的候选不能登记进注册表——登记进去等于宣称「可被 Run 解析」，
//     而 scripts/verify-team-mailbox-e2e.mjs 会按注册表 key 真跑一次 runtime 切换。
func TestAgentRuntimeRegistryPendingCandidatesAreNotResolvableRuntimes(t *testing.T) {
	for _, descriptor := range ListRuntimeDescriptors() {
		_, err := resolveRuntime(descriptor.Key)
		if descriptor.Integration != RuntimeIntegrationReady {
			if err == nil {
				t.Fatalf("未接入的候选 %q 不应出现在可解析的 runtime 注册表里", descriptor.Key)
			}
			continue
		}
		if err != nil {
			t.Fatalf("已接入的执行体 %q 解析失败：%v", descriptor.Key, err)
		}
	}
	for key := range runtimeRegistry {
		descriptor, ok := RuntimeDescriptorByKey(key)
		if !ok {
			t.Fatalf("runtime 注册表里的 %q 没有对应的候选描述", key)
		}
		if descriptor.Integration != RuntimeIntegrationReady {
			t.Fatalf("runtime 注册表里的 %q 尚未接入生产路径", key)
		}
	}
}

// TestAgentRuntimeRegistryNodeAdapterFilesMatchIntegrationStatus 断言接入状态与
// Node 侧适配器实现同形：已接入的 CLI 型必须有对应 adapter 模块，未接入的候选不能有。
func TestAgentRuntimeRegistryNodeAdapterFilesMatchIntegrationStatus(t *testing.T) {
	adapters := filepath.Join("..", "dramagon", "adapters")
	for _, descriptor := range ListRuntimeDescriptors() {
		if descriptor.Type != RuntimeTypeCLI || descriptor.AdapterKey == "" {
			continue
		}
		_, err := os.Stat(filepath.Join(adapters, descriptor.AdapterKey+".mjs"))
		switch descriptor.Integration {
		case RuntimeIntegrationReady:
			if err != nil {
				t.Fatalf("已接入执行体 %q 缺少 Node 侧适配器实现：%v", descriptor.Key, err)
			}
		case RuntimeIntegrationPending:
			if err == nil {
				t.Fatalf("未接入候选 %q 已经有 Node 侧适配器实现，接入状态字段过期了", descriptor.Key)
			}
		}
	}
}

// TestAgentRuntimeRegistryProbeCLIVersionSemantics 断言 CLI 探测与 Node 侧
// probeDshVersion 同款语义：缺失 / 版本过低 / 版本不可解析各自如实报出。
func TestAgentRuntimeRegistryProbeCLIVersionSemantics(t *testing.T) {
	descriptor := RuntimeDescriptor{Key: "dsh", Type: RuntimeTypeCLI, CLICommand: "dsh", MinVersion: "0.2.2-rc.5"}
	cases := []struct {
		name       string
		runner     func(ctx context.Context, command string, timeout time.Duration) (string, error)
		wantStatus CLIAvailabilityStatus
		wantReason string
	}{
		{
			name: "命令缺失",
			runner: func(ctx context.Context, command string, timeout time.Duration) (string, error) {
				return "", exec.ErrNotFound
			},
			wantStatus: CLIAvailabilityMissing,
			wantReason: "未安装",
		},
		{
			name: "版本过低",
			runner: func(ctx context.Context, command string, timeout time.Duration) (string, error) {
				return "dsh 0.1.5-rc.1\n", nil
			},
			wantStatus: CLIAvailabilityVersionUnsupported,
			wantReason: "0.1.5-rc.1",
		},
		{
			name: "版本不可解析",
			runner: func(ctx context.Context, command string, timeout time.Duration) (string, error) {
				return "unknown build\n", nil
			},
			wantStatus: CLIAvailabilityVersionUnsupported,
			wantReason: "没有给出可解析的版本号",
		},
		{
			name: "探测超时",
			runner: func(ctx context.Context, command string, timeout time.Duration) (string, error) {
				return "", context.DeadlineExceeded
			},
			wantStatus: CLIAvailabilityVersionUnsupported,
			wantReason: "超时",
		},
		{
			name: "版本满足",
			runner: func(ctx context.Context, command string, timeout time.Duration) (string, error) {
				return "dsh 0.2.2-rc.5 (abcdef)\n", nil
			},
			wantStatus: CLIAvailabilityAvailable,
			wantReason: "",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			probed := ProbeRuntimeCLI(context.Background(), descriptor, ProbeOptions{RunVersion: testCase.runner})
			if probed.Status != testCase.wantStatus {
				t.Fatalf("status = %q, want %q（reason=%q）", probed.Status, testCase.wantStatus, probed.Reason)
			}
			if probed.Status != CLIAvailabilityAvailable && probed.Reason == "" {
				t.Fatal("不可用的判定结果必须带可读原因")
			}
			if testCase.wantReason != "" && !strings.Contains(probed.Reason, testCase.wantReason) {
				t.Fatalf("reason = %q, want 包含 %q", probed.Reason, testCase.wantReason)
			}
		})
	}
}

// TestAgentRuntimeRegistryProbeReportsMissingCommandForRealRunner 断言真实执行路径
// 对「命令不在 PATH 上」如实报 cli_missing，而不是报成版本问题。
func TestAgentRuntimeRegistryProbeReportsMissingCommandForRealRunner(t *testing.T) {
	descriptor := RuntimeDescriptor{Key: "missing", Type: RuntimeTypeCLI, CLICommand: "yingce-agent-cli-that-does-not-exist", MinVersion: "1.0.0"}
	probed := ProbeRuntimeCLI(context.Background(), descriptor, ProbeOptions{Timeout: 2 * time.Second})
	if probed.Status != CLIAvailabilityMissing {
		t.Fatalf("status = %q, want %q（reason=%q）", probed.Status, CLIAvailabilityMissing, probed.Reason)
	}
}

// TestAgentRuntimeRegistryProbeCLIsRunsInParallel 断言多个 CLI 探测并行执行：
// 清单接口的耗时取决于最慢的一次探测，而不是各次探测之和。
func TestAgentRuntimeRegistryProbeCLIsRunsInParallel(t *testing.T) {
	descriptors := []RuntimeDescriptor{
		{Key: "a", Type: RuntimeTypeCLI, CLICommand: "a"},
		{Key: "b", Type: RuntimeTypeCLI, CLICommand: "b"},
		{Key: "c", Type: RuntimeTypeCLI, CLICommand: "c"},
		{Key: "builtin", Type: RuntimeTypeBuiltin},
	}
	started := time.Now()
	results := ProbeRuntimeCLIs(context.Background(), descriptors, ProbeOptions{
		Timeout: 2 * time.Second,
		RunVersion: func(ctx context.Context, command string, timeout time.Duration) (string, error) {
			time.Sleep(300 * time.Millisecond)
			return "1.0.0", nil
		},
	})
	elapsed := time.Since(started)
	if elapsed > 800*time.Millisecond {
		t.Fatalf("并行探测耗时 %s，疑似串行执行", elapsed)
	}
	if len(results) != 3 {
		t.Fatalf("探测结果条数 = %d, want 3（内置执行体不参与 CLI 探测）", len(results))
	}
	for _, key := range []string{"a", "b", "c"} {
		if results[key].Status != CLIAvailabilityAvailable {
			t.Fatalf("%s 探测结果 = %q, want available", key, results[key].Status)
		}
	}
}

// TestAgentRuntimeRegistrySemanticVersionComparison 断言版本比较与 Node 侧
// compareDshVersions 同规则（含预发布）。
func TestAgentRuntimeRegistrySemanticVersionComparison(t *testing.T) {
	cases := []struct {
		left  string
		right string
		want  int
	}{
		{"0.2.2-rc.5", "0.2.2", -1},
		{"0.2.2", "0.2.2-rc.5", 1},
		{"0.2.2", "0.2.3-alpha.1", -1},
		{"0.2.2-rc.5", "0.2.2-rc.5", 0},
		{"1.0.0", "1.0.0", 0},
		{"0.2.10", "0.2.9", 1},
		{"0.3.0-alpha.1", "0.3.0-alpha.2", -1},
		{"0.3.0-alpha.beta", "0.3.0-alpha.1", 1},
	}
	for _, testCase := range cases {
		left := ParseSemanticVersion(testCase.left)
		right := ParseSemanticVersion(testCase.right)
		if left == nil || right == nil {
			t.Fatalf("版本解析失败：%q / %q", testCase.left, testCase.right)
		}
		if got := CompareSemanticVersions(*left, *right); got != testCase.want {
			t.Fatalf("CompareSemanticVersions(%q, %q) = %d, want %d", testCase.left, testCase.right, got, testCase.want)
		}
	}
	if ParseSemanticVersion("not-a-version") != nil {
		t.Fatal("不可解析的版本输出不应解析出版本号")
	}
}
