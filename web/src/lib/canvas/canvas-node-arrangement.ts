// 原画布七种排列算法：按真实宽高避让，并保持选区包围盒中心不变。
// 这里只依赖节点 id/position/width/height，避免把原画布的状态结构带进来。

import { clampCanvasScale, type CanvasBounds, type CanvasViewportSize } from "./canvas-viewport";
import type { ViewportTransform } from "@/types/canvas";

export const CANVAS_ARRANGE_MODES = ["grid", "row", "column", "fan", "ring", "pack", "flow"] as const;
export type CanvasArrangeMode = (typeof CANVAS_ARRANGE_MODES)[number];

export type ArrangementPoint = { x: number; y: number };
export type ArrangementRect = { id: string; position: ArrangementPoint; width: number; height: number };
export type ArrangementEdge = { source: string; target: string };
export type ArrangementGraphRect = ArrangementRect & { parentId?: string; batchRootId?: string };
type SizedNode = { id: string; width: number; height: number; position: ArrangementPoint };

const MIN_GAP = 24;
const MOVED_THRESHOLD_PX = 0.5;
const MIN_ARRANGE_GAP = 16;
const MAX_ARRANGE_GAP = 48;
const PLACEMENT_MIN_GAP = 24;

function nodeRectsOverlap(left: ArrangementRect, right: ArrangementRect, gap = PLACEMENT_MIN_GAP) {
    const inset = gap / 2;
    return (
        left.position.x - inset < right.position.x + right.width + inset &&
        left.position.x + left.width + inset > right.position.x - inset &&
        left.position.y - inset < right.position.y + right.height + inset &&
        left.position.y + left.height + inset > right.position.y - inset
    );
}

export function arrangeCanvasNodes(nodes: ArrangementRect[], edges: ArrangementEdge[], mode: CanvasArrangeMode): Map<string, ArrangementPoint> {
    const sized = sizedNodes(nodes);
    if (sized.length < 2) return new Map();
    const gap = normalizedGap();
    const centre = boundsCentre(sized);
    const layout = layoutFor(mode, sized, gap, edges);
    return recentre(layout, centre, sized);
}

export function arrangeCanvasNodeIds(nodes: ArrangementRect[], edges: ArrangementEdge[], mode: CanvasArrangeMode) {
    return arrangeCanvasNodes(nodes, edges, mode);
}

function layoutFor(mode: CanvasArrangeMode, nodes: SizedNode[], gap: number, edges: ArrangementEdge[]): Map<string, ArrangementPoint> {
    if (mode === "row") return layoutRow(nodes, gap);
    if (mode === "column") return layoutColumn(nodes, gap);
    if (mode === "fan") return layoutFan(nodes, edges);
    if (mode === "ring") return layoutRing(nodes, edges);
    if (mode === "pack") return layoutPack(nodes, gap);
    if (mode === "flow") return layoutFlow(nodes, gap, edges);
    return layoutGrid(nodes, gap);
}

function readingOrder(nodes: SizedNode[]) {
    return [...nodes].sort((left, right) => left.position.y - right.position.y || left.position.x - right.position.x || left.id.localeCompare(right.id));
}

function layoutGrid(nodes: SizedNode[], gap: number) {
    const ordered = readingOrder(nodes);
    const columnCount = Math.max(1, Math.min(Math.ceil(Math.sqrt(ordered.length)), ordered.length));
    const rows: SizedNode[][] = [];
    for (let index = 0; index < ordered.length; index += columnCount) rows.push(ordered.slice(index, index + columnCount));
    const columnWidths = Array.from({ length: columnCount }, (_, columnIndex) => Math.max(...ordered.filter((_, index) => index % columnCount === columnIndex).map((node) => node.width)));
    const rowHeights = rows.map((row) => Math.max(...row.map((node) => node.height)));
    const columnOffsets = cumulativeOffsets(columnWidths, gap);
    const rowOffsets = cumulativeOffsets(rowHeights, gap);
    const positions = new Map<string, ArrangementPoint>();
    rows.forEach((row, rowIndex) => {
        row.forEach((node, columnIndex) => {
            positions.set(node.id, {
                x: columnOffsets[columnIndex] + (columnWidths[columnIndex] - node.width) / 2,
                y: rowOffsets[rowIndex],
            });
        });
    });
    return positions;
}

