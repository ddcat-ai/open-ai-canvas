import { useEffect, useLayoutEffect, useMemo, useRef, useState, type RefObject } from "react";

import { canvasNodeBounds, type CanvasSpatialBounds } from "@/lib/canvas/canvas-spatial-index";
import { observeCanvasGestureActive } from "@/lib/canvas/canvas-live-viewport";
import { CANVAS_REFINE_IDLE_MS } from "@/lib/canvas/canvas-leafer-viewport";
import { canvasRenderPolicy } from "@/lib/canvas/canvas-render-motion";
import { canDeferMediaControls, type CanvasNodeRenderLOD } from "@/lib/canvas/canvas-node-lod";
import type { CanvasNodeData } from "@/types/canvas";

/**
 * 屏内节点立即挂载；屏外缓冲节点按离视口距离分帧补齐。
 * 状态只存在于世界层，补齐进度不会重渲染画布页面和它的派生数据。
 */
export function useCanvasProgressiveNodeMount(candidateNodes: CanvasNodeData[], immediateNodeIds: ReadonlySet<string>, view: CanvasSpatialBounds, containerRef: RefObject<HTMLDivElement | null>) {
    const [mountedNodeIds, setMountedNodeIds] = useState<Set<string>>(() => new Set());
    const mounted = useRef(mountedNodeIds);
    const pendingBatch = useRef<{ started: number; done: (elapsed: number) => void } | null>(null);
    useLayoutEffect(() => {
        mounted.current = mountedNodeIds;
        const batch = pendingBatch.current;
        if (batch) {
            pendingBatch.current = null;
            batch.done(performance.now() - batch.started);
        }
    }, [mountedNodeIds]);
    useEffect(() => {
        const container = containerRef.current;
        const candidateIds = new Set(candidateNodes.map((node) => node.id));
        setMountedNodeIds((current) => {
            const next = new Set<string>();
            current.forEach((id) => {
                if (candidateIds.has(id)) next.add(id);
            });
            immediateNodeIds.forEach((id) => next.add(id));
            return next.size === current.size && [...next].every((id) => current.has(id)) ? current : next;
        });
        const queue = candidateNodes
            .filter((node) => !immediateNodeIds.has(node.id) && !mounted.current.has(node.id))
            .map((node) => ({ id: node.id, distance: distanceToBounds(canvasNodeBounds(node), view) }))
            .sort((left, right) => left.distance - right.distance);
        if (!queue.length || !container) return;
        let cursor = 0;
        let frameId = 0;
        let timerId = 0;
        const busy = () => container.dataset.canvasNodeDragging === "true" || container.dataset.canvasViewportInteracting === "true";
        const pause = () => {
            cancelAnimationFrame(frameId);
            window.clearTimeout(timerId);
        };
        let limit: number = canvasRenderPolicy(container).batch;
        const schedule = () => {
            frameId = requestAnimationFrame(() => {
                if (busy() || !container.isConnected || pendingBatch.current) return;
                const policy = canvasRenderPolicy(container);
                const additions = queue.slice(cursor, cursor + Math.min(policy.batch, limit));
                cursor += additions.length;
                if (!additions.length) return;
                // 从发起更新到 layout effect 包含排队和提交开销。上一批挂载完成后才安排下一批。
                pendingBatch.current = {
                    started: performance.now(),
                    done(elapsed) {
                        if (elapsed > policy.sliceMs) limit = Math.max(1, Math.floor(additions.length / 2));
                        else if (elapsed < policy.sliceMs * 0.5) limit = Math.min(policy.batch, limit + 1);
                        if (cursor < queue.length && !busy()) timerId = window.setTimeout(schedule, policy.refineMs);
                    },
                };
                setMountedNodeIds((current) => {
                    const next = new Set(current);
                    additions.forEach(({ id }) => next.add(id));
                    return next;
                });
            });
        };
        // 屏内与编辑中的节点始终同步挂载。仅推迟视口外预取，拖动重新开始时中断旧帧。
        let wasBusy: boolean | undefined;
        const stop = observeCanvasGestureActive(container.ownerDocument, () => {
            const active = busy();
            if (active === wasBusy) return;
            const resumed = wasBusy === true;
            wasBusy = active;
            pause();
            if (active || cursor >= queue.length) return;
            const policy = canvasRenderPolicy(container);
            const delay = queue.length - cursor > policy.batch * 4 ? policy.prefetchMs : 0;
            timerId = window.setTimeout(schedule, Math.max(delay, resumed ? CANVAS_REFINE_IDLE_MS : 0));
        });
        return () => {
            pendingBatch.current = null;
            stop();
            pause();
        };
    }, [candidateNodes, immediateNodeIds, view, containerRef]);
    return useMemo(() => candidateNodes.filter((node) => immediateNodeIds.has(node.id) || mountedNodeIds.has(node.id)), [candidateNodes, immediateNodeIds, mountedNodeIds]);
}

