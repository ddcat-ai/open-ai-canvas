// 本机发送队列的读取/清空判定：读失败时不能把空队列当成记录写回，否则会覆盖原记录。
// 待入队条目在读取失败后原样留在内存里，等用户「重新读取」；清空时保留进行中的条目和暂停状态。

import { EMPTY_AGENT_OUTBOX, enqueueAgentOutboxItem, restoreAgentOutbox, type AgentOutbox, type AgentOutboxItem } from "./agent-outbox";

export type PendingAgentOutboxEnqueue = { conversationId: string; item: AgentOutboxItem };

export type AgentOutboxHydration = { status: "ready"; outbox: AgentOutbox; pending: PendingAgentOutboxEnqueue[]; changed: boolean } | { status: "unreadable"; message: string; pending: PendingAgentOutboxEnqueue[] };

/**
 * 读出一个对话的本机队列，并把读出之前暂存的入队条目补进去。
 * 读失败（损坏/读错误）返回 unreadable：不创建可写的空队列，也不调用 save，待入队条目继续留在内存中。
 * 只有读成功或确认没有记录（load 返回 null）才补入条目并（有变化时）写回。
 */
export async function hydrateAgentOutbox(options: {
    conversationId: string;
    getPending: () => readonly PendingAgentOutboxEnqueue[];
    load: () => Promise<AgentOutbox | null>;
    save: (outbox: AgentOutbox) => Promise<unknown>;
}): Promise<AgentOutboxHydration> {
    const { conversationId, getPending, load, save } = options;
    let stored: AgentOutbox | null;
    try {
        stored = await load();
    } catch (cause) {
        return { status: "unreadable", message: cause instanceof Error ? cause.message : String(cause), pending: [...getPending()] };
    }
    const pending = getPending();
    const restored = restoreAgentOutbox(stored);
    let next = restored;
    for (const entry of pending) if (entry.conversationId === conversationId) next = enqueueAgentOutboxItem(next, entry.item, { ignoreLimit: true });
    const changed = next !== restored;
    if (changed) void save(next).catch(() => undefined);
    return { status: "ready", outbox: next, pending: pending.filter((entry) => entry.conversationId !== conversationId), changed };
}

/** 清空队列时保留正在插话或发送的条目，也保留队列的暂停状态，避免本轮结束后自动续发。 */
export function clearAgentOutboxKeepingInFlight(current: AgentOutbox): AgentOutbox {
    const inFlight = current.items.filter((entry) => entry.status === "interjecting" || entry.status === "dispatching");
    if (!inFlight.length) return EMPTY_AGENT_OUTBOX;
    return { ...current, items: inFlight };
}
