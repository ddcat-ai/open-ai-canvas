import { useCallback, useEffect, useRef, type RefObject } from "react";

import { CANVAS_EDGE_PAN_MAX_FRAME_SECONDS, canvasEdgePanVelocity } from "@/lib/canvas/canvas-edge-pan";
import { applyCanvasLiveViewport } from "@/lib/canvas/canvas-live-viewport";
import type { Position, ViewportTransform } from "@/types/canvas";

type UseCanvasEdgePanOptions = {
    containerRef: RefObject<HTMLDivElement | null>;
    viewportRef: { current: ViewportTransform };
    /** 当前是否处于可边缘平移的拖拽（拖节点 / 拖连线）；返回 false 时循环自行停止。 */
    isActive: () => boolean;
    /** 最近一次指针位置（屏幕坐标），无指针时返回 null。 */
    getPointer: () => Position | null;
    /** 每帧平移后回调，调用方据此刷新拖拽预览（节点位移 / 连线终点）。 */
    onPan: (pointer: Position) => void;
};

/**
 * 边缘 80px 内按速度积分平移视口；首次采样只建立时钟，
 * 并裁剪异常帧间隔。取消必须停止帧链及未提交计时。
 */
export function useCanvasEdgePan({ containerRef, viewportRef, isActive, getPointer, onPan }: UseCanvasEdgePanOptions) {
    const frameRef = useRef<number | null>(null);
    const pannedRef = useRef(false);
    const lastTickRef = useRef<number | null>(null);
    const accumulatedRef = useRef({ x: 0, y: 0 });
    const optionsRef = useRef({ isActive, getPointer, onPan });
    optionsRef.current = { isActive, getPointer, onPan };

    const stop = useCallback(() => {
        if (frameRef.current) cancelAnimationFrame(frameRef.current);
        frameRef.current = null;
        lastTickRef.current = null;
    }, []);

    const start = useCallback(() => {
        if (frameRef.current) return;
        const pointer = optionsRef.current.getPointer();
        const container = containerRef.current;
        if (!pointer || !container || !optionsRef.current.isActive()) return;
        const velocity = canvasEdgePanVelocity(pointer, container.getBoundingClientRect());
        if (velocity.x === 0 && velocity.y === 0) return;
        accumulatedRef.current = { x: 0, y: 0 };
        const tick = (time?: number) => {
            frameRef.current = null;
            const { isActive, getPointer, onPan } = optionsRef.current;
            const now = typeof time === "number" ? time : performance.now();
            const container = containerRef.current;
            const pointer = getPointer();
            if (!isActive() || !pointer || !container) {
                lastTickRef.current = null;
                return;
            }
            const previous = lastTickRef.current;
            lastTickRef.current = now;
            if (previous === null) {
                frameRef.current = requestAnimationFrame(tick);
                return;
            }
            const velocity = canvasEdgePanVelocity(pointer, container.getBoundingClientRect());
            if (velocity.x === 0 && velocity.y === 0) {
                accumulatedRef.current = { x: 0, y: 0 };
                frameRef.current = requestAnimationFrame(tick);
                return;
            }
            const seconds = Math.max(0, Math.min((now - previous) / 1000, CANVAS_EDGE_PAN_MAX_FRAME_SECONDS));
            const accumulated = accumulatedRef.current;
            accumulated.x += velocity.x * seconds;
            accumulated.y += velocity.y * seconds;
            const dx = Math.trunc(accumulated.x),
                dy = Math.trunc(accumulated.y);
            accumulated.x -= dx;
            accumulated.y -= dy;
            if (dx !== 0 || dy !== 0) {
                const current = viewportRef.current;
                const next = { x: current.x + dx, y: current.y + dy, k: current.k };
                viewportRef.current = next;
                pannedRef.current = true;
                applyCanvasLiveViewport(container, next);
                onPan(pointer);
            }
            frameRef.current = requestAnimationFrame(tick);
        };
        frameRef.current = requestAnimationFrame(tick);
    }, [containerRef, viewportRef]);

    /** 取走「本次拖拽是否平移过」标记并清零，供松手时决定是否提交视口。 */
    const takePanned = useCallback(() => {
        const panned = pannedRef.current;
        pannedRef.current = false;
        return panned;
    }, []);

    useEffect(() => stop, [stop]);

    return { startEdgePan: start, stopEdgePan: stop, takeEdgePanned: takePanned };
}
