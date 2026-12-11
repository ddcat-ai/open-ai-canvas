import { generationErrorMessage } from "@/lib/generation-error";
import { isMissingVideoResult } from "@/lib/creation-message-recovery";
import { workspaceApiPath, workspaceTeamId } from "@/lib/workspace-routes";
import { createClientUUID } from "@/lib/client-id";
import { ApiError, http, apiBaseURL, type BackendEnvelope } from "@/services/api/request";
import { consumeTaskTextStream, createTaskTextStreamParser, type TaskTextStreamEvent } from "@/services/api/task-text-stream";
import { recordDiagnosticEvent } from "@/services/diagnostics/client-diagnostics";
import { observeGenerationTaskStatus, observeGenerationTaskStatuses } from "@/services/generation-completion-tracker";
import { assertCurrentUserSession, captureUserSession, getActiveUserScope } from "@/lib/user-scope";
import { cacheGenerationTasks, forgetCachedGenerationTask } from "@/services/generation-task-cache";

export type { BackendEnvelope } from "@/services/api/request";

export type TaskStatus = "queued" | "running" | "reconciling" | "succeeded" | "failed" | "cancelled";
export type TaskBillingStatus = "reserved" | "running" | "settled" | "refunded" | "uncertain";
export type ProviderCancelStatus = "requested" | "confirmed" | "uncertain";
export type GenerationTaskResultState = "NOT_AVAILABLE" | "PENDING_MATERIALIZATION" | "MATERIALIZING" | "READY" | "FAILED_RETRYABLE" | "FAILED_PERMANENT";
export type GenerationTaskOutput = {
    outputIndex: number;
    mediaType: "image" | "video" | "audio";
    providerArtifactRef?: string;
    materializedAssetId?: string;
    materializationErrorCode?: string;
};

export type GenerationRouteAttempt = {
    id: string;
    attemptNumber: number;
    channelId: string;
    channelName?: string;
    channelModelId: string;
    executionModelId?: string;
    status: string;
    dispatchState: string;
    httpStatus?: number;
    failureCode?: string;
    switchReason?: string;
    startedAt: string;
    completedAt?: string;
    durationMs?: number;
};

export type GenerationTask = {
    id: string;
    clientOperationId?: string;
    retryOf?: string;
    attemptGroupId?: string;
    projectId?: string;
    type: string;
    status: TaskStatus;
    progress?: number;
    stage?: string;
    mediaStage?: "download" | "upload" | "local_save" | "register" | "completed" | "checkpoint";
    canRecoverMedia?: boolean;
    prompt: string;
    /** 服务端已隐藏内部生成提示词，界面不得从旧摘要或参数恢复。 */
    promptHidden?: boolean;
    operation?: string;
    provider?: string;
    model?: string;
    selectedExecutionModelId?: string;
    actualExecutionModelId?: string;
    compatibleModelFallback?: boolean;
    routeAttemptCount?: number;
    autoSwitchCount?: number;
    routeAttempts?: GenerationRouteAttempt[];
    providerRequestId?: string;
    providerCancelStatus?: ProviderCancelStatus;
    providerCancelError?: string;
    providerCancelAttempts?: number;
    providerCancelRequestedAt?: string;
    providerCancelledAt?: string;
    errorCode?: string;
    officialStatus?: "pending" | "processing" | "completed" | "failed" | "cancelled";
    receiptRecorded?: boolean;
    previewUrl?: string;
    previewKind?: "image" | "video";
    previewPosterUrl?: string;
    inputJson?: string;
    resultJson?: string;
    resultState?: GenerationTaskResultState;
    outputs?: GenerationTaskOutput[];
    textDraft?: string;
    error?: string;
    attempts: number;
    startedAt?: string;
    completedAt?: string;
    createdAt: string;
    updatedAt: string;
    /** 计费摘要：冻结额与实收分列，只有已结算订单才有 chargedMicrocredits。 */
    billing?: {
        /** 下单时的冻结额（预授权），不是实际扣费；与 reservedMicrocredits 相同。 */
        amountMicrocredits: number;
        reservedMicrocredits: number;
        /** 已结算（settled）时的实收，已扣除差额退回；其余状态不返回。 */
        chargedMicrocredits?: number;
        /** 已退回金额：结算时的差额退回，或失败后整笔退回。 */
        refundedMicrocredits: number;
        status: TaskBillingStatus;
    };
    clientContext?: {
        assetTitle?: string;
        conversationId?: string;
        messageId?: string;
        nodeId?: string;
        /** 工作台一次提交拆出的多个任务共用的批次 ID；batchIndex 为 0 时后端省略该字段。 */
        batchId?: string;
        batchIndex?: number;
        batchCount?: number;
        domainProjectId?: string;
        chapterId?: string;
        chapterOperation?: "characters" | "storyboard";
        shotId?: string;
        workflowStepId?: string;
        artifactType?: string;
    };
    created_at?: string;
    updated_at?: string;
};

