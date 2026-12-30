import { Fragment, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type MouseEvent, type ReactNode, type RefObject } from "react";
import { Link } from "react-router";
import { useReducedMotion } from "motion/react";
import { AlignLeft, ArrowUp, AudioLines, Check, ChevronUp, Clapperboard, FolderKanban, Image as ImageIcon, Images, LayoutGrid, Palette, Pencil, Plus, Type, Upload, UserRound, Video, Workflow, X, type LucideIcon } from "lucide-react";

import { canvasThemes } from "@/lib/canvas-theme";
import { CanvasCreateMenu, type CanvasCreateCommand } from "@/components/canvas/canvas-create-menu";
import { CanvasFloatingLayer, useCanvasMenuEscape } from "@/components/canvas/canvas-command-menu";
import type { CanvasShortDramaProgress, CanvasShortDramaStepId } from "@/lib/canvas/canvas-short-drama";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

import "./canvas-short-drama-entry.css";

export function CanvasLinkedProjectEmptyState({ projectName, hasChapter, onAddFirstChapter, onOpenAssets, onAddText }: { projectName: string; hasChapter: boolean; onAddFirstChapter: () => void; onOpenAssets: () => void; onAddText: () => void }) {
    const theme = canvasThemes[useActiveTheme()];
    return (
        <div className="pointer-events-none absolute inset-0 z-20 grid place-items-center px-4 pb-16 pt-20">
            <div className="pointer-events-auto w-full max-w-[440px] rounded-lg border p-3 shadow-sm backdrop-blur" data-canvas-no-zoom style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text }}>
                <div className="flex items-center gap-2">
                    <span className="grid size-8 shrink-0 place-items-center rounded-md" style={{ background: theme.toolbar.itemHover, color: theme.node.muted }}>
                        <FolderKanban className="size-4" />
                    </span>
                    <div className="min-w-0">
                        <h2 className="truncate text-sm font-semibold">{projectName}</h2>
                        <p className="mt-0.5 text-[var(--fs-label)]" style={{ color: theme.node.muted }}>
                            项目画布为空
                        </p>
                    </div>
                </div>
                <div className="mt-3 grid grid-cols-3 gap-2">
                    <button
                        type="button"
                        disabled={!hasChapter}
                        onClick={onAddFirstChapter}
                        className="flex h-9 min-w-0 items-center justify-center gap-1 rounded-md border px-2 text-[var(--fs-label)] font-medium disabled:opacity-35"
                        style={{ borderColor: theme.node.stroke, background: theme.node.fill }}
                    >
                        <Plus className="size-3.5 shrink-0" />
                        <span className="truncate">添加首章</span>
                    </button>
                    <button
                        type="button"
                        onClick={onOpenAssets}
                        className="flex h-9 min-w-0 items-center justify-center gap-1 rounded-md border px-2 text-[var(--fs-label)] font-medium"
                        style={{ borderColor: theme.node.stroke, background: theme.node.fill }}
                    >
                        <Images className="size-3.5 shrink-0" />
                        <span className="truncate">项目资产</span>
                    </button>
                    <button type="button" onClick={onAddText} className="flex h-9 min-w-0 items-center justify-center gap-1 rounded-md border px-2 text-[var(--fs-label)] font-medium" style={{ borderColor: theme.node.stroke, background: theme.node.fill }}>
                        <Type className="size-3.5 shrink-0" />
                        <span className="truncate">新建文本</span>
                    </button>
                </div>
            </div>
        </div>
    );
}

/** 关联短剧的精修画布为空：从短剧投送内容开始精修，写回只经“采用到短剧”。 */
export function CanvasDramaEmptyState({ dramaName, studioPath, episodeLabel, onProjectEpisode, onAddText }: { dramaName: string; studioPath: string; episodeLabel?: string; onProjectEpisode?: () => void; onAddText: () => void }) {
    const theme = canvasThemes[useActiveTheme()];
    const actionStyle = { borderColor: theme.node.stroke, background: theme.node.fill, color: theme.node.text };
    return (
        <div className="pointer-events-none absolute inset-0 z-20 grid place-items-center px-4 pb-16 pt-20">
            <div className="pointer-events-auto w-full max-w-[460px] rounded-lg border p-3 shadow-sm backdrop-blur" data-canvas-no-zoom style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text }}>
                <div className="flex items-center gap-2">
                    <span className="grid size-8 shrink-0 place-items-center rounded-md" style={{ background: theme.toolbar.itemHover, color: theme.node.muted }}>
                        <Clapperboard className="size-4" />
                    </span>
                    <div className="min-w-0">
                        <h2 className="truncate text-sm font-semibold">{dramaName} · 精修画布</h2>
                        <p className="mt-0.5 text-[var(--fs-label)]" style={{ color: theme.node.muted }}>
                            从左侧短剧侧栏投送设定、剧情段或成片；精修后在节点工具栏点“采用到短剧”写回。
                        </p>
                    </div>
                </div>
                <div className="mt-3 grid grid-cols-3 gap-2">
                    <button
                        type="button"
                        disabled={!onProjectEpisode}
                        onClick={onProjectEpisode}
                        className="flex h-9 min-w-0 items-center justify-center gap-1 rounded-md border px-2 text-[var(--fs-label)] font-medium disabled:opacity-35"
                        style={actionStyle}
                        title={onProjectEpisode ? `把${episodeLabel || "第一集"}的剧情段投送到画布` : "还没有可投送的剧情段"}
                    >
                        <LayoutGrid className="size-3.5 shrink-0" />
                        <span className="truncate">投送{episodeLabel || "第一集"}</span>
                    </button>
                    <Link to={studioPath} className="flex h-9 min-w-0 items-center justify-center gap-1 rounded-md border px-2 text-[var(--fs-label)] font-medium" style={actionStyle}>
                        <FolderKanban className="size-3.5 shrink-0" />
                        <span className="truncate">打开制作台</span>
                    </Link>
                    <button type="button" onClick={onAddText} className="flex h-9 min-w-0 items-center justify-center gap-1 rounded-md border px-2 text-[var(--fs-label)] font-medium" style={actionStyle}>
                        <Type className="size-3.5 shrink-0" />
                        <span className="truncate">新建文本</span>
                    </button>
                </div>
            </div>
        </div>
    );
}

