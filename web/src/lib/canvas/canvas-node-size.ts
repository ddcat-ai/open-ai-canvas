import { NODE_DEFAULT_SIZE } from "@/constant/canvas";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

export const MEDIA_NODE_MIN_SIZE = { width: 420, height: 236 } as const;
export const VIDEO_NODE_MAX_SIZE = { width: 720, height: 520 } as const;
export const IMAGE_NODE_MAX_SIZE = { width: 720, height: 520 } as const;

/** 图片预览以最大边界为准；最短边不能反过来撑大竖图或长图。 */
export function fitImageNodeSize(width: number, height: number, maxWidth: number = IMAGE_NODE_MAX_SIZE.width, maxHeight: number = IMAGE_NODE_MAX_SIZE.height) {
    const w = Number.isFinite(width) && width > 0 ? width : NODE_DEFAULT_SIZE[CanvasNodeType.Image].width;
    const h = Number.isFinite(height) && height > 0 ? height : NODE_DEFAULT_SIZE[CanvasNodeType.Image].height;
    const limit = Math.min(maxWidth / w, maxHeight / h);
    const scale = Math.min(limit, Math.max(Math.min(1, limit), 320 / Math.max(w, h)));
    return { width: w * scale, height: h * scale };
}

/** 已有节点尺寸即用户排版结果：异步产物回填只更新媒体，不重算显示尺寸；仅尺寸缺失/异常时用建议尺寸兜底。 */
export function preserveImageNodeSize(node: CanvasNodeData | null | undefined, suggested: { width: number; height: number }) {
    return node && node.width > 0 && node.height > 0 ? { width: node.width, height: node.height } : suggested;
}

/** 素材使用有界预览框，极宽文字/极窄装饰不能把整组撑大；文件比例由 object-contain 保留。 */
export function fitImageMaterialNodeSize(width: number, height: number) {
    const fitted = fitNodeSize(width, height, 720, 520, 0, 0);
    return { width: Math.max(MEDIA_NODE_MIN_SIZE.width, fitted.width), height: Math.max(MEDIA_NODE_MIN_SIZE.height, fitted.height) };
}

export function fitNodeSize(width: number, height: number, maxWidth = 720, maxHeight = 520, minWidth: number = MEDIA_NODE_MIN_SIZE.width, minHeight: number = MEDIA_NODE_MIN_SIZE.height) {
    const w = Math.max(1, width);
    const h = Math.max(1, height);
    // 媒体节点既要保留原始比例，也要给生成状态、操作按钮留下稳定的可读空间。
    const preferredScale = Math.min(1, maxWidth / w, maxHeight / h);
    const minimumScale = Math.max(minWidth / w, minHeight / h);
    const scale = Math.max(preferredScale, minimumScale);
    return { width: w * scale, height: h * scale };
}

export function nodeSizeFromRatio(size: string, baseWidth: number, baseHeight: number, image = false) {
    const raw = String(size || "").trim();
    if (!raw || raw.toLowerCase() === "auto") return null;
    let width = 0;
    let height = 0;
    const match = raw.match(/^(\d+(?:\.\d+)?)(?:x|:)(\d+(?:\.\d+)?)/i);
    if (match) {
        width = Number(match[1]);
        height = Number(match[2]);
    } else if (raw.includes("竖") || raw.includes("portrait") || raw.includes("9:16")) {
        width = 9;
        height = 16;
    } else if (raw.includes("横") || raw.includes("landscape") || raw.includes("16:9")) {
        width = 16;
        height = 9;
    } else if (raw.includes("(1:1)") || raw.includes("1:1") || raw.includes("square")) {
        width = 1;
        height = 1;
    } else if (raw.includes("3:4")) {
        width = 3;
        height = 4;
    } else if (raw.includes("4:3")) {
        width = 4;
        height = 3;
    } else if (raw.includes("2:3")) {
        width = 2;
        height = 3;
    } else if (raw.includes("3:2")) {
        width = 3;
        height = 2;
    }
    if (!Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0) return null;
    const ratio = width / Math.max(1, height);
    if (!image && (ratio < 0.25 || ratio > 4)) return { width: baseWidth, height: baseHeight };
    const candidateSize = ratio >= baseWidth / baseHeight ? { width: baseWidth, height: baseWidth / ratio } : { width: baseHeight * ratio, height: baseHeight };
    return image ? fitImageNodeSize(candidateSize.width, candidateSize.height, baseWidth, baseHeight) : fitNodeSize(candidateSize.width, candidateSize.height, baseWidth, baseHeight);
}

