/** 计算每个模型展示名（一级目录）下的模型数量，空展示名归入「未分类」。 */
export function countModelsByDisplayGroup(items: ReadonlyArray<{ displayName?: string | null }>): Map<string, number> {
    const counts = new Map<string, number>();
    for (const item of items) {
        const group = item.displayName?.trim() || "未分类";
        counts.set(group, (counts.get(group) ?? 0) + 1);
    }
    return counts;
}

/** 仅允许删除非「未分类」、当前模型数为 0 且已持久化在排序配置中的空一级目录。 */
export function canDeleteDisplayGroup(group: string, count: number, savedOrder: readonly string[], loading: boolean, loadError: string): boolean {
    if (loading || Boolean(loadError)) return false;
    if (!group || group === "未分类" || count > 0) return false;
    return savedOrder.includes(group);
}

/** 从已保存的一级目录排序数组中移除指定分组，保持其余分组顺序不变。 */
export function removeDisplayGroupFromOrder(savedOrder: readonly string[], group: string): string[] {
    return savedOrder.filter((name) => name !== group);
}