type CanvasEntranceProps = {
    allowEntrance?: boolean;
    onEntranceConsumed?: () => void;
    config?: unknown;
};

export function CanvasShortDramaEmptyState({
    commands,
    allowEntrance = true,
    onEntranceConsumed,
    config,
    onCreatePipeline,
    onSubmitPrompt,
    onStartFreeform,
    onUpload,
    onAddText,
    onAddScript,
}: CanvasEntranceProps & {
    commands?: CanvasCreateCommand[];
    onCreatePipeline?: () => void;
    /** 空字符串表示只打开 Agent，不自动提交。 */
    onSubmitPrompt?: (prompt: string) => void;
    onStartFreeform?: () => void;
    onUpload?: () => void;
    onAddText?: () => void;
    onAddScript?: () => void;
}) {
    const [createOpen, setCreateOpen] = useState(false);
    const triggerRef = useRef<HTMLButtonElement>(null);
    return (
        <CanvasFreeformBoard
            commands={commands ?? []}
            config={config}
            allowEntrance={allowEntrance}
            onEntranceConsumed={onEntranceConsumed}
            createOpen={createOpen}
            onOpenChange={setCreateOpen}
            triggerRef={triggerRef}
            onAddFirst={() => setCreateOpen(true)}
            onContextMenu={(event) => {
                event.preventDefault();
                setCreateOpen(false);
                openCanvasContextFromEntry(triggerRef.current, event);
            }}
            extra={
                onCreatePipeline || onStartFreeform || onAddText || onAddScript || onUpload || onSubmitPrompt ? (
                    <CanvasGuidedCapabilities onCreatePipeline={onCreatePipeline} onSubmitPrompt={onSubmitPrompt} onStartFreeform={onStartFreeform} onUpload={onUpload} onAddText={onAddText} onAddScript={onAddScript} />
                ) : undefined
            }
        />
    );
}

function CanvasGuidedCapabilities({
    onCreatePipeline,
    onSubmitPrompt,
    onStartFreeform,
    onUpload,
    onAddText,
    onAddScript,
}: {
    onCreatePipeline?: () => void;
    onSubmitPrompt?: (prompt: string) => void;
    onStartFreeform?: () => void;
    onUpload?: () => void;
    onAddText?: () => void;
    onAddScript?: () => void;
}) {
    const [prompt, setPrompt] = useState("");
    const quick = [
        onCreatePipeline ? { key: "pipeline", label: "自己创作", icon: <Workflow />, onClick: onCreatePipeline } : null,
        onStartFreeform ? { key: "freeform", label: "空白画布", icon: <LayoutGrid />, onClick: onStartFreeform } : null,
        onAddScript ? { key: "script", label: "空白分镜", icon: <Clapperboard />, onClick: onAddScript } : null,
        onAddText ? { key: "text", label: "新建文本", icon: <Type />, onClick: onAddText } : null,
        onUpload ? { key: "upload", label: "导入素材", icon: <Upload />, onClick: onUpload } : null,
    ].filter((item): item is NonNullable<typeof item> => item !== null);
    const submit = () => {
        const value = prompt.trim();
        if (!value || !onSubmitPrompt) return;
        onSubmitPrompt(value);
        setPrompt("");
    };
    return (
        <>
            {onSubmitPrompt ? (
                <form
                    className="canvas-entry-guided__composer"
                    onSubmit={(event) => {
                        event.preventDefault();
                        submit();
                    }}
                >
                    <textarea
                        rows={1}
                        value={prompt}
                        placeholder="描述你想拍的故事，交给 Agent"
                        aria-label="描述你想拍的故事"
                        onChange={(event) => setPrompt(event.target.value)}
                        onKeyDown={(event) => {
                            if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
                                event.preventDefault();
                                submit();
                            }
                        }}
                    />
                    <button type="submit" disabled={!prompt.trim()} aria-label="交给 Agent">
                        <ArrowUp aria-hidden="true" />
                    </button>
                </form>
            ) : null}
            {quick.length ? (
                <div className="canvas-entry-guided__quick" role="group" aria-label="更多创作起点">
                    {quick.map((item) => (
                        <button key={item.key} type="button" onClick={item.onClick}>
                            {item.icon}
                            <span>{item.label}</span>
                        </button>
                    ))}
                </div>
            ) : null}
        </>
    );
}