type DetailLevels = ReadonlyMap<string, CanvasNodeRenderLOD>;

// 仅分批恢复已有内容的媒体控件。新节点、正在操作的节点和任务状态必须立即展示。
export function useCanvasProgressiveDetail(nodes: readonly CanvasNodeData[], target: DetailLevels, priority: ReadonlySet<string>, view: CanvasSpatialBounds, containerRef: RefObject<HTMLDivElement | null>, selecting = false) {
    const previous = useRef(target);
    const queue = useMemo(() => {
        if (previous.current === target) return null;
        const cx = (view.left + view.right) / 2;
        const cy = (view.top + view.bottom) / 2;
        const items: { id: string; distance: number; level: CanvasNodeRenderLOD }[] = [];
        for (const node of nodes) {
            if (target.get(node.id) !== "full" || priority.has(node.id)) continue;
            const level = previous.current.get(node.id);
            if ((level !== "compact" && level !== "preview") || !canDeferMediaControls(node)) continue;
            const dx = node.position.x + node.width / 2 - cx;
            const dy = node.position.y + node.height / 2 - cy;
            items.push({ id: node.id, level, distance: dx * dx + dy * dy });
        }
        return items.length <= 8 ? null : items.sort((a, b) => a.distance - b.distance);
    }, [nodes, priority, target, view]);
    const [progress, setProgress] = useState<{ queue: typeof queue; count: number } | null>(null);
    const count = queue && progress?.queue === queue ? progress.count : 0;
    const result = useMemo(() => {
        if (!queue || count >= queue.length) return target;
        const next = new Map(target);
        for (let i = count; i < queue.length; i++) next.set(queue[i].id, queue[i].level);
        return next;
    }, [queue, target, count]);
    useLayoutEffect(() => {
        previous.current = result;
    }, [result]);

    useEffect(() => {
        const container = containerRef.current;
        if (!container || selecting || !queue || count >= queue.length) return;
        let frame = 0;
        const busy = () => container.dataset.canvasViewportInteracting === "true" || container.dataset.canvasNodeDragging === "true";
        const stop = observeCanvasGestureActive(container.ownerDocument, () => {
            cancelAnimationFrame(frame);
            if (busy()) return;
            frame = requestAnimationFrame(() => {
                if (busy() || !container.isConnected) return;
                setProgress({ queue, count: count + canvasRenderPolicy(container).batch });
            });
        });
        return () => {
            stop();
            cancelAnimationFrame(frame);
        };
    }, [containerRef, queue, count, selecting]);
    return result;
}

function distanceToBounds(node: CanvasSpatialBounds, bounds: CanvasSpatialBounds) {
    const dx = node.right < bounds.left ? bounds.left - node.right : node.left > bounds.right ? node.left - bounds.right : 0;
    const dy = node.bottom < bounds.top ? bounds.top - node.bottom : node.top > bounds.bottom ? node.top - bounds.bottom : 0;
    return Math.hypot(dx, dy);
}
