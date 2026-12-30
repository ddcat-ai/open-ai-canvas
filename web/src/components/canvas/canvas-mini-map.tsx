import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent, type RefObject } from "react";
import { useTranslation } from "react-i18next";

import { canvasThemes } from "@/lib/canvas-theme";
import { isFrameNode, visibleCanvasMinimapNodes } from "@/lib/canvas/canvas-frame";
import { subscribeCanvasViewportPreview } from "@/lib/canvas/canvas-live-viewport";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { CanvasNodeType, type CanvasNodeData, type ViewportTransform } from "@/types/canvas";
import "./canvas-mini-map.css";

export const CANVAS_MINIMAP_WIDTH = 150;
export const CANVAS_MINIMAP_HEIGHT = 110;
export const CANVAS_MINIMAP_TOGGLE_MS = 250;
export const CANVAS_MINIMAP_NAVIGATE_MS = 300;
const MINIMAP_WORLD_PADDING = 500;
const DRAG_THRESHOLD_PX = 3;

/** 点击居中的 300ms 分段二次缓动：前半 2t²，后半 1−2(1−t)²。 */
export function canvasMinimapEase(progress: number) {
    const t = Math.min(1, Math.max(0, progress));
    return t < 0.5 ? 2 * t * t : 1 - 2 * (1 - t) * (1 - t);
}

type MinimapProps = {
    nodes: CanvasNodeData[];
    viewport: ViewportTransform;
    viewportSize: { width: number; height: number };
    canvasContainerRef?: RefObject<HTMLDivElement | null>;
    onViewportPreviewChange?: (viewport: ViewportTransform) => void;
    onViewportChange: (viewport: ViewportTransform) => void;
    /** 点按松手时请求页面以 300ms 平移至目标；拖拽仍走 preview/change。 */
    onNavigate?: (viewport: ViewportTransform) => void;
    /** 常驻挂载时控制显隐；缺省为显示。显隐以 250ms ease-in-out 插值高度与透明度。 */
    open?: boolean;
    /** 锁定（只读 / 标记模式）时不可平移或缩放。 */
    locked?: boolean;
};