/** 空态层是视口的兄弟；通过父容器找到它，事件才进入真实画布。 */
function entryViewport(stage: HTMLElement | null): HTMLElement | null {
    if (!stage) return null;
    return stage.closest<HTMLElement>("[data-canvas-viewport]") ?? stage.parentElement?.querySelector<HTMLElement>("[data-canvas-viewport]") ?? null;
}

function openCanvasContextFromEntry(trigger: HTMLElement | null, event: MouseEvent<HTMLDivElement>) {
    const pane = entryViewport(trigger);
    pane?.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, button: 2, clientX: event.clientX, clientY: event.clientY }));
}

type CanvasEntryKind = "script" | "character" | "image" | "video" | "audio" | "text";
type CanvasEntryCard = { id: string; label: string; icon: LucideIcon; disabled?: boolean; command?: string; action?: CanvasEntryKind };

const ENTRY_CARD_ICONS = { script: Clapperboard, character: UserRound, image: ImageIcon, video: Video, audio: AudioLines } as const;
const ENTRY_ACTION_FOR_ID: Record<string, CanvasEntryKind> = { [CanvasNodeType.Text.toLowerCase()]: "text", image: "image", video: "video", audio: "audio", script: "script", "project-character": "character" };
export const CANVAS_ENTRY_LIMIT = 4;
export const CANVAS_ENTRY_STAGGER_MS = 80;
export const CANVAS_ENTRY_CARD_DURATION_MS = 580;
export const CANVAS_ENTRY_RIPPLE_DURATION_MS = 980;
export const CANVAS_ENTRY_REFLECTION_TAU = { position: 120, enter: 50, leave: 147 } as const;

/** Only four configured cards enter. A malformed configuration is rejected as a whole. */
export function resolveCanvasEntryCards(config: unknown, capabilities: Partial<Record<CanvasEntryKind, boolean>> = {}): CanvasEntryCard[] {
    if (!config || typeof config !== "object" || Array.isArray(config)) return [];
    const { version, enabled, items } = config as { version?: unknown; enabled?: unknown; items?: unknown };
    if (version !== 1 || enabled !== true || !Array.isArray(items) || items.length > CANVAS_ENTRY_LIMIT) return [];
    const ids = new Set<string>();
    const cards: CanvasEntryCard[] = [];
    for (const item of items) {
        if (!item || typeof item !== "object" || Array.isArray(item)) return [];
        const { id, title, icon, action, disabled, command } = item as Record<string, unknown>;
        const cardId = command === undefined ? id : command;
        if (typeof cardId !== "string" || !/^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$/.test(cardId) || ids.has(cardId)) return [];
        if (typeof title !== "string" || !title.trim() || title.length > 28) return [];
        if (typeof icon !== "string" || !Object.hasOwn(ENTRY_CARD_ICONS, icon)) return [];
        if (disabled !== undefined && typeof disabled !== "boolean") return [];
        if (action !== undefined && (typeof action !== "string" || !Object.hasOwn(ENTRY_ACTION_FOR_ID, action))) return [];
        const kind = typeof action === "string" ? ENTRY_ACTION_FOR_ID[action] : undefined;
        if (kind && capabilities[kind] === false) return [];
        ids.add(cardId);
        cards.push({ id: cardId, label: title.trim(), icon: ENTRY_CARD_ICONS[icon as keyof typeof ENTRY_CARD_ICONS], disabled: disabled === true });
    }
    return cards;
}

export function CanvasFreeformEmptyState({ commands, allowEntrance, onEntranceConsumed, config }: { commands: CanvasCreateCommand[] } & CanvasEntranceProps) {
    const [createOpen, setCreateOpen] = useState(false);
    const triggerRef = useRef<HTMLButtonElement>(null);
    return (
        <CanvasFreeformBoard commands={commands} config={config} allowEntrance={allowEntrance} onEntranceConsumed={onEntranceConsumed} createOpen={createOpen} onOpenChange={setCreateOpen} triggerRef={triggerRef} onAddFirst={() => setCreateOpen(true)} />
    );
}

function PointerDoubleClickIcon() {
    return (
        <svg className="canvas-entry-board__pointer" viewBox="0 0 18 24" width="18" height="24" aria-hidden="true">
            <path d="M6.5 1.5a2.1 2.1 0 0 1 4.2 0v8l4.9 1.2a2.3 2.3 0 0 1 1.7 2.5l-.7 5.4a3.3 3.3 0 0 1-3.3 2.9h-5a3.5 3.5 0 0 1-2.5-1.1L1.1 15a1.8 1.8 0 0 1 2.5-2.6l2.9 2.6z" fill="none" stroke="currentColor" strokeWidth="1.45" strokeLinejoin="round" />
            <path d="M6.5 1.5a2.1 2.1 0 0 1 4.2 0v9.2" fill="none" stroke="currentColor" strokeWidth="1.45" strokeLinecap="round" />
        </svg>
    );
}

