import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type ConnectionHandle } from "@/types/canvas";

export function isCanvasResultMedia(node: CanvasNodeData) {
    return node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio;
}

export function canvasResultCards(root: CanvasNodeData, nodeById: Map<string, CanvasNodeData>) {
    if (!root.metadata?.isBatchRoot || !isCanvasResultMedia(root)) return [];
    const seen = new Set<string>();
    return (root.metadata.batchChildIds || []).flatMap((id) => {
        const child = nodeById.get(id);
        if (!child || id === root.id || seen.has(id) || child.type !== root.type || child.metadata?.batchRootId !== root.id) return [];
        seen.add(id);
        return [child];
    });
}

export function setCanvasResultGroupsExpanded(nodes: CanvasNodeData[], rootIds: ReadonlySet<string>, expanded: boolean) {
    const nodeById = new Map(nodes.map((node) => [node.id, node]));
    let changed = false;
    const next = nodes.map((node) => {
        if (!rootIds.has(node.id) || Boolean(node.metadata?.imageBatchExpanded) === expanded || !canvasResultCards(node, nodeById).length) return node;
        changed = true;
        return { ...node, metadata: { ...node.metadata, imageBatchExpanded: expanded } };
    });
    return changed ? next : nodes;
}

// Browsing is local UI state, separate from the persisted default result.
export function resolveCanvasResultCard(root: CanvasNodeData, cards: CanvasNodeData[], selectedId: string | null) {
    return cards.find((card) => card.id === selectedId) || cards.find((card) => card.id === root.metadata?.primaryImageId) || cards.find((card) => card.metadata?.content || card.metadata?.storageKey) || cards[0];
}

export function adjacentCanvasResultCard(cards: CanvasNodeData[], selectedId: string, direction: -1 | 1) {
    if (!cards.length) return undefined;
    const index = Math.max(
        0,
        cards.findIndex((card) => card.id === selectedId),
    );
    return cards[(index + direction + cards.length) % cards.length];
}

export function canvasExpandedResultCard(root: CanvasNodeData, cards: CanvasNodeData[]) {
    if (root.metadata?.imageLayerGroup || root.metadata?.experimentalLayerPlan) return undefined;
    return cards.find((card) => card.id === root.metadata?.primaryImageId) || cards[0];
}

export function canvasResultTarget(node: CanvasNodeData | null | undefined, nodeById: Map<string, CanvasNodeData>, activeIds: Readonly<Record<string, string>>) {
    if (!node) return null;
    const cards = canvasResultCards(node, nodeById);
    return (node.metadata?.imageBatchExpanded ? canvasExpandedResultCard(node, cards) : resolveCanvasResultCard(node, cards, activeIds[node.id] || null)) || node;
}

export function canvasResultAnchor(node: CanvasNodeData, nodeById: Map<string, CanvasNodeData>) {
    const root = node.metadata?.batchRootId ? nodeById.get(node.metadata.batchRootId) : undefined;
    if (!root) return node;
    const cards = canvasResultCards(root, nodeById);
    if (!cards.some((card) => card.id === node.id)) return node;
    // The expanded primary stays at the group's position; its backing child
    // remains data-only so rendering, tools and connections share one anchor.
    return !root.metadata?.imageBatchExpanded || canvasExpandedResultCard(root, cards)?.id === node.id ? root : node;
}

export function canvasResultOutputOffset(count: number, expanded: boolean) {
    return !expanded && count > 1 ? (count - 1) * 22 + 24 : 0;
}

export function canvasResultConnectionAnchor(node: CanvasNodeData | undefined, nodeById: Map<string, CanvasNodeData>, handleType: ConnectionHandle["handleType"]) {
    if (!node) return undefined;
    const anchor = canvasResultAnchor(node, nodeById);
    const offset = handleType === "source" ? canvasResultOutputOffset(canvasResultCards(anchor, nodeById).length, Boolean(anchor.metadata?.imageBatchExpanded)) : 0;
    return offset ? { ...anchor, width: anchor.width + offset } : anchor;
}

export function canvasResultConnectionEndpoints(connection: CanvasConnection, nodeById: Map<string, CanvasNodeData>) {
    const from = canvasResultConnectionAnchor(nodeById.get(connection.fromNodeId), nodeById, "source");
    const to = canvasResultConnectionAnchor(nodeById.get(connection.toNodeId), nodeById, "target");
    return from && to && from.id !== to.id ? { connection, from, to } : null;
}

// Tool actions keep the real result ID and media, but open beside the visible deck.
export function canvasResultAtAnchor(node: CanvasNodeData | null, nodeById: Map<string, CanvasNodeData>) {
    if (!node) return null;
    const anchor = canvasResultAnchor(node, nodeById);
    return anchor === node ? node : { ...node, position: anchor.position, width: anchor.width, height: anchor.height };
}
