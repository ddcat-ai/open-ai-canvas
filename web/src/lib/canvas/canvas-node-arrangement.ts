// 原画布七种排列算法：按真实宽高避让，并保持选区包围盒中心不变。
// 这里只依赖节点 id/position/width/height，避免把原画布的状态结构带进来。

export const CANVAS_ARRANGE_MODES = ["grid", "row", "column", "fan", "ring", "pack", "flow"] as const;
export type CanvasArrangeMode = (typeof CANVAS_ARRANGE_MODES)[number];

export type ArrangementPoint = { x: number; y: number };
export type ArrangementRect = { id: string; position: ArrangementPoint; width: number; height: number };
export type ArrangementEdge = { source: string; target: string };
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

export function arrangeCanvasNodes(
    nodes: ArrangementRect[],
    edges: ArrangementEdge[],
    mode: CanvasArrangeMode,
): Map<string, ArrangementPoint> {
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
    const columnWidths = Array.from({ length: columnCount }, (_, columnIndex) =>
        Math.max(...ordered.filter((_, index) => index % columnCount === columnIndex).map((node) => node.width)),
    );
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
        const estimatedCapacity = Math.max(
            mode === "fan" ? 3 : 6,
            Math.floor((sectorAngle * radius) / Math.max(averageWidth + MIN_GAP, 1)) + (mode === "fan" ? 1 : 0),
        );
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
    return [...nodes].sort(
        (left, right) =>
            (depth.get(left.id) || 0) - (depth.get(right.id) || 0) ||
            right.width * right.height - left.width * left.height ||
            left.id.localeCompare(right.id, undefined, { numeric: true }),
    );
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
