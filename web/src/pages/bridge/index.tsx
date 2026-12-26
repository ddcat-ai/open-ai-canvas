import { useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Input, Select } from "antd";
import { Activity, AlertTriangle, BookOpen, Bot, Check, Copy, Download, FileBox, FileText, FolderCheck, KeyRound, Laptop, LayoutGrid, Pause, Pencil, Play, Plus, RefreshCw, ShieldCheck, SlidersHorizontal, Terminal, Trash2, Wrench } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router";

import { AppModal } from "@/components/ui/product/app-modal";
import {
    cancelBridgeJob,
    createBridgeJob,
    createBridgeSessionGrant,
    deleteBridgeArtifact,
    getBridgeLatestRelease,
    listBridgeArtifacts,
    listBridgeDevices,
    listBridgeJobs,
    listBridgeSessionGrants,
    reconcileBridgeJob,
    revokeBridgeDevice,
    revokeBridgeSessionGrant,
    updateBridgeDevice,
    type BridgeDevice,
    type BridgeDeviceRole,
    type BridgeJob,
} from "@/services/api/bridge";
import { useUserStore } from "@/stores/use-user-store";
import { BridgeAgentDocsSection, BridgeCliReferenceSection } from "./bridge-cli-reference";
import { BridgeDeviceDetailModal, BridgeJobDetailModal } from "./bridge-detail-drawers";
import { getBridgeCommandMeta, getBridgeOsLabel, getBridgePhaseMeta, getBridgeReconcileMeta, getBridgeRoleMeta } from "./bridge-labels";
import { BridgePairPanel } from "./bridge-pair-panel";
import { BridgeUsageGuide, buildBridgeSkillMarkdown, downloadBridgeSkillZip, type BridgeGuideMode } from "./bridge-usage-guide";
import "./bridge.css";

function phaseBadge(phase: BridgeJob["executionPhase"]) {
    const meta = getBridgePhaseMeta(phase);
    return <span className={`bridge-chip ${meta.toneClass}`}>{meta.label}</span>;
}

function reconcileBadge(state: BridgeJob["reconcileState"]) {
    const meta = getBridgeReconcileMeta(state);
    return <span className={`bridge-chip ${meta.toneClass}`}>{meta.label}</span>;
}

function shellModeLabel(mode?: string) {
    if (mode === "workspace_confirm") return "Shell: 确认模式";
    if (mode === "trusted_presets") return "Shell: 预设模式";
    return "Shell: 已关闭";
}

const ROLE_OPTIONS: Array<{ value: BridgeDeviceRole; label: string; tone: string }> = [
    { value: "compute", label: "算力节点", tone: "is-info" },
    { value: "rag", label: "RAG 知识库", tone: "is-warn" },
    { value: "editor", label: "剪辑工作站", tone: "is-ok" },
    { value: "general", label: "通用设备", tone: "" },
];

const GRANT_COMMANDS: Array<{ value: string; label: string }> = [
    { value: "probe.system", label: "环境探测" },
    { value: "rag.search", label: "RAG 检索" },
    { value: "rag.ingest", label: "RAG 入库" },
    { value: "comfyui.run_workflow", label: "ComfyUI 渲染" },
    { value: "jianying.create_draft", label: "剪映草稿" },
    { value: "media.inspect", label: "媒体质检" },
    { value: "mcp.call_tool", label: "本地 MCP" },
    { value: "shell.preset", label: "固定预设" },
];

function roleLabel(role: BridgeDeviceRole) {
    const meta = getBridgeRoleMeta(role);
    return { value: role, label: meta.label, tone: meta.tone };
}

function formatArtifactSize(bytes: number) {
    if (!bytes || bytes <= 0) return "0 B";
    if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
    if (bytes >= 1024) return `${Math.round(bytes / 1024)} KB`;
    return `${bytes} B`;
}

