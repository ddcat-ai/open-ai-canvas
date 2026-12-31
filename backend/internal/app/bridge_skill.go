package app

import (
	"fmt"
	"strings"
)

const BridgeSkillVersion = "2.1.0"

// BridgeSkillFile 描述模块化技能包中的单个文件（SKILL.md 或 references/*.md）。
type BridgeSkillFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// BridgeSkillBundlePayload 是服务端下发给 CLI / 桌面客户端的多文件技能包。
type BridgeSkillBundlePayload struct {
	Name         string            `json:"name"`
	Version      string            `json:"version"`
	ServerOrigin string            `json:"serverOrigin"`
	Files        []BridgeSkillFile `json:"files"`
}

// BridgeSkillMarkdown 渲染面向本地 Agent 的主入口 SKILL.md（精炼路由 + 铁律 + 速查）。
func BridgeSkillMarkdown(serverOrigin string) string {
	origin := normalizeBridgeSkillOrigin(serverOrigin)
	return fmt.Sprintf(`---
name: yingpix-bridge
version: %s
description: 通过 yingpix-bridge CLI（短别名 yp）与 MCP 操作在线影绘工作台（账号余额、画布创建与内容读写、节点编排、短剧项目、资源库、模型 Schema 探查）及本机受控桥接。
---

# yingpix-bridge 创作与桥接技能（v%s）

本技能用于让本地 Agent（Claude Code、Codex CLI、Cursor、Windsurf、OpenClaw、Antigravity 等）以结构化、可审计的方式操作影绘在线工作台（%s），并与本机 ComfyUI / 剪映 / FFmpeg / 本地素材协同。

## 1. 六大执行铁律（必须遵守）

1. **先查状态与余额，再做写/收费操作**：开工或启动短剧前，先运行 `+"`yingpix-bridge account whoami --json`"+` 与 `+"`yingpix-bridge account balance --json`"+`，余额紧张或大规模批产前先提示用户。
2. **先探模型 Schema，严禁盲猜参数**：涉及生图/生视频模型、画幅、时长、分辨率时，先执行 `+"`yingpix-bridge model list --json`"+` 与 `+"`yingpix-bridge model schema <modelId> --json`"+`。
3. **修改画布必带乐观锁**：改画布前先拉取最新 `+"`revision`"+`；若返回 `+"`409`"+` 冲突，必须重新 `+"`canvas get --summary`"+` 核对合并后再重试，禁止盲目覆盖。
4. **长文本严禁直接拼进 Shell 引号**：剧本、分镜、多行提示词必须通过 `+"`--content-file <path>`"+` 或 stdin `+"`--content -`"+` 传入，防止引号/换行转义破坏。
5. **CLI 与 MCP 智能选路**：单次轻查询可用 MCP 工具；批量建节点（`+"`canvas batch`"+`）、大文件上传下载（`+"`resource upload/download`"+`）、长文本写入、异步等待（`+"`task get --wait`"+`）与本地脚本联动优先走 CLI（统一加 `+"`--json`"+`）。
6. **绝不索要密码或 Cookie**：未绑定时仅提示运行 `+"`yingpix-bridge login --server %s`"+` 完成浏览器设备码配对；遇到 `+"`outcome_unknown`"+` / `+"`reconciling`"+` 本地任务绝不盲目重跑。

## 2. 高频命令速查（若已装短别名，可用 `+"`yp`"+` 替代 `+"`yingpix-bridge`"+`）

### 账号、余额与上下文
`+"```bash"+`
yingpix-bridge account whoami --json
yingpix-bridge account balance --json
yingpix-bridge context show --json
yingpix-bridge canvas use <canvasId>
yingpix-bridge drama use <projectId>
`+"```"+`

### 画布创建、读取内容与添加节点
`+"```bash"+`
yingpix-bridge canvas list [--search 关键词] --json
yingpix-bridge canvas create --title "第1集分镜画布" --use --json
yingpix-bridge canvas get [canvasId] --summary --json
yingpix-bridge canvas get [canvasId] --full --out ./canvas.json
yingpix-bridge canvas node get [canvasId] <nodeId> --json
yingpix-bridge canvas node add [canvasId] --type text --title "镜01" --content-file ./shot1.txt --auto-layout --json
yingpix-bridge canvas node add [canvasId] --type image --title "主角定妆" --upload ./hero.png --connect-from <prevNodeId> --json
yingpix-bridge canvas batch [canvasId] --file ./ops.json --json
`+"```"+`

### 短剧项目、资源库与模型探查
`+"```bash"+`
yingpix-bridge drama list [--status running] --json
yingpix-bridge drama get [projectId] --json
yingpix-bridge drama episode get [projectId] 1 --json
yingpix-bridge drama casts [projectId] --kind character --json
yingpix-bridge drama create --name "新短剧" --file ./ch1.txt --format novel --draft --json
yingpix-bridge drama retry [projectId] --scope all --json

yingpix-bridge resource list [--kind image|video|audio] --json
yingpix-bridge resource get <resourceId> --json
yingpix-bridge resource download <resourceId> --out ./downloads/
yingpix-bridge resource upload ./local.png --json

yingpix-bridge model list --capability video --json
yingpix-bridge model schema <modelId> --json
yingpix-bridge task get <taskId> --wait --json
`+"```"+`

## 3. MCP 接入（双向控制）
- Codex：`+"`codex mcp add yingpix -- yingpix-bridge mcp`"+`
- Claude Code：`+"`claude mcp add --scope user --transport stdio yingpix -- yingpix-bridge mcp`"+`

## 4. 按需查阅专题手册（Progressive Disclosure）

执行复杂任务前，只读取与当前任务对应的参考文档以节省上下文：
- `+"`references/cli-reference.md`"+` — 全量命令参数、JSON 输出字段与退出码
- `+"`references/canvas-playbook.md`"+` — 无限画布创建、全量/单节点读取、批量建镜与自动排布 SOP
- `+"`references/drama-playbook.md`"+` — 短剧项目巡检、角色定妆核对、分集分镜读取与失败恢复 SOP
- `+"`references/hybrid-local-workflow.md`"+` — 本地 ComfyUI / 即梦 / LibTV / FFmpeg 与影绘画布/短剧混合协同流程
- `+"`references/guardrails-and-troubleshooting.md`"+` — 费用防呆、409 冲突处理、Token 续期与故障排查
`, BridgeSkillVersion, BridgeSkillVersion, origin, origin)
}

