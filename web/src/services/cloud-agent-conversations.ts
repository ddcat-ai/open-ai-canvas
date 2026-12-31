import { localForageStorageForScope } from "@/lib/localforage-storage";
import { markdownPlainText } from "@/lib/markdown-plain-text";
import { getActiveUserScope } from "@/lib/user-scope";
import { http } from "@/services/api/request";
import type { AgentPermissionMode, AgentRun } from "@/services/api/agent";
import { isAgentPageContext, type AgentRequestTarget } from "@/lib/agent-page-context";

export type CloudAgentMessagePresentation = {
    displayText?: string;
    canvasReferenceNodeId?: string;
};

export type CloudAgentDraftPrefill = CloudAgentMessagePresentation & {
    text: string;
    target: AgentRequestTarget;
    requiresVision?: boolean;
};

export type CloudAgentConversationMessage = {
    id: string;
    role: "user" | "assistant" | "system" | "tool" | "error";
    title?: string;
    text: string;
    streaming?: boolean;
    reasoning?: boolean;
    planItems?: Array<{ id: string; title: string; status: "pending" | "doing" | "done" }>;
    planTerminal?: boolean;
    question?: { question: string; options: Array<{ label: string; detail?: string }>; allowFreeform?: boolean };
    meta?: string;
    detail?: unknown;
    attachments?: Array<{ id: string; name: string; url: string }>;
    interjection?: CloudAgentInterjectionState;
};

/**
 * 插话气泡状态。sending：请求还没返回（只在内存里，不写入本机快照）；
 * requeued：未送达后已转为下一轮（重新进入队列），不再提供转发入口。
 */
export type CloudAgentInterjectionState = "sending" | "sent" | "delivered" | "undelivered" | "withdrawn" | "requeued";

export type CloudAgentConversation = {
    id: string;
    serverConversationId?: string;
    cloudMissing?: true;
    runs?: AgentRun[];
    lastEventSeq?: number;
    /** 未发送草稿和主动选中的会话只属于本机，不由云端覆盖。 */
    draft?: string;
    /** 页面讨论的完整要求与原目标，随本机草稿保存，刷新不能改投当前页。 */
    draftPrefill?: CloudAgentDraftPrefill;
    localNewCanvasId?: string;
    localSelectedCanvasId?: string;
    title: string;
    messages: CloudAgentConversationMessage[];
    run: AgentRun | null;
    model?: string;
    permissionMode: AgentPermissionMode;
    skillIds?: string[];
    createdAt: string;
    updatedAt: string;
};

export type CloudAgentConversationDocument = {
    version: 1;
    activeId: string | null;
    conversations: CloudAgentConversation[];
};

export type CloudAgentPendingSubmission = CloudAgentMessagePresentation & {
    fingerprint: string;
    key: string;
    request?: import("@/services/api/agent").CreateAgentRunInput;
    parentRunId?: string;
    messageId?: string;
};

const CLOUD_AGENT_CONVERSATIONS_KEY = "cloud-agent-conversations-v2";

// 平台只有一个 Agent：对话按账号保存，不再按画布分桶。每轮绑定哪个画布由发送时所在页面决定。
export async function loadCloudAgentConversations(scope = getActiveUserScope()): Promise<CloudAgentConversationDocument> {
    const value = await localForageStorageForScope(scope).getItem(storageKey());
    if (!value) return emptyDocument();

    let parsed: unknown;
    try {
        parsed = JSON.parse(value);
    } catch {
        throw new Error("Agent 对话历史已损坏");
    }
    if (!isConversationDocument(parsed)) throw new Error("Agent 对话历史格式无效");
    return parsed;
}

const documentWrites = new Map<string, Promise<unknown>>();
export async function saveCloudAgentConversations(activeId: string | null, conversations: CloudAgentConversation[], scope = getActiveUserScope()) {
    // 流式标记只属于内存中的观察状态。若网络在最后一个 delta 后断开，
    // 也不能让下次恢复把思考卡片误判为仍在实时展开。
    // 发送中的插话气泡同理：结果未知，刷新后由事件回放补回已被接收的那条，原文仍在本机队列里。
    const persistedConversations = conversations.map((conversation) => ({
        ...conversation,
        messages: conversation.messages.filter((message) => message.interjection !== "sending").map((message) => ({ ...message, streaming: false })),
    }));
    const document: CloudAgentConversationDocument = { version: 1, activeId, conversations: persistedConversations };
    const write = (documentWrites.get(scope) || Promise.resolve()).catch(() => undefined).then(() => localForageStorageForScope(scope).setItem(storageKey(), JSON.stringify(document)));
    documentWrites.set(scope, write);
    try {
        await write;
    } finally {
        if (documentWrites.get(scope) === write) documentWrites.delete(scope);
    }
}

