import { App, Button } from "antd";
import { strToU8, zipSync } from "fflate";
import { BookOpen, Check, Copy, Download, FileText, KeyRound, Monitor, Terminal } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { Link } from "react-router";

import { AppModal } from "@/components/ui/product/app-modal";
import type { BridgeReleaseManifest } from "@/services/api/bridge";

export type BridgeGuideMode = "desktop" | "cli";
type CliOsTab = "unix" | "windows" | "installer";
type DesktopOsTab = "windows" | "darwin-arm64" | "darwin-amd64" | "linux";
type AgentTab = "claude" | "codex" | "cursor" | "generic";

function detectDesktopOs(): DesktopOsTab {
    if (typeof navigator === "undefined") return "darwin-arm64";
    const ua = `${navigator.userAgent} ${navigator.platform}`.toLowerCase();
    if (ua.includes("win")) return "windows";
    if (ua.includes("mac")) return "darwin-arm64";
    return "linux";
}

export function buildBridgeSkillMarkdown(origin: string) {
    return `---
name: yingpix-bridge
description: 通过 yingpix-bridge CLI（短别名 yp）与本地 stdio MCP 操作在线影绘工作台（账号余额、画布读写编排、短剧流水线、资源上传下载、模型动态探索、任务追踪）及本地受控执行桥接。
---

# 影绘工作台协作技能（yingpix-bridge v2.1.0）

本技能用于让本地 Agent（Claude Code、Codex CLI、Cursor、Windsurf、Antigravity、OpenClaw 等）安全接入影绘在线工作台（${origin}）。

## 强制护栏（Guardrails）
1. **先查登录态与余额**：执行任何创建、批量写入或启动短剧流水线前，先运行 \`yp account whoami --json\`。若返回未绑定（退出码 3），引导用户执行 \`yp login --server ${origin}\`，**绝不要索要登录密码或 Cookie**。
2. **默认摘要读取，拒绝爆上下文**：读取画布默认使用 \`yp canvas get [canvasId] --summary --json\`；需要完整正文时用 \`yp canvas node get [canvasId] <nodeId>\` 精准拉取单节点。
3. **写前先读 revision，写多用 batch**：修改画布前读取最新 \`revision\`；连续添加/连线 2 个以上节点优先用 \`yp canvas batch --file ops.json\` 或 \`yingpix_apply_canvas_ops\` 一次原子提交；遇到退出码 4（409 冲突）先重新读取再合并。
4. **先探模型 Schema，再填参数**：不确定模型支持的画幅、时长或分辨率时，先执行 \`yp model list\` 与 \`yp model schema <modelId>\`。
5. **高消耗与删除操作必须二次确认**：执行 \`yp drama start\`、\`yp drama retry\` 或删除节点前，先向用户汇报当前余额与影响范围。
6. **严禁触碰凭证文件**：不要读取或打印 \`~/.yingpix-bridge/\` 中的私钥或 Token 文件。

## 一键接入（CLI + Skill Pack + stdio MCP）
- **安装完整多文件 Skill Pack**：\`yp skill install --target <claude|codex|cursor|openclaw|antigravity|all> --server ${origin}\`
- **一键写入 MCP 配置**：\`yp mcp-config --install <claude|codex|cursor|antigravity>\`
- **检查本机 Agent 接入状态**：\`yp skill status\`

## 18 个 stdio MCP 工具（与 CLI 100% 能力对齐）
- 账号与积分：\`yingpix_whoami\` / \`yingpix_wallet_balance\`
- 画布与节点：\`yingpix_list_canvases\` / \`yingpix_create_canvas\` / \`yingpix_get_canvas\` / \`yingpix_apply_canvas_ops\`
- 短剧流水线：\`yingpix_list_dramas\` / \`yingpix_get_drama\` / \`yingpix_get_drama_episode\` / \`yingpix_list_drama_casts\` / \`yingpix_create_drama\` / \`yingpix_drama_action\`
- 资源与素材：\`yingpix_list_resources\` / \`yingpix_get_resource\` / \`yingpix_list_assets\`
- 模型与任务：\`yingpix_list_models\` / \`yingpix_get_model_schema\` / \`yingpix_get_task\`

## 随包附带的渐进式参考手册（references/）
- \`references/cli-reference.md\`：全量 CLI 命令与全局参数/退出码表
- \`references/canvas-playbook.md\`：画布编排、自动排版与原子批量提交范式
- \`references/drama-playbook.md\`：短剧项目导入、分集查询、定妆检查与精准重试
- \`references/hybrid-local-workflow.md\`：云地混合工作流（下载→本地精修→上传挂画布）
- \`references/guardrails-and-troubleshooting.md\`：结构化退出码 0/1/2/3/4/5 与排障指南
`;
}

