import { batchReferenceHandleId, createBatchRow } from "@/lib/canvas/canvas-batch-table";
import type { Asset } from "@/stores/use-asset-store";
import { CanvasNodeType, type CanvasNodeMetadata, type CanvasConnection } from "@/types/canvas";

const mediaKinds = {
    remake: "video",
    breakdown: "video",
    cut: "video",
    "remove-background": "image",
    "try-on": "image",
    upscale: "image",
    region: "image",
    edit: "image",
} as const;

export type CanvasTool = keyof typeof mediaKinds;

export const creationCanvasTools: Readonly<Record<string, CanvasTool | undefined>> = {
    视频复刻: "remake",
    深度复刻: "remake",
    智能拉片: "breakdown",
    视频剪辑: "cut",
    图片抠图: "remove-background",
    换装: "try-on",
    高清放大: "upscale",
    局部重绘: "region",
    智能重绘: "edit",
};

export function canvasToolKind(tool: CanvasTool): "image" | "video" {
    return mediaKinds[tool];
}

function isCanvasTool(value: string): value is CanvasTool {
    return Object.hasOwn(mediaKinds, value);
}

export async function canvasToolHandoff(params: URLSearchParams, isDraft: boolean, load: (id: string) => Promise<{ asset: Asset }>) {
    const tool = params.get("studioTool");
    const id = params.get("asset")?.trim();
    if (!isDraft || params.get("mode") !== "handoff" || !tool || !isCanvasTool(tool) || !id || params.getAll("asset").length !== 1 || params.getAll("studioTool").length !== 1) {
        throw new Error("画布工具链接无效，请从创作页重新打开");
    }
    const { asset } = await load(id);
    if (asset.id !== id || asset.status === "archived" || (asset.kind !== "image" && asset.kind !== "video") || asset.kind !== canvasToolKind(tool)) {
        throw new Error(`请重新选择一份可用的${canvasToolKind(tool) === "image" ? "图片" : "视频"}素材`);
    }
    return { tool, asset };
}

export function canvasToolDraft(
    tool: "try-on" | "breakdown",
    sourceId: string,
): {
    type: CanvasNodeType.Text | CanvasNodeType.BatchTable;
    title: string;
    metadata: CanvasNodeMetadata;
    connection: Pick<CanvasConnection, "fromNodeId" | "toHandleId" | "relation">;
} {
    if (tool === "breakdown") {
        const prompt = "按时间顺序拆解视频，逐镜记录起止时间、关键帧、景别、运镜、动作、台词与转场，生成分镜表。";
        return { type: CanvasNodeType.Text, title: "智能拉片", metadata: { listMode: true, prompt, composerContent: prompt }, connection: { fromNodeId: sourceId } };
    }
    const referenceColumns = [
        { id: "reference-1", label: "人物图" },
        { id: "reference-2", label: "服装图" },
    ];
    return {
        type: CanvasNodeType.BatchTable,
        title: "换装",
        metadata: { batchTable: { operation: "try_on", referenceMode: "cells", concurrency: 1, referenceColumns, rows: [createBatchRow("try_on", [sourceId, ""])] } },
        connection: { fromNodeId: sourceId, toHandleId: batchReferenceHandleId(referenceColumns[0].id), relation: "batch-input" },
    };
}
