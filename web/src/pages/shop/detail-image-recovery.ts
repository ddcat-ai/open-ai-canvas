import localforage from "localforage";
import { createClientUUID } from "@/lib/client-id";
import { submissionStorageForScope } from "@/lib/localforage-storage";
import { assertCurrentUserSession, captureUserSession, getActiveUserScope } from "@/lib/user-scope";
import { updateCommerceCanvasImage } from "@/pages/ecommerce/continuation";
import { getEcommerceProject, listEcommerceRounds, patchEcommerceRoundImage, projectDraft, projectPlan, saveEcommerceProject, type EcommercePlanImage, type EcommerceProject } from "@/services/api/ecommerce";
import type { GenerationTask } from "@/services/api/task-center";
import { createWorkbenchTask, type CreateWorkbenchTaskInput } from "@/services/api/workbench";
import { ApiError } from "@/services/api/request";
import { detailProjectCache } from "./detail-project-cache";

const PREFIX = "detail-image-request:";
type Receipt = {
    input: CreateWorkbenchTaskInput;
    imageId: string;
    originalTaskId?: string;
    roundId?: string;
    intent?: string;
    patch: Partial<EcommercePlanImage>;
    task?: GenerationTask;
};
const locks = new Map<string, Promise<{ task: GenerationTask; project: EcommerceProject }>>();

function deliver(scope: string, key: string, receipt: Receipt) {
    const lockKey = `${scope}:${key}`;
    const existing = locks.get(lockKey);
    if (existing) return existing;
    const work = (async () => {
        const session = captureUserSession();
        if (session.scope !== scope) throw new Error("账号已切换，原图片任务已保留");
        const storage = submissionStorageForScope(scope);
        await storage.setItem(key, JSON.stringify(receipt));
        assertCurrentUserSession(session);
        let task = receipt.task;
        if (!task) {
            try {
                task = await createWorkbenchTask(receipt.input);
            } catch (error) {
                if (error instanceof ApiError && error.status && error.status >= 400 && error.status < 500 && ![401, 408, 429].includes(error.status) && !error.retryable) await storage.removeItem(key);
                throw error;
            }
        }
        receipt = { ...receipt, task };
        await storage.setItem(key, JSON.stringify(receipt));
        assertCurrentUserSession(session);
        const projectId = receipt.input.ecommerceProjectId!;
        let latest = await getEcommerceProject(projectId);
        assertCurrentUserSession(session);
        const apply = (image: EcommercePlanImage) => ({ ...image, ...receipt.patch, ...(receipt.patch.manualPrompt ? { prompt: task.prompt || receipt.patch.prompt } : {}), taskId: task.id });
        if (receipt.roundId) {
            let before: number | undefined;
            for (;;) {
                const page = await listEcommerceRounds(projectId, { limit: 50, before });
                assertCurrentUserSession(session);
                const round = page.rounds.find((item) => item.id === receipt.roundId);
                if (round) {
                    const image = round.plan?.images.find((item) => item.id === receipt.imageId);
                    if (!image || (image.taskId !== receipt.originalTaskId && image.taskId !== task.id)) throw new Error("修改任务已提交，但这张图的方案已更新，请在任务记录中查看结果");
                    if (image.taskId !== task.id) await patchEcommerceRoundImage(projectId, round.id, image.id, { version: round.version, image: { ...apply(image), roundId: round.id } });
                    break;
                }
                if (!page.hasMore || !page.rounds.length) throw new Error("图片任务已提交，原历史轮次已移除，请在任务记录中查看结果");
                before = page.rounds[page.rounds.length - 1].ordinal;
            }
        } else {
            const plan = projectPlan(latest);
            const image = plan?.images.find((item) => item.id === receipt.imageId);
            if (!plan || !image || (image.taskId !== receipt.originalTaskId && image.taskId !== task.id)) throw new Error("修改任务已提交，但这张图的方案已更新，请在任务记录中查看结果");
            if (image.taskId !== task.id)
                latest = await saveEcommerceProject(latest, projectDraft(latest), updateCommerceCanvasImage(plan, image.id, apply), latest.activeRoundId ? { historyMode: "rounds", advanceRound: false, activeRoundId: latest.activeRoundId } : undefined);
        }
        assertCurrentUserSession(session);
        detailProjectCache.remember(scope, [latest]);
        await detailProjectCache.flush(scope);
        await storage.removeItem(key);
        return { task, project: latest };
    })().finally(() => locks.delete(lockKey));
    locks.set(lockKey, work);
    return work;
}

// Persist the original request before charging, and retain it until its task
// has been linked to the project. A refresh can replay either half safely.
export async function submitDetailImage(input: CreateWorkbenchTaskInput, image: EcommercePlanImage, roundId: string | undefined, patch: Partial<EcommercePlanImage>, intent?: string) {
    const scope = getActiveUserScope();
    if (!scope || scope === "guest" || !input.ecommerceProjectId) throw new Error("请登录后生成图片");
    const key = `${PREFIX}${input.ecommerceProjectId}:${roundId || "current"}:${image.id}`;
    const raw = await submissionStorageForScope(scope).getItem(key);
    if (raw) {
        const previous = JSON.parse(String(raw)) as Receipt;
        const withoutId = (value: CreateWorkbenchTaskInput) => ({ ...value, clientSubmissionId: undefined });
        // Regeneration can choose a random variation; an unchanged intent must replay its stored prompt verbatim.
        const same = previous.intent && intent ? previous.intent === intent : JSON.stringify(withoutId(previous.input)) === JSON.stringify(withoutId(input));
        if (!same) throw new Error("上一张图片任务正在恢复，请稍后再修改要求");
        return deliver(scope, key, previous);
    }
    return deliver(scope, key, { input: { ...input, clientSubmissionId: input.clientSubmissionId || createClientUUID() }, imageId: image.id, originalTaskId: image.taskId, roundId, patch, intent });
}

export async function resumeDetailImages(scope: string, saved: (project: EcommerceProject) => void) {
    const suffix = `:user:${scope}`;
    for (const fullKey of (await localforage.keys()).filter((key) => key.startsWith(PREFIX) && key.endsWith(suffix))) {
        if (getActiveUserScope() !== scope) return;
        const key = fullKey.slice(0, -suffix.length);
        const raw = await submissionStorageForScope(scope).getItem(key);
        if (!raw) continue;
        try {
            const result = await deliver(scope, key, JSON.parse(String(raw)) as Receipt);
            if (getActiveUserScope() === scope) saved(result.project);
        } catch {
            // Keep the receipt and task identity through offline/auth failures.
        }
    }
}
