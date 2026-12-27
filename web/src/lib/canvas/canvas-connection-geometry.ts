import { batchCellAnchor, type BatchScroll } from "./canvas-batch-references";
import { batchReferenceHandleY } from "./canvas-batch-table";
import { STORYBOARD_HEADER_HEIGHT, STORYBOARD_ROW_HEIGHT, storyboardTableHeight } from "./canvas-storyboard-layout";
import type { CanvasConnectionPath } from "./canvas-connection-path";
import type { CanvasConnection, CanvasNodeData, Position } from "@/types/canvas";

export const CANVAS_CONNECTION_HIT_WIDTH = 8;
export const CANVAS_CONNECTION_PORT_RADIUS = 80;
export const CANVAS_CONNECTION_DRAG_THRESHOLD = 1;
export const CANVAS_CONNECTION_RELEASE_DISTANCE = 5;

export type CanvasCubicCurve = { p0: Position; p1: Position; p2: Position; p3: Position };

export function connectionHandleY(node: CanvasNodeData, handleId?: string, scrollTop = 0) {
    const batchY = batchReferenceHandleY(node, handleId);
    if (batchY !== undefined) return batchY;
    if (handleId === "storyboard:context") return node.position.y + node.height - (node.metadata?.storyboardComposerHeight || 104) / 2;
    if (!handleId?.startsWith("row:")) return node.position.y + node.height / 2;
    const rowId = handleId.slice(4);
    const index = (node.metadata?.storyboard?.rows || []).findIndex((row) => row.id === rowId);
    if (index < 0) return node.position.y + node.height / 2;
    const tableHeight = storyboardTableHeight(node.height, node.metadata?.storyboardComposerHeight);
    const localY = Math.min(Math.max(index * STORYBOARD_ROW_HEIGHT + STORYBOARD_ROW_HEIGHT / 2 - scrollTop, 4), tableHeight - 4);
    return node.position.y + STORYBOARD_HEADER_HEIGHT + localY;
}

export function cubicPointAt(curve: CanvasCubicCurve, t: number): Position {
    const u = 1 - t;
    return {
        x: u * u * u * curve.p0.x + 3 * u * u * t * curve.p1.x + 3 * u * t * t * curve.p2.x + t * t * t * curve.p3.x,
        y: u * u * u * curve.p0.y + 3 * u * u * t * curve.p1.y + 3 * u * t * t * curve.p2.y + t * t * t * curve.p3.y,
    };
}

export function cubicTangentAt(curve: CanvasCubicCurve, t: number): Position | null {
    const u = 1 - t;
    const a = { x: curve.p1.x - curve.p0.x, y: curve.p1.y - curve.p0.y };
    const b = { x: curve.p2.x - curve.p1.x, y: curve.p2.y - curve.p1.y };
    const c = { x: curve.p3.x - curve.p2.x, y: curve.p3.y - curve.p2.y };
    const tangent = { x: 3 * (u * u * a.x + 2 * u * t * b.x + t * t * c.x), y: 3 * (u * u * a.y + 2 * u * t * b.y + t * t * c.y) };
    return Math.hypot(tangent.x, tangent.y) > 1e-8 ? tangent : null;
}

export function nearestPointOnCubicBezier(curve: CanvasCubicCurve, pointer: Position): Position {
    const distanceSq = (point: Position) => (point.x - pointer.x) ** 2 + (point.y - pointer.y) ** 2;
    const samples = 48;
    let bestT = 0;
    let bestDistance = Infinity;
    for (let index = 0; index <= samples; index++) {
        const t = index / samples;
        const distance = distanceSq(cubicPointAt(curve, t));
        if (distance < bestDistance) {
            bestDistance = distance;
            bestT = t;
        }
    }
    let low = Math.max(0, bestT - 1 / samples);
    let high = Math.min(1, bestT + 1 / samples);
    for (let iteration = 0; iteration < 40; iteration++) {
        const left = low + (high - low) / 3;
        const right = high - (high - low) / 3;
        if (distanceSq(cubicPointAt(curve, left)) < distanceSq(cubicPointAt(curve, right))) high = right;
        else low = left;
    }
    return cubicPointAt(curve, (low + high) / 2);
}

export function connectionCurve(path: CanvasConnectionPath): CanvasCubicCurve {
    return {
        p0: { x: path.startX, y: path.startY },
        p1: { x: path.control1X, y: path.control1Y },
        p2: { x: path.control2X, y: path.control2Y },
        p3: { x: path.endX, y: path.endY },
    };
}

/** Distance to the actual cubic, not to its endpoint chord or invisible stroke fill. */
export function distanceToCanvasConnection(path: CanvasConnectionPath, point: Position, scale = 1) {
    if (!path.pathD || !Number.isFinite(scale) || scale <= 0) return Infinity;
    const nearest = nearestPointOnCubicBezier(connectionCurve(path), point);
    return Math.hypot(point.x - nearest.x, point.y - nearest.y) * scale;
}

export function hitCanvasConnection(path: CanvasConnectionPath, connection: CanvasConnection, point: Position, viewport: { x: number; y: number; k: number }, tolerance = CANVAS_CONNECTION_HIT_WIDTH) {
    if (!Number.isFinite(viewport.k) || viewport.k <= 0 || !Number.isFinite(point.x) || !Number.isFinite(point.y)) return null;
    if (!Number.isFinite(tolerance) || tolerance < 0) return null;
    const worldPoint = { x: (point.x - viewport.x) / viewport.k, y: (point.y - viewport.y) / viewport.k };
    const distance = distanceToCanvasConnection(path, worldPoint, viewport.k);
    // Ternary search approaches the nearest parameter asymptotically; allow
    // sub-pixel floating error at the exact boundary of the screen-radius ring.
    if (distance > tolerance + 1e-6 * Math.max(1, viewport.k)) return null;
    const nearest = nearestPointOnCubicBezier(connectionCurve(path), worldPoint);
    // Pick a natural cursor among the sampled nearest points without changing the hit distance.
    const samples = 36;
    let t = 0;
    let best = Infinity;
    for (let index = 0; index <= samples; index++) {
        const candidate = index / samples;
        const sample = cubicPointAt(connectionCurve(path), candidate);
        const offset = Math.hypot(sample.x - nearest.x, sample.y - nearest.y);
        if (offset < best) {
            best = offset;
            t = candidate;
        }
    }
    return { distance, t };
}