/** Shared coordinates move between cards without per-card event listeners. */
function CanvasEntryReflection({ stageRef, contentRef }: { stageRef: RefObject<HTMLDivElement | null>; contentRef: RefObject<HTMLDivElement | null> }) {
    useEffect(() => {
        const stage = stageRef.current;
        const content = contentRef.current;
        const viewport = entryViewport(stage);
        if (!stage || !content || !viewport) return;
        const reducedMotion = window.matchMedia?.("(prefers-reduced-motion: reduce)");
        let frame = 0;
        let last = 0;
        let cards: { element: HTMLElement; offsetX: number; offsetY: number }[] = [];
        let originX = 0;
        let originY = 0;
        let targetX = 0;
        let targetY = 0;
        let intensity = 0;
        let targetIntensity = 0;
        let initialized = false;
        let disposed = false;
        const tick = (now: number) => {
            frame = 0;
            if (disposed) return;
            if (cards.length === 0 || cards.some((card) => !card.element.isConnected)) return;
            const dt = last === 0 ? 1 / 60 : Math.min(0.05, Math.max(0, (now - last) / 1000));
            last = now;
            const rate = (tau: number) => (reducedMotion?.matches ? 1 : 1 - Math.exp(-dt / tau));
            const positionRate = rate(CANVAS_ENTRY_REFLECTION_TAU.position / 1000);
            originX += (targetX - originX) * positionRate;
            originY += (targetY - originY) * positionRate;
            intensity += (targetIntensity - intensity) * rate((targetIntensity > intensity ? CANVAS_ENTRY_REFLECTION_TAU.enter : CANVAS_ENTRY_REFLECTION_TAU.leave) / 1000);
            const x = Math.round(originX * 100) / 100;
            const y = Math.round(originY * 100) / 100;
            const energy = Math.round(intensity * 10000) / 10000;
            content!.style.setProperty("--entry-reflection-strength", `${energy}`);
            for (const card of cards) {
                card.element.style.setProperty("--entry-light-x", `${x - card.offsetX}px`);
                card.element.style.setProperty("--entry-light-y", `${y - card.offsetY}px`);
            }
            if (Math.abs(targetX - originX) < 0.1 && Math.abs(targetY - originY) < 0.1 && Math.abs(targetIntensity - intensity) < 0.002) {
                originX = targetX;
                originY = targetY;
                intensity = targetIntensity;
                for (const card of cards) {
                    card.element.style.setProperty("--entry-light-x", `${Math.round(targetX * 100) / 100 - card.offsetX}px`);
                    card.element.style.setProperty("--entry-light-y", `${Math.round(targetY * 100) / 100 - card.offsetY}px`);
                }
                content!.style.setProperty("--entry-reflection-strength", `${Math.round(targetIntensity * 10000) / 10000}`);
                return;
            }
            frame = requestAnimationFrame(tick);
        };
        const enter = (event: PointerEvent) => {
            if (event.pointerType === "touch") return;
            if (reducedMotion?.matches && frame) {
                cancelAnimationFrame(frame);
                frame = 0;
            }
            const bounds = content.getBoundingClientRect();
            cards = Array.from(content.querySelectorAll<HTMLElement>(".canvas-entry-board__card")).map((element) => {
                const rect = element.getBoundingClientRect();
                return { element, offsetX: rect.left - bounds.left, offsetY: rect.top - bounds.top };
            });
            targetX = event.clientX - bounds.left;
            targetY = event.clientY - bounds.top;
            targetIntensity = 1;
            if (!initialized || intensity < 0.02) {
                originX = targetX;
                originY = targetY;
                intensity = 1;
                initialized = true;
            }
            if (!frame) frame = requestAnimationFrame(tick);
        };
        const leave = () => {
            targetIntensity = 0;
            if (!frame) frame = requestAnimationFrame(tick);
        };
        const resize = () => {
            if (frame) cancelAnimationFrame(frame);
            frame = 0;
            last = 0;
            targetIntensity = 0;
            originX = targetX;
            originY = targetY;
            intensity = 0;
            initialized = false;
            cards = [];
            content.style.setProperty("--entry-reflection-strength", "0");
        };
        stage.addEventListener("pointermove", enter);
        stage.addEventListener("pointerdown", enter);
        stage.addEventListener("pointerleave", leave);
        stage.addEventListener("pointercancel", leave);
        const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(resize);
        observer?.observe(content);
        const onMediaChange = () => {
            if (frame) cancelAnimationFrame(frame);
            frame = 0;
            last = 0;
            if (cards.length) frame = requestAnimationFrame(tick);
        };
        reducedMotion?.addEventListener?.("change", onMediaChange);
        return () => {
            disposed = true;
            if (frame) cancelAnimationFrame(frame);
            stage.removeEventListener("pointermove", enter);
            stage.removeEventListener("pointerdown", enter);
            stage.removeEventListener("pointerleave", leave);
            stage.removeEventListener("pointercancel", leave);
            observer?.disconnect();
            reducedMotion?.removeEventListener?.("change", onMediaChange);
            for (const card of cards) {
                card.element.style.removeProperty("--entry-light-x");
                card.element.style.removeProperty("--entry-light-y");
            }
        };
    }, [contentRef, stageRef]);
    return null;
}

