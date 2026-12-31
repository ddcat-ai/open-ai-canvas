import { CanvasWorkspaceAssetPanel } from "./canvas-workspace-asset-panel";
import { CanvasWorkspaceHistoryPanel } from "./canvas-workspace-history-panel";
import type { InsertAssetPayload } from "./asset-picker-modal";
import { useCallback, useDeferredValue, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent, type PointerEvent } from "react";
import { Button } from "antd";
import { Clapperboard, PanelLeft, PanelLeftOpen, ListChecks, History, PersonStanding, createLucideIcon, type LucideIcon } from "lucide-react";
import { BrandLogo } from "@/components/brand/brand-logo";
import { CanvasWorkspaceActions, type WorkspaceActions, type WorkspaceTab } from "./canvas-workspace-actions";
import { searchCanvasNodes } from "@/lib/canvas/canvas-node-search";
import { CANVAS_WHEEL_POPUP_SELECTOR } from "@/lib/canvas/canvas-wheel-intent";
import { useEffectiveConfig } from "@/stores/use-config-store";
import { useGlobalAgentStore } from "@/stores/use-global-agent-store";
import { canvasDockStyle } from "@/lib/canvas/canvas-aceternity-style";
import { canvasThemes } from "@/lib/canvas-theme";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import type { CanvasNodeData } from "@/types/canvas";
import type { GenerationTask } from "@/services/api/task-center";
import { useCanvasWorkspaceTasks } from "@/pages/canvas/use-canvas-workspace-tasks";
import { CanvasWorkspaceNodeListPanel } from "./canvas-workspace-node-list-panel";
import { CanvasWorkspaceTaskPanel } from "./canvas-workspace-task-panel";
import { scopedLocalStorage } from "@/lib/user-scope";
import "./canvas-workspace-panel.css";
import "./canvas-workspace-rail.css";
import { Link } from "react-router";
import { workspacePath } from "@/lib/workspace-routes";

export const CANVAS_WORKSPACE_PANEL_WIDTH_KEY = "open-ai-canvas:workspace-panel-width";
export const CANVAS_WORKSPACE_PANEL_DEFAULT_WIDTH = 320;
export const CANVAS_WORKSPACE_PANEL_MAX_WIDTH = 380;
export const CANVAS_WORKSPACE_PANEL_VIEWPORT_RESERVE = 48;
export const CANVAS_WORKSPACE_PANEL_RAIL_WIDTH = 56;
const CANVAS_WORKSPACE_PANEL_KEYBOARD_STEP = 16;