export function Minimap({ nodes, viewport, viewportSize, canvasContainerRef, onViewportPreviewChange, onViewportChange, onNavigate, open = true, locked = false }: MinimapProps) {
    const theme = canvasThemes[useActiveTheme()];
    const containerRef = useRef<HTMLDivElement>(null);
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const wrapperRef = useRef<HTMLDivElement>(null);
    const animationRef = useRef<Animation | null>(null);
    const previousOpenRef = useRef(open);
    const visualStateRef = useRef({ height: open ? CANVAS_MINIMAP_HEIGHT : 0, opacity: open ? 1 : 0 });
    const navigateFrameRef = useRef<number | null>(null);
    const gestureRef = useRef<{ pointerId: number; startX: number; startY: number; moved: boolean } | null>(null);
    const liveViewportRef = useRef(viewport);
    const { t } = useTranslation();
    const [isDragging, setIsDragging] = useState(false);
    const width = CANVAS_MINIMAP_WIDTH;
    const height = CANVAS_MINIMAP_HEIGHT;
    const displayNodes = useMemo(() => visibleCanvasMinimapNodes(nodes), [nodes]);
    const { worldBounds, scale, offset } = useMemo(() => {
        if (!displayNodes.length) return { worldBounds: { x: -MINIMAP_WORLD_PADDING, y: -MINIMAP_WORLD_PADDING, w: MINIMAP_WORLD_PADDING * 2, h: MINIMAP_WORLD_PADDING * 2 }, scale: 0.16, offset: { x: 40, y: 0 } };
        let minX = Infinity;
        let minY = Infinity;
        let maxX = -Infinity;
        let maxY = -Infinity;
        displayNodes.forEach((node) => {
            minX = Math.min(minX, node.position.x);
            minY = Math.min(minY, node.position.y);
            maxX = Math.max(maxX, node.position.x + node.width);
            maxY = Math.max(maxY, node.position.y + node.height);
        });
        minX -= MINIMAP_WORLD_PADDING;
        minY -= MINIMAP_WORLD_PADDING;
        maxX += MINIMAP_WORLD_PADDING;
        maxY += MINIMAP_WORLD_PADDING;
        const boundsWidth = Math.max(maxX - minX, 1);
        const boundsHeight = Math.max(maxY - minY, 1);
        const nextScale = Math.min(width / boundsWidth, height / boundsHeight);
        return {
            worldBounds: { x: minX, y: minY, w: boundsWidth, h: boundsHeight },
            scale: nextScale,
            offset: { x: (width - boundsWidth * nextScale) / 2, y: (height - boundsHeight * nextScale) / 2 },
        };
    }, [displayNodes, height, width]);
    const toMinimap = useCallback((worldX: number, worldY: number) => ({ x: (worldX - worldBounds.x) * scale + offset.x, y: (worldY - worldBounds.y) * scale + offset.y }), [offset.x, offset.y, scale, worldBounds.x, worldBounds.y]);
    const toWorld = useCallback((minimapX: number, minimapY: number) => ({ x: (minimapX - offset.x) / scale + worldBounds.x, y: (minimapY - offset.y) / scale + worldBounds.y }), [offset.x, offset.y, scale, worldBounds.x, worldBounds.y]);
    const viewportRect = useMemo(() => {
        const vx = -viewport.x / viewport.k;
        const vy = -viewport.y / viewport.k;
        const p1 = toMinimap(vx, vy);
        const p2 = toMinimap(vx + viewportSize.width / viewport.k, vy + viewportSize.height / viewport.k);
        return { x: p1.x, y: p1.y, w: Math.max(p2.x - p1.x, 4), h: Math.max(p2.y - p1.y, 4) };
    }, [toMinimap, viewport.k, viewport.x, viewport.y, viewportSize.height, viewportSize.width]);
    const updateViewportRect = useCallback(
        (nextViewport: ViewportTransform) => {
            liveViewportRef.current = nextViewport;
            drawMinimap(canvasRef.current, displayNodes, toMinimap, nextViewport, viewportSize, theme);
        },
        [displayNodes, theme, toMinimap, viewportSize],
    );

    useEffect(() => {
        drawMinimap(canvasRef.current, displayNodes, toMinimap, viewport, viewportSize, theme);
    }, [displayNodes, theme, toMinimap, viewport, viewportSize]);
    useEffect(() => updateViewportRect(viewport), [updateViewportRect, viewport]);
    useEffect(() => {
        const canvasContainer = canvasContainerRef?.current;
        if (!canvasContainer) return;
        return subscribeCanvasViewportPreview(canvasContainer, updateViewportRect);
    }, [canvasContainerRef, updateViewportRect]);

    // 常驻挂载：显隐时高度 0↔110、透明度 0↔1 同时插值，250ms ease-in-out；减弱动效直接到位。
    useLayoutEffect(() => {
        const element = wrapperRef.current;
        if (!element) return;
        const wasOpen = previousOpenRef.current;
        previousOpenRef.current = open;
        const targetHeight = open ? height : 0;
        const targetOpacity = open ? 1 : 0;
        const fromHeight = visualStateRef.current.height;
        const fromOpacity = visualStateRef.current.opacity;
        visualStateRef.current = { height: targetHeight, opacity: targetOpacity };
        animationRef.current?.cancel();
        animationRef.current = null;
        const reducedMotion = typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
        const canAnimate = !reducedMotion && typeof element.animate === "function" && wasOpen !== open;
        if (canAnimate) {
            element.style.height = `${targetHeight}px`;
            element.style.opacity = String(targetOpacity);
            animationRef.current = element.animate(
                [
                    { height: `${fromHeight}px`, opacity: fromOpacity },
                    { height: `${targetHeight}px`, opacity: targetOpacity },
                ],
                { duration: CANVAS_MINIMAP_TOGGLE_MS, easing: "ease-in-out" },
            );
        } else {
            element.style.height = `${targetHeight}px`;
            element.style.opacity = String(targetOpacity);
        }
        return () => {
            animationRef.current?.cancel();
            animationRef.current = null;
        };
    }, [height, open]);

    const cancelNavigate = useCallback(() => {
        if (navigateFrameRef.current === null) return;
        cancelAnimationFrame(navigateFrameRef.current);
        navigateFrameRef.current = null;
    }, []);
    useEffect(() => cancelNavigate, [cancelNavigate]);
    useEffect(() => {
        if (!locked) return;
        cancelNavigate();
        gestureRef.current = null;
        setIsDragging(false);
    }, [cancelNavigate, locked]);

    const targetForEvent = (event: ReactPointerEvent) => {
        const rect = containerRef.current?.getBoundingClientRect();
        if (!rect) return null;
        const world = toWorld(event.clientX - rect.left, event.clientY - rect.top);
        const current = liveViewportRef.current;
        // 点击 q 后世界坐标 q 移到视图中心：offset = 容器尺寸/2 − q·k，倍率不变。
        return { x: viewportSize.width / 2 - world.x * current.k, y: viewportSize.height / 2 - world.y * current.k, k: current.k };
    };

    const previewTarget = (target: ViewportTransform) => {
        liveViewportRef.current = target;
        onViewportPreviewChange?.(target);
    };

    const animateTo = (target: ViewportTransform) => {
        if (onNavigate) {
            // 页面统一处理动画、取消上一段请求与减弱动效；这里只负责在点按松手时发出目标。
            onNavigate(target);
            return;
        }
        cancelNavigate();
        const from = liveViewportRef.current;
        const reducedMotion = typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
        if (reducedMotion) {
            previewTarget(target);
            onViewportChange(target);
            return;
        }
        const startedAt = performance.now();
        const step = (now: number) => {
            const progress = Math.min(1, Math.max(0, (now - startedAt) / CANVAS_MINIMAP_NAVIGATE_MS));
            const eased = canvasMinimapEase(progress);
            const next = { x: from.x + (target.x - from.x) * eased, y: from.y + (target.y - from.y) * eased, k: from.k };
            previewTarget(next);
            if (progress < 1) {
                navigateFrameRef.current = requestAnimationFrame(step);
                return;
            }
            navigateFrameRef.current = null;
            onViewportChange({ ...target, k: from.k });
        };
        navigateFrameRef.current = requestAnimationFrame(step);
    };

    const endGesture = (event: ReactPointerEvent, commit: boolean) => {
        const gesture = gestureRef.current;
        if (!gesture || gesture.pointerId !== event.pointerId) return;
        gestureRef.current = null;
        setIsDragging(false);
        try {
            event.currentTarget.releasePointerCapture(event.pointerId);
        } catch {
            // 捕获可能已由浏览器释放。
        }
        if (locked) return;
        if (gesture.moved) {
            if (commit) onViewportChange(liveViewportRef.current);
            return;
        }
        if (!commit) return;
        const target = targetForEvent(event);
        if (target) animateTo(target);
    };

    return (
        <div
            ref={wrapperRef}
            data-canvas-no-zoom
            data-canvas-mini-map
            data-open={open ? "true" : "false"}
            data-locked={locked ? "true" : "false"}
            aria-hidden={!open}
            className="canvas-mini-map"
            style={{ height: open ? height : 0, opacity: open ? 1 : 0, pointerEvents: open ? "auto" : "none" }}
            onPointerDown={(event) => event.stopPropagation()}
            onMouseDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <div
                ref={containerRef}
                className="canvas-mini-map-surface"
                data-locked={locked ? "true" : "false"}
                data-dragging={isDragging ? "true" : "false"}
                onPointerDown={(event) => {
                    if (locked || gestureRef.current) return;
                    if (event.pointerType === "mouse" && event.button !== 0) return;
                    event.preventDefault();
                    event.stopPropagation();
                    cancelNavigate();
                    try {
                        event.currentTarget.setPointerCapture(event.pointerId);
                    } catch {
                        // 键盘合成事件没有活动指针，仍保留点击导航。
                    }
                    gestureRef.current = { pointerId: event.pointerId, startX: event.clientX, startY: event.clientY, moved: false };
                    setIsDragging(true);
                }}
                onPointerMove={(event) => {
                    const gesture = gestureRef.current;
                    if (!gesture || gesture.pointerId !== event.pointerId || locked) return;
                    if (!gesture.moved && Math.hypot(event.clientX - gesture.startX, event.clientY - gesture.startY) < DRAG_THRESHOLD_PX) return;
                    gesture.moved = true;
                    const target = targetForEvent(event);
                    if (target) previewTarget(target);
                }}
                onPointerUp={(event) => endGesture(event, true)}
                onPointerCancel={(event) => endGesture(event, false)}
            >
                <canvas ref={canvasRef} width={width} height={height} className="pointer-events-none block size-full" role="img" aria-label={t("canvasB.miniMap.label")} />
                <div
                    className="canvas-mini-map-viewport pointer-events-none absolute"
                    style={{ left: viewportRect.x, top: viewportRect.y, width: viewportRect.w, height: viewportRect.h, background: `${theme.node.activeStroke}12`, boxShadow: `inset 0 0 0 1px ${theme.node.activeStroke}66` }}
                />
            </div>
        </div>
    );
}