// BridgeSkillBundle 返回完整的模块化多文件技能包（SKILL.md + references/*.md）。
func BridgeSkillBundle(serverOrigin string) BridgeSkillBundlePayload {
	origin := normalizeBridgeSkillOrigin(serverOrigin)
	return BridgeSkillBundlePayload{
		Name:         "yingpix-bridge",
		Version:      BridgeSkillVersion,
		ServerOrigin: origin,
		Files: []BridgeSkillFile{
			{Path: "SKILL.md", Content: BridgeSkillMarkdown(origin)},
			{Path: "references/cli-reference.md", Content: bridgeSkillCLIReference(origin)},
			{Path: "references/canvas-playbook.md", Content: bridgeSkillCanvasPlaybook()},
			{Path: "references/drama-playbook.md", Content: bridgeSkillDramaPlaybook()},
			{Path: "references/hybrid-local-workflow.md", Content: bridgeSkillHybridWorkflow()},
			{Path: "references/guardrails-and-troubleshooting.md", Content: bridgeSkillGuardrails(origin)},
		},
	}
}

func normalizeBridgeSkillOrigin(serverOrigin string) string {
	origin := strings.TrimRight(strings.TrimSpace(serverOrigin), "/")
	if origin == "" {
		return "https://canvas.yingpix.com"
	}
	return origin
}