export type ProviderTaskQueryResult = {
    task: GenerationTask;
    providerStatus: string;
    recovered: boolean;
    billingSettled: boolean;
};

export type TaskTextDelta = {
    id: string;
    taskId: string;
    sequence: number;
    content: string;
    byteCount: number;
    createdAt: string;
    expiresAt: string;
};

export type TaskTextReplay = {
    deltas: TaskTextDelta[];
    textDraft?: string;
    finalText?: string;
    complete: boolean;
    status: TaskStatus;
    stage?: string;
    progress: number;
    error?: string;
};

export type TaskLog = {
    id: string;
    taskId: string;
    level: "info" | "warn" | "error";
    stage: string;
    errorCode?: string;
    /** 后端日志里的人读文本（已剥离 stage=/error= 等结构化字段），失败原因排查靠它。 */
    message?: string;
    provenance: "task_state" | "provider_observation" | "background_reconcile" | "manual_refresh" | "backend";
    observedAt?: string;
    createdAt: string;
};

export type CreateTaskInput = {
    clientSubmissionId?: string;
    idempotencyKey?: string;
    maxChargeMicrocredits?: number;
    projectId?: string;
    type?: string;
    operation?: string;
    prompt: string;
    provider?: string;
    model?: string;
    logicalModelId?: string;
    input?: Record<string, unknown>;
};
export async function createGenerationTask(input: CreateTaskInput) {
    if (workspaceTeamId) {
        if (input.type !== "canvas_text" || input.operation !== "text" || input.input?.mode !== "text") throw new Error("团队空间当前仅支持文本生成，图片和视频模型暂不可用");
        const session = captureUserSession();
        const quote = await http.post<{ maxChargeMicrocredits: number }>("/tasks/quote", input);
        assertCurrentUserSession(session);
        if (!Number.isSafeInteger(quote.maxChargeMicrocredits) || quote.maxChargeMicrocredits < 0) throw new Error("未取得有效的积分报价");
        if (!window.confirm(`本次生成将从你的团队额度中扣除最多 ${quote.maxChargeMicrocredits / 1_000_000} 积分，继续生成？`)) throw new DOMException("已取消生成", "AbortError");
        const metadata = input.input?.metadata as { clientOperationId?: string; messageId?: string } | undefined;
        input = { ...input, maxChargeMicrocredits: quote.maxChargeMicrocredits, idempotencyKey: input.idempotencyKey || metadata?.clientOperationId || metadata?.messageId || createClientUUID() };
    }
    const metadata = input.input?.metadata as Record<string, unknown> | undefined;
    const commerceProjectId = metadata?.source === "ecommerce-agent" && input.type === "canvas_text" && typeof metadata.ecommerceProjectId === "string" ? metadata.ecommerceProjectId : undefined;
    const path = commerceProjectId ? `/ecommerce/projects/${encodeURIComponent(commerceProjectId)}/tasks` : "/tasks";
    return http.post<GenerationTask>(path, input).then((task) => {
        recordDiagnosticEvent({ level: "info", category: "task", message: "任务已创建", taskId: task.id, projectId: task.projectId });
        observeGenerationTaskStatus(task);
        cacheGenerationTasks([task]);
        notifyCanvasTaskCreated(task);
        // 创建任务时积分已被预占，不能等任务结束后才刷新可用余额。
        window.dispatchEvent(new CustomEvent("wallet:updated"));
        return task;
    });
}

export type GenerationTaskPageRequest = {
    limit: number;
    projectId?: string;
    activeOnly: boolean;
    cursor?: string;
    conversationId?: string;
    messageId?: string;
};

type GenerationTaskPage<T> = { tasks: T[]; nextCursor?: string };
type GenerationTaskListOptions = { projectId?: string; activeOnly?: boolean; conversationId?: string; messageId?: string };
type GenerationTaskListDependencies = {
    listBackend?(limit: number, options?: GenerationTaskListOptions, signal?: AbortSignal): Promise<GenerationTask[]>;
    listBackendPage?(request: GenerationTaskPageRequest, signal?: AbortSignal): Promise<GenerationTaskPage<GenerationTask>>;
};

