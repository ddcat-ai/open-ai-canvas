import type { Position } from "@/types/canvas";

/** 指针进入视口边缘区的距离（屏幕像素），拖节点与拖连线共用。 */
export const CANVAS_EDGE_PAN_THRESHOLD = 48;
/** 边缘平移每帧最大速度（屏幕像素），越靠边越快。 */
export const CANVAS_EDGE_PAN_MAX_SPEED = 16;

export type CanvasEdgePanRect = { left: number; top: number; width: number; height: number };

function axisSpeed(distanceToEdge: number) {
    return Math.min(Math.max((CANVAS_EDGE_PAN_THRESHOLD - distanceToEdge) / CANVAS_EDGE_PAN_THRESHOLD, 0), 1.5) * CANVAS_EDGE_PAN_MAX_SPEED;
}

/**
 * 指针在边缘区时本帧应平移的量：朝指针所在边缘方向移动视口，
 * 使画布内容反向滚动、露出屏幕外区域。容器某一轴不超过两倍边缘区时
 * 该轴不平移，避免小容器里左右/上下边缘互相打架。
 */
export function canvasEdgePanDelta(pointer: Position, rect: CanvasEdgePanRect): Position {
    const localX = pointer.x - rect.left;
    const localY = pointer.y - rect.top;
    const x = rect.width > CANVAS_EDGE_PAN_THRESHOLD * 2 ? axisSpeed(localX) - axisSpeed(rect.width - localX) : 0;
    const y = rect.height > CANVAS_EDGE_PAN_THRESHOLD * 2 ? axisSpeed(localY) - axisSpeed(rect.height - localY) : 0;
    return { x, y };
}