function layoutRow(nodes: SizedNode[], gap: number) {
    const ordered = [...nodes].sort((left, right) => left.position.x - right.position.x || left.id.localeCompare(right.id));
    const bandHeight = Math.max(...ordered.map((node) => node.height));
    const positions = new Map<string, ArrangementPoint>();
    let cursorX = 0;
    for (const node of ordered) {
        positions.set(node.id, { x: cursorX, y: (bandHeight - node.height) / 2 });
        cursorX += node.width + gap;
    }
    return positions;
}

function layoutColumn(nodes: SizedNode[], gap: number) {
    const ordered = [...nodes].sort((left, right) => left.position.y - right.position.y || left.id.localeCompare(right.id));
    const bandWidth = Math.max(...ordered.map((node) => node.width));
    const positions = new Map<string, ArrangementPoint>();
    let cursorY = 0;
    for (const node of ordered) {
        positions.set(node.id, { x: (bandWidth - node.width) / 2, y: cursorY });
        cursorY += node.height + gap;
    }
    return positions;
}

function layoutFan(nodes: SizedNode[], edges: ArrangementEdge[]) {
    return layoutPolarBands(radialOrder(nodes, edges), "fan");
}

function layoutRing(nodes: SizedNode[], edges: ArrangementEdge[]) {
    return layoutPolarBands(radialOrder(nodes, edges), "ring");
}

function layoutPolarBands(nodes: SizedNode[], mode: "fan" | "ring") {
    const positions = new Map<string, ArrangementPoint>();
    const centreNode = nodes[0];
    positions.set(centreNode.id, { x: -centreNode.width / 2, y: -centreNode.height / 2 });
    if (nodes.length === 1) return positions;

    const remaining = nodes.slice(1);
    const sectorAngle = mode === "fan" ? (Math.PI * 2) / 3 : Math.PI * 2;
    let cursor = 0;
    let radius = Math.max(centreNode.width, centreNode.height) / 2 + MIN_GAP;
    let bandIndex = 0;

    while (cursor < remaining.length) {
        const candidates = remaining.slice(cursor);
        const averageWidth = average(candidates.slice(0, 12).map((node) => node.width));
        const estimatedCapacity = Math.max(mode === "fan" ? 3 : 6, Math.floor((sectorAngle * radius) / Math.max(averageWidth + MIN_GAP, 1)) + (mode === "fan" ? 1 : 0));
        const count = Math.min(candidates.length, estimatedCapacity);
        const band = candidates.slice(0, count);
        const startAngle = mode === "fan" ? Math.PI / 2 - sectorAngle / 2 : -Math.PI / 2;
        const angularStep = count <= 1 ? 0 : mode === "fan" ? sectorAngle / Math.max(count - 1, 1) : sectorAngle / count;
        let bandPositions = polarBandPositions(band, radius, startAngle, angularStep);
        while (polarBandOverlaps(nodes, positions, band, bandPositions)) {
            radius += Math.max(8, MIN_GAP / 2);
            bandPositions = polarBandPositions(band, radius, startAngle, angularStep);
        }
        band.forEach((node) => positions.set(node.id, bandPositions.get(node.id)!));
        cursor += count;
        bandIndex += 1;
        const bandHeight = Math.max(...band.map((node) => node.height));
        radius += bandHeight + MIN_GAP + (bandIndex % 2 ? MIN_GAP / 2 : 0);
    }
    return positions;
}

function polarBandPositions(nodes: SizedNode[], radius: number, startAngle: number, angularStep: number) {
    const positions = new Map<string, ArrangementPoint>();
    nodes.forEach((node, index) => {
        const angle = nodes.length === 1 ? Math.PI / 2 : startAngle + angularStep * index;
        positions.set(node.id, { x: Math.cos(angle) * radius - node.width / 2, y: Math.sin(angle) * radius - node.height / 2 });
    });
    return positions;
}

