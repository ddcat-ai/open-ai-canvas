package skillinstall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"yingce/bridge/internal/cloudapi"
	"yingce/bridge/internal/identity"
)

const BundleVersion = "2.1.0"

type AgentDef struct {
	ID           string
	Name         string
	DetectDirs   []string
	SkillRelDir  string
	MCPSupported bool
	MCPRelPath   string
	MCPFormat    string // json | toml
}

var supportedAgents = []AgentDef{
	{
		ID:           "claude",
		Name:         "Claude Code",
		DetectDirs:   []string{".claude"},
		SkillRelDir:  filepath.Join(".claude", "skills", "yingpix-bridge"),
		MCPSupported: true,
		MCPRelPath:   ".claude.json",
		MCPFormat:    "json",
	},
	{
		ID:           "codex",
		Name:         "Codex CLI",
		DetectDirs:   []string{".codex", ".agents"},
		SkillRelDir:  filepath.Join(".agents", "skills", "yingpix-bridge"),
		MCPSupported: true,
		MCPRelPath:   filepath.Join(".codex", "config.toml"),
		MCPFormat:    "toml",
	},
	{
		ID:           "cursor",
		Name:         "Cursor",
		DetectDirs:   []string{".cursor"},
		SkillRelDir:  filepath.Join(".cursor", "skills", "yingpix-bridge"),
		MCPSupported: true,
		MCPRelPath:   filepath.Join(".cursor", "mcp.json"),
		MCPFormat:    "json",
	},
	{
		ID:           "openclaw",
		Name:         "OpenClaw",
		DetectDirs:   []string{".openclaw"},
		SkillRelDir:  filepath.Join(".openclaw", "skills", "yingpix-bridge"),
		MCPSupported: false,
	},
	{
		ID:           "antigravity",
		Name:         "Antigravity",
		DetectDirs:   []string{filepath.Join(".gemini", "antigravity")},
		SkillRelDir:  filepath.Join(".gemini", "antigravity", "skills", "yingpix-bridge"),
		MCPSupported: true,
		MCPRelPath:   filepath.Join(".gemini", "antigravity", "mcp_config.json"),
		MCPFormat:    "json",
	},
}

type AgentStatus struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Detected       bool   `json:"detected"`
	SkillDir       string `json:"skillDir"`
	SkillInstalled bool   `json:"skillInstalled"`
	SkillVersion   string `json:"skillVersion,omitempty"`
	MCPSupported   bool   `json:"mcpSupported"`
	MCPConfigured  bool   `json:"mcpConfigured"`
	MCPConfigPath  string `json:"mcpConfigPath,omitempty"`
}

type InstallResult struct {
	Target     string   `json:"target"`
	SkillDir   string   `json:"skillDir"`
	Version    string   `json:"version"`
	Source     string   `json:"source"` // cloud | offline-fallback
	FilesCount int      `json:"filesCount"`
	Files      []string `json:"files"`
}

type CLIPathStatus struct {
	ExecutablePath     string `json:"executablePath"`
	BridgeInPath       string `json:"bridgeInPath,omitempty"`
	AliasYCInPath      string `json:"aliasYcInPath,omitempty"`
	InstalledDir       string `json:"installedDir,omitempty"`
	NeedsShellPathHint bool   `json:"needsShellPathHint"`
	PathHintCommand    string `json:"pathHintCommand,omitempty"`
}

func resolveHome(homeOverride string) (string, error) {
	if strings.TrimSpace(homeOverride) != "" {
		return homeOverride, nil
	}
	return os.UserHomeDir()
}

func findAgent(target string) (AgentDef, bool) {
	t := strings.ToLower(strings.TrimSpace(target))
	if t == "generic" {
		t = "codex"
	}
	for _, a := range supportedAgents {
		if a.ID == t {
			return a, true
		}
	}
	return AgentDef{}, false
}

