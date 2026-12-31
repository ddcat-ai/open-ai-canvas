import { CANVAS_MAX_SCALE, CANVAS_MIN_SCALE } from "./canvas-viewport";

export type CanvasViewPillOrientation = "horizontal" | "vertical";
export type CanvasZoomScaleMode = "live" | "step";

/** 横排收起、竖排展开之间保留的滞回量（px）。 */
export const CANVAS_VIEW_PILL_HYSTERESIS = 24;
/** 横排收起前在所需宽度之外还要预留的净空。 */
export const CANVAS_VIEW_PILL_COLLAPSE_SLACK = 16;
export const CANVAS_ZOOM_PERCENT_MIN = Math.round(CANVAS_MIN_SCALE * 100);
export const CANVAS_ZOOM_PERCENT_MAX = Math.round(CANVAS_MAX_SCALE * 100);
/** 菜单加减与快捷键每次缩放的倍率。 */
export const CANVAS_ZOOM_STEP = 1.2;
export const CANVAS_VIEW_MENU_MS = 100;
export const CANVAS_VIEW_FLIP_MS = 280;
export const CANVAS_VIEW_FLIP_EASING = "cubic-bezier(.215,.61,.355,1)";
export const CANVAS_VIEW_MENU_EASING = [0, 0, 0.2, 1] as const;

/**
 * 工具条换向判定。W 为实测横排宽度（含三位数扩展与功能增减），A 为可用宽度：
 * - 横排且 A < W + 16 时收起为竖排；
 * - 竖排且 A >= W + 40 时恢复横排（两阈值相差 24，形成滞回）；
 * - W 未测出（<=0）时保持当前方向。
 */
export function resolveCanvasViewPillOrientation(current: CanvasViewPillOrientation, measuredWidth: number, availableWidth: number): CanvasViewPillOrientation {
    if (!(measuredWidth > 0) || !Number.isFinite(availableWidth)) return current;
    if (current === "horizontal") return availableWidth < measuredWidth + CANVAS_VIEW_PILL_COLLAPSE_SLACK ? "vertical" : "horizontal";
    return availableWidth >= measuredWidth + CANVAS_VIEW_PILL_COLLAPSE_SLACK + CANVAS_VIEW_PILL_HYSTERESIS ? "horizontal" : "vertical";
}

/**
 * 可用宽度预算：先扣画布两侧的 16；若迷你剪辑面板与底条高度区间相交，
 * 再与“面板左缘到工具栏左缘的非负距离”取小值。
 */
export function canvasViewPillAvailableWidth(input: { canvasWidth: number; toolbarLeft: number; toolbarTop: number; toolbarBottom: number; clipPanels?: readonly { left: number; right: number; top: number; bottom: number }[] }) {
    let available = Math.max(0, input.canvasWidth - 16);
    for (const panel of input.clipPanels || []) {
        if (panel.right <= panel.left || panel.bottom <= panel.top) continue;
        const overlapsToolbarVertically = panel.top < input.toolbarBottom && panel.bottom > input.toolbarTop;
        if (!overlapsToolbarVertically) continue;
        available = Math.min(available, Math.max(0, panel.left - input.toolbarLeft));
    }
    return Math.max(0, available);
}

/** 数字输入只保留数字：粘贴 `38.5%` 得到 `385`，不做浮点解析。 */
export function sanitizeCanvasZoomInput(value: string) {
    return value.replace(/\D/g, "");
}

/**
 * 解析并校验缩放输入。未改动、空串或钳制后与当前读数相同返回 null（不提交）；
 * 否则返回 0.05–8 之间的倍率。调用方仅在失焦或非合成态 Enter 时调用。
 */
export function resolveCanvasZoomInputCommit(raw: string, currentPercent: number): number | null {
    const digits = sanitizeCanvasZoomInput(raw);
    if (!digits) return null;
    const parsed = Number.parseInt(digits, 10);
    if (!Number.isFinite(parsed)) return null;
    const percent = Math.min(CANVAS_ZOOM_PERCENT_MAX, Math.max(CANVAS_ZOOM_PERCENT_MIN, parsed));
    if (percent === Math.round(currentPercent)) return null;
    return percent / 100;
}

export type CanvasDockPopoverPlacement = { left: number; bottom: number; width: number; maxHeight: number; transformOriginX: number };

/**
 * 上方居中的浮层定位（视口坐标，定位器留白 12、与触发器间距 8）。
 * 返回的 bottom 为固定定位的 bottom 值；maxHeight 让窗口不足时菜单内部滚动。
 */
export function placeCanvasDockPopover(anchor: { left: number; top: number; right: number }, options: { preferredWidth: number; viewportWidth: number; viewportHeight: number; gap?: number; collision?: number }): CanvasDockPopoverPlacement {
    const gap = options.gap ?? 8;
    const collision = options.collision ?? 12;
    const width = Math.max(0, Math.min(options.preferredWidth, options.viewportWidth - collision * 2));
    const centerX = (anchor.left + anchor.right) / 2;
    const left = Math.min(Math.max(collision, centerX - width / 2), Math.max(collision, options.viewportWidth - collision - width));
    const bottom = Math.max(collision, options.viewportHeight - anchor.top + gap);
    const maxHeight = Math.max(0, anchor.top - gap - collision);
    const transformOriginX = Math.min(Math.max(centerX - left, 0), width);
    return { left, bottom, width, maxHeight, transformOriginX };
}