function polarBandOverlaps(allNodes: SizedNode[], placed: Map<string, ArrangementPoint>, band: SizedNode[], bandPositions: Map<string, ArrangementPoint>) {
    const sizeById = new Map(allNodes.map((node) => [node.id, node]));
    const occupied = Array.from(placed.entries()).flatMap(([id, position]) => {
        const node = sizeById.get(id);
        return node ? [{ ...node, position }] : [];
    });
    const next = band.map((node) => ({ ...node, position: bandPositions.get(node.id)! }));
    for (let left = 0; left < next.length; left += 1) {
        if (occupied.some((node) => nodeRectsOverlap(next[left], node, PLACEMENT_MIN_GAP))) return true;
        for (let right = left + 1; right < next.length; right += 1) {
            if (nodeRectsOverlap(next[left], next[right], PLACEMENT_MIN_GAP)) return true;
        }
    }
    return false;
}

function radialOrder(nodes: SizedNode[], edges: ArrangementEdge[]) {
    const ids = new Set(nodes.map((node) => node.id));
    const internalEdges = edges.filter((edge) => edge.source !== edge.target && ids.has(edge.source) && ids.has(edge.target));
    const depth = internalEdges.length ? resolveFlowDepth(nodes, internalEdges) : new Map<string, number>();
    return [...nodes].sort((left, right) => (depth.get(left.id) || 0) - (depth.get(right.id) || 0) || right.width * right.height - left.width * left.height || left.id.localeCompare(right.id, undefined, { numeric: true }));
}

function layoutPack(nodes: SizedNode[], gap: number) {
    const ordered = [...nodes].sort((left, right) => right.height - left.height || right.width - left.width || left.id.localeCompare(right.id));
    const totalArea = ordered.reduce((total, node) => total + (node.width + gap) * (node.height + gap), 0);
    const widest = Math.max(...ordered.map((node) => node.width));
    const targetWidth = Math.max(Math.sqrt(totalArea * 1.2), widest);
    const positions = new Map<string, ArrangementPoint>();
    let cursorX = 0;
    let cursorY = 0;
    let shelfHeight = 0;
    for (const node of ordered) {
        if (cursorX > 0 && cursorX + node.width > targetWidth) {
            cursorX = 0;
            cursorY += shelfHeight + gap;
            shelfHeight = 0;
        }
        positions.set(node.id, { x: cursorX, y: cursorY });
        cursorX += node.width + gap;
        shelfHeight = Math.max(shelfHeight, node.height);
    }
    return positions;
}

function layoutFlow(nodes: SizedNode[], gap: number, edges: ArrangementEdge[]) {
    const ids = new Set(nodes.map((node) => node.id));
    const internal = edges.filter((edge) => edge.source !== edge.target && ids.has(edge.source) && ids.has(edge.target));
    const depth = resolveFlowDepth(nodes, internal);
    const columns = new Map<number, SizedNode[]>();
    for (const node of readingOrder(nodes)) {
        const column = depth.get(node.id) ?? 0;
        const bucket = columns.get(column);
        if (bucket) bucket.push(node);
        else columns.set(column, [node]);
    }
    const positions = new Map<string, ArrangementPoint>();
    let cursorX = 0;
    for (const column of Array.from(columns.keys()).sort((left, right) => left - right)) {
        const bucket = columns.get(column) || [];
        const columnWidth = Math.max(...bucket.map((node) => node.width));
        let cursorY = 0;
        for (const node of bucket) {
            positions.set(node.id, { x: cursorX + (columnWidth - node.width) / 2, y: cursorY });
            cursorY += node.height + gap;
        }
        cursorX += columnWidth + gap * 3;
    }
    return positions;
}

