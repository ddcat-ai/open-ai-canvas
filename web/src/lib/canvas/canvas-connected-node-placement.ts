import { CanvasNodeType, type CanvasNodeData, type Position } from "@/types/canvas";

type NodeSize = {
    width: number;
    height: number;
};

const CONNECTED_NODE_GAP_X = 48;
const CONNECTED_NODE_GAP_Y = 72;
const MAX_COLLISION_SHIFT_STEPS = 32;

export function connectedNodeCenterFromEdgeDrop(dropPosition: Position, nodeSize: NodeSize, handleType: "source" | "target"): Position {
    return {
        x: dropPosition.x + (handleType === "source" ? nodeSize.width / 2 : -nodeSize.width / 2),
        y: dropPosition.y,
    };
}

/** 拖线快速创建下游节点时向下避让已有节点（忽略分组 Frame），避免密集画布出现卡片叠压。 */
export function resolveNonOverlappingConnectedNodePosition(node: Pick<CanvasNodeData, "id" | "position" | "width" | "height">, existingNodes: readonly Pick<CanvasNodeData, "id" | "type" | "position" | "width" | "height">[]): Position {
    const obstacles = existingNodes.filter((item) => item.id !== node.id && item.type !== CanvasNodeType.Frame);
    const x = node.position.x;
    let y = node.position.y;
    for (let step = 0; step < MAX_COLLISION_SHIFT_STEPS; step += 1) {
        const colliding = obstacles.filter(
            (item) =>
                x < item.position.x + item.width + CONNECTED_NODE_GAP_X && item.position.x < x + node.width + CONNECTED_NODE_GAP_X && y < item.position.y + item.height + CONNECTED_NODE_GAP_Y && item.position.y < y + node.height + CONNECTED_NODE_GAP_Y,
        );
        if (!colliding.length) break;
        y = Math.max(...colliding.map((item) => item.position.y + item.height)) + CONNECTED_NODE_GAP_Y;
    }
    return { x, y };
}