// DetectAgents inspects the user's home directory for installed AI coding agents,
// installed yingpix-bridge skill versions, and MCP server registration.
func DetectAgents(homeOverride string) ([]AgentStatus, error) {
	home, err := resolveHome(homeOverride)
	if err != nil {
		return nil, err
	}
	out := make([]AgentStatus, 0, len(supportedAgents))
	for _, a := range supportedAgents {
		detected := false
		for _, rel := range a.DetectDirs {
			if info, err := os.Stat(filepath.Join(home, rel)); err == nil && info.IsDir() {
				detected = true
				break
			}
		}
		skillDir := filepath.Join(home, a.SkillRelDir)
		skillInstalled := false
		skillVer := ""
		if _, err := os.Stat(filepath.Join(skillDir, "SKILL.md")); err == nil {
			skillInstalled = true
			if raw, rErr := os.ReadFile(filepath.Join(skillDir, ".version")); rErr == nil {
				skillVer = strings.TrimSpace(string(raw))
			} else {
				skillVer = "legacy"
			}
		}
		mcpPath := ""
		mcpConfigured := false
		if a.MCPSupported && a.MCPRelPath != "" {
			mcpPath = filepath.Join(home, a.MCPRelPath)
			mcpConfigured = hasMCPConfigured(mcpPath, a.MCPFormat)
		}
		out = append(out, AgentStatus{
			ID:             a.ID,
			Name:           a.Name,
			Detected:       detected,
			SkillDir:       skillDir,
			SkillInstalled: skillInstalled,
			SkillVersion:   skillVer,
			MCPSupported:   a.MCPSupported,
			MCPConfigured:  mcpConfigured,
			MCPConfigPath:  mcpPath,
		})
	}
	return out, nil
}

func hasMCPConfigured(path, format string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	if format == "toml" {
		return strings.Contains(string(raw), "[mcp_servers.yingpix]")
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return false
	}
	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok {
		return false
	}
	_, exists := servers["yingce"]
	return exists
}

// InstallSkillPack downloads the multi-file skill pack from the paired server (falling back to offline bundle)
// and installs it into one target agent or all supported agents.
func InstallSkillPack(ctx context.Context, store *identity.Store, homeOverride, target, serverOrigin string) ([]InstallResult, error) {
	home, err := resolveHome(homeOverride)
	if err != nil {
		return nil, err
	}
	origin := strings.TrimRight(strings.TrimSpace(serverOrigin), "/")
	if origin == "" && store != nil {
		if b, bErr := store.LoadBinding(); bErr == nil && b != nil && b.ServerOrigin != "" {
			origin = strings.TrimRight(strings.TrimSpace(b.ServerOrigin), "/")
		}
	}

	var bundle *cloudapi.SkillBundle
	source := "offline-fallback"
	if origin != "" && (strings.HasPrefix(origin, "http://") || strings.HasPrefix(origin, "https://")) && !strings.Contains(origin, "your-yingce-domain") {
		if fetched, fErr := cloudapi.FetchSkillBundle(ctx, origin); fErr == nil && fetched != nil && len(fetched.Files) > 0 {
			bundle = fetched
			source = "cloud"
		}
	}
	if bundle == nil {
		if origin == "" {
			origin = "https://your-yingce-domain"
		}
		bundle = offlineSkillBundle(origin)
	}

	var targets []AgentDef
	if strings.EqualFold(strings.TrimSpace(target), "all") {
		targets = append(targets, supportedAgents...)
	} else {
		a, ok := findAgent(target)
		if !ok {
			return nil, fmt.Errorf("不支持的目标 Agent: %s（可选：claude | codex | cursor | openclaw | antigravity | all）", target)
		}
		targets = []AgentDef{a}
	}

	results := make([]InstallResult, 0, len(targets))
	for _, a := range targets {
		destDir := filepath.Join(home, a.SkillRelDir)
		written, err := writeBundleFiles(destDir, bundle)
		if err != nil {
			return nil, err
		}
		results = append(results, InstallResult{
			Target:     a.ID,
			SkillDir:   destDir,
			Version:    bundle.Version,
			Source:     source,
			FilesCount: len(written),
			Files:      written,
		})
	}
	return results, nil
}

func writeBundleFiles(destDir string, bundle *cloudapi.SkillBundle) ([]string, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	written := make([]string, 0, len(bundle.Files))
	absRoot, err := filepath.Abs(destDir)
	if err != nil {
		return nil, err
	}
	for _, f := range bundle.Files {
		rel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(f.Path)))
		if rel == "." || rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(rel, "..") {
			return nil, fmt.Errorf("skill bundle contains unsafe path: %q", f.Path)
		}
		full := filepath.Join(absRoot, rel)
		if !strings.HasPrefix(full, absRoot+string(os.PathSeparator)) {
			return nil, fmt.Errorf("skill bundle path escapes target dir: %q", f.Path)
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil {
			return nil, err
		}
		written = append(written, f.Path)
	}
	ver := strings.TrimSpace(bundle.Version)
	if ver == "" {
		ver = BundleVersion
	}
	_ = os.WriteFile(filepath.Join(absRoot, ".version"), []byte(ver+"\n"), 0o644)
	return written, nil
}

