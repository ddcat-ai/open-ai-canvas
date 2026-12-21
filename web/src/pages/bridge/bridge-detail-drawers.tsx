import { Alert, App } from "antd";
import {
    AlertTriangle,
    Bot,
    CheckCircle2,
    ChevronDown,
    ChevronRight,
    Clapperboard,
    Clock,
    Code2,
    Copy,
    Cpu,
    Database,
    Download,
    Film,
    FolderOpen,
    GitBranch,
    HardDrive,
    KeyRound,
    Monitor,
    Package,
    ShieldCheck,
    Sparkles,
    Terminal,
    Wrench,
} from "lucide-react";
import { useState, type ReactNode } from "react";

import { AppModal } from "@/components/ui/product/app-modal";
import type { BridgeDevice, BridgeJob } from "@/services/api/bridge";
import { formatBridgeArgKey, getBridgeAdapterLabel, getBridgeCommandMeta, getBridgeKeystoreLabel, getBridgeMcpStatusLabel, getBridgeOsLabel, getBridgePhaseMeta, getBridgeReasonLabel, getBridgeReconcileMeta } from "./bridge-labels";

type IconTone = "blue" | "green" | "orange" | "violet" | "cyan" | "rose" | "amber" | "neutral";

type ToolMeta = {
    label: string;
    desc: string;
    tone: IconTone;
    icon: ReactNode;
};

const TOOL_CATALOG: Record<string, ToolMeta> = {
    ffmpeg: { label: "FFmpeg", desc: "视频剪辑、压制转码、合成与抽帧", tone: "orange", icon: <Film className="size-4" /> },
    ffprobe: { label: "FFprobe", desc: "读取视频分辨率、帧率、时长与音轨", tone: "amber", icon: <Clapperboard className="size-4" /> },
    node: { label: "Node.js", desc: "运行 JavaScript 脚本与本地 MCP 服务", tone: "green", icon: <Code2 className="size-4" /> },
    npx: { label: "npx", desc: "按需运行社区 CLI 与临时工具包", tone: "green", icon: <Package className="size-4" /> },
    python: { label: "Python", desc: "运行自动化脚本、数据处理与 AI 工具", tone: "blue", icon: <Terminal className="size-4" /> },
    python3: { label: "Python 3", desc: "运行自动化脚本、数据处理与 AI 工具", tone: "blue", icon: <Terminal className="size-4" /> },
    git: { label: "Git", desc: "管理代码仓库与协作版本历史", tone: "rose", icon: <GitBranch className="size-4" /> },
    claude: { label: "Claude Code", desc: "本机 Claude 命令行编程与协作 Agent", tone: "violet", icon: <Bot className="size-4" /> },
    codex: { label: "Codex CLI", desc: "本机 Codex 命令行编程与协作 Agent", tone: "cyan", icon: <Sparkles className="size-4" /> },
    jianying: { label: "剪映草稿箱", desc: "支持直接写入标准剪映短剧草稿工程", tone: "orange", icon: <Clapperboard className="size-4" /> },
    comfyui: { label: "ComfyUI", desc: "本机 GPU 工作流渲染（8188 在线）", tone: "violet", icon: <Sparkles className="size-4" /> },
    ollama: { label: "Ollama", desc: "本地大模型推理服务（11434 在线）", tone: "green", icon: <Bot className="size-4" /> },
    vllm: { label: "vLLM", desc: "高性能本地推理服务（8000 在线）", tone: "blue", icon: <Cpu className="size-4" /> },
    sglang: { label: "SGLang", desc: "本地推理引擎（30000 在线）", tone: "cyan", icon: <Cpu className="size-4" /> },
    qdrant: { label: "Qdrant", desc: "本地向量数据库（6333 在线）", tone: "rose", icon: <Database className="size-4" /> },
    ragflow: { label: "RAGFlow", desc: "本地 RAG 知识库服务（9380 在线）", tone: "amber", icon: <Database className="size-4" /> },
    eagle: { label: "Eagle", desc: "本地素材库客户端（41595 在线）", tone: "blue", icon: <FolderOpen className="size-4" /> },
    blender: { label: "Blender", desc: "3D 场景与分镜白模渲染工具", tone: "orange", icon: <Package className="size-4" /> },
};