const defaultGenerationTaskListDependencies: GenerationTaskListDependencies = {
    listBackendPage: async (page, signal) => {
        const tasks = await http.get<GenerationTask[]>("/tasks", {
            params: { pageSize: Math.min(page.limit, 100), projectId: page.projectId, activeOnly: page.activeOnly || undefined, cursor: page.cursor, conversationId: page.conversationId, messageId: page.messageId },
            signal,
        });
        return { tasks, nextCursor: tasks.length === page.limit ? tasks.at(-1)?.id : undefined };
    },
};

export async function listGenerationTasks(limit = 30, options?: GenerationTaskListOptions, dependencies: GenerationTaskListDependencies = defaultGenerationTaskListDependencies, signal?: AbortSignal) {
    if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
    const boundedLimit = Number.isFinite(limit) ? Math.max(1, Math.min(10_000, Math.trunc(limit))) : 30;
    const baseRequest = {
        limit: Math.min(100, boundedLimit),
        ...(options?.projectId ? { projectId: options.projectId } : {}),
        ...(options?.conversationId ? { conversationId: options.conversationId } : {}),
        ...(options?.messageId ? { messageId: options.messageId } : {}),
        activeOnly: options?.activeOnly === true,
    } satisfies GenerationTaskPageRequest;
    const backendPageReader =
        dependencies.listBackendPage ??
        (async (page: GenerationTaskPageRequest, pageSignal?: AbortSignal) => ({
            tasks:
                (await dependencies.listBackend?.(
                    page.limit,
                    {
                        ...(page.projectId ? { projectId: page.projectId } : {}),
                        activeOnly: page.activeOnly,
                    },
                    pageSignal,
                )) ?? [],
        }));
    const backendTasks = await collectGenerationTaskPages(backendPageReader, baseRequest, boundedLimit, signal);
    if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
    observeGenerationTaskStatuses(backendTasks);
    cacheGenerationTasks(backendTasks);
    return backendTasks
        .filter((task) => !options?.projectId || task.projectId === options.projectId)
        .filter((task) => !options?.activeOnly || task.status === "queued" || task.status === "running" || task.status === "reconciling")
        .sort((left, right) => right.updatedAt.localeCompare(left.updatedAt) || right.id.localeCompare(left.id))
        .slice(0, boundedLimit);
}

async function collectGenerationTaskPages<T>(readPage: (request: GenerationTaskPageRequest, signal?: AbortSignal) => Promise<GenerationTaskPage<T>>, baseRequest: GenerationTaskPageRequest, limit: number, signal?: AbortSignal) {
    const items: T[] = [];
    const seenCursors = new Set<string>();
    let cursor: string | undefined;
    do {
        if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
        const response = await readPage({ ...baseRequest, ...(cursor ? { cursor } : {}) }, signal);
        const page = Array.isArray(response) ? { tasks: response as T[] } : response;
        items.push(...page.tasks);
        if (!page.nextCursor || seenCursors.has(page.nextCursor)) break;
        seenCursors.add(page.nextCursor);
        cursor = page.nextCursor;
    } while (items.length < limit);
    return items.slice(0, limit);
}

export function queryGenerationTask(id: string, options?: { signal?: AbortSignal }) {
    return http.get<GenerationTask>(`/tasks/${encodeURIComponent(id)}`, { signal: options?.signal, timeout: 20_000 }).then(observedTask);
}

/** 所有任务读取都汇入完成跟踪，生成完成提醒不依赖某个页面是否还在轮询。 */
function observedTask(task: GenerationTask) {
    observeGenerationTaskStatus(task);
    cacheGenerationTasks([task]);
    return task;
}

type GenerationTaskSubscriptionDependencies = {
    queryTask(id: string, options?: { signal?: AbortSignal }): Promise<GenerationTask>;
    waitTask(id: string, options?: { signal?: AbortSignal; initialTask?: GenerationTask; onTaskUpdate?: (task: GenerationTask) => void }): Promise<GenerationTask>;
};