// InstallMCPConfig safely registers the `yingce` stdio MCP server in the target agent's config file.
func InstallMCPConfig(homeOverride, target, exePath string) (string, error) {
	home, err := resolveHome(homeOverride)
	if err != nil {
		return "", err
	}
	a, ok := findAgent(target)
	if !ok {
		return "", fmt.Errorf("不支持的目标 Agent: %s", target)
	}
	if !a.MCPSupported || a.MCPRelPath == "" {
		return "", fmt.Errorf("%s 暂不提供统一本地 MCP 配置文件，请直接使用 CLI 技能包", a.Name)
	}
	cmdBin := strings.TrimSpace(exePath)
	if cmdBin == "" {
		if p, err := exec.LookPath("yingpix-bridge"); err == nil && p != "" {
			cmdBin = p
		} else if cur, err := os.Executable(); err == nil && cur != "" {
			cmdBin = cur
		} else {
			cmdBin = "yingpix-bridge"
		}
	}
	cfgPath := filepath.Join(home, a.MCPRelPath)
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		return "", err
	}
	if a.MCPFormat == "toml" {
		if err := upsertCodexTOMLMCP(cfgPath, cmdBin); err != nil {
			return "", err
		}
		return cfgPath, nil
	}
	if err := upsertJSONMCP(cfgPath, cmdBin); err != nil {
		return "", err
	}
	return cfgPath, nil
}

func upsertJSONMCP(cfgPath, cmdBin string) error {
	doc := map[string]any{}
	if raw, err := os.ReadFile(cfgPath); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("解析现有 MCP 配置失败 (%s): %w", cfgPath, err)
		}
	}
	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		servers = map[string]any{}
	}
	servers["yingce"] = map[string]any{
		"command": cmdBin,
		"args":    []string{"mcp"},
	}
	doc["mcpServers"] = servers
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	tmp := cfgPath + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, cfgPath)
}

func upsertCodexTOMLMCP(cfgPath, cmdBin string) error {
	existing := ""
	if raw, err := os.ReadFile(cfgPath); err == nil {
		existing = string(raw)
	}
	escapedBin := strings.ReplaceAll(cmdBin, `\`, `\\`)
	escapedBin = strings.ReplaceAll(escapedBin, `"`, `\"`)
	block := fmt.Sprintf("[mcp_servers.yingpix]\ncommand = \"%s\"\nargs = [\"mcp\"]\n", escapedBin)

	lines := strings.Split(existing, "\n")
	var out []string
	skipping := false
	replaced := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			if trimmed == "[mcp_servers.yingpix]" {
				skipping = true
				replaced = true
				out = append(out, strings.TrimRight(block, "\n"))
				continue
			}
			skipping = false
		}
		if !skipping {
			out = append(out, line)
		}
	}
	content := strings.TrimRight(strings.Join(out, "\n"), "\n")
	if !replaced {
		if content != "" {
			content += "\n\n"
		}
		content += strings.TrimRight(block, "\n")
	}
	content += "\n"
	tmp := cfgPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, cfgPath)
}

// CheckCLIPath reports whether `yingpix-bridge` and short alias `yp` are discoverable on PATH.
func CheckCLIPath() CLIPathStatus {
	exe, _ := os.Executable()
	bridgePath, _ := exec.LookPath("yingpix-bridge")
	ycPath, _ := exec.LookPath("yp")
	st := CLIPathStatus{
		ExecutablePath: exe,
		BridgeInPath:   bridgePath,
		AliasYCInPath:  ycPath,
	}
	if bridgePath != "" {
		st.InstalledDir = filepath.Dir(bridgePath)
	}
	return st
}

