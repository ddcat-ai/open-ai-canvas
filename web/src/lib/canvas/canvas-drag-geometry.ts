import { isFrameNode } from "./canvas-frame";
import { canvasNodeBounds, type CanvasSpatialBounds } from "./canvas-spatial-index";
import type { CanvasNodeData, Position } from "@/types/canvas";

export const CANVAS_DRAG_THRESHOLD = 1;
export const CANVAS_BOX_SELECT_THRESHOLD = 5;
export const CANVAS_GRID_SNAP_STEP = 12;
export const CANVAS_ALIGNMENT_THRESHOLD = 8;

export function canvasDragThresholdMet(dx: number, dy: number, threshold = CANVAS_DRAG_THRESHOLD) {
    return Math.hypot(dx, dy) > threshold;
}

export function canvasBoxSelectThresholdMet(dx: number, dy: number) {
    return Math.max(Math.abs(dx), Math.abs(dy)) > CANVAS_BOX_SELECT_THRESHOLD;
}

export function snapCanvasDragOffset(raw: Position, enabled: boolean, step = CANVAS_GRID_SNAP_STEP): Position {
    if (!enabled) return raw;
    return { x: Math.round(raw.x / step) * step, y: Math.round(raw.y / step) * step };
}

export function constrainCanvasDragOffset(raw: Position, bounds: CanvasSpatialBounds, parentBounds: CanvasSpatialBounds | undefined): Position {
    if (!parentBounds) return raw;
    const range = (value: number, min: number, max: number) => (max < min ? (min + max) / 2 : Math.min(max, Math.max(min, value)));
    return { x: range(raw.x, parentBounds.left - bounds.left, parentBounds.right - bounds.right), y: range(raw.y, parentBounds.top - bounds.top, parentBounds.bottom - bounds.bottom) };
}

type GuideSnapshot = { raw: Position; snapped: Position; offset: Position; guides: { vertical?: number; horizontal?: number } };
type TargetGuide = { value: number; order: number };

/**
 * 树或尺寸换代时重建。只展开根节点；折叠组的直接子项不并入外框。
 * 候选的左右/上下/中线各登记一次，排序保留首次出现顺序，等距取先者。
 */
