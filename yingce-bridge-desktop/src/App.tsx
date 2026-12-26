import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { invoke } from "@tauri-apps/api/core";
import { open as openDialog } from "@tauri-apps/plugin-dialog";
import { disable as disableAutostart, enable as enableAutostart, isEnabled as isAutostartEnabled } from "@tauri-apps/plugin-autostart";
import {
    Activity,
    AlertTriangle,
    ArrowRight,
    Bot,
    CheckCircle2,
    Clapperboard,
    Clock,
    Code2,
    Coins,
    Copy,
    Cpu,
    Database,
    Download,
    ExternalLink,
    Film,
    FolderOpen,
    FolderPlus,
    HardDrive,
    KeyRound,
    Layers,
    LayoutDashboard,
    ListChecks,
    Loader2,
    Monitor,
    Pause,
    Play,
    Plug,
    RefreshCw,
    Search,
    Shield,
    ShieldCheck,
    ShieldOff,
    Sparkles,
    Square,
    Stethoscope,
    Terminal,
    Trash2,
    Unlink,
    User,
    Wrench,
} from "lucide-react";

import { BrandMark, EmptyBox, ModeCard, Switch, TimeoutStepper } from "./components";
import {
    commandMeta,
    extractHost,
    formatClockTime,
    formatDuration,
    formatFriendlyTime,
    formatShortFingerprint,
    formatShortId,
    formatToolName,
    formatToolVersion,
    keystoreDisplayLabel,
    logLevelLabel,
    logSourceLabel,
    osDisplayLabel,
    phaseMeta,
    reasonLabel,
    transportLabel,
    type CommandKind,
} from "./labels";

type Tab = "overview" | "tasks" | "trust" | "adapters" | "mcp";
type TaskFilter = "all" | "running" | "pending" | "succeeded" | "failed";
type TaskSubView = "jobs" | "logs";
type LogFilter = "all" | "info" | "warn" | "error";

type AdapterConfig = {
    jianying: { enabled: boolean; draftsDir?: string };
    rag: { enabled: boolean; provider: "local_folder" | "dify" | "ragflow" | "http_json"; baseUrl?: string; apiKey?: string; datasetId?: string; localDirs?: string[] };
    comfyui: { enabled: boolean; baseUrl?: string };
};

type AdapterDetect = {
    jianyingDraftsDir?: string;
    jianyingDraftsCount?: number;
    comfyuiOnline?: boolean;
    ollamaOnline?: boolean;
    vllmOnline?: boolean;
    sglangOnline?: boolean;
    qdrantOnline?: boolean;
    ragflowOnline?: boolean;
    eagleOnline?: boolean;
};

type BindingInfo = {
    serverOrigin: string;
    deviceId: string;
    deviceName?: string;
    userId?: string;
    username?: string;
    userDisplayName?: string;
    userEmail?: string;
    keyThumbprint: string;
    pairedAt: string;
};

type StatusPayload = {
    connection?: {
        state: string;
        serverOrigin?: string;
        deviceId?: string;
        lastError?: string;
        connectedAt?: string;
        lastHeartbeatAt?: string;
        lastSyncAt?: string;
        reconnectCount?: number;
    };
    binding?: BindingInfo | null;
    elevations?: ElevationItem[];
    stats?: {
        running: number;
        pending: number;
        elevations: number;
        completed: number;
        failed: number;
    };
};

type ElevationItem = {
    attemptId: string;
    jobId: string;
    command: string;
    reason: string;
    detail: string;
    summary: string;
    argumentsJson: string;
    expiresAt: string;
};

type WorkspaceGrant = {
    alias: string;
    canonicalPath: string;
    allowRead: boolean;
    allowWrite: boolean;
    allowShellCwd: boolean;
};

type TrustProfile = {
    grantRevision: number;
    expiresAt?: string | null;
    workspaceRoots?: WorkspaceGrant[];
    shell: {
        mode: "off" | "workspace_confirm" | "trusted_presets";
        allowedShells?: string[];
        maxTimeoutSec: number;
        maxOutputBytes: number;
        allowedEnvKeys?: string[];
        deniedEnvPatterns?: string[];
    };
    mcpServers?: Array<{ serverId: string; alias: string; revision: number; allowedTools?: string[] }>;
};

type McpServer = {
    serverId: string;
    alias: string;
    transport: "stdio" | "streamable_http" | "sse";
    command?: string;
    args?: string[];
    url?: string;
    revision: number;
    enabled: boolean;
};

type AttemptRow = {
    AttemptID: string;
    JobID: string;
    Command: string;
    ExecutionPhase: string;
    GrantRevision?: number;
    TimeoutSec?: number;
    ArgumentsJSON?: string;
    CancelRequested: boolean;
    Acked?: boolean;
    ElevationReason?: string;
    ElevationDetail?: string;
    UpdatedAt: string;
    StartedAt?: string;
    FinishedAt?: string;
    ProgressPct?: number;
    ProgressMessage?: string;
    OutputTail?: string;
    Truncated?: boolean;
    ExitCode?: number | null;
    ErrorReason?: string;
    ErrorMessage?: string;
    ResultJSON?: string;
};

type LogEntry = {
    id: number;
    timestamp: string;
    level: "info" | "warn" | "error";
    source: string;
    jobId?: string;
    attemptId?: string;
    command?: string;
    message: string;
};

type DoctorReport = {
    os?: string;
    arch?: string;
    numCpu?: number;
    memoryMb?: number;
    freeDiskMb?: number;
    gpuName?: string;
    gpuVramMb?: number;
    jianyingDraftsDetected?: boolean;
    jianyingDraftsCount?: number;
    keystoreStatus?: string;
    detectedTools?: Record<string, string>;
};

type CloudOverview = {
    connected: boolean;
    serverOrigin?: string;
    error?: string;
    wallet?: {
        balanceCredits: number;
        frozenCredits: number;
        creditsEnabled: boolean;
    };
    canvases?: Array<{
        id: string;
        title: string;
        nodeCount?: number;
        revision?: number;
        updatedAt?: string;
    }>;
    canvasTotal?: number;
    dramas?: Array<{
        id: string;
        name?: string;
        title?: string;
        status?: string;
        episodeCount?: number;
        updatedAt?: string;
    }>;
    dramaTotal?: number;
    context?: {
        defaultCanvasId?: string;
        defaultDramaId?: string;
    };
    fetchedAt?: string;
};

type AgentStatusItem = {
    id: string;
    name: string;
    detected: boolean;
    skillDir: string;
    skillInstalled: boolean;
    skillVersion?: string;
    mcpSupported: boolean;
    mcpConfigured: boolean;
    mcpConfigPath?: string;
};

type AgentSetupStatus = {
    cli?: {
        executablePath?: string;
        bridgeInPath?: string;
        aliasYcInPath?: string;
        installedDir?: string;
        needsShellPathHint?: boolean;
        pathHintCommand?: string;
    };
    agents?: AgentStatusItem[];
    bundleVersion?: string;
};

type ExpiryPreset = "24h" | "7d" | "30d" | "never";

const RUNNING_PHASES = new Set(["starting", "submitted", "running", "start_authorized"]);
const PENDING_PHASES = new Set(["queued", "offered", "prepared", "awaiting_local_elevation"]);
const FAILED_PHASES = new Set(["failed", "rejected", "cancelled"]);

function renderCommandIcon(kind: CommandKind, size = 15) {
    switch (kind) {
        case "monitor":
            return <Monitor size={size} />;
        case "terminal":
        case "preset":
            return <Terminal size={size} />;
        case "jianying":
            return <Clapperboard size={size} />;
        case "rag":
            return <Database size={size} />;
        case "comfyui":
            return <Sparkles size={size} />;
        case "media":
            return <Film size={size} />;
        default:
            return <Wrench size={size} />;
    }
}

function connMeta(state: string): { label: string; tone: "ok" | "warn" | "danger" | "" } {
    if (state === "connected") return { label: "已连接在线影策", tone: "ok" };
    if (state === "connecting") return { label: "正在连接…", tone: "warn" };
    if (state === "revoked") return { label: "设备已被撤销", tone: "danger" };
    if (state === "unpaired") return { label: "尚未绑定账号", tone: "" };
    return { label: "连接已断开", tone: "warn" };
}

function inferExpiryPreset(expiresAt?: string | null): ExpiryPreset {
    if (!expiresAt) return "never";
    const diffHours = (Date.parse(expiresAt) - Date.now()) / 3_600_000;
    if (diffHours <= 36) return "24h";
    if (diffHours <= 24 * 10) return "7d";
    return "30d";
}

function buildExpiresAt(preset: ExpiryPreset): string | null {
    if (preset === "never") return null;
    const ms = preset === "24h" ? 86_400_000 : preset === "7d" ? 7 * 86_400_000 : 30 * 86_400_000;
    return new Date(Date.now() + ms).toISOString();
}

function tryParseObject(raw?: string): Record<string, unknown> | null {
    if (!raw || raw.trim() === "" || raw.trim() === "{}") return null;
    try {
        const parsed = JSON.parse(raw) as unknown;
        if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
            return parsed as Record<string, unknown>;
        }
    } catch {
        return null;
    }
    return null;
}

function accountDisplay(binding?: BindingInfo | null): { title: string; subtitle: string; initial: string; synced: boolean } {
    if (!binding) {
        return { title: "未登录绑定", subtitle: "点击绑定连接你的在线影策账号", initial: "", synced: false };
    }
    const name = binding.userDisplayName?.trim() || binding.username?.trim();
    const host = extractHost(binding.serverOrigin);
    if (name) {
        const handle = binding.username && binding.username !== name ? `@${binding.username}` : binding.userEmail || host;
        return { title: name, subtitle: handle, initial: name.slice(0, 1).toUpperCase(), synced: true };
    }
    return {
        title: "尚未同步账号名",
        subtitle: host || "已绑定设备",
        initial: "",
        synced: false,
    };
}