export function createGenerationTaskSubscriptionService(dependencies: GenerationTaskSubscriptionDependencies) {
    type Entry = {
        listeners: Set<(task: GenerationTask) => void>;
        latest?: GenerationTask;
        observation?: Promise<void>;
        controller?: AbortController;
        retry?: ReturnType<typeof setTimeout>;
        failures: number;
        scope: string;
    };
    const entries = new Map<string, Entry>();
    const publish = (entry: Entry, task: GenerationTask) => {
        if (entry.scope !== getActiveUserScope() || !entry.listeners.size) return;
        entry.latest = task;
        cacheGenerationTasks([task], entry.scope);
        for (const listener of entry.listeners) listener(task);
    };
    const observe = (id: string, entry: Entry) => {
        if (entry.observation || !entry.listeners.size || entry.scope !== getActiveUserScope()) return;
        if (entry.latest && ["succeeded", "failed", "cancelled"].includes(entry.latest.status)) return;
        if (entry.retry) clearTimeout(entry.retry);
        entry.retry = undefined;
        const controller = new AbortController();
        entry.controller = controller;
        entry.observation = (async () => {
            const initial = await dependencies.queryTask(id, { signal: controller.signal });
            if (controller.signal.aborted) return;
            publish(entry, initial);
            entry.failures = 0;
            if (initial.status === "succeeded" || initial.status === "failed" || initial.status === "cancelled") return;
            const terminal = await dependencies.waitTask(id, {
                initialTask: initial,
                signal: controller.signal,
                onTaskUpdate: (task) => {
                    if (!controller.signal.aborted) {
                        entry.failures = 0;
                        publish(entry, task);
                    }
                },
            });
            if (!controller.signal.aborted) publish(entry, terminal);
        })()
            .catch((error) => {
                if (controller.signal.aborted) return;
                console.warn("生成任务观察中断，将重连原任务", { taskId: id, error });
            })
            .finally(() => {
                if (entry.controller !== controller) return;
                entry.observation = undefined;
                if (controller.signal.aborted || !entry.listeners.size || entry.scope !== getActiveUserScope()) return;
                if (entry.latest && ["succeeded", "failed", "cancelled"].includes(entry.latest.status)) return;
                const delayMs = Math.min(30_000, 2_000 * 2 ** Math.min(entry.failures++, 4));
                entry.retry = setTimeout(() => observe(id, entry), delayMs);
            });
    };
    const reconnect = () => {
        for (const [id, entry] of entries) observe(id, entry);
    };
    let listening = false;
    return {
        refresh(task: GenerationTask) {
            cacheGenerationTasks([task]);
            const entry = entries.get(task.id);
            if (!entry || entry.scope !== getActiveUserScope()) return;
            // A retry reuses the task ID. Retire the old terminal observation.
            entry.controller?.abort();
            if (entry.retry) clearTimeout(entry.retry);
            entry.retry = undefined;
            entry.observation = undefined;
            entry.failures = 0;
            publish(entry, task);
            observe(task.id, entry);
        },
        subscribe(ids: readonly string[], listener: (task: GenerationTask) => void) {
            if (!listening && typeof window !== "undefined") {
                window.addEventListener("online", reconnect);
                listening = true;
            }
            const uniqueIds = [...new Set(ids)];
            const ownedEntries = new Map<string, Entry>();
            for (const id of uniqueIds) {
                const old = entries.get(id);
                if (old && old.scope !== getActiveUserScope()) {
                    old.controller?.abort();
                    if (old.retry) clearTimeout(old.retry);
                    old.listeners.clear();
                    entries.delete(id);
                }
                const entry = entries.get(id) ?? { listeners: new Set<(task: GenerationTask) => void>(), failures: 0, scope: getActiveUserScope() };
                entries.set(id, entry);
                ownedEntries.set(id, entry);
                entry.listeners.add(listener);
                if (entry.latest) listener(entry.latest);
                observe(id, entry);
            }
            return () => {
                for (const [id, entry] of ownedEntries) {
                    entry.listeners.delete(listener);
                    if (entry.listeners.size) continue;
                    entry.controller?.abort();
                    if (entry.retry) clearTimeout(entry.retry);
                    if (entries.get(id) === entry) entries.delete(id);
                }
                if (!entries.size && listening) {
                    window.removeEventListener("online", reconnect);
                    listening = false;
                }
            };
        },
    };
}

const generationTaskSubscriptionService = createGenerationTaskSubscriptionService({
    queryTask: (id, options) => queryGenerationTask(id, options),
    waitTask: (id, options) => waitForGenerationTask(id, options),
});

export function subscribeGenerationTasks(ids: readonly string[], listener: (task: GenerationTask) => void) {
    return generationTaskSubscriptionService.subscribe(ids, listener);
}

export function appendTaskTextDelta(id: string, content: string) {
    return http.post<TaskTextDelta>(`/tasks/${encodeURIComponent(id)}/text-deltas`, { content });
}

export function completeTextReplayTask(id: string, text: string) {
    return http.post<GenerationTask>(`/tasks/${encodeURIComponent(id)}/text-replay-complete`, { text });
}