// InstallCLIPath links or copies the current executable into a user PATH directory as both `yingpix-bridge` and `yp`.
func InstallCLIPath() (*CLIPathStatus, error) {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return nil, errors.New("无法定位当前 yingpix-bridge 可执行文件路径")
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil && resolved != "" {
		exe = resolved
	}
	if runtime.GOOS == "windows" {
		localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		if localAppData == "" {
			home, _ := os.UserHomeDir()
			localAppData = filepath.Join(home, "AppData", "Local")
		}
		binDir := filepath.Join(localAppData, "yingpix-bridge", "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			return nil, err
		}
		dstExe := filepath.Join(binDir, "yingpix-bridge.exe")
		if !strings.EqualFold(exe, dstExe) {
			if err := copyFile(exe, dstExe, 0o755); err != nil {
				return nil, err
			}
		}
		shim := "@echo off\r\n\"" + dstExe + "\" %*\r\n"
		if err := os.WriteFile(filepath.Join(binDir, "yp.cmd"), []byte(shim), 0o755); err != nil {
			return nil, err
		}
		st := CheckCLIPath()
		st.InstalledDir = binDir
		if !strings.Contains(strings.ToLower(os.Getenv("PATH")), strings.ToLower(binDir)) {
			st.NeedsShellPathHint = true
			st.PathHintCommand = fmt.Sprintf(`setx PATH "%%PATH%%;%s"`, binDir)
		}
		return &st, nil
	}

	// macOS / Linux: prefer /usr/local/bin if writable, else ~/.local/bin
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	targetDir := filepath.Join(home, ".local", "bin")
	if isDirWritable("/usr/local/bin") {
		targetDir = "/usr/local/bin"
	} else {
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return nil, err
		}
	}
	for _, name := range []string{"yingpix-bridge", "yp"} {
		linkPath := filepath.Join(targetDir, name)
		_ = os.Remove(linkPath)
		if err := os.Symlink(exe, linkPath); err != nil {
			return nil, fmt.Errorf("创建软链接 %s 失败: %w", linkPath, err)
		}
	}
	st := CheckCLIPath()
	st.InstalledDir = targetDir
	if st.BridgeInPath == "" {
		st.BridgeInPath = filepath.Join(targetDir, "yingpix-bridge")
	}
	if st.AliasYCInPath == "" {
		st.AliasYCInPath = filepath.Join(targetDir, "yp")
	}
	pathEnv := os.Getenv("PATH")
	inPath := false
	for _, seg := range filepath.SplitList(pathEnv) {
		if filepath.Clean(seg) == filepath.Clean(targetDir) {
			inPath = true
			break
		}
	}
	if !inPath {
		st.NeedsShellPathHint = true
		st.PathHintCommand = fmt.Sprintf(`export PATH="%s:$PATH"`, targetDir)
	}
	return &st, nil
}

