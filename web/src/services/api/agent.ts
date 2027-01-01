import { hasSkillLibraryAccess } from "@/lib/skill-access";
import type { AgentCanvasPatch } from "@/lib/canvas/agent-canvas-patch";
import { http, apiBaseURL } from "@/services/api/request";
import { consumeTaskTextStream, createTaskTextStreamParser } from "@/services/api/task-text-stream";
import { assertCurrentUserSession, captureUserSession, isUserSessionInvalidated } from "@/lib/user-scope";

const AGENT_REQUEST_TIMEOUT_MS = 15_000;
const AGENT_LONG_REQUEST_TIMEOUT_MS = 20_000;
const AGENT_STREAM_WATCHDOG_DEFAULT_MS = 45_000;
const AGENT_RETRY_BASE_DELAY_MS = 500;
const AGENT_RETRY_MAX_DELAY_MS = 10_000;
const AGENT_RECONNECT_MAX_DELAY_MS = 15_000;
const AGENT_RETRY_AFTER_MAX_MS = 300_000;
const AGENT_HEALTHY_CONNECTION_MS = 30_000;
const AGENT_MAX_STREAM_FAILURES = 5;

export type AgentPermissionMode = "read_only" | "auto" | "request_approval";
export type AgentReasoningMode = import("@/lib/text-thinking").ThinkingRequest;
export type AgentMediaSettings = {
    logicalModelId?: string;
    channelId?: string;
    channelModelKey?: string;
    size: string;
    imageResolution?: string;
    imageParameters?: string;
    quality: string;
    durationSeconds?: number;
    videoGenerateAudio?: boolean;
    videoWatermark?: boolean;
    videoArkPrivateAssetUpload?: boolean;
};
export type AgentProfileScope = "user" | "project" | "canvas";

export type AgentProfileLayer = {
    scope: AgentProfileScope;
    projectId?: string;
    canvasId?: string;
    content: string;
    revision: number;
    hash: string;
};

export type AgentProfileView = {
    revision: string;
    hash: string;
    layers: AgentProfileLayer[];
};

export type AgentApprovalPreviewOperation =
    | "add_node"
    | "update_node"
    | "connect_nodes"
    | "arrange_nodes"
    | "generate_media"
    | "generate_media_item"
    | "build_board"
    | "create_storyboard"
    | "edit_storyboard"
    | "create_character"
    | "plan_step"
    | "adopt_drama_media"
    | "update_drama_shot"
    | "update_drama_settings"
    | "create_drama_episode"
    | "update_drama_chapter"
    | "update_channel"
    | "page_control"
    | "create_canvas"
    | "previs_scene_create"
    | "previs_apply_patch";

export type AgentApprovalPreviewItem = {
    operation: AgentApprovalPreviewOperation;
    nodeId?: string;
    nodeTitle?: string;
    resultTitle?: string;
    nodeType?: string;
    nodeTypeLabel?: string;
    targetNodeId?: string;
    targetNodeTitle?: string;
    targetNodeType?: string;
    fields?: string[];
    details?: string[];
    summary: string;
};

export type AgentApprovalPreview = {
    kind: string;
    title: string;
    description: string;
    items: AgentApprovalPreviewItem[];
};

export type AgentApproval = {
    modelName?: string;
    approvalId: string;
    call: { id: string; function: { name: string; arguments: string } };
    callHash?: string;
    preview?: AgentApprovalPreview;
    decision?: "approve" | "reject";
    reason?: string;
};

export type AgentRun = {
    pageContext?: import("@/lib/agent-page-context").AgentPageContext;
    pendingPageObservation?: {
        callId: string;
        tool: string;
        action: string;
        arguments?: string;
        result?: Record<string, unknown>;
    };
    id: string;
    conversationId?: string;
    parentId?: string;
    userPrompt?: string;
    idempotencyKey?: string;
    canvasId: string;
    status: "queued" | "running" | "waiting_approval" | "waiting_user" | "completed" | "failed" | "cancelled" | "rejected";
    permissionMode: AgentPermissionMode;
    revision?: number;
    cleanupPending?: boolean;
    failureMessage?: string;
    model?: string;
    createdAt: string;
    updatedAt: string;
    skills?: Array<{ id: string; name: string; version: string; hash: string }>;
    readableSkillCount?: number;
    events?: AgentEvent[];
    eventCount?: number;
    latestSeq?: number;
    eventsTruncated?: boolean;
    spentCredits?: number;
    step?: number;
    activeMessage?: { messageId: string; text: string };
    approval?: AgentApproval;
};