function drawMinimap(
    canvas: HTMLCanvasElement | null,
    nodes: CanvasNodeData[],
    toMinimap: (x: number, y: number) => { x: number; y: number },
    viewport: ViewportTransform,
    viewportSize: { width: number; height: number },
    theme: (typeof canvasThemes)[keyof typeof canvasThemes],
) {
    if (!canvas) return;
    const context = canvas.getContext("2d");
    if (!context) return;
    context.clearRect(0, 0, canvas.width, canvas.height);
    for (const node of nodes) {
        const pos = toMinimap(node.position.x, node.position.y);
        const frame = isFrameNode(node);
        const color =
            node.type === CanvasNodeType.Image
                ? "#10b981"
                : node.type === CanvasNodeType.Video
                  ? "#f97316"
                  : node.type === CanvasNodeType.Audio
                    ? "#a855f7"
                    : node.type === CanvasNodeType.Config
                      ? "#60a5fa"
                      : node.type === CanvasNodeType.Skill
                        ? "#818cf8"
                        : frame
                          ? theme.frame.stroke
                          : theme.node.muted;
        const p2 = toMinimap(node.position.x + node.width, node.position.y + node.height);
        const rectWidth = Math.max(p2.x - pos.x, 2);
        const rectHeight = Math.max(p2.y - pos.y, 2);
        context.globalAlpha = frame ? 0.95 : 0.8;
        context.fillStyle = frame && !node.metadata?.frame?.collapsed ? "transparent" : color;
        context.strokeStyle = color;
        context.lineWidth = frame ? 1 : 0;
        if (context.fillStyle !== "transparent") context.fillRect(pos.x, pos.y, rectWidth, rectHeight);
        if (frame) context.strokeRect(pos.x, pos.y, rectWidth, rectHeight);
    }
    const vx = -viewport.x / viewport.k;
    const vy = -viewport.y / viewport.k;
    const p1 = toMinimap(vx, vy);
    const p2 = toMinimap(vx + viewportSize.width / viewport.k, vy + viewportSize.height / viewport.k);
    context.globalAlpha = 1;
    context.strokeStyle = theme.node.activeStroke;
    context.strokeRect(p1.x, p1.y, Math.max(p2.x - p1.x, 4), Math.max(p2.y - p1.y, 4));
}
