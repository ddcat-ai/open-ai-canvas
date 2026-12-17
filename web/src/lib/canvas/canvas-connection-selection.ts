import type { Position } from "@/types/canvas";

export type CanvasSelectionRect = { left: number; top: number; right: number; bottom: number };

/** 三次贝塞尔连线是否碰到选框：采样曲线，相邻采样点连成的线段与选框相交即命中（碰到即选）。 */
export function canvasConnectionCurveIntersectsRect(p0: Position, p1: Position, p2: Position, p3: Position, rect: CanvasSelectionRect) {
    const pointAt = (t: number): Position => {
        const u = 1 - t;
        return {
            x: u * u * u * p0.x + 3 * u * u * t * p1.x + 3 * u * t * t * p2.x + t * t * t * p3.x,
            y: u * u * u * p0.y + 3 * u * u * t * p1.y + 3 * u * t * t * p2.y + t * t * t * p3.y,
        };
    };
    const samples = 32;
    let previous = pointAt(0);
    if (pointInRect(previous, rect)) return true;
    for (let index = 1; index <= samples; index++) {
        const point = pointAt(index / samples);
        if (pointInRect(point, rect) || segmentIntersectsRect(previous, point, rect)) return true;
        previous = point;
    }
    return false;
}

function pointInRect(point: Position, rect: CanvasSelectionRect) {
    return point.x >= rect.left && point.x <= rect.right && point.y >= rect.top && point.y <= rect.bottom;
}

function segmentIntersectsRect(a: Position, b: Position, rect: CanvasSelectionRect) {
    // Liang-Barsky 裁剪：线段与矩形有公共部分即相交。
    const dx = b.x - a.x;
    const dy = b.y - a.y;
    let t0 = 0;
    let t1 = 1;
    const edges: Array<[number, number]> = [
        [-dx, a.x - rect.left],
        [dx, rect.right - a.x],
        [-dy, a.y - rect.top],
        [dy, rect.bottom - a.y],
    ];
    for (const [p, q] of edges) {
        if (p === 0) {
            if (q < 0) return false;
            continue;
        }
        const t = q / p;
        if (p < 0) t0 = Math.max(t0, t);
        else t1 = Math.min(t1, t);
        if (t0 > t1) return false;
    }
    return true;
}