export type AgentConversationSummary = {
    id: string;
    canvasId: string;
    title: string;
    latestRunId: string;
    status: AgentRun["status"];
    revision: number;
    cleanupPending?: boolean;
    createdAt: string;
    updatedAt: string;
};

export type AgentEventBase = {
    eventId: string;
    runId: string;
    seq: number;
    createdAt: string;
    /** Local delivery order for synthetic snapshot events; never used as a resume cursor. */
    localSeq?: number;
};

type AgentRecordPayload = Record<string, unknown>;

export type AgentTextEventPayload = AgentRecordPayload & {
    text?: string;
    summary?: string;
    message?: string;
};

export type AgentMessageEventPayload = AgentTextEventPayload & {
    messageId?: string;
};

export type AgentToolEventPayload = AgentTextEventPayload & {
    toolName?: string;
    callId?: string;
    title?: string;
    result?: unknown;
    arguments?: unknown;
};

export type AgentRunStatusEventPayload = AgentRecordPayload & {
    status?: AgentRun["status"];
    revision?: number;
    cleanupPending?: boolean;
    failureMessage?: string;
    skills?: AgentRun["skills"];
    spentCredits?: number;
    step?: number;
    approval?: AgentApproval;
    pendingPageObservation?: AgentRun["pendingPageObservation"];
    text?: string;
    summary?: string;
    message?: string;
};

export type AgentApprovalDecidedEventPayload = AgentRecordPayload & {
    approvalId?: string;
    decision?: string;
    preview?: { kind?: unknown; title?: unknown };
    arguments?: unknown;
    toolName?: string;
    callId?: string;
    text?: string;
    summary?: string;
    message?: string;
};

export type AgentCompactionEventPayload = AgentRecordPayload & {
    compactionId?: string;
    reason?: string;
    tokensBefore?: number;
    estimatedTokensAfter?: number;
    cancelled?: boolean;
    aborted?: boolean;
    errorMessage?: string;
    text?: string;
};

export type AgentUserQuestionEventPayload = AgentRecordPayload & {
    question?: string;
    kind?: string;
    questionId?: unknown;
    allowFreeform?: boolean;
    round?: unknown;
    maxRounds?: unknown;
    recordDecision?: boolean;
    options?: unknown;
    fields?: unknown;
};

export type AgentMemoryUpdatedEventPayload = AgentTextEventPayload & {
    revisionId?: string;
    status?: string;
    changes?: unknown;
};

export type AgentSkillSuggestionEventPayload = AgentTextEventPayload & {
    skills?: unknown;
    reason?: string;
};

export type AgentCanvasUpdatedEventPayload = AgentRecordPayload & {
    actions?: unknown;
    undo?: unknown;
    operation?: string;
    callId?: string;
    text?: string;
    canvasPatch?: unknown;
};

export type AgentContextPressureEventPayload = AgentRecordPayload & {
    tokenSource?: string;
};

