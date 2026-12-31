/**
 * 拖拽灰罩的「保持正常」集合：只有操作对象本身，以及额外指定对象
 * （如拖连线时的悬停落点目标、帧投放目标）。有引用的节点（连线另一端）
 * 同样变灰。集合之外的节点在拖拽期间盖灰色遮罩，松手即恢复。
 */
export function canvasDragDimKeepNodeIds(input: { activeNodeIds: Iterable<string>; extraKeepNodeIds?: Iterable<string | null | undefined> }): Set<string> {
    const keep = new Set(input.activeNodeIds);
    for (const id of input.extraKeepNodeIds || []) {
        if (id) keep.add(id);
    }
    return keep;
}
