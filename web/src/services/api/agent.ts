import { hasSkillLibraryAccess } from "@/lib/skill-access";
import { http, apiBaseURL } from "@/services/api/request";
import { consumeTaskTextStream, createTaskTextStreamParser } from "@/services/api/task-text-stream";
import { assertCurrentUserSession, captureUserSession, isUserSessionInvalidated } from "@/lib/user-scope";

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

export type AgentEvent = {
    eventId: string;
    runId: string;
    seq: number;
    type: string;
    payload: Record<string, unknown>;
    createdAt: string;
    /** Local delivery order for synthetic snapshot events; never used as a resume cursor. */
    localSeq?: number;
};

/** 事件流本身不是 http 封装请求，单独保留状态码供 UI 区分旧后端/失效轮次。 */
export class AgentStreamError extends Error {
    readonly status: number;

    constructor(status: number) {
        super(`Agent 事件流不可用 (${status})`);
        this.name = "AgentStreamError";
        this.status = status;
    }
}

/**
 * 任务级 run 配置覆盖，对应后端 `CloudAgentRunConfig`。
 * 四个字段全部可选；缺省 = 后端默认链路（不选时走默认）。
 */
export type AgentRunConfig = {
    runtime?: string;
    agent?: string;
    model?: string;
    workspace?: string;
    /** 团队模式的成员清单；缺省 = 不发该键（后端走单会话链路）。 */
    team?: AgentTeamMember[];
};

/**
 * 团队角色闭集（与后端一致）：manager 派发任务、worker 执行任务、peer 与其它成员平级。
 * 角色语义由后端裁决——前端只提供选择面，不自己定义一套角色。
 */
export type AgentTeamRole = "manager" | "worker" | "peer";

/** 团队成员（对应后端 `CloudAgentTeamMember`）：id / role / adapter / model / workspace。 */
export type AgentTeamMember = {
    id: string;
    role: AgentTeamRole;
    adapter: string;
    model: string;
    workspace?: string;
};

const AGENT_RUN_CONFIG_KEYS = ["runtime", "agent", "model", "workspace"] as const;

/**
 * 任务级「执行 Agent」选择——产品面上只有一个概念（REQ-08：指定执行它的 Agent）。
 * 选项来源只有一处：管理台清单（`GET /api/admin/agent-runtimes`，见
 * `lib/agent-runtime.ts` 的 `agentRuntimeRunConfig`）。前端不再自带一份执行 Agent
 * 白名单：那正是「选了等于没选」的标签来源。
 *
 * runtime / adapter 的解析是后端内部细节，不暴露给用户（D-16：共用同一份配置形状）。
 */

/**
 * 把面板的选择态收敛成请求里的 `runConfig`。
 *
 * 「自动」态（全未选，或只有空白）返回 `undefined`：调用方据此整字段不发，
 * 而不是发一个全空对象——缺省必须与「从未传过」一致。
 * 未选的字段不写 `undefined` / `null` / 空串，只写用户真正选中的键。
 */
export function buildAgentRunConfig(selection?: AgentRunConfig | null): AgentRunConfig | undefined {
    if (!selection) return undefined;
    const runConfig: AgentRunConfig = {};
    for (const key of AGENT_RUN_CONFIG_KEYS) {
        const value = typeof selection[key] === "string" ? selection[key].trim() : "";
        if (value) runConfig[key] = value;
    }
    const team = buildAgentTeam(selection.team);
    if (team) runConfig.team = team;
    return Object.keys(runConfig).length > 0 ? runConfig : undefined;
}

/**
 * 团队成员清单逐字段映射成后端形状（id / role / adapter / model / workspace）。
 *
 * 空清单返回 undefined：调用方据此整字段不发——缺省必须与「从未传过」一致。
 * 成员条目不完整（缺 id / role / adapter / model）时原样发出，由后端给出可读拒绝理由，
 * 前端不静默丢成员：悄悄少一个成员比报错更难排查。
 */