export type AgentEventPayloadMap = {
    run_status: AgentRunStatusEventPayload;
    approval_decided: AgentApprovalDecidedEventPayload;
    approval_requested: AgentToolEventPayload & { approvalId?: string };
    progress_summary: AgentTextEventPayload;
    assistant_delta: AgentMessageEventPayload;
    assistant_message: AgentMessageEventPayload;
    assistant_snapshot: AgentMessageEventPayload;
    reasoning_delta: AgentMessageEventPayload;
    reasoning_message: AgentMessageEventPayload;
    media_batch_progress: AgentRecordPayload;
    plan_updated: AgentRecordPayload & { items?: unknown };
    page_observation_requested: AgentTextEventPayload;
    page_observation: AgentToolEventPayload;
    page_observation_timeout: AgentTextEventPayload;
    page_observation_retry: AgentToolEventPayload;
    user_interjection: AgentMessageEventPayload;
    user_interjection_dropped: AgentMessageEventPayload & { reason?: string };
    user_interjection_delivered: AgentMessageEventPayload;
    user_interjection_withdrawn: AgentMessageEventPayload;
    run_cancelled: AgentTextEventPayload;
    run_failed: AgentTextEventPayload;
    error: AgentTextEventPayload;
    context_compaction_requested: AgentCompactionEventPayload;
    context_compacted: AgentCompactionEventPayload;
    context_compaction_failed: AgentCompactionEventPayload;
    context_pressure: AgentContextPressureEventPayload;
    user_question: AgentUserQuestionEventPayload;
    memory_updated: AgentMemoryUpdatedEventPayload;
    skill_install_suggested: AgentSkillSuggestionEventPayload;
    tool_completed: AgentToolEventPayload;
    tool_failed: AgentToolEventPayload;
    canvas_undone: AgentRecordPayload & { stepId?: string; text?: string };
    canvas_updated: AgentCanvasUpdatedEventPayload;
    generation_task_created: AgentToolEventPayload;
};

export type AgentKnownEventType = keyof AgentEventPayloadMap;

export type AgentKnownEvent = {
    [K in AgentKnownEventType]: AgentEventBase & { type: K; payload: AgentEventPayloadMap[K] };
}[AgentKnownEventType];

export type AgentUnknownEvent = AgentEventBase & { type: string; payload: unknown };

export type AgentEvent = AgentKnownEvent | AgentUnknownEvent;

export function isAgentEvent<T extends AgentKnownEventType>(event: AgentEvent, type: T): event is Extract<AgentKnownEvent, { type: T }> {
    return event.type === type;
}

