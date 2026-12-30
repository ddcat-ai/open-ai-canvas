import { useCallback, useId, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { AnimatePresence } from "motion/react";
import { Check, ChevronDown, CircleDashed, Ellipsis, Focus, Grip, Hand, HelpCircle, Images, Layers, Magnet, Map, Minus, MousePointer2, Plus, Scan } from "lucide-react";
import { subscribeCanvasGraphicsViewportPreview } from "@/lib/canvas/canvas-live-viewport";
import { canvasBottomRowLayout } from "@/lib/canvas/canvas-overlay-layout";
import { clampCanvasScale } from "@/lib/canvas/canvas-viewport";
import { CANVAS_VIEW_FLIP_EASING, CANVAS_VIEW_FLIP_MS, CANVAS_ZOOM_STEP, canvasViewPillAvailableWidth, resolveCanvasViewPillOrientation, type CanvasViewPillOrientation, type CanvasZoomScaleMode } from "@/lib/canvas/canvas-view-controls";
import { CanvasViewPopover, CanvasZoomInput } from "./canvas-view-popover";
import { CanvasZoomReadout, useCanvasZoomPercent } from "./canvas-zoom-readout";
import "./canvas-bottom-toolbar.css";
import "./canvas-zoom-controls.css";

type CanvasZoomControlsProps = {
    scale: number;
    onScaleChange: (scale: number, mode?: CanvasZoomScaleMode) => void;
    onFitContent: () => void;
    onFitSelection?: () => void;
    hasSelection?: boolean;
    onAutoArrange?: () => void;
    hideNodeConnections?: boolean;
    onHideNodeConnectionsChange?: (value: boolean) => void;
    isMiniMapOpen: boolean;
    onToggleMiniMap: () => void;
    gridSnapEnabled?: boolean;
    onToggleGridSnap?: (value: boolean) => void;
    isMoveToolActive?: boolean;
    onMoveToolChange?: (active: boolean) => void;
    onShowAssets?: () => void;
    onOpenShortcuts: () => void;
    containerRef?: RefObject<HTMLDivElement | null>;
};

const MAIN_TOOLBAR_SHIFT = "--canvas-main-toolbar-shift";
const MAIN_TOOLBAR_MAX_WIDTH = "--canvas-main-toolbar-max-width";

function useViewLayout(pillRef: RefObject<HTMLDivElement | null>, containerRef: CanvasZoomControlsProps["containerRef"]) {
    useLayoutEffect(() => {
        const pill = pillRef.current;
        const shell = pill?.closest<HTMLElement>(".canvas-workspace-zoom-controls");
        const main = pill?.closest("main");
        const viewport = containerRef?.current;
        const toolbar = main?.querySelector<HTMLElement>(".canvas-main-toolbar");
        const dock = toolbar?.querySelector<HTMLElement>(":scope > .canvas-floating-dock");
        if (!pill || !shell || !main) return;
        const workspace = main.closest<HTMLElement>(".app-user-workspace");
        let orientation: CanvasViewPillOrientation = "horizontal";
        let width = 0;
        let wide = false;
        let animations: Animation[] = [];
        function turn(element: HTMLElement, next: CanvasViewPillOrientation) {
            if (orientation === next) return;
            const items = Array.from(element.children);
            const before = items.map((item) => item.getBoundingClientRect());
            for (const animation of animations) animation.cancel();
            animations = [];
            orientation = next;
            element.dataset.orientation = next;
            if (!element.animate || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
            items.forEach((item, index) => {
                const old = before[index];
                const rect = item.getBoundingClientRect();
                if (!old.width || !old.height || !rect.width || !rect.height) return;
                const x = old.left - rect.left + (old.width - rect.width) / 2;
                const y = old.top - rect.top + (old.height - rect.height) / 2;
                const scale = item.tagName === "BUTTON" ? "" : ` scale(${old.width / rect.width}, ${old.height / rect.height})`;
                const animation = item.animate([{ transform: `translate(${x}px, ${y}px)${scale}` }, { transform: "none" }], { duration: CANVAS_VIEW_FLIP_MS, easing: CANVAS_VIEW_FLIP_EASING });
                void animation.finished.catch(() => {});
                animations.push(animation);
            });
        }
        const measure = () => {
            const container = shell.offsetParent?.getBoundingClientRect();
            if (!container) return;
            const digits = pill.dataset.wide === "true";
            if (orientation === "horizontal") width = pill.offsetWidth;
            else if (digits !== wide) width += digits ? 4 : -4;
            wide = digits;
            const bounds = viewport?.getBoundingClientRect() ?? container;
            const panels = Array.from(main.querySelectorAll<HTMLElement>("[data-canvas-timeline],.canvas-timeline-panel"), (panel) => panel.getBoundingClientRect());
            const available = canvasViewPillAvailableWidth({ canvasWidth: bounds.width, toolbarLeft: bounds.left + 8, toolbarTop: bounds.bottom - 48, toolbarBottom: bounds.bottom - 8, clipPanels: panels });
            turn(pill, resolveCanvasViewPillOrientation(orientation, width, available));
            if (!toolbar || !dock) return;
            const bar = dock.getBoundingClientRect();
            if (!bar.width || !bar.height) return;
            const controls = shell.getBoundingClientRect();
            const row = toolbar.getBoundingClientRect();
            const gap = parseFloat(getComputedStyle(toolbar).left) || 0;
            const maxWidth = `${Math.max(0, Math.floor(row.right - controls.left))}px`;
            if (shell.style.maxWidth !== maxWidth) shell.style.maxWidth = maxWidth;
            if (toolbar.style.getPropertyValue(MAIN_TOOLBAR_MAX_WIDTH) !== maxWidth) toolbar.style.setProperty(MAIN_TOOLBAR_MAX_WIDTH, maxWidth);
            const layout = canvasBottomRowLayout(controls, row, bar.width, gap, { evenGaps: workspace?.dataset.agentDocked === "true" });
            const bottom = layout.stacked ? Math.round(container.bottom - bar.top + gap) : viewport ? 8 : Math.round(container.bottom - (bar.top + bar.height / 2) - controls.height / 2);
            shell.dataset.bottomLayout = layout.stacked ? "stacked" : "inline";
            if (shell.style.bottom !== `${bottom}px`) shell.style.bottom = `${bottom}px`;
            if (layout.shift) toolbar.style.setProperty(MAIN_TOOLBAR_SHIFT, `${layout.shift}px`);
            else toolbar.style.removeProperty(MAIN_TOOLBAR_SHIFT);
        };
        const resize = new ResizeObserver(measure);
        for (const element of [shell, pill, viewport, main, toolbar, dock, ...main.querySelectorAll(".canvas-workspace-shell,.canvas-project-sidebar,[data-canvas-timeline],.canvas-timeline-panel")]) if (element) resize.observe(element);
        const state = new MutationObserver(measure);
        state.observe(main, { attributes: true, attributeFilter: ["class"] });
        state.observe(pill, { attributes: true, attributeFilter: ["data-wide"], childList: true });
        if (workspace) state.observe(workspace, { attributes: true, attributeFilter: ["data-agent-docked"] });
        window.addEventListener("resize", measure);
        measure();
        return () => {
            for (const animation of animations) animation.cancel();
            resize.disconnect();
            state.disconnect();
            window.removeEventListener("resize", measure);
            shell.style.removeProperty("bottom");
            shell.style.removeProperty("max-width");
            delete shell.dataset.bottomLayout;
            delete pill.dataset.orientation;
            toolbar?.style.removeProperty(MAIN_TOOLBAR_SHIFT);
            toolbar?.style.removeProperty(MAIN_TOOLBAR_MAX_WIDTH);
        };
    }, [containerRef, pillRef]);
}

type Panel = "tools" | "view" | "zoom";

export function CanvasZoomControls(props: CanvasZoomControlsProps) {
    const { scale, onScaleChange, containerRef, onAutoArrange, onHideNodeConnectionsChange, onMoveToolChange, isMiniMapOpen, hideNodeConnections, gridSnapEnabled, isMoveToolActive } = props;
    const pillRef = useRef<HTMLDivElement>(null);
    const liveScale = useRef(scale);
    const input = useRef<HTMLInputElement>(null);
    const description = useRef<HTMLSpanElement>(null);
    const panelId = useId();
    const scaleDescriptionId = useId();
    const percent = useCanvasZoomPercent(scale);
    const [panel, setPanel] = useState<{ name: Panel; anchor: HTMLButtonElement } | null>(null);
    const [temporaryHand, setTemporaryHand] = useState(false);
    const updateScaleDisplay = useCallback(
        (next: number) => {
            const value = Math.round(next * 100);
            liveScale.current = next;
            percent.set(value);
            const label = description.current?.firstChild;
            if (label?.nodeType === Node.TEXT_NODE && label.nodeValue !== `${value}%`) label.nodeValue = `${value}%`;
            if (input.current && !input.current.dataset.edited) input.current.value = String(value);
            const wide = String(value >= 100);
            if (pillRef.current && pillRef.current.dataset.wide !== wide) pillRef.current.dataset.wide = wide;
        },
        [percent],
    );
    useLayoutEffect(() => updateScaleDisplay(scale), [scale, updateScaleDisplay]);
    useLayoutEffect(() => {
        const container = containerRef?.current;
        if (!container) return;
        const updateHand = () => setTemporaryHand(container.dataset.canvasPanState === "grab");
        const observer = new MutationObserver(updateHand);
        observer.observe(container, { attributes: true, attributeFilter: ["data-canvas-pan-state"] });
        updateHand();
        const stop = subscribeCanvasGraphicsViewportPreview(container, (next) => updateScaleDisplay(next.k));
        return () => {
            observer.disconnect();
            stop();
        };
    }, [containerRef, updateScaleDisplay]);
    useViewLayout(pillRef, containerRef);

    const trigger = (name: Panel, label: string) => ({
        type: "button" as const,
        "aria-label": label,
        title: panel?.name === name ? undefined : label,
        "aria-expanded": panel?.name === name,
        "aria-haspopup": "dialog" as const,
        "aria-controls": panel?.name === name ? panelId : undefined,
        onClick: (event: React.MouseEvent<HTMLButtonElement>) => setPanel(panel?.name === name ? null : { name, anchor: event.currentTarget }),
    });
    const run = (action: () => void) => () => {
        setPanel(null);
        panel?.anchor.focus({ preventScroll: true });
        action();
    };
    const step = (factor: number) => onScaleChange(clampCanvasScale(liveScale.current * factor), "step");
    const connectionLabel = hideNodeConnections ? "显示全部连线" : "设置隐藏节点连线";
    const modifier = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘" : "Ctrl ";
    const hand = isMoveToolActive || temporaryHand;
    return (
        <div data-canvas-no-zoom className="canvas-zoom-controls relative z-[var(--z-toolbar)]" onMouseDown={(event) => event.stopPropagation()} onPointerDown={(event) => event.stopPropagation()} onWheel={(event) => event.stopPropagation()}>
            <div ref={pillRef} className="canvas-view-pill" role="group" aria-label="画布视图控制">
                <span aria-hidden="true" className="canvas-view-surface" />
                {onMoveToolChange && (
                    <>
                        <button {...trigger("tools", hand ? "抓手工具" : "选择工具")}>{hand ? <Hand /> : <MousePointer2 />}</button>
                        <i className="canvas-view-divider" aria-hidden />
                    </>
                )}
                <button {...trigger("view", "画布视图")} className="canvas-view-options">
                    <Layers />
                </button>
                {onAutoArrange && (
                    <button type="button" aria-label="自动整理节点" title="自动整理节点" onClick={onAutoArrange}>
                        <Grip />
                    </button>
                )}
                {onHideNodeConnectionsChange && (
                    <button type="button" aria-label={connectionLabel} title={connectionLabel} aria-pressed={hideNodeConnections} onClick={() => onHideNodeConnectionsChange(!hideNodeConnections)}>
                        <CircleDashed />
                    </button>
                )}
                <i className="canvas-view-divider is-last" aria-hidden />
                <button {...trigger("zoom", "精确缩放")} className="canvas-view-scale" aria-describedby={scaleDescriptionId}>
                    <span ref={description} id={scaleDescriptionId} className="sr-only">
                        {`${Math.round(scale * 100)}%`}
                    </span>
                    <span className="canvas-view-number">
                        <CanvasZoomReadout target={percent} />
                        <ChevronDown />
                    </span>
                    <Ellipsis className="canvas-view-ellipsis" />
                </button>
            </div>
            <AnimatePresence>
                {panel && (
                    <CanvasViewPopover
                        key={panel.name}
                        id={panelId}
                        anchor={panel.anchor}
                        onClose={() => setPanel(null)}
                        width={panel.name === "zoom" ? 200 : 180}
                        label={panel.name === "zoom" ? "画布缩放" : panel.name === "tools" ? "切换工具" : "切换视图"}
                    >
                        {panel.name === "tools" && onMoveToolChange ? (
                            <>
                                <button type="button" aria-pressed={!isMoveToolActive} onClick={run(() => onMoveToolChange(false))}>
                                    <MousePointer2 />
                                    选择<kbd>V</kbd>
                                </button>
                                <button type="button" aria-pressed={!!isMoveToolActive} onClick={run(() => onMoveToolChange(true))}>
                                    <Hand />
                                    抓手<kbd>H</kbd>
                                </button>
                            </>
                        ) : panel.name === "view" ? (
                            <>
                                <button type="button" aria-label="适应画布" onClick={run(props.onFitContent)}>
                                    <Focus />
                                    适应画布<kbd>{modifier}2</kbd>
                                </button>
                                {props.onFitSelection && (
                                    <button type="button" disabled={!props.hasSelection} onClick={run(props.onFitSelection)}>
                                        <Scan />
                                        适应选区<kbd>{modifier}3</kbd>
                                    </button>
                                )}
                                {props.onShowAssets && (
                                    <button type="button" onClick={run(props.onShowAssets)}>
                                        <Images />
                                        资产视图
                                    </button>
                                )}
                                <button type="button" aria-label="画布快捷键" onClick={run(props.onOpenShortcuts)}>
                                    <HelpCircle />
                                    画布快捷键
                                </button>
                            </>
                        ) : (
                            <>
                                <CanvasZoomInput inputRef={input} liveScale={liveScale} onChange={onScaleChange} />
                                <button type="button" aria-label="放大画布" onClick={() => step(CANVAS_ZOOM_STEP)}>
                                    <Plus />
                                    放大<kbd>{modifier}+</kbd>
                                </button>
                                <button type="button" aria-label="缩小画布" onClick={() => step(1 / CANVAS_ZOOM_STEP)}>
                                    <Minus />
                                    缩小<kbd>{modifier}−</kbd>
                                </button>
                                <button type="button" aria-label="适应画布" onClick={props.onFitContent}>
                                    <Focus />
                                    适应画布<kbd>{modifier}2</kbd>
                                </button>
                                <hr />
                                {[50, 100, 200].map((value) => (
                                    <button key={value} type="button" onClick={() => onScaleChange(value / 100)}>
                                        {value}%
                                    </button>
                                ))}
                                <hr />
                                <button type="button" aria-label={isMiniMapOpen ? "关闭小地图" : "打开小地图"} aria-pressed={isMiniMapOpen} onClick={props.onToggleMiniMap}>
                                    <Map />
                                    显示小地图{isMiniMapOpen && <Check />}
                                </button>
                                {props.onToggleGridSnap && (
                                    <button type="button" aria-pressed={!!gridSnapEnabled} onClick={() => props.onToggleGridSnap?.(!gridSnapEnabled)}>
                                        <Magnet />
                                        网格吸附{gridSnapEnabled && <Check />}
                                    </button>
                                )}
                            </>
                        )}
                    </CanvasViewPopover>
                )}
            </AnimatePresence>
        </div>
    );
}
