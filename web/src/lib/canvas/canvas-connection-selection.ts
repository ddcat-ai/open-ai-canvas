import type { Position } from "@/types/canvas";

export type CanvasSelectionRect = { left: number; top: number; right: number; bottom: number };

/** 可见贝塞尔曲线 t=i/20, i=0..20；点落在矩形上（含边界）才命中。 */
export function canvasConnectionCurveIntersectsRect(p0: Position, p1: Position, p2: Position, p3: Position, rect: CanvasSelectionRect) {
    for (let i = 0; i <= 20; i++) {
        if (pointInRect(canvasConnectionPointAt(p0, p1, p2, p3, i / 20), rect)) return true;
    }
    return false;
}

export function canvasConnectionPointAt(p0: Position, p1: Position, p2: Position, p3: Position, t: number): Position {
    const u = 1 - t;
    return {
        x: u * u * u * p0.x + 3 * u * u * t * p1.x + 3 * u * t * t * p2.x + t * t * t * p3.x,
        y: u * u * u * p0.y + 3 * u * u * t * p1.y + 3 * u * t * t * p2.y + t * t * t * p3.y,
    };
}

export function pointInRect(point: Position, rect: CanvasSelectionRect) {
    return point.x >= rect.left && point.x <= rect.right && point.y >= rect.top && point.y <= rect.bottom;
}