/** One entrance burst in the viewport's coordinates, independent of zoom and pan. */
function CanvasEntryRipple({ stageRef, active }: { stageRef: RefObject<HTMLDivElement | null>; active: boolean }) {
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const reducedMotion = useReducedMotion();
    useLayoutEffect(() => {
        if (!active || reducedMotion) return;
        const canvas = canvasRef.current;
        const stage = stageRef.current;
        const viewport = entryViewport(stage);
        const context = canvas?.getContext("2d");
        if (!canvas || !stage || !viewport || !context) return;
        let width = 0;
        let height = 0;
        let dpr = 1;
        let layer: HTMLCanvasElement | null = null;
        let frame = 0;
        let start = 0;
        let disposed = false;
        let visible = true;
        const color = getComputedStyle(stage).color;
        const drawGrid = () => {
            const rect = viewport.getBoundingClientRect();
            width = Math.max(0, Math.round(rect.width));
            height = Math.max(0, Math.round(rect.height));
            if (width <= 0 || height <= 0) return;
            dpr = Math.min(2, Math.max(1, viewport.ownerDocument.defaultView?.devicePixelRatio ?? 1));
            canvas.width = Math.round(width * dpr);
            canvas.height = Math.round(height * dpr);
            layer = document.createElement("canvas");
            layer.width = canvas.width;
            layer.height = canvas.height;
            const gridContext = layer.getContext("2d");
            if (!gridContext) return;
            gridContext.setTransform(dpr, 0, 0, dpr, 0, 0);
            gridContext.fillStyle = color;
            for (let y = (((height / 2) % 24) + 24) % 24; y < height; y += 24) {
                for (let x = (((width / 2) % 24) + 24) % 24; x < width; x += 24) {
                    gridContext.beginPath();
                    gridContext.arc(x, y, 0.9, 0, Math.PI * 2);
                    gridContext.fill();
                }
            }
        };
        const paint = (now: number) => {
            if (disposed) return;
            if (!visible) {
                frame = requestAnimationFrame(paint);
                return;
            }
            if (start === 0) start = now;
            const elapsed = Math.max(0, now - start);
            context.setTransform(1, 0, 0, 1, 0, 0);
            context.clearRect(0, 0, canvas.width, canvas.height);
            if (elapsed >= CANVAS_ENTRY_RIPPLE_DURATION_MS) return;
            if (layer) {
                const u = Math.min(1, elapsed / CANVAS_ENTRY_RIPPLE_DURATION_MS);
                const radius = 10 + 0.92 * Math.hypot(width, height) * u;
                const inner = Math.max(0, radius - 96 - 48 * u);
                const g = Math.pow(1 - u, 1.35);
                context.setTransform(dpr, 0, 0, dpr, 0, 0);
                const drawRing = (low: number, high: number, alpha: number) => {
                    context.globalAlpha = alpha;
                    context.globalCompositeOperation = "source-over";
                    context.save();
                    context.beginPath();
                    context.rect(0, 0, width, height);
                    context.arc(width / 2, height / 2, high, 0, Math.PI * 2);
                    context.clip("evenodd");
                    context.beginPath();
                    context.arc(width / 2, height / 2, low, 0, Math.PI * 2);
                    context.clip("evenodd");
                    context.drawImage(layer!, 0, 0, width, height);
                    context.restore();
                };
                drawRing(Math.max(0, inner - 36), radius + 36, 0.27 * g);
                drawRing(inner, radius, 0.72 * g);
                context.globalAlpha = 1;
            }
            frame = requestAnimationFrame(paint);
        };
        const restart = () => {
            if (frame) cancelAnimationFrame(frame);
            context.setTransform(1, 0, 0, 1, 0, 0);
            context.clearRect(0, 0, canvas.width, canvas.height);
            start = 0;
            drawGrid();
            if (width > 0 && height > 0) frame = requestAnimationFrame(paint);
        };
        const onVisibility = () => {
            visible = document.visibilityState !== "hidden";
            if (visible && frame) {
                cancelAnimationFrame(frame);
                frame = requestAnimationFrame(paint);
            }
        };
        const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(restart);
        observer?.observe(viewport);
        document.addEventListener("visibilitychange", onVisibility);
        restart();
        return () => {
            disposed = true;
            if (frame) cancelAnimationFrame(frame);
            observer?.disconnect();
            document.removeEventListener("visibilitychange", onVisibility);
            context.setTransform(1, 0, 0, 1, 0, 0);
            context.clearRect(0, 0, canvas.width, canvas.height);
        };
    }, [active, reducedMotion, stageRef]);
    return active && !reducedMotion ? <canvas ref={canvasRef} aria-hidden="true" className="canvas-entry-board__ripple" /> : null;
}

