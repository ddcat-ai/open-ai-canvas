import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";

import { resolveCanvasAppearance, resolveCanvasGridColor, type CanvasAppearance } from "@/lib/canvas/canvas-appearance";
import { resolveCanvasPointerIntent } from "@/lib/canvas/canvas-selection";
import { canvasWheelZoomFactor, type CanvasZoomProfile } from "@/lib/canvas/canvas-wheel";
import { clampCanvasScale, viewportAtAnchor } from "@/lib/canvas/canvas-viewport";
import { belongsToCanvasChrome, hasCanvasBlockingOverlay, isCanvasControlTarget } from "@/lib/canvas/canvas-keyboard-boundary";
import { canvasMenuWheelBoundary, canvasWheelBelongsToViewport, canvasWheelIntentTarget, createCanvasWheelIntent, isCanvasPopupTarget, scrollCanvasMenuWheel } from "@/lib/canvas/canvas-wheel-intent";
import { createCanvasViewportIdle } from "@/lib/canvas/canvas-viewport-idle";
import type { CanvasBackgroundMode } from "@/lib/canvas-theme";
import { adaptiveCanvasGrid, applyCanvasLiveViewport, CANVAS_GRID_BLEED, CANVAS_NAVIGATION_START_EVENT, canvasGridMetrics, setCanvasGestureActive, subscribeCanvasGraphicsViewportPreview, type CanvasDotSpacing } from "@/lib/canvas/canvas-live-viewport";
import { CANVAS_LIBRARY_ASSET_DND_TYPE, CANVAS_OFFICIAL_ASSET_DND_TYPE } from "@/lib/canvas/canvas-library-drag";
import { CANVAS_IMAGE_ASSET_DND_TYPE } from "@/lib/canvas/canvas-asset-dnd";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import type { ViewportTransform } from "@/types/canvas";

type CanvasViewportProps = {
    interactive?: boolean;
    containerRef: React.RefObject<HTMLDivElement | null>;
    viewport: ViewportTransform;
    appearance?: CanvasAppearance;
    backgroundMode?: CanvasBackgroundMode;
    dotSpacing?: CanvasDotSpacing;
    zoomProfile?: CanvasZoomProfile;
    onInterruptNavigation?: () => void;
    onViewportChange: (viewport: ViewportTransform) => void;
    onViewportPreviewChange?: (viewport: ViewportTransform) => void;
    onCanvasMouseDown?: (event: React.PointerEvent<HTMLDivElement>) => void;
    boxSelectEnabled?: boolean;
    panOverNodes?: boolean;
    referencePicking?: boolean;
    onCanvasDoubleClick?: (event: React.MouseEvent<HTMLDivElement>) => void;
    onCanvasDeselect?: () => void;
    onContextMenu?: (event: React.MouseEvent) => void;
    onDrop?: (event: React.DragEvent<HTMLDivElement>) => void;
    onFileDragEnter?: (event: React.DragEvent<HTMLDivElement>) => void;
    onFileDragLeave?: (event: React.DragEvent<HTMLDivElement>) => void;
    onFileDragOver?: (event: React.DragEvent<HTMLDivElement>) => void;
    children: React.ReactNode;
    graphicsLayer?: React.ReactNode;
};

const CANVAS_WHEEL_IGNORE_SELECTOR = "input,textarea,select,[contenteditable]:not([contenteditable='false']),[data-canvas-no-zoom],[data-canvas-wheel-scroll]";
const CANVAS_POINTER_IGNORE_SELECTOR = "[data-canvas-no-zoom],[data-connection-create-menu]";
const CANVAS_INTERNAL_DRAG_SELECTOR = "[data-canvas-batch-table]";
const EDITABLE_OR_ACTION = "input,textarea,select,button,a[href],[contenteditable]:not([contenteditable='false']),[role='button'],[role='slider'],[role='textbox']";

type TouchPoint = { x: number; y: number };

type PinchState = {
    active: boolean;
    pointerIds: [number, number];
    initialDistance: number;
    worldX: number;
    worldY: number;
    initialScale: number;
};

