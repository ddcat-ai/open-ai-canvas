import type { CanvasNodeData, ViewportTransform } from "@/types/canvas";
import type { CanvasBounds, CanvasViewportSize } from "./canvas-viewport";

/** 空视图停留多久后才提醒，避免快速平移路过空区时乱弹。 */
export const CANVAS_EMPTY_VIEWPORT_NOTICE_DELAY_MS = 200;

/** 当前视口在画布坐标系下的可见范围。 */
export function canvasViewportWorldBounds(viewport: ViewportTransform, size: CanvasViewportSize): CanvasBounds {
    return {
        left: -viewport.x / viewport.k,
        top: -viewport.y / viewport.k,
        right: (size.width - viewport.x) / viewport.k,
        bottom: (size.height - viewport.y) / viewport.k,
    };
}

function nodeIntersectsBounds(node: Pick<CanvasNodeData, "position" | "width" | "height">, bounds: CanvasBounds) {
    return node.position.x < bounds.right && node.position.x + node.width > bounds.left && node.position.y < bounds.bottom && node.position.y + node.height > bounds.top;
}

/** 视口内是否一个节点都看不到；画布本身没有节点时不算空视图（不提醒）。 */
export function isCanvasViewportEmpty(nodes: CanvasNodeData[], viewport: ViewportTransform, size: CanvasViewportSize) {
    if (!nodes.length || size.width <= 0 || size.height <= 0 || viewport.k <= 0) return false;
    const bounds = canvasViewportWorldBounds(viewport, size);
    return !nodes.some((node) => nodeIntersectsBounds(node, bounds));
}

/** 离当前视口中心最近的节点（按节点中心距离）。 */
export function nearestCanvasNodeToViewport(nodes: CanvasNodeData[], viewport: ViewportTransform, size: CanvasViewportSize): CanvasNodeData | null {
    if (!nodes.length || size.width <= 0 || size.height <= 0 || viewport.k <= 0) return null;
    const bounds = canvasViewportWorldBounds(viewport, size);
    const centerX = (bounds.left + bounds.right) / 2;
    const centerY = (bounds.top + bounds.bottom) / 2;
    let nearest: CanvasNodeData | null = null;
    let nearestDistance = Number.POSITIVE_INFINITY;
    for (const node of nodes) {
        const dx = node.position.x + node.width / 2 - centerX;
        const dy = node.position.y + node.height / 2 - centerY;
        const distance = dx * dx + dy * dy;
        if (distance < nearestDistance) {
            nearestDistance = distance;
            nearest = node;
        }
    }
    return nearest;
}

export type CanvasEmptyViewportNoticeState = "hidden" | "pending" | "shown" | "dismissed";

/**
 * 空视图提醒状态机：进入空视图先 pending，停留满延迟才 shown；
 * 视图内出现节点立即 hidden；shown 时关闭进入 dismissed，
 * 本次空视图不再弹，直到离开空视图后再次进入才重新 pending。
 */
export function nextCanvasEmptyViewportNoticeState(state: CanvasEmptyViewportNoticeState, empty: boolean, delayElapsed: boolean): CanvasEmptyViewportNoticeState {
    if (!empty) return "hidden";
    if (state === "dismissed" || state === "shown") return state;
    return delayElapsed ? "shown" : "pending";
}