/** Shared view for the new-project and freeform surfaces, including the non-button double-click route. */
function CanvasFreeformBoard({
    commands,
    config,
    allowEntrance = true,
    onEntranceConsumed,
    createOpen,
    onOpenChange,
    triggerRef,
    onAddFirst,
    onContextMenu,
    extra,
}: {
    commands: CanvasCreateCommand[];
    config?: unknown;
    allowEntrance?: boolean;
    onEntranceConsumed?: () => void;
    createOpen: boolean;
    onOpenChange: (open: boolean) => void;
    triggerRef: RefObject<HTMLButtonElement | null>;
    onAddFirst: () => void;
    onContextMenu?: (event: MouseEvent<HTMLDivElement>) => void;
    extra?: ReactNode;
}) {
    const stageRef = useRef<HTMLDivElement>(null);
    const contentRef = useRef<HTMLDivElement>(null);
    const fallbackCards = useMemo<CanvasEntryCard[]>(() => {
        const pick = (id: string, label: string, icon: LucideIcon): CanvasEntryCard => ({ id, label, icon, command: id, action: ENTRY_ACTION_FOR_ID[id] });
        const cards = [pick("script", "分镜脚本", Clapperboard), pick("project-character", "角色卡", UserRound), pick("image", "图片", ImageIcon), pick("video", "视频", Video)];
        return cards.map((card) => ({ ...card, disabled: !commands.some((command) => command.id === card.command) }));
    }, [commands]);
    const cards = useMemo(() => {
        if (config === undefined) return fallbackCards;
        const capabilities = Object.fromEntries((["script", "character", "image", "video", "audio", "text"] as const).map((kind) => [kind, commands.some((command) => ENTRY_ACTION_FOR_ID[command.id] === kind)]));
        return resolveCanvasEntryCards(config, capabilities);
    }, [commands, config, fallbackCards]);
    const createCommands = useMemo(
        () =>
            commands.map((command) => ({
                ...command,
                onClick: () => {
                    onOpenChange(false);
                    command.onClick();
                },
            })),
        [commands, onOpenChange],
    );
    const [entranceDemo, setEntranceDemo] = useState(false);
    const [cardEntrance, setCardEntrance] = useState(false);
    const [rippleActive, setRippleActive] = useState(false);
    // 父级在卡片 820ms 落位时标记消费，同一次挂载的波纹和演示仍需完成。
    const [playEntrance] = useState(allowEntrance);
    const consumedRef = useRef(false);
    const consumeRef = useRef(onEntranceConsumed);
    consumeRef.current = onEntranceConsumed;
    const consumeEntrance = useCallback(() => {
        if (consumedRef.current) return;
        consumedRef.current = true;
        consumeRef.current?.();
    }, []);
    const enabledCards = cards.filter((card) => !card.disabled).length;
    useCanvasMenuEscape(createOpen, () => onOpenChange(false), stageRef);
    useEffect(() => {
        const reset = () => {
            setCardEntrance(false);
            setRippleActive(false);
            setEntranceDemo(false);
        };
        if (consumedRef.current || !enabledCards) {
            reset();
            return;
        }
        if (!playEntrance || cards.length === 0 || createOpen) {
            reset();
            consumeEntrance();
            return;
        }
        const stage = stageRef.current;
        const viewport = entryViewport(stage);
        if (!stage || !viewport) return;
        const reducedMotion = window.matchMedia?.("(prefers-reduced-motion: reduce)");
        let timers: Array<ReturnType<typeof setTimeout>> = [];
        let observer: ResizeObserver | null = null;
        let stopped = false;
        let started = false;
        const visible = () => {
            const bounds = viewport.getBoundingClientRect();
            return bounds.width > 0 && bounds.height > 0 && document.visibilityState !== "hidden" && viewport.getClientRects().length > 0;
        };
        const stopObserving = () => {
            observer?.disconnect();
            observer = null;
            window.removeEventListener("resize", onVisibility);
            document.removeEventListener("visibilitychange", onVisibility);
            reducedMotion?.removeEventListener?.("change", onMotionChange);
        };
        const finishNow = () => {
            if (stopped) return;
            stopped = true;
            for (const timer of timers) clearTimeout(timer);
            timers = [];
            stopObserving();
            reset();
            consumeEntrance();
        };
        const onMotionChange = () => {
            if (reducedMotion?.matches) finishNow();
        };
        const onVisibility = () => {
            if (!started) start();
        };
        const start = () => {
            if (stopped || started || consumedRef.current) return;
            if (!visible()) return;
            started = true;
            stopObserving();
            reducedMotion?.addEventListener?.("change", onMotionChange);
            if (reducedMotion?.matches) {
                finishNow();
                return;
            }
            setCardEntrance(true);
            setRippleActive(true);
            setEntranceDemo(true);
            const count = Math.max(1, cards.length);
            timers.push(
                setTimeout(
                    () => {
                        setCardEntrance(false);
                        consumeEntrance();
                    },
                    (count - 1) * CANVAS_ENTRY_STAGGER_MS + CANVAS_ENTRY_CARD_DURATION_MS,
                ),
            );
            timers.push(setTimeout(() => setRippleActive(false), CANVAS_ENTRY_RIPPLE_DURATION_MS));
            timers.push(
                setTimeout(() => {
                    setEntranceDemo(false);
                    stopObserving();
                }, 2000),
            );
        };
        if (reducedMotion?.matches) {
            finishNow();
            return;
        }
        if (visible()) {
            start();
            return () => {
                stopped = true;
                for (const timer of timers) clearTimeout(timer);
                timers = [];
                stopObserving();
            };
        }
        observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(onVisibility);
        observer?.observe(viewport);
        window.addEventListener("resize", onVisibility);
        document.addEventListener("visibilitychange", onVisibility);
        reducedMotion?.addEventListener?.("change", onMotionChange);
        return () => {
            stopped = true;
            for (const timer of timers) clearTimeout(timer);
            timers = [];
            stopObserving();
        };
    }, [playEntrance, cards.length, consumeEntrance, createOpen, enabledCards]);

    const runCard = (card: CanvasEntryCard & { command?: string; action?: CanvasEntryKind }) => {
        if (card.disabled) return;
        const command = commands.find((item) => item.id === (card.command ?? card.id)) ?? (card.action ? commands.find((item) => ENTRY_ACTION_FOR_ID[item.id] === card.action) : undefined);
        command?.onClick();
    };
    return (
        <div
            ref={stageRef}
            className="canvas-entry-board"
            data-canvas-entry
            data-entrance={entranceDemo ? "pending" : "ready"}
            data-cards-entrance={cardEntrance ? "pending" : "ready"}
            onContextMenu={onContextMenu}
            onDoubleClick={(event: MouseEvent<HTMLDivElement>) => {
                if ((event.target as Element).closest("button,a,dialog,[role='dialog'],[role='menu'],input,textarea,select,[contenteditable='true'],[data-canvas-no-zoom]")) return;
                const stage = stageRef.current;
                const pane = entryViewport(stage);
                (pane?.querySelector<HTMLElement>(".react-flow__pane,[data-canvas-pane]") ?? pane)?.dispatchEvent(new MouseEvent("dblclick", { bubbles: true, cancelable: true, clientX: event.clientX, clientY: event.clientY }));
            }}
        >
            <div className="canvas-entry-board__column" ref={contentRef} data-canvas-wheel-scroll>
                <p className="canvas-entry-board__hint">
                    <span>双击画布</span>
                    <PointerDoubleClickIcon />
                    <span>创建节点</span>
                </p>
                <div className="canvas-entry-board__cards" role="group" aria-label="选择创作起点" aria-busy={cardEntrance || undefined}>
                    {cards.map((card, index) => {
                        const Icon = card.icon;
                        return (
                            <button
                                key={card.id}
                                type="button"
                                className="canvas-entry-board__card"
                                style={{ "--entry-index": index } as CSSProperties}
                                disabled={card.disabled}
                                title={card.disabled ? `${card.label}当前不可用` : undefined}
                                onPointerDown={(event) => event.stopPropagation()}
                                onDoubleClick={(event) => event.stopPropagation()}
                                onClick={() => runCard(card)}
                            >
                                <Icon aria-hidden="true" />
                                <span>{card.label}</span>
                            </button>
                        );
                    })}
                </div>
                {cards.length === 0 ? (
                    <button type="button" className="canvas-entry-board__empty" ref={triggerRef} onClick={onAddFirst}>
                        <Plus aria-hidden="true" />
                        添加第一项
                    </button>
                ) : null}
                {extra ? <div className="canvas-entry-guided">{extra}</div> : null}
            </div>
            <CanvasEntryReflection stageRef={stageRef} contentRef={contentRef} />
            <CanvasEntryRipple stageRef={stageRef} active={rippleActive} />
            {createOpen ? (
                <CanvasFloatingLayer
                    kind="create"
                    label="添加节点"
                    placement="below"
                    width={360}
                    autoFocus
                    getPoint={() => {
                        const bounds = stageRef.current?.getBoundingClientRect();
                        const anchor = (triggerRef.current ?? contentRef.current)?.getBoundingClientRect();
                        return { x: bounds && anchor ? anchor.left + anchor.width / 2 : (bounds?.left ?? 0) + (bounds?.width ?? 0) / 2, y: anchor?.bottom ?? (bounds?.top ?? 0) + (bounds?.height ?? 0) / 2 };
                    }}
                    onDismiss={() => onOpenChange(false)}
                >
                    <CanvasCreateMenu commands={createCommands} returnFocusTo={triggerRef.current} onDismiss={() => onOpenChange(false)} />
                </CanvasFloatingLayer>
            ) : null}
        </div>
    );
}

