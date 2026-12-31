// 提示词参考图卡片的命中判定：悬停高亮与松手替换必须指向同一张卡片。

export type CanvasReferenceChipTarget = {
    targetNodeId: string;
    oldNodeId: string;
    oldLabel: string;
    oldRefId: string;
    oldTitle: string;
};

/** 在参考架里按水平中心距离找最近的参考图卡片；没有卡片返回 null。 */
export function findNearestReferenceChip(shelf: HTMLElement, clientX: number): HTMLElement | null {
    let closestChip: HTMLElement | null = null;
    let minDistance = Number.POSITIVE_INFINITY;
    for (const chip of Array.from(shelf.querySelectorAll<HTMLElement>("[data-reference-chip]"))) {
        const rect = chip.getBoundingClientRect();
        const distance = Math.abs(clientX - (rect.left + rect.width / 2));
        if (distance < minDistance) {
            minDistance = distance;
            closestChip = chip;
        }
    }
    return closestChip;
}

/** 读出参考卡片上的替换目标；缺少目标节点或原节点时返回 null。 */
export function readReferenceChipTarget(chip: HTMLElement): CanvasReferenceChipTarget | null {
    const targetNodeId = chip.getAttribute("data-target-node-id");
    const oldNodeId = chip.getAttribute("data-reference-node-id");
    if (!targetNodeId || !oldNodeId) return null;
    const oldLabel = chip.getAttribute("data-reference-label") || "";
    const oldRefId = chip.getAttribute("data-reference-id") || "";
    const oldTitle = chip.getAttribute("data-reference-title") || oldLabel;
    return { targetNodeId, oldNodeId, oldLabel, oldRefId, oldTitle };
}