export function imageNodeSizeFromRatio(size: string, baseWidth = 720, baseHeight = 520) {
    return nodeSizeFromRatio(size, baseWidth, baseHeight, true);
}

/**
 * 视频节点尺寸以保存值为准，加载/首帧/元数据回来都不重算、不移位，
 * 避免用户排好的画布因比例校正变乱（画面在框内 object-contain 显示）。
 * 仅当节点尺寸缺失/异常时，才按真实画面比例给一个兜底尺寸。
 */
export function fitVideoNodeToSource(node: CanvasNodeData, sourceWidth?: number, sourceHeight?: number): CanvasNodeData {
    if (node.type !== CanvasNodeType.Video) return node;
    if (node.width > 0 && node.height > 0) return node;
    if (!sourceWidth || !sourceHeight || sourceWidth <= 1 || sourceHeight <= 1) return node;
    const upscale = Math.max(1, VIDEO_NODE_MAX_SIZE.width / sourceWidth, VIDEO_NODE_MAX_SIZE.height / sourceHeight);
    const size = fitNodeSize(sourceWidth * upscale, sourceHeight * upscale, VIDEO_NODE_MAX_SIZE.width, VIDEO_NODE_MAX_SIZE.height);
    return {
        ...node,
        width: size.width,
        height: size.height,
    };
}

/**
 * 加载已有画布时不重算节点尺寸与位置：保存时多大就是多大，
 * 用户排好的布局不能因图片/视频比例适配或最小尺寸撑大而变乱。
 * 仅当尺寸缺失/为 0 等异常时，才按原图比例、目标比例或默认尺寸兜底（位置不动）。
 * 标题修正（New Generation→图片、Video→视频）等非尺寸逻辑保留。
 */
export function ensureMediaNodeMinimumSize(node: CanvasNodeData) {
    if (node.type !== CanvasNodeType.Image && node.type !== CanvasNodeType.Video) return node;
    const title = node.title === "New Generation" ? "图片" : node.title === "Video" ? "视频" : node.title;
    if (node.width > 0 && node.height > 0) return title === node.title ? node : { ...node, title };
    const metadata = node.metadata;
    const natural = metadata?.naturalWidth && metadata.naturalHeight ? { width: metadata.naturalWidth, height: metadata.naturalHeight } : null;
    const size =
        node.type === CanvasNodeType.Image
            ? (natural ? (metadata?.imageLayerMaterial ? fitImageMaterialNodeSize(natural.width, natural.height) : fitImageNodeSize(natural.width, natural.height)) : null) ||
              (metadata?.size ? imageNodeSizeFromRatio(metadata.size) : null) ||
              NODE_DEFAULT_SIZE[CanvasNodeType.Image]
            : (natural ? fitNodeSize(natural.width, natural.height, VIDEO_NODE_MAX_SIZE.width, VIDEO_NODE_MAX_SIZE.height) : null) ||
              (metadata?.size ? nodeSizeFromRatio(metadata.size, NODE_DEFAULT_SIZE[CanvasNodeType.Video].width, NODE_DEFAULT_SIZE[CanvasNodeType.Video].height) : null) ||
              NODE_DEFAULT_SIZE[CanvasNodeType.Video];
    return { ...node, title, width: size.width, height: size.height };
}
