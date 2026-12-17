package runtime

// Agent 运行时候选清单与 CLI 可用性判定。
//
// 两个清单必须分清：
//
//	runtimeRegistry（runtime.go）= 已实现、可被 resolveRuntime 解析的 runtime；
//	本文件的候选清单           = 管理员能配置的全部可选执行 Agent，含尚未接入的候选。
//
// 候选清单里的 CLI 型条目（codex / claude-code）没有对应实现，不得登记进 runtimeRegistry：
// 进注册表等于宣称「可被 Run 解析」，而 scripts/verify-team-mailbox-e2e.mjs 会按注册表
// key 真跑一次 runtime 切换——登记一个跑不通的 key 会把判据跑成假失败。
//
// CLI 可用性判定复用 Node 侧 adapters/dsh.mjs 的 probeDshVersion 同款语义：
// 跑一次 `<command> --version`、解析语义版本、与最低版本比较；「命令缺失 / 版本过低 /
// 输出解析不出版本」三种情形各自如实报出，不静默放行。探测有超时上限。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RuntimeType 区分内置执行体与适配 CLI。两者对管理员是两种不同的依赖形态：
// 内置执行体随服务部署，适配 CLI 依赖运行环境 PATH 上的外部命令。
type RuntimeType string

const (
	// RuntimeTypeBuiltin 是影策自带的执行体（随服务部署，无外部 CLI 依赖）。
	RuntimeTypeBuiltin RuntimeType = "builtin"
	// RuntimeTypeCLI 是通过适配器拉起外部 CLI 的执行体。
	RuntimeTypeCLI RuntimeType = "cli"
)

// RuntimeIntegration 表达候选执行体的接入状态。候选清单必须同时列出尚未接入的候选，
// 接入状态由这个字段表达，不靠「不列出」表达。
type RuntimeIntegration string

const (
	// RuntimeIntegrationReady 表示该执行体已接入生产路径，可被真正执行。
	RuntimeIntegrationReady RuntimeIntegration = "ready"
	// RuntimeIntegrationPending 表示该执行体只是候选：清单里有、也能配，
	// 但生产路径还没有对应实现，调用会明确报「未知 adapter」。
	RuntimeIntegrationPending RuntimeIntegration = "pending"
)

// RuntimeDescriptor 描述一个可选执行 Agent。
type RuntimeDescriptor struct {
	// Key 是执行 Agent 的标识，与 runtime 注册表的 key 同一命名空间。
	Key string `json:"key"`
	// DisplayName 是管理台展示名（不能把标识串直接当文案）。
	DisplayName string `json:"displayName"`
	// Type 是执行体类型：内置执行体或适配 CLI。
	Type RuntimeType `json:"type"`
	// Integration 是接入状态。
	Integration RuntimeIntegration `json:"integration"`
	// Entry 是内置执行体的入口文件；CLI 型为空。
	Entry string `json:"entry,omitempty"`
	// CLICommand 是适配 CLI 依赖的命令；内置执行体为空。
	CLICommand string `json:"cliCommand,omitempty"`
	// MinVersion 是该 CLI 适配要求的最低版本；为空表示不设版本门槛。
	MinVersion string `json:"minVersion,omitempty"`
	// AdapterKey 是 Node 侧 adapter 注册表的 key；内置执行体为空。
	AdapterKey string `json:"adapterKey,omitempty"`
	// Description 是管理台展示用的一句话说明。
	Description string `json:"description,omitempty"`
}