function resolveFlowDepth(nodes: SizedNode[], edges: ArrangementEdge[]) {
    const incoming = new Map<string, number>();
    const outgoing = new Map<string, string[]>();
    for (const node of nodes) {
        incoming.set(node.id, 0);
        outgoing.set(node.id, []);
    }
    const seen = new Set<string>();
    for (const edge of edges) {
        const key = `${edge.source}->${edge.target}`;
        if (seen.has(key)) continue;
        seen.add(key);
        outgoing.get(edge.source)?.push(edge.target);
        incoming.set(edge.target, (incoming.get(edge.target) || 0) + 1);
    }
    const depth = new Map<string, number>();
    const queue: string[] = [];
    for (const node of nodes) {
        if ((incoming.get(node.id) || 0) === 0) {
            depth.set(node.id, 0);
            queue.push(node.id);
        }
    }
    while (queue.length) {
        const current = queue.shift() as string;
        const currentDepth = depth.get(current) || 0;
        for (const target of outgoing.get(current) || []) {
            depth.set(target, Math.max(depth.get(target) ?? 0, currentDepth + 1));
            const remaining = (incoming.get(target) || 0) - 1;
            incoming.set(target, remaining);
            if (remaining === 0) queue.push(target);
        }
    }
    const resolvedMax = depth.size ? Math.max(...depth.values()) : -1;
    let cycleColumn = resolvedMax + 1;
    for (const node of nodes) {
        if (depth.has(node.id)) continue;
        depth.set(node.id, cycleColumn);
        cycleColumn += 1;
    }
    return depth;
}

function recentre(layout: Map<string, ArrangementPoint>, centre: ArrangementPoint, nodes: SizedNode[]) {
    const sizeById = new Map(nodes.map((node) => [node.id, node]));
    let minX = Infinity;
    let minY = Infinity;
    let maxX = -Infinity;
    let maxY = -Infinity;
    for (const [id, point] of layout) {
        const node = sizeById.get(id);
        if (!node) continue;
        minX = Math.min(minX, point.x);
        minY = Math.min(minY, point.y);
        maxX = Math.max(maxX, point.x + node.width);
        maxY = Math.max(maxY, point.y + node.height);
    }
    if (!Number.isFinite(minX)) return layout;
    const shiftX = centre.x - (minX + maxX) / 2;
    const shiftY = centre.y - (minY + maxY) / 2;
    const shifted = new Map<string, ArrangementPoint>();
    for (const [id, point] of layout) shifted.set(id, { x: point.x + shiftX, y: point.y + shiftY });
    return shifted;
}

function sizedNodes(nodes: ArrangementRect[]): SizedNode[] {
    return nodes
        .filter((node) => typeof node.id === "string" && node.id)
        .map((node) => ({
            id: node.id,
            width: Math.max(node.width || 0, 1),
            height: Math.max(node.height || 0, 1),
            position: { x: node.position.x, y: node.position.y },
        }));
}

function normalizedGap() {
    return Math.min(MAX_ARRANGE_GAP, Math.max(MIN_ARRANGE_GAP, MIN_GAP));
}

function cumulativeOffsets(sizes: number[], gap: number) {
    const offsets: number[] = [];
    let cursor = 0;
    for (const size of sizes) {
        offsets.push(cursor);
        cursor += size + gap;
    }
    return offsets;
}

function average(values: number[]) {
    return values.reduce((total, value) => total + value, 0) / Math.max(values.length, 1);
}

function boundsCentre(nodes: SizedNode[]) {
    const minX = Math.min(...nodes.map((node) => node.position.x));
    const minY = Math.min(...nodes.map((node) => node.position.y));
    const maxX = Math.max(...nodes.map((node) => node.position.x + node.width));
    const maxY = Math.max(...nodes.map((node) => node.position.y + node.height));
    return { x: (minX + maxX) / 2, y: (minY + maxY) / 2 };
}

// ── 全画布整理（左下「整理」与 Alt/Option+Shift+F）──────────────────────────────
// 与选区排列不同：只移动没有 parentId 的顶层节点，按连线划分连通分量，
// 每组内部按分层方向（RIGHT）布局，再按固定组间距与行宽上限排布各组。
// 参数来自高保真研究（controls.md「自动整理的输入、输出和撤回」）：
// 层内节点间距 100、层间距 200、组间距 150、行宽上限 3200、坐标对齐 12。

