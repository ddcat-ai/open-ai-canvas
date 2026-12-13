import { canvasAssetHandoffPayloads } from "@/lib/canvas/canvas-asset-handoff";
import { resourceFileUrl, resourceIdFromFileUrl, resourceIdFromStorageKey } from "@/services/api/resources";
import type { GenerationTask } from "@/services/api/task-center";
import type { Asset } from "@/stores/use-asset-store";
import type { CanvasMediaVersionMedia, CanvasNodeData } from "@/types/canvas";

/** 同一节点可生成多次，按原文件去重，不能仅凭任务绑定判断结果是否已经在画布上。 */
export function unlinkedCanvasVideos(projectId: string, nodes: CanvasNodeData[], tasks: GenerationTask[]) {
    const results = new Map<string, string>();
    if (!projectId || !tasks.length) return results;
    const seen = new Set<string>();
    const include = (media?: CanvasMediaVersionMedia) => {
        const id = resourceIdFromStorageKey(media?.storageKey) || resourceIdFromFileUrl(media?.content);
        if (id) seen.add(id);
    };
    for (const node of nodes) {
        if (node.type !== "video") continue;
        include(node.metadata);
        for (const version of node.metadata?.mediaVersions || []) include(version.media);
    }
    for (const task of tasks) {
        if (task.projectId !== projectId || task.type !== "canvas_video" || task.status !== "succeeded" || task.previewKind !== "video") continue;
        const id = resourceIdFromFileUrl(task.previewUrl);
        if (!id || seen.has(id)) continue;
        seen.add(id);
        results.set(task.id, id);
    }
    return results;
}

export function recoveredVideoPayload(asset: Asset, resourceId: string) {
    if (asset.kind !== "video" || asset.status === "archived" || !resourceId || resourceIdFromStorageKey(asset.data.storageKey) !== resourceId) return;
    const [payload] = canvasAssetHandoffPayloads([asset], [asset.id]).payloads;
    if (payload?.kind === "video") return { ...payload, url: resourceFileUrl(resourceId), avoidOverlap: true };
}
