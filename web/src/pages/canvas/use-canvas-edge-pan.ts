import { useCallback, useEffect, useRef, type RefObject } from "react";

import { canvasEdgePanDelta } from "@/lib/canvas/canvas-edge-pan";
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
 * 拖拽边缘自动平移：指针进入视口 48px 边缘区后 rAF 逐帧平移画布，
 * 越靠边越快。拖节点与拖连线共用同一套逻辑；松手/取消时调用 stop，
 * 并用 takePanned 判断是否需要把平移后的视口提交回 React 状态。
 */
export function useCanvasEdgePan({ containerRef, viewportRef, isActive, getPointer, onPan }: UseCanvasEdgePanOptions) {
    const frameRef = useRef<number | null>(null);
    const pannedRef = useRef(false);
    const optionsRef = useRef({ isActive, getPointer, onPan });
    optionsRef.current = { isActive, getPointer, onPan };

    const stop = useCallback(() => {
        if (frameRef.current) cancelAnimationFrame(frameRef.current);
        frameRef.current = null;
    }, []);

    const start = useCallback(() => {
        if (frameRef.current) return;
        // 指针不在边缘区时不启动循环，避免无谓的 rAF 抢占拖拽预览刷新帧；
        // 指针移入边缘区后下一次 pointermove 会再次调用 start。
        const pointer = optionsRef.current.getPointer();
        const container = containerRef.current;
        if (!pointer || !container) return;
        const delta = canvasEdgePanDelta(pointer, container.getBoundingClientRect());
        if (delta.x === 0 && delta.y === 0) return;
        const tick = () => {
            frameRef.current = null;
            const { isActive, getPointer, onPan } = optionsRef.current;
            const pointer = getPointer();
            const container = containerRef.current;
            if (!isActive() || !pointer || !container) return;
            const delta = canvasEdgePanDelta(pointer, container.getBoundingClientRect());
            if (delta.x === 0 && delta.y === 0) return;
            const current = viewportRef.current;
            const next = { x: current.x + delta.x, y: current.y + delta.y, k: current.k };
            viewportRef.current = next;
            pannedRef.current = true;
            applyCanvasLiveViewport(container, next);
            onPan(pointer);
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
