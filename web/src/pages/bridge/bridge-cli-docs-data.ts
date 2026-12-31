export type CliDomainId = "account" | "canvas" | "drama" | "resource" | "model_task" | "skill_mcp" | "daemon";

export type AgentGuideId = "claude" | "codex" | "cursor" | "windsurf" | "antigravity" | "openclaw";

export interface CliParamDoc {
    name: string;
    type: string;
    required?: boolean;
    defaultValue?: string;
    description: string;
}

export interface CliExampleDoc {
    label: string;
    command: string;
}

export interface CliCommandDoc {
    id: string;
    domain: CliDomainId;
    command: string;
    aliases?: string[];
    summary: string;
    notes?: string;
    params: CliParamDoc[];
    examples: CliExampleDoc[];
    sampleOutput?: string;
}

export interface CliDomainMeta {
    id: CliDomainId;
    label: string;
    description: string;
}

export interface McpToolDoc {
    name: string;
    category: string;
    params: string;
    description: string;
}

export interface AgentIntegrationGuide {
    id: AgentGuideId;
    name: string;
    badge: string;
    modes: string[];
    skillPath: string;
    mcpConfigPath: string;
    summary: string;
    quickInstallTitle: string;
    quickInstallCode: (origin: string) => string;
    manualConfigTitle: string;
    manualConfigCode: (origin: string) => string;
    verifyPrompt: string;
    tips: string[];
}

export const CLI_GLOBAL_FLAGS: CliParamDoc[] = [
    {
        name: "--json",
        type: "boolean",
        defaultValue: "false",
        description: '输出结构化 JSON（成功返回 data 对象，失败输出 {"error", "exitCode"}），可放在命令任意位置，推荐供脚本与 AI Agent 解析。',
    },
    {
        name: "-q, --quiet",
        type: "boolean",
        defaultValue: "false",
        description: '静默模式，仅输出核心 ID、数值或状态字符串，适合 shell 变量捕获，例如 CID=$(yc canvas create --title "分镜" -q)。',
    },
];

export const CLI_EXIT_CODES: Array<{ code: string; meaning: string; action: string }> = [
    { code: "0", meaning: "执行成功", action: "正常读取标准输出（JSON 或表格）" },
    { code: "1", meaning: "常规运行错误", action: "检查网络连通性、服务端报错或本地文件路径" },
    { code: "2", meaning: "参数或 JSON 语法错误", action: "检查必填参数、枚举值或批量 ops.json 格式" },
    { code: "3", meaning: "未绑定或设备凭证失效", action: "执行 yp login --server <影绘域名> 重新绑定（accessToken 过期会自动 Ed25519 刷新）" },
    { code: "4", meaning: "409 画布版本冲突", action: "重新执行 yp canvas get --summary --json 读取最新 revision 后合并再写" },
    { code: "5", meaning: "积分余额不足", action: "执行 yp account balance 查看余额，提醒用户充值后再继续" },
];

export const CLI_DOMAINS: CliDomainMeta[] = [
    { id: "account", label: "账号与上下文", description: "登录绑定、查看账号与积分余额、管理默认画布/短剧上下文及环境自检。" },
    { id: "canvas", label: "画布与节点", description: "创建与搜索画布、分级读取（摘要/全量/单节点）、增删改节点、上传挂载与原子批量排版。" },
    { id: "drama", label: "短剧流水线", description: "查看短剧项目、分集剧本镜头、角色场景定妆档案，导入文本新建短剧及启停/精准重试。" },
    { id: "resource", label: "资源与素材", description: "列出、查看、下载云端媒体资源，上传本地图片/视频/音频，以及浏览素材库摘要。" },
    { id: "model_task", label: "模型与任务", description: "动态检索账号可用文本/图片/视频模型、查看实时参数约束 Schema、轮询阻塞等待任务完成。" },
    { id: "skill_mcp", label: "Skill 与 MCP", description: "一键安装多文件 Agent Skill Pack、探测本机 Agent 状态、启动或自动配置 stdio MCP。" },
    { id: "daemon", label: "信任与守护进程", description: "配置本机授权目录与 Shell 确认模式，启动后台长连接让云端影绘 Agent 调度本机。" },
];

export const MCP_TOOLS_LIST: McpToolDoc[] = [
    { name: "yingpix_whoami", category: "账号", params: "无", description: "读取当前已绑定账号信息、角色、设备状态、积分余额摘要与功能开关" },
    { name: "yingpix_wallet_balance", category: "账号", params: "无", description: "查询当前可用积分、冻结积分与计费开关" },
    { name: "yingpix_list_canvases", category: "画布", params: "search?: string, page?: int, limit?: int", description: "按关键词与分页列出在线画布摘要" },
    { name: "yingpix_create_canvas", category: "画布", params: "title: string, description?: string", description: "新建空白在线画布，返回 canvasId 与初始 revision" },
    { name: "yingpix_get_canvas", category: "画布", params: "canvasId: string, mode?: 'summary'|'full', nodeId?: string", description: "默认 summary 省上下文；传 nodeId 精准拉取单节点完整正文；full 返回全量" },
    { name: "yingpix_apply_canvas_ops", category: "画布", params: "canvasId: string, expectedRevision?: int, ops: Op[]", description: "原子批量执行 1~25 项 add_node / update_node / connect_nodes / delete_node，支持自动排版与连线" },
    { name: "yingpix_list_dramas", category: "短剧", params: "status?: string, page?: int, limit?: int", description: "列出账号下短剧项目列表与制作进度" },
    { name: "yingpix_get_drama", category: "短剧", params: "dramaId: string", description: "读取短剧项目详情、配置与分集状态汇总" },
    { name: "yingpix_get_drama_episode", category: "短剧", params: "dramaId: string, episodeRef: string", description: "读取单集剧本、剧情段与全部分镜（episodeRef 可传 episodeId 或 1-based 集号如 '1'）" },
    { name: "yingpix_list_drama_casts", category: "短剧", params: "dramaId: string", description: "列出角色、场景、道具定妆档案与参考图 resourceId" },
    { name: "yingpix_create_drama", category: "短剧", params: "name: string, sourceText: string, inputFormat?: string, stylePrompt?: string, autoStart?: bool", description: "导入小说/剧本/分镜创建短剧草稿（可选自动开工）" },
    { name: "yingpix_drama_action", category: "短剧", params: "dramaId: string, action: 'start'|'pause'|'retry', scope?: 'all'|'images'|'videos'", description: "启动、暂停或按范围重试短剧失败项（高消耗前需向用户确认）" },
    { name: "yingpix_list_resources", category: "资源", params: "kind?: 'image'|'video'|'audio'|'file', limit?: int", description: "列出云端媒体资源与 resourceId" },
    { name: "yingpix_get_resource", category: "资源", params: "resourceId: string", description: "获取单个资源的尺寸、时长、MIME 类型与状态" },
    { name: "yingpix_list_assets", category: "素材", params: "limit?: int", description: "列出账号素材库元数据摘要" },
    { name: "yingpix_list_models", category: "模型", params: "capability?: 'text'|'image'|'video', search?: string", description: "动态探索当前账号可用的文本/图片/视频模型清单" },
    { name: "yingpix_get_model_schema", category: "模型", params: "modelId: string", description: "读取模型实时支持的画幅、时长、分辨率与参考图上限" },
    { name: "yingpix_get_task", category: "任务", params: "taskId: string", description: "查询异步生成任务的状态、阶段、进度与错误信息" },
];

