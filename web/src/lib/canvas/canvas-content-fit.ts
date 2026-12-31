import { isCanvasViewportEmpty } from "./canvas-empty-viewport";
import { isFrameNode } from "./canvas-frame";
import { CANVAS_MIN_SCALE, getCanvasNodesBounds, viewportForBounds, type CanvasViewportSize } from "./canvas-viewport";
import type { CanvasNodeData, ViewportTransform } from "@/types/canvas";

/** 与渲染窗口无关。屏外节点也参与取景，折叠的批次、分组子项不参与。 */
export function canvasNavigableNodes(nodes: CanvasNodeData[]) {
    const index = new Map(nodes.map((node) => [node.id, node]));
    return nodes.filter((node) => {
        const batch = node.metadata?.batchRootId && index.get(node.metadata.batchRootId);
        if (batch && !batch.metadata?.imageBatchExpanded) return false;
        const parent = node.parentId && index.get(node.parentId);
        return !(parent && isFrameNode(parent) && parent.metadata?.frame?.collapsed);
    });
}

type Region = { count: number; label: string; viewport: ViewportTransform };
export type CanvasFitRegions = { regions: Region[]; active: number };

function regionFor(nodes: CanvasNodeData[], size: CanvasViewportSize, label: string): Region {
    return { count: nodes.length, label, viewport: viewportForBounds(getCanvasNodesBounds(nodes)!, size, { padding: 88 }) };
}

function splitAcrossGap(nodes: CanvasNodeData[], size: CanvasViewportSize) {
    let widest = 1;
    let split: { sorted: CanvasNodeData[]; axis: "x" | "y"; at: number } | undefined;
    for (const axis of ["x", "y"] as const) {
        const extent = axis === "x" ? "width" : "height";
        const sorted = [...nodes].sort((a, b) => a.position[axis] - b.position[axis]);
        let end = sorted[0].position[axis] + sorted[0][extent];
        for (let at = 1; at < sorted.length; at++) {
            const start = sorted[at].position[axis];
            const screens = ((start - end) * CANVAS_MIN_SCALE) / size[extent];
            if (screens > widest) {
                widest = screens;
                split = { sorted, axis, at };
            }
            // 跨过后面小卡片的大分组也会占据空隙，不能只检查相邻节点。
            end = Math.max(end, start + sorted[at][extent]);
        }
    }
    return split;
}

/** 只有常规取景落在完全空白处时才推荐区域。始终提供返回实际全图的入口。 */
export function canvasContentFit(nodes: CanvasNodeData[], size: CanvasViewportSize, hasSelection: boolean): CanvasFitRegions | null {
    if (!nodes.length || size.width <= 0 || size.height <= 0) return null;
    const all = regionFor(nodes, size, "全部");
    const result = { regions: [all], active: 0 };
    if (hasSelection || all.viewport.k > CANVAS_MIN_SCALE || !isCanvasViewportEmpty(nodes, all.viewport, size)) return result;
    const gap = splitAcrossGap(nodes, size);
    if (!gap) return result;
    const groups = [gap.sorted.slice(0, gap.at), gap.sorted.slice(gap.at)];
    const labels = gap.axis === "x" ? ["左侧", "右侧"] : ["上方", "下方"];
    const regions = groups.map((group, index) => regionFor(group, size, labels[index]));
    const main = regions[0].count >= regions[1].count ? 0 : 1;
    if (regions[main].count >= nodes.length * 0.8 && groups[main].every((node) => !isCanvasViewportEmpty([node], regions[main].viewport, size))) {
        regions[main].label = "主体";
        regions[1 - main].label = "远处";
        result.active = main + 1;
    }
    result.regions.push(...regions);
    return result;
}