const NodeStack = createLucideIcon("NodeStack", [
    ["path", { d: "M3 7.6 11.4 3a1.3 1.3 0 0 1 1.2 0L21 7.6q1 .6 0 1.2l-8.4 4.5a1.3 1.3 0 0 1-1.2 0L3 8.8q-1-.6 0-1.2ZM7.8 11.5 3 14.3q-1 .6 0 1.2l8.4 4.6a1.3 1.3 0 0 0 1.2 0l8.4-4.6q1-.6 0-1.2l-4.8-2.8", key: "sheets" }],
]);
const AssetFolder = createLucideIcon("AssetFolder", [["path", { d: "M3 10V7.5a3 3 0 0 1 3-3h7l2 1.6h2a3 3 0 0 1 3 3v2.5M4.5 8h5l3 3h7a2 2 0 0 1 2 2v5a2.5 2.5 0 0 1-2.5 2.5H5A2.5 2.5 0 0 1 2.5 18v-8a2 2 0 0 1 2-2Z", key: "folder" }]]);
const MaterialShapes = createLucideIcon("MaterialShapes", [
    ["rect", { x: "13.5", y: "3", width: "6.5", height: "6.5", rx: "1.5", transform: "rotate(16 16.75 6.25)", key: "frame" }],
    ["path", { d: "M4 6 10 11 2.8 13Z", key: "play" }],
    ["circle", { cx: "14", cy: "17.6", r: "3.2", key: "disc" }],
]);
const AddNode = createLucideIcon("AddNode", [
    ["path", { d: "M5 16V8m0 8c0-6 5-10 11-10", key: "links" }],
    ["circle", { cx: "5", cy: "6", r: "2.25", key: "start" }],
    ["circle", { cx: "18", cy: "6", r: "2.25", key: "end" }],
    ["rect", { x: "2.75", y: "16", width: "4.5", height: "4.5", rx: "1.3", key: "node" }],
    ["path", { d: "m12 13 9 2.5-4 1.8-2 4.2Z", key: "pointer" }],
]);
const ToolTray = createLucideIcon("ToolTray", [["path", { d: "M2 11h20v6c0 2-1.6 3.5-3.5 3.5h-13C3.6 20.5 2 19 2 17ZM5 11V5l2-2 2 2v6m4 0V4h5a2 2 0 0 1 2 2v5m-7-4h3", key: "tools" }]]);
const workspaceEntries: { id: WorkspaceTab | "editor"; label: string; icon: LucideIcon; group?: boolean }[] = [
    { id: "nodes", label: "节点列表", icon: NodeStack },
    { id: "assets", label: "素材广场", icon: MaterialShapes },
    { id: "library", label: "资产库", icon: AssetFolder },
    { id: "create", label: "添加节点", icon: AddNode, group: true },
    { id: "commands", label: "全部功能", icon: ToolTray },
    { id: "director", label: "导演台", icon: PersonStanding },
    { id: "editor", label: "编辑器", icon: Clapperboard },
    { id: "tasks", label: "任务", icon: ListChecks, group: true },
    { id: "history", label: "历史", icon: History },
];

function useWorkspacePreview() {
    const [preview, setPreview] = useState<WorkspaceTab | null>(null);
    const pending = useRef<number | undefined>(undefined);
    const clearPending = useCallback(() => {
        if (pending.current !== undefined) window.clearTimeout(pending.current);
        pending.current = undefined;
    }, []);
    const dismiss = useCallback(() => {
        clearPending();
        setPreview(null);
    }, [clearPending]);
    const schedule = (next: WorkspaceTab | null, delay: number) => {
        clearPending();
        if (next === preview) return;
        pending.current = window.setTimeout(() => {
            pending.current = undefined;
            setPreview(next);
        }, delay);
    };
    useEffect(() => {
        const compact = window.matchMedia?.("(max-width: 767px)");
        compact?.addEventListener?.("change", dismiss);
        window.addEventListener("blur", dismiss);
        return () => {
            clearPending();
            compact?.removeEventListener?.("change", dismiss);
            window.removeEventListener("blur", dismiss);
        };
    }, [clearPending, dismiss]);
    useEffect(() => {
        if (!preview) return;
        const escape = (e: globalThis.KeyboardEvent) => {
            if (e.key !== "Escape" || e.defaultPrevented || e.isComposing) return;
            if (e.target instanceof Element && e.target.closest(CANVAS_WHEEL_POPUP_SELECTOR)) return;
            e.stopPropagation();
            dismiss();
        };
        document.addEventListener("keydown", escape);
        return () => document.removeEventListener("keydown", escape);
    }, [preview, dismiss]);
    return { preview, schedule, dismiss, clearPending };
}

/** 视口允许的上限：min(380, 视口宽 − 左侧 Agent 占位 − 48)。 */
export function resolveCanvasWorkspacePanelMaxWidth(viewportWidth: number, leftInset = 0) {
    return Math.max(0, Math.min(CANVAS_WORKSPACE_PANEL_MAX_WIDTH, Math.round(viewportWidth) - Math.max(0, Math.round(leftInset)) - CANVAS_WORKSPACE_PANEL_VIEWPORT_RESERVE));
}

/**
 * 抽屉宽度公式：上限 n=min(380, 视口−左占位−48)，下界 min(320,n)；
 * 因此默认展开 320，桌面可拖到 380，窄窗上下界一起收缩并保留 48 余量。
 */