export const AGENT_INTEGRATION_GUIDES: AgentIntegrationGuide[] = [
    {
        id: "claude",
        name: "Claude Code",
        badge: "Skill + stdio MCP + CLI",
        modes: ["多文件 Skill Pack", "stdio MCP (18 工具)", "yc CLI"],
        skillPath: "~/.claude/skills/yingpix-bridge/",
        mcpConfigPath: "~/.claude.json (mcpServers.yingpix)",
        summary: "同时支持多文件 Skill（自动按需加载 references/*.md）与用户级 stdio MCP，推荐双装：MCP 负责高频低延迟读写，CLI 负责文件上传/下载与批量脚本。",
        quickInstallTitle: "一键安装多文件 Skill Pack 与注册 stdio MCP",
        quickInstallCode: (origin) => `# 1. 拉取完整多文件 Skill Pack（含 SKILL.md 与 5 份 references 手册）
yp skill install --target claude --server ${origin}

# 2. 注册用户级 stdio MCP（方式 A：通过 claude 官方命令）
claude mcp add --scope user --transport stdio yingpix -- yingpix-bridge mcp

#    或（方式 B：由 yingpix-bridge 安全写入 ~/.claude.json，保留原有配置）
yp mcp-config --install claude

# 3. 检查接入状态
yp skill status`,
        manualConfigTitle: "手动配置参考 (~/.claude.json 片段)",
        manualConfigCode: () => `{
  "mcpServers": {
    "yingpix": {
      "command": "yingpix-bridge",
      "args": ["mcp"]
    }
  }
}`,
        verifyPrompt: "帮我检查当前影绘账号信息和积分余额，并列出最近 5 个画布。",
        tips: [
            "新开一个 Claude Code 会话后，Claude 会自动发现 ~/.claude/skills/yingpix-bridge/SKILL.md 和 18 个 yingpix_* MCP 工具。",
            "桌面端用户也可以直接在「影绘 Bridge 桌面端 → Agent 与 CLI 接入」里点击 Claude Code 卡片的「安装 Skill」与「配置 MCP」。",
        ],
    },
    {
        id: "codex",
        name: "Codex CLI",
        badge: "Skill + TOML MCP + CLI",
        modes: ["多文件 Skill Pack", "stdio MCP (18 工具)", "yc CLI"],
        skillPath: "~/.agents/skills/yingpix-bridge/",
        mcpConfigPath: "~/.codex/config.toml ([mcp_servers.yingpix])",
        summary: "Codex CLI 原生读取 ~/.agents/skills/ 与 ~/.codex/config.toml。使用 yp 一键写入会自动幂等更新 [mcp_servers.yingpix]，不破坏其他 TOML 配置。",
        quickInstallTitle: "一键安装 Skill Pack 与 Codex MCP",
        quickInstallCode: (origin) => `# 1. 安装 Skill Pack 到 ~/.agents/skills/yingpix-bridge/
yp skill install --target codex --server ${origin}

# 2. 注册 stdio MCP（方式 A：通过 codex 官方命令）
codex mcp add yingpix -- yingpix-bridge mcp

#    或（方式 B：自动幂等写入 ~/.codex/config.toml）
yp mcp-config --install codex

# 3. 验证检测结果
yp skill status`,
        manualConfigTitle: "手动配置参考 (~/.codex/config.toml 片段)",
        manualConfigCode: () => `[mcp_servers.yingpix]
command = "yingpix-bridge"
args = ["mcp"]`,
        verifyPrompt: "用 yingpix 查看我当前的短剧项目列表，并把最近一个项目的角色定妆列出来。",
        tips: ["如果 yingpix-bridge 不在默认 PATH 中，运行 yp mcp-config 会打印当前二进制的绝对路径，直接填进 command 字段即可。", "Codex CLI 执行长文本剧本导入或批量节点编排时，优先使用 yp canvas batch --file ops.json --json。"],
    },
    {
        id: "cursor",
        name: "Cursor",
        badge: "Skill + mcp.json + CLI",
        modes: ["多文件 Skill Pack", "stdio MCP (18 工具)", "终端 yp CLI"],
        skillPath: "~/.cursor/skills/yingpix-bridge/",
        mcpConfigPath: "~/.cursor/mcp.json (mcpServers.yingpix)",
        summary: "Cursor 支持全局 ~/.cursor/skills/ 技能包与 ~/.cursor/mcp.json 工具配置；配置完成后在 Cursor Settings → Tools & MCP 中可见绿灯与 18 个工具。",
        quickInstallTitle: "一键安装 Cursor Skill 与写入 ~/.cursor/mcp.json",
        quickInstallCode: (origin) => `# 1. 安装多文件 Skill Pack 到 ~/.cursor/skills/yingpix-bridge/
yp skill install --target cursor --server ${origin}

# 2. 安全合并写入 ~/.cursor/mcp.json（自动保留你已有的其他 MCP 服务）
yp mcp-config --install cursor

# 3. 查看本机二进制绝对路径（若 Cursor 找不到 PATH 可改填绝对路径）
yp mcp-config`,
        manualConfigTitle: "手动配置参考 (~/.cursor/mcp.json)",
        manualConfigCode: () => `{
  "mcpServers": {
    "yingpix": {
      "command": "/Users/你的用户名/.local/bin/yingpix-bridge",
      "args": ["mcp"]
    }
  }
}`,
        verifyPrompt: "在影绘新建一个标题为「第1集分镜试验」的画布，并添加 3 个相连的镜头节点。",
        tips: ["macOS GUI 启动的 Cursor 有时不继承 zsh 的 ~/.local/bin PATH，建议通过 yp mcp-config --install cursor 写入绝对路径。", "修改 ~/.cursor/mcp.json 后，在 Cursor Settings → MCP 点击刷新按钮即可载入全部 18 个工具。"],
    },
    {
        id: "antigravity",
        name: "Antigravity",
        badge: "Skill + mcp_config.json + CLI",
        modes: ["多文件 Skill Pack", "stdio MCP (18 工具)", "yc CLI"],
        skillPath: "~/.gemini/antigravity/skills/yingpix-bridge/",
        mcpConfigPath: "~/.gemini/antigravity/mcp_config.json (mcpServers.yingpix)",
        summary: "原生适配 Antigravity 技能目录与 MCP 配置格式，支持从云端自动拉取完整多文件技能包并按需查阅 5 份专题 Playbook。",
        quickInstallTitle: "一键安装 Antigravity Skill 与 MCP",
        quickInstallCode: (origin) => `# 1. 安装多文件 Skill Pack 到 ~/.gemini/antigravity/skills/yingpix-bridge/
yp skill install --target antigravity --server ${origin}

# 2. 合并写入 ~/.gemini/antigravity/mcp_config.json
yp mcp-config --install antigravity

# 3. 确认状态
yp skill status`,
        manualConfigTitle: "手动配置参考 (~/.gemini/antigravity/mcp_config.json)",
        manualConfigCode: () => `{
  "mcpServers": {
    "yingpix": {
      "command": "yingpix-bridge",
      "args": ["mcp"]
    }
  }
}`,
        verifyPrompt: "检查影绘账号余额，查询当前可用的视频模型 schema，并读取默认画布摘要。",
        tips: ["Antigravity 会先加载 SKILL.md（仅约 1KB），遇到画布编排、短剧或排障需求时再按需读取 references/*.md，显著节省上下文。"],
    },
    {
        id: "windsurf",
        name: "Windsurf",
        badge: "mcp_config.json + CLI Skill",
        modes: ["stdio MCP (18 工具)", "yc CLI", "通用 Skill"],
        skillPath: "~/.agents/skills/yingpix-bridge/",
        mcpConfigPath: "~/.codeium/windsurf/mcp_config.json",
        summary: "Windsurf 通过 ~/.codeium/windsurf/mcp_config.json 接入 stdio MCP，并可在 Cascade 终端中直接调用 yp CLI 命令完成媒体上传、下载与批量排版。",
        quickInstallTitle: "安装通用 Skill 并获取二进制路径",
        quickInstallCode: (origin) => `# 1. 安装 Skill Pack 到通用目录 ~/.agents/skills/yingpix-bridge/
yp skill install --target codex --server ${origin}

# 2. 获取 yingpix-bridge 绝对路径，填入 Windsurf MCP 配置
yp mcp-config`,
        manualConfigTitle: "Windsurf MCP 配置 (~/.codeium/windsurf/mcp_config.json)",
        manualConfigCode: () => `{
  "mcpServers": {
    "yingpix": {
      "command": "/Users/你的用户名/.local/bin/yingpix-bridge",
      "args": ["mcp"]
    }
  }
}`,
        verifyPrompt: "先调用 yingpix_whoami 确认账号，再把本地 ./shots/01.png 用 yp resource upload 上传并挂到画布里。",
        tips: ["在 Windsurf Settings → Cascade → MCP Servers 点击 Refresh 后即可看到 18 个 yingpix_* 工具。"],
    },
    {
        id: "openclaw",
        name: "OpenClaw / 其他 Agent",
        badge: "Skill Pack + CLI-First",
        modes: ["多文件 Skill Pack", "yc CLI (--json)", "云端 JSON 技能包"],
        skillPath: "~/.openclaw/skills/yingpix-bridge/",
        mcpConfigPath: "无需额外配置（直接调用 yp CLI 或任意 stdio MCP 客户端）",
        summary: "对于 OpenClaw、自研 Agent 或脚本编排引擎，推荐 CLI-First 模式：零常驻进程，每次调用带 --json 输出严格结构化结果并按退出码 0/2/3/4/5 判定分支。",
        quickInstallTitle: "安装 OpenClaw Skill Pack 或一次性武装全部本机 Agent",
        quickInstallCode: (origin) => `# 安装到 OpenClaw 技能目录
yp skill install --target openclaw --server ${origin}

# 或一次性为本机全部 5 类 Agent 安装最新多文件 Skill Pack
yp skill install --target all --server ${origin}

# 也可直接通过 HTTP 拉取完整多文件技能包 JSON（无需登录）
curl -fsSL ${origin}/api/bridge/download/skill-bundle.json`,
        manualConfigTitle: "自研 Agent / 脚本标准调用范式",
        manualConfigCode: () => `# 1. 检查认证态（退出码 3 表示未绑定）
yp account whoami --json

# 2. 创建画布并捕获 ID
CID=$(yc canvas create --title "自动化分镜板" --use -q)

# 3. 批量原子提交节点（stdin 管道传入）
cat ops.json | yp canvas batch "$CID" --file - --json`,
        verifyPrompt: "使用 yp --json 检查影绘余额，读取我的画布列表，并把最近画布的摘要输出成表格。",
        tips: ["任何支持执行 shell 命令的 Agent 只要装上 ~/.openclaw/skills/yingpix-bridge/ 即可开箱操控全套影绘工作台。", '如果 Agent 自身支持 MCP，只需将其 stdio command 指向 yingpix-bridge、args 设为 ["mcp"] 即可获得 18 个原生工具。'],
    },
];