// runtimeDescriptors 是管理员可见的候选执行 Agent 全集。
//
// 清单 ≠ 已实现清单：codex / claude-code 是候选（Integration = pending），
// 用户要能在控制台里看到它们并知道它们还没接；接入状态由 Integration 字段表达。
var runtimeDescriptors = []RuntimeDescriptor{
	{
		Key:         "pi",
		DisplayName: "Pi",
		Type:        RuntimeTypeBuiltin,
		Integration: RuntimeIntegrationReady,
		Entry:       "agent-runtime.mjs",
		Description: "上游既有执行进程（agent-runtime.mjs）：随服务部署，**默认执行体**——请求未点名执行体时跑的就是它。",
	},
	{
		Key:         "dramagon",
		DisplayName: "Dramagon",
		Type:        RuntimeTypeBuiltin,
		Integration: RuntimeIntegrationReady,
		Entry:       "runtime.mjs",
		Description: "影策自研执行体：随服务部署的 Node 运行时，承载桥执行环与全部已接入适配器。",
	},
	{
		Key:         "dsh",
		DisplayName: "DSH",
		Type:        RuntimeTypeCLI,
		Integration: RuntimeIntegrationReady,
		CLICommand:  "dsh",
		MinVersion:  "0.2.2-rc.5",
		AdapterKey:  "dsh",
		Description: "DSH CLI：由 Dramagon 骨架的 dsh 适配器拉起，需要 PATH 上存在版本满足要求的 dsh。",
	},
	{
		Key:         "codex",
		DisplayName: "Codex",
		Type:        RuntimeTypeCLI,
		Integration: RuntimeIntegrationPending,
		CLICommand:  "codex",
		AdapterKey:  "codex",
		Description: "Codex CLI：候选执行体，适配器尚未接入生产路径。",
	},
	{
		Key:         "claude-code",
		DisplayName: "Claude Code",
		Type:        RuntimeTypeCLI,
		Integration: RuntimeIntegrationPending,
		CLICommand:  "claude-code",
		AdapterKey:  "claude-code",
		Description: "Claude Code CLI：候选执行体，适配器尚未接入生产路径。",
	},
}

// ListRuntimeDescriptors 返回全部可选执行 Agent 的候选清单（含尚未接入的候选）。
//
// 返回排序后的副本：内置执行体在前、CLI 型在后，各组按 key 升序；
// 调用方拿到的切片改不动包内状态。
func ListRuntimeDescriptors() []RuntimeDescriptor {
	result := make([]RuntimeDescriptor, len(runtimeDescriptors))
	copy(result, runtimeDescriptors)
	sort.SliceStable(result, func(left, right int) bool {
		if result[left].Type != result[right].Type {
			return result[left].Type == RuntimeTypeBuiltin
		}
		return result[left].Key < result[right].Key
	})
	return result
}

// RuntimeDescriptorByKey 按标识取候选描述；没有这一项时返回 false（不静默回退到默认执行体）。
func RuntimeDescriptorByKey(key string) (RuntimeDescriptor, bool) {
	trimmed := strings.TrimSpace(key)
	for _, descriptor := range runtimeDescriptors {
		if descriptor.Key == trimmed {
			return descriptor, true
		}
	}
	return RuntimeDescriptor{}, false
}

// CLIAvailabilityStatus 是 CLI 型执行体的可用性判定结果。
type CLIAvailabilityStatus string

const (
	// CLIAvailabilityAvailable 表示命令在 PATH 上且版本满足最低要求。
	CLIAvailabilityAvailable CLIAvailabilityStatus = "available"
	// CLIAvailabilityMissing 表示命令根本不在 PATH 上。
	CLIAvailabilityMissing CLIAvailabilityStatus = "cli_missing"
	// CLIAvailabilityVersionUnsupported 表示命令在，但版本过低或版本探测不出结果。
	CLIAvailabilityVersionUnsupported CLIAvailabilityStatus = "version_unsupported"
)

// CLIAvailability 是单次 CLI 探测的结果。
type CLIAvailability struct {
	// Status 是判定结果。
	Status CLIAvailabilityStatus `json:"status"`
	// Version 是探测到的版本号（探测不到时为空）。
	Version string `json:"version,omitempty"`
	// Reason 是可读原因（管理台直接展示）。
	Reason string `json:"reason"`
}

// ProbeOptions 是 CLI 探测的可调项；零值表示用默认超时与真实执行。
type ProbeOptions struct {
	// Timeout 是单次 `--version` 探测的超时上限；零值 = 默认值。
	Timeout time.Duration
	// RunVersion 执行一次版本探测；nil = 真实执行命令。测试用它注入假探测。
	RunVersion func(ctx context.Context, command string, timeout time.Duration) (string, error)
}

const (
	defaultCLIVersionProbeTimeout = 5 * time.Second
	minCLIVersionProbeTimeout     = 500 * time.Millisecond
	maxCLIVersionProbeTimeout     = 20 * time.Second
)

