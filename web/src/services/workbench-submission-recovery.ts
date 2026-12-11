import localforage from "localforage";
import { submissionStorageForScope } from "@/lib/localforage-storage";
import { assertCurrentUserSession, captureUserSession, getActiveUserScope } from "@/lib/user-scope";
import type { WorkbenchReference } from "@/pages/workbench/workbench-composer";
import type { WorkbenchKind } from "@/services/api/workbench";
import type { GenerationTask } from "@/services/api/task-center";
import type { AiConfig } from "@/stores/use-config-store";

export type BatchRequest = {
    kind: WorkbenchKind;
    route: "workbench" | "tasks";
    prompt: string;
    model: string;
    logicalModelId?: string;
    channelId?: string;
    toolId?: string;
    presetId?: string;
    parameters: Record<string, unknown>;
    references: WorkbenchReference[];
    generationConfig: Partial<AiConfig>;
    videoOperation?: string;
};
export type LocalBatch = {
    id: string;
    createdAt: string;
    prompt: string;
    toolName?: string;
    modelLabel: string;
    parameters: Record<string, unknown>;
    ratio?: number;
    plan: number[];
    states: Array<"pending" | "submitting" | "created" | "failed">;
    receipts: Record<number, GenerationTask>;
    submitting: boolean;
    error?: string;
    request: BatchRequest;
};
const PREFIX = "workbench-submission:";
const writes = new Map<string, Promise<unknown>>();

// Freeze generation choices, never a channel, credential, URL or media blob.
export function workbenchGenerationOptions(config: Partial<AiConfig>): Partial<AiConfig> {
    const { model, imageModel, videoModel, size, quality, imageResolution, count, videoSeconds, vquality, videoGenerateAudio, videoWatermark, transparentBackground, imageParameters } = config;
    return { model, imageModel, videoModel, size, quality, imageResolution, count, videoSeconds, vquality, videoGenerateAudio, videoWatermark, transparentBackground, imageParameters };
}

function write(scope: string, id: string, operation: () => Promise<unknown> | unknown) {
    const key = `${scope}:${id}`;
    const pending = (writes.get(key) || Promise.resolve()).catch(() => undefined).then(operation);
    writes.set(key, pending);
    void pending.catch(() => undefined);
    return pending;
}

export function saveWorkbenchBatch(scope: string, batch: LocalBatch) {
    const snapshot = JSON.stringify({ ...batch, request: { ...batch.request, generationConfig: workbenchGenerationOptions(batch.request.generationConfig), references: batch.request.references.map((ref) => ({ ...ref, previewUrl: "" })) } });
    return write(scope, batch.id, () => submissionStorageForScope(scope).setItem(PREFIX + batch.id, snapshot));
}

export async function submitWorkbenchBatchSlot(scope: string, batch: LocalBatch, index: number, submit: (request: BatchRequest, plan: number[], index: number, batchId: string, submissionId: string) => Promise<GenerationTask>) {
    const session = captureUserSession();
    if (scope !== session.scope || !scope || session.userId === "guest") throw new Error("账号已切换，原批次已保留");
    if (batch.receipts[index]) return batch.receipts[index];
    await saveWorkbenchBatch(scope, batch);
    assertCurrentUserSession(session);
    return submit(batch.request, batch.plan, index, batch.id, `${batch.id}:${index}`);
}

export function removeWorkbenchBatch(scope: string, id: string) {
    return write(scope, id, () => submissionStorageForScope(scope).removeItem(PREFIX + id));
}

export async function loadWorkbenchBatches(scope: string, kind: WorkbenchKind): Promise<LocalBatch[]> {
    const suffix = `:user:${scope}`;
    const result: LocalBatch[] = [];
    for (const key of (await localforage.keys()).filter((key) => key.startsWith(PREFIX) && key.endsWith(suffix))) {
        if (getActiveUserScope() !== scope) return [];
        const raw = await submissionStorageForScope(scope).getItem(key.slice(0, -suffix.length));
        if (!raw) continue;
        const batch = JSON.parse(String(raw)) as LocalBatch;
        if (batch.request.kind !== kind) continue;
        // A disconnected browser does not prove failure or authorize a new
        // charge. Continue with the original per-slot identity on explicit retry.
        result.push({ ...batch, submitting: false, states: batch.states.map((state, index) => (batch.receipts[index] ? "created" : state === "created" ? state : "failed")) });
    }
    return result;
}
