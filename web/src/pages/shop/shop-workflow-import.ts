import { createCanvasNode } from "@/lib/canvas/canvas-project-domain";
import { resourceFileUrl, resourceStorageKey } from "@/services/api/resources";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/types/canvas";
import type { CanvasLayer } from "./shop-workflow-layer";

function nodeType(layer: CanvasLayer) {
    if (layer.type === "text" || layer.draftKind === "text") return CanvasNodeType.Text;
    if (layer.type === "audio" || layer.draftKind === "audio") return CanvasNodeType.Audio;
    if (layer.type === "video" || layer.draftKind?.includes("video") || layer.normalVideoDraft) return CanvasNodeType.Video;
    return CanvasNodeType.Image;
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
        const config = layer.config as { prompt?: unknown } | undefined;
        const prompt = layer.prompt || layer.normalVideoDraft?.prompt || (typeof config?.prompt === "string" ? config.prompt : "");
        const media = !text && layer.resourceId;
        const node = createCanvasNode(
            type,
            { x: layer.x, y: layer.y },
            {
                ...(text ? { content: layer.text || prompt, status: "success" } : { generationMode: type, prompt, composerContent: prompt, manualSize: true }),
                ...(media ? { storageKey: resourceStorageKey(media), content: resourceFileUrl(media), status: "success" } : {}),
            },
        );
        nodes.push({
            ...node,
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
