import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { skipToken, useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, Copy, Ellipsis, Library, List, PanelsLeftBottom, Pencil, Plus, Redo2, Save, Search, Trash2, Undo2, Upload, X } from "lucide-react";
import { AnimatePresence } from "motion/react";
import { CanvasViewPopover } from "@/components/canvas/canvas-view-popover";
import { listRemoteCanvasProjectsPage } from "@/services/api/user-data";
import { useCanvasStore } from "@/stores/canvas/use-canvas-store";
import { useUserStore } from "@/stores/use-user-store";
import type { CanvasProjectView } from "./canvas-project-top-bar";
import "./canvas-project-tabs.css";

export type CanvasProjectTabsProps = {
    scope: string;
    activeId: string;
    ready: boolean;
    view: CanvasProjectView;
    onViewChange: (view: CanvasProjectView) => void;
    title: string;
    titleDraft: string;
    isTitleEditing: boolean;
    onTitleDraftChange: (value: string) => void;
    onStartTitleEditing: () => void;
    onFinishTitleEditing: () => void;
    onCancelTitleEditing: () => void;
    canUndo: boolean;
    canRedo: boolean;
    onCreateProject: () => Promise<boolean>;
    onNavigate: (action: { type: "switch"; id: string } | { type: "library" | "copy" }) => Promise<boolean>;
    onDeleteProject: () => void;
    onSave: () => void;
    onImportImage: () => void;
    onUndo: () => void;
    onRedo: () => void;
    onOpenSearch: () => void;
};

type Row = { id: string; title: string };

function CanvasTabIcon() {
    return (
        <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeLinecap="round" aria-hidden="true">
            <rect x="2.5" y="2.5" width="11" height="11" rx="2" />
            <path d="M8 3v1.5M8 6v4M8 11.5V13M3 8h1.5M6 8h4M11.5 8H13" />
        </svg>
    );
}

function ProjectList({
    activeId,
    title,
    scope,
    onActivate,
    onMore,
    onLibrary,
}: Pick<CanvasProjectTabsProps, "activeId" | "title" | "scope"> & {
    onActivate: (id: string) => void;
    onMore: () => void;
    onLibrary: () => void;
}) {
    const userId = useUserStore((s) => s.user?.id);
    const ready = useUserStore((s) => s.hydrated);
    const local = useCanvasStore((s) => (!userId && ready && s.hydrated ? s.projects : undefined));
    const library = useInfiniteQuery({
        queryKey: ["canvas-library", userId, "all", "updated", "", scope],
        queryFn: ({ pageParam, signal }) => listRemoteCanvasProjectsPage({ page: pageParam, pageSize: 40, projectId: "all", sort: "updated", signal }),
        initialPageParam: 1,
        getNextPageParam: (page) => (page.hasMore ? page.page + 1 : undefined),
        enabled: Boolean(userId && ready),
        staleTime: 30_000,
        refetchOnWindowFocus: false,
    });
    const rows = new Map<string, Row>([[activeId, { id: activeId, title }]]);
    for (const row of (userId && ready ? library.data?.pages.flatMap((page) => page.projects) : local) ?? []) {
        if (row.id && !rows.has(row.id)) rows.set(row.id, row);
    }
    return (
        <>
            <header>全部画布</header>
            <div className="canvas-project-list-scroll">
                {[...rows.values()].map((row) => (
                    <div key={row.id} data-active={row.id === activeId} className="canvas-project-list-row">
                        <button type="button" title={row.title} aria-current={row.id === activeId || undefined} onClick={() => onActivate(row.id)}>
                            <CanvasTabIcon />
                            <span>{row.title || "未命名画布"}</span>
                        </button>
                        {row.id === activeId && (
                            <button type="button" aria-label="当前画布操作" onClick={onMore}>
                                <Ellipsis size={16} aria-hidden />
                            </button>
                        )}
                    </div>
                ))}
                {library.isFetching && <div role="status">正在加载画布…</div>}
                {library.isError ? (
                    <button type="button" onClick={() => void (library.isFetchNextPageError ? library.fetchNextPage() : library.refetch())}>
                        加载失败，重试
                    </button>
                ) : (
                    library.hasNextPage && (
                        <button type="button" disabled={library.isFetching} onClick={() => void library.fetchNextPage()}>
                            加载更多
                        </button>
                    )
                )}
            </div>
            <button type="button" onClick={onLibrary}>
                <Library size={16} aria-hidden />
                打开画布库
            </button>
        </>
    );
}

