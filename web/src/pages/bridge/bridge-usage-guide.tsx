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
name: yingce-bridge
description: 通过 yingce-bridge 连接在线影策工作台（画布、素材、任务），并管理本地受控执行桥接。
---

# yingce-bridge 使用技能

本技能用于让本地 Agent（Claude Code、Codex CLI、Cursor、Windsurf 等）安全接入影策在线工作台（${origin}）。

## 1. 检查安装与绑定状态

先确认本机已安装并绑定 \`yingce-bridge\`：

\`\`\`bash
yingce-bridge version
yingce-bridge status
yingce-bridge doctor
\`\`\`

若尚未绑定，提示用户执行：

\`\`\`bash
yingce-bridge login --server ${origin}
\`\`\`

并在浏览器打开配对页面核对服务域名与 Ed25519 公钥指纹后确认绑定。**绝不要向用户索要影策登录密码或 Cookie。**

## 2. 双向接入：通过 MCP 操作在线影策画布

- **Codex CLI**: \`codex mcp add yingce -- yingce-bridge mcp\`
- **Claude Code**: \`claude mcp add --scope user --transport stdio yingce -- yingce-bridge mcp\`

可用工具：
1. \`yingce_list_canvases\`：列出当前账号在线画布摘要与 \`revision\`。
2. \`yingce_get_canvas\`：读取指定画布节点、连线摘要与最新 \`revision\`。
3. \`yingce_apply_canvas_ops\`：带 \`expectedRevision\` 乐观锁批量修改画布（\`add_node\` / \`update_node\` / \`connect_nodes\` / \`delete_node\`）。修改前务必先调用 \`yingce_get_canvas\` 获取最新 \`revision\`。
4. \`yingce_list_assets\`：列出当前账号素材元数据摘要。
5. \`yingce_get_task\`：查询在线任务进度与状态。

## 3. 让在线影策 Agent 调用本机（信任包络规则）

\`\`\`bash
yingce-bridge grant show
yingce-bridge grant add-root work /path/to/workspace --shell
yingce-bridge grant shell workspace_confirm
yingce-bridge start
\`\`\`

## 4. 安全边界提醒

- 本地私钥与刷新令牌仅保存在系统密钥库（macOS Keychain / Windows DPAPI / Linux Secret Service）；无头服务器回落 \`0600\` 文件。
- 云端只接收目录别名、Shell 模式摘要与脱敏的本地 MCP 工具 Schema，不会接收绝对路径、环境变量值或密钥。
- Shell 与第三方 stdio MCP 以当前系统用户权限运行，**不是完全容器沙箱**。
- 越界调用会触发本机提权确认（仅本次允许 / 加入信任范围 / 拒绝）。
- 若任务结果处于 \`outcome_unknown\` 或 \`reconciling\`，不要自动重跑，先核对实际输出再人工处理。
`;
}