// Keep the retry key outside the chat snapshot. If the response is lost, a
// page refresh can safely repeat the same request without creating another
// billed Agent turn.
export async function loadCloudAgentPendingSubmission(conversationId: string, scope = getActiveUserScope()) {
    if (!conversationId) return null;
    const value = await localForageStorageForScope(scope).getItem(pendingStorageKey(conversationId));
    if (value === null || value === undefined) return null;
    // A corrupt recovery record is not proof that the previous POST never ran.
    // Fail closed rather than discarding its identity and risking another charge.
    try {
        const parsed = JSON.parse(value) as Partial<CloudAgentPendingSubmission> | null;
        if (!parsed || typeof parsed.fingerprint !== "string" || typeof parsed.key !== "string" || parsed.key.length < 8) throw new Error("invalid identity");
        if (parsed.request !== undefined && (!parsed.request || parsed.request.idempotencyKey !== parsed.key || typeof parsed.request.canvasId !== "string" || typeof parsed.request.prompt !== "string")) throw new Error("invalid request");
        if (parsed.parentRunId !== undefined && typeof parsed.parentRunId !== "string") throw new Error("invalid parent");
        if (parsed.messageId !== undefined && typeof parsed.messageId !== "string") throw new Error("invalid message");
        return {
            fingerprint: parsed.fingerprint,
            key: parsed.key,
            request: renameLegacySkillIds(parsed.request),
            parentRunId: parsed.parentRunId,
            messageId: parsed.messageId,
            displayText: parsed.displayText,
            canvasReferenceNodeId: parsed.canvasReferenceNodeId,
        } satisfies CloudAgentPendingSubmission;
    } catch {
        throw new Error("待确认请求记录损坏，已暂停本对话发送；请先在任务中心核对原运行，不要直接重复生成");
    }
}

// 请求字段已改名为 pinnedSkillIds，后端拒绝未知字段：升级前保存、尚未发出的待确认请求改名后再重放，
// 否则这条对话会一直卡在“上一条请求待确认”。
function renameLegacySkillIds(request: CloudAgentPendingSubmission["request"]) {
    if (!request || !("skillIds" in request)) return request;
    const { skillIds, ...rest } = request as typeof request & { skillIds?: string[] };
    return { ...rest, pinnedSkillIds: rest.pinnedSkillIds ?? skillIds };
}

export async function saveCloudAgentPendingSubmission(conversationId: string, pending: CloudAgentPendingSubmission, scope = getActiveUserScope()) {
    if (!conversationId) throw new Error("缺少 Agent 对话范围，无法保存幂等提交");
    await localForageStorageForScope(scope).setItem(pendingStorageKey(conversationId), JSON.stringify(pending));
}

export async function clearCloudAgentPendingSubmission(conversationId: string, scope = getActiveUserScope()) {
    if (!conversationId) return;
    await localForageStorageForScope(scope).removeItem(pendingStorageKey(conversationId));
}

export function cloudAgentConversationServerId(conversation: CloudAgentConversation) {
    return conversation.serverConversationId || conversation.run?.conversationId;
}

export function cloudAgentPendingMatchesRun(pending: CloudAgentPendingSubmission | null, run: AgentRun | null) {
    return Boolean(pending?.key && run?.idempotencyKey && pending.key === run.idempotencyKey);
}

export function reconcileAgentSubmissionErrors<Message extends Pick<CloudAgentConversationMessage, "id" | "role">>(messages: Message[], conversationId: string, confirmedRuns: AgentRun[], replayedKey?: string) {
    const confirmed = new Set(confirmedRuns.flatMap((run) => (run.idempotencyKey ? [`submit-error-${conversationId}-${run.idempotencyKey}`] : [])));
    const replay = replayedKey && confirmedRuns.find((run) => run.idempotencyKey === replayedKey);
    let userId: string | undefined;
    return messages.filter((message) => {
        if (message.role === "user") userId = message.id;
        if (message.role !== "error") return true;
        if (confirmed.has(message.id)) return false;
        return !(replay && message.id === `submit-error-${conversationId}` && (userId === `user-${replay.id}` || userId === `user-${replayedKey}`));
    });
}

export function cloudAgentConversationTitle(messages: CloudAgentConversationMessage[]) {
    const firstPrompt = displayConversationTitle(messages.find((message) => message.role === "user")?.text || "");
    return firstPrompt.length > 28 ? `${firstPrompt.slice(0, 28)}...` : firstPrompt;
}

function displayConversationTitle(value: string) {
    return markdownPlainText(value.replace(/@\[skill:[^\]]+\]/gu, "技能包")) || "新对话";
}

function storageKey() {
    return `${CLOUD_AGENT_CONVERSATIONS_KEY}:global`;
}

function pendingStorageKey(conversationId: string) {
    return `${CLOUD_AGENT_CONVERSATIONS_KEY}:pending:${encodeURIComponent(conversationId)}`;
}

// ---------------------------------------------------------------------------
// 服务端镜像（跨设备恢复）。复用 /agent/conversations 端点（agentProfiles 表，
// scope=agent-conv）。任何失败都静默降级为纯本地模式：同步是增强，不是依赖。
// ---------------------------------------------------------------------------