export function queryTaskTextReplay(id: string, after = 0) {
    return http.get<TaskTextReplay>(`/tasks/${encodeURIComponent(id)}/text-deltas`, { params: { after } });
}

export function retryGenerationTask(id: string) {
    // 重试会在服务端预占/结算积分，与 cancel 对齐派发钱包事件，顶栏余额才不会停留在旧值。
    return http.post<GenerationTask>(`/tasks/${encodeURIComponent(id)}/retry`).then((task) => {
        generationTaskSubscriptionService.refresh(task);
        const observed = observedTask(task);
        window.dispatchEvent(new CustomEvent("wallet:updated"));
        return observed;
    });
}

export function recoverGenerationTaskMedia(id: string) {
    return http.post<GenerationTask>(`/tasks/${encodeURIComponent(id)}/recover-media`).then((task) => {
        generationTaskSubscriptionService.refresh(task);
        window.dispatchEvent(new CustomEvent("wallet:updated"));
        return task;
    });
}

export function cancelGenerationTask(id: string) {
    return http.post<GenerationTask>(`/tasks/${encodeURIComponent(id)}/cancel`).then((task) => {
        observeGenerationTaskStatus(task);
        cacheGenerationTasks([task]);
        window.dispatchEvent(new CustomEvent("canvas:task-cancelled", { detail: { task } }));
        window.dispatchEvent(new CustomEvent("wallet:updated"));
        return task;
    });
}

export function canQueryFailedVideoProviderTask(task: GenerationTask) {
    return task.status === "failed" && !task.mediaStage && !task.canRecoverMedia && (task.type.startsWith("canvas_video") || task.type.startsWith("video_")) && Boolean(task.providerRequestId);
}

export async function queryFailedVideoProviderTask(id: string, options?: { signal?: AbortSignal }) {
    const result = await http.post<ProviderTaskQueryResult>(`/tasks/${encodeURIComponent(id)}/query-provider`, undefined, { signal: options?.signal, timeout: 120_000 });
    if (result.recovered) {
        observedTask(result.task);
        window.dispatchEvent(new CustomEvent("wallet:updated"));
    }
    return result;
}

export async function recoverMissingVideoResult(task: GenerationTask, signal: AbortSignal) {
    if (canQueryFailedVideoProviderTask(task) && isMissingVideoResult(task.error)) return queryFailedVideoProviderTask(task.id, { signal });
}

export function refreshGenerationTaskStatus(id: string, options?: { signal?: AbortSignal }) {
    return http.get<GenerationTask>(`/tasks/${encodeURIComponent(id)}`, { signal: options?.signal }).then(observedTask);
}

export function deleteGenerationTask(id: string) {
    const scope = getActiveUserScope();
    return http.delete<void>(`/tasks/${encodeURIComponent(id)}`).then(() => forgetCachedGenerationTask(id, scope));
}

export async function listTaskLogs(id: string) {
    const raw = await http.get<Array<{ level?: unknown; message?: unknown; payload?: unknown; createdAt?: unknown }>>(`/tasks/${encodeURIComponent(id)}/logs`);
    return raw.map((log, index) => projectBackendSafeTaskLog(id, log, index));
}

export function formatTaskLog(log: TaskLog) {
    return [`stage=${log.stage}`, ...(log.errorCode ? [`error=${log.errorCode}`] : []), `provenance=${log.provenance}`, ...(log.message ? [log.message] : []), ...(log.observedAt ? [`observedAt=${log.observedAt}`] : [])].join(" ");
}

/** 剥离 key=value 结构化字段，保留人读文本；过长截断，避免日志行被 JSON 噪声淹没。 */
function taskLogHumanMessage(raw: { message?: unknown }) {
    if (typeof raw.message !== "string") return undefined;
    const cleaned = raw.message
        .replace(/(?:^|\s)[a-zA-Z_]+=(?:\S+)/g, " ")
        .replace(/\s+/g, " ")
        .trim();
    if (!cleaned) return undefined;
    return cleaned.length > 300 ? `${cleaned.slice(0, 300)}…` : cleaned;
}

export function projectBackendSafeTaskLog(taskId: string, raw: { level?: unknown; message?: unknown; payload?: unknown; createdAt?: unknown }, index: number): TaskLog {
    const text = [raw.message, raw.payload].filter((value): value is string => typeof value === "string").join(" ");
    const stage = safeTaskLogStage(text) || "backend_event";
    const errorCode = safeTaskLogErrorCode(text);
    const message = taskLogHumanMessage(raw);
    const createdAt = typeof raw.createdAt === "string" && Number.isFinite(Date.parse(raw.createdAt)) ? raw.createdAt : "1970-01-01T00:00:00.000Z";
    return {
        id: `safe:${taskId}:${index}`,
        taskId,
        level: raw.level === "error" ? "error" : raw.level === "warn" ? "warn" : "info",
        stage,
        ...(errorCode ? { errorCode } : {}),
        ...(message ? { message } : {}),
        provenance: "backend",
        createdAt,
    };
}