export default function App() {
    const [tab, setTab] = useState<Tab>("overview");
    const [taskSubView, setTaskSubView] = useState<TaskSubView>("jobs");
    const [taskFilter, setTaskFilter] = useState<TaskFilter>("all");
    const [taskSearch, setTaskSearch] = useState("");
    const [selectedAttemptId, setSelectedAttemptId] = useState<string>("");
    const [logFilter, setLogFilter] = useState<LogFilter>("all");
    const [logFollow, setLogFollow] = useState(true);
    const logEndRef = useRef<HTMLDivElement | null>(null);

    const [status, setStatus] = useState<StatusPayload>({});
    const [showPairForm, setShowPairForm] = useState(false);
    const [serverOrigin, setServerOrigin] = useState("https://");
    const [pairHint, setPairHint] = useState<{ code: string; url: string } | null>(null);
    const [grant, setGrant] = useState<TrustProfile | null>(null);
    const [savedGrantJson, setSavedGrantJson] = useState("");
    const grantRef = useRef<TrustProfile | null>(null);
    const [mcpConfig, setMcpConfig] = useState<{ servers: McpServer[] }>({ servers: [] });
    const [mcpRawMode, setMcpRawMode] = useState(false);
    const [mcpText, setMcpText] = useState('{\n  "servers": []\n}');
    const [attempts, setAttempts] = useState<AttemptRow[]>([]);
    const [logs, setLogs] = useState<LogEntry[]>([]);
    const [doctor, setDoctor] = useState<DoctorReport | null>(null);
    const [doctorLoading, setDoctorLoading] = useState(false);
    const [cloudOverview, setCloudOverview] = useState<CloudOverview | null>(null);
    const [cloudLoading, setCloudLoading] = useState(false);
    const [agentSetup, setAgentSetup] = useState<AgentSetupStatus | null>(null);
    const [agentBusy, setAgentBusy] = useState<string | null>(null);
    const [cloudTestResult, setCloudTestResult] = useState<{ ok: boolean; latencyMs?: number; error?: string } | null>(null);
    const [adapters, setAdapters] = useState<AdapterConfig>({
        jianying: { enabled: false },
        rag: { enabled: false, provider: "local_folder", localDirs: [] },
        comfyui: { enabled: false, baseUrl: "http://127.0.0.1:8188" },
    });
    const [adapterDetect, setAdapterDetect] = useState<AdapterDetect | null>(null);
    const [autostart, setAutostart] = useState(false);
    const [toast, setToast] = useState<string | null>(null);
    const toastTimer = useRef<number | null>(null);
    const prevConnRef = useRef<string>("");
    const autoDoctorDoneRef = useRef(false);

    // Workspace add form
    const [newAlias, setNewAlias] = useState("work");
    const [newPath, setNewPath] = useState("");
    const [newAllowShell, setNewAllowShell] = useState(true);

    // MCP add form
    const [srvAlias, setSrvAlias] = useState("");
    const [srvTransport, setSrvTransport] = useState<McpServer["transport"]>("stdio");
    const [srvTarget, setSrvTarget] = useState("");
    const [srvArgs, setSrvArgs] = useState("");

    useEffect(() => {
        grantRef.current = grant;
    }, [grant]);

    const showToast = useCallback((msg: string) => {
        setToast(msg);
        if (toastTimer.current) window.clearTimeout(toastTimer.current);
        toastTimer.current = window.setTimeout(() => setToast(null), 2600);
    }, []);

    useEffect(() => {
        return () => {
            if (toastTimer.current) window.clearTimeout(toastTimer.current);
        };
    }, []);

    const copyText = useCallback(
        (text: string, okMsg: string) => {
            void navigator.clipboard
                ?.writeText(text)
                .then(() => showToast(okMsg))
                .catch(() => showToast("复制失败，请手动选中复制"));
        },
        [showToast],
    );

    const runDoctorSilently = useCallback(async (withToast = false) => {
        setDoctorLoading(true);
        try {
            const res = await invoke<DoctorReport>("bridge_doctor");
            if (res) setDoctor(res);
            const det = await invoke<AdapterDetect>("bridge_detect_adapters");
            if (det) setAdapterDetect(det);
            if (withToast) showToast("已完成本机环境自检");
        } catch (err) {
            if (withToast) showToast(`自检失败：${String(err)}`);
        } finally {
            setDoctorLoading(false);
        }
    }, [showToast]);

    const loadCloudOverview = useCallback(
        async (force = false, withToast = false) => {
            setCloudLoading(true);
            try {
                const res = await invoke<CloudOverview>("bridge_cloud_overview", { force });
                if (res) setCloudOverview(res);
                if (withToast) showToast(res?.connected ? "已刷新云端余额与项目" : "当前未连接云端工作台");
            } catch (err) {
                if (withToast) showToast(`刷新云端数据失败：${String(err)}`);
            } finally {
                setCloudLoading(false);
            }
        },
        [showToast],
    );

    const loadAgentSetup = useCallback(async () => {
        try {
            const res = await invoke<AgentSetupStatus>("bridge_agent_setup_status");
            if (res) setAgentSetup(res);
        } catch {
            // Older sidecar may not expose /agent-setup/status yet.
        }
    }, []);

    const handleInstallCLI = async () => {
        setAgentBusy("cli");
        try {
            const res = await invoke<{ ok?: boolean; error?: string; cli?: AgentSetupStatus["cli"] }>("bridge_install_cli");
            if (res?.error) throw new Error(res.error);
            await loadAgentSetup();
            showToast(res?.cli?.needsShellPathHint ? "已安装 CLI 与 yc，请按提示将目录加入 PATH" : "已安装 yingce-bridge 与短别名 yc 到 PATH");
        } catch (err) {
            showToast(`安装 CLI 失败：${String(err)}`);
        } finally {
            setAgentBusy(null);
        }
    };

    const handleInstallSkill = async (target: string, label: string) => {
        setAgentBusy(`skill:${target}`);
        try {
            const res = await invoke<{ ok?: boolean; error?: string }>("bridge_install_skill", { target });
            if (res?.error) throw new Error(res.error);
            await loadAgentSetup();
            showToast(`已为 ${label} 安装/更新完整 Skill Pack`);
        } catch (err) {
            showToast(`安装 Skill 失败：${String(err)}`);
        } finally {
            setAgentBusy(null);
        }
    };

    const handleInstallAgentMCP = async (target: string, label: string) => {
        setAgentBusy(`mcp:${target}`);
        try {
            const res = await invoke<{ ok?: boolean; error?: string; configPath?: string }>("bridge_install_mcp", { target });
            if (res?.error) throw new Error(res.error);
            await loadAgentSetup();
            showToast(`已为 ${label} 写入 yingce stdio MCP 配置`);
        } catch (err) {
            showToast(`配置 MCP 失败：${String(err)}`);
        } finally {
            setAgentBusy(null);
        }
    };

    const handleTestCloudAPI = async () => {
        setAgentBusy("test-cloud");
        try {
            const res = await invoke<{ ok: boolean; latencyMs?: number; error?: string }>("bridge_test_cloud");
            setCloudTestResult(res);
            showToast(res.ok ? `云端 Device API 连通正常（${res.latencyMs ?? 0}ms）` : `连通测试失败：${res.error || "未知错误"}`);
            if (res.ok) void loadCloudOverview(true, false);
        } catch (err) {
            setCloudTestResult({ ok: false, error: String(err) });
            showToast(`连通测试失败：${String(err)}`);
        } finally {
            setAgentBusy(null);
        }
    };

    const handleOpenCloudURL = async (url: string) => {
        try {
            await invoke("bridge_open_url", { url });
        } catch (err) {
            showToast(`打开浏览器失败：${String(err)}`);
        }
    };

    const refresh = useCallback(async () => {
        try {
            const st = await invoke<StatusPayload>("bridge_status");
            setStatus(st);
            const nextState = st.connection?.state || "unpaired";
            if (st.binding?.serverOrigin) {
                setServerOrigin((cur) => (cur === "https://" ? st.binding!.serverOrigin : cur));
            }
            // Clear stale pairing code once connected!
            if (nextState === "connected" && prevConnRef.current !== "connected") {
                setPairHint(null);
                setShowPairForm(false);
            }
            prevConnRef.current = nextState;

            const att = await invoke<{ attempts?: AttemptRow[] }>("bridge_attempts");
            const rows = att?.attempts ?? [];
            setAttempts(rows);
            setSelectedAttemptId((cur) => (cur && rows.some((r) => r.AttemptID === cur) ? cur : rows[0]?.AttemptID || ""));

            try {
                const logRes = await invoke<{ logs?: LogEntry[] }>("bridge_logs");
                if (Array.isArray(logRes?.logs)) setLogs(logRes.logs);
            } catch {
                // Older sidecar binary may not expose /logs yet.
            }
        } catch {
            // Core may still be warming up on first tick.
        }
    }, []);

    const loadGrantAndMcp = useCallback(async () => {
        try {
            const g = await invoke<TrustProfile>("bridge_get_grant");
            setGrant(g);
            setSavedGrantJson(JSON.stringify(g));
            const m = await invoke<{ servers?: McpServer[] }>("bridge_get_mcp");
            const normalized = { servers: m?.servers ?? [] };
            setMcpConfig(normalized);
            setMcpText(JSON.stringify(normalized, null, 2));
            const ad = await invoke<AdapterConfig>("bridge_get_adapters");
            if (ad?.jianying && ad?.rag && ad?.comfyui) setAdapters(ad);
            const det = await invoke<AdapterDetect>("bridge_detect_adapters");
            if (det) setAdapterDetect(det);
            if (!autoDoctorDoneRef.current) {
                autoDoctorDoneRef.current = true;
                void runDoctorSilently(false);
                void loadCloudOverview(false, false);
                void loadAgentSetup();
            }
        } catch {
            // Ignore during initial startup.
        }
    }, [runDoctorSilently, loadCloudOverview, loadAgentSetup]);

    useEffect(() => {
        void refresh();
        void loadGrantAndMcp();
        void isAutostartEnabled()
            .then(setAutostart)
            .catch(() => undefined);
        const timer = window.setInterval(() => {
            void refresh();
            if (!grantRef.current) void loadGrantAndMcp();
        }, 2000);
        return () => window.clearInterval(timer);
    }, [refresh, loadGrantAndMcp]);

    useEffect(() => {
        if (tab === "tasks" && taskSubView === "logs" && logFollow) {
            logEndRef.current?.scrollIntoView({ behavior: "smooth" });
        }
    }, [logs.length, tab, taskSubView, logFollow]);

    const elevations = status.elevations ?? [];
    const connState = status.connection?.state || "unpaired";
    const meta = connMeta(connState);
    const acct = useMemo(() => accountDisplay(status.binding), [status.binding]);
    const expiryPreset = useMemo(() => inferExpiryPreset(grant?.expiresAt), [grant?.expiresAt]);
    const isGrantDirty = useMemo(() => Boolean(grant) && JSON.stringify(grant) !== savedGrantJson, [grant, savedGrantJson]);

    const counts = useMemo(() => {
        let running = 0;
        let pending = elevations.length;
        let succeeded = 0;
        let failed = 0;
        for (const a of attempts) {
            if (RUNNING_PHASES.has(a.ExecutionPhase)) running++;
            else if (a.ExecutionPhase !== "awaiting_local_elevation" && PENDING_PHASES.has(a.ExecutionPhase)) pending++;
            else if (a.ExecutionPhase === "succeeded") succeeded++;
            else if (FAILED_PHASES.has(a.ExecutionPhase)) failed++;
        }
        return { running, pending, succeeded, failed, total: attempts.length };
    }, [attempts, elevations.length]);

    const enabledAdapterCount = useMemo(
        () => Number(adapters.jianying.enabled) + Number(adapters.rag.enabled) + Number(adapters.comfyui.enabled),
        [adapters],
    );
    const enabledMcpCount = useMemo(() => mcpConfig.servers.filter((s) => s.enabled).length, [mcpConfig.servers]);

    const filteredAttempts = useMemo(() => {
        const q = taskSearch.trim().toLowerCase();
        return attempts.filter((a) => {
            if (taskFilter === "running" && !RUNNING_PHASES.has(a.ExecutionPhase)) return false;
            if (taskFilter === "pending" && !PENDING_PHASES.has(a.ExecutionPhase)) return false;
            if (taskFilter === "succeeded" && a.ExecutionPhase !== "succeeded") return false;
            if (taskFilter === "failed" && !FAILED_PHASES.has(a.ExecutionPhase)) return false;
            if (!q) return true;
            const cmd = commandMeta(a.Command);
            return (
                cmd.title.toLowerCase().includes(q) ||
                a.Command.toLowerCase().includes(q) ||
                a.JobID.toLowerCase().includes(q) ||
                (a.ErrorMessage || "").toLowerCase().includes(q) ||
                (a.OutputTail || "").toLowerCase().includes(q)
            );
        });
    }, [attempts, taskFilter, taskSearch]);

    const groupedAttempts = useMemo(() => {
        const groups: Array<{ key: string; label: string; tone: string; items: AttemptRow[] }> = [
            { key: "elev", label: "等待你确认", tone: "warn", items: [] },
            { key: "run", label: "正在执行", tone: "info", items: [] },
            { key: "queue", label: "准备与排队中", tone: "", items: [] },
            { key: "hist", label: "已完成与历史", tone: "", items: [] },
        ];
        for (const a of filteredAttempts) {
            if (a.ExecutionPhase === "awaiting_local_elevation") groups[0].items.push(a);
            else if (RUNNING_PHASES.has(a.ExecutionPhase)) groups[1].items.push(a);
            else if (PENDING_PHASES.has(a.ExecutionPhase)) groups[2].items.push(a);
            else groups[3].items.push(a);
        }
        return groups.filter((g) => g.items.length > 0);
    }, [filteredAttempts]);

    const selectedAttempt = useMemo(
        () => filteredAttempts.find((a) => a.AttemptID === selectedAttemptId) || filteredAttempts[0] || null,
        [filteredAttempts, selectedAttemptId],
    );

    const filteredLogs = useMemo(() => {
        const q = taskSearch.trim().toLowerCase();
        return logs.filter((entry) => {
            if (logFilter !== "all" && entry.level !== logFilter) return false;
            if (!q) return true;
            return (
                entry.message.toLowerCase().includes(q) ||
                (entry.jobId || "").toLowerCase().includes(q) ||
                (entry.command || "").toLowerCase().includes(q)
            );
        });
    }, [logs, logFilter, taskSearch]);

    const saveGrant = async (next: TrustProfile, msg?: string) => {
        try {
            const saved = await invoke<TrustProfile>("bridge_save_grant", { grant: next });
            setGrant(saved);
            setSavedGrantJson(JSON.stringify(saved));
            showToast(msg || `已保存策略（信任版本 v${saved.grantRevision}）`);
        } catch (err) {
            showToast(`保存失败：${String(err)}`);
        }
    };

    const handlePair = async () => {
        try {
            const res = await invoke<{ userCode?: string; verificationUri?: string }>("bridge_pair_start", { serverOrigin: serverOrigin.trim() });
            setPairHint({ code: res.userCode || "", url: res.verificationUri || "" });
            showToast("已打开浏览器，请在弹窗中确认绑定");
        } catch (err) {
            showToast(`配对失败：${String(err)}`);
        }
    };

    const handleUnpair = async () => {
        await invoke("bridge_unpair");
        setPairHint(null);
        setShowPairForm(true);
        showToast("已解除账号绑定");
        await refresh();
    };

    const handlePickFolder = async () => {
        const picked = await openDialog({ directory: true, multiple: false, title: "选择允许影策 Bridge 访问的工作目录" });
        if (typeof picked === "string") setNewPath(picked);
    };

    const handleAddRoot = async () => {
        if (!grant) return;
        const alias = newAlias.trim();
        const canonicalPath = newPath.trim();
        if (!alias || !canonicalPath) {
            showToast("请先填写别名并选择本地目录");
            return;
        }
        if ((grant.workspaceRoots ?? []).some((r) => r.alias === alias)) {
            showToast(`目录别名「${alias}」已存在，请换一个别名`);
            return;
        }
        const roots = [...(grant.workspaceRoots ?? []), { alias, canonicalPath, allowRead: true, allowWrite: false, allowShellCwd: newAllowShell }];
        await saveGrant({ ...grant, workspaceRoots: roots }, `已添加目录别名「${alias}」`);
        setNewPath("");
    };

    const handleSaveMcpObject = async (next: { servers: McpServer[] }, toastText: string) => {
        try {
            await invoke("bridge_save_mcp", { config: next });
            setMcpConfig(next);
            setMcpText(JSON.stringify(next, null, 2));
            showToast(toastText);
        } catch (err) {
            showToast(`保存工具配置失败：${String(err)}`);
        }
    };

    const handleAddMcpServer = async () => {
        const alias = srvAlias.trim();
        const target = srvTarget.trim();
        if (!alias || !target) {
            showToast("请填写服务别名与启动命令/地址");
            return;
        }
        if (mcpConfig.servers.some((s) => s.alias === alias)) {
            showToast(`别名「${alias}」已存在，请换一个名称`);
            return;
        }
        const srv: McpServer = {
            serverId: `srv_${alias}`,
            alias,
            transport: srvTransport,
            command: srvTransport === "stdio" ? target : undefined,
            args: srvTransport === "stdio" && srvArgs.trim() ? srvArgs.trim().split(/\s+/) : undefined,
            url: srvTransport !== "stdio" ? target : undefined,
            revision: 1,
            enabled: true,
        };
        await handleSaveMcpObject({ servers: [...mcpConfig.servers, srv] }, `已添加本地工具「${alias}」`);
        setSrvAlias("");
        setSrvTarget("");
        setSrvArgs("");
    };

    const handleSaveMcpRaw = async () => {
        try {
            const parsed = JSON.parse(mcpText) as { servers: McpServer[] };
            await handleSaveMcpObject(parsed, "本地工具配置已保存并同步");
        } catch (err) {
            showToast(`JSON 格式无效：${String(err)}`);
        }
    };

    const handleResolveElevation = async (attemptId: string, decision: "allow_once" | "allow_and_trust" | "deny") => {
        await invoke("bridge_resolve_elevation", { attemptId, decision });
        showToast(decision === "deny" ? "已拒绝该请求" : decision === "allow_and_trust" ? "已放行并加入信任范围" : "已仅本次放行");
        await refresh();
        await loadGrantAndMcp();
    };

    const handleToggleAutostart = async (next: boolean) => {
        try {
            if (next) await enableAutostart();
            else await disableAutostart();
            setAutostart(next);
            showToast(next ? "已开启开机自启" : "已关闭开机自启");
        } catch (err) {
            showToast(`设置失败：${String(err)}`);
        }
    };

    const handleSaveAdapters = async (next: AdapterConfig, msg: string) => {
        try {
            await invoke("bridge_save_adapters", { config: next });
            setAdapters(next);
            showToast(msg);
        } catch (err) {
            showToast(`保存垂类能力失败：${String(err)}`);
        }
    };

    const handlePickJianyingDir = async () => {
        const picked = await openDialog({ directory: true, multiple: false, title: "选择剪映草稿箱目录" });
        if (typeof picked === "string") {
            await handleSaveAdapters({ ...adapters, jianying: { ...adapters.jianying, draftsDir: picked } }, "已更新剪映草稿目录");
        }
    };

    const handlePickRagDir = async () => {
        const picked = await openDialog({ directory: true, multiple: false, title: "选择本地剧本 / 设定知识库目录" });
        if (typeof picked === "string") {
            const prev = adapters.rag.localDirs ?? [];
            const dirs = prev.includes(picked) ? prev : [...prev, picked];
            await handleSaveAdapters({ ...adapters, rag: { ...adapters.rag, localDirs: dirs } }, "已添加知识库目录");
        }
    };

    const jumpToTasks = (filter: TaskFilter, sub: TaskSubView = "jobs") => {
        setTaskFilter(filter);
        setTaskSubView(sub);
        setTab("tasks");
    };

    const headerMap: Record<Tab, { title: string; desc: string }> = {
        overview: { title: "控制台总览", desc: "查看当前登录账号、积分余额、云端画布短剧速览与实时任务动态。" },
        tasks: { title: "任务与运行日志", desc: "追踪正在执行、等待确认与历史任务的每一步输出与回执。" },
        trust: { title: "信任范围", desc: "一次划定工作目录、命令模式与有效期；范围内网页直放，越界才回本机确认。" },
        adapters: { title: "垂类能力", desc: "一键开启剪映草稿、本地知识库与 ComfyUI 算力桥接，无需手写配置。" },
        mcp: { title: "Agent 与 CLI 接入", desc: "一键安装 yc 命令行、为本机 AI Agent 武装 Skill Pack 与 MCP，并管理本地工具服务。" },
    };

    const capabilityServices = [
        {
            key: "jianying",
            title: "剪映草稿引擎",
            icon: <Clapperboard size={15} />,
            tone: "orange",
            enabled: adapters.jianying.enabled,
            status: adapterDetect?.jianyingDraftsDir ? `已识别 ${adapterDetect.jianyingDraftsCount ?? 0} 个草稿` : "未检测到草稿箱",
            ok: Boolean(adapterDetect?.jianyingDraftsDir),
        },
        {
            key: "rag",
            title: "本地知识库 (RAG)",
            icon: <Database size={15} />,
            tone: "amber",
            enabled: adapters.rag.enabled,
            status: adapterDetect?.ragflowOnline ? "RAGFlow 在线" : adapterDetect?.qdrantOnline ? "Qdrant 在线" : `${(adapters.rag.localDirs ?? []).length} 个目录`,
            ok: Boolean(adapterDetect?.ragflowOnline || adapterDetect?.qdrantOnline || (adapters.rag.localDirs ?? []).length > 0),
        },
        {
            key: "comfyui",
            title: "ComfyUI 算力桥接",
            icon: <Sparkles size={15} />,
            tone: "violet",
            enabled: adapters.comfyui.enabled,
            status: adapterDetect?.comfyuiOnline ? "8188 端口在线" : "本机未启动",
            ok: Boolean(adapterDetect?.comfyuiOnline),
        },
        {
            key: "ollama",
            title: "本地推理 / 向量服务",
            icon: <Cpu size={15} />,
            tone: "cyan",
            enabled: Boolean(adapterDetect?.ollamaOnline || adapterDetect?.vllmOnline || adapterDetect?.sglangOnline),
            status: adapterDetect?.ollamaOnline ? "Ollama 在线" : adapterDetect?.vllmOnline ? "vLLM 在线" : adapterDetect?.sglangOnline ? "SGLang 在线" : "未检测到本地模型",
            ok: Boolean(adapterDetect?.ollamaOnline || adapterDetect?.vllmOnline || adapterDetect?.sglangOnline),
        },
    ];

    return (
        <div className="app-shell">
            <aside className="sidebar">
                <div className="sidebar-brand">
                    <BrandMark />
                    <div className="brand-copy">
                        <span className="brand-title">影策 Bridge</span>
                        <span className="brand-sub">v2.1.0</span>
                    </div>
                </div>

                <div className="sidebar-section">
                    <div className="sidebar-group-label">运行监控</div>
                    <nav className="sidebar-nav" aria-label="运行监控">
                        <button className={`nav-item ${tab === "overview" ? "active" : ""}`} onClick={() => setTab("overview")}>
                            <LayoutDashboard size={15} />
                            <span>总览</span>
                        </button>
                        <button className={`nav-item ${tab === "tasks" ? "active" : ""}`} onClick={() => setTab("tasks")}>
                            <Activity size={15} />
                            <span>任务与日志</span>
                            {elevations.length > 0 ? (
                                <span className="nav-badge warn">{elevations.length}</span>
                            ) : counts.running > 0 ? (
                                <span className="nav-badge info">{counts.running}</span>
                            ) : null}
                        </button>
                    </nav>
                </div>

                <div className="sidebar-section">
                    <div className="sidebar-group-label">本机配置</div>
                    <nav className="sidebar-nav" aria-label="本机配置">
                        <button className={`nav-item ${tab === "trust" ? "active" : ""}`} onClick={() => setTab("trust")}>
                            <ShieldCheck size={15} />
                            <span>信任范围</span>
                        </button>
                        <button className={`nav-item ${tab === "adapters" ? "active" : ""}`} onClick={() => setTab("adapters")}>
                            <Sparkles size={15} />
                            <span>垂类能力</span>
                            {enabledAdapterCount > 0 ? <span className="nav-count">{enabledAdapterCount}</span> : null}
                        </button>
                        <button className={`nav-item ${tab === "mcp" ? "active" : ""}`} onClick={() => { setTab("mcp"); void loadAgentSetup(); }}>
                            <Bot size={15} />
                            <span>Agent 与 CLI</span>
                            {enabledMcpCount > 0 ? <span className="nav-count">{enabledMcpCount}</span> : null}
                        </button>
                    </nav>
                </div>

                <div className="sidebar-spacer" />

                <div className="sidebar-account">
                    <div className="acct-mini-row">
                        <div className="acct-avatar-sm">
                            {acct.initial ? acct.initial : <User size={14} />}
                            <span className={`status-dot-pin ${meta.tone}`} />
                        </div>
                        <div className="acct-mini-text">
                            <span className="acct-mini-name" title={acct.title}>
                                {acct.title}
                            </span>
                            <span className="acct-mini-sub" title={acct.subtitle}>
                                {acct.subtitle}
                            </span>
                        </div>
                    </div>
                    <div className="sidebar-meta">
                        <span>{connState === "connected" && status.connection?.lastHeartbeatAt ? `心跳 ${formatClockTime(status.connection.lastHeartbeatAt).slice(0, 5)}` : meta.label}</span>
                        <div className="row" style={{ gap: 4, flexWrap: "nowrap" }}>
                            <span>{grant ? `v${grant.grantRevision}` : "—"}</span>
                            <button type="button" className="btn ghost icon-only" aria-label="刷新状态" onClick={() => void refresh()}>
                                <RefreshCw size={12} />
                            </button>
                        </div>
                    </div>
                </div>
            </aside>

            <div className="stage">
                <header className="stage-header">
                    <div>
                        <h1 className="stage-title">{headerMap[tab].title}</h1>
                        <p className="stage-desc">{headerMap[tab].desc}</p>
                    </div>
                    <div className="row" style={{ flexWrap: "nowrap" }}>
                        {tab === "overview" ? (
                            <>
                                {status.binding?.serverOrigin ? (
                                    <button type="button" className="btn" onClick={() => void handleOpenCloudURL(status.binding!.serverOrigin)}>
                                        <ExternalLink size={13} />
                                        <span>打开网页工作台</span>
                                    </button>
                                ) : null}
                                <button
                                    type="button"
                                    className="btn"
                                    disabled={doctorLoading || cloudLoading}
                                    onClick={() => {
                                        void runDoctorSilently(true);
                                        void loadCloudOverview(true, false);
                                    }}
                                >
                                    <RefreshCw size={13} className={doctorLoading || cloudLoading ? "spin" : ""} />
                                    <span>{doctorLoading || cloudLoading ? "刷新中…" : "刷新与自检"}</span>
                                </button>
                            </>
                        ) : null}
                        {tab === "trust" && grant ? <span className="tag solid">信任版本 v{grant.grantRevision}</span> : null}
                        {tab === "tasks" ? (
                            <button type="button" className="btn" onClick={() => void refresh()}>
                                <RefreshCw size={13} />
                                <span>刷新</span>
                            </button>
                        ) : null}
                    </div>
                </header>

                <main className={`stage-scroll ${tab === "tasks" ? "is-fixed" : ""}`}>
                    {/* 置顶越界待确认卡片 */}
                    {elevations.map((el) => {
                        const cmd = commandMeta(el.command);
                        return (
                            <section key={el.attemptId} className="elevation-card" aria-label="本机二次确认">
                                <div className="row" style={{ justifyContent: "space-between" }}>
                                    <div className="row" style={{ gap: 8 }}>
                                        <AlertTriangle size={16} color="var(--warn)" />
                                        <strong>需要你确认操作：{el.summary || cmd.title}</strong>
                                        <span className="tag warn">{reasonLabel(el.reason)}</span>
                                    </div>
                                    <span className="control-hint">截止 {formatClockTime(el.expiresAt)}</span>
                                </div>
                                <p className="card-sub" style={{ margin: 0 }}>
                                    {el.detail}（命令行与第三方本地工具以当前系统用户权限运行，请确认后再放行。）
                                </p>
                                {el.argumentsJson && el.argumentsJson !== "{}" ? <pre className="pre">{el.argumentsJson}</pre> : null}
                                <div className="row">
                                    <button className="btn primary" onClick={() => void handleResolveElevation(el.attemptId, "allow_once")}>
                                        仅本次允许
                                    </button>
                                    <button className="btn" onClick={() => void handleResolveElevation(el.attemptId, "allow_and_trust")}>
                                        允许并加入信任范围
                                    </button>
                                    <button className="btn danger" onClick={() => void handleResolveElevation(el.attemptId, "deny")}>
                                        拒绝
                                    </button>
                                </div>
                            </section>
                        );
                    })}

                    {/* ==================== 1. 总览驾驶舱 ==================== */}
                    {tab === "overview" ? (
                        <>
                            {/* 身份与连接 Hero 卡 */}
                            <section className="hero-card">
                                <div className="hero-top">
                                    <div className="hero-id">
                                        <div className="hero-avatar">
                                            {acct.initial ? acct.initial : <User size={20} strokeWidth={1.75} />}
                                            <span className={`hero-pin ${meta.tone}`} />
                                        </div>
                                        <div className="min-w-0">
                                            <div className="hero-name-row">
                                                <span className="hero-name">{acct.title}</span>
                                                <span className={`status-inline ${meta.tone}`}>
                                                    <span className={`status-dot-inline ${meta.tone}`} />
                                                    {meta.label}
                                                </span>
                                                {status.binding?.deviceName ? <span className="tag">{status.binding.deviceName}</span> : null}
                                            </div>
                                            <div className="hero-meta-row">
                                                {status.binding ? (
                                                    <>
                                                        <span>{status.binding.serverOrigin}</span>
                                                        {status.binding.username ? <span>@{status.binding.username}</span> : null}
                                                        {status.binding.userEmail ? <span>{status.binding.userEmail}</span> : null}
                                                        {!acct.synced ? <span className="meta-note">重启后端后自动同步昵称与邮箱</span> : null}
                                                        {status.connection?.connectedAt ? <span>已连 {formatFriendlyTime(status.connection.connectedAt)}</span> : null}
                                                        <button
                                                            type="button"
                                                            className="row-id-btn"
                                                            title={`复制设备编号：${status.binding.deviceId}`}
                                                            onClick={() => copyText(status.binding!.deviceId, "已复制设备编号")}
                                                        >
                                                            <span>{formatShortId(status.binding.deviceId)}</span>
                                                            <Copy size={10} />
                                                        </button>
                                                        <button
                                                            type="button"
                                                            className="row-id-btn"
                                                            title={`复制安全指纹：${status.binding.keyThumbprint}`}
                                                            onClick={() => copyText(status.binding!.keyThumbprint, "已复制设备安全指纹")}
                                                        >
                                                            <span>{formatShortFingerprint(status.binding.keyThumbprint)}</span>
                                                        </button>
                                                    </>
                                                ) : (
                                                    <span>输入在线影策地址，完成浏览器确认即可把这台电脑接入你的账号。</span>
                                                )}
                                            </div>
                                        </div>
                                    </div>
                                    <div className="row" style={{ flexWrap: "nowrap" }}>
                                        {status.binding ? (
                                            <>
                                                <button type="button" className="btn sm" onClick={() => setShowPairForm((v) => !v)}>
                                                    <KeyRound size={13} />
                                                    <span>{showPairForm ? "收起" : "更换绑定"}</span>
                                                </button>
                                                <button type="button" className="btn danger sm" onClick={() => void handleUnpair()}>
                                                    <Unlink size={13} />
                                                    <span>解绑</span>
                                                </button>
                                            </>
                                        ) : null}
                                    </div>
                                </div>

                                {status.connection?.lastError ? (
                                    <div className="soft-banner warn">
                                        <AlertTriangle size={14} />
                                        <span>连接提示：{status.connection.lastError}</span>
                                    </div>
                                ) : null}

                                {!status.binding || showPairForm || connState === "revoked" ? (
                                    <div className="pair-bar">
                                        <input className="input mono grow" value={serverOrigin} onChange={(e) => setServerOrigin(e.target.value)} placeholder="https://your-yingce-domain" />
                                        <button className="btn primary" onClick={() => void handlePair()}>
                                            <KeyRound size={14} />
                                            <span>{status.binding ? "发起新绑定" : "绑定影策账号"}</span>
                                        </button>
                                    </div>
                                ) : null}

                                {pairHint && connState !== "connected" ? (
                                    <div className="pair-hint-box">
                                        <div>
                                            <span className="control-hint">请在浏览器弹窗核对并确认配对码：</span>
                                            <strong className="pair-hint-code">{pairHint.code}</strong>
                                        </div>
                                        <button type="button" className="btn sm" onClick={() => copyText(pairHint.url, "已复制确认链接")}>
                                            <Copy size={12} />
                                            <span>复制链接</span>
                                        </button>
                                    </div>
                                ) : null}
                            </section>

                            {/* 4-Card Typographic KPI Strip */}
                            <section className="kpi-grid">
                                <button type="button" className="kpi-card" onClick={() => jumpToTasks("running")}>
                                    <div className="kpi-head">
                                        <span className="kpi-label">正在执行</span>
                                        {counts.running > 0 ? <Loader2 size={13} className="spin kpi-ico-muted" /> : <Play size={13} className="kpi-ico-muted" />}
                                    </div>
                                    <div className="kpi-val">{counts.running}</div>
                                </button>
                                <button type="button" className={`kpi-card ${counts.pending > 0 ? "is-warn" : ""}`} onClick={() => jumpToTasks("pending")}>
                                    <div className="kpi-head">
                                        <span className="kpi-label">待确认 / 队列</span>
                                        <Clock size={13} className="kpi-ico-muted" />
                                    </div>
                                    <div className="kpi-val">{counts.pending}</div>
                                </button>
                                <button type="button" className="kpi-card" onClick={() => jumpToTasks("succeeded")}>
                                    <div className="kpi-head">
                                        <span className="kpi-label">近期已完成</span>
                                        <CheckCircle2 size={13} className="kpi-ico-muted" />
                                    </div>
                                    <div className="kpi-val">{counts.succeeded}</div>
                                </button>
                                <button type="button" className="kpi-card" onClick={() => void loadCloudOverview(true, true)}>
                                    <div className="kpi-head">
                                        <span className="kpi-label">账号积分余额</span>
                                        <Coins size={13} className="kpi-ico-muted" />
                                    </div>
                                    <div className="kpi-val">
                                        {cloudOverview?.wallet?.creditsEnabled
                                            ? cloudOverview.wallet.balanceCredits.toFixed(1)
                                            : cloudOverview?.connected
                                              ? "不限"
                                              : "—"}
                                    </div>
                                </button>
                            </section>

                            {/* 云端工作台速览：最近画布 + 最近短剧 */}
                            {status.binding ? (
                                <div className="bento-grid">
                                    <section className="card">
                                        <div className="card-head">
                                            <h2 className="card-title">
                                                <Layers size={15} />
                                                <span>云端最近画布</span>
                                                {typeof cloudOverview?.canvasTotal === "number" ? <span className="tag">{cloudOverview.canvasTotal}</span> : null}
                                            </h2>
                                            <button type="button" className="link-btn" onClick={() => void loadCloudOverview(true, true)}>
                                                <span>刷新</span>
                                                <RefreshCw size={12} className={cloudLoading ? "spin" : ""} />
                                            </button>
                                        </div>
                                        {!cloudOverview?.canvases || cloudOverview.canvases.length === 0 ? (
                                            <EmptyBox
                                                icon={<Layers size={18} />}
                                                title={cloudOverview?.connected ? "暂无在线画布" : "等待同步云端画布"}
                                                description="可使用 `yc canvas create --title 新画布` 或在网页端创建。"
                                            />
                                        ) : (
                                            <div className="compact-list">
                                                {cloudOverview.canvases.slice(0, 5).map((cv) => (
                                                    <div key={cv.id} className="service-row">
                                                        <span className="row-icon sm tone-blue">
                                                            <Layers size={14} />
                                                        </span>
                                                        <div className="compact-row-body">
                                                            <div className="compact-row-top">
                                                                <span className="compact-row-title">{cv.title || cv.id}</span>
                                                                <span className="tag">{cv.nodeCount ?? 0} 节点</span>
                                                            </div>
                                                            <div className="compact-row-sub">
                                                                <span>{formatShortId(cv.id)}</span>
                                                                {cv.revision ? <span> · rev {cv.revision}</span> : null}
                                                            </div>
                                                        </div>
                                                        <div className="row" style={{ gap: 4, flexWrap: "nowrap" }}>
                                                            <button
                                                                type="button"
                                                                className="btn ghost sm"
                                                                title="复制 yc canvas use 命令"
                                                                onClick={() => copyText(`yc canvas use ${cv.id}`, `已复制命令：yc canvas use ${cv.id}`)}
                                                            >
                                                                <Copy size={11} />
                                                                <span>CLI</span>
                                                            </button>
                                                            <button
                                                                type="button"
                                                                className="btn ghost icon-only"
                                                                title="在浏览器中打开画布"
                                                                onClick={() => void handleOpenCloudURL(`${status.binding!.serverOrigin.replace(/\/$/, "")}/canvas/${cv.id}`)}
                                                            >
                                                                <ExternalLink size={12} />
                                                            </button>
                                                        </div>
                                                    </div>
                                                ))}
                                            </div>
                                        )}
                                    </section>

                                    <section className="card">
                                        <div className="card-head">
                                            <h2 className="card-title">
                                                <Clapperboard size={15} />
                                                <span>短剧项目速览</span>
                                                {typeof cloudOverview?.dramaTotal === "number" ? <span className="tag">{cloudOverview.dramaTotal}</span> : null}
                                            </h2>
                                            <button type="button" className="link-btn" onClick={() => setTab("mcp")}>
                                                <span>CLI 接入</span>
                                                <ArrowRight size={13} />
                                            </button>
                                        </div>
                                        {!cloudOverview?.dramas || cloudOverview.dramas.length === 0 ? (
                                            <EmptyBox
                                                icon={<Clapperboard size={18} />}
                                                title={cloudOverview?.connected ? "暂无短剧项目" : "等待同步短剧项目"}
                                                description="支持通过 `yc drama create` 或网页新建短剧流水线。"
                                            />
                                        ) : (
                                            <div className="compact-list">
                                                {cloudOverview.dramas.slice(0, 4).map((dr) => (
                                                    <div key={dr.id} className="service-row">
                                                        <span className="row-icon sm tone-orange">
                                                            <Clapperboard size={14} />
                                                        </span>
                                                        <div className="compact-row-body">
                                                            <div className="compact-row-top">
                                                                <span className="compact-row-title">{dr.name || dr.title || dr.id}</span>
                                                                {dr.status ? <span className="tag">{dr.status}</span> : null}
                                                            </div>
                                                            <div className="compact-row-sub">
                                                                <span>{formatShortId(dr.id)}</span>
                                                                {typeof dr.episodeCount === "number" ? <span> · {dr.episodeCount} 集</span> : null}
                                                            </div>
                                                        </div>
                                                        <div className="row" style={{ gap: 4, flexWrap: "nowrap" }}>
                                                            <button
                                                                type="button"
                                                                className="btn ghost sm"
                                                                title="复制 yc drama use 命令"
                                                                onClick={() => copyText(`yc drama use ${dr.id}`, `已复制命令：yc drama use ${dr.id}`)}
                                                            >
                                                                <Copy size={11} />
                                                                <span>CLI</span>
                                                            </button>
                                                            <button
                                                                type="button"
                                                                className="btn ghost icon-only"
                                                                title="在浏览器中打开短剧工作台"
                                                                onClick={() => void handleOpenCloudURL(`${status.binding!.serverOrigin.replace(/\/$/, "")}/projects/${dr.id}`)}
                                                            >
                                                                <ExternalLink size={12} />
                                                            </button>
                                                        </div>
                                                    </div>
                                                ))}
                                            </div>
                                        )}
                                    </section>
                                </div>
                            ) : null}

                            {/* 2-Column Bento: 实时任务 + 垂类健康 */}
                            <div className="bento-grid">
                                <section className="card">
                                    <div className="card-head">
                                        <h2 className="card-title">
                                            <Activity size={15} />
                                            <span>实时任务动态</span>
                                        </h2>
                                        <button type="button" className="link-btn" onClick={() => jumpToTasks("all")}>
                                            <span>查看全部与日志</span>
                                            <ArrowRight size={13} />
                                        </button>
                                    </div>
                                    {attempts.length === 0 ? (
                                        <EmptyBox icon={<Activity size={18} />} title="暂无任务动态" description="在在线影策发起探测、剪映草稿或算力任务后会实时出现在这里。" />
                                    ) : (
                                        <div className="compact-list">
                                            {attempts.slice(0, 5).map((a) => {
                                                const cmd = commandMeta(a.Command);
                                                const phase = phaseMeta(a.ExecutionPhase);
                                                const isRun = RUNNING_PHASES.has(a.ExecutionPhase);
                                                return (
                                                    <button
                                                        key={a.AttemptID}
                                                        type="button"
                                                        className="compact-row"
                                                        onClick={() => {
                                                            setSelectedAttemptId(a.AttemptID);
                                                            jumpToTasks("all", "jobs");
                                                        }}
                                                    >
                                                        <span className={`row-icon sm tone-${cmd.tone}`}>{renderCommandIcon(cmd.kind, 14)}</span>
                                                        <div className="compact-row-body">
                                                            <div className="compact-row-top">
                                                                <span className="compact-row-title">{cmd.title}</span>
                                                                <span className={`tag ${phase.tone}`}>{phase.label}</span>
                                                            </div>
                                                            <div className="compact-row-sub">
                                                                <span>{formatFriendlyTime(a.UpdatedAt) || cmd.subtitle}</span>
                                                                {isRun && a.ProgressPct ? <span> · {a.ProgressPct}%</span> : null}
                                                            </div>
                                                        </div>
                                                    </button>
                                                );
                                            })}
                                        </div>
                                    )}
                                </section>

                                <section className="card">
                                    <div className="card-head">
                                        <h2 className="card-title">
                                            <Sparkles size={15} />
                                            <span>垂类与算力服务</span>
                                        </h2>
                                        <button type="button" className="link-btn" onClick={() => setTab("adapters")}>
                                            <span>配置</span>
                                            <ArrowRight size={13} />
                                        </button>
                                    </div>
                                    <div className="compact-list">
                                        {capabilityServices.map((svc) => (
                                            <div key={svc.key} className="service-row">
                                                <span className={`row-icon sm tone-${svc.tone}`}>{svc.icon}</span>
                                                <div className="compact-row-body">
                                                    <div className="compact-row-top">
                                                        <span className="compact-row-title">{svc.title}</span>
                                                        <span className={`tag ${svc.enabled ? "ok" : svc.ok ? "info" : ""}`}>{svc.enabled ? "已开启" : svc.ok ? "可开启" : "未开启"}</span>
                                                    </div>
                                                    <div className="compact-row-sub">{svc.status}</div>
                                                </div>
                                            </div>
                                        ))}
                                    </div>
                                </section>
                            </div>

                            {/* 本机硬件与环境摘要（自动探测） */}
                            <section className="card">
                                <div className="card-head">
                                    <div>
                                        <h2 className="card-title">
                                            <Stethoscope size={15} />
                                            <span>本机硬件与已安装工具</span>
                                        </h2>
                                        <p className="card-sub">启动时自动检测；仅上报粗粒度硬件与软件版本号，绝不上传路径或密钥。</p>
                                    </div>
                                    <Switch checked={autostart} onChange={(v) => void handleToggleAutostart(v)} label="开机自启" />
                                </div>
                                {doctor ? (
                                    <>
                                        <div className="hw-grid">
                                            <div className="hw-card">
                                                <span className="row-icon sm tone-blue">
                                                    <Monitor size={14} />
                                                </span>
                                                <div className="min-w-0">
                                                    <div className="info-k">系统与处理器</div>
                                                    <div className="info-v">{osDisplayLabel(doctor.os, doctor.arch)}</div>
                                                    <div className="control-hint">{doctor.numCpu ?? 0} 核 · {keystoreDisplayLabel(doctor.keystoreStatus)}</div>
                                                </div>
                                            </div>
                                            <div className="hw-card">
                                                <span className="row-icon sm tone-violet">
                                                    <Cpu size={14} />
                                                </span>
                                                <div className="min-w-0">
                                                    <div className="info-k">GPU 与算力</div>
                                                    <div className="info-v">{doctor.gpuName || "集成显卡 / CPU"}</div>
                                                    <div className="control-hint">{doctor.gpuVramMb ? `显存 ${Math.round(doctor.gpuVramMb / 1024)} GB` : "适合轻量化任务与编排"}</div>
                                                </div>
                                            </div>
                                            <div className="hw-card">
                                                <span className="row-icon sm tone-green">
                                                    <HardDrive size={14} />
                                                </span>
                                                <div className="min-w-0">
                                                    <div className="info-k">内存与可用空间</div>
                                                    <div className="info-v">
                                                        {doctor.memoryMb ? `${Math.round(doctor.memoryMb / 1024)} GB 内存` : "—"}
                                                        {doctor.freeDiskMb ? ` · ${Math.round(doctor.freeDiskMb / 1024)} GB 可用` : ""}
                                                    </div>
                                                    <div className="control-hint">{doctor.jianyingDraftsDetected ? `剪映草稿箱 ${doctor.jianyingDraftsCount ?? 0} 个草稿` : "暂未识别剪映草稿箱"}</div>
                                                </div>
                                            </div>
                                        </div>
                                        <div className="chip-grid">
                                            {Object.entries(doctor.detectedTools ?? {}).map(([name, ver]) => (
                                                <span key={name} className="tool-chip" title={ver}>
                                                    <span className="tool-chip-name">{formatToolName(name)}</span>
                                                    <span className="tool-chip-ver">{formatToolVersion(ver)}</span>
                                                </span>
                                            ))}
                                        </div>
                                    </>
                                ) : (
                                    <div className="soft-banner">正在自动探测本机硬件与已安装工具…</div>
                                )}
                            </section>
                        </>
                    ) : null}

                    {/* ==================== 2. 任务与实时日志 ==================== */}
                    {tab === "tasks" ? (
                        <div className="tasks-shell">
                            <div className="tasks-toolbar">
                                <div className="pill-group" role="tablist" aria-label="视图切换">
                                    <button type="button" role="tab" aria-selected={taskSubView === "jobs"} className={`pill-btn ${taskSubView === "jobs" ? "active" : ""}`} onClick={() => setTaskSubView("jobs")}>
                                        任务列表 ({counts.total})
                                    </button>
                                    <button type="button" role="tab" aria-selected={taskSubView === "logs"} className={`pill-btn ${taskSubView === "logs" ? "active" : ""}`} onClick={() => setTaskSubView("logs")}>
                                        实时运行日志 ({logs.length})
                                    </button>
                                </div>

                                <div className="search-wrap">
                                    <Search size={13} className="search-icon" />
                                    <input className="input search-input" value={taskSearch} onChange={(e) => setTaskSearch(e.target.value)} placeholder="搜索任务、编号或日志关键词…" />
                                </div>
                            </div>

                            {taskSubView === "jobs" ? (
                                <>
                                    <div className="filter-row">
                                        {(
                                            [
                                                ["all", `全部 (${counts.total})`],
                                                ["running", `正在执行 (${counts.running})`],
                                                ["pending", `待确认与排队 (${counts.pending})`],
                                                ["succeeded", `已完成 (${counts.succeeded})`],
                                                ["failed", `失败/取消 (${counts.failed})`],
                                            ] as Array<[TaskFilter, string]>
                                        ).map(([k, label]) => (
                                            <button key={k} type="button" className={`filter-pill ${taskFilter === k ? "active" : ""}`} onClick={() => setTaskFilter(k)}>
                                                {label}
                                            </button>
                                        ))}
                                    </div>

                                    {filteredAttempts.length === 0 ? (
                                        <section className="card">
                                            <EmptyBox icon={<Activity size={20} />} title="没有匹配的任务" description={counts.total === 0 ? "绑定账号并在影策网页端发起探测或本地任务后，这里会实时展示进度和输出日志。" : "试试切换上方筛选条件或清空搜索关键词。"} />
                                        </section>
                                    ) : (
                                        <div className="split-pane">
                                            <div className="split-list">
                                                {groupedAttempts.map((group) => (
                                                    <div key={group.key} className="task-group">
                                                        <div className={`task-group-head ${group.tone}`}>
                                                            <span>{group.label}</span>
                                                            <span>{group.items.length}</span>
                                                        </div>
                                                        {group.items.map((a) => {
                                                            const cmd = commandMeta(a.Command);
                                                            const phase = phaseMeta(a.ExecutionPhase);
                                                            const active = selectedAttempt?.AttemptID === a.AttemptID;
                                                            const isRun = RUNNING_PHASES.has(a.ExecutionPhase);
                                                            return (
                                                                <button
                                                                    key={a.AttemptID}
                                                                    type="button"
                                                                    className={`task-item ${active ? "active" : ""}`}
                                                                    onClick={() => setSelectedAttemptId(a.AttemptID)}
                                                                >
                                                                    <span className={`row-icon sm tone-${cmd.tone}`}>{renderCommandIcon(cmd.kind, 14)}</span>
                                                                    <div className="task-item-body">
                                                                        <div className="task-item-top">
                                                                            <span className="task-item-title">{cmd.title}</span>
                                                                            <span className={`tag ${phase.tone}`}>{phase.label}</span>
                                                                        </div>
                                                                        <div className="task-item-meta">
                                                                            <span>{formatFriendlyTime(a.UpdatedAt)}</span>
                                                                            <span>·</span>
                                                                            <span className="mono">{formatShortId(a.JobID)}</span>
                                                                        </div>
                                                                        {isRun && (a.ProgressPct ?? 0) > 0 ? (
                                                                            <div className="mini-progress">
                                                                                <div className="mini-progress-fill" style={{ width: `${a.ProgressPct}%` }} />
                                                                            </div>
                                                                        ) : null}
                                                                    </div>
                                                                </button>
                                                            );
                                                        })}
                                                    </div>
                                                ))}
                                            </div>

                                            {selectedAttempt ? <TaskInspector attempt={selectedAttempt} onCopy={copyText} onCancel={(id) => void invoke("bridge_cancel_local", { attemptId: id })} onResolve={handleResolveElevation} hasElevation={elevations.some((e) => e.attemptId === selectedAttempt.AttemptID)} /> : null}
                                        </div>
                                    )}
                                </>
                            ) : (
                                <section className="card log-card">
                                    <div className="log-toolbar">
                                        <div className="row" style={{ gap: 6 }}>
                                            {(
                                                [
                                                    ["all", "全部"],
                                                    ["info", "信息"],
                                                    ["warn", "警告"],
                                                    ["error", "错误"],
                                                ] as Array<[LogFilter, string]>
                                            ).map(([k, label]) => (
                                                <button key={k} type="button" className={`filter-pill ${logFilter === k ? "active" : ""}`} onClick={() => setLogFilter(k)}>
                                                    {label}
                                                </button>
                                            ))}
                                        </div>
                                        <div className="row" style={{ gap: 6, flexWrap: "nowrap" }}>
                                            <button type="button" className="btn sm" onClick={() => setLogFollow((v) => !v)}>
                                                {logFollow ? <Pause size={12} /> : <Play size={12} />}
                                                <span>{logFollow ? "跟随最新" : "已暂停滚动"}</span>
                                            </button>
                                            <button
                                                type="button"
                                                className="btn sm"
                                                onClick={() =>
                                                    copyText(
                                                        filteredLogs.map((l) => `[${formatClockTime(l.timestamp)}] [${logLevelLabel(l.level)}] [${logSourceLabel(l.source)}] ${l.jobId ? `(${formatShortId(l.jobId)}) ` : ""}${l.message}`).join("\n"),
                                                        "已复制运行日志",
                                                    )
                                                }
                                            >
                                                <Copy size={12} />
                                                <span>复制日志</span>
                                            </button>
                                        </div>
                                    </div>
                                    <div className="log-stream">
                                        {filteredLogs.length === 0 ? (
                                            <div className="log-empty">暂无运行日志（连接、任务进度、确认和报错会实时滚动显示在此处）。</div>
                                        ) : (
                                            filteredLogs.map((entry) => (
                                                <div key={entry.id} className={`log-line is-${entry.level}`}>
                                                    <span className="log-time">{formatClockTime(entry.timestamp)}</span>
                                                    <span className={`log-badge is-${entry.level}`}>{logLevelLabel(entry.level)}</span>
                                                    <span className="log-src">{logSourceLabel(entry.source)}</span>
                                                    <span className="log-msg">
                                                        {entry.jobId ? <span className="log-job">{formatShortId(entry.jobId)}</span> : null}
                                                        {entry.command ? <span className="log-cmd">{commandMeta(entry.command).title} · </span> : null}
                                                        {entry.message}
                                                    </span>
                                                </div>
                                            ))
                                        )}
                                        <div ref={logEndRef} />
                                    </div>
                                </section>
                            )}
                        </div>
                    ) : null}

                    {/* ==================== 3. 信任范围 ==================== */}
                    {tab === "trust" && !grant ? (
                        <section className="card">
                            <EmptyBox icon={<ShieldCheck size={20} />} title="正在连接本机守护进程…" description="影策 Bridge 正在初始化本地信任策略，请稍候片刻。" />
                        </section>
                    ) : null}

                    {tab === "trust" && grant ? (
                        <>
                            <section className="card">
                                <div className="card-head">
                                    <div>
                                        <h2 className="card-title">
                                            <Terminal size={15} />
                                            <span>Shell 执行模式</span>
                                        </h2>
                                        <p className="card-sub">选择在线影策 Agent 可以使用的本地命令边界。命令行与第三方工具以当前系统用户权限运行。</p>
                                    </div>
                                </div>

                                <div className="mode-grid" role="radiogroup" aria-label="Shell 执行模式">
                                    <ModeCard
                                        active={grant.shell.mode === "off"}
                                        icon={<ShieldOff size={15} />}
                                        title="关闭 Shell 执行"
                                        badge="最安全"
                                        badgeTone="ok"
                                        description="仅开放环境探测与白名单工具，拒绝所有终端命令。"
                                        onClick={() => void saveGrant({ ...grant, shell: { ...grant.shell, mode: "off" } }, "已关闭 Shell 执行")}
                                    />
                                    <ModeCard
                                        active={grant.shell.mode === "workspace_confirm"}
                                        icon={<Shield size={15} />}
                                        title="工作目录确认模式"
                                        badge="推荐"
                                        badgeTone="info"
                                        description="限定在下方授权的工作目录内执行，每次须在网页审批确认；越界弹窗回本机。"
                                        onClick={() => void saveGrant({ ...grant, shell: { ...grant.shell, mode: "workspace_confirm" } }, "已切换为工作目录确认模式")}
                                    />
                                    <ModeCard
                                        active={grant.shell.mode === "trusted_presets"}
                                        icon={<ListChecks size={15} />}
                                        title="固定预设模式"
                                        badge="受控"
                                        badgeTone="warn"
                                        description="仅允许运行你预先登记的安全命令模板，杜绝自由拼接风险。"
                                        onClick={() => void saveGrant({ ...grant, shell: { ...grant.shell, mode: "trusted_presets" } }, "已切换为固定预设模式")}
                                    />
                                </div>

                                <div className="divider" />

                                <div className="control-row">
                                    <div className="control-meta">
                                        <span className="control-label">单次命令超时上限</span>
                                        <span className="control-hint">超出此上限的任务将触发本机确认；到时自动强杀子进程。</span>
                                    </div>
                                    <TimeoutStepper value={grant.shell.maxTimeoutSec} onChange={(sec) => setGrant({ ...grant, shell: { ...grant.shell, maxTimeoutSec: sec } })} />
                                </div>

                                <div className="divider" />

                                <div className="control-row">
                                    <div className="control-meta">
                                        <span className="control-label">信任范围有效期</span>
                                        <span className="control-hint">到期后自动回归越界确认状态，不会静默续期。</span>
                                    </div>
                                    <div className="pill-group" role="group" aria-label="信任有效期">
                                        {(
                                            [
                                                ["24h", "24 小时"],
                                                ["7d", "7 天"],
                                                ["30d", "30 天"],
                                                ["never", "长期有效"],
                                            ] as Array<[ExpiryPreset, string]>
                                        ).map(([key, label]) => (
                                            <button key={key} type="button" className={`pill-btn ${expiryPreset === key ? "active" : ""}`} onClick={() => setGrant({ ...grant, expiresAt: buildExpiresAt(key) })}>
                                                {label}
                                            </button>
                                        ))}
                                    </div>
                                </div>

                                <div className="row" style={{ justifyContent: "space-between" }}>
                                    {isGrantDirty ? (
                                        <span className="dirty-hint">
                                            <span className="dirty-dot" aria-hidden="true" />
                                            有未保存的参数变更
                                        </span>
                                    ) : (
                                        <span className="control-hint">当前策略已同步至本地守护进程</span>
                                    )}
                                    <button className="btn primary" disabled={!isGrantDirty} onClick={() => void saveGrant(grant)}>
                                        保存策略变更
                                    </button>
                                </div>
                            </section>

                            <section className="card">
                                <div className="card-head">
                                    <div>
                                        <h2 className="card-title">
                                            <FolderOpen size={15} />
                                            <span>授权工作目录</span>
                                        </h2>
                                        <p className="card-sub">云端仅可见你设置的别名（如 work），绝对路径绝不会离开你的电脑。</p>
                                    </div>
                                    <span className="tag">{(grant.workspaceRoots ?? []).length} 个目录</span>
                                </div>

                                {(grant.workspaceRoots ?? []).length === 0 ? (
                                    <EmptyBox icon={<FolderPlus size={20} />} title="还没有授权目录" description="在下方填入别名并选择本地工作目录，Agent 才能在目录范围内执行任务。" />
                                ) : (
                                    <div className="list">
                                        {(grant.workspaceRoots ?? []).map((r, idx) => (
                                            <div key={`${r.alias}-${idx}`} className="list-row">
                                                <div className="list-row-main">
                                                    <span className="row-icon sm tone-amber">
                                                        <FolderOpen size={14} />
                                                    </span>
                                                    <div className="row-text">
                                                        <div className="row-title">
                                                            <span>{r.alias}</span>
                                                            {r.allowShellCwd ? <span className="tag info">允许 Shell</span> : <span className="tag">仅元数据</span>}
                                                        </div>
                                                        <span className="row-path" title={r.canonicalPath}>
                                                            {r.canonicalPath}
                                                        </span>
                                                    </div>
                                                </div>
                                                <div className="row" style={{ flexWrap: "nowrap" }}>
                                                    <Switch
                                                        checked={r.allowShellCwd}
                                                        ariaLabel={`切换目录 ${r.alias} 是否允许 Shell`}
                                                        onChange={(next) => {
                                                            const updated = (grant.workspaceRoots ?? []).map((item, i) => (i === idx ? { ...item, allowShellCwd: next } : item));
                                                            void saveGrant({ ...grant, workspaceRoots: updated });
                                                        }}
                                                    />
                                                    <button
                                                        type="button"
                                                        className="btn ghost icon-only"
                                                        aria-label={`移除目录 ${r.alias}`}
                                                        onClick={() => void saveGrant({ ...grant, workspaceRoots: (grant.workspaceRoots ?? []).filter((_, i) => i !== idx) }, `已移除「${r.alias}」`)}
                                                    >
                                                        <Trash2 size={14} color="var(--danger)" />
                                                    </button>
                                                </div>
                                            </div>
                                        ))}
                                    </div>
                                )}

                                <div className="add-bar">
                                    <div className="add-bar-row">
                                        <input className="input" style={{ width: 120 }} value={newAlias} onChange={(e) => setNewAlias(e.target.value)} placeholder="别名如 work" />
                                        <input className="input mono grow" value={newPath} onChange={(e) => setNewPath(e.target.value)} placeholder="点击右侧选择本地目录…" />
                                        <button type="button" className="btn" onClick={() => void handlePickFolder()}>
                                            <FolderOpen size={13} />
                                            <span>选择目录</span>
                                        </button>
                                    </div>
                                    <div className="add-bar-row" style={{ justifyContent: "space-between" }}>
                                        <Switch id="new-allow-shell" checked={newAllowShell} onChange={setNewAllowShell} label="允许在此目录内执行 Shell 命令" />
                                        <button type="button" className="btn primary" onClick={() => void handleAddRoot()}>
                                            添加目录
                                        </button>
                                    </div>
                                </div>
                            </section>
                        </>
                    ) : null}

                    {/* ==================== 4. 垂类能力 ==================== */}
                    {tab === "adapters" ? (
                        <>
                            <section className="card">
                                <div className="card-head">
                                    <div>
                                        <h2 className="card-title">
                                            <Clapperboard size={15} />
                                            <span>剪映草稿引擎</span>
                                        </h2>
                                        <p className="card-sub">小影 Agent 可直接将分镜视频、配音与 SRT 字幕组装为标准剪映草稿并落盘到本机草稿箱。</p>
                                    </div>
                                    <div className="row" style={{ flexWrap: "nowrap" }}>
                                        {adapterDetect?.jianyingDraftsDir ? <span className="tag ok">已识别 · {adapterDetect.jianyingDraftsCount ?? 0} 个草稿</span> : <span className="tag">未自动检测到草稿箱</span>}
                                        <Switch ariaLabel="启用剪映草稿引擎" checked={adapters.jianying.enabled} onChange={(next) => void handleSaveAdapters({ ...adapters, jianying: { ...adapters.jianying, enabled: next } }, next ? "已开启剪映草稿引擎" : "已关闭剪映草稿引擎")} />
                                    </div>
                                </div>
                                <div className="add-bar">
                                    <div className="add-bar-row">
                                        <input
                                            className="input mono grow"
                                            value={adapters.jianying.draftsDir || adapterDetect?.jianyingDraftsDir || ""}
                                            onChange={(e) => setAdapters({ ...adapters, jianying: { ...adapters.jianying, draftsDir: e.target.value } })}
                                            placeholder="自动探测或手动选择剪映草稿目录（绝对路径仅留在本机）"
                                        />
                                        <button type="button" className="btn" onClick={() => void handlePickJianyingDir()}>
                                            <FolderOpen size={13} />
                                            <span>选择目录</span>
                                        </button>
                                        <button type="button" className="btn primary" onClick={() => void handleSaveAdapters(adapters, "剪映配置已保存并同步")}>
                                            保存
                                        </button>
                                    </div>
                                </div>
                            </section>

                            <section className="card">
                                <div className="card-head">
                                    <div>
                                        <h2 className="card-title">
                                            <Database size={15} />
                                            <span>本地 RAG 知识库</span>
                                        </h2>
                                        <p className="card-sub">把本机剧本库、人设卡、世界观或本地 Dify / RAGFlow 暴露给小影检索，知识库文件与 Key 绝不上传云端。</p>
                                    </div>
                                    <div className="row" style={{ flexWrap: "nowrap" }}>
                                        {adapterDetect?.qdrantOnline ? <span className="tag ok">Qdrant 在线</span> : null}
                                        {adapterDetect?.ragflowOnline ? <span className="tag ok">RAGFlow 在线</span> : null}
                                        <Switch ariaLabel="启用本地 RAG 知识库" checked={adapters.rag.enabled} onChange={(next) => void handleSaveAdapters({ ...adapters, rag: { ...adapters.rag, enabled: next } }, next ? "已开启本地 RAG 知识库" : "已关闭本地 RAG 知识库")} />
                                    </div>
                                </div>
                                <div className="control-row">
                                    <span className="control-label">知识库后端</span>
                                    <div className="pill-group" role="group" aria-label="RAG 后端">
                                        {(
                                            [
                                                ["local_folder", "本地文件夹"],
                                                ["dify", "Dify"],
                                                ["ragflow", "RAGFlow"],
                                                ["http_json", "自定义接口"],
                                            ] as const
                                        ).map(([k, label]) => (
                                            <button key={k} type="button" className={`pill-btn ${adapters.rag.provider === k ? "active" : ""}`} onClick={() => setAdapters({ ...adapters, rag: { ...adapters.rag, provider: k } })}>
                                                {label}
                                            </button>
                                        ))}
                                    </div>
                                </div>
                                {adapters.rag.provider === "local_folder" ? (
                                    <div className="list">
                                        {(adapters.rag.localDirs ?? []).map((dir, i) => (
                                            <div key={dir} className="list-row">
                                                <span className="row-path">{dir}</span>
                                                <button
                                                    type="button"
                                                    className="btn ghost icon-only"
                                                    aria-label="移除知识库目录"
                                                    onClick={() => void handleSaveAdapters({ ...adapters, rag: { ...adapters.rag, localDirs: (adapters.rag.localDirs ?? []).filter((_, idx) => idx !== i) } }, "已移除知识库目录")}
                                                >
                                                    <Trash2 size={14} color="var(--danger)" />
                                                </button>
                                            </div>
                                        ))}
                                        <div className="row" style={{ justifyContent: "space-between" }}>
                                            <span className="control-hint">支持 .md / .txt / .json / .srt，内置中文双字切分检索</span>
                                            <button type="button" className="btn" onClick={() => void handlePickRagDir()}>
                                                <FolderPlus size={13} />
                                                <span>添加知识库目录</span>
                                            </button>
                                        </div>
                                    </div>
                                ) : (
                                    <div className="add-bar">
                                        <div className="add-bar-row">
                                            <input className="input mono grow" value={adapters.rag.baseUrl || ""} onChange={(e) => setAdapters({ ...adapters, rag: { ...adapters.rag, baseUrl: e.target.value } })} placeholder="仅允许本机地址，如 http://127.0.0.1:9380" />
                                            <input className="input mono" style={{ width: 160 }} value={adapters.rag.datasetId || ""} onChange={(e) => setAdapters({ ...adapters, rag: { ...adapters.rag, datasetId: e.target.value } })} placeholder="知识库编号" />
                                        </div>
                                        <div className="add-bar-row">
                                            <input className="input mono grow" type="password" value={adapters.rag.apiKey || ""} onChange={(e) => setAdapters({ ...adapters, rag: { ...adapters.rag, apiKey: e.target.value } })} placeholder="本地访问密钥（仅保存在本机，绝不上传）" />
                                            <button type="button" className="btn primary" onClick={() => void handleSaveAdapters(adapters, "RAG 配置已保存并同步")}>
                                                保存
                                            </button>
                                        </div>
                                    </div>
                                )}
                            </section>

                            <section className="card">
                                <div className="card-head">
                                    <div>
                                        <h2 className="card-title">
                                            <Sparkles size={15} />
                                            <span>ComfyUI 算力桥接</span>
                                        </h2>
                                        <p className="card-sub">调度本机 GPU 跑工作流并自动回传产物至影策中转区，供另一台剪辑机直接拉取。</p>
                                    </div>
                                    <div className="row" style={{ flexWrap: "nowrap" }}>
                                        <span className={`tag ${adapterDetect?.comfyuiOnline ? "ok" : ""}`}>{adapterDetect?.comfyuiOnline ? "8188 在线" : "未检测到 8188"}</span>
                                        <Switch ariaLabel="启用 ComfyUI 算力桥接" checked={adapters.comfyui.enabled} onChange={(next) => void handleSaveAdapters({ ...adapters, comfyui: { ...adapters.comfyui, enabled: next } }, next ? "已开启 ComfyUI 算力桥接" : "已关闭 ComfyUI 算力桥接")} />
                                    </div>
                                </div>
                                <div className="add-bar">
                                    <div className="add-bar-row">
                                        <input className="input mono grow" value={adapters.comfyui.baseUrl || "http://127.0.0.1:8188"} onChange={(e) => setAdapters({ ...adapters, comfyui: { ...adapters.comfyui, baseUrl: e.target.value } })} placeholder="http://127.0.0.1:8188" />
                                        <button type="button" className="btn" onClick={() => void runDoctorSilently(true)}>
                                            <RefreshCw size={13} />
                                            <span>重新扫描</span>
                                        </button>
                                        <button type="button" className="btn primary" onClick={() => void handleSaveAdapters(adapters, "ComfyUI 配置已保存并同步")}>
                                            保存
                                        </button>
                                    </div>
                                </div>
                            </section>
                        </>
                    ) : null}

                    {/* ==================== 5. Agent 与 CLI 接入 ==================== */}
                    {tab === "mcp" ? (
                        <>
                            {/* 1. 命令行工具与连通性 */}
                            <section className="card">
                                <div className="card-head">
                                    <div>
                                        <h2 className="card-title">
                                            <Terminal size={15} />
                                            <span>影策命令行工具（yingce-bridge / yc）</span>
                                        </h2>
                                        <p className="card-sub">安装到系统 PATH 后，终端与 AI Agent 可直接通过 `yc` 查询余额、编排画布节点与操控短剧流水线。</p>
                                    </div>
                                    <div className="row" style={{ flexWrap: "nowrap" }}>
                                        <button type="button" className="btn sm" disabled={agentBusy === "test-cloud"} onClick={() => void handleTestCloudAPI()}>
                                            {agentBusy === "test-cloud" ? <Loader2 size={13} className="spin" /> : <Activity size={13} />}
                                            <span>连通性测试</span>
                                        </button>
                                        <button type="button" className="btn primary sm" disabled={agentBusy === "cli"} onClick={() => void handleInstallCLI()}>
                                            {agentBusy === "cli" ? <Loader2 size={13} className="spin" /> : <Download size={13} />}
                                            <span>一键安装到 PATH</span>
                                        </button>
                                    </div>
                                </div>

                                <div className="list">
                                    <div className="list-row">
                                        <div className="list-row-main">
                                            <span className="row-icon sm tone-blue">
                                                <Terminal size={14} />
                                            </span>
                                            <div className="row-text">
                                                <div className="row-title">
                                                    <span>yingce-bridge &amp; 短别名 yc</span>
                                                    <span className={`tag ${agentSetup?.cli?.bridgeInPath ? "ok" : ""}`}>
                                                        {agentSetup?.cli?.bridgeInPath ? "yingce-bridge 已就绪" : "未在 PATH 中"}
                                                    </span>
                                                    <span className={`tag ${agentSetup?.cli?.aliasYcInPath ? "ok" : ""}`}>
                                                        {agentSetup?.cli?.aliasYcInPath ? "yc 已就绪" : "yc 未就绪"}
                                                    </span>
                                                </div>
                                                <span className="row-path">{agentSetup?.cli?.bridgeInPath || agentSetup?.cli?.executablePath || "点击右上角「一键安装到 PATH」创建软链接"}</span>
                                            </div>
                                        </div>
                                        <button
                                            type="button"
                                            className="btn ghost sm"
                                            onClick={() => copyText("yc account whoami && yc canvas list && yc drama list", "已复制常用 CLI 命令")}
                                        >
                                            <Copy size={12} />
                                            <span>复制速查命令</span>
                                        </button>
                                    </div>
                                </div>

                                {agentSetup?.cli?.needsShellPathHint && agentSetup.cli.pathHintCommand ? (
                                    <div className="soft-banner warn">
                                        <AlertTriangle size={14} />
                                        <span>请将安装目录加入 Shell PATH：<code className="mono">{agentSetup.cli.pathHintCommand}</code></span>
                                        <button type="button" className="btn sm" onClick={() => copyText(agentSetup.cli!.pathHintCommand!, "已复制 PATH 配置命令")}>
                                            <Copy size={11} />
                                            <span>复制</span>
                                        </button>
                                    </div>
                                ) : null}

                                {cloudTestResult ? (
                                    <div className={`soft-banner ${cloudTestResult.ok ? "ok" : "danger"}`}>
                                        {cloudTestResult.ok ? <CheckCircle2 size={14} /> : <AlertTriangle size={14} />}
                                        <span>
                                            {cloudTestResult.ok
                                                ? `云端 Device API 校验通过（耗时 ${cloudTestResult.latencyMs ?? 0} ms），CLI 与 MCP 凭证有效。`
                                                : `云端 API 连通失败：${cloudTestResult.error || "请先完成账号绑定"}`}
                                        </span>
                                    </div>
                                ) : null}
                            </section>

                            {/* 2. AI Agent 一键武装（Skill Pack + MCP） */}
                            <section className="card">
                                <div className="card-head">
                                    <div>
                                        <h2 className="card-title">
                                            <Bot size={15} />
                                            <span>本机 AI Agent 一键武装（Skill Pack v{agentSetup?.bundleVersion || "2.1.0"} + MCP）</span>
                                        </h2>
                                        <p className="card-sub">自动识别本机已安装的 AI 编程工具；一键安装多文件技能包并安全写入 stdio MCP，不覆盖你原有的其他配置。</p>
                                    </div>
                                    <div className="row" style={{ flexWrap: "nowrap" }}>
                                        <button type="button" className="btn sm" onClick={() => void loadAgentSetup()}>
                                            <RefreshCw size={13} />
                                            <span>重新扫描</span>
                                        </button>
                                        <button
                                            type="button"
                                            className="btn primary sm"
                                            disabled={agentBusy === "skill:all"}
                                            onClick={() => void handleInstallSkill("all", "全部 Agent")}
                                        >
                                            {agentBusy === "skill:all" ? <Loader2 size={13} className="spin" /> : <Sparkles size={13} />}
                                            <span>全部安装 Skill</span>
                                        </button>
                                    </div>
                                </div>

                                <div className="list">
                                    {(agentSetup?.agents ?? []).map((ag) => (
                                        <div key={ag.id} className="list-row">
                                            <div className="list-row-main">
                                                <span className={`row-icon sm ${ag.detected ? "tone-green" : "tone-blue"}`}>
                                                    <Bot size={14} />
                                                </span>
                                                <div className="row-text">
                                                    <div className="row-title">
                                                        <span>{ag.name}</span>
                                                        <span className={`tag ${ag.detected ? "ok" : ""}`}>{ag.detected ? "已检测到" : "未检测到目录"}</span>
                                                        <span className={`tag ${ag.skillInstalled ? "info" : ""}`}>
                                                            {ag.skillInstalled ? `Skill v${ag.skillVersion || "已装"}` : "未装 Skill"}
                                                        </span>
                                                        {ag.mcpSupported ? (
                                                            <span className={`tag ${ag.mcpConfigured ? "ok" : ""}`}>{ag.mcpConfigured ? "MCP 已接入" : "MCP 未配置"}</span>
                                                        ) : null}
                                                    </div>
                                                    <span className="row-path">{ag.skillDir}</span>
                                                </div>
                                            </div>
                                            <div className="row" style={{ gap: 6, flexWrap: "nowrap" }}>
                                                <button
                                                    type="button"
                                                    className="btn sm"
                                                    disabled={agentBusy === `skill:${ag.id}`}
                                                    onClick={() => void handleInstallSkill(ag.id, ag.name)}
                                                >
                                                    {agentBusy === `skill:${ag.id}` ? <Loader2 size={12} className="spin" /> : <Download size={12} />}
                                                    <span>{ag.skillInstalled ? "更新 Skill" : "安装 Skill"}</span>
                                                </button>
                                                {ag.mcpSupported ? (
                                                    <button
                                                        type="button"
                                                        className="btn sm"
                                                        disabled={agentBusy === `mcp:${ag.id}`}
                                                        onClick={() => void handleInstallAgentMCP(ag.id, ag.name)}
                                                    >
                                                        {agentBusy === `mcp:${ag.id}` ? <Loader2 size={12} className="spin" /> : <Plug size={12} />}
                                                        <span>{ag.mcpConfigured ? "重配 MCP" : "配置 MCP"}</span>
                                                    </button>
                                                ) : null}
                                            </div>
                                        </div>
                                    ))}
                                </div>
                            </section>

                            {/* 3. 本地 MCP 工具服务（原有管理能力保留） */}
                            <section className="card">
                            <div className="card-head">
                                <div>
                                    <h2 className="card-title">
                                        <Wrench size={15} />
                                        <span>本地 MCP 工具服务</span>
                                    </h2>
                                    <p className="card-sub">配置仅保存在本机；Windows 上建议直接填写 node.exe 入口脚本，稳定性更高。</p>
                                </div>
                                <button type="button" className="btn sm" onClick={() => setMcpRawMode((v) => !v)}>
                                    <Code2 size={13} />
                                    <span>{mcpRawMode ? "可视化列表" : "编辑 JSON"}</span>
                                </button>
                            </div>

                            {mcpRawMode ? (
                                <>
                                    <textarea className="textarea mono" value={mcpText} onChange={(e) => setMcpText(e.target.value)} />
                                    <div className="row" style={{ justifyContent: "flex-end" }}>
                                        <button type="button" className="btn primary" onClick={() => void handleSaveMcpRaw()}>
                                            保存并同步工具清单
                                        </button>
                                    </div>
                                </>
                            ) : (
                                <>
                                    {mcpConfig.servers.length === 0 ? (
                                        <EmptyBox icon={<Wrench size={20} />} title="尚未配置本地工具服务" description="接入 Blender、Playwright、Filesystem 或自建 MCP 后，在线影策 Agent 可在白名单内调用。" />
                                    ) : (
                                        <div className="list">
                                            {mcpConfig.servers.map((srv, idx) => (
                                                <div key={`${srv.alias}-${idx}`} className="list-row">
                                                    <div className="list-row-main">
                                                        <span className="row-icon sm tone-violet">
                                                            <Wrench size={14} />
                                                        </span>
                                                        <div className="row-text">
                                                            <div className="row-title">
                                                                <span>{srv.alias}</span>
                                                                <span className="tag">{transportLabel(srv.transport)}</span>
                                                                <span className="tag">第 {srv.revision} 版</span>
                                                            </div>
                                                            <span className="row-path">{srv.transport === "stdio" ? `${srv.command || ""} ${(srv.args ?? []).join(" ")}`.trim() : srv.url}</span>
                                                        </div>
                                                    </div>
                                                    <div className="row" style={{ flexWrap: "nowrap" }}>
                                                        <Switch
                                                            checked={srv.enabled}
                                                            ariaLabel={`启用或停用工具服务 ${srv.alias}`}
                                                            onChange={(next) => {
                                                                const servers = mcpConfig.servers.map((s, i) => (i === idx ? { ...s, enabled: next } : s));
                                                                void handleSaveMcpObject({ servers }, next ? `已启用「${srv.alias}」` : `已停用「${srv.alias}」`);
                                                            }}
                                                        />
                                                        <button
                                                            type="button"
                                                            className="btn ghost icon-only"
                                                            aria-label={`删除 ${srv.alias}`}
                                                            onClick={() => void handleSaveMcpObject({ servers: mcpConfig.servers.filter((_, i) => i !== idx) }, `已删除「${srv.alias}」`)}
                                                        >
                                                            <Trash2 size={14} color="var(--danger)" />
                                                        </button>
                                                    </div>
                                                </div>
                                            ))}
                                        </div>
                                    )}

                                    <div className="add-bar">
                                        <div className="add-bar-row">
                                            <input className="input" style={{ width: 140 }} value={srvAlias} onChange={(e) => setSrvAlias(e.target.value)} placeholder="别名如 blender" />
                                            <div className="pill-group" role="group" aria-label="传输协议">
                                                {(["stdio", "streamable_http", "sse"] as const).map((t) => (
                                                    <button key={t} type="button" className={`pill-btn ${srvTransport === t ? "active" : ""}`} onClick={() => setSrvTransport(t)}>
                                                        {transportLabel(t)}
                                                    </button>
                                                ))}
                                            </div>
                                        </div>
                                        <div className="add-bar-row">
                                            <input className="input mono grow" value={srvTarget} onChange={(e) => setSrvTarget(e.target.value)} placeholder={srvTransport === "stdio" ? "命令如 node" : "http://127.0.0.1:8080/mcp"} />
                                            {srvTransport === "stdio" ? <input className="input mono grow" value={srvArgs} onChange={(e) => setSrvArgs(e.target.value)} placeholder="参数如 /path/index.js" /> : null}
                                            <button type="button" className="btn primary" onClick={() => void handleAddMcpServer()}>
                                                添加服务
                                            </button>
                                        </div>
                                    </div>
                                </>
                            )}
                        </section>
                        </>
                    ) : null}
                </main>
            </div>

            {toast ? (
                <div className="toast" role="status" aria-live="polite">
                    <CheckCircle2 size={14} />
                    <span>{toast}</span>
                </div>
            ) : null}
        </div>
    );
}

