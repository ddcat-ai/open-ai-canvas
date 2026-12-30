import type { Position } from "@/types/canvas";

/** 距视口边界不足 80 屏幕像素时加速；速度单位是 px/s。 */
export const CANVAS_EDGE_PAN_THRESHOLD = 80;
export const CANVAS_EDGE_PAN_MAX_SPEED = 720;
export const CANVAS_EDGE_PAN_MAX_FRAME_SECONDS = 0.05;

export type CanvasEdgePanRect = { left: number; top: number; width: number; height: number };

export function canvasEdgePanVelocity(pointer: Position, rect: CanvasEdgePanRect): Position {
    const axis = (value: number, start: number, length: number) => {
        if (![start, length, value].every(Number.isFinite) || length <= CANVAS_EDGE_PAN_THRESHOLD * 2) return 0;
        const local = value - start;
        const speed = (distance: number) => Math.max(0, 1 - Math.max(distance, 0) / CANVAS_EDGE_PAN_THRESHOLD);
        return Math.max(-1, Math.min(1, speed(local) - speed(length - local))) * CANVAS_EDGE_PAN_MAX_SPEED;
    };
    return { x: axis(pointer.x, rect.left, rect.width), y: axis(pointer.y, rect.top, rect.height) };
}

/** 兼容逐帧调用；新帧链通过速度积分，时间单位与浏览器帧间隔无关。 */
export function canvasEdgePanDelta(pointer: Position, rect: CanvasEdgePanRect): Position {
    const velocity = canvasEdgePanVelocity(pointer, rect);
    return { x: velocity.x / 60, y: velocity.y / 60 };
}
