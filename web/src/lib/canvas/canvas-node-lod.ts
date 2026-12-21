import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

export type CanvasNodeRenderLOD = "shell" | "preview" | "full";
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