function formatResultEntry(key: string, value: unknown, all: Record<string, unknown>): { label: string; text: string } | null {
    if (key === "arch" || key === "freeDiskBytes") return null;
    if (key === "os") return { label: "操作系统", text: osDisplayLabel(String(value), String(all.arch || "")) };
    if (key === "numCpu") return { label: "处理器核心", text: `${String(value)} 核` };
    if (key === "gpuName") return { label: "图形处理器", text: String(value) };
    if (key === "gpuVramMb") return { label: "显存容量", text: `${Math.round(Number(value) / 1024)} GB` };
    if (key === "memoryMb") return { label: "运行内存", text: `${Math.round(Number(value) / 1024)} GB` };
    if (key === "freeDiskMb") return { label: "可用磁盘", text: `${(Number(value) / 1024).toFixed(1)} GB` };
    if (key === "keystoreStatus") return { label: "密钥存储", text: keystoreDisplayLabel(String(value)) };
    if (key === "jianyingDraftsDetected") return { label: "剪映草稿箱", text: value ? "已识别" : "未识别" };
    if (key === "jianyingDraftsCount") return { label: "草稿数量", text: `${String(value)} 个` };
    if (key === "adapters" && Array.isArray(value)) {
        const names = value.map((a) => (a === "jianying" ? "剪映草稿" : a === "rag" ? "本地知识库" : a === "comfyui" ? "ComfyUI" : String(a)));
        return { label: "已启用能力", text: names.length > 0 ? names.join("、") : "无" };
    }
    if (key === "detectedTools" && value && typeof value === "object") {
        const keys = Object.keys(value as Record<string, unknown>);
        return { label: "已检测工具", text: `${keys.length} 项（${keys.map(formatToolName).join("、")}）` };
    }
    return {
        label: key,
        text: typeof value === "string" || typeof value === "number" || typeof value === "boolean" ? String(value) : JSON.stringify(value),
    };
}