export function buildAgentTeam(team?: AgentTeamMember[] | null): AgentTeamMember[] | undefined {
    if (!team?.length) return undefined;
    const members: AgentTeamMember[] = team.map((member) => {
        const workspace = typeof member.workspace === "string" ? member.workspace.trim() : "";
        return {
            id: typeof member.id === "string" ? member.id.trim() : "",
            role: (typeof member.role === "string" ? member.role.trim() : "") as AgentTeamRole,
            adapter: typeof member.adapter === "string" ? member.adapter.trim() : "",
            model: typeof member.model === "string" ? member.model.trim() : "",
            ...(workspace ? { workspace } : {}),
        };
    });
    return members.length > 0 ? members : undefined;
}

/**
 * 条件展开 `runConfig`：自动态返回空对象，请求体里因此**不存在** `runConfig` 键，
 * 既有请求体逐字节不变。选中态只带选中的键。
 */
export function agentRunConfigFields(selection?: AgentRunConfig | null): { runConfig?: AgentRunConfig } {
    const runConfig = buildAgentRunConfig(selection);
    return runConfig ? { runConfig } : {};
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
    /** 任务级 runtime / agent / model 覆盖；不选时整字段不发，后端走默认链路。 */
    runConfig?: AgentRunConfig;
    idempotencyKey: string;
};

// Only Agent admission endpoints have server-side fingerprint/idempotency protection.
// Never apply this policy to arbitrary provider generation POSTs.
async function submitAgentRequest(path: string, input: CreateAgentRunInput) {
    const body = JSON.parse(JSON.stringify(input)) as CreateAgentRunInput;
    const session = captureUserSession();
    for (let attempt = 0; ; attempt++) {
        assertCurrentUserSession(session);
        try {
            const result = await http.post<{ run: AgentRun }>(path, body, { timeout: 15_000 });
            assertCurrentUserSession(session);
            return result;
        } catch (cause) {
            const error = cause as { retryable?: boolean; retryAfterMs?: number };
            if (!error.retryable || attempt >= 2) throw cause;
            const delay = Math.max(500 * 2 ** attempt * (0.75 + Math.random() * 0.5), error.retryAfterMs || 0);
            // Long rate-limit waits return control to the user with the original
            // pending request intact instead of keeping the composer hung.
            if (delay > 10_000) throw cause;
            await new Promise((resolve) => setTimeout(resolve, delay));
        }
    }
}

/** 团队成员在画布上的可见状态（来自父 run 的团队事件）。 */
export type AgentTeamMemberView = {
    id: string;
    role: string;
    adapter?: string;
    model?: string;
    workspace?: string;
    /** 成员当前状态：idle（待命）/ running（执行中）/ completed（已完成）/ failed（失败）。 */
    status: string;
    taskId?: string;
    runId?: string;
    failureMessage?: string;
    /** 该成员经 mailbox 收到的协作消息数。 */
    messages: number;
};

/** 团队任务板上的一条任务。 */
export type AgentTeamBoardTask = {
    taskId: string;
    title?: string;
    status: string;
    from?: string;
    assignee?: string;
    result?: string;
    error?: string;
};

/** 团队协作的运行事实：成员、角色、状态与任务板。 */
export type AgentTeamState = {
    started: boolean;
    members: AgentTeamMemberView[];
    board: AgentTeamBoardTask[];
    completed: boolean;
    converged: boolean;
};

export const EMPTY_AGENT_TEAM_STATE: AgentTeamState = { started: false, members: [], board: [], completed: false, converged: false };

function teamPayloadText(payload: Record<string, unknown>, key: string): string {
    const value = payload[key];
    return typeof value === "string" ? value : "";
}

function teamPayloadRecords(value: unknown): Record<string, unknown>[] {
    if (!Array.isArray(value)) return [];
    return value.filter((item): item is Record<string, unknown> => Boolean(item) && typeof item === "object");
}

