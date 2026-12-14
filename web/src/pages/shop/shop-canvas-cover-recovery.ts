import { localForageStorageForScope } from "@/lib/localforage-storage";
import { getActiveUserScope } from "@/lib/user-scope";
import type { CanvasLayer } from "@/pages/shop/shop-workflow-layer";
import { loadTryOnBatches } from "@/pages/ecommerce/tryon/tryon-store";
import { outputResourceId } from "@/pages/ecommerce/tryon/tryon-runtime";
import { queryGenerationTask } from "@/services/api/task-center";
import type { ShopEditRecord } from "./shop-edits";

/** Read only: a task may finish after leaving the canvas, before its snapshot receives the resource. */
export async function recoverCanvasCoverNodes(scope: string, value: unknown): Promise<CanvasLayer[]> {
    if (!Array.isArray(value)) return [];
    const nodes = value.filter((node): node is CanvasLayer => Boolean(node && typeof node === "object"));
    const missing = nodes.filter((node) => node.generationKey && !node.resourceId);
    if (!missing.length) return nodes;
    const [batches, raw] = await Promise.all([loadTryOnBatches(scope), localForageStorageForScope(scope).getItem("shop-edit-records")]);
    if (getActiveUserScope() !== scope) return [];
    const parsed: unknown = raw ? JSON.parse(raw) : [];
    const edits: ShopEditRecord[] = Array.isArray(parsed) ? parsed : [];
    const sources = new Map<string, { taskId?: string; resourceId?: string }>();
    for (const batch of batches) for (const job of batch.jobs) sources.set(`t:${batch.id}:${job.key}`, { taskId: job.taskId });
    for (const edit of edits) if (edit?.id) sources.set(`e:${edit.id}`, { taskId: edit.taskId, resourceId: edit.state === "done" ? edit.resourceId : undefined });
    const recovered = new Map<string, string>();
    // Bound concurrent task reads; never submit or retry generation from the project list.
    for (let offset = 0; offset < missing.length; offset += 4) {
        if (getActiveUserScope() !== scope) return [];
        await Promise.all(
            missing.slice(offset, offset + 4).map(async (node) => {
                const source = sources.get(node.generationKey!);
                const resourceId =
                    source?.resourceId ||
                    (source?.taskId
                        ? await queryGenerationTask(source.taskId)
                              .then(outputResourceId)
                              .catch(() => "")
                        : "");
                if (resourceId) recovered.set(node.id, resourceId);
            }),
        );
    }
    if (getActiveUserScope() !== scope) return [];
    return nodes.map((node) => (recovered.has(node.id) ? { ...node, resourceId: recovered.get(node.id) } : node));
}
