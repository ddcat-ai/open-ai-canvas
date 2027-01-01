/** 添加节点面板里的创作节点：拖到画布时携带命令 ID，落点居中创建对应节点。 */
export const CANVAS_CREATE_NODE_DND_TYPE = "application/x-canvas-create-node";

export function isCanvasCreateCommandDraggable(command: { id: string; section: string }): boolean {
    return command.section === "node" || command.id === "workflow";
}
