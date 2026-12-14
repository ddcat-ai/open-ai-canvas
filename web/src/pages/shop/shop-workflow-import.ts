import { recordCommittedMediaVersion } from "@/lib/canvas/canvas-media-versions";
import { createCanvasNode } from "@/lib/canvas/canvas-project-domain";
import { isTryOnFunction } from "@/pages/ecommerce/tryon/tryon-kinds";
import { resourceFileUrl, resourceStorageKey } from "@/services/api/resources";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/types/canvas";
import { isGeneratedImageLayer, type CanvasLayer } from "./shop-workflow-layer";

function nodeType(layer: CanvasLayer) {
    if (layer.type === "text" || layer.draftKind === "text") return CanvasNodeType.Text;
    if (layer.type === "audio" || layer.draftKind === "audio") return CanvasNodeType.Audio;
    if (layer.type === "video" || layer.draftKind?.includes("video") || layer.normalVideoDraft || layer.videoTaskId || layer.videoProjectId) return CanvasNodeType.Video;
    return CanvasNodeType.Image;
}

function layerPrompt(layer: CanvasLayer) {
    const config = layer.config as { chat?: { text?: unknown }; image?: { notes?: unknown }; notes?: unknown; prompt?: unknown } | undefined;
    // 旧编辑器同时保存对话和换装配置，空字符串代表用户主动清空了模板提示词。
    let saved: unknown;
    if (layer.draftKind === "video-replace") saved = config?.notes;
    else if (layer.draftKind === "product-video" || layer.normalVideoDraft) saved = layer.normalVideoDraft?.prompt;
    else saved = isTryOnFunction(layer.draftKind) ? config?.image?.notes : config?.chat?.text;
    return typeof saved === "string" ? saved : layer.prompt || (typeof config?.prompt === "string" ? config.prompt : "");
}

// 重开后仅补回仍为空的旧视频节点，不能用旧快照覆盖新画布的编辑或重新生成的结果。
export function fillPendingShopVideos(nodes: CanvasNodeData[], layers: CanvasLayer[]) {
    const results = new Map(layers.filter((layer) => layer.type === "video" && !layer.videoFailed && layer.resourceId).map((layer) => [layer.id, layer.resourceId]));
    if (!results.size) return nodes;
    return nodes.map((node) => {
        const resourceId = results.get(node.id);
        const meta = node.metadata;
        if (!resourceId || node.type !== "video" || meta?.storageKey || meta?.content || meta?.taskId || meta?.taskStatus || (meta?.status && meta.status !== "idle")) return node;
        return { ...node, metadata: { ...meta, storageKey: resourceStorageKey(resourceId), content: resourceFileUrl(resourceId), status: "success" as const } };
    });
}

// Convert the local snapshot once. Example artwork must never become a generation reference.
export function importShopLayers(layers: CanvasLayer[]) {
    const ids = new Set(layers.map((layer) => layer.id));
    if (ids.size !== layers.length || layers.some((layer) => !layer.id || !Number.isFinite(layer.x) || !Number.isFinite(layer.y))) {
        throw new Error("旧项目包含无法读取的节点，已保留原始数据");
    }
    const nodes: CanvasNodeData[] = [];
    const connections: CanvasConnection[] = [];
    for (const layer of layers) {
        const type = nodeType(layer);
        const text = type === CanvasNodeType.Text;
        const prompt = layerPrompt(layer);
        const media = !text && layer.resourceId;
        const node = createCanvasNode(
            type,
            { x: layer.x, y: layer.y },
            {
                ...(text ? { content: layer.text || prompt, status: "success" } : { generationMode: type, prompt, composerContent: prompt, manualSize: true }),
                ...(media ? { storageKey: resourceStorageKey(media), content: resourceFileUrl(media), status: layer.videoFailed ? "error" : "success" } : {}),
            },
        );
        // 保留生成来源，旧任务标识不带入统一画布。
        const imported = media && isGeneratedImageLayer(layer) ? recordCommittedMediaVersion(node) : node;
        nodes.push({
            ...imported,
            id: layer.id,
            position: { x: layer.x, y: layer.y },
            title: (!text && layer.text?.trim()) || node.title,
            width: layer.width && layer.width > 0 ? layer.width : text ? node.width : 280,
            height: layer.height && layer.height > 0 ? layer.height : text ? node.height : 280,
        });
        for (const fromNodeId of new Set(layer.inputs)) {
            if (ids.has(fromNodeId) && fromNodeId !== layer.id) connections.push({ id: crypto.randomUUID(), fromNodeId, toNodeId: layer.id });
        }
    }
    return { nodes, connections };
}
