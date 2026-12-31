import { buildCanvasSpatialIndex, canvasNodeBounds, type CanvasSpatialBounds, type CanvasSpatialIndex } from "@/lib/canvas/canvas-spatial-index";
import { isFrameNode } from "@/lib/canvas/canvas-frame";
import type { CanvasNodeData, CanvasSelectionHitMode, CanvasSelectionStrategy } from "@/types/canvas";

type SelectionModifiers = {
    altKey: boolean;
    ctrlKey: boolean;
    metaKey: boolean;
    shiftKey: boolean;
};

type CanvasPointerIntentInput = SelectionModifiers & {
    background: boolean;
    boxSelectEnabled: boolean;
    button: number;
    pointerType: string;
    spacePressed: boolean;
};

export type CanvasPointerIntent = "ignore" | "pan" | "select";

/**
 * Keeps desktop selection and navigation on separate event paths: mouse drag
 * selects by default, while touch, Space + drag and middle-button drag pan.
 * Trackpad gestures arrive as wheel events and never pass through this router.
 */
export function resolveCanvasPointerIntent(input: CanvasPointerIntentInput): CanvasPointerIntent {
    if (input.pointerType === "touch") return input.background ? "pan" : "ignore";
    if (input.button === 2) return input.background ? "pan" : "ignore";
    if (input.button === 1) return "pan";
    if (input.button !== 0) return "ignore";
    if (input.spacePressed) return "pan";
    if (!input.background) return "ignore";
    if (input.boxSelectEnabled || input.altKey || input.ctrlKey || input.metaKey || input.shiftKey) return "select";
    return "pan";
}

export type CanvasSelectionSpatialIndexCache = {
    get: (nodes: CanvasNodeData[]) => CanvasSpatialIndex<CanvasNodeData>;
    hits: (nodes: CanvasNodeData[], selection: CanvasSpatialBounds, hitMode?: CanvasSelectionHitMode) => Set<string>;
};

/** Reuses the selectable-node index until the immutable node array changes. */
export function createCanvasSelectionSpatialIndexCache(): CanvasSelectionSpatialIndexCache {
    let source: CanvasNodeData[] | null = null;
    let byId = new Map<string, CanvasNodeData>();
    let index = buildCanvasSpatialIndex<CanvasNodeData>([]);
    let groups = { source: null as CanvasNodeData[] | null, entries: new Map<string, CanvasSpatialBounds>() };
    const groupBounds = (nodes: CanvasNodeData[]) => {
        if (groups.source === nodes) return groups;
        const entries = new Map<string, CanvasSpatialBounds>();
        for (const node of nodes) {
            if (isFrameNode(node) && !node.metadata?.frame?.collapsed) entries.set(node.id, canvasNodeBounds(node));
        }
        for (const node of nodes) {
            const rootId = node.metadata?.batchRootId;
            const root = rootId ? byId.get(rootId) : undefined;
            const parent = node.parentId ? byId.get(node.parentId) : undefined;
            if (!node.parentId || !parent || (root && !root.metadata?.imageBatchExpanded) || parent.metadata?.frame?.collapsed || !isFrameNode(parent)) continue;
            let frameId = parent.id;
            const visited = new Set<string>();
            while (frameId && !visited.has(frameId)) {
                visited.add(frameId);
                const frame = byId.get(frameId);
                if (!frame || !isFrameNode(frame) || frame.metadata?.frame?.collapsed) break;
                const b = entries.get(frameId) ?? canvasNodeBounds(frame);
                const cb = canvasNodeBounds(node);
                entries.set(frameId, { left: Math.min(b.left, cb.left), top: Math.min(b.top, cb.top), right: Math.max(b.right, cb.right), bottom: Math.max(b.bottom, cb.bottom) });
                frameId = frame.parentId ?? "";
            }
        }
        groups = { source: nodes, entries };
        return groups;
    };

    return {
        get(nodes) {
            if (source === nodes) return index;
            const nodeById = new Map(nodes.map((node) => [node.id, node]));
            byId = nodeById;
            const hiddenBatchChildIds = new Set(
                nodes.flatMap((node) => {
                    const rootId = node.metadata?.batchRootId;
                    const root = rootId ? nodeById.get(rootId) : undefined;
                    return root && !root.metadata?.imageBatchExpanded ? [node.id] : [];
                }),
            );
            index = buildCanvasSpatialIndex(
                nodes.filter((node) => !hiddenBatchChildIds.has(node.id) && !(node.parentId && nodeById.get(node.parentId)?.metadata?.frame?.collapsed)).map((node) => ({ id: node.id, bounds: canvasNodeBounds(node), value: node })),
            );
            source = nodes;
            return index;
        },
        hits(nodes, selection, hitMode = "intersect") {
            if (![selection.left, selection.top, selection.right, selection.bottom].every(Number.isFinite) || selection.left >= selection.right || selection.top >= selection.bottom) return new Set();
            this.get(nodes);
            const { entries: expanded } = groupBounds(nodes);
            const pick = (bounds: CanvasSpatialBounds) => canvasSelectionHitsBounds(selection, bounds, hitMode);
            const isChild = (node: CanvasNodeData) => Boolean(node.parentId && byId.has(node.parentId));
            const found = new Set(
                index
                    .query(selection)
                    .filter((node) => !isChild(node) && pick(expanded.get(node.id) ?? canvasNodeBounds(node)))
                    .map((node) => node.id),
            );
            // A root group extends outside its own rectangle even when the later frame is not in the nodes list.
            for (const [id, bounds] of expanded) {
                const root = byId.get(id);
                if (!root || isChild(root) || found.has(id) || !pick(bounds)) continue;
                found.add(id);
            }
            return found;
        },
    };
}

