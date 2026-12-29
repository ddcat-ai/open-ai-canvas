export type CanvasNodeStackOrder = string[];

// 空间查询先保留可见节点，再补缓冲和手势预览。绘制前恢复文档顺序，
// 避免视口边界移动时改变遮挡关系或重排已挂载的媒体元素。
export function inCanvasPaintOrder<T>(items: T[], rank: ReadonlyMap<string, number>, id: (item: T) => string): T[] {
    const index = (item: T) => rank.get(id(item)) ?? Number.MAX_SAFE_INTEGER;
    for (let i = 1; i < items.length; i++) {
        if (index(items[i - 1]) > index(items[i])) return [...items].sort((a, b) => index(a) - index(b));
    }
    return items;
}

/**
 * Keeps the most recently interacted node at the end of the paint order.
 * This is session-local UI state and is intentionally not persisted with the
 * canvas document.
 */
export function bringCanvasNodeToFront(order: CanvasNodeStackOrder, nodeId: string): CanvasNodeStackOrder {
    if (!nodeId) return order;
    if (order.at(-1) === nodeId) return order;
    return [...order.filter((id) => id !== nodeId), nodeId];
}

/**
 * Applies the interaction order while preserving the relative order of nodes
 * that have not been interacted with yet.
 */
export function sortCanvasNodesByStackOrder<T extends { id: string }>(nodes: T[], order: CanvasNodeStackOrder): T[] {
    if (nodes.length < 2 || order.length === 0) return nodes;
    const rankById = new Map(order.map((id, index) => [id, index]));
    return nodes
        .map((node, index) => ({ node, index, rank: rankById.get(node.id) ?? -1 }))
        .sort((left, right) => left.rank - right.rank || left.index - right.index)
        .map(({ node }) => node);
}