func bridgeSkillCLIReference(origin string) string {
	return fmt.Sprintf(`# yingpix-bridge CLI 全量命令参考

站点：%s

## 全局选项与退出码
- `+"`--json`"+`：输出结构化 JSON（供程序或 Agent 解析）
- `+"`-q / --quiet`"+`：仅输出核心 ID（适合 shell 变量捕获，例如 `+"`CID=$(yp canvas create --title \"新画布\" -q)`"+`）
- 退出码：`+"`0`"+` 成功 | `+"`1`"+` 常规错误 | `+"`2`"+` 参数错误 | `+"`3`"+` 未绑定/凭证失效 | `+"`4`"+` 409 版本冲突

## 命令一览

| 域 | 命令 | 说明 |
| --- | --- | --- |
| 账号 | `+"`account whoami`"+` | 当前登录账号信息、设备信息、余额摘要、功能开关 |
| 账号 | `+"`account balance`"+` | 可用积分、冻结积分、计费开关状态 |
| 上下文 | `+"`context show`"+` | 显示默认画布 ID 与默认短剧项目 ID |
| 画布 | `+"`canvas list [--search kw] [--page 1] [--limit 20]`"+` | 列出在线画布 |
| 画布 | `+"`canvas create --title <标题> [--desc <说明>] [--use]`"+` | 新建在线画布 |
| 画布 | `+"`canvas use <canvasId>`"+` | 绑定当前默认画布 |
| 画布 | `+"`canvas get [canvasId] [--summary \\| --full] [--out file]`"+` | 读取画布摘要或全量内容 |
| 画布 | `+"`canvas node get [canvasId] <nodeId>`"+` | 精准读取单个节点完整正文与资源 |
| 画布 | `+"`canvas node add [canvasId] --type <t> --title <标题> [...]`"+` | 新增节点（支持 `+"`--content-file`"+`、`+"`--upload`"+`、`+"`--resource`"+`、`+"`--after`"+`、`+"`--connect-from`"+`） |
| 画布 | `+"`canvas node update / delete`"+`、`+"`canvas connect`"+`、`+"`canvas batch --file ops.json`"+` | 更新、删除、连线或原子批量修改 |
| 短剧 | `+"`drama list / get / episodes / episode get / casts`"+` | 查询短剧项目、分集剧本分镜与角色场景定妆 |
| 短剧 | `+"`drama create --name <名> --file <正文> [--format novel\\|script\\|storyboard] [--start]`"+` | 创建短剧草稿或直接开工 |
| 短剧 | `+"`drama start / pause / retry [--scope all\\|images\\|videos]`"+` | 启动、暂停或一键重试失败项 |
| 资源 | `+"`resource list / get / download / upload`"+` | 浏览、查询、下载云端资源或上传本地媒体 |
| 素材 | `+"`asset list [--limit 20]`"+` | 列出账号素材库摘要 |
| 模型 | `+"`model list [--capability text\\|image\\|video] [--search kw]`"+` | 动态检索当前账号可用模型 |
| 模型 | `+"`model schema <modelId>`"+` | 查询模型实时支持画幅、时长、分辨率、参考图上限 |
| 任务 | `+"`task get <taskId> [--wait] [--interval 3s]`"+` | 查询或阻塞等待异步任务完成 |
| 技能 | `+"`skill install --target <claude\\|codex\\|cursor\\|openclaw\\|antigravity\\|all>`"+` | 从云端拉取并安装完整多文件技能包 |
`, origin)
}

func bridgeSkillCanvasPlaybook() string {
	return `# 画布编排 Playbook（Canvas-as-Code）

## 1. 新建画布并批量落分镜
1. 创建并设为默认上下文：
   ` + "```bash" + `
   yingpix-bridge canvas create --title "第1集分镜板" --use --json
   ` + "```" + `
2. 准备 ` + "`ops.json`" + `（批量创建文本节点、媒体节点与连线，1~25 项一次原子提交）：
   ` + "```json" + `
   {
     "ops": [
       { "type": "add_node", "nodeId": "n_script", "nodeType": "text", "title": "本集大纲", "content": "暴雨夜退婚..." },
       { "type": "add_node", "nodeId": "n_shot1", "nodeType": "image", "title": "镜01起幅", "resourceId": "res_xxx", "afterNodeId": "n_script", "connectFrom": "n_script" }
     ]
   }
   ` + "```" + `
3. 提交批量操作（系统自动计算无重叠排布坐标）：
   ` + "```bash" + `
   yingpix-bridge canvas batch --file ops.json --json
   ` + "```" + `

## 2. 安全读取已有画布（省 Token 策略）
- 第一步先 ` + "`yingpix-bridge canvas get <id> --summary --json`" + ` 查看节点目录与 ` + "`revision`" + `。
- 只需查看某几个长剧本节点时，用 ` + "`yingpix-bridge canvas node get <id> <nodeId> --json`" + ` 精准读取，避免把整画布几十个节点塞爆上下文。
- 需要完整备份或做全量图分析时，用 ` + "`--full --out ./canvas-dump.json`" + ` 落盘后按需检索。

## 3. 处理 409 版本冲突
若网页端同时编辑导致 ` + "`409`" + `：
1. 重新运行 ` + "`yingpix-bridge canvas get <id> --summary --json`" + ` 获取新 ` + "`revision`" + `；
2. 核对目标节点是否已被用户修改；
3. 带着新的 ` + "`--rev <revision>`" + ` 提交合并后的增量操作。
`
}

