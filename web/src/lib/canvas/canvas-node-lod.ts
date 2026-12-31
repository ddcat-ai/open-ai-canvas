import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import { canvasNodeVideoPreviewReference } from "./canvas-media-preview";
import { intersectsCanvasBounds } from "./canvas-node-visibility";
import { canvasNodeBounds, type CanvasSpatialBounds } from "./canvas-spatial-index";

export type CanvasNodeRenderLOD = "shell" | "preview" | "compact" | "full";
export const CANVAS_THUMBNAIL_WIDTH = 128;
export const CANVAS_BATCH_PREVIEW_LIMIT = 2;

// Hysteresis prevents mounting/unmounting editors around the overview boundary.
export function canvasOverviewMode(scale: number, previous: boolean) {
    return previous ? scale < 0.27 : scale < 0.23;
}

// 小图的屏幕宽度容不下标题与尺寸。保留原图片，交互时再挂载控件。
export function compactCanvasImage(node: CanvasNodeData, scale: number) {
    if (node.type !== CanvasNodeType.Image || node.width * scale >= CANVAS_THUMBNAIL_WIDTH) return false;
    const meta = node.metadata;
    if (!meta?.content && !meta?.storageKey) return false;
    if (meta.isBatchRoot || meta.imageLayer || meta.imageLayerGroup || meta.fileUpload) return false;
    return meta.status !== "loading" && meta.status !== "error";
}

export function resolveCanvasNodeLOD(overview: boolean, inView: boolean, inEntry: boolean, editing: boolean): CanvasNodeRenderLOD {
    if (editing) return "full";
    if (inView) return overview ? "preview" : "full";
    return inEntry ? "preview" : "shell";
}

export function canDeferMediaControls(node: CanvasNodeData) {
    const meta = node.metadata;
    if (!(meta?.content || meta?.storageKey) || meta.status === "loading" || meta.status === "error" || meta.fileUpload || meta.locked) return false;
    if (meta.isBatchRoot || meta.batchRootId || meta.imageLayer || meta.imageLayerGroup || meta.layerExtraction || meta.workflowKind || meta.previsSceneId) return false;
    // 没有海报的视频仍要走原有的首帧提取流程。
    return node.type === CanvasNodeType.Image || (node.type === CanvasNodeType.Video && Boolean(canvasNodeVideoPreviewReference(node)));
}

export type CanvasMediaDensity = { dense: boolean; small: ReadonlySet<string> };

// 分别给屏内媒体数量和投影尺寸设置滞回区间，缓冲区预取不影响屏内控件。
export function canvasMediaDensity(nodes: readonly CanvasNodeData[], view: CanvasSpatialBounds, scale: number, previous: CanvasMediaDensity): CanvasMediaDensity {
    const small = new Set<string>();
    let count = 0;
    for (const node of nodes) {
        if (node.type !== CanvasNodeType.Image && node.type !== CanvasNodeType.Video) continue;
        if (!intersectsCanvasBounds(canvasNodeBounds(node), view) || !canDeferMediaControls(node)) continue;
        count++;
        const longEdge = Math.max(node.width, node.height) * scale;
        if (previous.small.has(node.id) ? longEdge <= 260 : longEdge < 220) small.add(node.id);
    }
    return { dense: count >= (previous.dense ? 28 : 36), small };
}