// cliVersionProbeTimeout 返回单次版本探测的超时上限。
// 上限本身是硬约束：CLI 探测不得拖慢清单接口。
func cliVersionProbeTimeout() time.Duration {
	raw := strings.TrimSpace(os.Getenv("CANVAS_AGENT_CLI_PROBE_TIMEOUT_MS"))
	if raw == "" {
		return defaultCLIVersionProbeTimeout
	}
	milliseconds, err := strconv.Atoi(raw)
	if err != nil {
		return defaultCLIVersionProbeTimeout
	}
	timeout := time.Duration(milliseconds) * time.Millisecond
	if timeout < minCLIVersionProbeTimeout {
		return minCLIVersionProbeTimeout
	}
	if timeout > maxCLIVersionProbeTimeout {
		return maxCLIVersionProbeTimeout
	}
	return timeout
}

// ProbeRuntimeCLI 判定一个 CLI 型执行体的实际可用性。
//
// 语义与 Node 侧 adapters/dsh.mjs 的 probeDshVersion 一致：
//   - 命令不在 PATH 上 → cli_missing；
//   - 版本低于最低要求 → version_unsupported（原因里写清实测版本与要求版本）；
//   - 输出解析不出语义版本 → version_unsupported（原因说明是「探测不到版本」而非「版本过低」）。
//
// 探测有超时上限：超时按「无法确认版本是否满足」如实报，不无限等待。
func ProbeRuntimeCLI(ctx context.Context, descriptor RuntimeDescriptor, opts ProbeOptions) CLIAvailability {
	command := strings.TrimSpace(descriptor.CLICommand)
	if command == "" {
		return CLIAvailability{
			Status: CLIAvailabilityVersionUnsupported,
			Reason: fmt.Sprintf("执行体 %s 没有声明 CLI 命令", descriptor.Key),
		}
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = cliVersionProbeTimeout()
	}
	runner := opts.RunVersion
	if runner == nil {
		runner = execCLIVersion
	}
	raw, err := runner(ctx, command, timeout)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return CLIAvailability{
				Status: CLIAvailabilityVersionUnsupported,
				Reason: fmt.Sprintf("%s --version 探测超时（%s），无法确认版本是否满足要求", command, timeout),
			}
		}
		if errors.Is(err, exec.ErrNotFound) {
			return CLIAvailability{
				Status: CLIAvailabilityMissing,
				Reason: fmt.Sprintf("%s 未安装：PATH 上找不到该命令", command),
			}
		}
		return CLIAvailability{
			Status: CLIAvailabilityVersionUnsupported,
			Reason: fmt.Sprintf("%s --version 无法执行：%v", command, err),
		}
	}
	version := ParseSemanticVersion(raw)
	if version == nil {
		return CLIAvailability{
			Status: CLIAvailabilityVersionUnsupported,
			Reason: fmt.Sprintf("%s --version 没有给出可解析的版本号", command),
		}
	}
	found := version.String()
	minimum := strings.TrimSpace(descriptor.MinVersion)
	if minimum != "" {
		required := ParseSemanticVersion(minimum)
		if required == nil {
			return CLIAvailability{
				Status:  CLIAvailabilityVersionUnsupported,
				Version: found,
				Reason:  fmt.Sprintf("执行体 %s 声明的最低版本 %q 无法解析", descriptor.Key, minimum),
			}
		}
		if CompareSemanticVersions(*version, *required) < 0 {
			return CLIAvailability{
				Status:  CLIAvailabilityVersionUnsupported,
				Version: found,
				Reason:  fmt.Sprintf("%s %s 低于本执行体要求的 %s", command, found, minimum),
			}
		}
	}
	return CLIAvailability{Status: CLIAvailabilityAvailable, Version: found}
}

// execCLIVersion 真实执行一次 `<command> --version` 并取标准输出。
func execCLIVersion(ctx context.Context, command string, timeout time.Duration) (string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, command, "--version")
	cmd.WaitDelay = time.Second
	output, err := cmd.Output()
	if err != nil {
		if probeCtx.Err() != nil {
			return "", fmt.Errorf("%w: %v", context.DeadlineExceeded, err)
		}
		return "", err
	}
	return string(output), nil
}

