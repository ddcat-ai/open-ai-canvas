import { localForageStorageForScope, submissionStorageForScope } from "@/lib/localforage-storage";
import { assertCurrentUserSession, captureUserSession, getActiveUserScope } from "@/lib/user-scope";
import { isGeneratedImageLayer, type CanvasLayer } from "@/pages/shop/shop-workflow-layer";
import { loadTryOnBatches } from "@/pages/ecommerce/tryon/tryon-store";
import { outputResourceId } from "@/pages/ecommerce/tryon/tryon-runtime";
import { loadVideoDraft } from "@/pages/ecommerce/video/video-draft";
import { workbenchTaskOutputs } from "@/pages/workbench/workbench-batches";
import { queryGenerationTask } from "@/services/api/task-center";
import { getVideoReplicationProject } from "@/services/api/video-replication";
import type { ShopEditRecord } from "./shop-edits";
import { shopCanvasProjectLayerKey, type ShopCanvasProject } from "./shop-canvas-projects";

export function hasPendingShopMedia(project: ShopCanvasProject) {
    return Boolean(project.pendingVideoIds?.length || project.pendingImages?.length);
}

export async function readLegacyShopLayers(scope: string, projectId: string, pending?: Pick<ShopCanvasProject, "pendingImages" | "pendingVideoIds">) {
    const session = captureUserSession();
    const storage = submissionStorageForScope(scope);
    const key = shopCanvasProjectLayerKey(scope, projectId);
    const [snapshot, draftData] = await Promise.all([storage.getItem(key), pending ? null : storage.getItem("shop-canvas-drafts:" + projectId)]);
    assertCurrentUserSession(session);
    const raw = JSON.parse(snapshot ?? window.localStorage.getItem(key) ?? "[]");
    if (!Array.isArray(raw)) throw new Error("项目数据无法读取，已保留原始内容");
    const images = new Map(pending?.pendingImages?.map(({ id, taskId }) => [id, taskId]));
    // 已迁移项目在旧版中只记录了视频，首次重开时从原快照补查未完成的生图。
    const selected = pending ? raw.filter((node) => node && (pending.pendingVideoIds?.includes(node.id) || images.has(node.id) || (!pending.pendingImages && isGeneratedImageLayer(node) && node.generationKey && !node.resourceId))) : raw;
    const layers = await recoverCanvasCoverNodes(scope, selected, projectId, images);
    assertCurrentUserSession(session);
    if (layers.length !== selected.length) throw new Error("旧项目包含无法读取的节点，已保留原始数据");
    if (pending) return layers;
    const drafts = new Map<string, unknown>(JSON.parse(draftData || "[]"));
    return layers.map((layer) => {
        const saved = layer.draftKind === "video-replace" ? loadVideoDraft(`${scope}:canvas:${projectId}:${layer.id}`) : drafts.get(layer.id);
        return { ...layer, config: saved ?? layer.config };
    });
}

async function imageSources(scope: string) {
    const [batches, raw] = await Promise.all([loadTryOnBatches(scope), localForageStorageForScope(scope).getItem("shop-edit-records")]);
    const parsed: unknown = raw ? JSON.parse(raw) : [];
    const edits: ShopEditRecord[] = Array.isArray(parsed) ? parsed : [];
    const sources = new Map<string, { taskId?: string; resourceId?: string; waiting?: boolean }>();
    for (const batch of batches) for (const job of batch.jobs) sources.set(`t:${batch.id}:${job.key}`, { taskId: job.taskId, waiting: job.state === "waiting" || job.state === "submitting" });
    for (const edit of edits) if (edit?.id) sources.set(`e:${edit.id}`, { taskId: edit.taskId, resourceId: edit.state === "done" ? edit.resourceId : undefined, waiting: edit.state === "waiting" || edit.state === "submitting" });
    return sources;
}