export function buildCliCommands(origin: string): CliCommandDoc[] {
    return [
        // ==================== 1. 账号与上下文 ====================
        {
            id: "login",
            domain: "account",
            command: "yc login --server <url> [--name <设备名>] [--no-browser]",
            aliases: ["yingpix-bridge login"],
            summary: "通过浏览器扫码/配对码绑定当前设备与影绘账号，生成本机 Ed25519 密钥对并将 Token 安全存入系统密钥库。",
            notes: "配对过程绝不需要输入密码或复制 Cookie；绑定后 accessToken 过期会在任意 CLI/MCP 调用时自动用私钥签名旋转刷新。",
            params: [
                { name: "--server", type: "url", required: true, description: "影绘站点根地址，必须以 http:// 或 https:// 开头" },
                { name: "--name", type: "string", defaultValue: "本机主机名", description: "设备在影绘网页端显示的自定义名称" },
                { name: "--no-browser", type: "boolean", defaultValue: "false", description: "不自动打开浏览器（适合 SSH 远程机或无头 Linux GPU 服务器）" },
            ],
            examples: [
                { label: "常规绑定（自动拉起浏览器）", command: `yp login --server ${origin} --name "主力工作站"` },
                { label: "无头 Linux 服务器绑定", command: `yp login --server ${origin} --no-browser` },
            ],
        },
        {
            id: "account-whoami",
            domain: "account",
            command: "yc account whoami [--json] [-q]",
            aliases: ["yc whoami"],
            summary: "查询当前已绑定账号信息、角色、设备 ID、积分余额摘要与站点功能开关（localBridge / shortDrama）。",
            notes: "Agent 开始任何任务前推荐优先执行此命令确认登录态与余额；未绑定或凭证失效时返回退出码 3。",
            params: [],
            examples: [
                { label: "可读视图查看当前账号", command: "yc account whoami" },
                { label: "JSON 输出（供 Agent 解析）", command: "yc account whoami --json" },
                { label: "仅输出 userId", command: "yc whoami -q" },
            ],
            sampleOutput: `{
  "userId": "usr_01...",
  "username": "alice",
  "userDisplayName": "Alice",
  "role": "user",
  "deviceId": "dev_01...",
  "deviceName": "Studio Mac",
  "wallet": { "balanceCredits": 128.5, "frozenCredits": 0, "creditsEnabled": true },
  "features": { "localBridge": true, "shortDrama": true }
}`,
        },
        {
            id: "account-balance",
            domain: "account",
            command: "yc account balance [--json] [-q]",
            aliases: ["yc balance"],
            summary: "查询当前账号的可用积分、冻结积分、微积分精度数值及站点计费开关状态。",
            params: [],
            examples: [
                { label: "查看积分余额", command: "yc account balance" },
                { label: "脚本获取纯数字余额", command: "BAL=$(yc balance -q)" },
                { label: "结构化 JSON 输出", command: "yc account balance --json" },
            ],
        },
        {
            id: "logout",
            domain: "account",
            command: "yc logout [--remote] [--json]",
            summary: "清除本机绑定配置与系统密钥库中的设备凭证；加 --remote 会同步吊销云端设备授权。",
            params: [{ name: "--remote", type: "boolean", defaultValue: "false", description: "同时向云端发送 POST /api/bridge/v1/unpair 吊销该设备" }],
            examples: [
                { label: "仅清理本机凭证", command: "yc logout" },
                { label: "清理本机并吊销云端授权", command: "yc logout --remote" },
            ],
        },
        {
            id: "context-show",
            domain: "account",
            command: "yc context show [--json] [-q]",
            summary: "查看当前生效的默认画布 ID 与默认短剧项目 ID（优先级：命令行显式参数 > 环境变量 YINGCE_CANVAS_ID / YINGCE_DRAMA_ID > ~/.yingpix-bridge/context.json）。",
            params: [],
            examples: [
                { label: "查看当前工作上下文", command: "yc context show" },
                { label: "以 JSON 查看", command: "yc context show --json" },
            ],
        },
        {
            id: "status-doctor",
            domain: "account",
            command: "yc status / yp doctor / yp version",
            summary: "status 查看本地绑定、密钥库与信任范围摘要；doctor 探测 CPU/GPU/内存/磁盘、剪映草稿与本地软件；version 输出版本与架构。",
            params: [],
            examples: [
                { label: "本地状态 JSON", command: "yc status --json" },
                { label: "本机硬件与环境自检", command: "yc doctor" },
                { label: "查看 CLI 版本", command: "yc version --json" },
            ],
        },

        // ==================== 2. 画布与节点 ====================
        {
            id: "canvas-list",
            domain: "canvas",
            command: "yc canvas list [--search <关键词>] [--page <页码>] [--limit <条数>]",
            aliases: ["yc canvas ls"],
            summary: "分页列出当前账号下的在线画布摘要（含 ID、标题、节点数、当前 revision 与更新时间）。",
            params: [
                { name: "--search", type: "string", description: "按画布标题关键词模糊搜索" },
                { name: "--page", type: "int", defaultValue: "1", description: "页码（从 1 开始）" },
                { name: "--limit", type: "int", defaultValue: "20", description: "单页返回数量（最大 50）" },
            ],
            examples: [
                { label: "列出最近 20 个画布", command: "yc canvas list" },
                { label: "按关键词搜索并输出 JSON", command: 'yc canvas list --search "第1集" --limit 10 --json' },
                { label: "仅输出画布 ID 列表", command: "yc canvas list -q" },
            ],
        },
        {
            id: "canvas-create",
            domain: "canvas",
            command: "yc canvas create --title <标题> [--desc <说明>] [--use]",
            aliases: ["yc canvas new"],
            summary: "在当前账号下新建一块空白在线画布，返回 canvasId 与初始 revision；传 --use 可同时切换为默认画布。",
            params: [
                { name: "--title", type: "string", required: true, description: "画布标题（也可直接作为第一个位置参数传入）" },
                { name: "--desc", type: "string", description: "画布描述或备注" },
                { name: "--use", type: "boolean", defaultValue: "false", description: "创建成功后自动写入 context.json 设为默认画布" },
            ],
            examples: [
                { label: "创建画布并设为默认", command: 'yc canvas create --title "暴雨夜第1集分镜板" --desc "前期分镜" --use' },
                { label: "静默创建并捕获 canvasId", command: 'CID=$(yc canvas create --title "测试画布" --use -q)' },
            ],
        },
        {
            id: "canvas-use",
            domain: "canvas",
            command: "yc canvas use <canvasId>",
            summary: "将指定画布设为当前默认工作画布，后续 canvas get / node / connect / batch 命令均可省略 canvasId。",
            params: [{ name: "<canvasId>", type: "string", required: true, description: "目标画布 ID" }],
            examples: [{ label: "切换默认画布", command: "yc canvas use canvas_01abc..." }],
        },
        {
            id: "canvas-get",
            domain: "canvas",
            command: "yc canvas get [canvasId] [--summary | --full] [--out <文件路径>]",
            summary: "读取画布内容与最新 revision。默认 summary 模式截断超长正文以节省 Agent 上下文；full 模式导出全部节点与连线。",
            params: [
                { name: "[canvasId]", type: "string", defaultValue: "默认画布", description: "目标画布 ID；省略时使用 context.json 或 YINGCE_CANVAS_ID" },
                { name: "--summary", type: "boolean", defaultValue: "true", description: "摘要模式（返回节点 ID、类型、标题、resourceId 与截断正文）" },
                { name: "--full", type: "boolean", defaultValue: "false", description: "全量模式（返回完整未截断节点与连线 JSON）" },
                { name: "--out", type: "path", description: "将结果 JSON 直接保存到本地文件而不打印到终端" },
            ],
            examples: [
                { label: "读取默认画布摘要", command: "yc canvas get --summary --json" },
                { label: "导出指定画布全量 JSON 到本地备份", command: "yc canvas get canvas_01abc --full --out ./canvas-backup.json" },
            ],
        },
        {
            id: "canvas-node-get",
            domain: "canvas",
            command: "yc canvas node get [canvasId] <nodeId>",
            summary: "精准读取画布中单个节点的完整未截断正文、绑定 resourceId 与元数据（最省 Token 的内容读取方式）。",
            params: [
                { name: "[canvasId]", type: "string", defaultValue: "默认画布", description: "可选；传 1 个位置参数时视作 nodeId 并使用默认画布" },
                { name: "<nodeId>", type: "string", required: true, description: "节点 ID" },
            ],
            examples: [
                { label: "从默认画布读取单节点完整正文", command: "yc canvas node get n_script --json" },
                { label: "仅输出节点纯文本内容", command: "yc canvas node get n_script -q" },
                { label: "指定画布与节点 ID", command: "yc canvas node get canvas_01abc n_shot_01" },
            ],
        },
        {
            id: "canvas-node-add",
            domain: "canvas",
            command: "yc canvas node add [canvasId] --type <类型> --title <标题> [选项...]",
            summary: "向画布添加一个节点，支持长文本文件/管道输入、本地图片/视频一键上传并挂载、自动防重叠排版与自动连线。",
            notes: "若不传 --x / --y，服务端会自动按现有节点边界计算无重叠坐标；指定 --after <nodeId> 会自动排在该节点右侧。",
            params: [
                { name: "[canvasId]", type: "string", defaultValue: "默认画布", description: "目标画布 ID（可省略）" },
                { name: "--type", type: "enum", defaultValue: "text", description: "节点类型：text | image | video | audio | note" },
                { name: "--title", type: "string", description: "节点标题" },
                { name: "--id", type: "string", description: "可选：自定义节点 ID（省略时自动生成）" },
                { name: "--content", type: "string", description: "文本正文内容；传 - 表示从标准输入 stdin 读取" },
                { name: "--content-file", type: "path", description: "从本地文件读取文本正文（支持最多 32000 字，传 - 读 stdin）" },
                { name: "--resource", type: "string", description: "绑定已存在的云端 resourceId（服务端自动校验归属）" },
                { name: "--upload", type: "path", description: "自动上传本地图片/视频/音频文件并直接绑定到新节点" },
                { name: "--after", type: "string", description: "将新节点自动排版到指定 nodeId 的右侧" },
                { name: "--connect-from", type: "string", description: "创建节点后自动建立一条 from → 新节点 的连线" },
                { name: "--auto-layout", type: "boolean", defaultValue: "true(未传x/y)", description: "强制使用自动无重叠排版" },
                { name: "--x / --y", type: "float", description: "显式指定画布坐标 X / Y" },
                { name: "--rev", type: "int64", defaultValue: "0", description: "乐观锁 expectedRevision（传 >0 时开启冲突校验，冲突返回退出码 4）" },
            ],
            examples: [
                { label: "从 Markdown 文件添加剧本节点", command: 'yc canvas node add --type text --id n_ep1 --title "第1集剧本" --content-file ./ep1.md' },
                { label: "一键上传本地成图并连线到剧本右侧", command: 'yc canvas node add --type image --title "镜01起幅" --upload ./shot01.png --after n_ep1 --connect-from n_ep1' },
                { label: "从管道创建提示词节点", command: 'echo "暴雨夜古巷，霓虹冷暖撞色" | yp canvas node add --type note --title "画面氛围" --content -' },
            ],
        },
        {
            id: "canvas-node-update",
            domain: "canvas",
            command: "yc canvas node update [canvasId] <nodeId> [--title ...] [--content ...] [--content-file ...] [--x N] [--y N] [--rev N]",
            summary: "增量更新画布中已有节点的标题、正文内容或坐标（只修改显式传入的字段）。",
            params: [
                { name: "[canvasId]", type: "string", defaultValue: "默认画布", description: "可选；传 1 个位置参数时默认使用 context 画布" },
                { name: "<nodeId>", type: "string", required: true, description: "要修改的节点 ID" },
                { name: "--title", type: "string", description: "新的节点标题" },
                { name: "--content / --content-file", type: "string / path", description: "新的节点正文或本地文件路径（支持 - 读 stdin）" },
                { name: "--x / --y", type: "float", description: "新的坐标位置" },
                { name: "--rev", type: "int64", defaultValue: "0", description: "期望的画布 revision" },
            ],
            examples: [{ label: "更新节点标题与正文", command: 'yc canvas node update n_ep1 --title "第1集剧本（定稿）" --content-file ./ep1-final.md' }],
        },
        {
            id: "canvas-node-delete",
            domain: "canvas",
            command: "yc canvas node delete [canvasId] <nodeId> [--rev N]",
            aliases: ["yc canvas node rm"],
            summary: "从画布删除指定节点。",
            params: [
                { name: "[canvasId]", type: "string", defaultValue: "默认画布", description: "目标画布 ID（可省略）" },
                { name: "<nodeId>", type: "string", required: true, description: "要删除的节点 ID" },
                { name: "--rev", type: "int64", defaultValue: "0", description: "期望的画布 revision" },
            ],
            examples: [{ label: "删除指定节点", command: "yc canvas node delete n_old_draft --rev 5" }],
        },
        {
            id: "canvas-connect",
            domain: "canvas",
            command: "yc canvas connect [canvasId] --from <nodeA> --to <nodeB> [--rev N]",
            summary: "在两个已有画布节点之间创建一条有向连线。",
            params: [
                { name: "[canvasId]", type: "string", defaultValue: "默认画布", description: "目标画布 ID（可省略）" },
                { name: "--from", type: "string", required: true, description: "源节点 ID" },
                { name: "--to", type: "string", required: true, description: "目标节点 ID" },
                { name: "--rev", type: "int64", defaultValue: "0", description: "期望的画布 revision" },
            ],
            examples: [{ label: "连接剧本节点到分镜图节点", command: "yc canvas connect --from n_ep1 --to n_shot_01" }],
        },
        {
            id: "canvas-batch",
            domain: "canvas",
            command: "yc canvas batch [canvasId] --file <ops.json | -> [--rev N]",
            summary: "一次原子提交 1~25 项画布操作（add_node / update_node / connect_nodes / delete_node），避免多次往返与中间版本冲突。",
            notes: '文件支持 {"expectedRevision": 3, "ops": [...]} 对象格式，也兼容直接传入 [...] 裸数组。',
            params: [
                { name: "[canvasId]", type: "string", defaultValue: "默认画布", description: "目标画布 ID（可省略）" },
                { name: "--file", type: "path", required: true, description: "包含 ops 数组的 JSON 文件路径；传 - 从 stdin 读取" },
                { name: "--rev", type: "int64", defaultValue: "0", description: "可选：覆盖 JSON 中的 expectedRevision" },
            ],
            examples: [
                { label: "从文件原子提交多节点与连线", command: "yc canvas batch --file ./storyboard-ops.json --rev 3 --json" },
                {
                    label: "通过 stdin 管道直接提交",
                    command: `yp canvas batch --file - --json <<'EOF'
{
  "expectedRevision": 1,
  "ops": [
    { "type": "add_node", "nodeId": "n1", "nodeType": "text", "title": "分镜01", "content": "特写：雨滴打在青石板上" },
    { "type": "add_node", "nodeId": "n2", "nodeType": "image", "title": "起幅图", "afterNodeId": "n1", "connectFrom": "n1" }
  ]
}
EOF`,
                },
            ],
        },

        // ==================== 3. 短剧流水线 ====================
        {
            id: "drama-list",
            domain: "drama",
            command: "yc drama list [--status <状态>] [--page <页码>] [--limit <条数>]",
            aliases: ["yc drama ls"],
            summary: "列出当前账号下的短剧项目列表、当前状态、总集数与更新时间。",
            params: [
                { name: "--status", type: "string", description: "可选状态过滤（如 draft / running / paused / completed）" },
                { name: "--page", type: "int", defaultValue: "1", description: "页码" },
                { name: "--limit", type: "int", defaultValue: "20", description: "数量上限（最大 50）" },
            ],
            examples: [
                { label: "列出全部短剧项目", command: "yc drama list" },
                { label: "JSON 格式列出进行中项目", command: "yc drama list --status running --json" },
            ],
        },
        {
            id: "drama-use-get",
            domain: "drama",
            command: "yc drama use <dramaId> / yp drama get [dramaId]",
            summary: "drama use 绑定默认短剧上下文；drama get 获取项目详情、配置与全部分集状态汇总。",
            params: [{ name: "<dramaId>", type: "string", required: true, description: "短剧项目 ID（drama get 省略时读默认上下文）" }],
            examples: [
                { label: "切换默认短剧并查看总览", command: "yc drama use drama_01xyz && yp drama get" },
                { label: "以 JSON 获取完整项目汇总", command: "yc drama get drama_01xyz --json" },
            ],
        },
        {
            id: "drama-episodes",
            domain: "drama",
            command: "yc drama episodes [dramaId] / yp drama episode get [dramaId] <episodeId|集号>",
            summary: "episodes 列出全部分集；episode get 读取单集剧本、剧情段与全部分镜镜头详情（支持直接传 1-based 集号如 1）。",
            params: [
                { name: "[dramaId]", type: "string", defaultValue: "默认短剧", description: "短剧项目 ID（省略时读 context.json）" },
                { name: "<episodeId|集号>", type: "string | int", required: true, description: "分集 ID，或直接传第几集的数字（例如 1）" },
            ],
            examples: [
                { label: "列出默认短剧全部分集", command: "yc drama episodes" },
                { label: "按集号查看第 1 集所有镜头", command: "yc drama episode get 1 --json" },
                { label: "按指定项目和分集 ID 查询", command: "yc drama episode get drama_01xyz ep_01abc" },
            ],
        },
        {
            id: "drama-casts",
            domain: "drama",
            command: "yc drama casts [dramaId]",
            summary: "列出短剧项目下的角色、场景、道具定妆档案及其定妆图 resourceId。",
            params: [{ name: "[dramaId]", type: "string", defaultValue: "默认短剧", description: "短剧项目 ID（可省略）" }],
            examples: [
                { label: "查看角色与场景定妆表", command: "yc drama casts" },
                { label: "JSON 输出（供提取定妆图 resourceId 下载）", command: "yc drama casts --json" },
            ],
        },
        {
            id: "drama-create",
            domain: "drama",
            command: "yc drama create --name <项目名> (--file <文件> | --text <正文>) [--format novel|script|storyboard] [--style <画风>] [--start] [--use]",
            summary: "从本地小说/剧本/分镜文件或标准输入创建短剧项目草稿，支持创建后立即开工或设为默认上下文。",
            params: [
                { name: "--name", type: "string", required: true, description: "短剧项目名称" },
                { name: "--file", type: "path", description: "本地正文文件路径（支持 UTF-8 文本/MD，传 - 从 stdin 读取；与 --text 二选一）" },
                { name: "--text", type: "string", description: "直接传入小说/剧本/分镜正文" },
                { name: "--format", type: "enum", defaultValue: "novel", description: "输入格式：novel（小说原文）| script（剧本）| storyboard（分镜表）" },
                { name: "--style", type: "string", description: "可选：画面风格提示词" },
                { name: "--start", type: "boolean", defaultValue: "false", description: "创建后立即启动自动生产流水线（会消耗积分，建议先确认余额）" },
                { name: "--use", type: "boolean", defaultValue: "false", description: "创建后设为当前默认短剧项目" },
            ],
            examples: [
                { label: "导入本地小说创建草稿并设为默认", command: 'yc drama create --name "暴雨夜退婚" --file ./novel.txt --format novel --use' },
                { label: "导入剧本并指定电影感画风", command: 'yc drama create --name "霓虹暗影" --file ./script.md --format script --style "赛博朋克写实电影质感"' },
            ],
        },
        {
            id: "drama-actions",
            domain: "drama",
            command: "yc drama start|pause|retry [dramaId] [--scope all|images|videos]",
            summary: "控制短剧流水线启停，或按范围一键重试失败的定妆图/分镜图/视频镜头。",
            notes: "start 与 retry 属于计费操作，Agent 调用前应先用 yp account balance 向用户确认余额与范围。",
            params: [
                { name: "[dramaId]", type: "string", defaultValue: "默认短剧", description: "短剧项目 ID（可省略）" },
                { name: "--scope", type: "enum", defaultValue: "all", description: "仅 retry 支持：all（全部失败项）| images（仅图片）| videos（仅视频）" },
            ],
            examples: [
                { label: "启动短剧流水线", command: "yc drama start" },
                { label: "暂停正在执行的项目", command: "yc drama pause drama_01xyz" },
                { label: "仅重试失败的视频镜头", command: "yc drama retry --scope videos --json" },
            ],
        },

        // ==================== 4. 资源与素材 ====================
        {
            id: "resource-list-get",
            domain: "resource",
            command: "yc resource list [--kind image|video|audio|file] [--limit 20] / yp resource get <resourceId>",
            aliases: ["yc resource ls"],
            summary: "列出云端媒体资源或查询单个资源的尺寸、时长、MIME 类型、文件大小与状态。",
            params: [
                { name: "--kind", type: "enum", description: "可选过滤：image | video | audio | file" },
                { name: "--limit", type: "int", defaultValue: "20", description: "返回条数上限（最大 50）" },
                { name: "<resourceId>", type: "string", required: true, description: "resource get 的目标资源 ID" },
            ],
            examples: [
                { label: "列出最近 20 个视频资源", command: "yc resource list --kind video --limit 20" },
                { label: "查询单资源元数据", command: "yc resource get res_01abc --json" },
            ],
        },
        {
            id: "resource-download",
            domain: "resource",
            command: "yc resource download <resourceId> [-o <目录或文件路径>]",
            aliases: ["yc resource dl"],
            summary: "将云端图片、视频或音频流式下载到本地（支持 401 自动刷新与断点临时文件保护），供本地 FFmpeg / Blender / 剪映精修。",
            params: [
                { name: "<resourceId>", type: "string", required: true, description: "要下载的资源 ID" },
                { name: "-o, --out", type: "path", defaultValue: ".", description: "输出目录（自动沿用云端文件名）或完整输出文件路径" },
            ],
            examples: [
                { label: "下载到工作目录", command: "yc resource download res_01abc -o ./work/" },
                { label: "下载并重命名", command: "yc resource download res_01abc --out ./work/shot01.mp4 --json" },
            ],
        },
        {
            id: "resource-upload",
            domain: "resource",
            command: "yc resource upload <localFile> [--kind image|video|audio|file]",
            aliases: ["yc resource up"],
            summary: "将本地渲染产物或参考图上传至影绘云端，返回新生成的 resourceId（可直接用于 yp canvas node add --resource）。",
            params: [
                { name: "<localFile>", type: "path", required: true, description: "本地文件路径" },
                { name: "--kind", type: "enum", description: "可选：image | video | audio | file（默认按后缀自动推断）" },
            ],
            examples: [
                { label: "上传本地精修视频并捕获 resourceId", command: "RID=$(yc resource upload ./work/final_cut.mp4 -q)" },
                { label: "上传并查看完整元数据 JSON", command: "yc resource upload ./render/hero.png --kind image --json" },
            ],
        },
        {
            id: "asset-list",
            domain: "resource",
            command: "yc asset list [--limit 20]",
            aliases: ["yc asset ls"],
            summary: "列出账号素材库中的资产元数据摘要（含类型、分类、标题与状态）。",
            params: [{ name: "--limit", type: "int", defaultValue: "20", description: "返回条数上限（最大 50）" }],
            examples: [{ label: "列出最近 20 个素材", command: "yc asset list --limit 20" }],
        },

        // ==================== 5. 模型与任务 ====================
        {
            id: "model-list",
            domain: "model_task",
            command: "yc model list [--capability text|image|video] [--search <关键词>]",
            aliases: ["yc model ls"],
            summary: "动态检索当前影绘账号可用的文本、图片与视频模型清单，避免硬编码过期模型 ID。",
            params: [
                { name: "--capability", type: "enum", description: "按能力过滤：text | image | video" },
                { name: "--search", type: "string", description: "按模型 ID 或展示名称搜索" },
            ],
            examples: [
                { label: "查看所有可用视频模型", command: "yc model list --capability video" },
                { label: "搜索含 seedance 的模型", command: "yc model list --search seedance --json" },
            ],
        },
        {
            id: "model-schema",
            domain: "model_task",
            command: "yc model schema <modelId>",
            aliases: ["yc model get"],
            summary: "查询指定模型实时支持的参数约束（支持画幅、时长范围、分辨率档位、参考图上限等），直接输出 JSON。",
            params: [{ name: "<modelId>", type: "string", required: true, description: "来自 yp model list 的模型 ID" }],
            examples: [{ label: "查看某视频模型支持的参数约束", command: "yc model schema doubao-seedance-1-0-pro" }],
        },
        {
            id: "task-get",
            domain: "model_task",
            command: "yc task get <taskId> [--wait] [--interval 3s] [--timeout 10m]",
            summary: "查询异步任务的状态、阶段、进度与错误；加 --wait 可持续轮询直到进入终态（completed / succeeded / failed / cancelled）。",
            params: [
                { name: "<taskId>", type: "string", required: true, description: "在线任务 ID" },
                { name: "--wait", type: "boolean", defaultValue: "false", description: "阻塞轮询直到任务结束（轮询过程日志写入 stderr，不污染 stdout JSON）" },
                { name: "--interval", type: "duration", defaultValue: "3s", description: "轮询间隔（Go duration 格式，如 2s、5s，最低 1s）" },
                { name: "--timeout", type: "duration", defaultValue: "10m", description: "最长等待超时时间（如 5m、15m）" },
            ],
            examples: [
                { label: "单次查询任务状态", command: "yc task get task_01abc --json" },
                { label: "等待视频生成完成再继续下一步", command: "yc task get task_01abc --wait --interval 5s --timeout 15m --json" },
            ],
        },

        // ==================== 6. Skill 与 MCP ====================
        {
            id: "skill-install",
            domain: "skill_mcp",
            command: "yc skill install [--target claude|codex|cursor|openclaw|antigravity|all] [--server <url>]",
            aliases: ["yc skill install-self"],
            summary: "从云端拉取最新多文件 Skill Pack（SKILL.md + 5 份 references 手册；离线自动使用内置兜底版）并安装到指定或全部本机 Agent。",
            params: [
                { name: "--target", type: "enum", defaultValue: "all", description: "目标 Agent：claude | codex | cursor | openclaw | antigravity | all" },
                { name: "--server", type: "url", defaultValue: "已绑定站点", description: "可选：覆盖拉取技能包的影绘站点域名" },
            ],
            examples: [
                { label: "一键安装到全部 5 类 Agent", command: `yp skill install --target all --server ${origin}` },
                { label: "仅为 Claude Code 更新技能包", command: "yc skill install --target claude --json" },
            ],
        },
        {
            id: "skill-status",
            domain: "skill_mcp",
            command: "yc skill status [--json]",
            summary: "自动扫描本机已安装的 Claude Code / Codex / Cursor / OpenClaw / Antigravity 目录、Skill 版本、MCP 接入状态及 CLI PATH 状态。",
            params: [],
            examples: [
                { label: "查看本机 Agent 接入全景表", command: "yc skill status" },
                { label: "输出 JSON 报告", command: "yc skill status --json" },
            ],
        },
        {
            id: "mcp-and-config",
            domain: "skill_mcp",
            command: "yc mcp / yp mcp-config [--install claude|codex|cursor|antigravity]",
            summary: "yc mcp 启动标准输入输出（stdio）MCP 服务暴露全部 18 个影绘工作台工具；yc mcp-config 打印配置命令或一键安全写入对应 Agent 配置文件。",
            params: [{ name: "--install", type: "enum", description: "（mcp-config）直接将 yingpix stdio MCP 合并写入目标 Agent 配置文件：claude | codex | cursor | antigravity" }],
            examples: [
                { label: "打印本机二进制接入命令", command: "yc mcp-config" },
                { label: "一键写入 Cursor 的 ~/.cursor/mcp.json", command: "yc mcp-config --install cursor" },
                { label: "一键写入 Codex 的 ~/.codex/config.toml", command: "yc mcp-config --install codex" },
            ],
        },

        // ==================== 7. 信任与守护进程 ====================
        {
            id: "grant",
            domain: "daemon",
            command: "yc grant show | add-root <alias> <path> [--shell] | shell <mode>",
            summary: "在本机划定云端影绘 Agent 可访问的工作目录别名与受控 Shell 模式；绝对路径与密钥永不上传云端。",
            params: [
                { name: "<alias>", type: "string", required: true, description: "（add-root）目录别名，如 work、renders，云端仅能看到别名" },
                { name: "<path>", type: "path", required: true, description: "（add-root）本机绝对目录路径" },
                { name: "--shell", type: "boolean", defaultValue: "false", description: "（add-root）允许在该目录内作为受控 Shell 工作目录" },
                { name: "<mode>", type: "enum", required: true, description: "（shell）模式：off（关闭）| workspace_confirm（目录内确认）| trusted_presets（仅固定预设）" },
            ],
            examples: [
                { label: "查看当前本机信任配置", command: "yc grant show" },
                { label: "添加工作目录并开启确认模式", command: "yp grant add-root work ~/Movies/yingpix --shell && yp grant shell workspace_confirm" },
            ],
        },
        {
            id: "start-update",
            domain: "daemon",
            command: "yc start / yp desktop-serve / yp update --base-url <url>",
            summary: "start 在无头 Linux / 终端中启动长连接守护进程；desktop-serve 供 Tauri 桌面壳以 sidecar 模式启动；update 打印版本更新命令。",
            params: [{ name: "--base-url", type: "url", required: true, description: "（update）Release 下载基址" }],
            examples: [{ label: "启动终端后台守护进程", command: "yc start" }],
        },
    ];
}