export function CanvasViewport({
    interactive = true,
    containerRef,
    viewport,
    appearance,
    backgroundMode = "dots",
    dotSpacing = "sparse",
    zoomProfile = "auto",
    onInterruptNavigation,
    onViewportChange,
    onViewportPreviewChange,
    onCanvasMouseDown,
    boxSelectEnabled = false,
    panOverNodes = false,
    referencePicking = false,
    onCanvasDoubleClick,
    onCanvasDeselect,
    onContextMenu,
    onDrop,
    onFileDragEnter,
    onFileDragLeave,
    onFileDragOver,
    graphicsLayer,
    children,
}: CanvasViewportProps) {
    const colorTheme = useActiveTheme();
    const resolvedAppearance = resolveCanvasAppearance(appearance, colorTheme);
    const panState = useRef({
        isPanning: false,
        pointerId: -1,
        button: -1,
        startX: 0,
        startY: 0,
        initialX: 0,
        initialY: 0,
        hasMoved: false,
    });
    const suppressNextContextMenuRef = useRef(false);
    const viewportRef = useRef(viewport);
    const scaleRef = useRef(viewport.k);
    const containerRectRef = useRef<DOMRect | null>(null);
    const frameRef = useRef<number | null>(null);
    const nextViewportRef = useRef<ViewportTransform | null>(null);
    const [idle] = useState(createCanvasViewportIdle);
    const lastPreviewNotifyRef = useRef(0);
    const interactingRef = useRef(false);
    const touchPointsRef = useRef(new Map<number, TouchPoint>());
    const pinchStateRef = useRef<PinchState>({ active: false, pointerIds: [-1, -1], initialDistance: 1, worldX: 0, worldY: 0, initialScale: viewport.k });
    const wheelIntentRef = useRef(createCanvasWheelIntent<Element>());
    const spacePressedRef = useRef(false);
    const [isSpacePressed, setIsSpacePressed] = useState(false);
    const [isPanning, setIsPanning] = useState(false);
    const longPressTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const wheelProfileRef = useRef<CanvasZoomProfile | null>(null);
    const gestureStartRef = useRef(viewport);
    const cancelPending = useCallback(() => {
        if (frameRef.current !== null) cancelAnimationFrame(frameRef.current);
        idle.cancel();
        frameRef.current = null;
        nextViewportRef.current = null;
        wheelProfileRef.current = null;
    }, [idle]);
    const cancelLongPress = useCallback(() => {
        if (longPressTimerRef.current) clearTimeout(longPressTimerRef.current);
        longPressTimerRef.current = null;
    }, []);
    useEffect(() => {
        window.addEventListener("blur", cancelLongPress);
        return () => {
            window.removeEventListener("blur", cancelLongPress);
            cancelLongPress();
        };
    }, [cancelLongPress]);

    const releasePointers = useCallback(() => {
        cancelLongPress();
        const container = containerRef.current;
        const ids = new Set([panState.current.pointerId, ...touchPointsRef.current.keys()]);
        // 先清空所有权，避免 releasePointerCapture 衍生的 lostpointercapture 再提交一次。
        panState.current.isPanning = false;
        panState.current.pointerId = -1;
        panState.current.button = -1;
        pinchStateRef.current.active = false;
        touchPointsRef.current.clear();
        interactingRef.current = false;
        for (const id of ids) if (id >= 0 && container?.hasPointerCapture(id)) container.releasePointerCapture(id);
        setIsPanning(false);
    }, [cancelLongPress, containerRef]);

    useLayoutEffect(() => {
        if (interactive) return;
        const container = containerRef.current;
        const preview = interactingRef.current;
        releasePointers();
        suppressNextContextMenuRef.current = false;
        cancelPending();
        spacePressedRef.current = false;
        setCanvasGestureActive(container, "canvasViewportInteracting", false);
        if (preview) {
            viewportRef.current = viewport;
            scaleRef.current = viewport.k;
            onViewportPreviewChange?.(viewport);
            applyCanvasLiveViewport(container, viewport);
        }
        setIsSpacePressed(false);
    }, [interactive, containerRef, releasePointers, cancelPending, onViewportPreviewChange, viewport]);

    useLayoutEffect(() => {
        if (interactingRef.current) return;
        viewportRef.current = viewport;
        scaleRef.current = viewport.k;
        applyCanvasLiveViewport(containerRef.current, viewport);
    }, [containerRef, viewport]);

    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;
        const stopPreview = subscribeCanvasGraphicsViewportPreview(container, (next) => {
            viewportRef.current = next;
            scaleRef.current = next.k;
        });
        const interruptGesture = () => {
            cancelPending();
            if (interactingRef.current || touchPointsRef.current.size) releasePointers();
        };
        container.addEventListener(CANVAS_NAVIGATION_START_EVENT, interruptGesture);
        return () => {
            stopPreview();
            container.removeEventListener(CANVAS_NAVIGATION_START_EVENT, interruptGesture);
            cancelPending();
            setCanvasGestureActive(container, "canvasViewportInteracting", false);
            setCanvasGestureActive(container, "canvasNodeDragging", false);
        };
    }, [containerRef, cancelPending, releasePointers]);

    const commitRef = useRef(onViewportChange);
    useLayoutEffect(() => {
        commitRef.current = onViewportChange;
    }, [onViewportChange]);
    const syncViewport = useCallback(() => {
        // pointerup 可能先于首个 rAF，先把末次输入同步到渲染层，再提交一次。
        const next = nextViewportRef.current ?? viewportRef.current;
        cancelPending();
        interactingRef.current = false;
        setCanvasGestureActive(containerRef.current, "canvasViewportInteracting", false);
        if (!interactive) return;
        applyCanvasLiveViewport(containerRef.current, next);
        commitRef.current(next);
    }, [cancelPending, containerRef, interactive]);

    const scheduleViewportChange = useCallback(
        (next: ViewportTransform, commitAfterIdle = false) => {
            viewportRef.current = next;
            scaleRef.current = next.k;
            onViewportPreviewChange?.(next);
            const container = containerRef.current;
            setCanvasGestureActive(container, "canvasViewportInteracting", true);
            nextViewportRef.current = next;
            if (frameRef.current === null)
                frameRef.current = requestAnimationFrame((now) => {
                    frameRef.current = null;
                    const pending = nextViewportRef.current;
                    if (!pending) return;
                    nextViewportRef.current = null;
                    const notify = now - lastPreviewNotifyRef.current >= 32;
                    applyCanvasLiveViewport(containerRef.current, pending, notify);
                    if (notify) lastPreviewNotifyRef.current = now;
                });
            if (commitAfterIdle && !panState.current.isPanning && !pinchStateRef.current.active) idle.schedule(() => frameRef.current !== null, syncViewport);
            else idle.cancel();
        },
        [containerRef, idle, onViewportPreviewChange, syncViewport],
    );

    useEffect(() => {
        if (!interactive) return;
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.defaultPrevented || event.isComposing || (event.code !== "Space" && !idle.active())) return;
            const target = event.target instanceof Element ? event.target : null;
            if (!belongsToCanvasChrome(target, containerRef.current) || isCanvasControlTarget(target) || isCanvasPopupTarget(target) || hasCanvasBlockingOverlay(target, containerRef.current)) return;
            if (idle.active() && !["Meta", "Control", "Shift", "Alt"].includes(event.key)) syncViewport();
            if (event.code !== "Space" || event.altKey || event.ctrlKey || event.metaKey) return;
            event.preventDefault();
            spacePressedRef.current = true;
            setIsSpacePressed(true);
        };

        const handleKeyUp = (event: KeyboardEvent) => {
            if (event.code !== "Space") return;
            spacePressedRef.current = false;
            setIsSpacePressed(false);
        };

        const handleBlur = () => {
            wheelIntentRef.current.reset();
            spacePressedRef.current = false;
            setIsSpacePressed(false);
        };

        window.addEventListener("keydown", handleKeyDown, true);
        window.addEventListener("keyup", handleKeyUp, true);
        window.addEventListener("blur", handleBlur);
        return () => {
            window.removeEventListener("keydown", handleKeyDown, true);
            window.removeEventListener("keyup", handleKeyUp, true);
            window.removeEventListener("blur", handleBlur);
        };
    }, [interactive, containerRef, idle, syncViewport]);

    const handleWheel = useCallback(
        (event: WheelEvent) => {
            const container = containerRef.current;
            const target = event.target instanceof Element ? event.target : null;
            if (!container || event.defaultPrevented) return;
            // 鼠标停在节点二级菜单/参数面板或其下拉弹层上时，Ctrl/Cmd+滚轮不缩放画布：
            // 菜单内容可滚则滚菜单，不可滚则无事发生。下拉弹层经 Portal 渲染，不在视口 DOM 内，单独放行拦截。
            if (event.ctrlKey || event.metaKey) {
                const menuBoundary = canvasMenuWheelBoundary(target);
                const isNodePanel = menuBoundary?.hasAttribute("data-canvas-node-panel");
                if (menuBoundary && (!isNodePanel || canvasWheelBelongsToViewport(target, container))) {
                    event.preventDefault();
                    scrollCanvasMenuWheel(menuBoundary, target, wheelDeltaToPixels(event.deltaX, event.deltaMode), wheelDeltaToPixels(event.deltaY, event.deltaMode));
                    return;
                }
            }
            if (!canvasWheelBelongsToViewport(target, container)) return;
            if (isCanvasPopupTarget(target)) return;
            if (target?.closest("input,textarea,select,[contenteditable]:not([contenteditable='false']),[data-canvas-no-zoom]") && !canvasWheelIntentTarget(target)) return;
            if (!Number.isFinite(event.deltaX) || !Number.isFinite(event.deltaY)) return;

            const deltaX = wheelDeltaToPixels(event.deltaX, event.deltaMode);
            const deltaY = wheelDeltaToPixels(event.deltaY, event.deltaMode);
            const absX = Math.abs(deltaX);
            const absY = Math.abs(deltaY);
            const isPinchZoom = event.ctrlKey || event.metaKey;
            const intentTarget = canvasWheelIntentTarget(target);
            const forceCanvas = isPinchZoom || event.shiftKey || absX > absY;
            const wheelOwner = wheelIntentRef.current.resolve(intentTarget, event, performance.now(), forceCanvas);
            if (intentTarget && wheelOwner === "scroll") return;
            if (!intentTarget && target?.closest(CANVAS_WHEEL_IGNORE_SELECTOR) && !isPinchZoom) {
                // 普通滚动仍留在既有输入、弹层和滚动面板边界内。
                if (event.shiftKey || absX > absY) event.preventDefault();
                return;
            }

            // 普通滚轮/触控板双指滑动平移画布；仅 Ctrl/Cmd+滚轮与触控板捏合缩放。
            event.preventDefault();
            if (pinchStateRef.current.active || panState.current.isPanning || (!absY && (!absX || isPinchZoom))) return;
            interactingRef.current = true;
            const current = viewportRef.current;

            if (!isPinchZoom) {
                const unit = event.deltaMode === 1 ? 20 : 1;
                const panX = event.shiftKey && absX < 1 ? event.deltaY : event.deltaX;
                scheduleViewportChange(
                    {
                        x: current.x - panX * unit,
                        y: current.y - (event.shiftKey && absX < 1 ? 0 : event.deltaY * unit),
                        k: current.k,
                    },
                    true,
                );
                return;
            }

            if (wheelProfileRef.current === null) {
                wheelProfileRef.current = zoomProfile;
                containerRectRef.current = container.getBoundingClientRect();
            }
            const rect = containerRectRef.current ?? container.getBoundingClientRect();
            const mouseX = event.clientX - rect.left;
            const mouseY = event.clientY - rect.top;
            const macPinch = event.ctrlKey && !event.metaKey && /Mac|iPhone|iPad/.test(navigator.platform);
            const factor = canvasWheelZoomFactor(event.deltaY, event.deltaMode, wheelProfileRef.current, macPinch);
            scheduleViewportChange(viewportAtAnchor(current, mouseX, mouseY, current.k * factor), true);
        },
        [containerRef, scheduleViewportChange, zoomProfile],
    );

    const handlePointerDownCapture = (event: React.PointerEvent<HTMLDivElement>) => {
        if (!interactive) return;
        const target = canvasPointerTarget(event);
        if (!target) return;
        if (idle.active()) syncViewport();
        onInterruptNavigation?.();
        if (!panState.current.isPanning && !pinchStateRef.current.active) gestureStartRef.current = viewportRef.current;
        if (event.pointerType !== "touch") return;
        cancelLongPress();
        if (target.closest(EDITABLE_OR_ACTION)) return;
        if (pinchStateRef.current.active) {
            event.stopPropagation();
            return;
        }
        touchPointsRef.current.set(event.pointerId, { x: event.clientX, y: event.clientY });
        if (touchPointsRef.current.size < 2) return;
        const [[firstId, first], [secondId, second]] = Array.from(touchPointsRef.current.entries());
        event.preventDefault();
        event.stopPropagation();
        event.currentTarget.dispatchEvent(new Event("canvas:pinch-start"));
        event.currentTarget.setPointerCapture(firstId);
        event.currentTarget.setPointerCapture(secondId);
        const rect = event.currentTarget.getBoundingClientRect();
        containerRectRef.current = rect;
        const current = viewportRef.current;
        const centerX = (first.x + second.x) / 2 - rect.left;
        const centerY = (first.y + second.y) / 2 - rect.top;
        pinchStateRef.current = {
            active: true,
            pointerIds: [firstId, secondId],
            initialDistance: Math.max(Math.hypot(second.x - first.x, second.y - first.y), 1),
            worldX: (centerX - current.x) / current.k,
            worldY: (centerY - current.y) / current.k,
            initialScale: current.k,
        };
        panState.current.isPanning = false;
        interactingRef.current = true;
        setIsPanning(true);
    };

    const handlePointerDown = (event: React.PointerEvent<HTMLDivElement>) => {
        if (!interactive) return;
        // 若浏览器没有派发上一次拖动后的 contextmenu，下一次按下时丢弃过期抑制标记。
        suppressNextContextMenuRef.current = false;
        const target = canvasPointerTarget(event);
        if (!target) return;
        const isBackgroundClick = panOverNodes || !target.closest("[data-node-id],[data-connection-id]");
        const isTouch = event.pointerType === "touch";

        const pointerIntent = resolveCanvasPointerIntent({
            altKey: event.altKey,
            background: isBackgroundClick,
            boxSelectEnabled,
            button: event.button,
            ctrlKey: event.ctrlKey,
            metaKey: event.metaKey,
            pointerType: event.pointerType,
            shiftKey: event.shiftKey,
            spacePressed: spacePressedRef.current,
        });
        if (pointerIntent === "select") {
            if (referencePicking) return;
            event.preventDefault();
            event.currentTarget.setPointerCapture(event.pointerId);
            onCanvasMouseDown?.(event);
            return;
        }

        if (isTouch) {
            if (!isBackgroundClick) return;
            event.preventDefault();
            event.currentTarget.setPointerCapture(event.pointerId);
            if (!event.isPrimary) return;
            const current = viewportRef.current;
            interactingRef.current = true;
            panState.current = {
                isPanning: true,
                pointerId: event.pointerId,
                button: event.button,
                startX: event.clientX,
                startY: event.clientY,
                initialX: current.x,
                initialY: current.y,
                hasMoved: false,
            };
            setIsPanning(true);
            if (onCanvasDoubleClick && !target?.closest("[data-node-id],[data-connection-id],input,textarea,select,button,a[href],[contenteditable='true']")) {
                longPressTimerRef.current = setTimeout(() => {
                    longPressTimerRef.current = null;
                    panState.current.isPanning = false;
                    interactingRef.current = false;
                    setCanvasGestureActive(containerRef.current, "canvasViewportInteracting", false);
                    setIsPanning(false);
                    onCanvasDoubleClick(event);
                }, 500);
            }
            return;
        }

        if (pointerIntent === "pan") {
            const current = viewportRef.current;
            // 保留右键单击的 contextmenu；右键拖动在移动后由 contextmenu 回调拦截。
            if (event.button !== 2) event.preventDefault();
            event.currentTarget.setPointerCapture(event.pointerId);
            interactingRef.current = true;
            panState.current = {
                isPanning: true,
                pointerId: event.pointerId,
                button: event.button,
                startX: event.clientX,
                startY: event.clientY,
                initialX: current.x,
                initialY: current.y,
                hasMoved: false,
            };
            setIsPanning(true);
        }
    };

    useEffect(() => {
        if (!interactive) return;
        const cancelPointerGesture = () => {
            const container = containerRef.current;
            const rollBack = pinchStateRef.current.active || (panState.current.isPanning && panState.current.hasMoved);
            releasePointers();
            if (rollBack) {
                cancelPending();
                setCanvasGestureActive(container, "canvasViewportInteracting", false);
                const initial = gestureStartRef.current;
                viewportRef.current = initial;
                scaleRef.current = initial.k;
                onViewportPreviewChange?.(initial);
                applyCanvasLiveViewport(container, initial);
            } else if (idle.active()) syncViewport();
        };
        const onVisibilityChange = () => {
            if (document.hidden) cancelPointerGesture();
        };
        const handlePointerMove = (event: PointerEvent) => {
            if (event.pointerType === "touch" && touchPointsRef.current.has(event.pointerId)) {
                touchPointsRef.current.set(event.pointerId, { x: event.clientX, y: event.clientY });
                const pinch = pinchStateRef.current;
                if (pinch.active) {
                    const first = touchPointsRef.current.get(pinch.pointerIds[0]);
                    const second = touchPointsRef.current.get(pinch.pointerIds[1]);
                    const rect = containerRectRef.current || containerRef.current?.getBoundingClientRect();
                    if (!first || !second || !rect) return;
                    event.preventDefault();
                    const centerX = (first.x + second.x) / 2 - rect.left;
                    const centerY = (first.y + second.y) / 2 - rect.top;
                    const distance = Math.max(Math.hypot(second.x - first.x, second.y - first.y), 1);
                    const scale = clampCanvasScale(pinch.initialScale * (distance / pinch.initialDistance));
                    scheduleViewportChange({
                        x: centerX - pinch.worldX * scale,
                        y: centerY - pinch.worldY * scale,
                        k: scale,
                    });
                    return;
                }
            }

            if (!panState.current.isPanning || panState.current.pointerId !== event.pointerId) return;

            const dx = event.clientX - panState.current.startX;
            const dy = event.clientY - panState.current.startY;
            if (Math.hypot(dx, dy) > 8) cancelLongPress();
            const threshold = event.pointerType === "touch" ? 8 : panState.current.button === 2 ? 3 : 0;
            if (Math.hypot(dx, dy) > threshold) {
                panState.current.hasMoved = true;
                if (panState.current.button === 2) event.preventDefault();
            }
            if (!panState.current.hasMoved) return;

            scheduleViewportChange({
                x: panState.current.initialX + dx,
                y: panState.current.initialY + dy,
                k: scaleRef.current,
            });
        };

        const handlePointerEnd = (event: PointerEvent) => {
            if (event.type === "lostpointercapture" && (event.target !== containerRef.current || event.buttons !== 0)) return;
            if (event.pointerId !== panState.current.pointerId && !touchPointsRef.current.has(event.pointerId)) return;
            if (event.type === "pointercancel") return cancelPointerGesture();
            cancelLongPress();
            if (event.pointerType === "touch" && pinchStateRef.current.active && pinchStateRef.current.pointerIds.includes(event.pointerId)) {
                releasePointers();
                syncViewport();
                return;
            }

            if (event.pointerType === "touch") touchPointsRef.current.delete(event.pointerId);
            if (!panState.current.isPanning || panState.current.pointerId !== event.pointerId) return;

            const { button, hasMoved } = panState.current;
            if (event.type === "pointerup" && button === 2 && hasMoved) {
                suppressNextContextMenuRef.current = true;
            }
            if (event.type === "pointerup" && button !== 2 && !hasMoved) {
                onCanvasDeselect?.();
            }
            releasePointers();
            setCanvasGestureActive(containerRef.current, "canvasViewportInteracting", false);
            // Edge 等浏览器可能先派发 contextmenu；单击不能提交视口并关闭刚打开的菜单。
            if (hasMoved) syncViewport();
        };

        window.addEventListener("pointermove", handlePointerMove);
        window.addEventListener("pointerup", handlePointerEnd);
        window.addEventListener("pointercancel", handlePointerEnd);
        window.addEventListener("lostpointercapture", handlePointerEnd);
        window.addEventListener("blur", cancelPointerGesture);
        window.addEventListener("pagehide", cancelPointerGesture);
        document.addEventListener("visibilitychange", onVisibilityChange);
        return () => {
            window.removeEventListener("pointermove", handlePointerMove);
            window.removeEventListener("pointerup", handlePointerEnd);
            window.removeEventListener("pointercancel", handlePointerEnd);
            window.removeEventListener("lostpointercapture", handlePointerEnd);
            window.removeEventListener("blur", cancelPointerGesture);
            window.removeEventListener("pagehide", cancelPointerGesture);
            document.removeEventListener("visibilitychange", onVisibilityChange);
        };
    }, [interactive, containerRef, idle, onCanvasDeselect, scheduleViewportChange, syncViewport, cancelLongPress, cancelPending, onViewportPreviewChange, releasePointers]);

    useEffect(() => {
        const container = containerRef.current;
        if (!container || !interactive) return;
        const updateRect = () => {
            containerRectRef.current = container.getBoundingClientRect();
        };
        const handleWheelPointerMove = (event: PointerEvent) => {
            const target = event.target instanceof Element ? event.target : null;
            const belongs = canvasWheelBelongsToViewport(target, container);
            const intentTarget = belongs ? canvasWheelIntentTarget(target) : null;
            wheelIntentRef.current.move(intentTarget, event, performance.now());
        };
        updateRect();
        const observer = new ResizeObserver(updateRect);
        observer.observe(container);
        window.addEventListener("resize", updateRect);
        window.addEventListener("pointermove", handleWheelPointerMove, true);
        window.addEventListener("wheel", handleWheel, { passive: false, capture: true });
        return () => {
            observer.disconnect();
            window.removeEventListener("resize", updateRect);
            window.removeEventListener("pointermove", handleWheelPointerMove, true);
            window.removeEventListener("wheel", handleWheel, { capture: true });
        };
    }, [interactive, containerRef, handleWheel]);

    return (
        <div
            ref={containerRef}
            data-canvas-viewport
            tabIndex={interactive ? -1 : undefined}
            data-canvas-reference-mode={referencePicking || undefined}
            data-popover-anchor-container
            data-canvas-pan-state={isSpacePressed || !boxSelectEnabled ? "grab" : undefined}
            className={`relative h-full w-full select-none overflow-clip touch-none ${isSpacePressed || !boxSelectEnabled ? "cursor-grab" : "canvas-cursor-select"}`}
            style={
                {
                    "--canvas-viewport-surface": resolvedAppearance.baseTheme === "light" && appearance?.mode !== "custom" && appearance?.mode !== "preset" ? `var(--canvas-paper, ${resolvedAppearance.background})` : resolvedAppearance.background,
                    background: "var(--canvas-viewport-surface)",
                    overscrollBehavior: "none",
                    "--canvas-live-scale": viewport.k,
                    "--canvas-live-inverse-scale": 1 / Math.max(viewport.k, 0.05),
                    "--canvas-title-scale": Math.min(1 / viewport.k, 2),
                    "--canvas-committed-scale": viewport.k,
                } as React.CSSProperties
            }
            onPointerDown={handlePointerDown}
            onPointerDownCapture={handlePointerDownCapture}
            onDoubleClick={(event) => {
                const target = event.target instanceof Element ? event.target : null;
                if (!interactive || event.defaultPrevented || !target || !event.currentTarget.contains(target) || isCanvasPopupTarget(target)) return;
                if (!target.closest(`[data-node-id],[data-connection-id],${CANVAS_POINTER_IGNORE_SELECTOR},${EDITABLE_OR_ACTION}`)) onCanvasDoubleClick?.(event);
            }}
            onContextMenu={(event) => {
                if ("pointerType" in event.nativeEvent && event.nativeEvent.pointerType === "touch") {
                    event.preventDefault();
                    return;
                }
                const isRightButtonDrag = panState.current.isPanning && panState.current.button === 2 && panState.current.hasMoved;
                if (suppressNextContextMenuRef.current || isRightButtonDrag) {
                    suppressNextContextMenuRef.current = false;
                    event.preventDefault();
                    return;
                }
                onContextMenu?.(event);
            }}
            onDragEnter={(event) => {
                if (isCanvasLibraryAssetDragEvent(event)) {
                    event.preventDefault();
                    return;
                }
                if (isCanvasInternalDragEvent(event)) {
                    event.preventDefault();
                    onFileDragEnter?.(event);
                    return;
                }
                onFileDragEnter?.(event);
            }}
            onDragLeave={(event) => {
                if (isCanvasLibraryAssetDragEvent(event)) {
                    event.preventDefault();
                    return;
                }
                if (isCanvasInternalDragEvent(event)) {
                    event.preventDefault();
                    onFileDragLeave?.(event);
                    return;
                }
                onFileDragLeave?.(event);
            }}
            onDragOver={(event) => {
                if (isCanvasLibraryAssetDragEvent(event)) {
                    event.preventDefault();
                    event.dataTransfer.dropEffect = "copy";
                    onFileDragOver?.(event);
                    return;
                }
                if (isCanvasInternalDragEvent(event)) {
                    event.preventDefault();
                    onFileDragOver?.(event);
                    return;
                }
                event.preventDefault();
                onFileDragOver?.(event);
            }}
            onDrop={(event) => {
                if (isCanvasLibraryAssetDragEvent(event)) {
                    onDrop?.(event);
                    return;
                }
                if (isCanvasInternalDragEvent(event)) {
                    const types = Array.from(event.dataTransfer.types);
                    if (!types.includes(CANVAS_IMAGE_ASSET_DND_TYPE) && !types.includes(CANVAS_LIBRARY_ASSET_DND_TYPE) && !types.includes(CANVAS_OFFICIAL_ASSET_DND_TYPE)) {
                        event.preventDefault();
                        return;
                    }
                }
                onDrop?.(event);
            }}
        >
            <CanvasGrid appearance={appearance} mode={backgroundMode} viewport={viewport} dotSpacing={dotSpacing} />
            {graphicsLayer}
            <div data-canvas-world-layer data-popover-anchor-container className="canvas-world-layer absolute origin-top-left" style={{ transform: `translate3d(${viewport.x}px, ${viewport.y}px, 0)` }}>
                <div data-canvas-world-raster-layer data-popover-anchor-container className="canvas-world-raster-layer absolute origin-top-left">
                    {children}
                </div>
            </div>
            {isPanning ? <div aria-hidden className="absolute inset-0 z-[var(--z-canvas-overlay)] cursor-grabbing" /> : null}
        </div>
    );
}

