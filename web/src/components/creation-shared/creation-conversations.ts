import { translate } from "@/i18n";
import { createClientId } from "@/lib/client-id";
import { generationErrorMessage } from "@/lib/generation-error";
import { creationMessageMayHaveExternalVideoResult } from "@/lib/creation-message-recovery";
import { parseBackendGenerationResult, type BackendGenerationResult } from "@/services/api/generation-task";
import type { GenerationTask } from "@/services/api/task-center";
import { creationAttachmentKind, type CreationAttachment } from "./creation-assets";
import type { CreationConversation, CreationMessage, CreationShotRailEntry } from "./creation-types";

type CreationRuntime = typeof import("./creation-runtime");
export type PersistedCreationTask = GenerationTask & { creationResultUrls?: string[]; creationResultStorageKeys?: string[]; creationError?: string };

export function newConversation(): CreationConversation {
    return { id: createClientId(), title: translate("create.conversation.untitled"), updatedAt: new Date().toISOString(), messages: [] };
}

export function newMessage(role: CreationMessage["role"], content: string, extra: Partial<CreationMessage> = {}): CreationMessage {
    return { id: createClientId(), role, content, createdAt: new Date().toISOString(), ...extra };
}

export function creationShotRail(messages: CreationMessage[]): CreationShotRailEntry[] {
    const rail: CreationShotRailEntry[] = [];
    let ordinal = 0;
    let lastIndex = -1;
    for (const message of messages) {
        const isVideo = (message.mode || "text") === "video";
        if (message.role === "user") {
            if (!isVideo) continue;
            ordinal += 1;
            rail.push({ key: message.id, ordinal, user: message });
            lastIndex = rail.length - 1;
        } else if (isVideo && lastIndex >= 0 && !rail[lastIndex].result) {
            rail[lastIndex].result = message;
        }
    }
    return rail;
}

export function creationVideoShotOrdinal(shots: CreationShotRailEntry[], item: CreationMessage): number {
    const own = shots.find((entry) => (item.role === "user" ? entry.user.id === item.id : entry.result?.id === item.id));
    return own?.ordinal || 0;
}

export function completedCreationGenerationTask(
    runtime: CreationRuntime,
    input: { taskId: string; task?: GenerationTask; mode: "image" | "video"; prompt: string; result: BackendGenerationResult; conversationId: string; messageId: string; batchIndex?: number; batchCount?: number },
): GenerationTask {
    const now = new Date().toISOString();
    const task = input.task ?? { id: input.taskId, type: input.mode, status: "succeeded" as const, prompt: input.prompt, attempts: 1, createdAt: now, updatedAt: now };
    return runtime.projectGenerationTaskResult(
        {
            ...task,
            status: "succeeded",
            prompt: input.prompt,
            clientContext: {
                conversationId: input.conversationId,
                messageId: input.messageId,
                ...(typeof input.batchIndex === "number" ? { batchIndex: input.batchIndex } : {}),
                ...(typeof input.batchCount === "number" ? { batchCount: input.batchCount } : {}),
            },
        },
        input.result,
    );
}

export function isVideoAttachment(attachment: CreationAttachment): attachment is CreationAttachment & { url: string } {
    return creationAttachmentKind(attachment) === "video";
}

export function isImageAttachment(attachment: CreationAttachment): attachment is CreationAttachment & { dataUrl: string; width?: number; height?: number } {
    return creationAttachmentKind(attachment) === "image";
}

export function attachCreationTaskContexts(tasks: GenerationTask[], conversations: CreationConversation[]) {
    const contexts = new Map<string, { prompt: string; clientContext: NonNullable<GenerationTask["clientContext"]> }>();
    for (const conversation of conversations) {
        for (const [messageIndex, message] of conversation.messages.entries()) {
            if (message.role !== "assistant" || !message.taskIds?.length) continue;
            const prompt = conversation.messages[messageIndex - 1]?.role === "user" ? conversation.messages[messageIndex - 1].content : "";
            for (const [batchIndex, taskId] of message.taskIds.entries()) contexts.set(taskId, { prompt, clientContext: { conversationId: conversation.id, messageId: message.id, batchIndex, batchCount: message.taskIds.length } });
        }
    }
    return tasks.map((task) => {
        const context = contexts.get(task.id);
        return context
            ? {
                  ...task,
                  prompt: context.prompt,
                  clientContext: { ...context.clientContext, ...task.clientContext, batchIndex: task.clientContext?.batchCount ? (task.clientContext.batchIndex ?? 0) : context.clientContext.batchIndex },
              }
            : task;
    });
}

