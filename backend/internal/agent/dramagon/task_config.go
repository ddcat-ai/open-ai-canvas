package dramagon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	agentruntime "yingce/backend/internal/agent/runtime"
)

// RunConfig 是任务级的执行配置：每任务可指定 runtime / Agent / 模型 / 工作空间。
// 四个字段全部可选——缺省即现状行为（走默认链路），不指定不改变任何既有语义。
type RunConfig struct {
	// Runtime 是运行时实现标识（dramagon / dsh…），经注册表解析。
	Runtime string `json:"runtime,omitempty"`
	// Agent 是 adapter 标识。
	Agent string `json:"agent,omitempty"`
	// Model 是该任务使用的模型；空表示沿用请求里的既有模型字段。
	Model string `json:"model,omitempty"`
	// Workspace 是工作空间标识；必须在白名单根下分配，不得是任意宿主路径。
	Workspace string `json:"workspace,omitempty"`
}

// Validate 校验配置：未知 runtime 报错（不静默回退）；workspace 必须在白名单根下。
func (c RunConfig) Validate(allowedWorkspaceRoots []string) error {
	if err := validateRuntime(c.Runtime); err != nil {
		return err
	}
	return validateWorkspace(c.Workspace, allowedWorkspaceRoots)
}

// IsZero 判断配置是否完全缺省（缺省=零行为变化）。
func (c RunConfig) IsZero() bool {
	return c.Runtime == "" && c.Agent == "" && c.Model == "" && c.Workspace == ""
}

// validateRuntime 让注册表判定 runtime 标识是否存在。字段缺省是合法状态（走既有
// 默认链路）；显式给空白字符串则是错误——注册表会把空白 trim 成空再回落到默认
// 实现，那正是「指定了 A 却跑了 B 且无人知道」的静默回退。
func validateRuntime(name string) error {
	if name == "" {
		return nil
	}
	key := strings.TrimSpace(name)
	if key == "" {
		return errors.New("run config runtime must not be blank; omit the field to keep the default runtime")
	}
	if err := runtimeRegistered(key); err != nil {
		return fmt.Errorf("run config runtime: %w", err)
	}
	return nil
}

// runtimeRegistered 经 runtime 注册表解析标识（D-16：按注册表解析，本包不按名字
// 分支）。注册表是 internal/agent/runtime 的包私有符号，唯一的既有解析入口是
// runtime.Run：它第一步就 resolveRuntime，随后申请进程名额——ctx 已取消时名额申请
// 立刻返回 ctx.Err()，所以这个探测走的是真实注册表，却不会占用进程名额、创建运行
// 目录或拉起 Node 进程。新登记的 runtime 自动通过，无需改本文件。
func runtimeRegistered(name string) error {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	noop := func(context.Context, map[string]json.RawMessage) (any, error) { return nil, nil }
	err := agentruntime.Run(ctx, agentruntime.ProcessRequest{Runtime: name}, agentruntime.Bridge{Model: noop, Tool: noop, Event: noop})
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	return err
}

// validateWorkspace 校验工作空间标识：它只能是白名单根下的相对名字，宿主路径一律
// 不接受（绝对路径、盘符、.. 逃逸、指向根外的符号链接）。
func validateWorkspace(workspace string, allowedRoots []string) error {
	name, err := workspaceRelativeName(workspace)
	if err != nil {
		return err
	}
	if name == "" {
		return nil
	}
	return workspaceWithinRoots(name, allowedRoots)
}

// workspaceRelativeName 把标识收敛成干净的相对名字；空字段返回空名字（缺省）。
func workspaceRelativeName(workspace string) (string, error) {
	if workspace == "" {
		return "", nil
	}
	if strings.TrimSpace(workspace) == "" {
		return "", errors.New("run config workspace must not be blank; omit the field to keep the default workspace")
	}
	if strings.ContainsRune(workspace, 0) {
		return "", fmt.Errorf("run config workspace %q contains a NUL byte", workspace)
	}
	// 绝对路径、盘符与根路径在分配前就拒绝：工作空间在白名单根下分配，不接受宿主路径。
	// Windows 上 filepath.IsAbs("/etc/passwd") 为 false，因此额外按前缀判定。
	if filepath.IsAbs(workspace) || filepath.VolumeName(workspace) != "" || strings.HasPrefix(workspace, "/") || strings.HasPrefix(workspace, `\`) {
		return "", fmt.Errorf("run config workspace %q must be a relative identifier under an allowed workspace root", workspace)
	}
	if hasParentSegment(workspace) {
		return "", fmt.Errorf("run config workspace %q must not contain %q segments", workspace, "..")
	}
	name := filepath.Clean(workspace)
	if name == "." || name == string(filepath.Separator) {
		return "", fmt.Errorf("run config workspace %q must name a directory inside an allowed workspace root", workspace)
	}
	return name, nil
}

// workspaceWithinRoots 要求名字落在至少一个白名单根之内：Clean + 前缀检查挡住
// 逃逸，已存在的符号链接一律拒绝（工作空间必须是根下的真实目录）。
func workspaceWithinRoots(name string, allowedRoots []string) error {
	roots := make([]string, 0, len(allowedRoots))
	for _, root := range allowedRoots {
		trimmed := strings.TrimSpace(root)
		if trimmed == "" {
			continue
		}
		if !filepath.IsAbs(trimmed) {
			return fmt.Errorf("allowed workspace root %q must be absolute", root)
		}
		roots = append(roots, filepath.Clean(trimmed))
	}
	if len(roots) == 0 {
		return errors.New("run config workspace requires an allowed workspace root; none is configured")
	}
	for _, root := range roots {
		candidate := filepath.Join(root, name)
		if !pathWithinRoot(root, candidate) {
			continue
		}
		if info, err := os.Lstat(candidate); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("run config workspace %q must be a real directory under an allowed root, not a symlink", name)
		}
		return nil
	}
	return fmt.Errorf("run config workspace %q is outside the allowed workspace roots", name)
}

// pathWithinRoot 用带分隔符的前缀判断包含关系，避免 /a/b 命中 /a/bc。
func pathWithinRoot(root, candidate string) bool {
	prefix := strings.TrimRight(root, string(filepath.Separator)) + string(filepath.Separator)
	return strings.HasPrefix(candidate, prefix)
}

// hasParentSegment 按两种分隔符切分后查 ".."：Linux 上反斜杠是合法文件名字符，
// 但在这里按分隔符处理只会更严格，不会放宽逃逸判定。
func hasParentSegment(value string) bool {
	for _, segment := range strings.FieldsFunc(value, func(r rune) bool { return r == '/' || r == '\\' }) {
		if segment == ".." {
			return true
		}
	}
	return false
}