// ProbeRuntimeCLIs 并行探测清单里的 CLI 型执行体。
//
// 并行是为了让清单接口的耗时等于最慢的一次探测，而不是各 CLI 探测之和；
// 每个探测自身还有超时上限，单个 CLI 卡住不会让整个清单挂起。
// 返回值按描述符 key 索引；内置执行体没有 CLI，结果里没有它们的条目。
func ProbeRuntimeCLIs(ctx context.Context, descriptors []RuntimeDescriptor, opts ProbeOptions) map[string]CLIAvailability {
	results := map[string]CLIAvailability{}
	pending := make([]RuntimeDescriptor, 0, len(descriptors))
	for _, descriptor := range descriptors {
		if descriptor.Type == RuntimeTypeCLI {
			pending = append(pending, descriptor)
		}
	}
	if len(pending) == 0 {
		return results
	}
	var mutex sync.Mutex
	var wg sync.WaitGroup
	for _, descriptor := range pending {
		wg.Add(1)
		go func(item RuntimeDescriptor) {
			defer wg.Done()
			probed := ProbeRuntimeCLI(ctx, item, opts)
			mutex.Lock()
			results[item.Key] = probed
			mutex.Unlock()
		}(descriptor)
	}
	wg.Wait()
	return results
}

// SemanticVersion 是解析出的语义版本，语义与 Node 侧 adapters/dsh.mjs 的
// parseDshVersion 一致（含预发布标识）。
type SemanticVersion struct {
	Major      int
	Minor      int
	Patch      int
	Prerelease []string
}

// semanticVersionPattern 与 Node 侧 parseDshVersion 的正则同形：
// 取第一个 `major.minor.patch[-prerelease]` 片段。
var semanticVersionPattern = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?`)

// ParseSemanticVersion 从版本输出里取语义版本；取不到返回 nil。
func ParseSemanticVersion(text string) *SemanticVersion {
	matched := semanticVersionPattern.FindStringSubmatch(text)
	if matched == nil {
		return nil
	}
	major, _ := strconv.Atoi(matched[1])
	minor, _ := strconv.Atoi(matched[2])
	patch, _ := strconv.Atoi(matched[3])
	prerelease := []string{}
	if matched[4] != "" {
		prerelease = strings.Split(matched[4], ".")
	}
	return &SemanticVersion{Major: major, Minor: minor, Patch: patch, Prerelease: prerelease}
}

// String 还原版本号文本（预发布标识用 `-` 连接）。
func (v SemanticVersion) String() string {
	text := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if len(v.Prerelease) == 0 {
		return text
	}
	return text + "-" + strings.Join(v.Prerelease, ".")
}

// CompareSemanticVersions 按 semver 比较（含预发布：0.2.2-rc.5 < 0.2.2 < 0.2.3-alpha.1）。
// 与 Node 侧 compareDshVersions 同规则：正式版高于同版本号的任何预发布；
// 预发布之间按标识逐段比，数字标识优先级低于字母标识。
func CompareSemanticVersions(left SemanticVersion, right SemanticVersion) int {
	for _, pair := range [][2]int{{left.Major, right.Major}, {left.Minor, right.Minor}, {left.Patch, right.Patch}} {
		if pair[0] != pair[1] {
			if pair[0] < pair[1] {
				return -1
			}
			return 1
		}
	}
	if len(left.Prerelease) == 0 && len(right.Prerelease) == 0 {
		return 0
	}
	if len(left.Prerelease) == 0 {
		return 1
	}
	if len(right.Prerelease) == 0 {
		return -1
	}
	length := len(left.Prerelease)
	if len(right.Prerelease) > length {
		length = len(right.Prerelease)
	}
	for index := 0; index < length; index++ {
		if index >= len(left.Prerelease) {
			return -1
		}
		if index >= len(right.Prerelease) {
			return 1
		}
		a, b := left.Prerelease[index], right.Prerelease[index]
		numericA := isNumericIdentifier(a)
		numericB := isNumericIdentifier(b)
		if numericA && numericB {
			valueA, _ := strconv.Atoi(a)
			valueB, _ := strconv.Atoi(b)
			if valueA != valueB {
				if valueA < valueB {
					return -1
				}
				return 1
			}
			continue
		}
		if numericA != numericB {
			if numericA {
				return -1
			}
			return 1
		}
		if a != b {
			if a < b {
				return -1
			}
			return 1
		}
	}
	return 0
}

// isNumericIdentifier 判断预发布标识是否为纯数字（semver 规则）。
func isNumericIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}