function canvasPointerTarget(event: React.PointerEvent<HTMLDivElement>) {
    const target = event.target;
    // React Portal 的事件仍会沿组件树冒泡，不能让视口捕获画布外的指针。
    if (!(target instanceof Element) || !event.currentTarget.contains(target)) return null;
    if (isCanvasPopupTarget(target) || target.closest(CANVAS_POINTER_IGNORE_SELECTOR)) return null;
    return target;
}

function isCanvasInternalDragEvent(event: React.DragEvent<HTMLDivElement>) {
    const target = event.target instanceof Element ? event.target : null;
    return Boolean(target?.closest(CANVAS_INTERNAL_DRAG_SELECTOR));
}

function isCanvasLibraryAssetDragEvent(event: React.DragEvent<HTMLDivElement>) {
    const types = Array.from(event.dataTransfer.types);
    return types.includes(CANVAS_IMAGE_ASSET_DND_TYPE) || types.includes(CANVAS_LIBRARY_ASSET_DND_TYPE) || types.includes(CANVAS_OFFICIAL_ASSET_DND_TYPE);
}

const CANVAS_GRID_BASE: Record<Exclude<CanvasBackgroundMode, "blank">, number> = { dots: 36, lines: 32 };
const CANVAS_DOT_GRID_MIN_SPACING = 24;