export type CloudAgentConversationsRemote = {
    content: string | null;
    revision: number;
};

/** 拉取服务端快照。远端没有快照时 content 为 null、revision 为 0。 */
export async function pullCloudAgentConversationsRemote(canvasId: string): Promise<CloudAgentConversationsRemote | null> {
    if (!canvasId) return null;
    try {
        return await http.get<CloudAgentConversationsRemote>("/agent/conversations", { params: { canvasId }, timeout: 15_000 });
    } catch (error) {
        console.warn("拉取 Agent 会话快照失败，仅使用本地历史", error);
        return null;
    }
}

/**
 * 推送快照到服务端，返回服务端 revision。409（乐观锁冲突）返回 null，由调用方
 * 决定是否重新拉取合并重试；其余失败同样返回 null（保持本地模式）。
 */
export async function pushCloudAgentConversationsRemote(canvasId: string, document: CloudAgentConversationDocument, expectedRevision: number): Promise<number | null> {
    if (!canvasId) return null;
    try {
        const result = await http.put<CloudAgentConversationsRemote>("/agent/conversations", {
            canvasId,
            content: JSON.stringify(document),
            revision: expectedRevision,
        }, { timeout: 20_000 });
        return typeof result.revision === "number" ? result.revision : null;
    } catch (error) {
        // 冲突不算故障：返回 null 让调用方走「拉取→合并→重推」。
        if (isConflictError(error)) return null;
        console.warn("推送 Agent 会话快照失败，本地历史不受影响", error);
        return null;
    }
}

function isConflictError(error: unknown) {
    const message = error instanceof Error ? error.message : typeof error === "string" ? error : "";
    return message.includes("会话快照已变化") || message.includes("409");
}

/** 合并本地与服务端会话文档：按会话 id 去重，updatedAt 新者胜，单边存在的直接并入。 */
export function mergeCloudAgentConversations(local: CloudAgentConversationDocument, remote: CloudAgentConversationDocument): CloudAgentConversationDocument {
    const byId = new Map<string, CloudAgentConversation>();
    for (const conversation of remote.conversations) byId.set(conversation.id, conversation);
    for (const conversation of local.conversations) {
        const existing = byId.get(conversation.id);
        if (!existing || (conversation.updatedAt || "") >= (existing.updatedAt || "")) byId.set(conversation.id, conversation);
    }
    const conversations = [...byId.values()].sort((a, b) => (b.updatedAt || "").localeCompare(a.updatedAt || ""));
    const activeId = local.activeId && byId.has(local.activeId)
        ? local.activeId
        : remote.activeId && byId.has(remote.activeId)
            ? remote.activeId
            : conversations[0]?.id ?? null;
    return { version: 1, activeId, conversations };
}

/** 解析服务端快照内容；格式无效时返回 null（服务端数据不可信，回落本地）。 */
export function parseCloudAgentConversationsRemote(content: string | null | undefined): CloudAgentConversationDocument | null {
    if (!content) return null;
    try {
        const parsed: unknown = JSON.parse(content);
        return isConversationDocument(parsed) ? parsed : null;
    } catch {
        return null;
    }
}

function emptyDocument(): CloudAgentConversationDocument {
    return { version: 1, activeId: null, conversations: [] };
}

function isConversationDocument(value: unknown): value is CloudAgentConversationDocument {
    if (!value || typeof value !== "object") return false;
    const document = value as Partial<CloudAgentConversationDocument>;
    if (document.version !== 1 || !Array.isArray(document.conversations)) return false;
    return document.conversations.every((conversation) => {
        if (!conversation || typeof conversation !== "object") return false;
        const candidate = conversation as Partial<CloudAgentConversation>;
        return (
            typeof candidate.id === "string" &&
            typeof candidate.title === "string" &&
            Array.isArray(candidate.messages) &&
            typeof candidate.createdAt === "string" &&
            typeof candidate.updatedAt === "string" &&
            (candidate.draftPrefill === undefined || isDraftPrefill(candidate.draftPrefill)) &&
            ["read_only", "auto", "request_approval"].includes(candidate.permissionMode || "")
        );
    });
}

function isDraftPrefill(value: unknown): value is CloudAgentDraftPrefill {
    if (!value || typeof value !== "object") return false;
    const candidate = value as Partial<CloudAgentDraftPrefill>;
    const target = candidate.target;
    return (
        typeof candidate.text === "string" &&
        typeof candidate.displayText === "string" &&
        Boolean(target && typeof target.canvasId === "string" && (target.pageContext === undefined || (!target.canvasId && isAgentPageContext(target.pageContext)))) &&
        (candidate.requiresVision === undefined || typeof candidate.requiresVision === "boolean") &&
        (candidate.canvasReferenceNodeId === undefined || typeof candidate.canvasReferenceNodeId === "string")
    );
}