export function clampCanvasWorkspacePanelWidth(value: number, viewportWidth: number, leftInset = 0) {
    const limit = resolveCanvasWorkspacePanelMaxWidth(viewportWidth, leftInset);
    const lower = Math.min(CANVAS_WORKSPACE_PANEL_DEFAULT_WIDTH, limit);
    const requested = Number.isFinite(value) ? Math.round(value) : CANVAS_WORKSPACE_PANEL_DEFAULT_WIDTH;
    return Math.max(lower, Math.min(limit, requested));
}

/** 用户偏好只保存桌面 320–380 的意图宽度；窄窗显示另由视口钳制，不回写偏好。 */
export function normalizeCanvasWorkspacePanelPreferredWidth(value: number) {
    const requested = Number.isFinite(value) ? Math.round(value) : CANVAS_WORKSPACE_PANEL_DEFAULT_WIDTH;
    return Math.max(CANVAS_WORKSPACE_PANEL_DEFAULT_WIDTH, Math.min(CANVAS_WORKSPACE_PANEL_MAX_WIDTH, requested));
}

export function readCanvasWorkspacePanelPreferredWidth() {
    const raw = Number(scopedLocalStorage.getItem(CANVAS_WORKSPACE_PANEL_WIDTH_KEY));
    return normalizeCanvasWorkspacePanelPreferredWidth(Number.isFinite(raw) && raw > 0 ? raw : CANVAS_WORKSPACE_PANEL_DEFAULT_WIDTH);
}

export function readCanvasWorkspacePanelWidth(viewportWidth = typeof window === "undefined" ? 1200 : window.innerWidth, leftInset = 0) {
    return clampCanvasWorkspacePanelWidth(readCanvasWorkspacePanelPreferredWidth(), viewportWidth, leftInset);
}

export function persistCanvasWorkspacePanelWidth(width: number) {
    scopedLocalStorage.setItem(CANVAS_WORKSPACE_PANEL_WIDTH_KEY, String(Math.round(width)));
}