func bridgeSkillDramaPlaybook() string {
	return `# 短剧项目流水线 Playbook

## 1. 巡检短剧状态与待处理项
1. 列出项目：` + "`yingpix-bridge drama list --json`" + `
2. 查看总览（含圣经、分集进度、经费消耗、待处理 Inbox 与 NextAction）：
   ` + "```bash" + `
   yingpix-bridge drama get <projectId> --json
   ` + "```" + `
3. 读取单集完整剧本、分镜、段提示词与段视频资源 ID（支持直接传集号 ` + "`1`" + `）：
   ` + "```bash" + `
   yingpix-bridge drama episode get <projectId> 1 --json
   ` + "```" + `
4. 读取角色/道具/场景设定与参考图 ID：
   ` + "```bash" + `
   yingpix-bridge drama casts <projectId> --kind character --json
   ` + "```" + `

## 2. 从本地小说/剧本一键建剧
` + "```bash" + `
# 先预检余额
yingpix-bridge account balance --json

# 默认先建草稿，确认后再开工
yingpix-bridge drama create --name "退婚之夜" --file ./chapter1.txt --format novel --draft --json
` + "```" + `

## 3. 下载成片/素材到本地剪辑
拿到 ` + "`episode get`" + ` 返回的 ` + "`videoResourceId`" + ` 或 ` + "`finalResourceId`" + ` 后：
` + "```bash" + `
yingpix-bridge resource download <resourceId> --out ./episode1/
` + "```" + `
`
}

func bridgeSkillHybridWorkflow() string {
	return `# 混合算力协同 Playbook（本机工具 ↔ 影绘云端）

当用户同时使用本地 ComfyUI、FFmpeg、剪映、即梦 CLI 或 LibTV CLI 时，可通过 ` + "`yingpix-bridge`" + ` 把本地产物无缝汇聚回影绘画布与资源库：

1. **本地生成 → 云端上画布一条龙**：
   ` + "```bash" + `
   # 直接把本地 ComfyUI / 即梦生成的高清图上传并挂入当前画布，同时连接到上一镜
   yingpix-bridge canvas node add --type image --title "镜03 · 特写定妆" --upload ./out/shot03.png --connect-from n_shot2 --json
   ` + "```" + `
2. **云端素材 → 本地精修 → 回传云端**：
   ` + "```bash" + `
   yingpix-bridge resource download <resId> --out ./work/raw.mp4
   # 本机执行 FFmpeg 调色/降噪/配乐后回传：
   yingpix-bridge resource upload ./work/graded.mp4 --kind video --json
   ` + "```" + `
3. **跨 Agent 协同**：
   - 将影绘短剧的角色定妆图下载到本地供其他视觉工具做一致参考；
   - 再将成片/精选帧通过 ` + "`resource upload`" + ` 与 ` + "`canvas node add`" + ` 沉淀回影绘团队工作区。
`
}

func bridgeSkillGuardrails(origin string) string {
	return fmt.Sprintf(`# 安全边界与故障排查手册

## 1. 认证与自动续期
- `+"`yingpix-bridge`"+` 使用本机 Ed25519 私钥 + 系统密钥库保存设备凭证，短期 Access Token 过期时会自动调用 `+"`/api/bridge/device-tokens/refresh`"+` 静默续期。
- 若返回退出码 `+"`3`"+`（设备在网页端被撤销或刷新令牌失效），请提示用户重新执行：
  `+"```bash"+`
  yingpix-bridge login --server %s
  `+"```"+`

## 2. 常见避坑
- **大段正文转义出错**：严禁在 bash 双引号内直接粘贴含引号/美元符号/换行符的长剧本，一律改用 `+"`--content-file`"+` 或 `+"`--content -`"+`。
- **多 Agent 并行防上下文串台**：并发任务中不要依赖全局 `+"`canvas use`"+`，请显式传 `+"`canvasId`"+` 或通过子进程环境变量 `+"`YINGCE_CANVAS_ID`"+` 隔离。
- **本地执行任务未知态**：本地桥接任务出现 `+"`outcome_unknown`"+` / `+"`reconciling`"+` 时，先检查目标文件/软件实际产出，禁止自动重跑造成重复副作用。
`, origin)
}