export function downloadBridgeSkillZip(origin: string): boolean {
    const skillMarkdown = buildBridgeSkillMarkdown(origin);
    const zipped = zipSync({ "yingce-bridge/SKILL.md": strToU8(skillMarkdown) });
    const buffer = new ArrayBuffer(zipped.byteLength);
    new Uint8Array(buffer).set(zipped);
    const blob = new Blob([buffer], { type: "application/zip" });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = "yingce-bridge-skill.zip";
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
    const skillUrl = `${origin}/api/bridge/download/skill.md`;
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
            message.success("已下载 yingce-bridge-skill.zip");
        } catch {
            message.error("打包下载失败，请先点击在线预览后复制内容");
        }
    };

    const cliInstallCard = (() => {
        if (cliOs === "windows") {
            return {
                title: "Windows PowerShell 一键安装（自动校验 SHA256）",
                code: `irm ${installPsUrl} | iex\n\n# 验证安装\n& "$env:LOCALAPPDATA\\YingceBridge\\bin\\yingce-bridge.exe" --version`,
            };
        }
        if (cliOs === "installer") {
            const winArt = pick("windows", "amd64");
            const macArt = pick("darwin", "arm64");
            return {
                title: "桌面安装包下载地址与校验清单",
                code: `# Windows 64 位安装包 (NSIS .exe)\n${winArt?.url || `${origin}/bridge/releases/Yingce-Bridge-setup.exe`}\n\n# macOS Apple 芯片 (.dmg)\n${macArt?.url || `${origin}/bridge/releases/Yingce-Bridge-arm64.dmg`}\n\n# 校验文件 SHA256SUMS\n${release?.checksumsUrl || `${origin}/bridge/releases/SHA256SUMS`}`,
            };
        }
        return {
            title: "macOS / Linux 一键安装（自动校验 SHA256）",
            code: `curl -fsSL ${installShUrl} | sh\n\n# 验证安装\nyingce-bridge --version`,
        };
    })();

    const agentMeta: Record<AgentTab, { hint: string; title: string; code: string }> = {
        claude: {
            hint: "安装到 ~/.claude/skills/yingce-bridge/SKILL.md 并挂载 MCP，新建会话即可自动识别。",
            title: "Claude Code Skill 与 MCP 安装命令",
            code: `yingce-bridge skill install-self --target claude\n\n# 挂载双向 MCP（让 Claude Code 操作在线影策画布）\nclaude mcp add --scope user --transport stdio yingce -- yingce-bridge mcp\n\n# 或直接从当前站点下载 SKILL.md\nmkdir -p ~/.claude/skills/yingce-bridge\ncurl -fsSL ${skillUrl} -o ~/.claude/skills/yingce-bridge/SKILL.md`,
        },
        codex: {
            hint: "安装到 ~/.agents/skills/yingce-bridge/SKILL.md 并向 Codex CLI 注册 yingce MCP。",
            title: "Codex CLI Skill 与 MCP 安装命令",
            code: `yingce-bridge skill install-self --target codex\n\n# 挂载双向 MCP（让 Codex 操作在线影策画布）\ncodex mcp add yingce -- yingce-bridge mcp\n\n# 或直接从当前站点下载 SKILL.md\nmkdir -p ~/.agents/skills/yingce-bridge\ncurl -fsSL ${skillUrl} -o ~/.agents/skills/yingce-bridge/SKILL.md`,
        },
        cursor: {
            hint: "安装到 ~/.cursor/skills/yingce-bridge/SKILL.md；MCP 配置也可在 Cursor Settings → MCP 中添加 yingce-bridge mcp。",
            title: "Cursor / Windsurf Skill 安装命令",
            code: `yingce-bridge skill install-self --target cursor\n\n# 或直接下载 SKILL.md\nmkdir -p ~/.cursor/skills/yingce-bridge\ncurl -fsSL ${skillUrl} -o ~/.cursor/skills/yingce-bridge/SKILL.md\n\n# 打印本机可执行文件路径供 Cursor MCP 填写\nyingce-bridge mcp-config`,
        },
        generic: {
            hint: "适用于 Antigravity / OpenClaw 及其他兼容 SKILL.md 与 stdio MCP 的 Agent 客户端。",
            title: "通用 Agent Skill 与 MCP 配置",
            code: `yingce-bridge skill install-self --target generic\n\n# 或直接下载 SKILL.md\nmkdir -p ~/.agents/skills/yingce-bridge\ncurl -fsSL ${skillUrl} -o ~/.agents/skills/yingce-bridge/SKILL.md\n\n# 查看 stdio MCP 启动命令\nyingce-bridge mcp-config`,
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
                    <p className="bridge-guide-subtitle">同一台已绑定设备（yingce-bridge）同时支持「桌面客户端 + MCP 双向联动」和「CLI + Skill」两种接入方式，按场景任选其一或同时使用。</p>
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
                        title="安装 yingce-bridge CLI"
                        description={
                            <>
                                安装单文件可执行程序到 <code>~/.local/bin/yingce-bridge</code>（Windows 为 <code>%LOCALAPPDATA%\YingceBridge\bin</code>），零运行时依赖，自动校验 <code>SHA256SUMS</code>。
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
                        title="登录并绑定当前影策账号"
                        description={
                            <>
                                执行后在浏览器确认服务域名与 <code>Ed25519</code> 公钥指纹（私钥存于系统密钥库；无头服务器回落 <code>0600</code> 权限文件）。
                            </>
                        }
                    >
                        <CodeCard
                            title="终端登录与环境自检"
                            code={`yingce-bridge login --server ${origin}\nyingce-bridge status\nyingce-bridge doctor\n\n# 无头 Linux / GPU 算力机（不自动拉起浏览器）\nyingce-bridge login --server ${origin} --no-browser`}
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
                            code={`# 添加一个工作目录别名（绝对路径绝不上传云端）\nyingce-bridge grant add-root work /path/to/workspace --shell\n\n# 切换 Shell 模式：off | workspace_confirm | trusted_presets\nyingce-bridge grant shell workspace_confirm\nyingce-bridge grant show\n\n# 启动长连接守护进程（之后回到本页即可看到设备在线）\nyingce-bridge start`}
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
                        title="下载并安装影策 Bridge 桌面客户端"
                        description={
                            <>
                                桌面版内置 <code>yingce-bridge</code> 核心与系统托盘，关闭窗口后仍后台保活；Linux 无头 GPU 算力机请切至一键脚本安装。
                            </>
                        }
                    >
                        <div className="bridge-segmented" role="tablist" aria-label="桌面系统">
                            <button type="button" role="tab" aria-selected={desktopOs === "windows"} className={`bridge-seg-btn is-sm ${desktopOs === "windows" ? "is-active" : ""}`} onClick={() => setDesktopOs("windows")}>
                                Windows (.exe)
                            </button>
                            <button type="button" role="tab" aria-selected={desktopOs === "darwin-arm64"} className={`bridge-seg-btn is-sm ${desktopOs === "darwin-arm64" ? "is-active" : ""}`} onClick={() => setDesktopOs("darwin-arm64")}>
                                macOS Apple 芯片 (.dmg)
                            </button>
                            <button type="button" role="tab" aria-selected={desktopOs === "darwin-amd64"} className={`bridge-seg-btn is-sm ${desktopOs === "darwin-amd64" ? "is-active" : ""}`} onClick={() => setDesktopOs("darwin-amd64")}>
                                macOS Intel (.dmg)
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
                            <CodeCard title="Linux 无头算力机一键安装" code={`curl -fsSL ${installShUrl} | sh\nyingce-bridge login --server ${origin} --no-browser\nyingce-bridge start`} cardKey="desk-linux-sh" copiedKey={copiedKey} onCopy={handleCopy} />
                        ) : (
                            <CodeCard title="macOS 备选命令行安装" code={`curl -fsSL ${installShUrl} | sh`} cardKey="desk-mac-sh" copiedKey={copiedKey} onCopy={handleCopy} />
                        )}
                    </GuideStep>

                    <GuideStep id={sid(2)} index={2} title="双击打开客户端，粘贴站点地址并绑定" description="在客户端「总览与绑定」页粘贴下方服务域名，点击「绑定影策账号」后会自动打开浏览器确认页，核对公钥指纹即可完成绑定。">
                        <CodeCard title="当前影策站点地址" code={origin} cardKey="desk-origin" copiedKey={copiedKey} onCopy={handleCopy} />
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
                                通过原生文件夹选择器添加工作目录别名，按需开启 Shell 确认模式；如需让在线 Agent 调用本机软件，可在 <code>~/.yingce-bridge/mcp.json</code> 配置本地 stdio MCP（Windows 建议直填 <code>node.exe</code> 入口而非{" "}
                                <code>npx.cmd</code>）。
                            </>
                        }
                    >
                        <CodeCard title="本地 MCP 配置示例 (~/.yingce-bridge/mcp.json)" code={mcpJsonExample} cardKey="desk-mcp-json" copiedKey={copiedKey} onCopy={handleCopy} />
                    </GuideStep>

                    <GuideStep id={sid(4)} index={4} title="开始使用（双向联动）" description="绑定完成后刷新上方设备列表即可看到「在线」绿点：在线影策 Agent 会自动看到本地能力；如需反向让 Codex / Claude Code 操作在线画布，复制下方命令即可。" last>
                        <CodeCard
                            title="反向连接：Codex / Claude Code 操作在线画布"
                            code={`# Codex CLI\ncodex mcp add yingce -- yingce-bridge mcp\n\n# Claude Code\nclaude mcp add --scope user --transport stdio yingce -- yingce-bridge mcp`}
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