async function restoreVideoReceipt(scope: string, projectId: string, node: CanvasLayer) {
    const raw = await submissionStorageForScope(scope).getItem(`shop-canvas-video:shop-canvas:${scope}:${projectId}:${node.id}`);
    if (!raw) return node;
    const receipt = JSON.parse(raw);
    if (!receipt || typeof receipt.id !== "string" || !Array.isArray(receipt.draft?.references)) throw new Error("视频提交记录读取失败，已保留原始数据");
    if (!receipt.taskId || receipt.taskId === node.videoTaskId) return node;
    return { ...node, normalVideoDraft: receipt.draft, videoTaskId: receipt.taskId, videoFailed: false, videoResultUnavailable: false };
}

export function hasPendingVideo(node: CanvasLayer) {
    return Boolean(!node.resourceId && !node.videoFailed && (node.videoTaskId || node.videoProjectId));
}

async function recoverVideo(node: CanvasLayer): Promise<CanvasLayer> {
    let resourceId: string | undefined;
    if (node.videoTaskId) {
        const task = await queryGenerationTask(node.videoTaskId);
        if (task.status === "failed" || task.status === "cancelled") return { ...node, videoFailed: true };
        resourceId = workbenchTaskOutputs(task, "video").find((output) => output.resourceId)?.resourceId;
    } else if (node.videoProjectId) {
        const project = await getVideoReplicationProject(node.videoProjectId);
        if (project.status === "failed") return { ...node, videoFailed: true };
        resourceId = project.outputs.findLast((output) => output.status === "completed" && output.resourceId)?.resourceId;
    }
    return resourceId ? { ...node, type: "video", resourceId, videoResultUnavailable: false } : node;
}

/** 只查询旧任务。列表和迁移都不能触发生成、重试或资源写入。 */
export async function recoverCanvasCoverNodes(scope: string, value: unknown, projectId?: string, pendingImages?: ReadonlyMap<string, string | undefined>): Promise<CanvasLayer[]> {
    if (!Array.isArray(value) || getActiveUserScope() !== scope) return [];
    const nodes = value.filter((node): node is CanvasLayer => Boolean(node && typeof node === "object"));
    const sources = nodes.some((node) => node.generationKey && !node.resourceId && !pendingImages?.get(node.id)) ? await imageSources(scope) : undefined;
    const missing = nodes.filter((node) => !node.resourceId && (node.generationKey || hasPendingVideo(node) || (projectId && node.type === "draft" && node.draftKind === "product-video")));
    const recovered = new Map<CanvasLayer, CanvasLayer>();
    for (let offset = 0; offset < missing.length; offset += 4) {
        if (getActiveUserScope() !== scope) return [];
        await Promise.all(
            missing.slice(offset, offset + 4).map(async (original) => {
                const node = projectId && original.type === "draft" && original.draftKind === "product-video" ? await restoreVideoReceipt(scope, projectId, original) : original;
                if (getActiveUserScope() !== scope) return;
                if (hasPendingVideo(node)) {
                    // 网络错误与运行中的任务一样保留本机恢复入口。
                    recovered.set(original, await recoverVideo(node).catch(() => node));
                    return;
                }
                const source = node.generationKey ? sources?.get(node.generationKey) : undefined;
                const pendingTaskId = pendingImages?.get(node.id);
                if (source?.resourceId && !pendingTaskId) {
                    recovered.set(original, { ...node, resourceId: source.resourceId });
                    return;
                }
                const taskId = pendingTaskId || source?.taskId;
                const task = taskId ? await queryGenerationTask(taskId).catch(() => undefined) : undefined;
                if (task?.status === "failed" || task?.status === "cancelled") return;
                const resourceId = task && outputResourceId(task);
                if (resourceId) recovered.set(original, { ...node, resourceId });
                else if (taskId || source?.waiting || (pendingImages?.has(node.id) && !source)) recovered.set(original, { ...node, imagePending: { taskId } });
            }),
        );
    }
    if (getActiveUserScope() !== scope) return [];
    return nodes.map((node) => recovered.get(node) ?? node);
}