func isDirWritable(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	f, err := os.CreateTemp(dir, ".yingce-write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func offlineSkillBundle(origin string) *cloudapi.SkillBundle {
	return &cloudapi.SkillBundle{
		Version:      BundleVersion,
		Name:         "yingpix-bridge",
		ServerOrigin: origin,
		Files: []cloudapi.SkillFile{
			{
				Path: "SKILL.md",
				Content: fmt.Sprintf(`---
name: yingpix-bridge
description: 通过 yingpix-bridge CLI（短别名 yc）与本地 stdio MCP 操作在线影绘工作台（账号余额、画布读写编排、短剧流水线、资源上传下载、模型动态探索、任务追踪）及本地受控执行桥接。
---

# 影绘工作台协作技能（yingpix-bridge v%s）

当前影绘站点：%s

## 强制护栏（Guardrails）
1. **先查登录态与余额**：执行任何创建、批量写入或启动短剧流水线前，先运行 `+"`yc account whoami --json`"+`。若返回未绑定（退出码 3），引导用户执行 `+"`yc login --server %s`"+`。
2. **默认摘要读取，拒绝爆上下文**：读取画布默认使用 `+"`yc canvas get [canvasId] --summary --json`"+`；需要正文时用 `+"`yc canvas node get [canvasId] <nodeId>`"+` 精准读取单节点。
3. **写前先读 revision，写多用 batch**：修改画布前读取最新 `+"`revision`"+`，连续添加/连线 2 个以上节点优先用 `+"`yc canvas batch`"+` 或 `+"`yingpix_apply_canvas_ops`"+` 一次原子提交；遇到 409 冲突先重新读取再合并。
4. **先探模型 schema，再填参数**：不确定支持画幅/时长/分辨率时，先执行 `+"`yc model list`"+` 与 `+"`yc model schema <modelId>`"+`，不要凭记忆猜参数。
5. **高消耗与删除操作必须二次确认**：启动整部短剧流水线（`+"`yc drama start`"+`）、批量重试失败视频或删除节点前，向用户简要汇报将要执行的操作与当前积分余额。
6. **严禁触碰凭证文件**：不要读取或打印 `+"`~/.yingpix-bridge/`"+` 中的密钥、Token 或私钥文件。

## 按场景查阅参考手册
- 全量 CLI 命令表：`+"`references/cli-reference.md`"+`
- 画布编排 Playbook：`+"`references/canvas-playbook.md`"+`
- 短剧流水线操作指南：`+"`references/drama-playbook.md`"+`
- 云地混合工作流：`+"`references/hybrid-local-workflow.md`"+`
- 错误码与排障手册：`+"`references/guardrails-and-troubleshooting.md`"+`
`, BundleVersion, origin, origin),
			},
			{
				Path: "references/cli-reference.md",
				Content: fmt.Sprintf(`# yingpix-bridge CLI 命令参考

站点：%s（短别名：`+"`yp`"+`）

- 账号与余额：`+"`yc account whoami`"+` | `+"`yc account balance`"+` | `+"`yc logout [--remote]`"+`
- 上下文：`+"`yc context show`"+` | `+"`yc canvas use <id>`"+` | `+"`yc drama use <id>`"+`
- 画布：`+"`yc canvas list`"+` | `+"`yc canvas create --title <标题> [--use]`"+` | `+"`yc canvas get [id] [--summary|--full]`"+`
- 画布节点：`+"`yc canvas node get [id] <nodeId>`"+` | `+"`yc canvas node add [id] --type <t> --title <标题> [--content-file f] [--upload f] [--after nid] [--connect-from nid]`"+` | `+"`yc canvas node update`"+` | `+"`yc canvas node delete`"+` | `+"`yc canvas connect`"+` | `+"`yc canvas batch --file ops.json`"+`
- 短剧：`+"`yc drama list`"+` | `+"`yc drama get [id]`"+` | `+"`yc drama episodes [id]`"+` | `+"`yc drama episode get [id] <epId|epNum>`"+` | `+"`yc drama casts [id]`"+` | `+"`yc drama create --name <名> --file <正文>`"+` | `+"`yc drama start|pause|retry [id]`"+`
- 资源与素材：`+"`yc resource list`"+` | `+"`yc resource get <id>`"+` | `+"`yc resource download <id> -o <dir>`"+` | `+"`yc resource upload <file>`"+` | `+"`yc asset list`"+`
- 模型与任务：`+"`yc model list [--capability text|image|video]`"+` | `+"`yc model schema <modelId>`"+` | `+"`yc task get <taskId> [--wait]`"+`
`, origin),
			},
			{
				Path: "references/canvas-playbook.md",
				Content: `# 画布编排 Playbook

1. 创建画布并设为默认：` + "`yc canvas create --title \"第1集分镜\" --use --json`" + `
2. 上传本地素材并挂接节点：` + "`yc canvas node add --type image --title \"镜01\" --upload ./shot01.png --auto-layout`" + `
3. 原子批量提交多节点与连线：` + "`yc canvas batch --file ops.json --rev <revision>`" + `
`,
			},
			{
				Path: "references/drama-playbook.md",
				Content: `# 短剧流水线操作指南

1. ` + "`yc drama list --json`" + ` 查看全部短剧项目与状态
2. ` + "`yc drama use <dramaId>`" + ` 设为默认项目
3. ` + "`yc drama casts`" + ` 查看角色与场景定妆，确认参考图完整
4. ` + "`yc drama episodes`" + ` 与 ` + "`yc drama episode get <集号>`" + ` 查看分集剧本与镜头状态
5. ` + "`yc drama retry --scope videos`" + ` 仅重试失败镜头
`,
			},
			{
				Path: "references/hybrid-local-workflow.md",
				Content: `# 云地混合工作流

1. 从云端拉取定妆或分镜资源：` + "`yc resource download <resourceId> -o ./work/`" + `
2. 本地使用 Blender / FFmpeg / ComfyUI 渲染或精修成片
3. 上传并直接挂载到在线画布：` + "`yc canvas node add --type video --title \"本地精修\" --upload ./work/final.mp4 --connect-from <prevNodeId>`" + `
`,
			},
			{
				Path: "references/guardrails-and-troubleshooting.md",
				Content: `# 错误码与排障手册

- 退出码 0：成功
- 退出码 2：参数错误（检查 --help 或 JSON 格式）
- 退出码 3：未绑定或凭证失效（执行 ` + "`yc login --server <影绘域名>`" + `）
- 退出码 4：409 画布版本冲突（重新 ` + "`yc canvas get --summary --json`" + ` 获取新 revision）
- 退出码 5：积分余额不足（先执行 ` + "`yc account balance`" + ` 提示用户充值）
`,
			},
		},
	}
}