function toolMeta(name: string): ToolMeta {
    const key = name.trim().toLowerCase();
    return TOOL_CATALOG[key] ?? { label: name, desc: "已探测到可执行环境", tone: "neutral", icon: <Wrench className="size-4" /> };
}

function cleanVersion(raw: string): string {
    const text = raw.trim();
    if (!text) return "已安装";
    if (text.toLowerCase() === "installed") return "已安装";
    if (text.toLowerCase() === "loopback-online") return "在线";
    if (text.toLowerCase() === "drafts-ready") return "已识别";
    const match = text.match(/v?(\d+\.\d+(?:\.\d+)?)/i);
    if (match) return `v${match[1]}`;
    return text.length > 24 ? `${text.slice(0, 24)}…` : text;
}

function shellModeMeta(mode?: string): { title: string; desc: string; tone: IconTone } {
    if (mode === "workspace_confirm") return { title: "工作目录确认模式", desc: "限定在授权目录内，每次网页审批后执行", tone: "blue" };
    if (mode === "trusted_presets") return { title: "固定预设模式", desc: "仅允许执行已登记的命令模板", tone: "amber" };
    return { title: "已关闭 Shell（最安全）", desc: "仅开放只读环境探测与白名单 MCP", tone: "green" };
}

function commandIconByKind(kind: string): ReactNode {
    switch (kind) {
        case "monitor":
            return <Monitor className="size-4" />;
        case "terminal":
        case "preset":
            return <Terminal className="size-4" />;
        case "jianying":
            return <Clapperboard className="size-4" />;
        case "rag":
            return <Database className="size-4" />;
        case "comfyui":
            return <Sparkles className="size-4" />;
        case "media":
            return <Film className="size-4" />;
        default:
            return <Wrench className="size-4" />;
    }
}

function commandLabel(cmd: string): { title: string; tone: IconTone; icon: ReactNode } {
    const meta = getBridgeCommandMeta(cmd);
    return { title: meta.title, tone: meta.tone, icon: commandIconByKind(meta.kind) };
}

function phaseChip(phase: BridgeJob["executionPhase"]) {
    const meta = getBridgePhaseMeta(phase);
    return <span className={`bridge-chip ${meta.toneClass}`}>{meta.label}</span>;
}

function reconcileChip(state: BridgeJob["reconcileState"]) {
    const meta = getBridgeReconcileMeta(state);
    return <span className={`bridge-chip ${meta.toneClass}`}>{meta.label}</span>;
}

