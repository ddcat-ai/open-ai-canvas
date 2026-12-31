import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

export const CANVAS_NODE_TITLE_FONT_SIZE = 13;
export const CANVAS_NODE_TITLE_MAX_SCALE = 2;

/** 浮动标题的屏幕相对系数，用于不依赖倍率的点击区域判断。 */
export const canvasNodeTitleScale = (zoom: number) => Math.min(1 / Math.max(Number.isFinite(zoom) ? zoom : 1, 0.05), CANVAS_NODE_TITLE_MAX_SCALE);

/**
 * 标题体位于世界坐标，由 `--canvas-title-scale` 做反向补偿。
 * 宽度同时除以这一系数，任意倍率下屏幕宽都与节点一致，不越出卡片。
 */
export function canvasNodeTitleMetrics(width: number, zoom: number) {
    const scale = canvasNodeTitleScale(zoom);
    const screenWidth = Math.max(0, width) * Math.max(zoom, 0.05);
    return {
        scale,
        screenWidth,
        compensatedWidth: Math.max(0, width) / scale,
        textMaxWidth: Math.max(0, width - 20) / scale,
        showIcon: screenWidth >= 100,
        showDimensions: screenWidth >= 176,
    };
}

const DARK_NODE = { surface: "#171717", reservedSurface: "#262626", border: "transparent", divider: "#363636", selectedBorder: "#a8a8a8" } as const;
const LIGHT_NODE = { surface: "#ffffff", reservedSurface: "#ffffff", border: "transparent", divider: "#e3e3e3", selectedBorder: "#919191" } as const;

/** 普通卡、脚本与待出图媒体的表面、分隔线和选中描边角色。 */
export function canvasNodePalette(theme: "light" | "dark") {
    return theme === "dark" ? DARK_NODE : LIGHT_NODE;
}

/** 保留媒体矩形原尺寸，边框底板向外各扩 1px，主体不因描边被吃掉。 */
export function canvasNodePreservesMediaSize(node: Pick<CanvasNodeData, "type" | "metadata">) {
    return (node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Video) && Boolean(node.metadata?.content || node.metadata?.storageKey);
}

const MEDIA_INTERACTIVE_SELECTOR = "button,a,input,textarea,select,label,[role='button'],[contenteditable]:not([contenteditable='false']),[data-canvas-no-zoom],[data-canvas-node-toolbar]";

/** 双击聚焦只作用于图片主体，不响应编辑控件或节点工具条。 */
export function isCanvasNodeMediaInteractiveTarget(target: EventTarget | null) {
    const element = target as { closest?: (selector: string) => unknown } | null;
    return Boolean(element && typeof element.closest === "function" && element.closest(MEDIA_INTERACTIVE_SELECTOR));
}
