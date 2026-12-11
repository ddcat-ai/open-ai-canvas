package app

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/agent/dramagon"
)

// 本组用例只校验任务级配置解析，不触碰数据库、进程或模型：Service 用零值构造即可。

func TestRunConfigResolveDefaultsToZeroConfig(t *testing.T) {
	service := &Service{dataDir: t.TempDir()}
	config, err := service.ResolveRunConfig(CloudAgentRunConfig{})
	if err != nil {
		t.Fatalf("ResolveRunConfig(空配置) error = %v, want nil", err)
	}
	if !config.IsZero() {
		t.Fatalf("ResolveRunConfig(空配置) = %+v, want 零值配置（缺省=零行为变化）", config)
	}
}

func TestRunConfigResolveKeepsRegisteredRuntimes(t *testing.T) {
	service := &Service{dataDir: t.TempDir()}
	// 这个名字必须真的登记在 internal/agent/runtime 的 runtimeRegistry 里；
	// 若实现把未知 runtime 静默回退成默认，本用例仍会通过，因此由
	// TestRunConfigResolveRejectsUnknownRuntime 承担反例判定。
	for _, name := range []string{"dramagon"} {
		config, err := service.ResolveRunConfig(CloudAgentRunConfig{Runtime: name})
		if err != nil {
			t.Fatalf("ResolveRunConfig(runtime=%q) error = %v, want nil", name, err)
		}
		if config.Runtime != name {
			t.Fatalf("ResolveRunConfig(runtime=%q).Runtime = %q, want 原样保留", name, config.Runtime)
		}
		if config.IsZero() {
			t.Fatalf("ResolveRunConfig(runtime=%q) = %+v, want 非零配置", name, config)
		}
	}
}

func TestRunConfigResolveRejectsUnknownRuntime(t *testing.T) {
	service := &Service{dataDir: t.TempDir()}
	config, err := service.ResolveRunConfig(CloudAgentRunConfig{Runtime: "nonexistent-runtime"})
	if err == nil {
		t.Fatal("ResolveRunConfig(未知 runtime) error = nil, want 明确错误（不静默回退到默认）")
	}
	message := err.Error()
	if !strings.Contains(message, "nonexistent-runtime") || !strings.Contains(message, "unknown") {
		t.Fatalf("未知 runtime 的错误信息 = %q, want 同时含 runtime 名与 unknown", message)
	}
	if strings.Contains(message, "workspace") {
		t.Fatalf("未知 runtime 的错误信息 = %q, 不应与 workspace 越界混淆", message)
	}
	if !config.IsZero() {
		t.Fatalf("未知 runtime 必须返回零值配置（证明不静默回退），got %+v", config)
	}
}

func TestRunConfigResolveRejectsBlankRuntime(t *testing.T) {
	service := &Service{dataDir: t.TempDir()}
	config, err := service.ResolveRunConfig(CloudAgentRunConfig{Runtime: "   "})
	if err == nil {
		t.Fatal("ResolveRunConfig(空白 runtime) error = nil, want 错误（空白会被注册表回落到默认实现）")
	}
	if !config.IsZero() {
		t.Fatalf("空白 runtime 必须返回零值配置，got %+v", config)
	}
}

func TestRunConfigResolveWorkspaceWhitelist(t *testing.T) {
	dataDir := t.TempDir()
	service := &Service{dataDir: dataDir}
	roots := service.agentWorkspaceRoots()
	if len(roots) != 1 {
		t.Fatalf("agentWorkspaceRoots() = %v, want 恰好一个白名单根", roots)
	}
	allowed := []string{"proj-a", "nested/proj-b"}
	for _, workspace := range allowed {
		config, err := service.ResolveRunConfig(CloudAgentRunConfig{Workspace: workspace})
		if err != nil {
			t.Fatalf("ResolveRunConfig(workspace=%q) error = %v, want nil（白名单根内的相对路径）", workspace, err)
		}
		if config.Workspace != workspace {
			t.Fatalf("ResolveRunConfig(workspace=%q).Workspace = %q, want 原样保留", workspace, config.Workspace)
		}
	}
	// 反例：实现若不校验 ".." 逃逸或不拒绝宿主绝对路径，下面每一项都会通过。
	rejected := []string{
		"../escape",
		`..\escape`,
		"nested/../../escape",
		"/etc/passwd",
		filepath.Join(dataDir, "elsewhere"),
		filepath.Join(roots[0], "proj-a"),
		".",
	}
	for _, workspace := range rejected {
		config, err := service.ResolveRunConfig(CloudAgentRunConfig{Workspace: workspace})
		if err == nil {
			t.Fatalf("ResolveRunConfig(workspace=%q) error = nil, want 拒绝（白名单外或逃逸）", workspace)
		}
		if !strings.Contains(err.Error(), "workspace") {
			t.Fatalf("workspace 越界的错误信息 = %q, 应能看出是 workspace 问题", err.Error())
		}
		if !config.IsZero() {
			t.Fatalf("workspace 被拒时必须返回零值配置，got %+v", config)
		}
	}
}