export const CANVAS_GRAPH_NODE_GAP = 100;
export const CANVAS_GRAPH_LAYER_GAP = 200;
export const CANVAS_GRAPH_GROUP_GAP = 150;
export const CANVAS_GRAPH_ROW_WIDTH = 3200;
export const CANVAS_GRAPH_GRID = 12;
const CANVAS_GRAPH_ROW_TOLERANCE = 1;
const CANVAS_GRAPH_POSITION_TOLERANCE = 0.5;
const CANVAS_GRAPH_PARENT_DEPTH = 256;

type ArrangementGroup = { key: string; nodes: ArrangementGraphRect[]; edges: ArrangementEdge[] };
type LocalLayout = { positions: Map<string, ArrangementPoint>; width: number; height: number };

function graphRootOf(startId: string, byId: Map<string, ArrangementGraphRect>, topLevel: Map<string, ArrangementGraphRect>): string | undefined {
    const visited = new Set<string>();
    let currentId: string | undefined = startId;
    for (let step = 0; step <= CANVAS_GRAPH_PARENT_DEPTH && currentId; step += 1) {
        if (visited.has(currentId)) return undefined;
        visited.add(currentId);
        const node = byId.get(currentId);
        if (!node) return undefined;
        if (node.parentId) {
            currentId = node.parentId;
            continue;
        }
        if (node.batchRootId && node.batchRootId !== node.id && byId.has(node.batchRootId)) {
            currentId = node.batchRootId;
            continue;
        }
        return topLevel.has(node.id) ? node.id : undefined;
    }
    return undefined;
}

/** 纵向排序；纵差不超过 1 视为同一行并按横向位置排序，保证比较关系可传递。 */
function sortByRows<T>(items: readonly T[], yOf: (item: T) => number, xOf: (item: T) => number, idOf: (item: T) => string): T[] {
    const ordered = [...items].sort((left, right) => yOf(left) - yOf(right) || xOf(left) - xOf(right) || idOf(left).localeCompare(idOf(right)));
    const rows: { anchor: number; items: T[] }[] = [];
    for (const item of ordered) {
        const last = rows[rows.length - 1];
        if (!last || yOf(item) - last.anchor > CANVAS_GRAPH_ROW_TOLERANCE) rows.push({ anchor: yOf(item), items: [item] });
        else last.items.push(item);
    }
    return rows.flatMap((row) => row.items.sort((left, right) => xOf(left) - xOf(right) || yOf(left) - yOf(right) || idOf(left).localeCompare(idOf(right))));
}

function roundToGrid(value: number) {
    return Math.round(value / CANVAS_GRAPH_GRID) * CANVAS_GRAPH_GRID;
}

function createUnionFind(ids: Iterable<string>) {
    const parent = new Map<string, string>();
    for (const id of ids) parent.set(id, id);
    const find = (id: string): string => {
        let root = id;
        while (parent.get(root) !== root && parent.get(root) !== undefined) root = parent.get(root)!;
        let cursor = id;
        while (cursor !== root) {
            const next = parent.get(cursor)!;
            parent.set(cursor, root);
            cursor = next;
        }
        return root;
    };
    const union = (left: string, right: string) => {
        const a = find(left);
        const b = find(right);
        if (a !== b) parent.set(b, a);
    };
    return { find, union };
}

/**
 * 按有向连线分层求解一个连通分量。仓库不引入 ELK 构建依赖，这里用确定性的
 * 分层实现（DFS 去环 → 最长路径分层 → 重心法减交叉 → 等距落位），几何参数与
 * 分层方向与目标一致：RIGHT、层内间距 100、层间距 200、内边距 0。
 */