function useTabOverflow(activeId: string, count: number) {
    const strip = useRef<HTMLDivElement>(null);
    const [overflow, setOverflow] = useState({ left: false, right: false, controls: false });
    useLayoutEffect(() => {
        const el = strip.current;
        if (!el) return;
        let frame = 0;
        const measure = () => {
            const remaining = el.scrollWidth - el.clientWidth - el.scrollLeft;
            const left = el.scrollLeft > 1;
            const right = remaining > 1;
            // 两侧翻页按钮预留自己的宽度。以外层全宽判断，避免按钮使列表在临界宽度反复收放。
            const available = el.parentElement?.clientWidth ?? el.clientWidth;
            const controls = available >= 188 && el.scrollWidth > available + 1;
            setOverflow((prev) => (prev.left === left && prev.right === right && prev.controls === controls ? prev : { left, right, controls }));
        };
        const reveal = () => {
            const tab = el.querySelector<HTMLElement>('[data-active="true"]');
            if (tab) {
                const x = tab.getBoundingClientRect().left - el.getBoundingClientRect().left;
                el.scrollLeft += Math.min(0, x) + Math.max(0, x + tab.offsetWidth - el.clientWidth);
            }
            measure();
        };
        const scroll = () => {
            cancelAnimationFrame(frame);
            frame = requestAnimationFrame(measure);
        };
        const wheel = (event: WheelEvent) => {
            if (event.ctrlKey || event.metaKey || event.shiftKey || event.deltaX || !event.deltaY || el.scrollWidth <= el.clientWidth) return;
            event.preventDefault();
            const unit = event.deltaMode === 1 ? 20 : event.deltaMode === 2 ? el.clientWidth : 1;
            el.scrollLeft += event.deltaY * unit;
        };
        reveal();
        const observer = new ResizeObserver(reveal);
        observer.observe(el);
        el.addEventListener("scroll", scroll, { passive: true });
        el.addEventListener("wheel", wheel, { passive: false });
        return () => {
            cancelAnimationFrame(frame);
            observer.disconnect();
            el.removeEventListener("scroll", scroll);
            el.removeEventListener("wheel", wheel);
        };
    }, [activeId, count]);
    const shift = (direction: number) => {
        const el = strip.current;
        if (el) el.scrollBy({ left: direction * Math.max(28, el.clientWidth * 0.75), behavior: window.matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
    };
    return { strip, shift, ...overflow };
}

export function CanvasProjectTabs(props: CanvasProjectTabsProps) {
    const { activeId, scope, ready, title } = props;
    const client = useQueryClient();
    // 页签只记本次工作区打开过的 ID，标题始终从当前用户的画布或草稿取。
    const key = useMemo(() => ["canvas-open-tabs", scope], [scope]);
    const { data: opened = [] } = useQuery<string[]>({ queryKey: key, queryFn: skipToken, initialData: [] });
    const projects = useCanvasStore((state) => state.projects);
    const drafts = useCanvasStore((state) => state.drafts);
    const tabs = useMemo(() => {
        const names = new Map(projects.map((item) => [item.id, item.title]));
        for (const draft of Object.values(drafts)) if (draft.scope === scope) names.set(draft.project.id, draft.project.title);
        names.set(activeId, title);
        return [...new Set([...opened, activeId])].filter((id) => names.has(id)).map((id) => ({ id, title: names.get(id) || "未命名画布" }));
    }, [projects, drafts, scope, activeId, title, opened]);
    useEffect(() => {
        if (!ready) return;
        client.setQueryData<string[]>(key, (ids = []) => (ids.includes(activeId) ? ids : [...ids, activeId]));
    }, [ready, key, client, activeId]);
    const overflow = useTabOverflow(activeId, tabs.length);
    const dialogId = useId();
    const [popup, setPopup] = useState<{ anchor: HTMLButtonElement; mode: "list" | "actions" } | null>(null);
    const [pending, setPending] = useState(false);
    const disabled = pending || !ready;
    const dismiss = () => setPopup(null);
    const toggle = (anchor: HTMLButtonElement, mode: "list" | "actions") => setPopup((old) => (old?.anchor === anchor && old.mode === mode ? null : { anchor, mode }));
    const run = (callback: () => void) => () => {
        dismiss();
        callback();
    };
    const removeTab = (id: string) => {
        client.setQueryData<string[]>(key, (ids = []) => ids.filter((tab) => tab !== id));
    };
    const navigate = async (action: Parameters<CanvasProjectTabsProps["onNavigate"]>[0] | { type: "create" }, closeActive = false) => {
        dismiss();
        if (disabled || (action.type === "switch" && action.id === activeId)) return;
        setPending(true);
        try {
            const navigated = await (action.type === "create" ? props.onCreateProject() : props.onNavigate(action));
            if (navigated && closeActive) removeTab(activeId);
        } finally {
            setPending(false);
        }
    };
    const activate = (id: string) => void navigate({ type: "switch", id });
    const closeActive = () => {
        const index = tabs.findIndex((t) => t.id === activeId);
        const next = tabs[index + 1] ?? tabs[index - 1];
        void navigate(next ? { type: "switch", id: next.id } : { type: "library" }, true);
    };
    const tabKey = (e: KeyboardEvent, index: number) => {
        if (e.nativeEvent.isComposing || e.altKey || e.metaKey || e.ctrlKey) return;
        const next = e.key === "Home" ? 0 : e.key === "End" ? tabs.length - 1 : e.key === "ArrowLeft" ? (index + tabs.length - 1) % tabs.length : e.key === "ArrowRight" ? (index + 1) % tabs.length : null;
        if (next === null) return;
        e.preventDefault();
        e.stopPropagation();
        overflow.strip.current?.querySelectorAll<HTMLButtonElement>('[role="tab"]')[next]?.focus();
    };
    return (
        <div className="canvas-project-tabs" data-canvas-no-zoom aria-busy={pending}>
            <button
                type="button"
                className="canvas-project-tab-list-trigger"
                aria-label="切换项目画布"
                aria-haspopup="dialog"
                aria-expanded={popup?.mode === "list"}
                aria-controls={popup?.mode === "list" ? dialogId : undefined}
                title="切换项目画布"
                disabled={disabled}
                onClick={(e) => toggle(e.currentTarget, "list")}
            >
                <List size={16} strokeWidth={1.5} aria-hidden />
            </button>
            <div className="canvas-project-strip">
                {overflow.controls && (
                    <button type="button" className="canvas-tabs-prev" aria-label="向左滚动画布页签" disabled={!overflow.left} onClick={() => overflow.shift(-1)}>
                        <ChevronLeft size={14} />
                    </button>
                )}
                <div ref={overflow.strip} className="canvas-project-tab-list" role="tablist" aria-label="画布" data-canvas-wheel-scroll>
                    {tabs.map((tab, index) => {
                        const active = tab.id === activeId;
                        return (
                            <div key={tab.id} className="canvas-project-tab" data-active={active}>
                                {active && props.isTitleEditing ? (
                                    <input
                                        autoFocus
                                        aria-label="画布名称"
                                        value={props.titleDraft}
                                        maxLength={120}
                                        onFocus={(e) => e.currentTarget.select()}
                                        onChange={(e) => props.onTitleDraftChange(e.target.value)}
                                        onBlur={props.onFinishTitleEditing}
                                        onKeyDown={(e) => {
                                            e.stopPropagation();
                                            if (e.nativeEvent.isComposing) return;
                                            if (e.key !== "Enter" && e.key !== "Escape") return;
                                            e.preventDefault();
                                            if (e.key === "Enter") e.currentTarget.blur();
                                            else props.onCancelTitleEditing();
                                            requestAnimationFrame(() => overflow.strip.current?.querySelector<HTMLElement>('[aria-selected="true"]')?.focus({ preventScroll: true }));
                                        }}
                                    />
                                ) : (
                                    <>
                                        <button
                                            type="button"
                                            role="tab"
                                            aria-current={active || undefined}
                                            aria-selected={active}
                                            tabIndex={active ? 0 : -1}
                                            disabled={disabled}
                                            title={active ? `${tab.title}，点击修改画布名称` : tab.title}
                                            onKeyDown={(e) => tabKey(e, index)}
                                            onClick={() => (active ? props.onStartTitleEditing() : activate(tab.id))}
                                        >
                                            <CanvasTabIcon />
                                            <span>{tab.title}</span>
                                        </button>
                                        {active ? (
                                            <>
                                                <button type="button" className="canvas-tab-pencil" aria-label="重命名画布" title="重命名画布" disabled={disabled} onClick={props.onStartTitleEditing}>
                                                    <Pencil size={13} aria-hidden />
                                                </button>
                                                <button
                                                    type="button"
                                                    className="canvas-tab-actions"
                                                    aria-label="画布操作菜单"
                                                    title="画布操作菜单"
                                                    disabled={disabled}
                                                    aria-expanded={popup?.mode === "actions"}
                                                    aria-controls={popup?.mode === "actions" ? dialogId : undefined}
                                                    aria-haspopup="dialog"
                                                    onClick={(e) => toggle(e.currentTarget, "actions")}
                                                >
                                                    <Ellipsis size={16} aria-hidden />
                                                </button>
                                            </>
                                        ) : null}
                                        <button
                                            type="button"
                                            className="canvas-tab-close"
                                            aria-label={`关闭页签 ${tab.title}`}
                                            title={active && tabs.length === 1 ? "关闭画布并返回画布库" : "关闭页签"}
                                            disabled={disabled}
                                            onClick={active ? closeActive : () => removeTab(tab.id)}
                                        >
                                            <X size={16} strokeWidth={1.5} aria-hidden />
                                        </button>
                                    </>
                                )}
                            </div>
                        );
                    })}
                </div>
                {overflow.controls && (
                    <button type="button" className="canvas-tabs-next" aria-label="向右滚动画布页签" disabled={!overflow.right} onClick={() => overflow.shift(1)}>
                        <ChevronRight size={14} />
                    </button>
                )}
            </div>
            <button type="button" className="canvas-project-tab-new" aria-label="新建画布" title="新建画布" disabled={disabled} onClick={() => void navigate({ type: "create" })}>
                <Plus size={16} strokeWidth={1.5} aria-hidden />
            </button>
            <AnimatePresence>
                {popup && (
                    <CanvasViewPopover
                        key={popup.mode}
                        id={dialogId}
                        anchor={popup.anchor}
                        label={popup.mode === "list" ? "项目画布" : "画布操作"}
                        placement="below"
                        className="canvas-project-list-popover"
                        width={popup.mode === "list" ? 220 : 180}
                        onClose={dismiss}
                    >
                        {popup.mode === "list" ? (
                            <ProjectList activeId={activeId} title={title} scope={scope} onActivate={activate} onMore={() => toggle(popup.anchor, "actions")} onLibrary={() => void navigate({ type: "library" })} />
                        ) : (
                            <>
                                <button type="button" onClick={run(props.onStartTitleEditing)}>
                                    <Pencil />
                                    重命名画布
                                </button>
                                <button type="button" onClick={() => void navigate({ type: "create" })}>
                                    <Plus />
                                    新建画布
                                </button>
                                <button type="button" onClick={() => void navigate({ type: "copy" })}>
                                    <Copy />
                                    复制画布
                                </button>
                                <button type="button" onClick={run(props.onSave)}>
                                    <Save />
                                    保存
                                </button>
                                <button type="button" onClick={run(props.onOpenSearch)}>
                                    <Search />
                                    搜索节点
                                </button>
                                <button type="button" onClick={run(() => props.onViewChange(props.view === "canvas" ? "assets" : "canvas"))}>
                                    <PanelsLeftBottom />
                                    {props.view === "canvas" ? "切换到资产视图" : "切换到画布视图"}
                                </button>
                                <button type="button" onClick={run(props.onImportImage)}>
                                    <Upload />
                                    导入素材
                                </button>
                                <button type="button" disabled={!props.canUndo} onClick={run(props.onUndo)}>
                                    <Undo2 />
                                    撤销
                                </button>
                                <button type="button" disabled={!props.canRedo} onClick={run(props.onRedo)}>
                                    <Redo2 />
                                    重做
                                </button>
                                <button type="button" disabled={disabled} onClick={closeActive}>
                                    <X />
                                    关闭画布
                                </button>
                                <button type="button" className="is-danger" onClick={run(props.onDeleteProject)}>
                                    <Trash2 />
                                    删除当前画布
                                </button>
                            </>
                        )}
                    </CanvasViewPopover>
                )}
            </AnimatePresence>
        </div>
    );
}