/** 按成员 ID 更新（成员不在列表里就补进去：事件到达顺序不保证）。 */
function updateTeamMember(members: AgentTeamMemberView[], id: string, patch: Partial<AgentTeamMemberView>): AgentTeamMemberView[] {
    if (!id) return members;
    const index = members.findIndex((member) => member.id === id);
    if (index < 0) {
        return [...members, { id, role: patch.role ?? "", status: patch.status ?? "idle", messages: 0, ...patch }];
    }
    const next = [...members];
    next[index] = { ...next[index], ...patch };
    return next;
}

/**
 * 把一条团队事件折进团队状态。
 *
 * 团队事件是编排事实（成员、角色、任务板），与对话消息是两种语义：这里单独消费，
 * 不混进既有的对话消息流。
 */
export function applyAgentTeamEvent(state: AgentTeamState, event: { type: string; payload?: Record<string, unknown> }): AgentTeamState {
    const payload = event.payload ?? {};
    switch (event.type) {
        case "team_started": {
            const members = teamPayloadRecords(payload.members)
                .map((item) => ({
                    id: teamPayloadText(item, "id"),
                    role: teamPayloadText(item, "role"),
                    adapter: teamPayloadText(item, "adapter") || undefined,
                    model: teamPayloadText(item, "model") || undefined,
                    workspace: teamPayloadText(item, "workspace") || undefined,
                    status: "idle",
                    messages: 0,
                }))
                .filter((member) => member.id);
            return { ...state, started: true, members: state.members.length ? state.members : members };
        }
        case "team_member_started":
            return {
                ...state,
                started: true,
                members: updateTeamMember(state.members, teamPayloadText(payload, "memberId"), {
                    status: "running",
                    role: teamPayloadText(payload, "role") || undefined,
                    taskId: teamPayloadText(payload, "taskId") || undefined,
                    runId: teamPayloadText(payload, "runId") || undefined,
                }),
            };
        case "team_member_finished":
            return {
                ...state,
                members: updateTeamMember(state.members, teamPayloadText(payload, "memberId"), {
                    status: teamPayloadText(payload, "status") || "idle",
                    failureMessage: teamPayloadText(payload, "failureMessage") || undefined,
                }),
            };
        case "team_message": {
            const id = teamPayloadText(payload, "memberId");
            return { ...state, members: state.members.map((member) => (member.id === id ? { ...member, messages: member.messages + 1 } : member)) };
        }
        case "team_completed": {
            const board = teamPayloadRecords(payload.board)
                .map((item) => ({
                    taskId: teamPayloadText(item, "taskId"),
                    title: teamPayloadText(item, "title") || undefined,
                    status: teamPayloadText(item, "status"),
                    from: teamPayloadText(item, "from") || undefined,
                    assignee: teamPayloadText(item, "assignee") || undefined,
                    result: teamPayloadText(item, "result") || undefined,
                    error: teamPayloadText(item, "error") || undefined,
                }))
                .filter((task) => task.taskId);
            return { ...state, completed: true, converged: payload.converged === true, board };
        }
        default:
            return state;
    }
}

/** 事件类型是团队事件（编排事实）时为真：对话消息流与团队事件流分开消费。 */
export function isAgentTeamEvent(type: string): boolean {
    return type.startsWith("team_");
}

export async function createAgentRun(input: CreateAgentRunInput) {
    return submitAgentRequest("/agent/runs", { ...input, pinnedSkillIds: hasSkillLibraryAccess() ? input.pinnedSkillIds : [], contextScope: hasSkillLibraryAccess() ? input.contextScope : input.contextScope?.filter((scope) => scope !== "skills") });
}

export async function sendAgentMessage(runId: string, input: CreateAgentRunInput) {
    return submitAgentRequest(`/agent/runs/${encodeURIComponent(runId)}/messages`, {
        ...input,
        pinnedSkillIds: hasSkillLibraryAccess() ? input.pinnedSkillIds : [],
        contextScope: hasSkillLibraryAccess() ? input.contextScope : input.contextScope?.filter((scope) => scope !== "skills"),
    });
}

export function sendAgentInterjection(runId: string, input: { text: string; messageId: string }) {
    return http.post<{ accepted: boolean; pending: number }>(`/agent/runs/${encodeURIComponent(runId)}/interjections`, input, { timeout: 20_000 });
}