function layoutLayeredGroup(nodes: ArrangementGraphRect[], edges: ArrangementEdge[]): LocalLayout {
    const byId = new Map(nodes.map((node) => [node.id, node]));
    const originalIndex = new Map(nodes.map((node, index) => [node.id, index]));
    const outgoing = new Map<string, string[]>(nodes.map((node) => [node.id, []]));
    const deduped = new Set<string>();
    for (const edge of edges) {
        if (edge.source === edge.target || !byId.has(edge.source) || !byId.has(edge.target)) continue;
        const key = `${edge.source}\u0000${edge.target}`;
        if (deduped.has(key)) continue;
        deduped.add(key);
        outgoing.get(edge.source)!.push(edge.target);
    }

    // 贪心 DFS 去掉回边，保留原连线方向；同一对端点的平行同向边只计一次。
    const state = new Map<string, 1 | 2>();
    const acyclic: ArrangementEdge[] = [];
    const visit = (id: string) => {
        state.set(id, 1);
        for (const target of outgoing.get(id) || []) {
            const targetState = state.get(target);
            if (targetState === 1) continue;
            if (!targetState) visit(target);
            acyclic.push({ source: id, target });
        }
        state.set(id, 2);
    };
    for (const node of nodes) if (!state.get(node.id)) visit(node.id);

    const children = new Map<string, string[]>(nodes.map((node) => [node.id, []]));
    const parents = new Map<string, string[]>(nodes.map((node) => [node.id, []]));
    const indegree = new Map<string, number>(nodes.map((node) => [node.id, 0]));
    for (const edge of acyclic) {
        children.get(edge.source)!.push(edge.target);
        parents.get(edge.target)!.push(edge.source);
        indegree.set(edge.target, indegree.get(edge.target)! + 1);
    }

    const rank = new Map<string, number>(nodes.map((node) => [node.id, 0]));
    const queue = nodes
        .filter((node) => indegree.get(node.id) === 0)
        .sort((left, right) => originalIndex.get(left.id)! - originalIndex.get(right.id)!)
        .map((node) => node.id);
    while (queue.length) {
        const current = queue.shift()!;
        for (const target of children.get(current)!) {
            rank.set(target, Math.max(rank.get(target)!, rank.get(current)! + 1));
            const remaining = indegree.get(target)! - 1;
            indegree.set(target, remaining);
            if (remaining === 0) queue.push(target);
        }
    }

    const maxRank = Math.max(0, ...rank.values());
    const layers: string[][] = Array.from({ length: maxRank + 1 }, () => []);
    for (const node of nodes) layers[rank.get(node.id)!].push(node.id);
    for (const layer of layers) layer.sort((left, right) => originalIndex.get(left)! - originalIndex.get(right)!);

    const positionInLayer = () => {
        const index = new Map<string, number>();
        layers.forEach((layer) => layer.forEach((id, position) => index.set(id, position)));
        return index;
    };
    const reorderByBarycentre = (layerIndex: number, neighbours: Map<string, string[]>, referenceIndex: Map<string, number>) => {
        const layer = layers[layerIndex];
        const weights = new Map<string, number>();
        for (const id of layer) {
            const adjacent = neighbours.get(id) || [];
            let total = 0;
            let count = 0;
            for (const neighbour of adjacent) {
                const position = referenceIndex.get(neighbour);
                if (position === undefined) continue;
                total += position;
                count += 1;
            }
            weights.set(id, count ? total / count : Number.POSITIVE_INFINITY);
        }
        layers[layerIndex] = [...layer].sort((left, right) => weights.get(left)! - weights.get(right)! || originalIndex.get(left)! - originalIndex.get(right)!);
    };
    // 下扫按前驱重心、上扫按后继重心，各一遍足够消除大多数交叉且保持确定性。
    let index = positionInLayer();
    for (let layerIndex = 1; layerIndex < layers.length; layerIndex += 1) {
        reorderByBarycentre(layerIndex, parents, index);
        index = positionInLayer();
    }
    for (let layerIndex = layers.length - 2; layerIndex >= 0; layerIndex -= 1) {
        reorderByBarycentre(layerIndex, children, index);
        index = positionInLayer();
    }

    const layerWidths = layers.map((layer) => Math.max(...layer.map((id) => byId.get(id)!.width)));
    const layerHeights = layers.map((layer) => layer.reduce((total, id, position) => total + byId.get(id)!.height + (position ? CANVAS_GRAPH_NODE_GAP : 0), 0));
    const height = Math.max(...layerHeights);
    const positions = new Map<string, ArrangementPoint>();
    let layerX = 0;
    layers.forEach((layer, layerIndex) => {
        let cursorY = (height - layerHeights[layerIndex]) / 2;
        for (const id of layer) {
            const node = byId.get(id)!;
            positions.set(id, { x: layerX + (layerWidths[layerIndex] - node.width) / 2, y: cursorY });
            cursorY += node.height + CANVAS_GRAPH_NODE_GAP;
        }
        layerX += layerWidths[layerIndex] + CANVAS_GRAPH_LAYER_GAP;
    });
    return { positions, width: layerX - CANVAS_GRAPH_LAYER_GAP, height };
}