export async function materializeCreationTaskResults(runtime: CreationRuntime, tasks: GenerationTask[], signal?: AbortSignal): Promise<PersistedCreationTask[]> {
    return Promise.all(
        tasks.map(async (task): Promise<PersistedCreationTask> => {
            // 文本正文保存在 resultJson，不进入媒体资源化链路。
            if (task.status !== "succeeded" || !task.clientContext || task.type === "canvas_text") return task;
            try {
                const materialized = await runtime.runGenerationConsumer(signal, (managedSignal: AbortSignal) => runtime.materializeGenerationTaskAssets(task, managedSignal));
                const creationResultUrls = runtime.generationTaskMaterializedUrls(materialized);
                const creationResultStorageKeys = runtime.generationTaskMaterializedStorageKeys(materialized);
                return creationResultUrls.length || creationResultStorageKeys.length
                    ? { ...materialized, ...(creationResultUrls.length ? { creationResultUrls } : {}), ...(creationResultStorageKeys.length ? { creationResultStorageKeys } : {}) }
                    : materialized;
            } catch (error) {
                return { ...task, creationError: error instanceof Error ? error.message : translate("create.conversation.materializeFailed") };
            }
        }),
    );
}

/** 失败但后端没有确认任务失败（含旧版本未分类的失败）：作品可能已生成，应提供“重新获取结果”。 */
export function creationMessageNeedsResultSync(message: Pick<CreationMessage, "status" | "errorKind" | "taskIds"> & Partial<Pick<CreationMessage, "mode" | "error">>) {
    return message.status === "error" && Boolean(message.taskIds?.length) && (message.errorKind !== "task" || creationMessageMayHaveExternalVideoResult(message));
}

// 仍需用任务终态来收敛的媒体消息：生成中，或失败但后端没有确认失败。
function creationMediaMessageAwaitsTask(message: CreationMessage, revive: boolean) {
    if (message.role !== "assistant") return false;
    return revive || message.status === "pending" || creationMessageNeedsResultSync(message);
}

const clearedCreationSyncState = { syncInterrupted: undefined, errorKind: undefined, mediaRecoverable: undefined } satisfies Partial<CreationMessage>;

/** Stable slots keep completed pixels visible while other images are still running. */
export function creationImageSlots(message: CreationMessage, tasks: GenerationTask[]): CreationMessage["generationImages"] {
    if (message.mode !== "image") return undefined;
    const count = Math.max(1, Math.min(10, Number(message.settings?.count) || 1), ...tasks.map((task) => Math.min(10, task.clientContext?.batchCount || 1)));
    const slots: NonNullable<CreationMessage["generationImages"]> = Array.from({ length: count });
    for (const [fallback, task] of tasks.entries()) {
        if (task.type !== "canvas_image") continue;
        const index = task.clientContext?.batchIndex ?? fallback;
        if (!Number.isInteger(index) || index < 0 || index >= count) continue;
        let previewUrl = task.previewUrl;
        if (task.status === "succeeded") {
            try {
                previewUrl = parseBackendGenerationResult(task).images?.[0]?.dataUrl || previewUrl;
            } catch {
                /* Result recovery retains the task. */
            }
        }
        slots[index] = { id: task.id, status: task.status, stage: task.stage, mediaStage: task.mediaStage, progress: task.progress, previewUrl };
    }
    return slots;
}