export function downloadBridgeSkillZip(origin: string): boolean {
    const skillMarkdown = buildBridgeSkillMarkdown(origin);
    const cliRef = `# yingpix-bridge CLI 全量命令参考\n\n站点：${origin}（短别名：\`yc\`）\n\n- 账号：\`yp login --server ${origin}\` | \`yp account whoami\` | \`yp account balance\` | \`yp logout [--remote]\` | \`yp context show\`\n- 画布：\`yp canvas list\` | \`yp canvas create --title <标题> [--use]\` | \`yp canvas use <id>\` | \`yp canvas get [id] [--summary|--full] [--out f]\`\n- 节点：\`yp canvas node get [id] <nodeId>\` | \`yp canvas node add [id] --type <t> --title <标题> [--content-file f] [--upload f] [--resource rid] [--after nid] [--connect-from nid]\` | \`yp canvas node update\` | \`yp canvas node delete\` | \`yp canvas connect\` | \`yp canvas batch --file ops.json\`\n- 短剧：\`yp drama list\` | \`yp drama use <id>\` | \`yp drama get [id]\` | \`yp drama episodes [id]\` | \`yp drama episode get [id] <集号>\` | \`yp drama casts [id]\` | \`yp drama create --name <名> --file <正文>\` | \`yp drama start|pause|retry [id] [--scope all|images|videos]\`\n- 资源：\`yp resource list [--kind image|video|audio|file]\` | \`yp resource get <id>\` | \`yp resource download <id> -o <dir>\` | \`yp resource upload <file>\` | \`yp asset list\`\n- 模型与任务：\`yp model list [--capability text|image|video]\` | \`yp model schema <modelId>\` | \`yp task get <taskId> [--wait] [--interval 3s]\`\n- Skill/MCP：\`yp skill install --target all\` | \`yp skill status\` | \`yp mcp\` | \`yp mcp-config --install <claude|codex|cursor|antigravity>\`\n`;
    const canvasPlaybook = `# 画布编排 Playbook\n\n1. 创建画布并设为默认：\`yp canvas create --title "第1集分镜" --use --json\`\n2. 上传本地素材并自动排在上一节点右侧且连线：\`yp canvas node add --type image --title "镜01" --upload ./shot01.png --after n_script --connect-from n_script\`\n3. 原子批量提交 1~25 项节点与连线：\`yp canvas batch --file ops.json --rev <revision> --json\`\n`;
    const dramaPlaybook = `# 短剧流水线操作指南\n\n1. \`yp drama list --json\` 查看全部短剧项目与状态\n2. \`yp drama use <dramaId>\` 设为默认短剧项目\n3. \`yp drama casts\` 查看角色与场景定妆图 resourceId\n4. \`yp drama episodes\` 与 \`yp drama episode get 1 --json\` 查看分集剧本与镜头明细\n5. \`yp drama retry --scope videos\` 仅重试失败视频镜头\n`;
    const hybridWorkflow = `# 云地混合工作流\n\n1. 从云端拉取定妆或分镜资源：\`yp resource download <resourceId> -o ./work/\`\n2. 在本机使用 FFmpeg / Blender / ComfyUI / 剪映精修或合成\n3. 上传并直接挂载到在线画布：\`yp canvas node add --type video --title "本地精修成片" --upload ./work/final.mp4 --connect-from <prevNodeId>\`\n`;
    const troubleshooting = `# 退出码与排障手册\n\n- 退出码 0：成功\n- 退出码 1：常规网络或服务端错误\n- 退出码 2：参数或 JSON 语法错误\n- 退出码 3：未绑定或设备凭证失效（运行 \`yp login --server ${origin}\`）\n- 退出码 4：409 画布版本冲突（重新运行 \`yp canvas get --summary --json\` 获取最新 revision）\n- 退出码 5：积分余额不足（先运行 \`yp account balance\` 提醒用户充值）\n`;

    const zipped = zipSync({
        "yingpix-bridge/SKILL.md": strToU8(skillMarkdown),
        "yingpix-bridge/.version": strToU8("2.1.0\n"),
        "yingpix-bridge/references/cli-reference.md": strToU8(cliRef),
        "yingpix-bridge/references/canvas-playbook.md": strToU8(canvasPlaybook),
        "yingpix-bridge/references/drama-playbook.md": strToU8(dramaPlaybook),
        "yingpix-bridge/references/hybrid-local-workflow.md": strToU8(hybridWorkflow),
        "yingpix-bridge/references/guardrails-and-troubleshooting.md": strToU8(troubleshooting),
    });
    const buffer = new ArrayBuffer(zipped.byteLength);
    new Uint8Array(buffer).set(zipped);
    const blob = new Blob([buffer], { type: "application/zip" });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = "yingpix-bridge-skill-v2.1.zip";
    document.body.appendChild(link);
    link.click();
    link.remove();
    URL.revokeObjectURL(url);
    return true;
}