/**
 * 自动整理全画布。返回仅包含位置确实发生变化（任一轴差值 > 0.5）的顶层节点；
 * 子节点不单独移动，连线两端沿 parentId 提升到根后参与分组。
 */
export function arrangeCanvasByConnections(nodes: readonly ArrangementGraphRect[], edges: readonly ArrangementEdge[]): Map<string, ArrangementPoint> {
    const result = new Map<string, ArrangementPoint>();
    const byId = new Map<string, ArrangementGraphRect>();
    for (const node of nodes) {
        if (typeof node.id !== "string" || !node.id) continue;
        byId.set(node.id, { ...node, width: Math.max(node.width || 0, 1), height: Math.max(node.height || 0, 1), position: { x: node.position.x, y: node.position.y } });
    }
    const topLevel = new Map<string, ArrangementGraphRect>();
    for (const node of byId.values()) if (!node.parentId && !node.batchRootId) topLevel.set(node.id, node);
    if (topLevel.size <= 1) return result;

    const unionFind = createUnionFind(topLevel.keys());
    const liftedEdges: ArrangementEdge[] = [];
    for (const edge of edges) {
        const sourceRoot = graphRootOf(edge.source, byId, topLevel);
        const targetRoot = graphRootOf(edge.target, byId, topLevel);
        if (!sourceRoot || !targetRoot || sourceRoot === targetRoot) continue;
        unionFind.union(sourceRoot, targetRoot);
        liftedEdges.push({ source: sourceRoot, target: targetRoot });
    }

    const components = new Map<string, ArrangementGraphRect[]>();
    for (const node of topLevel.values()) {
        const key = unionFind.find(node.id);
        const bucket = components.get(key);
        if (bucket) bucket.push(node);
        else components.set(key, [node]);
    }
    const groupsByKey = new Map<string, ArrangementGroup & LocalLayout>();
    for (const [key, componentNodes] of components) {
        const ordered = sortByRows(
            componentNodes,
            (node) => node.position.y,
            (node) => node.position.x,
            (node) => node.id,
        );
        const orderedIds = new Set(ordered.map((node) => node.id));
        const groupEdges = liftedEdges.filter((edge) => orderedIds.has(edge.source) && orderedIds.has(edge.target));
        const layout = layoutLayeredGroup(ordered, groupEdges);
        groupsByKey.set(key, { key, nodes: ordered, edges: groupEdges, ...layout });
    }
    const groups = sortByRows(
        [...groupsByKey.values()],
        (group) => Math.min(...group.nodes.map((node) => node.position.y)),
        (group) => Math.min(...group.nodes.map((node) => node.position.x)),
        (group) => group.key,
    );

    const allTopNodes = [...topLevel.values()];
    const originX = roundToGrid(Math.min(...allTopNodes.map((node) => node.position.x)));
    const originY = roundToGrid(Math.min(...allTopNodes.map((node) => node.position.y)));
    let cursorX = originX;
    let cursorY = originY;
    let rowHeight = 0;
    let rowHasGroups = false;
    for (const group of groups) {
        if (rowHasGroups && cursorX + group.width > originX + CANVAS_GRAPH_ROW_WIDTH) {
            cursorY += rowHeight + CANVAS_GRAPH_GROUP_GAP;
            cursorX = originX;
            rowHeight = 0;
            rowHasGroups = false;
        }
        for (const node of group.nodes) {
            const local = group.positions.get(node.id);
            if (!local) continue;
            const nextX = roundToGrid(cursorX + local.x);
            const nextY = roundToGrid(cursorY + local.y);
            if (Math.abs(nextX - node.position.x) > CANVAS_GRAPH_POSITION_TOLERANCE || Math.abs(nextY - node.position.y) > CANVAS_GRAPH_POSITION_TOLERANCE) {
                result.set(node.id, { x: nextX, y: nextY });
            }
        }
        cursorX += group.width + CANVAS_GRAPH_GROUP_GAP;
        rowHeight = Math.max(rowHeight, group.height);
        rowHasGroups = true;
    }
    return result;
}

