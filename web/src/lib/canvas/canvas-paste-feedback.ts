import type { CanvasNodeData } from "@/types/canvas";

export type CanvasPasteFeedback = {
    /** 提示文案，固定三字，不带数量。 */
    toast: string;
    /** 自动选中并高亮闪烁的新节点（顶层）。 */
    highlightIds: string[];
};

/** 粘贴完成后的反馈决策：提示「已粘贴」+ 选中高亮整组，不自动打开编辑窗口。 */
export function resolveCanvasPasteFeedback(pastedNodes: Pick<CanvasNodeData, "id" | "type" | "parentId">[]): CanvasPasteFeedback {
    const topLevel = pastedNodes.filter((node) => !node.parentId);
    return {
        toast: "已粘贴",
        highlightIds: (topLevel.length ? topLevel : pastedNodes).map((node) => node.id),
    };
}