function safeTaskLogStage(value: unknown) {
    if (typeof value !== "string") return undefined;
    const match = value.match(/(?:^|[^a-z0-9_])(queued|submitting|submitted|generating|submission_unknown|processing|completed|succeeded|failed|cancelled)(?:$|[^a-z0-9_])/i);
    return match?.[1]?.toLowerCase();
}

const SAFE_TASK_LOG_ERROR_CODES = new Set(["provider_query_failed", "provider_submission_unknown", "provider_reference_invalid"]);

function safeTaskLogErrorCode(value: unknown) {
    if (typeof value !== "string") return undefined;
    for (const match of value.matchAll(/(?:model|provider)_[a-z0-9_]{2,80}/gi)) {
        const errorCode = match[0].toLowerCase();
        if (SAFE_TASK_LOG_ERROR_CODES.has(errorCode)) return errorCode;
    }
    return undefined;
}

/**
 * 后端任务已进入失败/取消终态。只有这类错误代表“生成失败”；轮询连续失败、等待超时、
 * 结果读取失败都只是页面没跟上原任务，调用方应继续跟进而不是让用户重新付费生成。
 */
export class GenerationTaskTerminalError extends Error {
    readonly task: GenerationTask;

    constructor(message: string, task: GenerationTask) {
        super(message);
        this.name = "GenerationTaskTerminalError";
        this.task = task;
    }
}

export function isGenerationTaskTerminalError(error: unknown): error is GenerationTaskTerminalError {
    return error instanceof GenerationTaskTerminalError;
}

function terminalTaskError(task: GenerationTask) {
    return new GenerationTaskTerminalError(task.error ? generationErrorMessage(task.error) : `任务${task.status === "cancelled" ? "已取消" : "失败"}`, task);
}

export type WaitForGenerationTaskOptions = {
    textEventsSource?: "task" | "agent";
    signal?: AbortSignal;
    intervalMs?: number;
    timeoutMs?: number;
    initialTask?: GenerationTask;
    onTaskUpdate?: (task: GenerationTask) => void;
    onTextDelta?: (text: string) => void;
    useTextEvents?: boolean;
};

export async function waitForGenerationTask(id: string, options?: WaitForGenerationTaskOptions) {
    if (options?.onTextDelta || options?.useTextEvents) return waitForGenerationTaskTextEvents(id, options);
    const startedAt = Date.now();
    const intervalMs = options?.intervalMs || 2000;
    let lastTask = options?.initialTask;
    let mediaTask = isMediaGenerationTask(lastTask);
    let lastQueryError: unknown;
    let consecutiveFailures = 0;
    let signInPromptShown = false;
    try {
        while (((mediaTask || lastTask?.status === "reconciling") && options?.timeoutMs === undefined) || Date.now() - startedAt < (options?.timeoutMs || taskWaitTimeoutMs(lastTask))) {
            if (options?.signal?.aborted) throw new DOMException("Aborted", "AbortError");
            let task: GenerationTask;
            try {
                task = await queryGenerationTask(id, { signal: options?.signal });
                lastTask = task;
                mediaTask = isMediaGenerationTask(task);
                lastQueryError = undefined;
                consecutiveFailures = 0;
                signInPromptShown = false;
                options?.onTaskUpdate?.(task);
            } catch (error) {
                lastQueryError = error;
                consecutiveFailures += 1;
                // 图片和视频的终态只由后端任务决定。短暂断网不能把仍在上游生成、
                // 或已经生成但正在保存的任务误判为失败。
                if ((!mediaTask && consecutiveFailures >= 5) || (error instanceof ApiError && !error.retryable && error.status !== 401)) {
                    throw error instanceof Error ? error : new Error(String(error));
                }
                // 登录失效时任务仍在后台继续，页面要说明原因并在重新登录后自动接上，不能只显示“重新连接”一直转圈。
                if (mediaTask && lastTask && error instanceof ApiError && error.status === 401 && !signInPromptShown) {
                    signInPromptShown = true;
                    options?.onTaskUpdate?.({ ...lastTask, stage: mediaTaskSignInRequiredStage });
                } else if (mediaTask && consecutiveFailures === 5 && lastTask && !signInPromptShown) {
                    options?.onTaskUpdate?.({ ...lastTask, stage: "正在重新连接任务状态" });
                }
                await delay(mediaTask ? Math.min(15_000, intervalMs * Math.max(1, consecutiveFailures)) : intervalMs, options?.signal);
                continue;
            }
            if (task.status === "succeeded") {
                window.dispatchEvent(new CustomEvent("wallet:updated"));
                return task;
            }
            if (task.status === "failed" || task.status === "cancelled") {
                window.dispatchEvent(new CustomEvent("wallet:updated"));
                throw terminalTaskError(task);
            }
            await delay(intervalMs, options?.signal);
        }
    } catch (error) {
        if (options?.signal?.aborted) {
            // Abort 只停止当前页面的状态监听，不能把已发起的上游任务改成取消状态。
            throw new DOMException("Aborted", "AbortError");
        }
        throw error;
    }
    throw new Error(lastQueryError instanceof Error ? `任务状态同步失败：${lastQueryError.message}` : "任务执行超时，请稍后重试");
}