function isRecord(value: unknown): value is Record<string, unknown> {
    return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isAgentCanvasPatch(value: unknown): value is AgentCanvasPatch {
    return isRecord(value) && typeof value.canvasId === "string" && Array.isArray(value.nodes) && Array.isArray(value.connections);
}

function isAgentEventBase(value: Record<string, unknown>): value is AgentEventBase & { type: string; payload: unknown } {
    return typeof value.eventId === "string" && typeof value.runId === "string" && typeof value.seq === "number" && typeof value.type === "string";
}

export function parseAgentEvent(value: unknown): AgentEvent | undefined {
    if (!isRecord(value) || !isAgentEventBase(value)) return undefined;
    return {
        eventId: value.eventId,
        runId: value.runId,
        seq: value.seq,
        type: value.type,
        payload: value.payload,
        createdAt: typeof value.createdAt === "string" ? value.createdAt : "",
        ...(typeof value.localSeq === "number" ? { localSeq: value.localSeq } : {}),
    };
}

function agentRunFromUnknown(value: unknown): AgentRun | undefined {
    if (!isAgentRun(value)) return undefined;
    return value;
}

function isAgentRun(value: unknown): value is AgentRun {
    return isRecord(value) && typeof value.id === "string" && typeof value.status === "string";
}

function agentEventPayloadRecord(event: AgentEvent): Record<string, unknown> {
    return isRecord(event.payload) ? event.payload : {};
}

export function agentEventPayload(event: AgentEvent): Record<string, unknown> {
    return agentEventPayloadRecord(event);
}

export function agentEventCanvasId(event: AgentEvent): string | undefined {
    const canvasId = agentEventPayloadRecord(event).canvasId;
    return typeof canvasId === "string" ? canvasId : undefined;
}

export function agentEventCanvasPatch(event: AgentEvent): AgentCanvasPatch | undefined {
    const patch = agentEventPayloadRecord(event).canvasPatch;
    return isAgentCanvasPatch(patch) ? patch : undefined;
}

export function agentEventToolName(event: AgentEvent): string {
    const toolName = agentEventPayloadRecord(event).toolName;
    return typeof toolName === "string" ? toolName : "";
}

export function agentEventCallId(event: AgentEvent): string | undefined {
    const callId = agentEventPayloadRecord(event).callId;
    return typeof callId === "string" && callId ? callId : undefined;
}

export function agentEventResult(event: AgentEvent): Record<string, unknown> {
    const result = agentEventPayloadRecord(event).result;
    return isRecord(result) ? result : {};
}

/** 事件流本身不是 http 封装请求，单独保留状态码供 UI 区分旧后端/失效轮次。 */
export class AgentStreamError extends Error {
    readonly status: number;

    constructor(status: number) {
        super(`Agent 事件流不可用 (${status})`);
        this.name = "AgentStreamError";
        this.status = status;
    }
}

export type CreateAgentRunInput = {
    pageContext?: import("@/lib/agent-page-context").AgentPageContext;
    reasoningMode?: AgentReasoningMode;
    profileRevision?: string;
    /** 空字符串 = 平台级对话（未进入画布），后端不开放画布工具。 */
    canvasId: string;
    prompt: string;
    model?: string;
    logicalModelId?: string;
    channelId?: string;
    channelModelKey?: string;
    /** 对话固定或本条消息点名的技能；其余已安装技能由 Agent 按目录自动发现。 */
    pinnedSkillIds?: string[];
    focusNodeIds?: string[];
    focusNodeOmittedCount?: number;
    permissionMode?: AgentPermissionMode;
    contextScope?: string[];
    budget?: { maxCredits?: number; maxGenerationTasks?: number; maxVideoSeconds?: number; maxSteps?: number };
    idempotencyKey: string;
};

// Only Agent admission endpoints have server-side fingerprint/idempotency protection.
// Never apply this policy to arbitrary provider generation POSTs.
function sanitizeAgentRequest(input: CreateAgentRunInput): CreateAgentRunInput {
    const body = structuredClone(input);
    if (!hasSkillLibraryAccess()) {
        body.pinnedSkillIds = [];
        body.contextScope = body.contextScope?.filter((scope) => scope !== "skills");
    }
    return body;
}

function retryableAgentFailure(cause: unknown): { retryAfterMs?: number } | undefined {
    if (!isRecord(cause) || cause.retryable !== true) return undefined;
    return { retryAfterMs: typeof cause.retryAfterMs === "number" ? cause.retryAfterMs : undefined };
}

async function submitAgentRequest(path: string, input: CreateAgentRunInput) {
    const body = sanitizeAgentRequest(input);
    const session = captureUserSession();
    for (let attempt = 0; ; attempt++) {
        assertCurrentUserSession(session);
        try {
            const result = await http.post<{ run: AgentRun }>(path, body, { timeout: AGENT_REQUEST_TIMEOUT_MS });
            assertCurrentUserSession(session);
            return result;
        } catch (cause) {
            const retryable = retryableAgentFailure(cause);
            if (!retryable || attempt >= 2) throw cause;
            const delay = Math.max(AGENT_RETRY_BASE_DELAY_MS * 2 ** attempt * (0.75 + Math.random() * 0.5), retryable.retryAfterMs || 0);
            // Long rate-limit waits return control to the user with the original
            // pending request intact instead of keeping the composer hung.
            if (delay > AGENT_RETRY_MAX_DELAY_MS) throw cause;
            await new Promise((resolve) => setTimeout(resolve, delay));
        }
    }
}

export async function createAgentRun(input: CreateAgentRunInput) {
    return submitAgentRequest("/agent/runs", input);
}

export async function sendAgentMessage(runId: string, input: CreateAgentRunInput) {
    return submitAgentRequest(`/agent/runs/${encodeURIComponent(runId)}/messages`, input);
}

export function sendAgentInterjection(runId: string, input: { text: string; messageId: string }) {
    return http.post<{ accepted: boolean; pending: number }>(`/agent/runs/${encodeURIComponent(runId)}/interjections`, input, { timeout: AGENT_LONG_REQUEST_TIMEOUT_MS });
}

export type AgentPageControlObservation = {
    callId: string;
    action: "inspect" | "locate" | "search" | "invoke" | "form" | "navigate";
    message: string;
    controls?: Array<{ label: string; type: string; executable: boolean }>;
};

export function sendAgentPageObservation(runId: string, input: AgentPageControlObservation) {
    return http.post<{ accepted: boolean }>(`/agent/runs/${encodeURIComponent(runId)}/page-observations`, input, { timeout: AGENT_REQUEST_TIMEOUT_MS });
}

/** 撤回尚未送达模型的插话；不会停止本轮，也不会取消已提交的生成任务。 */
export function withdrawAgentInterjection(runId: string, messageId: string) {
    return http.delete<{ withdrawn: boolean }>(`/agent/runs/${encodeURIComponent(runId)}/interjections/${encodeURIComponent(messageId)}`, { timeout: AGENT_REQUEST_TIMEOUT_MS });
}

export function getAgentCapabilities() {
    return http.get<{ version: number; permissionModes: AgentPermissionMode[]; contextScopes: string[]; skills: boolean; writeTools: boolean; capabilitySetVersion?: string; capabilitySetHash?: string; nodeTypes?: string[] }>("/agent/capabilities", {
        timeout: AGENT_REQUEST_TIMEOUT_MS,
    });
}

export function getAgentProfile(options: { projectId?: string; canvasId?: string; scope?: AgentProfileScope } = {}) {
    const params = new URLSearchParams();
    if (options.projectId) params.set("projectId", options.projectId);
    if (options.canvasId) params.set("canvasId", options.canvasId);
    if (options.scope) params.set("scope", options.scope);
    const query = params.toString();
    return http.get<AgentProfileView>(`/agent/profile${query ? `?${query}` : ""}`, { timeout: AGENT_REQUEST_TIMEOUT_MS });
}

export function updateAgentProfile(input: { scope: AgentProfileScope; projectId?: string; canvasId?: string; content: string; revision: number }) {
    return http.patch<AgentProfileView>("/agent/profile", input, { timeout: AGENT_REQUEST_TIMEOUT_MS });
}

export function getAgentRun(runId: string, signal?: AbortSignal, options: { sinceSeq?: number; eventLimit?: number; fromStart?: boolean } = {}) {
    return http.get<{ run: AgentRun }>(`/agent/runs/${encodeURIComponent(runId)}`, { signal, params: options });
}

export function listAgentConversations(options: { canvasId?: string; before?: string; limit?: number; signal?: AbortSignal } = {}) {
    const { signal, canvasId, ...rest } = options;
    const params = canvasId ? { canvasId, ...rest } : rest;
    return http.get<{ items: AgentConversationSummary[]; nextCursor?: string }>("/agent/conversations", { signal, params });
}

/** 单个对话的最新轮次摘要，只含控制列；用于判断目录之外的已选对话是否变化。 */
export function getAgentConversation(conversationId: string, signal?: AbortSignal) {
    return http.get<AgentConversationSummary>(`/agent/conversations/${encodeURIComponent(conversationId)}`, { signal });
}

export function listAgentConversationRuns(conversationId: string, options: { after?: string; limit?: number; signal?: AbortSignal } = {}) {
    const { signal, ...params } = options;
    return http.get<{ items: AgentRun[]; nextCursor?: string }>(`/agent/conversations/${encodeURIComponent(conversationId)}/runs`, { signal, params });
}

export function deleteAgentConversation(conversationId: string) {
    return http.delete<{ deleted: boolean }>(`/agent/conversations/${encodeURIComponent(conversationId)}`, { timeout: AGENT_LONG_REQUEST_TIMEOUT_MS });
}

export function cancelAgentRun(runId: string) {
    return http.post<{ accepted: boolean }>(`/agent/runs/${encodeURIComponent(runId)}/cancel`, undefined, { timeout: AGENT_REQUEST_TIMEOUT_MS });
}

export function undoAgentCanvasRun(runId: string, input: { stepId?: string; expectedSnapshotHash: string; reason?: string }, signal?: AbortSignal) {
    return http.post<{ accepted: boolean; snapshotHash: string }>(`/agent/runs/${encodeURIComponent(runId)}/undo`, input, { signal });
}

export async function decideAgentApproval(runId: string, approvalId: string, decision: "approve" | "reject", reason?: string, signal?: AbortSignal, mediaSettings?: AgentMediaSettings) {
    return http.post<{ accepted: boolean }>(`/agent/runs/${encodeURIComponent(runId)}/approvals/${encodeURIComponent(approvalId)}/decision`, { decision, reason: reason?.trim() || undefined, ...(mediaSettings ? { mediaSettings } : {}) }, { signal });
}

export function subscribeAgentEvents(
    runId: string,
    onEvent: (event: AgentEvent) => void,
    options: { after?: number; onError?: (error: unknown) => void; onConnectionChange?: (status: "connecting" | "connected" | "reconnecting" | "disconnected") => void; timeoutMs?: number } = {},
) {
    const controller = new AbortController();
    const session = captureUserSession(true);
    const abortSession = () => controller.abort();
    session.signal.addEventListener("abort", abortSession, { once: true });
    let localSeq = 0;
    let cursor = typeof options.after === "number" && Number.isSafeInteger(options.after) && options.after > 0 ? options.after : 0;
    let lastActiveMessageKey = "";
    let lastStatusKey = "";
    let lastPendingPageObservationKey = "";
    const emit = (type: string, payload: Record<string, unknown>) => {
        if (controller.signal.aborted) return;
        onEvent({ eventId: `${runId}:snapshot:${++localSeq}`, runId, seq: 0, type, payload, localSeq, createdAt: new Date().toISOString() });
    };
    void (async () => {
        let failures = 0;
        while (!controller.signal.aborted) {
            let terminal = false;
            let retryAfterMs = 0;
            const attempt = new AbortController();
            const abortAttempt = () => attempt.abort();
            controller.signal.addEventListener("abort", abortAttempt, { once: true });
            let watchdog: ReturnType<typeof setTimeout>;
            const touch = () => {
                clearTimeout(watchdog);
                watchdog = setTimeout(abortAttempt, options.timeoutMs ?? AGENT_STREAM_WATCHDOG_DEFAULT_MS);
            };
            touch();
            options.onConnectionChange?.(failures ? "reconnecting" : "connecting");
            try {
                assertCurrentUserSession(session);
                const response = await fetch(`${String(apiBaseURL).replace(/\/+$/, "")}/agent/runs/${encodeURIComponent(runId)}/events?after=${cursor}`, {
                    credentials: "include",
                    signal: attempt.signal,
                    headers: { Accept: "text/event-stream", ...(cursor || failures ? { "Last-Event-ID": String(cursor) } : {}), "X-Canvas-Expected-User": session.scope },
                });
                assertCurrentUserSession(session);
                if (!response.ok) {
                    const error = new AgentStreamError(response.status);
                    const header = response.headers.get("retry-after");
                    if (header) retryAfterMs = Math.max(0, /^\d+(\.\d+)?$/.test(header) ? Number(header) * 1000 : Date.parse(header) - Date.now()) || 0;
                    if (retryAfterMs > AGENT_RETRY_AFTER_MAX_MS) {
                        await response.body?.cancel();
                        options.onConnectionChange?.("disconnected");
                        options.onError?.(error);
                        return;
                    }
                    await response.body?.cancel();
                    if (response.status >= 400 && response.status < 500 && ![408, 429].includes(response.status)) {
                        options.onConnectionChange?.("disconnected");
                        options.onError?.(error);
                        return;
                    }
                    throw error;
                }
                if (!response.body || !response.headers.get("content-type")?.includes("text/event-stream")) throw new AgentStreamError(response.status);
                const reader = response.body.getReader();
                const decoder = new TextDecoder();
                const parser = createTaskTextStreamParser();
                const connectedAt = Date.now();
                touch();
                const cancelReader = () => {
                    void reader.cancel().catch(() => undefined);
                };
                attempt.signal.addEventListener("abort", cancelReader, { once: true });
                try {
                    while (!controller.signal.aborted && !attempt.signal.aborted) {
                        const { value, done } = await reader.read();
                        if (value?.length) touch();
                        consumeTaskTextStream(
                            parser,
                            decoder.decode(value, { stream: !done }),
                            (item) => {
                                assertCurrentUserSession(session);
                                if (controller.signal.aborted) return;
                                if (item.event === "agent_event") {
                                    const event = parseAgentEvent(item.data);
                                    if (!event || event.runId !== runId || !Number.isSafeInteger(event.seq) || event.seq <= cursor) return;
                                    cursor = event.seq;
                                    failures = 0;
                                    options.onConnectionChange?.("connected");
                                    onEvent({ ...event, localSeq: ++localSeq });
                                } else if (item.event === "run_snapshot") {
                                    const run = agentRunFromUnknown(item.data);
                                    if (!run || run.id !== runId) return;
                                    options.onConnectionChange?.("connected");
                                    if (run.activeMessage) {
                                        const messageKey = `${run.activeMessage.messageId}\u0000${run.activeMessage.text}`;
                                        if (messageKey !== lastActiveMessageKey) {
                                            lastActiveMessageKey = messageKey;
                                            emit("assistant_message", run.activeMessage);
                                        }
                                    }
                                    const statusPayload = {
                                        status: run.status,
                                        revision: run.revision,
                                        cleanupPending: run.cleanupPending,
                                        failureMessage: run.failureMessage,
                                        skills: run.skills,
                                        spentCredits: run.spentCredits,
                                        step: run.step,
                                        approval: run.approval,
                                        pendingPageObservation: run.pendingPageObservation,
                                    };
                                    const statusKey = JSON.stringify(statusPayload);
                                    if (statusKey !== lastStatusKey) {
                                        lastStatusKey = statusKey;
                                        emit("run_status", statusPayload);
                                    }
                                    const pending = run.pendingPageObservation;
                                    const pendingKey = pending ? `${pending.callId}:${run.revision}` : "";
                                    if (pending && pendingKey !== lastPendingPageObservationKey) {
                                        lastPendingPageObservationKey = pendingKey;
                                        emit("page_observation_retry", {
                                            toolName: pending.tool,
                                            callId: pending.callId,
                                            action: pending.action,
                                            arguments: pending.arguments,
                                            result: pending.result,
                                            text: "正在恢复页面操作",
                                        });
                                    } else if (!pending) {
                                        lastPendingPageObservationKey = "";
                                    }
                                    terminal = !run.cleanupPending && ["completed", "failed", "cancelled", "rejected"].includes(run.status);
                                } else if (item.event === "error") throw new Error("Agent 状态读取失败");
                            },
                            done,
                        );
                        // A repeated initial snapshot is not a healthy connection.
                        // Sustained heartbeat traffic or advancing events reset the budget.
                        if (Date.now() - connectedAt >= AGENT_HEALTHY_CONNECTION_MS && value?.length) failures = 0;
                        if (done || terminal) break;
                    }
                } finally {
                    attempt.signal.removeEventListener("abort", cancelReader);
                    await reader.cancel().catch(() => undefined);
                    reader.releaseLock();
                }
                if (terminal) return;
                throw new Error("Agent 连接已中断，运行仍保留，可重新连接");
            } catch (error) {
                // 看门狗只取消当前连接；账号失效或主动退订才终止整个订阅。
                if (isUserSessionInvalidated() || controller.signal.aborted || session.signal.aborted) return;
                if (++failures >= AGENT_MAX_STREAM_FAILURES) {
                    options.onConnectionChange?.("disconnected");
                    options.onError?.(error);
                    return;
                }
            } finally {
                clearTimeout(watchdog!);
                controller.signal.removeEventListener("abort", abortAttempt);
                attempt.abort();
            }
            options.onConnectionChange?.("reconnecting");
            await new Promise<void>((resolve) => {
                const finish = () => {
                    clearTimeout(timer);
                    controller.signal.removeEventListener("abort", finish);
                    resolve();
                };
                const backoff = Math.min(1000 * 2 ** failures, AGENT_RECONNECT_MAX_DELAY_MS) * (0.75 + Math.random() * 0.5);
                const timer = setTimeout(finish, Math.max(backoff, Math.min(retryAfterMs, AGENT_RETRY_AFTER_MAX_MS)));
                controller.signal.addEventListener("abort", finish, { once: true });
                if (controller.signal.aborted) finish();
            });
        }
    })().finally(() => session.signal.removeEventListener("abort", abortSession));
    return () => controller.abort();
}
