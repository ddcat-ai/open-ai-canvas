import { describe, expect, it } from "bun:test";
import { clearAgentOutboxKeepingInFlight, hydrateAgentOutbox, type PendingAgentOutboxEnqueue } from "@/lib/canvas/agent-outbox-store";
import type { AgentOutbox, AgentOutboxItem } from "@/lib/canvas/agent-outbox";

function outboxItem(id: string, status: AgentOutboxItem["status"] = "queued"): AgentOutboxItem {
    return {
        id,
        text: "你好",
        canvasId: "",
        focusNodeIds: [],
        focusNodeOmittedCount: 0,
        settings: {
            model: "text-model",
            permissionMode: "request_approval",
            reasoningMode: "default",
            skillIds: [],
            contextScope: ["canvas"],
            maxCredits: "200",
            maxGenerationTasks: "0",
            maxVideoSeconds: "0",
        },
        status,
        createdAt: "2026-12-24T00:00:00.000Z",
    };
}

describe("Agent outbox hydration", () => {
    it("读取失败时不写回，待入队条目留在内存中", async () => {
        const pending: PendingAgentOutboxEnqueue[] = [{ conversationId: "c1", item: outboxItem("queued-item-1") }];
        const saved: AgentOutbox[] = [];
        const result = await hydrateAgentOutbox({
            conversationId: "c1",
            getPending: () => pending,
            load: async () => {
                throw new Error("本机排队记录已损坏");
            },
            save: async (outbox) => {
                saved.push(outbox);
            },
        });
        expect(result.status).toBe("unreadable");
        if (result.status === "unreadable") expect(result.message).toContain("损坏");
        expect(saved).toHaveLength(0);
        expect(result.pending).toHaveLength(1);
        expect(result.pending[0].item.id).toBe("queued-item-1");
    });

    it("没有本机记录时把待入队条目写回", async () => {
        const pending: PendingAgentOutboxEnqueue[] = [{ conversationId: "c1", item: outboxItem("queued-item-1") }];
        const saved: AgentOutbox[] = [];
        const result = await hydrateAgentOutbox({
            conversationId: "c1",
            getPending: () => pending,
            load: async () => null,
            save: async (outbox) => {
                saved.push(outbox);
            },
        });
        expect(result.status).toBe("ready");
        if (result.status !== "ready") return;
        expect(result.outbox.items.map((entry) => entry.id)).toEqual(["queued-item-1"]);
        expect(result.pending).toEqual([]);
        expect(saved).toHaveLength(1);
        expect(saved[0].items[0].id).toBe("queued-item-1");
    });

    it("读取成功后保留原队列的暂停状态，且没有待入队条目时不重复写回", async () => {
        const stored: AgentOutbox = { version: 1, items: [outboxItem("stored-item-1")], paused: { reason: "user", at: "2026-12-24T00:00:00.000Z" } };
        const saved: AgentOutbox[] = [];
        const result = await hydrateAgentOutbox({
            conversationId: "c1",
            getPending: () => [],
            load: async () => stored,
            save: async (outbox) => {
                saved.push(outbox);
            },
        });
        expect(result.status).toBe("ready");
        if (result.status !== "ready") return;
        expect(result.outbox.paused?.reason).toBe("user");
        expect(result.changed).toBe(false);
        expect(saved).toHaveLength(0);
    });

    it("读取失败后重新读取成功，补入此前暂存的条目并写回", async () => {
        const pending: PendingAgentOutboxEnqueue[] = [{ conversationId: "c1", item: outboxItem("queued-item-1") }];
        const saved: AgentOutbox[] = [];
        const args = {
            conversationId: "c1",
            getPending: () => pending,
            save: async (outbox: AgentOutbox) => {
                saved.push(outbox);
            },
        };
        const first = await hydrateAgentOutbox({
            ...args,
            load: async () => {
                throw new Error("本机排队记录已损坏");
            },
        });
        expect(first.status).toBe("unreadable");
        expect(saved).toHaveLength(0);
        const second = await hydrateAgentOutbox({
            ...args,
            load: async () => ({ version: 1, items: [outboxItem("stored-item-1")] }),
        });
        expect(second.status).toBe("ready");
        if (second.status !== "ready") return;
        expect(second.outbox.items.map((entry) => entry.id)).toEqual(["stored-item-1", "queued-item-1"]);
        expect(saved).toHaveLength(1);
        expect(pending).toHaveLength(1);
    });
});

describe("清空 Agent 队列", () => {
    it("保留正在插话的条目与 paused 暂停状态", () => {
        const current: AgentOutbox = {
            version: 1,
            items: [outboxItem("interjecting-item", "interjecting"), outboxItem("queued-item-2")],
            paused: { reason: "user", at: "2026-12-24T00:00:00.000Z" },
        };
        const next = clearAgentOutboxKeepingInFlight(current);
        expect(next.items.map((entry) => entry.id)).toEqual(["interjecting-item"]);
        expect(next.paused?.reason).toBe("user");
    });

    it("没有进行中的条目时清空为 EMPTY_AGENT_OUTBOX", () => {
        const current: AgentOutbox = { version: 1, items: [outboxItem("queued-item-1")], paused: { reason: "user", at: "2026-12-24T00:00:00.000Z" } };
        const next = clearAgentOutboxKeepingInFlight(current);
        expect(next).toEqual({ version: 1, items: [] });
    });
});