function TaskInspector({
    attempt,
    onCopy,
    onCancel,
    onResolve,
    hasElevation,
}: {
    attempt: AttemptRow;
    onCopy: (text: string, msg: string) => void;
    onCancel: (attemptId: string) => void;
    onResolve: (attemptId: string, decision: "allow_once" | "allow_and_trust" | "deny") => Promise<void>;
    hasElevation: boolean;
}) {
    const cmd = commandMeta(attempt.Command);
    const phase = phaseMeta(attempt.ExecutionPhase);
    const isRunning = RUNNING_PHASES.has(attempt.ExecutionPhase);
    const duration = formatDuration(attempt.StartedAt, attempt.FinishedAt);
    const argsObj = tryParseObject(attempt.ArgumentsJSON);
    const resultObj = tryParseObject(attempt.ResultJSON);

    return (
        <aside className="inspector-card" aria-label="任务详情与执行日志">
            <div className="inspector-head">
                <div className="row" style={{ gap: 11, minWidth: 0, flexWrap: "nowrap" }}>
                    <span className={`row-icon tone-${cmd.tone}`}>{renderCommandIcon(cmd.kind, 16)}</span>
                    <div className="min-w-0">
                        <div className="row" style={{ gap: 6 }}>
                            <h3 className="inspector-title">{cmd.title}</h3>
                            <span className={`tag ${phase.tone}`}>{phase.label}</span>
                        </div>
                        <div className="inspector-sub">{cmd.subtitle}</div>
                    </div>
                </div>
                {isRunning ? (
                    <button type="button" className="btn danger sm" onClick={() => onCancel(attempt.AttemptID)}>
                        <Square size={12} />
                        <span>紧急停止</span>
                    </button>
                ) : null}
            </div>

            {hasElevation && attempt.ExecutionPhase === "awaiting_local_elevation" ? (
                <div className="soft-banner warn" style={{ flexDirection: "column", alignItems: "flex-start", gap: 8 }}>
                    <span>等待你确认：{attempt.ElevationDetail || reasonLabel(attempt.ElevationReason || "")}</span>
                    <div className="row">
                        <button type="button" className="btn primary sm" onClick={() => void onResolve(attempt.AttemptID, "allow_once")}>
                            仅本次允许
                        </button>
                        <button type="button" className="btn sm" onClick={() => void onResolve(attempt.AttemptID, "allow_and_trust")}>
                            加入信任范围
                        </button>
                        <button type="button" className="btn danger sm" onClick={() => void onResolve(attempt.AttemptID, "deny")}>
                            拒绝
                        </button>
                    </div>
                </div>
            ) : null}

            <div className="insp-rows">
                <div className="insp-row">
                    <span className="insp-row-k">任务编号</span>
                    <button type="button" className="row-id-btn" onClick={() => onCopy(attempt.JobID, "已复制任务编号")}>
                        <span>{formatShortId(attempt.JobID)}</span>
                        <Copy size={10} />
                    </button>
                </div>
                <div className="insp-row">
                    <span className="insp-row-k">更新时间</span>
                    <span className="insp-row-v">{formatFriendlyTime(attempt.UpdatedAt) || "—"}</span>
                </div>
                <div className="insp-row">
                    <span className="insp-row-k">耗时 / 上限</span>
                    <span className="insp-row-v">{duration ? duration : attempt.TimeoutSec ? `上限 ${attempt.TimeoutSec}s` : "—"}</span>
                </div>
                <div className="insp-row">
                    <span className="insp-row-k">云端回执</span>
                    <span className={`tag ${attempt.Acked ? "ok" : ""}`}>{attempt.Acked ? "已同步送达" : isRunning ? "执行中" : "待核对回传"}</span>
                </div>
            </div>

            {isRunning && (attempt.ProgressPct ?? 0) > 0 ? (
                <div className="insp-section">
                    <div className="row" style={{ justifyContent: "space-between" }}>
                        <span className="insp-label">{attempt.ProgressMessage || "正在处理…"}</span>
                        <span className="control-hint mono">{attempt.ProgressPct}%</span>
                    </div>
                    <div className="mini-progress lg">
                        <div className="mini-progress-fill" style={{ width: `${attempt.ProgressPct}%` }} />
                    </div>
                </div>
            ) : null}

            {attempt.ErrorMessage ? (
                <div className="soft-banner danger">
                    <AlertTriangle size={14} />
                    <span>{attempt.ErrorMessage}</span>
                </div>
            ) : null}

            {attempt.OutputTail ? (
                <div className="insp-section">
                    <div className="row" style={{ justifyContent: "space-between" }}>
                        <span className="insp-label">执行输出日志</span>
                        <button type="button" className="btn ghost sm" onClick={() => onCopy(attempt.OutputTail || "", "已复制输出日志")}>
                            <Copy size={11} />
                            <span>复制</span>
                        </button>
                    </div>
                    <pre className="console-box">{attempt.OutputTail}</pre>
                    {attempt.Truncated ? <span className="control-hint">输出较长，此处仅显示尾部日志。</span> : null}
                </div>
            ) : null}

            {resultObj ? (
                <div className="insp-section">
                    <div className="row" style={{ justifyContent: "space-between" }}>
                        <span className="insp-label">执行结果摘要</span>
                        <button type="button" className="btn ghost sm" onClick={() => onCopy(JSON.stringify(resultObj, null, 2), "已复制结果 JSON")}>
                            <Copy size={11} />
                            <span>复制 JSON</span>
                        </button>
                    </div>
                    <div className="insp-rows">
                        {Object.entries(resultObj).map(([k, v]) => {
                            const formatted = formatResultEntry(k, v, resultObj);
                            if (!formatted) return null;
                            return (
                                <div key={k} className="insp-row">
                                    <span className="insp-row-k">{formatted.label}</span>
                                    <span className="insp-row-v">{formatted.text}</span>
                                </div>
                            );
                        })}
                    </div>
                </div>
            ) : null}

            {argsObj ? (
                <div className="insp-section">
                    <span className="insp-label">任务参数</span>
                    <pre className="pre">{JSON.stringify(argsObj, null, 2)}</pre>
                </div>
            ) : null}
        </aside>
    );
}