export function CanvasShortDramaGuide({ progress, collapsed, onToggle, onSkip, onStepClick }: { progress: CanvasShortDramaProgress; collapsed: boolean; onToggle: () => void; onSkip: () => void; onStepClick: (stepId: CanvasShortDramaStepId) => void }) {
    const theme = canvasThemes[useActiveTheme()];
    if (!progress.active || collapsed) return null;
    return (
        <div
            data-canvas-no-zoom
            className="absolute left-1/2 top-[var(--canvas-topbar-offset)] z-[var(--z-toolbar)] flex max-w-[calc(100%_-_24px)] -translate-x-1/2 items-center gap-1 rounded-lg border p-1 shadow-sm backdrop-blur"
            style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text }}
        >
            <div className="hide-scrollbar flex min-w-0 flex-1 items-center overflow-x-auto">
                <div className="flex shrink-0 items-center px-[var(--space-1)]">
                    {progress.steps.map((step, index) => (
                        <Fragment key={step.id}>
                            {index ? (
                                <span
                                    aria-hidden
                                    className="shrink-0 rounded-full transition-colors duration-150 motion-reduce:transition-none"
                                    style={{ width: "var(--flow-step-track-width)", height: "var(--flow-step-track-height)", background: step.status === "pending" ? theme.node.stroke : theme.accent.primary }}
                                />
                            ) : null}
                            <button
                                type="button"
                                aria-current={step.status === "current" ? "step" : undefined}
                                className="flex h-8 shrink-0 items-center gap-[var(--flow-step-gap)] rounded-md px-[var(--space-2)] outline-none transition-colors motion-reduce:transition-none hover:bg-black/5 focus-visible:ring-1 focus-visible:ring-inset dark:hover:bg-white/10"
                                style={{ "--tw-ring-color": theme.accent.primary } as CSSProperties}
                                onClick={() => onStepClick(step.id)}
                            >
                                <span
                                    className="grid shrink-0 place-items-center rounded-full font-semibold transition-[color,background-color,border-color] duration-150 motion-reduce:transition-none"
                                    style={{
                                        width: step.status === "current" ? "var(--flow-step-node-current)" : "var(--flow-step-node)",
                                        height: step.status === "current" ? "var(--flow-step-node-current)" : "var(--flow-step-node)",
                                        background: step.status === "pending" ? "transparent" : theme.accent.primary,
                                        border: step.status === "pending" ? "var(--stroke-2) solid var(--cn-stroke)" : "none",
                                        color: step.status === "pending" ? theme.node.muted : theme.accent.onPrimary,
                                        boxShadow: step.status === "current" ? "var(--flow-step-current-glow)" : undefined,
                                        fontSize: step.status === "current" ? "var(--fs-body)" : "var(--fs-caption)",
                                    }}
                                >
                                    {step.status === "completed" ? <Check className="size-3.5" /> : index + 1}
                                </span>
                                <span
                                    className="whitespace-nowrap text-[var(--fs-caption)] font-semibold transition-colors duration-150 motion-reduce:transition-none"
                                    style={{ color: step.status === "current" ? theme.accent.primary : step.status === "completed" ? theme.node.text : theme.node.muted }}
                                >
                                    {step.label}
                                </span>
                            </button>
                        </Fragment>
                    ))}
                </div>
            </div>
            <span className="mx-1 h-4 w-px shrink-0" style={{ background: theme.toolbar.border }} />
            {!progress.completed ? (
                <button
                    type="button"
                    className="inline-flex h-8 shrink-0 items-center gap-1 rounded-md px-2 text-[var(--fs-label)] outline-none transition hover:bg-black/5 focus-visible:ring-2 dark:hover:bg-white/10"
                    style={{ color: theme.node.muted, "--tw-ring-color": theme.accent.primary } as CSSProperties}
                    onClick={onSkip}
                >
                    <X className="size-3" />
                    跳过导引
                </button>
            ) : null}
            <button
                type="button"
                className="grid size-8 shrink-0 place-items-center rounded-md outline-none transition hover:bg-black/5 focus-visible:ring-2 dark:hover:bg-white/10"
                style={{ color: theme.node.muted, "--tw-ring-color": theme.accent.primary } as CSSProperties}
                onClick={onToggle}
                aria-label="折叠短剧流程"
            >
                <ChevronUp className="size-3.5" />
            </button>
        </div>
    );
}