export function CanvasGrid({ appearance, mode, viewport, dotSpacing = "sparse" }: { appearance?: CanvasAppearance; mode: CanvasBackgroundMode; viewport: ViewportTransform; dotSpacing?: CanvasDotSpacing }) {
    const colorTheme = useActiveTheme();
    const originalColor = resolveCanvasGridColor(appearance, colorTheme, mode);
    if (mode === "blank") return null;
    const adaptive = mode === "dots" && dotSpacing === "adaptive";
    const gridColor = adaptive && appearance?.mode !== "custom" && appearance?.mode !== "preset" ? `var(--canvas-paper-dot, ${originalColor})` : originalColor;
    const base = adaptive ? 16 : CANVAS_GRID_BASE[mode];
    const minSpacing = mode === "dots" && !adaptive ? CANVAS_DOT_GRID_MIN_SPACING : 0;
    // 偶数点距的圆心在像素交点，最近采样点相距 √2/2。对称过渡保留小半径的明暗差。
    const backgroundImage = adaptive
        ? `radial-gradient(circle, ${gridColor} calc(var(--canvas-dot-radius) - 0.75px), transparent calc(var(--canvas-dot-radius) + 0.75px))`
        : mode === "dots"
          ? `radial-gradient(circle, ${gridColor} 0.75px, transparent 1.25px)`
          : `linear-gradient(${gridColor} 1px, transparent 1px), linear-gradient(90deg, ${gridColor} 1px, transparent 1px)`;
    const { spacing, offsetX, offsetY } = adaptive ? adaptiveCanvasGrid(viewport) : canvasGridMetrics(viewport, base, minSpacing);

    return (
        <div
            data-canvas-grid-layer
            data-canvas-grid-base={base}
            data-canvas-grid-spacing={mode === "dots" ? dotSpacing : undefined}
            data-canvas-grid-min={minSpacing || undefined}
            aria-hidden
            className="pointer-events-none absolute"
            style={{
                ...(adaptive ? { "--canvas-dot-radius": `${viewport.k / 2}px`, transformOrigin: "0 0" } : {}),
                top: -CANVAS_GRID_BLEED,
                left: -CANVAS_GRID_BLEED,
                // 最小合成倍率 7/8 时，右、下仍覆盖整个视口和左上 296px 的外扩。
                right: adaptive ? "calc(-15% - 48px)" : 0,
                bottom: adaptive ? "calc(-15% - 48px)" : 0,
                backgroundImage,
                backgroundSize: `${spacing}px ${spacing}px`,
                transform: `translate3d(${offsetX}px, ${offsetY}px, 0)`,
                opacity: mode === "dots" ? 0.54 : 0.4,
            }}
        />
    );
}

function wheelDeltaToPixels(delta: number, deltaMode: number) {
    if (deltaMode === 1) return delta * 16;
    if (deltaMode === 2) return delta * 720;
    return delta;
}
