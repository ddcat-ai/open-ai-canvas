import { batchCellAnchor, parseBatchCellHandle, type BatchScroll } from "./canvas-batch-references";
import { connectionHandleY } from "./canvas-connection-geometry";
import type { CanvasConnection, CanvasNodeData, ConnectionHandle, Position } from "@/types/canvas";

export type CanvasConnectionPath = { pathD: string; startX: number; startY: number; endX: number; endY: number; control1X: number; control1Y: number; control2X: number; control2Y: number };
const EMPTY_PATH: CanvasConnectionPath = { pathD: "", startX: 0, startY: 0, endX: 0, endY: 0, control1X: 0, control1Y: 0, control2X: 0, control2Y: 0 };

export function canvasConnectionPath(connection: CanvasConnection, from: CanvasNodeData, to: CanvasNodeData, fromScrollTop = 0, toScrollTop = 0, fromBatchScroll?: BatchScroll, toBatchScroll?: BatchScroll): CanvasConnectionPath {
    const fromCell = batchCellAnchor(from, connection.fromHandleId, fromBatchScroll);
    const toCell = batchCellAnchor(to, connection.toHandleId, toBatchScroll);
    if ((parseBatchCellHandle(connection.fromHandleId) && !fromCell) || (parseBatchCellHandle(connection.toHandleId) && !toCell)) return EMPTY_PATH;
    const startX = fromCell?.x ?? from.position.x + from.width;
    const startY = fromCell?.y ?? connectionHandleY(from, connection.fromHandleId, fromScrollTop);
    const endX = toCell?.x ?? to.position.x;
    const endY = toCell?.y ?? connectionHandleY(to, connection.toHandleId, toScrollTop);
    const controlOffset = connectionCurveControlOffset(startX, endX);
    return { pathD: bezierConnectionPath(startX, startY, endX, endY), startX, startY, endX, endY, control1X: startX + controlOffset, control1Y: startY, control2X: endX - controlOffset, control2Y: endY };
}

export function bezierConnectionPath(startX: number, startY: number, endX: number, endY: number) {
    const controlOffset = connectionCurveControlOffset(startX, endX);
    return `M ${startX} ${startY} C ${startX + controlOffset} ${startY}, ${endX - controlOffset} ${endY}, ${endX} ${endY}`;
}

export function activeConnectionPath(node: CanvasNodeData | undefined, handle: ConnectionHandle, mouseWorld: Position, nodeScrollTop = 0, nodeBatchScroll?: BatchScroll) {
    if (!node) return "";
    const nodeCell = batchCellAnchor(node, handle.handleId, nodeBatchScroll);
    if (parseBatchCellHandle(handle.handleId) && !nodeCell) return "";
    const startX = handle.handleType === "source" ? node.position.x + node.width : mouseWorld.x;
    const startY = handle.handleType === "source" ? connectionHandleY(node, handle.handleId, nodeScrollTop) : mouseWorld.y;
    const endX = handle.handleType === "source" ? mouseWorld.x : (nodeCell?.x ?? node.position.x);
    const endY = handle.handleType === "source" ? mouseWorld.y : (nodeCell?.y ?? connectionHandleY(node, handle.handleId, nodeScrollTop));
    return bezierConnectionPath(startX, startY, endX, endY);
}

function connectionCurveControlOffset(startX: number, endX: number) {
    const distance = Math.abs(endX - startX);
    return (endX < startX ? -1 : 1) * Math.max(distance * 0.5, 50);
}
