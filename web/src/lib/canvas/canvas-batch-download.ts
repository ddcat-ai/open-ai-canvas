import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

import { buildCanvasMediaDownloadFileName } from "./canvas-media-download";

const DOWNLOADABLE_TYPES = new Set<CanvasNodeData["type"]>([
    CanvasNodeType.Image,
    CanvasNodeType.Video,
    CanvasNodeType.Audio,
]);

/**
 * Nodes that can be handed to the browser as a file download.
 *
 * The image-layer composite is skipped while it is still rendering, the same
 * guard the single-node download uses, because the visible node is not the
 * final file yet. Order follows the canvas reading order so a batch download
 * stays predictable for the user.
 */
export function downloadableCanvasMediaNodes(nodes: readonly CanvasNodeData[]): CanvasNodeData[] {
    return nodes
        .filter((node) => DOWNLOADABLE_TYPES.has(node.type))
        .filter((node) => Boolean(node.metadata?.content?.trim() || node.metadata?.storageKey?.trim()))
        .filter((node) => {
            const composite = node.metadata?.imageLayerGroup?.compositeStatus;
            return !composite || composite === "ready";
        })
        .sort((left, right) => (left.position.y - right.position.y) || (left.position.x - right.position.x));
}

export type CanvasBatchDownloadTarget = { node: CanvasNodeData; fileName: string };

/**
 * Build one file name per selected asset.
 *
 * Duplicate names are possible (same title, same day), and browsers writing two
 * downloads with the same name would silently overwrite each other, so later
 * duplicates get a numeric suffix before the extension.
 */
export function canvasBatchDownloadTargets(canvasTitle: string, nodes: readonly CanvasNodeData[], now = new Date()): CanvasBatchDownloadTarget[] {
    const used = new Map<string, number>();
    return downloadableCanvasMediaNodes(nodes).map((node) => {
        const base = buildCanvasMediaDownloadFileName(canvasTitle, node, now);
        const extensionIndex = base.lastIndexOf(".");
        const stem = extensionIndex > 0 ? base.slice(0, extensionIndex) : base;
        const extension = extensionIndex > 0 ? base.slice(extensionIndex) : "";
        const seen = used.get(base) ?? 0;
        used.set(base, seen + 1);
        return { node, fileName: seen === 0 ? base : `${stem}_${seen + 1}${extension}` };
    });
}
