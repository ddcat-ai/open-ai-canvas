import { useCallback, useEffect, useRef, type MutableRefObject } from "react";

import { interpolateViewport } from "@/lib/canvas/canvas-viewport";
import type { ViewportTransform } from "@/types/canvas";

export type CanvasViewportTransitionOptions = {
    /** 默认 300ms，缩放步进和数值输入用 200ms。 */
    duration?: number;
    /** 自定义插值，默认用同一条平滑曲线插值位置和缩放。 */
    interpolate?: (from: ViewportTransform, to: ViewportTransform, progress: number) => ViewportTransform;
    /** 动画结束（未被打断）后回调。 */
    onComplete?: () => void;
};

export function useCanvasViewportTransition(viewportRef: MutableRefObject<ViewportTransform>, onPreview: (viewport: ViewportTransform) => void, onCommit: (viewport: ViewportTransform) => void) {
    const frameRef = useRef<number | null>(null);

    const cancel = useCallback(() => {
        if (frameRef.current === null) return false;
        cancelAnimationFrame(frameRef.current);
        frameRef.current = null;
        return true;
    }, []);

    useEffect(
        () => () => {
            cancel();
        },
        [cancel],
    );

    const transitionTo = useCallback(
        (target: ViewportTransform, options: CanvasViewportTransitionOptions = {}) => {
            cancel();
            const from = viewportRef.current;
            const duration = options.duration ?? 300;
            const reducedMotion = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches || document.documentElement.classList.contains("no-motion") || document.body?.classList.contains("no-motion");
            const finish = () => {
                frameRef.current = null;
                viewportRef.current = target;
                onPreview(target);
                onCommit(target);
                options.onComplete?.();
            };
            if (reducedMotion || duration <= 0 || (from.x === target.x && from.y === target.y && from.k === target.k)) return finish();

            const startedAt = performance.now();
            const interpolate = options.interpolate ?? interpolateViewport;
            // 新导航指令会取消上一段动画，避免快捷键、滚轮和双击争夺视口。
            const step = (now: number) => {
                if (now - startedAt >= duration) return finish();
                const next = interpolate(from, target, Math.max(0, (now - startedAt) / duration));
                viewportRef.current = next;
                frameRef.current = requestAnimationFrame(step);
                onPreview(next);
            };
            frameRef.current = requestAnimationFrame(step);
        },
        [cancel, onCommit, onPreview, viewportRef],
    );

    return { cancelViewportTransition: cancel, transitionViewportTo: transitionTo };
}