export function resolveCanvasSelectionStrategy(modifiers: SelectionModifiers): CanvasSelectionStrategy {
    if (modifiers.altKey) return "subtract";
    if (modifiers.ctrlKey || modifiers.metaKey) return "toggle";
    if (modifiers.shiftKey) return "add";
    return "replace";
}

/** 框选统一为碰到即选中，不再按拖动方向区分完全框住 / 碰到。 */
export function resolveCanvasSelectionHitMode(_startWorldX: number, _currentWorldX: number): CanvasSelectionHitMode {
    return "intersect";
}

export function createCanvasSelectionBounds(startWorldX: number, startWorldY: number, currentWorldX: number, currentWorldY: number): CanvasSpatialBounds {
    return {
        left: Math.min(startWorldX, currentWorldX),
        top: Math.min(startWorldY, currentWorldY),
        right: Math.max(startWorldX, currentWorldX),
        bottom: Math.max(startWorldY, currentWorldY),
    };
}

export function canvasSelectionHitsBounds(selectionBounds: CanvasSpatialBounds, nodeBounds: CanvasSpatialBounds, hitMode: CanvasSelectionHitMode): boolean {
    if (![selectionBounds.left, selectionBounds.top, selectionBounds.right, selectionBounds.bottom, nodeBounds.left, nodeBounds.top, nodeBounds.right, nodeBounds.bottom].every(Number.isFinite)) return false;
    if (hitMode === "contain") {
        return nodeBounds.left >= selectionBounds.left && nodeBounds.top >= selectionBounds.top && nodeBounds.right <= selectionBounds.right && nodeBounds.bottom <= selectionBounds.bottom;
    }
    return nodeBounds.right > selectionBounds.left && nodeBounds.left < selectionBounds.right && nodeBounds.bottom > selectionBounds.top && nodeBounds.top < selectionBounds.bottom;
}