export function CanvasWorkspacePanel({
    projectId,
    nodes,
    selectedNodeIds,
    onClose,
    open,
    onOpen,
    onInsertAssets,
    onFocus,
    onAssets,
    onProjectAssets,
    onOpenCharacters,
    actions,
    onCancelTask,
    leftInset = 0,
}: {
    projectId: string;
    nodes: CanvasNodeData[];
    selectedNodeIds: Set<string>;
    onClose: () => void;
    open: boolean;
    onOpen: () => void;
    onInsertAssets: (payloads: InsertAssetPayload[]) => Promise<unknown>;
    onFocus: (id: string) => void;
    onAssets: () => void;
    onProjectAssets?: () => void;
    onOpenCharacters?: () => void;
    actions?: WorkspaceActions;
    onCancelTask: (task: GenerationTask) => void;
    /** 左侧停靠 Agent 的占位宽度；与目标 Drawer 公式的 t 一致，正常为 0。 */
    leftInset?: number;
}) {
    const [pinned, setPinned] = useState<WorkspaceTab>("nodes");
    const { preview, schedule, dismiss, clearPending } = useWorkspacePreview();
    const tab = preview ?? pinned;
    const visible = open || preview !== null;
    const colorTheme = useActiveTheme();
    const theme = canvasThemes[colorTheme];
    const [query, setQuery] = useState("");
    const history = tab === "history";
    const deferredQuery = useDeferredValue(query);
    const config = useEffectiveConfig();
    const results = useMemo(() => (visible && tab === "nodes" && deferredQuery.trim() ? searchCanvasNodes(nodes, deferredQuery, nodes.length, config) : []), [visible, tab, nodes, deferredQuery, config]);
    const toggleRef = useRef<HTMLButtonElement>(null);
    const rootRef = useRef<HTMLDivElement>(null);
    const dragRef = useRef<{ pointerId: number; startX: number; startPreferred: number; currentPreferred: number } | null>(null);
    const [preferredWidth, setPreferredWidth] = useState(() => readCanvasWorkspacePanelPreferredWidth());
    const [effectiveWidth, setEffectiveWidth] = useState(() => (typeof window === "undefined" ? 1200 : window.innerWidth));
    const [liveWidth, setLiveWidth] = useState<number | null>(null);
    const [resizing, setResizing] = useState(false);
    const layoutInset = CANVAS_WORKSPACE_PANEL_RAIL_WIDTH + Math.max(0, leftInset);
    // 停靠栏可能在拖动途中改变可用宽度，始终以最新测量值限制显示，不改写偏好。
    const displayWidth = clampCanvasWorkspacePanelWidth(liveWidth ?? preferredWidth, effectiveWidth, layoutInset);

    // 仅在左侧抽屉可见时为其留位。用最小宽度避免左右两个 ResizeObserver 互相挤压。
    useLayoutEffect(() => {
        if (!visible) return;
        useGlobalAgentStore.setState({ canvasWorkspaceMinWidth: layoutInset + CANVAS_WORKSPACE_PANEL_DEFAULT_WIDTH + CANVAS_WORKSPACE_PANEL_VIEWPORT_RESERVE });
        return () => useGlobalAgentStore.setState({ canvasWorkspaceMinWidth: 0 });
    }, [layoutInset, visible]);

    const cancelResize = useCallback(() => {
        dragRef.current = null;
        setLiveWidth(null);
        setResizing(false);
    }, []);
    const cancelResizeFromEvent = (event?: PointerEvent<HTMLDivElement>) => {
        const drag = dragRef.current;
        if (drag && event && Number.isFinite(event.pointerId) && drag.pointerId !== event.pointerId) return;
        cancelResize();
    };

    // main#canvas-main 的实际宽度决定左面板可用宽；停靠 Agent / 其它栏变化时同步收紧。
    useLayoutEffect(() => {
        const workspace = rootRef.current?.closest<HTMLElement>("main#canvas-main") ?? rootRef.current?.closest<HTMLElement>(".canvas-main-with-workspace");
        const measure = () => setEffectiveWidth(workspace?.clientWidth || window.innerWidth);
        const observer = new ResizeObserver(measure);
        if (workspace) observer.observe(workspace);
        measure();
        window.addEventListener("resize", measure);
        return () => {
            observer.disconnect();
            window.removeEventListener("resize", measure);
        };
    }, []);

    // 网格列、抽屉壳与画布偏移共用同一个宽度。
    useLayoutEffect(() => {
        const workspace = rootRef.current?.closest<HTMLElement>(".canvas-main-with-workspace");
        if (!workspace) return;
        workspace.style.setProperty("--canvas-workspace-open-width", `calc(var(--canvas-workspace-rail-width, 56px) + ${displayWidth}px)`);
        return () => {
            workspace.style.removeProperty("--canvas-workspace-open-width");
        };
    }, [displayWidth]);

    useEffect(() => {
        if (!open) {
            dragRef.current = null;
            setLiveWidth(null);
            setResizing(false);
        }
    }, [open]);

    // 外部松开指针也要提交，失焦或取消时放弃预览。
    useEffect(() => {
        if (!resizing) return;
        const finishOutside = (event: PointerEvent | Event) => {
            const drag = dragRef.current;
            if (!drag) return;
            if (event.type !== "blur" && "pointerId" in event && Number.isFinite((event as PointerEvent).pointerId) && drag.pointerId !== (event as PointerEvent).pointerId) return;
            if (event.type === "pointerup") {
                setPreferredWidth(drag.currentPreferred);
                persistCanvasWorkspacePanelWidth(drag.currentPreferred);
            }
            cancelResize();
        };
        window.addEventListener("blur", finishOutside);
        window.addEventListener("pointerup", finishOutside);
        window.addEventListener("pointercancel", finishOutside);
        return () => {
            window.removeEventListener("blur", finishOutside);
            window.removeEventListener("pointerup", finishOutside);
            window.removeEventListener("pointercancel", finishOutside);
        };
    }, [cancelResize, resizing]);

    // 卸载时丢弃半途拖拽，不改写已持久化的桌面偏好。
    useEffect(
        () => () => {
            dragRef.current = null;
        },
        [],
    );

    const commitPreferredWidth = useCallback((width: number) => {
        const next = normalizeCanvasWorkspacePanelPreferredWidth(width);
        setPreferredWidth(next);
        setLiveWidth(null);
        persistCanvasWorkspacePanelWidth(next);
    }, []);

    const beginResize = (event: PointerEvent<HTMLDivElement>) => {
        if (!open || event.button !== 0 || dragRef.current) return;
        event.preventDefault();
        event.stopPropagation();
        try {
            event.currentTarget.setPointerCapture(event.pointerId);
        } catch {
            // 合成事件或已释放指针时仍保留键盘/后续 move 路径。
        }
        dragRef.current = { pointerId: event.pointerId, startX: event.clientX, startPreferred: preferredWidth, currentPreferred: preferredWidth };
        setResizing(true);
    };
    const moveResize = (event: PointerEvent<HTMLDivElement>) => {
        const drag = dragRef.current;
        if (!drag || drag.pointerId !== event.pointerId) return;
        // 记录 320–380 的偏好意图；当前视口只决定显示宽度。
        const nextPreferred = normalizeCanvasWorkspacePanelPreferredWidth(drag.startPreferred + event.clientX - drag.startX);
        drag.currentPreferred = nextPreferred;
        setLiveWidth(nextPreferred);
    };
    const endResize = (event: PointerEvent<HTMLDivElement>) => {
        const drag = dragRef.current;
        if (!drag || drag.pointerId !== event.pointerId) return;
        dragRef.current = null;
        setPreferredWidth(drag.currentPreferred);
        setLiveWidth(null);
        setResizing(false);
        persistCanvasWorkspacePanelWidth(drag.currentPreferred);
        try {
            event.currentTarget.releasePointerCapture(event.pointerId);
        } catch {
            // 浏览器可能已自动释放。
        }
    };
    const resizeWithKeyboard = (event: KeyboardEvent<HTMLDivElement>) => {
        if (!open) return;
        const step = event.shiftKey ? CANVAS_WORKSPACE_PANEL_KEYBOARD_STEP * 4 : CANVAS_WORKSPACE_PANEL_KEYBOARD_STEP;
        let next = preferredWidth;
        if (event.key === "ArrowLeft") next -= step;
        else if (event.key === "ArrowRight") next += step;
        else if (event.key === "Home") next = CANVAS_WORKSPACE_PANEL_DEFAULT_WIDTH;
        else if (event.key === "End") next = CANVAS_WORKSPACE_PANEL_MAX_WIDTH;
        else return;
        event.preventDefault();
        event.stopPropagation();
        commitPreferredWidth(next);
    };
    const closePanel = () => {
        const trigger = rootRef.current?.querySelector<HTMLButtonElement>(`[data-workspace-tab="${tab}"]`);
        dismiss();
        if (!preview && open) onClose();
        (trigger ?? toggleRef.current)?.focus({ preventScroll: true });
    };
    const pinTab = (id: WorkspaceTab) => {
        dismiss();
        setPinned(id);
        if (!open) onOpen();
    };
    const run = (callback: () => void) => {
        dismiss();
        onClose();
        callback();
    };
    const markPointer = (event: PointerEvent<HTMLElement>) => {
        event.currentTarget.dataset.inputModality = "pointer";
    };
    const markKeyboard = (event: KeyboardEvent<HTMLElement>) => {
        if (event.key === "Tab" || event.key === "Enter" || event.key === " ") event.currentTarget.dataset.inputModality = "keyboard";
    };
    const tasks = useCanvasWorkspaceTasks(projectId, visible && (tab === "tasks" || history));
    const entries = workspaceEntries.filter(({ id }) => {
        if (id === "nodes" || id === "assets" || id === "tasks" || id === "history") return true;
        if (!actions) return false;
        return id !== "director" || actions.commands.some((command) => command.id === "previs");
    });
    const content = (
        <div className="canvas-workspace-panel relative flex h-full min-h-0 flex-col text-foreground" data-canvas-wheel-scroll>
            <button className="canvas-workspace-close" type="button" aria-label="关闭工作区" onClick={closePanel}>
                <PanelLeft className="size-3.5" aria-hidden />
            </button>
            {tab === "nodes" && <CanvasWorkspaceNodeListPanel nodes={nodes} config={config} results={results} query={query} deferredQuery={deferredQuery} selectedNodeIds={selectedNodeIds} onQueryChange={setQuery} onFocus={onFocus} />}
            {tab === "assets" && <CanvasWorkspaceAssetPanel onInsert={onInsertAssets} onManage={onAssets} onProjectAssets={onProjectAssets} onOpenCharacters={onOpenCharacters} />}
            {actions && tab !== "assets" && tab !== "nodes" && tab !== "tasks" && tab !== "history" && (
                <CanvasWorkspaceActions tab={tab} title={entries.find((entry) => entry.id === tab)?.label ?? ""} actions={actions} nodes={nodes} onAssets={onAssets} onProjectAssets={onProjectAssets} onFocus={onFocus} onTab={pinTab} onRun={run} />
            )}
            {(tab === "tasks" || history) && (
                <>
                    {tasks.error ? (
                        <div role="alert" className="p-4">
                            任务加载失败。<Button onClick={() => void tasks.refetch()}>重试</Button>
                        </div>
                    ) : tasks.loading ? (
                        <p className="p-4">正在加载任务…</p>
                    ) : history ? (
                        <CanvasWorkspaceHistoryPanel tasks={tasks.allTasks} refreshing={tasks.refreshing} onRefresh={() => void tasks.refetch()} onCancelTask={onCancelTask} />
                    ) : (
                        <CanvasWorkspaceTaskPanel
                            tasks={history ? tasks.allTasks : tasks.tasks.filter((t) => t.status === "queued" || t.status === "running")}
                            refreshing={tasks.refreshing}
                            onRefresh={() => void tasks.refetch()}
                            onCancelTask={onCancelTask}
                        />
                    )}
                </>
            )}
        </div>
    );
    return (
        <div
            ref={rootRef}
            className={`canvas-workspace-corner${visible ? " is-expanded" : ""}`}
            data-preview={preview ?? undefined}
            data-pinned={open ? pinned : undefined}
            style={
                {
                    ...canvasDockStyle(theme),
                    background: undefined,
                    boxShadow: undefined,
                    "--canvas-workspace-base": colorTheme === "dark" ? "var(--canvas-rail-surface, #111111)" : theme.node.panel,
                    "--canvas-workspace-outline": theme.toolbar.border,
                    "--canvas-workspace-panel-bg": theme.node.panel,
                    "--canvas-workspace-ink": theme.node.text,
                } as CSSProperties
            }
            data-canvas-no-zoom
            data-resizing={resizing ? "true" : undefined}
            onWheel={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onPointerLeave={() => schedule(null, 140)}
            onPointerEnter={clearPending}
        >
            <div
                className="canvas-workspace-shell"
                onKeyDown={(event) => {
                    // 预览弹窗通过 Portal 挂在外部，Esc 仍会沿 React 树冒泡到这里。
                    if (!event.currentTarget.contains(event.target as Node)) return;
                    if (visible && event.key === "Escape" && !event.defaultPrevented && !event.nativeEvent.isComposing) {
                        event.stopPropagation();
                        event.preventDefault();
                        closePanel();
                    }
                }}
            >
                <nav className="canvas-workspace-rail" aria-label="画布工作区菜单" data-canvas-wheel-scroll>
                    <Link to={workspacePath("/")} className="canvas-workspace-rail-home" aria-label="工作区入口" title="工作区入口" onPointerEnter={dismiss}>
                        <BrandLogo
                            className="size-6"
                            fallback={
                                <svg width="22" height="18" viewBox="0 0 22 18" aria-hidden fill="currentColor">
                                    <path d="M6 1h13.5A2.5 2.5 0 0 1 22 3.5V12h-2V4a1 1 0 0 0-1-1H6Z" />
                                    <path fillRule="evenodd" d="M0 7a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H2a2 2 0 0 1-2-2Zm7 1v6l5-3Z" />
                                </svg>
                            }
                        />
                    </Link>
                    <div className="canvas-workspace-rail-items">
                        {entries.map(({ id, label, icon: Icon, group }) => (
                            <button
                                key={id}
                                type="button"
                                className="canvas-workspace-rail-button"
                                data-workspace-tab={id}
                                data-group-start={group || undefined}
                                aria-haspopup={id === "editor" ? "dialog" : undefined}
                                aria-pressed={id === "editor" ? undefined : open && pinned === id}
                                aria-expanded={id === "editor" ? undefined : visible && tab === id}
                                aria-controls={visible && tab === id ? "canvas-workspace-details" : undefined}
                                onPointerEnter={(event) => {
                                    if (event.pointerType !== "mouse" || event.buttons || resizing || !window.matchMedia?.("(min-width: 768px)").matches) return;
                                    if (open && rootRef.current?.querySelector("aside :is(input, textarea, select, [contenteditable='true']):focus")) return;
                                    schedule(id === "editor" || (open && id === pinned) ? null : id, 85);
                                }}
                                onPointerLeave={clearPending}
                                onPointerDown={markPointer}
                                onKeyDown={markKeyboard}
                                onClick={() => {
                                    if (id === "editor") {
                                        dismiss();
                                        actions?.openEditor();
                                    } else if (open && pinned === id) {
                                        dismiss();
                                        onClose();
                                    } else pinTab(id);
                                }}
                            >
                                <Icon />
                                <span>{label}</span>
                            </button>
                        ))}
                    </div>
                    <button
                        ref={toggleRef}
                        className="canvas-workspace-rail-button canvas-workspace-rail-toggle"
                        type="button"
                        onClick={() => pinTab(pinned)}
                        onPointerEnter={dismiss}
                        onPointerDown={markPointer}
                        onKeyDown={markKeyboard}
                        aria-expanded={open}
                        aria-controls={open ? "canvas-workspace-details" : undefined}
                        aria-label={open ? "折叠面板" : "展开面板"}
                        title={open ? "收起面板，扩大画布" : "展开工作区面板"}
                    >
                        <PanelLeftOpen />
                    </button>
                </nav>
                {visible ? (
                    <aside
                        id="canvas-workspace-details"
                        className="min-h-0 min-w-0 flex-1"
                        aria-label="画布工作区"
                        onPointerEnter={clearPending}
                        onClickCapture={(event) => {
                            if (preview && (event.target as Element).closest("button:not(.canvas-workspace-close), input, select, [role='option']")) pinTab(tab);
                        }}
                        onFocusCapture={(event) => {
                            if (preview && event.target.matches("input, textarea, select, [contenteditable='true']")) pinTab(tab);
                        }}
                    >
                        {content}
                    </aside>
                ) : null}
            </div>
            {open ? (
                <div
                    className="canvas-workspace-resize"
                    role="separator"
                    aria-orientation="vertical"
                    aria-label="调整工作区宽度"
                    aria-valuemin={Math.min(CANVAS_WORKSPACE_PANEL_DEFAULT_WIDTH, resolveCanvasWorkspacePanelMaxWidth(effectiveWidth, layoutInset))}
                    aria-valuemax={resolveCanvasWorkspacePanelMaxWidth(effectiveWidth, layoutInset)}
                    aria-valuenow={displayWidth}
                    tabIndex={0}
                    data-dragging={resizing ? "true" : undefined}
                    style={{ left: `calc(var(--canvas-workspace-rail-width, 56px) + ${displayWidth}px)` }}
                    onPointerDown={beginResize}
                    onPointerMove={moveResize}
                    onPointerUp={endResize}
                    onPointerCancel={cancelResizeFromEvent}
                    onLostPointerCapture={cancelResizeFromEvent}
                    onKeyDown={resizeWithKeyboard}
                />
            ) : null}
        </div>
    );
}