export type AgentPageControlObservation = {
    callId: string;
    action: "inspect" | "locate" | "search" | "invoke" | "form" | "navigate";
    message: string;
    controls?: Array<{ label: string; type: string; executable: boolean }>;
};

export function sendAgentPageObservation(runId: string, input: AgentPageControlObservation) {
    return http.post<{ accepted: boolean }>(`/agent/runs/${encodeURIComponent(runId)}/page-observations`, input, { timeout: 15_000 });
}

/** 撤回尚未送达模型的插话；不会停止本轮，也不会取消已提交的生成任务。 */
export function withdrawAgentInterjection(runId: string, messageId: string) {
    return http.delete<{ withdrawn: boolean }>(`/agent/runs/${encodeURIComponent(runId)}/interjections/${encodeURIComponent(messageId)}`, { timeout: 15_000 });
}

export function getAgentCapabilities() {
    return http.get<{ version: number; permissionModes: AgentPermissionMode[]; contextScopes: string[]; skills: boolean; writeTools: boolean; capabilitySetVersion?: string; capabilitySetHash?: string; nodeTypes?: string[] }>("/agent/capabilities", {
        timeout: 15_000,
    });
}

export function getAgentProfile(options: { projectId?: string; canvasId?: string; scope?: AgentProfileScope } = {}) {
    const params = new URLSearchParams();
    if (options.projectId) params.set("projectId", options.projectId);
    if (options.canvasId) params.set("canvasId", options.canvasId);
    if (options.scope) params.set("scope", options.scope);
    const query = params.toString();
    return http.get<AgentProfileView>(`/agent/profile${query ? `?${query}` : ""}`, { timeout: 15_000 });
}

export function updateAgentProfile(input: { scope: AgentProfileScope; projectId?: string; canvasId?: string; content: string; revision: number }) {
    return http.patch<AgentProfileView>("/agent/profile", input, { timeout: 15_000 });
}

export function getAgentRun(runId: string, signal?: AbortSignal, options: { sinceSeq?: number; eventLimit?: number; fromStart?: boolean } = {}) {
    return http.get<{ run: AgentRun }>(`/agent/runs/${encodeURIComponent(runId)}`, { signal, params: options });
}

export function listAgentConversations(options: { canvasId: string; before?: string; limit?: number; signal?: AbortSignal }) {
    const { signal, ...params } = options;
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
    return http.delete<{ deleted: boolean }>(`/agent/conversations/${encodeURIComponent(conversationId)}`, { timeout: 20_000 });
}

export function cancelAgentRun(runId: string) {
    return http.post<{ accepted: boolean }>(`/agent/runs/${encodeURIComponent(runId)}/cancel`, undefined, { timeout: 15_000 });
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
    let cursor = Number.isSafeInteger(options.after) && (options.after as number) > 0 ? (options.after as number) : 0;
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
                watchdog = setTimeout(abortAttempt, options.timeoutMs ?? 45_000);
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
                    if (retryAfterMs > 300_000) {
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
                                    const event = item.data as AgentEvent;
                                    if (event.runId !== runId || !Number.isSafeInteger(event.seq) || event.seq <= cursor) return;
                                    cursor = event.seq;
                                    failures = 0;
                                    options.onConnectionChange?.("connected");
                                    onEvent({ ...event, localSeq: ++localSeq });
                                } else if (item.event === "run_snapshot") {
                                    const run = item.data as AgentRun;
                                    if (run.id !== runId) return;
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
                        if (Date.now() - connectedAt >= 30_000 && value?.length) failures = 0;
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
                if (++failures >= 5) {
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
                const backoff = Math.min(1000 * 2 ** failures, 15000) * (0.75 + Math.random() * 0.5);
                const timer = setTimeout(finish, Math.max(backoff, Math.min(retryAfterMs, 300_000)));
                controller.signal.addEventListener("abort", finish, { once: true });
                if (controller.signal.aborted) finish();
            });
        }
    })().finally(() => session.signal.removeEventListener("abort", abortSession));
    return () => controller.abort();
}