/** 根组使用扩展外框，直接子项不单独参与命中；两个轴都严格重叠才算。 */
export function canvasSelectionNodeHits(nodes: CanvasNodeData[], selection: CanvasSpatialBounds, hitMode: CanvasSelectionHitMode = "intersect"): Set<string> {
    if (![selection.left, selection.top, selection.right, selection.bottom].every(Number.isFinite) || selection.left >= selection.right || selection.top >= selection.bottom) return new Set();
    const byId = new Map(nodes.map((node) => [node.id, node]));
    const hidden = (node: CanvasNodeData) => {
        const root = node.metadata?.batchRootId ? byId.get(node.metadata.batchRootId) : undefined;
        const parent = node.parentId ? byId.get(node.parentId) : undefined;
        return (Boolean(root && !root.metadata?.imageBatchExpanded) || Boolean(parent && isFrameNode(parent) && parent.metadata?.frame?.collapsed)) && !(isFrameNode(node) && node.metadata?.frame?.collapsed);
    };
    const ids = new Set<string>();
    for (const node of nodes) {
        if (hidden(node) || (node.parentId && byId.has(node.parentId))) continue;
        let bounds = canvasNodeBounds(node);
        if (isFrameNode(node) && !node.metadata?.frame?.collapsed) {
            for (const child of nodes) {
                if (child.parentId !== node.id || hidden(child)) continue;
                const b = canvasNodeBounds(child);
                bounds = { left: Math.min(bounds.left, b.left), top: Math.min(bounds.top, b.top), right: Math.max(bounds.right, b.right), bottom: Math.max(bounds.bottom, b.bottom) };
            }
        }
        if (canvasSelectionHitsBounds(selection, bounds, hitMode)) ids.add(node.id);
    }
    return ids;
}

export function applyCanvasSelectionStrategy(initialSelection: Iterable<string>, hitNodeIds: Iterable<string>, strategy: CanvasSelectionStrategy): Set<string> {
    const hits = Array.from(hitNodeIds);
    if (strategy === "replace") return new Set(hits);

    const nextSelection = new Set(initialSelection);
    for (const nodeId of hits) {
        if (strategy === "add") nextSelection.add(nodeId);
        else if (strategy === "subtract") nextSelection.delete(nodeId);
        else if (nextSelection.has(nodeId)) nextSelection.delete(nodeId);
        else nextSelection.add(nodeId);
    }
    return nextSelection;
}

export function resolveCanvasSelectionPreviewDelta(initialSelection: ReadonlySet<string>, hitNodeIds: ReadonlySet<string>, strategy: CanvasSelectionStrategy) {
    const includeNodeIds = new Set<string>();
    const removeNodeIds = new Set<string>();

    if (strategy === "replace") {
        for (const nodeId of hitNodeIds) {
            if (!initialSelection.has(nodeId)) includeNodeIds.add(nodeId);
        }
        for (const nodeId of initialSelection) {
            if (!hitNodeIds.has(nodeId)) removeNodeIds.add(nodeId);
        }
        return { includeNodeIds, removeNodeIds };
    }

    for (const nodeId of hitNodeIds) {
        if (strategy === "add") {
            if (!initialSelection.has(nodeId)) includeNodeIds.add(nodeId);
        } else if (strategy === "subtract") {
            if (initialSelection.has(nodeId)) removeNodeIds.add(nodeId);
        } else if (initialSelection.has(nodeId)) removeNodeIds.add(nodeId);
        else includeNodeIds.add(nodeId);
    }
    return { includeNodeIds, removeNodeIds };
}

export type SelectedNodeBounds = {
    left: number;
    top: number;
    width: number;
    height: number;
    count: number;
};

export function selectedNodesWorldBounds(nodes: Array<{ id: string; position: { x: number; y: number }; width: number; height: number }>, preview?: { x: number; y: number; nodeIds: ReadonlySet<string> } | null): SelectedNodeBounds | null {
    if (nodes.length < 2) return null;
    const left = Math.min(...nodes.map((node) => node.position.x + (preview?.nodeIds.has(node.id) ? preview.x : 0)));
    const top = Math.min(...nodes.map((node) => node.position.y + (preview?.nodeIds.has(node.id) ? preview.y : 0)));
    const right = Math.max(...nodes.map((node) => node.position.x + (preview?.nodeIds.has(node.id) ? preview.x : 0) + node.width));
    const bottom = Math.max(...nodes.map((node) => node.position.y + (preview?.nodeIds.has(node.id) ? preview.y : 0) + node.height));
    return { left, top, width: right - left, height: bottom - top, count: nodes.length };
}

export function offsetSelectedNodeBounds(bounds: SelectedNodeBounds, preview: { x: number; y: number } | null | undefined): SelectedNodeBounds {
    if (!preview || (preview.x === 0 && preview.y === 0)) return bounds;
    return { ...bounds, left: bounds.left + preview.x, top: bounds.top + preview.y };
}
