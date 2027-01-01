import { canvasResultTarget } from "@/lib/canvas/canvas-result-deck";
import { canvasNodeBounds } from "@/lib/canvas/canvas-spatial-index";
import { CanvasNodeType, type CanvasNodeData, type Position } from "@/types/canvas";

export type CharacterMediaDrop = { source: CanvasNodeData; target: CanvasNodeData };

export function canBindCharacterMedia(source: CanvasNodeData, target: CanvasNodeData) {
    return (
        source.id !== target.id &&
        (source.type === CanvasNodeType.Image || source.type === CanvasNodeType.Audio) &&
        !source.metadata?.workflowKind &&
        !source.metadata?.locked &&
        source.metadata?.status !== "loading" &&
        source.metadata?.status !== "error" &&
        Boolean(source.metadata?.storageKey || source.metadata?.content) &&
        target.metadata?.workflowKind === "character" &&
        Boolean(target.metadata.characterAssetId) &&
        !target.metadata.locked &&
        target.metadata.characterVersionPolicy !== "pinned"
    );
}

export function findCharacterMediaDrop(nodes: CanvasNodeData[], draggedIds: string[], point: Position, activeIds: Readonly<Record<string, string>> = {}): CharacterMediaDrop | null {
    if (draggedIds.length !== 1) return null;
    const byId = new Map(nodes.map((node) => [node.id, node]));
    const source = canvasResultTarget(byId.get(draggedIds[0]), byId, activeIds);
    if (!source) return null;
    for (let index = nodes.length - 1; index >= 0; index--) {
        const target = nodes[index];
        if (!canBindCharacterMedia(source, target)) continue;
        const bounds = canvasNodeBounds(target);
        if (point.x >= bounds.left && point.x <= bounds.right && point.y >= bounds.top && point.y <= bounds.bottom) return { source, target };
    }
    return null;
}