/** 任务仍在进行：消息回到生成中，并刷新阶段与真实进度；没有变化时返回原对象，避免无谓重渲染与持久化。 */
function creationMessageWithObservedTask(message: CreationMessage, task: GenerationTask): CreationMessage {
    const progress = typeof task.progress === "number" && Number.isFinite(task.progress) ? Math.round(task.progress) : undefined;
    const unchanged =
        message.status === "pending" &&
        !message.syncInterrupted &&
        !message.error &&
        !message.errorKind &&
        message.generationStatus === task.status &&
        message.generationStage === task.stage &&
        message.generationMediaStage === task.mediaStage &&
        message.generationProgress === progress;
    if (unchanged) return message;
    return {
        ...message,
        ...clearedCreationSyncState,
        status: "pending",
        content: message.status === "pending" ? message.content : "",
        error: undefined,
        generationStatus: task.status,
        generationStage: task.stage,
        generationMediaStage: task.mediaStage,
        generationProgress: progress,
    };
}

export function reconcileCreationTaskMessages(runtime: CreationRuntime, conversations: CreationConversation[], tasks: PersistedCreationTask[], options: { reviveMessageIds?: ReadonlySet<string>; settleInterruptedBatches?: boolean } = {}) {
    let changed = false;
    const next = conversations.map((conversation) => {
        let conversationChanged = false;
        let completedAt = conversation.updatedAt;
        const messages = conversation.messages.map((message) => {
            const taskIds = new Set(message.taskIds || []);
            const matches = tasks
                .filter((task) => taskIds.has(task.id) || (task.clientContext?.conversationId === conversation.id && task.clientContext.messageId === message.id))
                .sort((left, right) => (left.clientContext?.batchIndex || 0) - (right.clientContext?.batchIndex || 0));
            const matchedTaskIds = Array.from(new Set([...(message.taskIds || []), ...matches.map((task) => task.id)]));
            const active = matches.filter((task) => task.status === "queued" || task.status === "running" || task.status === "reconciling");
            if (message.role === "assistant" && message.mode === "text") {
                const recovery = runtime.recoverCreationTextTask({ ...message, taskIds: matchedTaskIds }, matches);
                if (!recovery) {
                    if (matchedTaskIds.length === (message.taskIds || []).length && (!message.syncInterrupted || !active.length)) return message;
                    conversationChanged = true;
                    changed = true;
                    return { ...message, taskIds: matchedTaskIds, ...(active.length ? { syncInterrupted: undefined } : {}) };
                }
                completedAt = matches.reduce((latest, task) => (conversationTimestamp(task.updatedAt) > conversationTimestamp(latest) ? task.updatedAt : latest), completedAt);
                conversationChanged = true;
                changed = true;
                return { ...message, ...recovery, syncInterrupted: undefined };
            }
            if (!creationMediaMessageAwaitsTask(message, Boolean(options.reviveMessageIds?.has(message.id)))) return message;
            const expectedTaskCount = Math.max(message.mode === "image" ? Math.min(10, Number(message.settings?.count) || 0) : 0, ...matches.map((task) => task.clientContext?.batchCount || 0));
            const missingCount = Math.max(0, expectedTaskCount - matches.length);
            // Recovery owns only submissions no longer running in this page. A requested
            // slot without a task must not wait forever after every known task has ended.
            // Still wait for every persisted ID: subscription snapshots arrive one at a time.
            const allKnownTasksObserved = [...taskIds].every((id) => matches.some((task) => task.id === id));
            if (!matches.length || !allKnownTasksObserved || (missingCount && !options.settleInterruptedBatches) || active.length) {
                let observed = active.length ? creationMessageWithObservedTask(message, active[0]) : message;
                const previews = matches.filter((task) => task.type === "canvas_image" && task.previewUrl).map((task) => task.previewUrl!);
                if (JSON.stringify(previews) !== JSON.stringify(message.generationPreviewUrls || [])) observed = { ...observed, generationPreviewUrls: previews };
                const generationImages = creationImageSlots(message, matches);
                if (JSON.stringify(generationImages) !== JSON.stringify(message.generationImages)) observed = { ...observed, generationImages };
                if (observed === message && matchedTaskIds.length === (message.taskIds || []).length) return message;
                conversationChanged = true;
                changed = true;
                return { ...observed, taskIds: matchedTaskIds };
            }

            const succeeded = matches.filter((task) => task.status === "succeeded");
            const resultUrls = Array.from(new Set(succeeded.flatMap(creationTaskResultUrls)));
            const resultStorageKeys = Array.from(new Set(succeeded.flatMap(creationTaskResultStorageKeys)));
            const failedCount = matches.filter((task) => task.status !== "succeeded" || Boolean(task.creationError)).length;
            const nextTaskIds = Array.from(new Set([...(message.taskIds || []), ...matches.map((task) => task.id)]));
            completedAt = matches.reduce((latest, task) => (conversationTimestamp(task.updatedAt) > conversationTimestamp(latest) ? task.updatedAt : latest), completedAt);
            conversationChanged = true;
            changed = true;

            if (resultUrls.length || resultStorageKeys.length) {
                const content =
                    message.mode === "video"
                        ? translate("create.status.videoGenerated")
                        : failedCount
                          ? translate("create.status.imagesPartiallyGenerated", { done: resultStorageKeys.length || resultUrls.length, failed: failedCount })
                          : translate("create.status.imageGenerated");
                return {
                    ...message,
                    ...clearedCreationSyncState,
                    status: "done" as const,
                    content: missingCount ? `${resultStorageKeys.length || resultUrls.length} 张图片已生成，${missingCount + failedCount} 张未完成` : content,
                    ...(resultUrls.length ? { resultUrls } : {}),
                    ...(resultStorageKeys.length ? { resultStorageKeys } : {}),
                    error: undefined,
                    generationStatus: "succeeded" as const,
                    generationImages: undefined,
                    generationPreviewUrls: undefined,
                    taskIds: nextTaskIds,
                };
            }
            // A transient browser fetch/poll failure can mark a message as failed after the
            // provider task has succeeded. Keep the original error until assets are ready;
            // once materialized, the branch above restores the completed image without charging again.
            if (message.status === "error" && message.errorKind === "task" && !options.reviveMessageIds?.has(message.id)) return message;
            if (matches.every((task) => task.status === "cancelled")) {
                return { ...message, ...clearedCreationSyncState, status: "cancelled" as const, content: translate("create.status.stopped"), error: undefined, generationStatus: "cancelled" as const, taskIds: nextTaskIds };
            }
            // 任务成功但结果没能载入（资源化失败）不是生成失败：保留“重新获取结果”，不引导重新付费生成。
            const unavailable = succeeded.find((task) => task.creationError) || succeeded[0];
            const failed = matches.find((task) => task.status === "failed");
            if (unavailable) {
                return {
                    ...message,
                    ...clearedCreationSyncState,
                    status: "error" as const,
                    content: translate("create.status.failed"),
                    errorKind: "sync" as const,
                    error: generationErrorMessage(unavailable.creationError || translate("create.conversation.resultUnreadable")),
                    generationStatus: "succeeded" as const,
                    taskIds: nextTaskIds,
                };
            }
            return {
                ...message,
                ...clearedCreationSyncState,
                status: "error" as const,
                content: translate("create.status.failed"),
                errorKind: "task" as const,
                mediaRecoverable: matches.some((task) => task.status === "failed" && task.canRecoverMedia) || undefined,
                error: generationErrorMessage(failed?.error || translate("create.conversation.noResult")),
                generationStatus: failed ? ("failed" as const) : message.generationStatus,
                generationMediaStage: failed?.mediaStage,
                taskIds: nextTaskIds,
            };
        });
        return conversationChanged ? { ...conversation, messages, updatedAt: completedAt } : conversation;
    });
    return changed ? next : conversations;
}

function creationTaskResultUrls(task: PersistedCreationTask) {
    if (task.creationResultUrls?.length) return task.creationResultUrls;
    return [];
}

function creationTaskResultStorageKeys(task: PersistedCreationTask) {
    if (task.creationResultStorageKeys?.length) return task.creationResultStorageKeys;
    return [];
}

export function conversationTimestamp(value: string) {
    const timestamp = new Date(value).getTime();
    return Number.isFinite(timestamp) ? timestamp : 0;
}
