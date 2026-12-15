import { saveRequiredLocalItem, submissionStorageForScope } from "@/lib/localforage-storage";
import type { CanvasLayer } from "@/pages/shop/shop-workflow-layer";
import { addShopCanvasProject, shopCanvasProjectLayerKey } from "./shop-canvas-projects";
import { IMAGE_WORKFLOW_LIBRARY } from "./shop-image-workflow-library";

export const SHOP_WORKFLOW_CATEGORIES = ["商品", "服饰", "视频"] as const;
export type ShopWorkflowCategory = (typeof SHOP_WORKFLOW_CATEGORIES)[number];
export type ShopWorkflow = { id: string; name: string; nodes: CanvasLayer[]; description?: string; cover?: string; coverThumbnail?: string; category?: ShopWorkflowCategory; requirements?: string[]; limitation?: string };
export const SYSTEM_WORKFLOWS: ShopWorkflow[] = IMAGE_WORKFLOW_LIBRARY;

export async function readShopWorkflows(scope: string): Promise<ShopWorkflow[]> {
    // 保存时会用这个列表重建全部工作流，读取失败不能按空列表覆盖。
    const raw = await submissionStorageForScope(scope).getItem("shop-canvas-workflows");
    const value: unknown = raw ? JSON.parse(String(raw)) : [];
    if (!Array.isArray(value)) throw new Error("本机工作流列表无法读取");
    return value.filter((t): t is ShopWorkflow => typeof t?.id === "string" && typeof t.name === "string" && Array.isArray(t.nodes));
}

export async function saveShopWorkflow(scope: string, workflow: ShopWorkflow) {
    const previous = await readShopWorkflows(scope);
    const next = [...previous, workflow];
    await saveRequiredLocalItem(scope, "shop-canvas-workflows", JSON.stringify(next));
    return next;
}

/** A copied workflow is a disconnected snapshot: all links and groups receive fresh identities. */
export function cloneWorkflowNodes(source: CanvasLayer[], group = false): CanvasLayer[] {
    const ids = new Map<string, string>(source.map((n) => [n.id, crypto.randomUUID()]));
    const groupId = crypto.randomUUID();
    const groups = new Map(source.filter((n) => n.groupId).map((n) => [n.groupId!, crypto.randomUUID()]));
    return structuredClone(source).map((n) => ({
        ...n,
        id: ids.get(n.id)!,
        config: n.draftKind === "video-replace" && n.config && typeof n.config === "object" && "video" in n.config && n.config.video && typeof n.config.video === "object" ? { ...n.config, video: { ...n.config.video, projectId: undefined } } : n.config,
        type: n.type === "generation" ? (n.resourceId ? "image" : "draft") : n.type,
        generationKey: undefined,
        imagePending: undefined,
        videoProjectId: undefined,
        videoTaskId: undefined,
        videoResultUnavailable: undefined,
        videoStage: undefined,
        videoFailed: undefined,
        normalVideoDraft: n.normalVideoDraft ? { ...n.normalVideoDraft, references: n.normalVideoDraft.references.filter(ref => !ref.id.startsWith("canvas-ref:")) } : undefined,
        normalVideoLinks: undefined,
        inputs: n.inputs?.map((id) => ids.get(id)).filter((id): id is string => Boolean(id)),
        managedInputIds: n.managedInputIds?.map((id) => ids.get(id)).filter((id): id is string => Boolean(id)),
        groupId: group ? groupId : n.groupId ? groups.get(n.groupId) : undefined,
    }));
}

export async function copyWorkflowProject(scope: string, userId: string, workflow: ShopWorkflow) {
    const project = { id: crypto.randomUUID(), name: workflow.name, updatedAt: new Date().toISOString() };
    const nodes = cloneWorkflowNodes(workflow.nodes, true);
    await saveRequiredLocalItem(scope, shopCanvasProjectLayerKey(userId, project.id), JSON.stringify(nodes));
    await addShopCanvasProject(userId, project);
    return project;
}