export default function BridgePage() {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const userId = useUserStore((state) => state.user?.id);
    const [searchParams, setSearchParams] = useSearchParams();
    const origin = typeof window === "undefined" ? "" : window.location.origin;
    const scrollContainerRef = useRef<HTMLElement>(null);

    const [activeSection, setActiveSection] = useState("bridge-overview");
    const [guideMode, setGuideMode] = useState<BridgeGuideMode>("desktop");
    const [skillPreviewOpen, setSkillPreviewOpen] = useState(false);
    const [pairModalOpen, setPairModalOpen] = useState(false);
    const [pairInitialCode, setPairInitialCode] = useState("");
    const [showSetupModal, setShowSetupModal] = useState(false);
    const [inspectDevice, setInspectDevice] = useState<BridgeDevice | null>(null);
    const [renameDevice, setRenameDevice] = useState<BridgeDevice | null>(null);
    const [renameValue, setRenameValue] = useState("");
    const [profileDevice, setProfileDevice] = useState<BridgeDevice | null>(null);
    const [profileRoles, setProfileRoles] = useState<BridgeDeviceRole[]>([]);
    const [profileTags, setProfileTags] = useState("");
    const [profileConcurrency, setProfileConcurrency] = useState(2);
    const [profileDesc, setProfileDesc] = useState("");
    const [grantModalOpen, setGrantModalOpen] = useState(false);
    const [grantLabel, setGrantLabel] = useState("本集短剧协同授权");
    const [grantRoles, setGrantRoles] = useState<BridgeDeviceRole[]>(["compute", "rag", "editor"]);
    const [grantCommands, setGrantCommands] = useState<string[]>(["rag.search", "comfyui.run_workflow", "jianying.create_draft", "media.inspect"]);
    const [grantMaxJobs, setGrantMaxJobs] = useState(20);
    const [grantTTLMin, setGrantTTLMin] = useState(120);
    const [revokeTarget, setRevokeTarget] = useState<BridgeDevice | null>(null);
    const [inspectJob, setInspectJob] = useState<BridgeJob | null>(null);
    const [reconcileTarget, setReconcileTarget] = useState<BridgeJob | null>(null);
    const [reconcileOutcome, setReconcileOutcome] = useState<"succeeded" | "failed" | "cancelled">("failed");
    const [reconcileNote, setReconcileNote] = useState("");
    const [probingDeviceId, setProbingDeviceId] = useState<string | null>(null);

    const releaseQuery = useQuery({
        queryKey: ["bridge", "release-latest"],
        queryFn: ({ signal }) => getBridgeLatestRelease(signal),
        staleTime: 60_000,
    });

    const devicesQuery = useQuery({
        queryKey: ["bridge", userId, "devices"],
        queryFn: ({ signal }) => listBridgeDevices(signal),
        enabled: Boolean(userId),
        refetchInterval: 8_000,
    });

    const jobsQuery = useQuery({
        queryKey: ["bridge", userId, "jobs"],
        queryFn: ({ signal }) => listBridgeJobs({ limit: 30 }, signal),
        enabled: Boolean(userId),
        refetchInterval: 6_000,
    });

    const artifactsQuery = useQuery({
        queryKey: ["bridge", userId, "artifacts"],
        queryFn: ({ signal }) => listBridgeArtifacts(40, signal),
        enabled: Boolean(userId),
        refetchInterval: 10_000,
    });

    const grantsQuery = useQuery({
        queryKey: ["bridge", userId, "grants"],
        queryFn: ({ signal }) => listBridgeSessionGrants(signal),
        enabled: Boolean(userId),
        refetchInterval: 15_000,
    });

    const artifacts = artifactsQuery.data?.artifacts ?? [];
    const grants = grantsQuery.data?.grants ?? [];

    const devices = devicesQuery.data?.devices ?? [];
    const activeDevices = useMemo(() => devices.filter((d) => d.status === "active"), [devices]);
    const onlineCount = useMemo(() => activeDevices.filter((d) => d.connectionState === "online").length, [activeDevices]);
    const mcpToolCount = useMemo(() => {
        let count = 0;
        for (const d of activeDevices) {
            for (const s of d.capabilities?.mcpServers ?? []) {
                count += (s.tools ?? []).filter((t) => t.whitelisted).length;
            }
        }
        return count;
    }, [activeDevices]);
    const jobs = jobsQuery.data?.jobs ?? [];
    const pendingAttentionCount = useMemo(() => jobs.filter((j) => j.executionPhase === "awaiting_local_elevation" || j.reconcileState === "outcome_unknown" || j.reconcileState === "reconciling").length, [jobs]);
    const skillMarkdown = useMemo(() => buildBridgeSkillMarkdown(origin), [origin]);

    const stepLabels = useMemo(
        () =>
            guideMode === "desktop"
                ? [
                      { id: "guide-step-1", label: "1. 安装桌面客户端" },
                      { id: "guide-step-2", label: "2. 绑定账号" },
                      { id: "guide-step-3", label: "3. 配置信任与 MCP" },
                      { id: "guide-step-4", label: "4. 双向联动" },
                  ]
                : [
                      { id: "guide-step-1", label: "1. 安装 CLI" },
                      { id: "guide-step-2", label: "2. 登录并绑定" },
                      { id: "guide-step-3", label: "3. 安装 Skill / MCP" },
                      { id: "guide-step-4", label: "4. 划定信任并启动" },
                  ],
        [guideMode],
    );

    const observedIds = useMemo(
        () => [
            "bridge-overview",
            "bridge-guide",
            "guide-step-1",
            "guide-step-2",
            "guide-step-3",
            "guide-step-4",
            "bridge-agent-docs",
            "bridge-cli-ref",
            "bridge-devices",
            "bridge-grants",
            "bridge-artifacts",
            ...(jobs.length > 0 ? ["bridge-jobs"] : []),
            "bridge-scenarios",
            "bridge-security",
        ],
        [jobs.length],
    );

    const urlPairParam = searchParams.get("pair") ?? searchParams.get("code");
    useEffect(() => {
        if (urlPairParam === null) return;
        const clean = urlPairParam === "1" ? "" : urlPairParam.trim();
        setPairInitialCode(clean);
        setPairModalOpen(true);
    }, [urlPairParam]);

    const closePairModal = () => {
        setPairModalOpen(false);
        setPairInitialCode("");
        if (searchParams.has("pair") || searchParams.has("code")) {
            const next = new URLSearchParams(searchParams);
            next.delete("pair");
            next.delete("code");
            setSearchParams(next, { replace: true });
        }
    };

    useEffect(() => {
        const root = scrollContainerRef.current;
        if (!root || typeof IntersectionObserver === "undefined") return;
        const observer = new IntersectionObserver(
            (entries) => {
                const visible = entries.filter((entry) => entry.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top);
                if (visible[0]?.target.id) {
                    setActiveSection(visible[0].target.id);
                }
            },
            { root, rootMargin: "-10% 0px -65% 0px", threshold: [0, 0.25] },
        );
        for (const id of observedIds) {
            const el = document.getElementById(id);
            if (el) observer.observe(el);
        }
        return () => observer.disconnect();
    }, [observedIds, guideMode]);

    const scrollToSection = (id: string) => {
        const target = document.getElementById(id);
        if (!target) return;
        setActiveSection(id);
        target.scrollIntoView({ behavior: "smooth", block: "start" });
    };

    const refreshAll = () => {
        void queryClient.invalidateQueries({ queryKey: ["bridge", userId] });
    };

    const handleDownloadSkill = () => {
        try {
            downloadBridgeSkillZip(origin);
            message.success("已下载 yingce-bridge-skill.zip");
        } catch {
            message.error("打包下载失败，请先预览后复制内容");
        }
    };

    const handleCopySkill = () => {
        void navigator.clipboard
            ?.writeText(skillMarkdown)
            .then(() => message.success("已复制 SKILL.md 全文"))
            .catch(() => message.warning("复制失败，请手动选中复制"));
    };

    const handleProbe = async (device: BridgeDevice) => {
        setProbingDeviceId(device.id);
        try {
            await createBridgeJob({ deviceId: device.id, command: "probe.system", arguments: {}, timeoutSec: 20, summary: "环境探测与软件检测" });
            message.success(`已向「${device.name}」发送探测任务`);
            refreshAll();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "发送探测失败");
        } finally {
            setProbingDeviceId(null);
        }
    };

    const handleTogglePause = async (device: BridgeDevice) => {
        try {
            await updateBridgeDevice(device.id, { paused: !device.paused });
            message.success(device.paused ? "已恢复接单" : "已暂停接单");
            refreshAll();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "更新失败");
        }
    };

    const handleRename = async () => {
        if (!renameDevice || !renameValue.trim()) return;
        try {
            await updateBridgeDevice(renameDevice.id, { name: renameValue.trim() });
            message.success("设备名称已更新");
            setRenameDevice(null);
            refreshAll();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "重命名失败");
        }
    };

    const handleOpenProfile = (dev: BridgeDevice) => {
        setProfileDevice(dev);
        setProfileRoles(dev.roles ?? []);
        setProfileTags((dev.tags ?? []).join(", "));
        setProfileConcurrency(dev.maxConcurrency ?? 2);
        setProfileDesc(dev.description ?? "");
    };

    const handleSaveProfile = async () => {
        if (!profileDevice) return;
        try {
            const tags = profileTags
                .split(/[,，]/)
                .map((s) => s.trim())
                .filter(Boolean);
            await updateBridgeDevice(profileDevice.id, {
                roles: profileRoles,
                tags,
                maxConcurrency: profileConcurrency,
                description: profileDesc.trim(),
            });
            message.success("已更新设备角色、标签与并发上限");
            setProfileDevice(null);
            refreshAll();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        }
    };

    const handleCreateGrant = async () => {
        if (grantCommands.length === 0) {
            message.warning("请至少选择一种允许的命令");
            return;
        }
        try {
            await createBridgeSessionGrant({
                label: grantLabel.trim() || "短剧协同批授权",
                allowedRoles: grantRoles,
                allowedCommands: grantCommands,
                maxJobs: grantMaxJobs,
                ttlMinutes: grantTTLMin,
            });
            message.success("已创建跨设备会话批授权");
            setGrantModalOpen(false);
            refreshAll();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "创建失败");
        }
    };

    const handleRevokeGrant = async (id: string) => {
        try {
            await revokeBridgeSessionGrant(id);
            message.success("已撤销会话批授权");
            refreshAll();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "撤销失败");
        }
    };

    const handleDeleteArtifact = async (id: string) => {
        try {
            await deleteBridgeArtifact(id);
            message.success("已删除产物文件");
            refreshAll();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "删除失败");
        }
    };

    const handleRevoke = async () => {
        if (!revokeTarget) return;
        try {
            await revokeBridgeDevice(revokeTarget.id);
            message.success("设备已撤销");
            setRevokeTarget(null);
            refreshAll();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "撤销失败");
        }
    };

    const handleCancelJob = async (job: BridgeJob) => {
        try {
            await cancelBridgeJob(job.id);
            message.success("已发送取消请求");
            refreshAll();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "取消失败");
        }
    };

    const handleReconcile = async () => {
        if (!reconcileTarget || !reconcileNote.trim()) {
            message.warning("请填写人工核对说明");
            return;
        }
        try {
            await reconcileBridgeJob(reconcileTarget.id, { outcome: reconcileOutcome, note: reconcileNote.trim() });
            message.success("已记录人工核对结果");
            setReconcileTarget(null);
            setReconcileNote("");
            refreshAll();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "提交核对失败");
        }
    };

    const isGuideActive = activeSection === "bridge-guide" || activeSection.startsWith("guide-step-");

    return (
        <main ref={scrollContainerRef} className="bridge-page app-workspace-page h-full overflow-y-auto">
            <div className="bridge-layout">
                {/* 左侧粘性快速目录 */}
                <aside className="bridge-sidebar" aria-label="页面快速目录">
                    <div className="bridge-sidebar-head">
                        <span className="bridge-sidebar-kicker">YINGCE BRIDGE</span>
                        <div className="bridge-sidebar-title-row">
                            <h2 className="bridge-sidebar-title">本地连接</h2>
                        </div>
                        <span className={`bridge-sidebar-status ${onlineCount > 0 ? "is-online" : ""}`}>
                            <span className={`bridge-status-dot ${onlineCount > 0 ? "is-online" : ""}`} aria-hidden="true" />
                            <span>{onlineCount > 0 ? `${onlineCount} / ${activeDevices.length} 台在线` : devices.length > 0 ? "暂无在线设备" : "尚未绑定设备"}</span>
                        </span>
                    </div>

                    <nav className="bridge-toc" aria-label="章节跳转">
                        <p className="bridge-toc-group-label">快速目录</p>
                        <button type="button" className={`bridge-toc-link ${activeSection === "bridge-overview" ? "is-active" : ""}`} onClick={() => scrollToSection("bridge-overview")}>
                            <span className="bridge-toc-link-main">
                                <LayoutGrid className="size-3.5 shrink-0" aria-hidden="true" />
                                <span>概览与状态</span>
                            </span>
                        </button>

                        <button type="button" className={`bridge-toc-link ${isGuideActive ? "is-active" : ""}`} onClick={() => scrollToSection("bridge-guide")}>
                            <span className="bridge-toc-link-main">
                                <BookOpen className="size-3.5 shrink-0" aria-hidden="true" />
                                <span>安装与使用指南</span>
                            </span>
                        </button>
                        <div className="bridge-toc-sub" aria-label="使用步骤">
                            {stepLabels.map((step) => (
                                <button key={step.id} type="button" className={`bridge-toc-sublink ${activeSection === step.id ? "is-active" : ""}`} onClick={() => scrollToSection(step.id)}>
                                    {step.label}
                                </button>
                            ))}
                        </div>

                        <button type="button" className={`bridge-toc-link ${activeSection === "bridge-agent-docs" ? "is-active" : ""}`} onClick={() => scrollToSection("bridge-agent-docs")}>
                            <span className="bridge-toc-link-main">
                                <Bot className="size-3.5 shrink-0" aria-hidden="true" />
                                <span>不同 Agent 对接</span>
                            </span>
                        </button>

                        <button type="button" className={`bridge-toc-link ${activeSection === "bridge-cli-ref" ? "is-active" : ""}`} onClick={() => scrollToSection("bridge-cli-ref")}>
                            <span className="bridge-toc-link-main">
                                <Terminal className="size-3.5 shrink-0" aria-hidden="true" />
                                <span>CLI 全量命令参考</span>
                            </span>
                        </button>

                        <button type="button" className={`bridge-toc-link ${activeSection === "bridge-devices" ? "is-active" : ""}`} onClick={() => scrollToSection("bridge-devices")}>
                            <span className="bridge-toc-link-main">
                                <Laptop className="size-3.5 shrink-0" aria-hidden="true" />
                                <span>已绑定设备</span>
                            </span>
                            <span className="bridge-toc-count">{devices.length}</span>
                        </button>

                        <button type="button" className={`bridge-toc-link ${activeSection === "bridge-grants" ? "is-active" : ""}`} onClick={() => scrollToSection("bridge-grants")}>
                            <span className="bridge-toc-link-main">
                                <KeyRound className="size-3.5 shrink-0" aria-hidden="true" />
                                <span>会话批授权</span>
                            </span>
                            <span className="bridge-toc-count">{grants.filter((g) => g.active).length}</span>
                        </button>

                        <button type="button" className={`bridge-toc-link ${activeSection === "bridge-artifacts" ? "is-active" : ""}`} onClick={() => scrollToSection("bridge-artifacts")}>
                            <span className="bridge-toc-link-main">
                                <FileBox className="size-3.5 shrink-0" aria-hidden="true" />
                                <span>跨设备产物</span>
                            </span>
                            <span className="bridge-toc-count">{artifacts.length}</span>
                        </button>

                        {jobs.length > 0 ? (
                            <button type="button" className={`bridge-toc-link ${activeSection === "bridge-jobs" ? "is-active" : ""}`} onClick={() => scrollToSection("bridge-jobs")}>
                                <span className="bridge-toc-link-main">
                                    <Activity className="size-3.5 shrink-0" aria-hidden="true" />
                                    <span>执行记录</span>
                                </span>
                                <span className="bridge-toc-count">{jobs.length}</span>
                            </button>
                        ) : null}

                        <button type="button" className={`bridge-toc-link ${activeSection === "bridge-scenarios" ? "is-active" : ""}`} onClick={() => scrollToSection("bridge-scenarios")}>
                            <span className="bridge-toc-link-main">
                                <Wrench className="size-3.5 shrink-0" aria-hidden="true" />
                                <span>能力与场景</span>
                            </span>
                        </button>

                        <button type="button" className={`bridge-toc-link ${activeSection === "bridge-security" ? "is-active" : ""}`} onClick={() => scrollToSection("bridge-security")}>
                            <span className="bridge-toc-link-main">
                                <ShieldCheck className="size-3.5 shrink-0" aria-hidden="true" />
                                <span>安全边界与 FAQ</span>
                            </span>
                        </button>
                    </nav>

                    <div className="bridge-sidebar-divider" />

                    <div className="bridge-sidebar-actions">
                        <button type="button" className="bridge-sidebar-action-btn" onClick={() => setPairModalOpen(true)}>
                            <KeyRound className="size-3.5 shrink-0" aria-hidden="true" />
                            <span>输入配对码绑定</span>
                        </button>
                        <button type="button" className="bridge-sidebar-action-btn" onClick={() => setSkillPreviewOpen(true)}>
                            <FileText className="size-3.5 shrink-0" aria-hidden="true" />
                            <span>在线预览 SKILL.md</span>
                        </button>
                        <button type="button" className="bridge-sidebar-action-btn" onClick={handleDownloadSkill}>
                            <Download className="size-3.5 shrink-0" aria-hidden="true" />
                            <span>下载 Skill 包 (.zip)</span>
                        </button>
                    </div>
                </aside>

                {/* 右侧全宽内容区 */}
                <div className="bridge-content">
                    <section id="bridge-overview" className="bridge-anchor space-y-4">
                        <header className="bridge-hero">
                            <div className="bridge-hero-main">
                                <span className="bridge-hero-icon" aria-hidden="true">
                                    <Laptop className="size-5" />
                                </span>
                                <div className="min-w-0">
                                    <div className="bridge-hero-title-row">
                                        <h1 className="bridge-hero-title">本地连接 (yingce-bridge)</h1>
                                        {releaseQuery.data?.version ? <span className="bridge-chip is-mono">v{releaseQuery.data.version}</span> : null}
                                    </div>
                                    <p className="bridge-hero-desc">
                                        在你的电脑安装轻量桌面客户端（macOS / Windows / Linux），让在线影策 Agent 在你划定的信任范围内调用本地 MCP、受控 Shell 和本机软件；同时支持反向把在线画布暴露给 Codex / Claude Code。无需公网 IP，路径和密钥留在本机。
                                    </p>
                                </div>
                            </div>
                            <div className="bridge-hero-actions">
                                <Button icon={<RefreshCw className="size-3.5" />} onClick={refreshAll}>
                                    刷新
                                </Button>
                                <Button icon={<KeyRound className="size-3.5" />} onClick={() => setPairModalOpen(true)}>
                                    输入配对码
                                </Button>
                                {devices.length > 0 ? (
                                    <Button type="primary" icon={<Plus className="size-3.5" />} onClick={() => setShowSetupModal(true)}>
                                        添加新设备
                                    </Button>
                                ) : null}
                            </div>
                        </header>

                        <div className="bridge-stats-row" aria-label="连接概览">
                            <div className="bridge-stat-card">
                                <span className="bridge-stat-label">在线设备</span>
                                <span className="bridge-stat-value">{activeDevices.length > 0 ? `${onlineCount} / ${activeDevices.length}` : "未绑定"}</span>
                                <span className="bridge-stat-hint">{activeDevices.length > 0 ? "主动 WSS 长连接保活" : "完成下方 4 步即可上线"}</span>
                            </div>
                            <div className="bridge-stat-card">
                                <span className="bridge-stat-label">白名单 MCP 工具</span>
                                <span className="bridge-stat-value">{mcpToolCount}</span>
                                <span className="bridge-stat-hint">云端仅同步脱敏 Schema</span>
                            </div>
                            <div className="bridge-stat-card">
                                <span className="bridge-stat-label">待提权 / 待核对</span>
                                <span className="bridge-stat-value">{pendingAttentionCount}</span>
                                <span className="bridge-stat-hint">越界操作需回本机二次确认</span>
                            </div>
                            <div className="bridge-stat-card">
                                <span className="bridge-stat-label">支持平台</span>
                                <span className="bridge-stat-value">macOS · Win · Linux</span>
                                <span className="bridge-stat-hint">桌面客户端 + 单文件 CLI</span>
                            </div>
                        </div>

                        {releaseQuery.data?.unsignedNotice ? (
                            <div className="bridge-notice" role="note">
                                <AlertTriangle className="size-4 bridge-notice-icon" aria-hidden="true" />
                                <div>
                                    <strong>内测安装包签名提示</strong>
                                    <span>{releaseQuery.data.unsignedNotice}</span>
                                </div>
                            </div>
                        ) : null}
                    </section>

                    {/* 完整使用指南 */}
                    <div id="bridge-guide" className="bridge-anchor">
                        <BridgeUsageGuide origin={origin} release={releaseQuery.data} mode={guideMode} onModeChange={setGuideMode} onOpenPreview={() => setSkillPreviewOpen(true)} onOpenPair={() => setPairModalOpen(true)} />
                    </div>

                    {/* 不同 AI Agent 对接指南 */}
                    <div id="bridge-agent-docs" className="bridge-anchor">
                        <BridgeAgentDocsSection origin={origin} />
                    </div>

                    {/* CLI 全量命令参考手册 */}
                    <div id="bridge-cli-ref" className="bridge-anchor">
                        <BridgeCliReferenceSection origin={origin} />
                    </div>

                    {/* 已绑定设备 */}
                    <section id="bridge-devices" className="bridge-anchor bridge-section" aria-label="已绑定设备">
                        <div className="bridge-section-head">
                            <h2 className="bridge-section-title">已绑定设备</h2>
                            <span className="bridge-chip">{devices.length} 台</span>
                        </div>
                        {devices.length === 0 ? (
                            <div className="bridge-empty-card">
                                <div>
                                    <div className="bridge-empty-title">还没有绑定的电脑</div>
                                    <p className="bridge-empty-desc">按上方指南安装桌面端或执行 login 命令完成绑定后，这里会实时显示设备在线状态、信任版本与白名单 MCP 工具。</p>
                                </div>
                                <Button icon={<KeyRound className="size-3.5" />} onClick={() => setPairModalOpen(true)}>
                                    已有配对码？立即绑定
                                </Button>
                            </div>
                        ) : (
                            <div className="bridge-device-grid">
                                {devices.map((dev) => {
                                    const trust = dev.capabilities?.trustProfile;
                                    const mcpCount = (dev.capabilities?.mcpServers ?? []).reduce((sum, s) => sum + (s.tools ?? []).filter((t) => t.whitelisted).length, 0);
                                    return (
                                        <article key={dev.id} className="bridge-device-card">
                                            <div className="bridge-device-head">
                                                <div className="min-w-0">
                                                    <div className="bridge-device-name">
                                                        <span className={`bridge-status-dot ${dev.connectionState === "online" ? "is-online" : dev.connectionState === "suspect" ? "is-suspect" : ""}`} aria-hidden="true" />
                                                        <span className="truncate">{dev.name}</span>
                                                        {dev.status === "active" ? (
                                                            <Button
                                                                type="text"
                                                                size="small"
                                                                icon={<Pencil className="size-3.5" />}
                                                                aria-label="重命名设备"
                                                                onClick={() => {
                                                                    setRenameDevice(dev);
                                                                    setRenameValue(dev.name);
                                                                }}
                                                            />
                                                        ) : null}
                                                    </div>
                                                    <div className="bridge-device-meta">
                                                        {getBridgeOsLabel(dev.platform, dev.arch).full} · 客户端 v{dev.clientVersion} · 指纹 {dev.keyThumbprint.slice(0, 19)}…
                                                    </div>
                                                </div>
                                                <span className={`bridge-chip ${dev.status === "revoked" ? "is-danger" : dev.connectionState === "online" ? "is-ok" : dev.connectionState === "suspect" ? "is-warn" : ""}`}>
                                                    {dev.status === "revoked" ? "已撤销" : dev.connectionState === "online" ? (dev.paused ? "在线 · 已暂停" : "在线") : dev.connectionState === "suspect" ? "失联可疑" : "离线"}
                                                </span>
                                            </div>

                                            <div className="bridge-badges">
                                                {(dev.roles ?? []).map((r) => {
                                                    const rm = roleLabel(r);
                                                    return (
                                                        <span key={r} className={`bridge-chip ${rm.tone}`}>
                                                            {rm.label}
                                                        </span>
                                                    );
                                                })}
                                                {(dev.tags ?? []).map((t) => (
                                                    <span key={t} className="bridge-chip">
                                                        #{t}
                                                    </span>
                                                ))}
                                                <span className="bridge-chip">
                                                    <ShieldCheck className="size-3" aria-hidden="true" />
                                                    {shellModeLabel(trust?.shell.mode)}
                                                </span>
                                                <span className="bridge-chip">
                                                    <Wrench className="size-3" aria-hidden="true" />
                                                    MCP: {mcpCount}
                                                </span>
                                                <span className="bridge-chip">
                                                    <FolderCheck className="size-3" aria-hidden="true" />
                                                    目录: {trust?.workspaceRoots?.length ?? 0}
                                                </span>
                                                <span className="bridge-chip is-mono">并发 {dev.maxConcurrency ?? 2}</span>
                                                <span className="bridge-chip is-mono">信任 v{dev.grantRevision}</span>
                                            </div>

                                            <div className="bridge-device-actions">
                                                <Button size="small" onClick={() => setInspectDevice(dev)}>
                                                    查看能力与 MCP
                                                </Button>
                                                {dev.status === "active" ? (
                                                    <>
                                                        <Button size="small" icon={<SlidersHorizontal className="size-3.5" />} onClick={() => handleOpenProfile(dev)}>
                                                            角色与并发
                                                        </Button>
                                                        <Button size="small" disabled={dev.connectionState !== "online" || dev.paused} loading={probingDeviceId === dev.id} onClick={() => void handleProbe(dev)}>
                                                            环境探测
                                                        </Button>
                                                        <Button size="small" icon={dev.paused ? <Play className="size-3.5" /> : <Pause className="size-3.5" />} onClick={() => void handleTogglePause(dev)}>
                                                            {dev.paused ? "恢复" : "暂停"}
                                                        </Button>
                                                        <Button size="small" danger icon={<Trash2 className="size-3.5" />} onClick={() => setRevokeTarget(dev)}>
                                                            撤销
                                                        </Button>
                                                    </>
                                                ) : null}
                                            </div>
                                        </article>
                                    );
                                })}
                            </div>
                        )}
                    </section>

                    {/* 最近执行与核对记录 */}
                    {jobs.length > 0 ? (
                        <section id="bridge-jobs" className="bridge-anchor bridge-section" aria-label="最近本地任务">
                            <div className="bridge-section-head">
                                <h2 className="bridge-section-title">最近执行与核对记录</h2>
                                <span className="bridge-chip">{jobs.length} 条</span>
                            </div>
                            <div className="bridge-table-wrap">
                                <table className="bridge-table">
                                    <thead>
                                        <tr>
                                            <th>任务摘要</th>
                                            <th>设备</th>
                                            <th>执行状态</th>
                                            <th>证据状态</th>
                                            <th>操作</th>
                                        </tr>
                                    </thead>
                                    <tbody>
                                        {jobs.map((job) => (
                                            <tr key={job.id}>
                                                <td>
                                                    <div className="font-medium text-foreground">{job.summary}</div>
                                                    {job.summary !== getBridgeCommandMeta(job.command).title ? <div className="text-muted-foreground text-[12px]">{getBridgeCommandMeta(job.command).title}</div> : null}
                                                    {job.progressPct && job.progressPct > 0 && job.progressPct < 100 && ["starting", "running", "submitted"].includes(job.executionPhase) ? (
                                                        <div className="mt-1.5 space-y-1">
                                                            <div className="bridge-progress-track">
                                                                <div className="bridge-progress-fill" style={{ width: `${job.progressPct}%` }} />
                                                            </div>
                                                            <div className="text-[11px] text-muted-foreground">
                                                                {job.progressMessage || "执行中"} · {job.progressPct}%
                                                            </div>
                                                        </div>
                                                    ) : null}
                                                    {job.executionPhase === "awaiting_local_elevation" && job.elevationDetail ? <div className="mt-1 text-amber-600 dark:text-amber-400">越界原因：{job.elevationDetail}（请在电脑弹窗确认）</div> : null}
                                                </td>
                                                <td className="text-muted-foreground">{job.deviceName || job.deviceId}</td>
                                                <td>{phaseBadge(job.executionPhase)}</td>
                                                <td>{reconcileBadge(job.reconcileState)}</td>
                                                <td>
                                                    <div className="flex flex-wrap gap-1.5">
                                                        <Button size="small" onClick={() => setInspectJob(job)}>
                                                            详情
                                                        </Button>
                                                        {!["succeeded", "failed", "cancelled", "rejected"].includes(job.executionPhase) ? (
                                                            <Button size="small" danger onClick={() => void handleCancelJob(job)}>
                                                                取消
                                                            </Button>
                                                        ) : null}
                                                        {job.reconcileState === "outcome_unknown" || job.reconcileState === "reconciling" ? (
                                                            <Button size="small" onClick={() => setReconcileTarget(job)}>
                                                                人工核对
                                                            </Button>
                                                        ) : null}
                                                    </div>
                                                </td>
                                            </tr>
                                        ))}
                                    </tbody>
                                </table>
                            </div>
                        </section>
                    ) : null}

                    {/* 会话批授权 */}
                    <section id="bridge-grants" className="bridge-anchor bridge-section" aria-label="会话批授权">
                        <div className="bridge-section-head">
                            <h2 className="bridge-section-title">会话批授权（剧目级免重复弹窗）</h2>
                            <Button size="small" icon={<Plus className="size-3.5" />} onClick={() => setGrantModalOpen(true)}>
                                新建批授权
                            </Button>
                        </div>
                        {grants.length === 0 ? (
                            <div className="bridge-empty-card">
                                <div>
                                    <div className="bridge-empty-title">暂无活跃的批授权令牌</div>
                                    <p className="bridge-empty-desc">开拍一集短剧前，可一次性授权小影在 2 小时 / 20 次任务内自动调度「算力 + RAG + 剪映」设备，越界仍回本机确认。</p>
                                </div>
                                <Button size="small" icon={<KeyRound className="size-3.5" />} onClick={() => setGrantModalOpen(true)}>
                                    创建授权
                                </Button>
                            </div>
                        ) : (
                            <div className="bridge-device-grid">
                                {grants.map((g) => (
                                    <article key={g.id} className="bridge-device-card">
                                        <div className="bridge-device-head">
                                            <div className="min-w-0">
                                                <div className="bridge-device-name">{g.label}</div>
                                                <div className="bridge-device-meta">
                                                    已用 {g.usedJobs} / {g.maxJobs} 次 · 到期 {new Date(g.expiresAt).toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" })}
                                                </div>
                                            </div>
                                            <span className={`bridge-chip ${g.active ? "is-ok" : ""}`}>{g.active ? "生效中" : g.revokedAt ? "已撤销" : "已过期/用尽"}</span>
                                        </div>
                                        <div className="bridge-badges">
                                            {(g.allowedRoles ?? []).map((r) => (
                                                <span key={r} className={`bridge-chip ${roleLabel(r).tone}`}>
                                                    {roleLabel(r).label}
                                                </span>
                                            ))}
                                            {(g.allowedCommands ?? []).map((c) => (
                                                <span key={c} className="bridge-chip is-mono">
                                                    {c}
                                                </span>
                                            ))}
                                        </div>
                                        {g.active ? (
                                            <div className="bridge-device-actions">
                                                <Button size="small" danger onClick={() => void handleRevokeGrant(g.id)}>
                                                    立即撤销
                                                </Button>
                                            </div>
                                        ) : null}
                                    </article>
                                ))}
                            </div>
                        )}
                    </section>

                    {/* 跨设备产物 */}
                    <section id="bridge-artifacts" className="bridge-anchor bridge-section" aria-label="跨设备产物">
                        <div className="bridge-section-head">
                            <h2 className="bridge-section-title">跨设备产物中转区</h2>
                            <span className="bridge-chip">{artifacts.length} 个文件</span>
                        </div>
                        {artifacts.length === 0 ? (
                            <div className="bridge-empty-card">
                                <div>
                                    <div className="bridge-empty-title">暂无中转产物</div>
                                    <p className="bridge-empty-desc">算力机渲染的成片/帧或剪辑机打包的剪映草稿会暂存此处（SHA-256 校验，上限 256MB），供另一台电脑自动拉取。</p>
                                </div>
                            </div>
                        ) : (
                            <div className="bridge-table-wrap">
                                <table className="bridge-table">
                                    <thead>
                                        <tr>
                                            <th>文件名</th>
                                            <th>大小</th>
                                            <th>状态</th>
                                            <th>SHA-256</th>
                                            <th>操作</th>
                                        </tr>
                                    </thead>
                                    <tbody>
                                        {artifacts.map((art) => (
                                            <tr key={art.id}>
                                                <td className="font-medium text-foreground">{art.filename}</td>
                                                <td className="text-muted-foreground">{formatArtifactSize(art.sizeBytes)}</td>
                                                <td>
                                                    <span className={`bridge-chip ${art.status === "ready" ? "is-ok" : "is-warn"}`}>{art.status === "ready" ? "可拉取" : "待上传"}</span>
                                                </td>
                                                <td className="font-mono text-[11.5px] text-muted-foreground">{art.sha256 ? `${art.sha256.slice(0, 12)}…` : "—"}</td>
                                                <td>
                                                    <div className="flex gap-1.5">
                                                        {art.status === "ready" && art.downloadUrl ? (
                                                            <Button size="small" icon={<Download className="size-3.5" />} href={art.downloadUrl}>
                                                                下载
                                                            </Button>
                                                        ) : null}
                                                        <Button size="small" danger icon={<Trash2 className="size-3.5" />} onClick={() => void handleDeleteArtifact(art.id)}>
                                                            删除
                                                        </Button>
                                                    </div>
                                                </td>
                                            </tr>
                                        ))}
                                    </tbody>
                                </table>
                            </div>
                        )}
                    </section>

                    {/* 能力与场景 */}
                    <section id="bridge-scenarios" className="bridge-anchor bridge-section" aria-label="能力与场景">
                        <h2 className="bridge-section-title">能力与应用场景</h2>
                        <div className="bridge-scenarios">
                            <div className="bridge-scenario-card">
                                <span className="bridge-scenario-icon" aria-hidden="true">
                                    <Terminal className="size-4" />
                                </span>
                                <div className="bridge-scenario-title">受控 Shell 与预设</div>
                                <p className="bridge-scenario-desc">调用本机 FFmpeg 批量压制、抽帧或运行你定义的固定脚本，进程组强杀不留孤儿任务。</p>
                            </div>
                            <div className="bridge-scenario-card">
                                <span className="bridge-scenario-icon" aria-hidden="true">
                                    <Wrench className="size-4" />
                                </span>
                                <div className="bridge-scenario-title">本地 MCP 宿主</div>
                                <p className="bridge-scenario-desc">把 Blender、Playwright、Filesystem 或自建 stdio MCP 接进 Bridge，云端 Agent 立即可按白名单调用。</p>
                            </div>
                            <div className="bridge-scenario-card">
                                <span className="bridge-scenario-icon" aria-hidden="true">
                                    <KeyRound className="size-4" />
                                </span>
                                <div className="bridge-scenario-title">双向画布连接</div>
                                <p className="bridge-scenario-desc">
                                    使用同一设备身份运行 <code>yingce-bridge mcp</code>，让 Codex / Claude Code 直接读写你的在线影策画布。
                                </p>
                            </div>
                            <div className="bridge-scenario-card">
                                <span className="bridge-scenario-icon" aria-hidden="true">
                                    <Check className="size-4" />
                                </span>
                                <div className="bridge-scenario-title">信任包络机制</div>
                                <p className="bridge-scenario-desc">本机一次划定目录、工具与有效期；范围内网页审批直放，越界自动弹窗回本机确认。</p>
                            </div>
                        </div>
                    </section>

                    {/* 安全边界与 FAQ */}
                    <section id="bridge-security" className="bridge-anchor bridge-faq-card" aria-label="安全边界与常见问题">
                        <div className="flex items-center gap-2">
                            <ShieldCheck className="size-4 shrink-0" aria-hidden="true" />
                            <h2 className="bridge-section-title">安全边界、断网恢复与常见问题</h2>
                        </div>
                        <ul className="bridge-faq-list">
                            <li>本地私钥与 Refresh Token 保存在系统密钥库（macOS Keychain / Windows DPAPI / Linux Secret Service）；无桌面 Linux 服务器会降级至 0600 权限文件并明确提示。</li>
                            <li>云端只接收脱敏后的目录别名、Shell 模式摘要和 MCP 工具 Schema，绝不上传绝对路径、环境变量值或本地密钥。</li>
                            <li>
                                Shell 与第三方 stdio MCP 以当前操作系统用户权限运行，<strong>不是完全容器沙箱</strong>；默认关闭 Shell，须由你本机手动启用。
                            </li>
                            <li>关闭浏览器不影响已在跑的本地任务；断网后已获准命令会在本机超时上限内跑完并持久化回执，重连只同步结果，不会自动重跑。</li>
                            <li>
                                若刷新令牌被异常复用，服务端会立即撤销设备并要求重新绑定。排查网络或工具可运行 <code>yingce-bridge doctor</code>。
                            </li>
                        </ul>
                    </section>
                </div>
            </div>

            <AppModal open={showSetupModal} onCancel={() => setShowSetupModal(false)} footer={null} width={920} title="添加新设备与完整使用指南">
                <BridgeUsageGuide
                    origin={origin}
                    release={releaseQuery.data}
                    defaultMode="desktop"
                    embedded
                    stepIdPrefix=""
                    onOpenPreview={() => setSkillPreviewOpen(true)}
                    onOpenPair={() => {
                        setShowSetupModal(false);
                        setPairModalOpen(true);
                    }}
                />
            </AppModal>

            <AppModal open={pairModalOpen} onCancel={closePairModal} footer={null} closable={false} flush width={500} title={null}>
                {pairModalOpen ? (
                    <BridgePairPanel
                        initialCode={pairInitialCode}
                        onApproved={refreshAll}
                        onClose={closePairModal}
                        onOpenGuide={() => {
                            closePairModal();
                            setShowSetupModal(true);
                        }}
                        onDone={() => {
                            closePairModal();
                            scrollToSection("bridge-devices");
                        }}
                    />
                ) : null}
            </AppModal>

            <AppModal
                open={skillPreviewOpen}
                onCancel={() => setSkillPreviewOpen(false)}
                width={740}
                title="在线预览 SKILL.md"
                footer={
                    <div className="flex justify-end gap-2">
                        <Button icon={<Copy className="size-3.5" />} onClick={handleCopySkill}>
                            复制全文
                        </Button>
                        <Button type="primary" icon={<Download className="size-3.5" />} onClick={handleDownloadSkill}>
                            下载 Skill 包 (.zip)
                        </Button>
                    </div>
                }
            >
                <pre className="bridge-log-pre" style={{ maxHeight: 460 }}>
                    {skillMarkdown}
                </pre>
            </AppModal>

            <AppModal open={Boolean(renameDevice)} onCancel={() => setRenameDevice(null)} onOk={() => void handleRename()} title="重命名设备" okText="保存">
                <Input value={renameValue} onChange={(e) => setRenameValue(e.target.value)} onPressEnter={() => void handleRename()} maxLength={120} />
            </AppModal>

            <AppModal open={Boolean(profileDevice)} onCancel={() => setProfileDevice(null)} onOk={() => void handleSaveProfile()} title={profileDevice ? `编辑角色与并发 · ${profileDevice.name}` : "编辑设备"} okText="保存">
                <div className="space-y-4">
                    <div className="space-y-1.5">
                        <div className="text-xs font-medium text-foreground">设备角色（便于小影按角色路由任务）</div>
                        <div className="flex flex-wrap gap-2">
                            {ROLE_OPTIONS.map((opt) => {
                                const checked = profileRoles.includes(opt.value);
                                return (
                                    <button
                                        key={opt.value}
                                        type="button"
                                        aria-pressed={checked}
                                        className={`bridge-seg-btn is-sm ${checked ? "is-active" : ""}`}
                                        style={{ borderColor: checked ? "var(--user-ink)" : "var(--user-border)" }}
                                        onClick={() => setProfileRoles((prev) => (prev.includes(opt.value) ? prev.filter((r) => r !== opt.value) : [...prev, opt.value]))}
                                    >
                                        {opt.label}
                                    </button>
                                );
                            })}
                        </div>
                    </div>
                    <label className="block space-y-1">
                        <span className="text-xs font-medium text-foreground">自定义标签（逗号分隔，如 4090, 剪映, 剧本库）</span>
                        <Input value={profileTags} onChange={(e) => setProfileTags(e.target.value)} placeholder="4090, local-rag" />
                    </label>
                    <label className="block space-y-1">
                        <span className="text-xs font-medium text-foreground">最大并发任务数（算力机建议 1，防止爆显存）</span>
                        <div className="bridge-segmented">
                            {[1, 2, 4, 8].map((n) => (
                                <button key={n} type="button" className={`bridge-seg-btn is-sm ${profileConcurrency === n ? "is-active" : ""}`} onClick={() => setProfileConcurrency(n)}>
                                    {n} 并发
                                </button>
                            ))}
                        </div>
                    </label>
                    <label className="block space-y-1">
                        <span className="text-xs font-medium text-foreground">备注说明</span>
                        <Input value={profileDesc} onChange={(e) => setProfileDesc(e.target.value)} placeholder="例如：主力剪辑机，装有剪映专业版" maxLength={240} />
                    </label>
                </div>
            </AppModal>

            <AppModal open={grantModalOpen} onCancel={() => setGrantModalOpen(false)} onOk={() => void handleCreateGrant()} title="新建跨设备会话批授权" okText="创建授权">
                <div className="space-y-4">
                    <label className="block space-y-1">
                        <span className="text-xs font-medium text-foreground">授权名称</span>
                        <Input value={grantLabel} onChange={(e) => setGrantLabel(e.target.value)} maxLength={120} />
                    </label>
                    <div className="space-y-1.5">
                        <div className="text-xs font-medium text-foreground">允许调度的设备角色</div>
                        <div className="flex flex-wrap gap-2">
                            {ROLE_OPTIONS.map((opt) => {
                                const checked = grantRoles.includes(opt.value);
                                return (
                                    <button
                                        key={opt.value}
                                        type="button"
                                        aria-pressed={checked}
                                        className={`bridge-seg-btn is-sm ${checked ? "is-active" : ""}`}
                                        style={{ borderColor: checked ? "var(--user-ink)" : "var(--user-border)" }}
                                        onClick={() => setGrantRoles((prev) => (prev.includes(opt.value) ? prev.filter((r) => r !== opt.value) : [...prev, opt.value]))}
                                    >
                                        {opt.label}
                                    </button>
                                );
                            })}
                        </div>
                    </div>
                    <div className="space-y-1.5">
                        <div className="text-xs font-medium text-foreground">允许执行的命令类型</div>
                        <div className="flex flex-wrap gap-2">
                            {GRANT_COMMANDS.map((opt) => {
                                const checked = grantCommands.includes(opt.value);
                                return (
                                    <button
                                        key={opt.value}
                                        type="button"
                                        aria-pressed={checked}
                                        className={`bridge-seg-btn is-sm ${checked ? "is-active" : ""}`}
                                        style={{ borderColor: checked ? "var(--user-ink)" : "var(--user-border)" }}
                                        onClick={() => setGrantCommands((prev) => (prev.includes(opt.value) ? prev.filter((c) => c !== opt.value) : [...prev, opt.value]))}
                                    >
                                        {opt.label}
                                    </button>
                                );
                            })}
                        </div>
                    </div>
                    <div className="grid grid-cols-2 gap-3">
                        <label className="block space-y-1">
                            <span className="text-xs font-medium text-foreground">最大任务次数</span>
                            <div className="bridge-segmented">
                                {[10, 20, 50].map((n) => (
                                    <button key={n} type="button" className={`bridge-seg-btn is-sm ${grantMaxJobs === n ? "is-active" : ""}`} onClick={() => setGrantMaxJobs(n)}>
                                        {n} 次
                                    </button>
                                ))}
                            </div>
                        </label>
                        <label className="block space-y-1">
                            <span className="text-xs font-medium text-foreground">有效期</span>
                            <div className="bridge-segmented">
                                {[
                                    [60, "1 小时"],
                                    [120, "2 小时"],
                                    [480, "8 小时"],
                                ].map(([m, label]) => (
                                    <button key={m} type="button" className={`bridge-seg-btn is-sm ${grantTTLMin === m ? "is-active" : ""}`} onClick={() => setGrantTTLMin(Number(m))}>
                                        {label}
                                    </button>
                                ))}
                            </div>
                        </label>
                    </div>
                </div>
            </AppModal>

            <AppModal open={Boolean(revokeTarget)} onCancel={() => setRevokeTarget(null)} onOk={() => void handleRevoke()} title="确认撤销设备" okText="撤销设备" okButtonProps={{ danger: true }}>
                <p className="m-0 text-sm text-muted-foreground">撤销「{revokeTarget?.name}」后，服务端会立即断开连接并拒绝所有新派发；已在电脑端启动的本地进程需在电脑上自行停止。</p>
            </AppModal>

            <AppModal open={Boolean(reconcileTarget)} onCancel={() => setReconcileTarget(null)} onOk={() => void handleReconcile()} title="人工核对任务结果" okText="提交核对结论">
                <div className="space-y-3">
                    <p className="m-0 text-xs text-muted-foreground">人工核对不会删除原执行记录，也不会自动重跑。请根据电脑端实际情况选择结论：</p>
                    <Select
                        className="w-full"
                        value={reconcileOutcome}
                        onChange={(v) => setReconcileOutcome(v)}
                        options={[
                            { value: "succeeded", label: "确认已在本地成功完成" },
                            { value: "failed", label: "确认执行失败" },
                            { value: "cancelled", label: "确认已停止/未发生后续执行" },
                        ]}
                    />
                    <Input.TextArea value={reconcileNote} onChange={(e) => setReconcileNote(e.target.value)} rows={3} placeholder="填写核对依据（例如：已在本地输出目录确认文件生成）" maxLength={500} />
                </div>
            </AppModal>

            <BridgeDeviceDetailModal device={inspectDevice} onClose={() => setInspectDevice(null)} />

            <BridgeJobDetailModal job={inspectJob} onClose={() => setInspectJob(null)} />
        </main>
    );
}
