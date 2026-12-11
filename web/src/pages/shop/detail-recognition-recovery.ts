import { submissionStorageForScope } from "@/lib/localforage-storage";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import type { EcommerceDraft } from "@/services/api/ecommerce";
import { queryGenerationTask, type GenerationTask } from "@/services/api/task-center";

export type DetailRecognitionReceipt = { id: string; source: EcommerceDraft; inputSignature: string; settingsSignature: string; taskId?: string };
const KEY = "shop-detail-recognition";
const writes = new Map<string, Promise<unknown>>();

function updateReceipt<T>(scope: string, update: () => Promise<T>): Promise<T> {
    const pending = (writes.get(scope) || Promise.resolve()).catch(() => undefined).then(update);
    writes.set(scope, pending);
    void pending
        .finally(() => {
            if (writes.get(scope) === pending) writes.delete(scope);
        })
        .catch(() => undefined);
    return pending;
}

export async function readDetailRecognition(scope: string): Promise<DetailRecognitionReceipt | null> {
    const raw = await submissionStorageForScope(scope).getItem(KEY);
    if (!raw) return null;
    const receipt = JSON.parse(String(raw)) as DetailRecognitionReceipt;
    if (!receipt.id || !receipt.source || !receipt.inputSignature || !receipt.settingsSignature) throw new Error("识别恢复记录不完整，请从任务记录查看");
    return receipt;
}

export async function clearDetailRecognition(scope: string, id?: string) {
    await updateReceipt(scope, async () => {
        if (!id || (await readDetailRecognition(scope))?.id === id) await submissionStorageForScope(scope).removeItem(KEY);
    });
}

export async function deliverDetailRecognition(scope: string, receipt: DetailRecognitionReceipt, submit: () => Promise<GenerationTask>) {
    const session = captureUserSession();
    if (session.scope !== scope) throw new Error("账号已切换，识别请求已保留");
    const storage = submissionStorageForScope(scope);
    // Never persist model credentials. The source and stable submission ID are
    // sufficient to retrieve or reconcile the original paid request.
    await updateReceipt(scope, async () => storage.setItem(KEY, JSON.stringify(receipt)));
    assertCurrentUserSession(session);
    const current = await updateReceipt(scope, () => readDetailRecognition(scope));
    if (current?.id !== receipt.id) throw new Error("图片已清空或替换，原识别已从当前页面移除");
    const task = receipt.taskId ? await queryGenerationTask(receipt.taskId) : await submit();
    assertCurrentUserSession(session);
    await updateReceipt(scope, async () => {
        // Clearing or starting a new recognition owns the receipt from that point on.
        if ((await readDetailRecognition(scope))?.id === receipt.id) await storage.setItem(KEY, JSON.stringify({ ...receipt, taskId: task.id }));
    });
    return task;
}