const mediaTaskSignInRequiredStage = "登录状态已失效，请重新登录；作品仍在后台生成，登录后会自动同步";

function isMediaGenerationTask(task?: GenerationTask) {
    return task?.type === "canvas_image" || task?.type === "canvas_video" || task?.type.startsWith("image_") === true || task?.type.startsWith("video_") === true;
}

async function waitForGenerationTaskTextEvents(id: string, options: WaitForGenerationTaskOptions) {
    const session = captureUserSession();
    options = { ...options, signal: options.signal ? AbortSignal.any([session.signal, options.signal]) : session.signal };
    const startedAt = Date.now();
    const intervalMs = options.intervalMs || 1000;
    let lastTask = options.initialTask;
    let lastEventId = 0;
    // Agent subscriptions replay from cursor 0; an existing draft must not be
    // prepended to the same persisted deltas when reopening a conversation.
    let fullText = options.textEventsSource === "agent" ? "" : lastTask?.textDraft || "";
    let lastStreamError: unknown;
    if (!lastTask) {
        lastTask = await queryGenerationTask(id, { signal: options.signal });
        options.onTaskUpdate?.(lastTask);
    }
    const timeoutMs = options.timeoutMs || taskWaitTimeoutMs(lastTask);
    while ((lastTask?.status === "reconciling" && options.timeoutMs === undefined) || Date.now() - startedAt < timeoutMs) {
        assertCurrentUserSession(session);
        if (options.signal?.aborted) throw new DOMException("Aborted", "AbortError");
        let terminalReceived = false;
        try {
            const base = String(apiBaseURL).replace(/\/+$/, "");
            const cursor = lastEventId > 0 ? `?after=${encodeURIComponent(String(lastEventId))}` : "";
            const path = options.textEventsSource === "agent" ? `/agent/runs/${encodeURIComponent(id)}/events` : `/tasks/${encodeURIComponent(id)}/text-events`;
            const response = await fetch(`${base}${workspaceApiPath(path)}${cursor}`, {
                headers: { Accept: "text/event-stream", "X-Canvas-Expected-User": session.userId },
                credentials: "include",
                signal: options.signal,
            });
            assertCurrentUserSession(session);
            if (!response.ok) throw new TaskTextStreamFatalError(await taskTextStreamHTTPError(response));
            if (!(response.headers.get("content-type") || "").toLowerCase().includes("text/event-stream")) {
                throw new TaskTextStreamFatalError("任务文本流接口未返回事件流，请检查后端地址和反向代理配置");
            }
            if (!response.body) throw new Error("任务文本流不可用");
            const reader = response.body.getReader();
            const decoder = new TextDecoder();
            const parser = createTaskTextStreamParser();
            const onEvent = (event: TaskTextStreamEvent) => {
                assertCurrentUserSession(session);
                const payload = asTaskTextStreamRecord(event.data);
                if (event.event === "delta") {
                    const sequence = numberValue(payload.sequence) || event.id || 0;
                    if (sequence <= lastEventId) return;
                    const content = typeof payload.content === "string" ? payload.content : "";
                    lastEventId = sequence;
                    if (!content) return;
                    fullText += content;
                    options.onTextDelta?.(fullText);
                    if (lastTask) {
                        lastTask = { ...lastTask, textDraft: fullText };
                        options.onTaskUpdate?.(lastTask);
                    }
                    return;
                }
                if (event.event === "progress") {
                    if (!lastTask) return;
                    lastTask = {
                        ...lastTask,
                        ...(isTaskStatus(payload.status) ? { status: payload.status } : {}),
                        ...(typeof payload.stage === "string" ? { stage: payload.stage } : {}),
                        ...(numberValue(payload.progress) !== undefined ? { progress: numberValue(payload.progress) } : {}),
                    };
                    options.onTaskUpdate?.(lastTask);
                    return;
                }
                if (event.event === "terminal") {
                    terminalReceived = true;
                    if (typeof payload.finalText === "string" && payload.finalText !== fullText) {
                        fullText = payload.finalText;
                        options.onTextDelta?.(fullText);
                    }
                    return;
                }
                if (event.event === "error") throw new Error(typeof payload.message === "string" ? payload.message : "任务文本流不可用");
            };
            const cancelReader = () => void reader.cancel().catch(() => undefined);
            options.signal?.addEventListener("abort", cancelReader, { once: true });
            try {
                for (;;) {
                    const { done, value } = await reader.read();
                    assertCurrentUserSession(session);
                    if (done) break;
                    consumeTaskTextStream(parser, decoder.decode(value, { stream: true }), onEvent);
                }
                consumeTaskTextStream(parser, decoder.decode(), onEvent, true);
            } finally {
                options.signal?.removeEventListener("abort", cancelReader);
                await reader.cancel().catch(() => undefined);
                reader.releaseLock();
            }
            if (terminalReceived) {
                const completed = await queryGenerationTask(id, { signal: options.signal });
                options.onTaskUpdate?.(completed);
                window.dispatchEvent(new CustomEvent("wallet:updated"));
                if (completed.status === "succeeded") return completed;
                if (completed.status === "failed" || completed.status === "cancelled") throw terminalTaskError(completed);
            }
            lastStreamError = new Error("任务文本流连接提前结束");
        } catch (error) {
            assertCurrentUserSession(session);
            if (options.signal?.aborted) throw new DOMException("Aborted", "AbortError");
            if (error instanceof TaskTextStreamFatalError || error instanceof GenerationTaskTerminalError) throw error;
            lastStreamError = error;
        }
        await delay(intervalMs, options.signal);
    }
    throw new Error(lastStreamError instanceof Error ? `任务文本流同步失败：${lastStreamError.message}` : "任务执行超时，请稍后重试");
}