function CodeCard({ title, code, copiedKey, cardKey, onCopy }: { title: string; code: string; copiedKey: string | null; cardKey: string; onCopy: (text: string, label: string, key: string) => void }) {
    const isCopied = copiedKey === cardKey;
    return (
        <div className="bridge-guide-code-card">
            <div className="bridge-guide-code-head">
                <span className="bridge-guide-code-title">
                    <span className="bridge-guide-code-dot" aria-hidden="true" />
                    <span>{title}</span>
                </span>
                <button type="button" className={`bridge-guide-copy-btn ${isCopied ? "is-copied" : ""}`} onClick={() => onCopy(code, title, cardKey)} aria-label={`复制 ${title}`}>
                    {isCopied ? <Check className="size-3.5" aria-hidden="true" /> : <Copy className="size-3.5" aria-hidden="true" />}
                    <span>{isCopied ? "已复制" : "复制"}</span>
                </button>
            </div>
            <pre className="bridge-guide-code-body">
                <code>{code}</code>
            </pre>
        </div>
    );
}

function GuideStep({ id, index, title, description, children, last = false }: { id?: string; index: number; title: string; description: ReactNode; children: ReactNode; last?: boolean }) {
    return (
        <div id={id} className={`bridge-guide-step ${last ? "is-last" : ""}`}>
            <div className="bridge-guide-step-rail" aria-hidden="true">
                <span className="bridge-guide-step-num">{index}</span>
                {!last ? <span className="bridge-guide-step-line" /> : null}
            </div>
            <div className="bridge-guide-step-body">
                <h3 className="bridge-guide-step-title">{title}</h3>
                <p className="bridge-guide-step-desc">{description}</p>
                {children}
            </div>
        </div>
    );
}