export function CanvasStylePlaceholderNodeContent({ onChoose }: { onChoose: () => void }) {
    const theme = canvasThemes[useActiveTheme()];
    return (
        <div className="flex h-full w-full flex-col items-center justify-center px-6 text-center" style={{ color: theme.node.text }}>
            <span className="grid size-10 place-items-center rounded-md" style={{ background: `${theme.accent.primary}16`, color: theme.accent.primary }}>
                <Palette className="size-5" />
            </span>
            <div className="mt-3 text-sm font-semibold">项目画风</div>
            <div className="mt-1 text-xs" style={{ color: theme.node.muted }}>
                待选择
            </div>
            <button
                type="button"
                className="mt-4 inline-flex h-8 items-center gap-2 rounded-md border px-3 text-xs font-medium outline-none transition hover:brightness-105 focus-visible:ring-2"
                style={{ background: theme.toolbar.panel, borderColor: theme.node.stroke, "--tw-ring-color": theme.accent.primary } as CSSProperties}
                onMouseDown={(event) => event.stopPropagation()}
                onClick={(event) => {
                    event.stopPropagation();
                    onChoose();
                }}
            >
                <Palette className="size-3.5" />
                选择画风
            </button>
        </div>
    );
}

export function CanvasStoryInputNodeContent({ node, onEdit }: { node: CanvasNodeData; onEdit: () => void }) {
    const theme = canvasThemes[useActiveTheme()];
    const content = (node.metadata?.content || "").replace(/\s+/g, " ").trim();
    return (
        <div className="flex h-full w-full flex-col overflow-hidden p-4" style={{ color: theme.node.text }}>
            <div className="flex items-center justify-between gap-3">
                <div className="flex min-w-0 items-center gap-2">
                    <span className="grid size-8 shrink-0 place-items-center rounded-md" style={{ background: theme.toolbar.itemHover, color: theme.node.muted }}>
                        <AlignLeft className="size-4" />
                    </span>
                    <span className="truncate text-sm font-semibold">故事梗概</span>
                </div>
            </div>
            <div className="mt-4 min-h-0 flex-1 overflow-hidden border-t pt-3 text-xs leading-6" style={{ borderColor: theme.node.stroke, color: content ? theme.node.muted : theme.node.placeholder }}>
                {content || "写下题材、角色、冲突和结局方向…"}
            </div>
            <button
                type="button"
                className="mt-3 inline-flex h-8 w-fit items-center gap-2 rounded-md px-2 text-xs font-medium outline-none transition hover:bg-black/5 focus-visible:ring-2 dark:hover:bg-white/10"
                style={{ color: theme.node.text, "--tw-ring-color": theme.accent.primary } as CSSProperties}
                onMouseDown={(event) => event.stopPropagation()}
                onClick={(event) => {
                    event.stopPropagation();
                    onEdit();
                }}
            >
                <Pencil className="size-3.5" />
                编辑故事
            </button>
        </div>
    );
}