function formatBytes(bytes?: number): string {
    if (!bytes || bytes <= 0) return "64 KB";
    if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(bytes % (1024 * 1024) === 0 ? 0 : 1)} MB`;
    return `${Math.round(bytes / 1024)} KB`;
}

function formatTime(iso?: string): string {
    if (!iso) return "—";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return d.toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

function formatDate(iso?: string): string {
    if (!iso) return "长期有效";
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return `有效期至 ${d.toLocaleDateString("zh-CN")}`;
}

function ProbeCards({
    probe,
}: {
    probe: {
        os?: string;
        arch?: string;
        numCpu?: number;
        memoryMb?: number;
        freeDiskMb?: number;
        gpuName?: string;
        gpuVramMb?: number;
        jianyingDraftsDetected?: boolean;
        jianyingDraftsCount?: number;
        adapters?: string[];
        keystoreStatus?: string;
        detectedTools?: Record<string, string>;
    };
}) {
    const sys = getBridgeOsLabel(probe.os, probe.arch);
    const tools = Object.entries(probe.detectedTools ?? {}).sort(([a], [b]) => a.localeCompare(b));

    return (
        <div className="bridge-drawer-stack">
            <div className="bridge-sys-grid">
                <div className="bridge-sys-card">
                    <span className="bridge-icon-tile is-blue" aria-hidden="true">
                        <Monitor className="size-4" />
                    </span>
                    <div className="min-w-0">
                        <div className="bridge-sys-k">操作系统</div>
                        <div className="bridge-sys-v">{sys.title}</div>
                        <div className="bridge-sys-sub">{sys.subtitle}</div>
                    </div>
                </div>
                <div className="bridge-sys-card">
                    <span className="bridge-icon-tile is-violet" aria-hidden="true">
                        <Cpu className="size-4" />
                    </span>
                    <div className="min-w-0">
                        <div className="bridge-sys-k">{probe.gpuName ? "GPU 与算力" : "处理器核心"}</div>
                        <div className="bridge-sys-v">{probe.gpuName ? probe.gpuName : probe.numCpu ? `${probe.numCpu} 核` : "—"}</div>
                        <div className="bridge-sys-sub">{probe.gpuVramMb ? `显存 ${Math.round(probe.gpuVramMb / 1024)} GB · ${probe.numCpu ?? 0} 核` : `${probe.numCpu ?? 0} 核 · 本地并行算力`}</div>
                    </div>
                </div>
                <div className="bridge-sys-card">
                    <span className="bridge-icon-tile is-green" aria-hidden="true">
                        {probe.memoryMb || probe.freeDiskMb ? <HardDrive className="size-4" /> : <KeyRound className="size-4" />}
                    </span>
                    <div className="min-w-0">
                        <div className="bridge-sys-k">{probe.memoryMb ? "内存 / 可用磁盘" : "凭证存储"}</div>
                        <div className="bridge-sys-v">{probe.memoryMb ? `${Math.round(probe.memoryMb / 1024)} GB / ${probe.freeDiskMb ? `${Math.round(probe.freeDiskMb / 1024)} GB` : "—"}` : getBridgeKeystoreLabel(probe.keystoreStatus)}</div>
                        <div className="bridge-sys-sub">{getBridgeKeystoreLabel(probe.keystoreStatus)}</div>
                    </div>
                </div>
            </div>

            {probe.jianyingDraftsDetected || (probe.adapters && probe.adapters.length > 0) ? (
                <div className="flex flex-wrap items-center gap-1.5">
                    {probe.jianyingDraftsDetected ? <span className="bridge-chip is-warn">剪映草稿箱已识别（{probe.jianyingDraftsCount ?? 0} 个草稿）</span> : null}
                    {(probe.adapters ?? []).map((ad) => (
                        <span key={ad} className="bridge-chip is-ok">
                            已启用：{getBridgeAdapterLabel(ad)}
                        </span>
                    ))}
                </div>
            ) : null}

            <div className="bridge-drawer-section">
                <div className="bridge-drawer-section-head">
                    <span className="bridge-drawer-section-title">已检测到的本机工具</span>
                    <span className="bridge-chip">{tools.length} 项</span>
                </div>
                {tools.length === 0 ? (
                    <div className="bridge-drawer-muted-box">尚未检测到常用视频、脚本或 Agent 工具。</div>
                ) : (
                    <div className="bridge-tool-grid">
                        {tools.map(([name, rawVer]) => {
                            const meta = toolMeta(name);
                            const ver = cleanVersion(rawVer);
                            return (
                                <div key={name} className="bridge-tool-card" title={rawVer}>
                                    <span className={`bridge-icon-tile is-${meta.tone}`} aria-hidden="true">
                                        {meta.icon}
                                    </span>
                                    <div className="min-w-0 flex-1">
                                        <div className="bridge-tool-title-row">
                                            <span className="bridge-tool-name">{meta.label}</span>
                                            <span className="bridge-chip is-mono">{ver}</span>
                                        </div>
                                        <div className="bridge-tool-desc">{meta.desc}</div>
                                    </div>
                                    <CheckCircle2 className="size-4 shrink-0 bridge-tool-ok" aria-label="可用" />
                                </div>
                            );
                        })}
                    </div>
                )}
            </div>
        </div>
    );
}

function RawJsonDisclosure({ label = "查看原始 JSON（开发者排查）", data }: { label?: string; data: unknown }) {
    const { message } = App.useApp();
    const [open, setOpen] = useState(false);
    const jsonText = JSON.stringify(data, null, 2);

    const handleCopy = () => {
        void navigator.clipboard
            ?.writeText(jsonText)
            .then(() => message.success("已复制原始 JSON"))
            .catch(() => message.warning("复制失败，请手动选中复制"));
    };

    return (
        <div className="bridge-raw-wrap">
            <div className="bridge-raw-bar">
                <button type="button" className="bridge-raw-toggle" onClick={() => setOpen((v) => !v)} aria-expanded={open}>
                    {open ? <ChevronDown className="size-3.5" aria-hidden="true" /> : <ChevronRight className="size-3.5" aria-hidden="true" />}
                    <span>{label}</span>
                </button>
                {open ? (
                    <button type="button" className="bridge-guide-copy-btn" onClick={handleCopy}>
                        <Copy className="size-3.5" aria-hidden="true" />
                        <span>复制</span>
                    </button>
                ) : null}
            </div>
            {open ? <pre className="bridge-log-pre bridge-raw-pre">{jsonText}</pre> : null}
        </div>
    );
}

function isProbePayload(obj: Record<string, unknown> | undefined): obj is { os?: string; arch?: string; numCpu?: number; keystoreStatus?: string; detectedTools?: Record<string, string> } {
    return Boolean(obj && (typeof obj.os === "string" || (obj.detectedTools && typeof obj.detectedTools === "object")));
}

export function BridgeDeviceDetailModal({ device, onClose }: { device: BridgeDevice | null; onClose: () => void }) {
    const cap = device?.capabilities;
    const trust = cap?.trustProfile;
    const modeInfo = shellModeMeta(trust?.shell.mode);
    const roots = trust?.workspaceRoots ?? [];
    const servers = cap?.mcpServers ?? [];

    return (
        <AppModal open={Boolean(device)} onCancel={onClose} footer={null} width={980} title={device ? `${device.name} · 能力与 MCP` : "能力详情"}>
            {device ? (
                <div className="bridge-modal-body bridge-drawer-stack">
                    {cap?.probe ? <ProbeCards probe={cap.probe} /> : <div className="bridge-drawer-muted-box">该设备尚未上报环境探测结果，请在设备卡片点击「环境探测」。</div>}

                    <div className="bridge-drawer-section">
                        <div className="bridge-drawer-section-head">
                            <span className="bridge-drawer-section-title">本机信任范围</span>
                            <span className="bridge-chip is-mono">信任 v{device.grantRevision}</span>
                        </div>
                        {trust ? (
                            <div className="bridge-trust-grid">
                                <div className="bridge-tool-card">
                                    <span className={`bridge-icon-tile is-${modeInfo.tone}`} aria-hidden="true">
                                        <ShieldCheck className="size-4" />
                                    </span>
                                    <div className="min-w-0">
                                        <div className="bridge-tool-name">{modeInfo.title}</div>
                                        <div className="bridge-tool-desc">{modeInfo.desc}</div>
                                    </div>
                                </div>
                                <div className="bridge-tool-card">
                                    <span className="bridge-icon-tile is-cyan" aria-hidden="true">
                                        <Clock className="size-4" />
                                    </span>
                                    <div className="min-w-0">
                                        <div className="bridge-tool-name">
                                            超时 {trust.shell.maxTimeoutSec}s · 输出上限 {formatBytes(trust.shell.maxOutputBytes)}
                                        </div>
                                        <div className="bridge-tool-desc">{formatDate(trust.expiresAt)}</div>
                                    </div>
                                </div>
                                <div className="bridge-tool-card bridge-span-full">
                                    <span className="bridge-icon-tile is-amber" aria-hidden="true">
                                        <FolderOpen className="size-4" />
                                    </span>
                                    <div className="min-w-0 flex-1">
                                        <div className="bridge-tool-name">授权工作目录（仅显示别名，绝不上传路径）</div>
                                        {roots.length === 0 ? (
                                            <div className="bridge-tool-desc">尚未授权目录，可在电脑客户端「信任范围」中添加</div>
                                        ) : (
                                            <div className="mt-1.5 flex flex-wrap gap-1.5">
                                                {roots.map((r) => (
                                                    <span key={r.alias} className={`bridge-chip ${r.allowShellCwd ? "is-info" : ""}`}>
                                                        {r.alias} · {r.allowShellCwd ? "允许 Shell" : "仅元数据"}
                                                    </span>
                                                ))}
                                            </div>
                                        )}
                                    </div>
                                </div>
                            </div>
                        ) : (
                            <div className="bridge-drawer-muted-box">尚未上报信任范围摘要，修改请前往电脑客户端操作。</div>
                        )}
                    </div>

                    <div className="bridge-drawer-section">
                        <div className="bridge-drawer-section-head">
                            <span className="bridge-drawer-section-title">已同步本地 MCP 服务</span>
                            <span className="bridge-chip">{servers.length} 个服务</span>
                        </div>
                        {servers.length === 0 ? (
                            <div className="bridge-drawer-muted-box">尚未接入本地 MCP 服务。在桌面客户端「本地 MCP」中添加 Blender / Playwright 等服务后会自动同步工具列表。</div>
                        ) : (
                            <div className="bridge-tool-list">
                                {servers.map((srv) => (
                                    <div key={srv.serverId} className="bridge-mcp-card">
                                        <div className="bridge-mcp-head">
                                            <div className="flex items-center gap-2.5 min-w-0">
                                                <span className="bridge-icon-tile is-violet" aria-hidden="true">
                                                    <Wrench className="size-4" />
                                                </span>
                                                <div className="min-w-0">
                                                    <div className="bridge-tool-name">{srv.alias}</div>
                                                    <div className="bridge-tool-desc">版本 rev {srv.revision}</div>
                                                </div>
                                            </div>
                                            <span className={`bridge-chip ${srv.status === "online" ? "is-ok" : ""}`}>{getBridgeMcpStatusLabel(srv.status)}</span>
                                        </div>
                                        {(srv.tools ?? []).length > 0 ? (
                                            <div className="bridge-mcp-tools">
                                                {(srv.tools ?? []).map((t) => (
                                                    <div key={t.name} className="bridge-mcp-tool-row">
                                                        <div className="min-w-0">
                                                            <div className="bridge-mcp-tool-name">{t.name}</div>
                                                            {t.description ? <div className="bridge-tool-desc">{t.description}</div> : null}
                                                        </div>
                                                        <span className={`bridge-chip ${t.whitelisted ? "is-ok" : ""}`}>{t.whitelisted ? "已加白名单" : "未授权"}</span>
                                                    </div>
                                                ))}
                                            </div>
                                        ) : null}
                                    </div>
                                ))}
                            </div>
                        )}
                    </div>

                    <RawJsonDisclosure data={cap ?? { message: "尚未上报能力快照" }} />
                </div>
            ) : null}
        </AppModal>
    );
}

export function BridgeJobDetailModal({ job, onClose }: { job: BridgeJob | null; onClose: () => void }) {
    const cmdInfo = job ? commandLabel(job.command) : null;
    const argEntries = job?.arguments ? Object.entries(job.arguments) : [];
    const showCancelChip = job && job.cancelIntent !== "not_requested";
    const cancelText: Record<string, string> = {
        requested: "已请求取消",
        confirmed: "已确认取消",
        not_supported: "不支持取消",
        too_late: "已来不及取消",
    };

    return (
        <AppModal open={Boolean(job)} onCancel={onClose} footer={null} width={980} title={job ? job.summary : "任务详情"}>
            {job && cmdInfo ? (
                <div className="bridge-modal-body bridge-drawer-stack">
                    {/* 顶部状态与任务摘要卡 */}
                    <div className="bridge-job-summary-card">
                        <div className="flex items-start gap-3">
                            <span className={`bridge-icon-tile is-lg is-${cmdInfo.tone}`} aria-hidden="true">
                                {cmdInfo.icon}
                            </span>
                            <div className="min-w-0 flex-1">
                                <div className="bridge-tool-title-row">
                                    <span className="bridge-tool-name">{cmdInfo.title}</span>
                                    {phaseChip(job.executionPhase)}
                                    {reconcileChip(job.reconcileState)}
                                </div>
                                <div className="bridge-tool-desc mt-1">
                                    设备：{job.deviceName || job.deviceId} · 创建于 {formatTime(job.createdAt)}
                                    {job.completedAt ? ` · 完成于 ${formatTime(job.completedAt)}` : ""}
                                </div>
                                {showCancelChip || job.exitCode !== undefined ? (
                                    <div className="mt-2 flex flex-wrap gap-1.5">
                                        {showCancelChip ? <span className="bridge-chip is-warn">{cancelText[job.cancelIntent] || job.cancelIntent}</span> : null}
                                        {job.exitCode !== undefined ? <span className={`bridge-chip is-mono ${job.exitCode === 0 ? "is-ok" : "is-danger"}`}>退出码 {job.exitCode}</span> : null}
                                    </div>
                                ) : null}
                            </div>
                        </div>
                    </div>

                    {job.executionPhase === "awaiting_local_elevation" && job.elevationDetail ? (
                        <div className="bridge-notice" role="alert">
                            <AlertTriangle className="size-4 bridge-notice-icon" aria-hidden="true" />
                            <div>
                                <strong>等待电脑端二次确认</strong>
                                <span>{getBridgeReasonLabel(job.elevationDetail)}</span>
                            </div>
                        </div>
                    ) : null}

                    {job.progressPct && job.progressPct > 0 && job.progressPct < 100 ? (
                        <div className="bridge-drawer-section">
                            <div className="bridge-drawer-section-head">
                                <span className="bridge-drawer-section-title">{job.progressMessage || "执行进度"}</span>
                                <span className="bridge-chip is-mono">{job.progressPct}%</span>
                            </div>
                            <div className="bridge-progress-track">
                                <div className="bridge-progress-fill" style={{ width: `${job.progressPct}%` }} />
                            </div>
                        </div>
                    ) : null}

                    {job.outputArtifacts && job.outputArtifacts.length > 0 ? (
                        <div className="bridge-drawer-section">
                            <div className="bridge-drawer-section-head">
                                <span className="bridge-drawer-section-title">产出跨设备文件</span>
                                <span className="bridge-chip">{job.outputArtifacts.length} 个</span>
                            </div>
                            <div className="bridge-tool-grid">
                                {job.outputArtifacts.map((art) => (
                                    <a key={art.artifactId} href={`/api/bridge/artifacts/${encodeURIComponent(art.artifactId)}/download`} className="bridge-tool-card no-underline">
                                        <span className="bridge-icon-tile is-green" aria-hidden="true">
                                            <Download className="size-4" />
                                        </span>
                                        <div className="min-w-0 flex-1">
                                            <div className="bridge-tool-name truncate">{art.filename}</div>
                                            <div className="bridge-tool-desc">{art.sizeBytes ? formatBytes(art.sizeBytes) : "点击下载"}</div>
                                        </div>
                                    </a>
                                ))}
                            </div>
                        </div>
                    ) : null}

                    {job.errorMessage ? <Alert type="error" showIcon title={job.errorMessage} /> : null}

                    {/* 可读的执行结果卡片 */}
                    {job.result ? (
                        isProbePayload(job.result) ? (
                            <ProbeCards probe={job.result} />
                        ) : (
                            <div className="bridge-drawer-section">
                                <div className="bridge-drawer-section-head">
                                    <span className="bridge-drawer-section-title">执行结果摘要</span>
                                    <span className="bridge-chip">不可信外部数据</span>
                                </div>
                                <div className="bridge-kv-cards">
                                    {Object.entries(job.result).map(([k, v]) => (
                                        <div key={k} className="bridge-kv-card">
                                            <span className="bridge-kv-k">{k}</span>
                                            <span className="bridge-kv-v">{typeof v === "string" || typeof v === "number" || typeof v === "boolean" ? String(v) : JSON.stringify(v)}</span>
                                        </div>
                                    ))}
                                </div>
                            </div>
                        )
                    ) : null}

                    {/* 请求参数（空对象不再显示丑陋的 {}） */}
                    <div className="bridge-drawer-section">
                        <div className="bridge-drawer-section-head">
                            <span className="bridge-drawer-section-title">请求参数</span>
                        </div>
                        {argEntries.length === 0 ? (
                            <div className="bridge-drawer-muted-box">无需额外参数（只读环境探测或无参调用）。</div>
                        ) : (
                            <div className="bridge-kv-cards">
                                {argEntries.map(([k, v]) => (
                                    <div key={k} className="bridge-kv-card">
                                        <span className="bridge-kv-k">{formatBridgeArgKey(k)}</span>
                                        <span className="bridge-kv-v">{typeof v === "string" || typeof v === "number" || typeof v === "boolean" ? String(v) : JSON.stringify(v)}</span>
                                    </div>
                                ))}
                            </div>
                        )}
                    </div>

                    {job.outputTail ? (
                        <div className="bridge-drawer-section">
                            <div className="bridge-drawer-section-head">
                                <span className="bridge-drawer-section-title">命令输出尾部</span>
                                {job.outputTruncated ? <span className="bridge-chip is-warn">已截断，完整日志保留在本机</span> : null}
                            </div>
                            <pre className="bridge-log-pre">{job.outputTail}</pre>
                        </div>
                    ) : null}

                    <RawJsonDisclosure data={{ arguments: job.arguments ?? {}, result: job.result ?? null }} />
                </div>
            ) : null}
        </AppModal>
    );
}