export function BridgeUsageGuide({
    origin,
    release,
    mode: controlledMode,
    defaultMode = "cli",
    onModeChange,
    embedded = false,
    stepIdPrefix = "guide-step-",
    showPreviewButton = true,
    onOpenPreview,
    onOpenPair,
}: {
    origin: string;
    release?: BridgeReleaseManifest;
    mode?: BridgeGuideMode;
    defaultMode?: BridgeGuideMode;
    onModeChange?: (mode: BridgeGuideMode) => void;
    embedded?: boolean;
    stepIdPrefix?: string;
    showPreviewButton?: boolean;
    onOpenPreview?: () => void;
    onOpenPair?: () => void;
}) {
    const { message } = App.useApp();
    const [innerMode, setInnerMode] = useState<BridgeGuideMode>(defaultMode);
    const mode = controlledMode ?? innerMode;
    const setMode = (next: BridgeGuideMode) => {
        if (controlledMode === undefined) setInnerMode(next);
        onModeChange?.(next);
    };

    const [cliOs, setCliOs] = useState<CliOsTab>(() => (detectDesktopOs() === "windows" ? "windows" : "unix"));
    const [desktopOs, setDesktopOs] = useState<DesktopOsTab>(detectDesktopOs);
    const [agentTab, setAgentTab] = useState<AgentTab>("claude");
    const [copiedKey, setCopiedKey] = useState<string | null>(null);
    const [innerPreviewOpen, setInnerPreviewOpen] = useState(false);

    const skillMarkdown = useMemo(() => buildBridgeSkillMarkdown(origin), [origin]);
    const installShUrl = release?.installScript || `${origin}/bridge/install.sh`;
    const installPsUrl = release?.windowsScript || `${origin}/bridge/install.ps1`;
    const artifacts = release?.artifacts ?? [];
    const pick = (plat: string, arch?: string) => artifacts.find((a) => a.platform === plat && (!arch || a.arch === arch));

    const openPreview = () => {
        if (onOpenPreview) onOpenPreview();
        else setInnerPreviewOpen(true);
    };

    const handleCopy = (text: string, label: string, key: string) => {
        void navigator.clipboard
            ?.writeText(text)
            .then(() => {
                setCopiedKey(key);
                message.success(`已复制${label}`);
                window.setTimeout(() => {
                    setCopiedKey((current) => (current === key ? null : current));
                }, 1800);
            })
            .catch(() => message.warning("复制失败，请手动选中复制"));
    };

    const handleDownloadSkillZip = () => {
        try {
            downloadBridgeSkillZip(origin);
            message.success("已下载 yingpix-bridge-skill.zip");
        } catch {
            message.error("打包下载失败，请先点击在线预览后复制内容");
        }
    };

    const cliInstallCard = (() => {
        if (cliOs === "windows") {
            return {
                title: "Windows PowerShell 一键安装（自动校验 SHA256）",
                code: `irm ${installPsUrl} | iex\n\n# 验证安装\n& "$env:LOCALAPPDATA\\YingpixBridge\\bin\\yingpix-bridge.exe" --version`,
            };
        }
        if (cliOs === "installer") {
            const winArt = pick("windows", "amd64");
            const macArt = pick("darwin", "arm64");
            return {
                title: "安装包下载地址与校验清单",
                code: `# Windows 64 位 (.exe)\n${winArt?.url || `https://cdn.yingpix.com/yingpix/releases/bridge-v2.1.0/yingpix-bridge_2.1.0_windows_amd64.exe`}\n\n# macOS Apple 芯片 (.tar.gz)\n${macArt?.url || `https://cdn.yingpix.com/yingpix/releases/bridge-v2.1.0/yingpix-bridge_2.1.0_darwin_arm64.tar.gz`}\n\n# 校验文件 SHA256SUMS\n${release?.checksumsUrl || `https://cdn.yingpix.com/yingpix/releases/bridge-v2.1.0/SHA256SUMS`}`,
            };
        }
        return {
            title: "macOS / Linux 一键安装（自动校验 SHA256）",
            code: `curl -fsSL ${installShUrl} | sh\n\n# 验证安装\nyingpix-bridge --version`,
        };
    })();

    const agentMeta: Record<AgentTab, { hint: string; title: string; code: string }> = {
        claude: {
            hint: "安装完整多文件 Skill Pack 到 ~/.claude/skills/yingpix-bridge/ 并挂载 18 工具 stdio MCP，新建会话即可自动识别。",
            title: "Claude Code 多文件 Skill Pack 与 MCP 一键接入",
            code: `yp skill install --target claude --server ${origin}\n\n# 挂载双向 stdio MCP（18 个工具，支持账号/余额/画布/短剧/资源/模型）\nclaude mcp add --scope user --transport stdio yingpix -- yingpix-bridge mcp\n# 或由 CLI 安全合并写入 ~/.claude.json：\nyp mcp-config --install claude`,
        },
        codex: {
            hint: "安装到 ~/.agents/skills/yingpix-bridge/ 并向 Codex CLI 的 ~/.codex/config.toml 注册 yingpix MCP。",
            title: "Codex CLI 多文件 Skill Pack 与 MCP 一键接入",
            code: `yp skill install --target codex --server ${origin}\n\n# 挂载双向 stdio MCP\ncodex mcp add yingpix -- yingpix-bridge mcp\n# 或由 CLI 幂等写入 ~/.codex/config.toml：\nyp mcp-config --install codex`,
        },
        cursor: {
            hint: "安装到 ~/.cursor/skills/yingpix-bridge/ 并安全合并写入 ~/.cursor/mcp.json（不覆盖你已有的其他 MCP）。",
            title: "Cursor / Windsurf Skill 与 MCP 一键接入",
            code: `yp skill install --target cursor --server ${origin}\nyp mcp-config --install cursor\n\n# 打印本机二进制绝对路径（供 Windsurf 或手动配置使用）\nyp mcp-config`,
        },
        generic: {
            hint: "一键武装 Antigravity / OpenClaw 或一次性为本机全部 5 类 Agent 安装最新多文件 Skill Pack。",
            title: "Antigravity / OpenClaw / 全量安装命令",
            code: `# 一次性为本机全部 Agent 安装多文件 Skill Pack\nyp skill install --target all --server ${origin}\n\n# Antigravity 写入 MCP 配置\nyp mcp-config --install antigravity\n\n# 检测所有本机 Agent 接入状态\nyp skill status`,
        },
    };

    const mcpJsonExample = `{
  "servers": [
    {
      "serverId": "srv_blender",
      "alias": "blender-local",
      "transport": "stdio",
      "command": "node",
      "args": ["/path/to/blender-mcp/index.js"],
      "revision": 1,
      "enabled": true
    }
  ]
}`;

    const selectedArtifact = desktopOs === "windows" ? pick("windows", "amd64") : desktopOs === "darwin-arm64" ? pick("darwin", "arm64") : desktopOs === "darwin-amd64" ? pick("darwin", "amd64") : pick("linux", "amd64");
    const sid = (n: number) => (stepIdPrefix ? `${stepIdPrefix}${n}` : undefined);

    return (
        <section className={`bridge-guide-card ${embedded ? "is-embedded" : ""}`} aria-label="完整使用指南">
            <header className="bridge-guide-header">
                <div className="min-w-0">
                    <div className="bridge-guide-heading">
                        <BookOpen className="size-4 shrink-0" aria-hidden="true" />
                        <h2>完整使用指南</h2>
                        {release?.version ? <span className="bridge-chip is-mono">v{release.version}</span> : null}
                    </div>
                    <p className="bridge-guide-subtitle">同一台已绑定设备（yingpix-bridge）同时支持「桌面客户端 + MCP 双向联动」和「CLI + Skill」两种接入方式，按场景任选其一或同时使用。</p>
                </div>
                {showPreviewButton ? (
                    <div className="bridge-guide-header-actions">
                        <Button icon={<FileText className="size-3.5" />} onClick={openPreview}>
                            在线预览 SKILL.md
                        </Button>
                        <Button icon={<Download className="size-3.5" />} onClick={handleDownloadSkillZip}>
                            下载 Skill 包 (.zip)
                        </Button>
                    </div>
                ) : null}
            </header>

            <div className="bridge-segmented is-wide" role="tablist" aria-label="接入方式">
                <button type="button" role="tab" aria-selected={mode === "desktop"} className={`bridge-seg-btn ${mode === "desktop" ? "is-active" : ""}`} onClick={() => setMode("desktop")}>
                    <Monitor className="size-3.5 shrink-0" aria-hidden="true" />
                    <span>方式一：桌面客户端 + MCP</span>
                    <span className="bridge-seg-badge">推荐</span>
                </button>
                <button type="button" role="tab" aria-selected={mode === "cli"} className={`bridge-seg-btn ${mode === "cli" ? "is-active" : ""}`} onClick={() => setMode("cli")}>
                    <Terminal className="size-3.5 shrink-0" aria-hidden="true" />
                    <span>方式二：CLI + Skill（脚本与终端 Agent）</span>
                </button>
            </div>

            {mode === "cli" ? (
                <div className="bridge-guide-stepper">
                    <GuideStep
                        id={sid(1)}
                        index={1}
                        title="安装 yingpix-bridge CLI"
                        description={
                            <>
                                安装单文件可执行程序到 <code>~/.local/bin/yingpix-bridge</code>（Windows 为 <code>%LOCALAPPDATA%\YingpixBridge\bin</code>），零运行时依赖，自动校验 <code>SHA256SUMS</code>。
                            </>
                        }
                    >
                        <div className="bridge-segmented" role="tablist" aria-label="系统平台">
                            <button type="button" role="tab" aria-selected={cliOs === "unix"} className={`bridge-seg-btn is-sm ${cliOs === "unix" ? "is-active" : ""}`} onClick={() => setCliOs("unix")}>
                                macOS / Linux
                            </button>
                            <button type="button" role="tab" aria-selected={cliOs === "windows"} className={`bridge-seg-btn is-sm ${cliOs === "windows" ? "is-active" : ""}`} onClick={() => setCliOs("windows")}>
                                Windows PowerShell
                            </button>
                            <button type="button" role="tab" aria-selected={cliOs === "installer"} className={`bridge-seg-btn is-sm ${cliOs === "installer" ? "is-active" : ""}`} onClick={() => setCliOs("installer")}>
                                桌面安装包直链
                            </button>
                        </div>
                        <CodeCard title={cliInstallCard.title} code={cliInstallCard.code} cardKey={`cli-install-${cliOs}`} copiedKey={copiedKey} onCopy={handleCopy} />
                    </GuideStep>

                    <GuideStep
                        id={sid(2)}
                        index={2}
                        title="登录并绑定当前影绘账号"
                        description={
                            <>
                                执行后在浏览器确认服务域名与 <code>Ed25519</code> 公钥指纹（私钥存于系统密钥库；无头服务器回落 <code>0600</code> 权限文件）。
                            </>
                        }
                    >
                        <CodeCard
                            title="终端登录与环境自检"
                            code={`yingpix-bridge login --server ${origin}\nyingpix-bridge status\nyingpix-bridge doctor\n\n# 无头 Linux / GPU 算力机（不自动拉起浏览器）\nyingpix-bridge login --server ${origin} --no-browser`}
                            cardKey="cli-login"
                            copiedKey={copiedKey}
                            onCopy={handleCopy}
                        />
                    </GuideStep>

                    <GuideStep id={sid(3)} index={3} title="为本地 Agent 安装 Skill 与双向 MCP" description={agentMeta[agentTab].hint}>
                        <div className="bridge-segmented" role="tablist" aria-label="本地 Agent 客户端">
                            <button type="button" role="tab" aria-selected={agentTab === "claude"} className={`bridge-seg-btn is-sm ${agentTab === "claude" ? "is-active" : ""}`} onClick={() => setAgentTab("claude")}>
                                Claude Code
                            </button>
                            <button type="button" role="tab" aria-selected={agentTab === "codex"} className={`bridge-seg-btn is-sm ${agentTab === "codex" ? "is-active" : ""}`} onClick={() => setAgentTab("codex")}>
                                Codex CLI
                            </button>
                            <button type="button" role="tab" aria-selected={agentTab === "cursor"} className={`bridge-seg-btn is-sm ${agentTab === "cursor" ? "is-active" : ""}`} onClick={() => setAgentTab("cursor")}>
                                Cursor / Windsurf
                            </button>
                            <button type="button" role="tab" aria-selected={agentTab === "generic"} className={`bridge-seg-btn is-sm ${agentTab === "generic" ? "is-active" : ""}`} onClick={() => setAgentTab("generic")}>
                                Antigravity / OpenClaw / 通用
                            </button>
                        </div>
                        <CodeCard title={agentMeta[agentTab].title} code={agentMeta[agentTab].code} cardKey={`cli-agent-${agentTab}`} copiedKey={copiedKey} onCopy={handleCopy} />
                    </GuideStep>

                    <GuideStep
                        id={sid(4)}
                        index={4}
                        title="划定信任范围并启动后台守护进程"
                        description={
                            <>
                                在本机一次设定授权目录别名与 Shell 模式（默认 <code>off</code>）；范围内在网页 Agent 审批卡确认即放行，越界会要求本机二次提权。
                            </>
                        }
                        last
                    >
                        <CodeCard
                            title="授权工作目录、开启确认模式并启动"
                            code={`# 添加一个工作目录别名（绝对路径绝不上传云端）\nyingpix-bridge grant add-root work /path/to/workspace --shell\n\n# 切换 Shell 模式：off | workspace_confirm | trusted_presets\nyingpix-bridge grant shell workspace_confirm\nyingpix-bridge grant show\n\n# 启动长连接守护进程（之后回到本页即可看到设备在线）\nyingpix-bridge start`}
                            cardKey="cli-grant"
                            copiedKey={copiedKey}
                            onCopy={handleCopy}
                        />
                    </GuideStep>
                </div>
            ) : (
                <div className="bridge-guide-stepper">
                    <GuideStep
                        id={sid(1)}
                        index={1}
                        title="下载并安装影绘 Bridge 桌面客户端"
                        description={
                            <>
                                桌面版内置 <code>yingpix-bridge</code> 核心与系统托盘，关闭窗口后仍后台保活；Linux 无头 GPU 算力机请切至一键脚本安装。
                            </>
                        }
                    >
                        <div className="bridge-segmented" role="tablist" aria-label="桌面系统">
                            <button type="button" role="tab" aria-selected={desktopOs === "windows"} className={`bridge-seg-btn is-sm ${desktopOs === "windows" ? "is-active" : ""}`} onClick={() => setDesktopOs("windows")}>
                                Windows (.exe)
                            </button>
                            <button type="button" role="tab" aria-selected={desktopOs === "darwin-arm64"} className={`bridge-seg-btn is-sm ${desktopOs === "darwin-arm64" ? "is-active" : ""}`} onClick={() => setDesktopOs("darwin-arm64")}>
                                macOS Apple 芯片
                            </button>
                            <button type="button" role="tab" aria-selected={desktopOs === "darwin-amd64"} className={`bridge-seg-btn is-sm ${desktopOs === "darwin-amd64" ? "is-active" : ""}`} onClick={() => setDesktopOs("darwin-amd64")}>
                                macOS Intel
                            </button>
                            <button type="button" role="tab" aria-selected={desktopOs === "linux"} className={`bridge-seg-btn is-sm ${desktopOs === "linux" ? "is-active" : ""}`} onClick={() => setDesktopOs("linux")}>
                                Linux 无头版
                            </button>
                        </div>
                        <div className="flex flex-wrap items-center gap-2">
                            {selectedArtifact ? (
                                <Button type="primary" icon={<Download className="size-4" />} href={selectedArtifact.url} target="_blank" rel="noreferrer">
                                    下载 {selectedArtifact.label}（{selectedArtifact.sizeLabel || selectedArtifact.format}）
                                </Button>
                            ) : null}
                            {release?.checksumsUrl ? (
                                <Button href={release.checksumsUrl} target="_blank" rel="noreferrer">
                                    查看 SHA256SUMS
                                </Button>
                            ) : null}
                        </div>
                        {desktopOs === "windows" ? (
                            <CodeCard title="Windows PowerShell 备选命令行安装" code={`irm ${installPsUrl} | iex`} cardKey="desk-win-ps" copiedKey={copiedKey} onCopy={handleCopy} />
                        ) : desktopOs === "linux" ? (
                            <CodeCard title="Linux 无头算力机一键安装" code={`curl -fsSL ${installShUrl} | sh\nyingpix-bridge login --server ${origin} --no-browser\nyingpix-bridge start`} cardKey="desk-linux-sh" copiedKey={copiedKey} onCopy={handleCopy} />
                        ) : (
                            <CodeCard title="macOS 备选命令行安装" code={`curl -fsSL ${installShUrl} | sh`} cardKey="desk-mac-sh" copiedKey={copiedKey} onCopy={handleCopy} />
                        )}
                    </GuideStep>

                    <GuideStep id={sid(2)} index={2} title="双击打开客户端，粘贴站点地址并绑定" description="在客户端「总览与绑定」页粘贴下方服务域名，点击「绑定影绘账号」后会自动打开浏览器确认页，核对公钥指纹即可完成绑定。">
                        <CodeCard title="当前影绘站点地址" code={origin} cardKey="desk-origin" copiedKey={copiedKey} onCopy={handleCopy} />
                        <div>
                            {onOpenPair ? (
                                <Button icon={<KeyRound className="size-4" />} onClick={onOpenPair}>
                                    已有 8 位配对码？前往确认
                                </Button>
                            ) : (
                                <Link to="/bridge?pair=1">
                                    <Button icon={<KeyRound className="size-4" />}>已有 8 位配对码？前往确认</Button>
                                </Link>
                            )}
                        </div>
                    </GuideStep>

                    <GuideStep
                        id={sid(3)}
                        index={3}
                        title="在桌面端「信任范围 / 本地 MCP」配置能力"
                        description={
                            <>
                                通过原生文件夹选择器添加工作目录别名，按需开启 Shell 确认模式；如需让在线 Agent 调用本机软件，可在 <code>~/.yingpix-bridge/mcp.json</code> 配置本地 stdio MCP（Windows 建议直填 <code>node.exe</code> 入口而非{" "}
                                <code>npx.cmd</code>）。
                            </>
                        }
                    >
                        <CodeCard title="本地 MCP 配置示例 (~/.yingpix-bridge/mcp.json)" code={mcpJsonExample} cardKey="desk-mcp-json" copiedKey={copiedKey} onCopy={handleCopy} />
                    </GuideStep>

                    <GuideStep
                        id={sid(4)}
                        index={4}
                        title="开始使用（云端速览 + Agent 一键武装）"
                        description="绑定完成后，桌面客户端「总览」可直接查看积分余额与云端最近画布/短剧；切换到「Agent 与 CLI 接入」页可一键将 yp 装入 PATH，并为 Claude Code / Codex / Cursor / Antigravity / OpenClaw 一键安装 Skill Pack 与 MCP。"
                        last
                    >
                        <CodeCard
                            title="常用 CLI 速查与反向接入"
                            code={`# 查看当前账号、积分余额与画布/短剧\nyp account whoami\nyp account balance\nyp canvas list\nyp drama list\n\n# 命令行一键武装全部本机 Agent\nyp skill install --target all --server ${origin}\nyp skill status`}
                            cardKey="desk-bidi"
                            copiedKey={copiedKey}
                            onCopy={handleCopy}
                        />
                    </GuideStep>
                </div>
            )}

            {!onOpenPreview ? (
                <AppModal
                    open={innerPreviewOpen}
                    onCancel={() => setInnerPreviewOpen(false)}
                    width={720}
                    title="在线预览 SKILL.md"
                    footer={
                        <div className="flex justify-end gap-2">
                            <Button icon={<Copy className="size-3.5" />} onClick={() => handleCopy(skillMarkdown, "SKILL.md", "skill-md")}>
                                复制全文
                            </Button>
                            <Button type="primary" icon={<Download className="size-3.5" />} onClick={handleDownloadSkillZip}>
                                下载 Skill 包 (.zip)
                            </Button>
                        </div>
                    }
                >
                    <pre className="bridge-log-pre" style={{ maxHeight: 460 }}>
                        {skillMarkdown}
                    </pre>
                </AppModal>
            ) : null}
        </section>
    );
}
