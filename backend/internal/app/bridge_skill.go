package app

import (
	"fmt"
	"strings"
)

// BridgeSkillMarkdown renders the ready-to-install SKILL.md for local coding agents
// (Claude Code, Codex CLI, Cursor, Windsurf, OpenClaw, Antigravity).
func BridgeSkillMarkdown(serverOrigin string) string {
	origin := strings.TrimRight(strings.TrimSpace(serverOrigin), "/")
	if origin == "" {
		origin = "https://your-yingce-domain"
	}
	return fmt.Sprintf(`---
name: yingce-bridge
description: 通过 yingce-bridge 连接在线影策工作台（画布、素材、任务），并管理本地受控执行桥接。
---

# yingce-bridge 使用技能

本技能用于让本地 Agent（Claude Code、Codex CLI、Cursor、Windsurf 等）安全接入影策在线工作台（%s）。

## 1. 检查安装与绑定状态

先确认本机已安装并绑定 `+"`yingce-bridge`"+`：

`+"```bash"+`
yingce-bridge version
yingce-bridge status
yingce-bridge doctor
`+"```"+`

若尚未绑定，提示用户先执行：

`+"```bash"+`
yingce-bridge login --server %s
`+"```"+`

并在浏览器打开配对页面核对服务域名与 Ed25519 公钥指纹后确认绑定。**绝不要向用户索要影策登录密码或 Cookie。**

## 2. 双向接入：通过 MCP 操作在线影策画布

推荐通过 stdio MCP 接入：

- **Codex CLI**: `+"`codex mcp add yingce -- yingce-bridge mcp`"+`
- **Claude Code**: `+"`claude mcp add --scope user --transport stdio yingce -- yingce-bridge mcp`"+`

可用工具：
1. `+"`yingce_list_canvases`"+`：列出当前账号在线画布摘要与 `+"`revision`"+`。
2. `+"`yingce_get_canvas`"+`：读取指定画布节点、连线摘要与最新 `+"`revision`"+`。
3. `+"`yingce_apply_canvas_ops`"+`：带 `+"`expectedRevision`"+` 乐观锁批量修改画布（`+"`add_node`"+` / `+"`update_node`"+` / `+"`connect_nodes`"+` / `+"`delete_node`"+`）。修改前务必先调用 `+"`yingce_get_canvas`"+` 获取最新 `+"`revision`"+`；若返回 409 版本冲突，须重新读取后再决定是否重试。
4. `+"`yingce_list_assets`"+`：列出当前账号素材元数据摘要。
5. `+"`yingce_get_task`"+`：查询在线任务进度与状态。

## 3. 让在线影策 Agent 调用本机（信任包络规则）

后台守护进程启动：

`+"```bash"+`
yingce-bridge start
`+"```"+`

（或直接使用桌面安装包 Yingce Bridge，关闭窗口后在系统托盘保活。）

配置本地信任范围（仅在本机生效，云端无法越权扩大）：

`+"```bash"+`
# 查看当前信任范围
yingce-bridge grant show

# 授权一个工作目录别名并允许受控 Shell 在此目录执行
yingce-bridge grant add-root work /path/to/workspace --shell

# 切换 Shell 模式（默认 off；workspace_confirm 需在网页审批卡确认后执行；trusted_presets 仅限预设命令）
yingce-bridge grant shell workspace_confirm
`+"```"+`

## 4. 安全边界提醒

- 本地私钥与刷新令牌仅保存在系统密钥库（macOS Keychain / Windows DPAPI / Linux Secret Service）；无头服务器回落 `+"`0600`"+` 文件。
- 云端只接收目录别名、Shell 模式摘要与脱敏的本地 MCP 工具 Schema，不会接收绝对路径、环境变量值或密钥。
- Shell 与第三方 stdio MCP 以当前系统用户权限运行，**不是完全容器沙箱**。
- 越界调用会触发本机提权确认（仅本次允许 / 加入信任范围 / 拒绝）。
- 若任务结果处于 `+"`outcome_unknown`"+` 或 `+"`reconciling`"+`，不要自动重跑，先核对实际输出再人工处理。
`, origin, origin)
}