/**
 * 在顶层根整理结果之上带出跟随位移：父链后代（框架子节点等）与批次子项
 * （metadata.batchRootId 指向同一顶层根）都与根节点平移相同向量，保持内部相对布局。
 * 返回的 Map 包含根节点和所有实际移动的子项；未移动的根及其子项不出现。
 */
export function arrangeCanvasGraphWithChildren(nodes: readonly ArrangementGraphRect[], edges: readonly ArrangementEdge[]): Map<string, ArrangementPoint> {
    const result = new Map<string, ArrangementPoint>();
    const byId = new Map<string, ArrangementGraphRect>();
    for (const node of nodes) {
        if (typeof node.id !== "string" || !node.id) continue;
        byId.set(node.id, { ...node, width: Math.max(node.width || 0, 1), height: Math.max(node.height || 0, 1), position: { x: node.position.x, y: node.position.y } });
    }
    const topLevel = new Map<string, ArrangementGraphRect>();
    for (const node of byId.values()) if (!node.parentId && !node.batchRootId) topLevel.set(node.id, node);
    if (topLevel.size <= 1) return result;
    const movedRoots = arrangeCanvasByConnections(nodes, edges);
    if (!movedRoots.size) return result;
    const rootDeltas = new Map<string, ArrangementPoint>();
    for (const [rootId, position] of movedRoots) {
        const root = byId.get(rootId);
        if (root) rootDeltas.set(rootId, { x: position.x - root.position.x, y: position.y - root.position.y });
    }
    for (const node of byId.values()) {
        const rootId = graphRootOf(node.id, byId, topLevel);
        const delta = rootId ? rootDeltas.get(rootId) : undefined;
        if (!delta || (delta.x === 0 && delta.y === 0)) continue;
        result.set(node.id, { x: node.position.x + delta.x, y: node.position.y + delta.y });
    }
    return result;
}

/**
 * 整理后的取景：倍率按全部边界与 padding=0.12 计算，位移让左上角距容器各边 48。
 * 与适屏（居中）不同；由页面以 300ms 动画应用到视口。
 */
export function arrangeViewportForBounds(bounds: CanvasBounds, viewportSize: CanvasViewportSize, options: { padding?: number; inset?: number } = {}): ViewportTransform {
    const padding = options.padding ?? 0.12;
    const inset = options.inset ?? 48;
    const boundsWidth = Math.max(bounds.right - bounds.left, 1);
    const boundsHeight = Math.max(bounds.bottom - bounds.top, 1);
    const availableWidth = Math.max(viewportSize.width, 1);
    const availableHeight = Math.max(viewportSize.height, 1);
    const scale = clampCanvasScale(Math.min(availableWidth / (boundsWidth * (1 + padding * 2)), availableHeight / (boundsHeight * (1 + padding * 2))));
    return { x: inset - bounds.left * scale, y: inset - bounds.top * scale, k: scale };
}