function asTaskTextStreamRecord(value: unknown): Record<string, unknown> {
    return value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};
}

function numberValue(value: unknown) {
    return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

function isTaskStatus(value: unknown): value is TaskStatus {
    return value === "queued" || value === "running" || value === "reconciling" || value === "succeeded" || value === "failed" || value === "cancelled";
}

class TaskTextStreamFatalError extends Error {
    constructor(message: string) {
        super(message);
        this.name = "TaskTextStreamFatalError";
    }
}

async function taskTextStreamHTTPError(response: Response) {
    try {
        const payload = (await response.json()) as { msg?: unknown };
        if (typeof payload.msg === "string" && payload.msg.trim()) return payload.msg;
    } catch {
        // SSE 错误响应可能是空正文或网关 HTML，只返回状态码，避免泄露正文。
    }
    return `任务文本流请求失败（HTTP ${response.status}）`;
}

function taskWaitTimeoutMs(task?: GenerationTask) {
    const type = task?.type || "";
    // 等待上限必须不小于后端同类任务的执行超时（分镜 20 分钟、视频 120 分钟，见后台
    // 资源与策略），否则长任务会在前端被判超时、消息显示失败，而后端其实还在跑并最终成功。
    if (type.includes("storyboard")) return 25 * 60 * 1000;
    if (type.includes("video")) return 125 * 60 * 1000;
    if (type.includes("image")) return 10 * 60 * 1000;
    if (type.includes("text") || type.includes("audio")) return 12 * 60 * 1000;
    return 10 * 60 * 1000;
}

function delay(ms: number, signal?: AbortSignal) {
    return new Promise<void>((resolve, reject) => {
        if (signal?.aborted) {
            reject(new DOMException("Aborted", "AbortError"));
            return;
        }
        const abort = () => {
            window.clearTimeout(timer);
            reject(new DOMException("Aborted", "AbortError"));
        };
        const timer = window.setTimeout(() => {
            signal?.removeEventListener("abort", abort);
            resolve();
        }, ms);
        signal?.addEventListener("abort", abort, { once: true });
    });
}

function notifyCanvasTaskCreated(task: GenerationTask) {
    if (typeof window === "undefined" || !task.projectId) return;
    window.dispatchEvent(new CustomEvent("canvas:task-created", { detail: { task } }));
}