func TestRunConfigResolveRequiresWorkspaceRoot(t *testing.T) {
	service := &Service{}
	config, err := service.ResolveRunConfig(CloudAgentRunConfig{Workspace: "proj-a"})
	if err == nil {
		t.Fatal("无数据目录（无白名单根）时 workspace 必须被拒绝，不得开放任意宿主路径")
	}
	if !config.IsZero() {
		t.Fatalf("workspace 被拒时必须返回零值配置，got %+v", config)
	}
	if _, err := service.ResolveRunConfig(CloudAgentRunConfig{}); err != nil {
		t.Fatalf("无白名单根时缺省配置仍应通过，error = %v", err)
	}
}

func TestRunConfigResolveKeepsFieldsIndependent(t *testing.T) {
	service := &Service{dataDir: t.TempDir()}
	config, err := service.ResolveRunConfig(CloudAgentRunConfig{Model: "model-x"})
	if err != nil {
		t.Fatalf("ResolveRunConfig(仅 model) error = %v, want nil", err)
	}
	if config.IsZero() {
		t.Fatalf("ResolveRunConfig(仅 model) = %+v, want 非零配置", config)
	}
	if config.Model != "model-x" {
		t.Fatalf("Model = %q, want model-x", config.Model)
	}
	if config.Runtime != "" || config.Agent != "" || config.Workspace != "" {
		t.Fatalf("字段必须独立：got runtime=%q agent=%q workspace=%q, want 全空", config.Runtime, config.Agent, config.Workspace)
	}
}

func TestRunConfigResolveMatchesValidate(t *testing.T) {
	service := &Service{dataDir: t.TempDir()}
	roots := service.agentWorkspaceRoots()
	inputs := []CloudAgentRunConfig{
		{},
		{Runtime: "dramagon"},
		{Runtime: "nonexistent-runtime"},
		{Runtime: "   "},
		{Workspace: "proj-a"},
		{Workspace: "../escape"},
		{Workspace: "/etc/passwd"},
		{Model: "model-x"},
		{Agent: "dsh", Model: "model-x", Workspace: "proj-a"},
	}
	for _, input := range inputs {
		_, resolveErr := service.ResolveRunConfig(input)
		validateErr := dramagon.RunConfig{
			Runtime:   input.Runtime,
			Agent:     input.Agent,
			Model:     input.Model,
			Workspace: input.Workspace,
		}.Validate(roots)
		if (resolveErr == nil) != (validateErr == nil) {
			t.Fatalf("输入 %+v：ResolveRunConfig error = %v，Validate error = %v，两者判定必须一致", input, resolveErr, validateErr)
		}
	}
}

func TestRunConfigResolveJSONFieldNames(t *testing.T) {
	var input CloudAgentRunConfig
	raw := `{"runtime":"dramagon","agent":"dsh","model":"model-x","workspace":"proj-a"}`
	if err := json.Unmarshal([]byte(raw), &input); err != nil {
		t.Fatalf("反序列化请求配置失败: %v", err)
	}
	if input.Runtime != "dramagon" || input.Agent != "dsh" || input.Model != "model-x" || input.Workspace != "proj-a" {
		t.Fatalf("请求配置字段名契约被破坏: %+v", input)
	}
	encoded, err := json.Marshal(dramagon.RunConfig{Runtime: "dramagon", Agent: "dsh", Model: "model-x", Workspace: "proj-a"})
	if err != nil {
		t.Fatalf("序列化 dramagon.RunConfig 失败: %v", err)
	}
	if string(encoded) != raw {
		t.Fatalf("dramagon.RunConfig 的 JSON 字段名 = %s, want %s", encoded, raw)
	}
	empty, err := json.Marshal(dramagon.RunConfig{})
	if err != nil {
		t.Fatalf("序列化零值 dramagon.RunConfig 失败: %v", err)
	}
	if string(empty) != "{}" {
		t.Fatalf("零值配置序列化 = %s, want {}（缺省字段不出现）", empty)
	}
}
