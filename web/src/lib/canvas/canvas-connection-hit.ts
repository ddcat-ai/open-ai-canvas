import { CanvasNodeType, type CanvasNodeData, type ConnectionHandle, type Position } from "@/types/canvas";
import { batchReferenceHandleAtY } from "./canvas-batch-table";
import type { BatchScroll } from "./canvas-batch-references";
import { getConnectionTargetAnchor, isHiddenBatchChild, storyboardHandleAtY } from "./canvas-project-domain";
import { isFrameNode, isNodeHiddenByCollapsedFrame } from "./canvas-frame";
import { CANVAS_CONNECTION_PORT_RADIUS } from "./canvas-connection-geometry";

export type CanvasConnectionDropTarget = {
    nodeId: string | null;
    handleId?: string;
    anchorRatio?: number;
    isNearNode: boolean;
    /** 命中了节点但连不上（类型不收、参考数已满、缺少分镜行端口）时是哪个节点，松手时据此提示原因。 */
    rejectedNodeId?: string;
    port?: boolean;
    snappedPoint?: Position;
};

export function canvasConnectionPortDistance(point: Position, anchor: Position) {
    if (!Number.isFinite(point.x) || !Number.isFinite(point.y) || !Number.isFinite(anchor.x) || !Number.isFinite(anchor.y)) return Infinity;
    return Math.hypot(point.x - anchor.x, point.y - anchor.y);
}

export function resolveCanvasConnectionTarget({
    nodes,
    current,
    point,
    radius = CANVAS_CONNECTION_PORT_RADIUS,
    bodyNodeId,
    scriptScrollTopById,
    batchScrollById,
    canConnect,
    allowPortSnap = false,
}: {
    nodes: CanvasNodeData[];
    current: ConnectionHandle;
    point: Position;
    radius: number;
    bodyNodeId: string | null;
    scriptScrollTopById: Record<string, number>;
    batchScrollById?: Record<string, BatchScroll>;
    canConnect: (node: CanvasNodeData) => boolean;
    /** 仅画布底面开启近邻搜索，浮层不得穿透到下方端口。 */
    allowPortSnap?: boolean;
}): CanvasConnectionDropTarget {
    const eligible = (node: CanvasNodeData) => !isFrameNode(node) && !isHiddenBatchChild(node, nodes) && !isNodeHiddenByCollapsedFrame(node, nodes);
    const handleFor = (node: CanvasNodeData) =>
        node.type === CanvasNodeType.Script ? storyboardHandleAtY(node, point.y, scriptScrollTopById[node.id] || 0) : node.type === CanvasNodeType.BatchTable ? batchReferenceHandleAtY(node, point.y, radius) : undefined;
    const targetFor = (node: CanvasNodeData, handleId = handleFor(node)): CanvasConnectionDropTarget => {
        const missingHandle = (node.type === CanvasNodeType.Script || node.type === CanvasNodeType.BatchTable) && !handleId;
        const accepted = !missingHandle && node.id !== current.nodeId && canConnect(node);
        return accepted ? { nodeId: node.id, handleId, isNearNode: true } : { nodeId: null, handleId, isNearNode: true, rejectedNodeId: node.id };
    };
    const empty = { nodeId: null, isNearNode: false };
    // 前景主体优先，连不上也不穿透。无主体时才找反向端口，距离相同取后绘制的节点。
    if (bodyNodeId) {
        const body = nodes.find((node) => node.id === bodyNodeId);
        return body && eligible(body) ? targetFor(body) : empty;
    }
    if (!allowPortSnap || !Number.isFinite(radius) || radius < 0 || !Number.isFinite(point.x) || !Number.isFinite(point.y)) return empty;
    let best: CanvasConnectionDropTarget | undefined;
    let rejected: CanvasConnectionDropTarget | undefined;
    let bestDistance = radius;
    let rejectedDistance = radius;
    for (const node of nodes) {
        if (node.id === current.nodeId) continue;
        const handleId = handleFor(node);
        const anchor = getConnectionTargetAnchor(node, current, handleId, scriptScrollTopById[node.id] || 0, batchScrollById?.[node.id]);
        const distance = canvasConnectionPortDistance(point, anchor);
        if (distance > bestDistance || !eligible(node)) continue;
        const target = targetFor(node, handleId);
        if (target.nodeId) {
            best = { ...target, port: true, snappedPoint: anchor };
            bestDistance = distance;
        } else if (distance <= rejectedDistance) {
            rejected = { ...target, port: true };
            rejectedDistance = distance;
        }
    }
    return best ?? rejected ?? empty;
}