export function createCanvasDragSnapper(nodes: CanvasNodeData[], movingIds: ReadonlySet<string>, initial: ReadonlyMap<string, Position>) {
    const byId = new Map(nodes.map((node) => [node.id, node]));
    const roots = new Set(movingIds);
    for (const id of movingIds) {
        let parentId = byId.get(id)?.parentId;
        const visited = new Set([id]);
        while (parentId && byId.has(parentId) && !visited.has(parentId)) {
            if (roots.has(parentId)) {
                roots.delete(id);
                break;
            }
            visited.add(parentId);
            parentId = byId.get(parentId)?.parentId;
        }
    }
    const members = new Set(roots);
    const queue = [...roots];
    for (const id of queue) {
        const node = byId.get(id);
        if (!node || !isFrameNode(node) || node.metadata?.frame?.collapsed) continue;
        for (const child of nodes) {
            if (child.parentId !== id || members.has(child.id) || child.metadata?.locked) continue;
            members.add(child.id);
            queue.push(child.id);
        }
    }
    const boundsById = new Map<string, CanvasSpatialBounds>();
    const extentById = new Map<string, CanvasSpatialBounds>();
    for (const id of roots) {
        const node = byId.get(id);
        if (!node) continue;
        const origin = initial.get(id) ?? node.position;
        let b = { left: origin.x, top: origin.y, right: origin.x + node.width, bottom: origin.y + node.height };
        if (isFrameNode(node) && !node.metadata?.frame?.collapsed) {
            for (const child of nodes) {
                if (child.parentId !== id || child.metadata?.locked) continue;
                const cb = canvasNodeBounds(child);
                b = { left: Math.min(b.left, cb.left), top: Math.min(b.top, cb.top), right: Math.max(b.right, cb.right), bottom: Math.max(b.bottom, cb.bottom) };
            }
        }
        boundsById.set(id, b);
        const parent = node.parentId ? byId.get(node.parentId) : undefined;
        if (parent) extentById.set(id, canvasNodeBounds(parent));
    }
    const targetsX: TargetGuide[] = [],
        targetsY: TargetGuide[] = [];
    const seenX = new Set<number>(),
        seenY = new Set<number>();
    const add = (list: TargetGuide[], seen: Set<number>, value: number, order: number) => {
        if (!Number.isFinite(value) || seen.has(value)) return;
        seen.add(value);
        list.push({ value, order });
    };
    nodes.forEach((node, index) => {
        if (members.has(node.id)) return;
        const batchRoot = node.metadata?.batchRootId ? byId.get(node.metadata.batchRootId) : undefined;
        if (batchRoot && !batchRoot.metadata?.imageBatchExpanded) return;
        const parent = node.parentId ? byId.get(node.parentId) : undefined;
        if (parent && isFrameNode(parent) && parent.metadata?.frame?.collapsed) return;
        const { left, right, top, bottom } = canvasNodeBounds(node);
        [left, right, (left + right) / 2].forEach((value) => add(targetsX, seenX, value, index));
        [top, bottom, (top + bottom) / 2].forEach((value) => add(targetsY, seenY, value, index));
    });
    targetsX.sort((a, b) => a.value - b.value || a.order - b.order);
    targetsY.sort((a, b) => a.value - b.value || a.order - b.order);
    const resolve: GuideSnapshot = { raw: { x: 0, y: 0 }, snapped: { x: 0, y: 0 }, offset: { x: 0, y: 0 }, guides: {} };
    let suspended = false;
    const nearest = (targets: TargetGuide[], values: number[], step: number) => {
        let guide: number | undefined,
            delta: number | undefined,
            distance = CANVAS_ALIGNMENT_THRESHOLD;
        for (const value of values) {
            let low = 0,
                high = targets.length;
            while (low < high) {
                const middle = (low + high) >>> 1;
                if (targets[middle].value < value) low = middle + 1;
                else high = middle;
            }
            for (const item of [targets[low - 1], targets[low]]) {
                if (!item) continue;
                const candidate = item.value - value;
                if (Math.abs(candidate) < distance) {
                    distance = Math.abs(candidate);
                    delta = candidate;
                    guide = item.value;
                }
            }
        }
        return { guide: delta === undefined ? undefined : guide, adjusted: step + (delta ?? 0) };
    };
    return {
        surface() {
            return nodes;
        },
        snap(raw: Position, gridEnabled: boolean) {
            const step = snapCanvasDragOffset(raw, gridEnabled);
            const bounds = [...boundsById.values()];
            const left = Math.min(...bounds.map((b) => b.left)),
                right = Math.max(...bounds.map((b) => b.right));
            const top = Math.min(...bounds.map((b) => b.top)),
                bottom = Math.max(...bounds.map((b) => b.bottom));
            const horizontal = suspended ? { adjusted: step.x, guide: undefined } : nearest(targetsX, [left + step.x, right + step.x, (left + right) / 2 + step.x], step.x);
            const vertical = suspended ? { adjusted: step.y, guide: undefined } : nearest(targetsY, [top + step.y, bottom + step.y, (top + bottom) / 2 + step.y], step.y);
            const desired = { x: horizontal.adjusted, y: vertical.adjusted };
            let offset = desired;
            for (const [id, b] of boundsById) {
                const parent = extentById.get(id);
                if (!parent) continue;
                const range = (value: number, min: number, max: number) => (max < min ? (min + max) / 2 : Math.min(max, Math.max(min, value)));
                const x = range(desired.x, parent.left - b.left, parent.right - b.right);
                const y = range(desired.y, parent.top - b.top, parent.bottom - b.bottom);
                offset = { x: desired.x === x ? offset.x : x, y: desired.y === y ? offset.y : y };
            }
            resolve.raw = raw;
            resolve.snapped = step;
            resolve.offset = offset;
            resolve.guides = {
                ...(horizontal.guide !== undefined && offset.x === horizontal.adjusted ? { vertical: horizontal.guide } : {}),
                ...(vertical.guide !== undefined && offset.y === vertical.adjusted ? { horizontal: vertical.guide } : {}),
            };
            return resolve;
        },
        setGuidesSuspended(value: boolean) {
            suspended = value;
        },
    };
}
