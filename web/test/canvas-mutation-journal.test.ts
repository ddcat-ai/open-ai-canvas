import { describe, expect, test } from "bun:test";
import { createCanvasMutationJournal, type PendingCanvasMutation } from "@/services/canvas-mutation-journal";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";

function fixture() {
    const data = new Map<string, string>();
    const tails = new Map<string, Promise<void>>();
    const storageForScope = (scope: string) => ({
        getItem: async (key: string) => data.get(`${scope}:${key}`) ?? null,
        setItem: async (key: string, value: string) => { data.set(`${scope}:${key}`, value); },
        removeItem: async (key: string) => { data.delete(`${scope}:${key}`); },
    });
    async function withLock<T>(scope: string, operation: () => Promise<T>): Promise<T> {
        const pending = (tails.get(scope) ?? Promise.resolve()).catch(() => {}).then(operation);
        tails.set(scope, pending.then(() => {}, () => {}));
        return pending;
    }
    const dependencies = { storageForScope, withLock };
    return { data, dependencies, first: createCanvasMutationJournal(dependencies), second: createCanvasMutationJournal(dependencies) };
}

function mutation(id: string): PendingCanvasMutation {
    const baseline: CanvasProject = {
        id: "canvas", revision: 7, title: "Canvas", createdAt: "2026-01-01", updatedAt: "2026-01-01",
        nodes: [], connections: [], chatSessions: [], activeChatId: null, backgroundMode: "dots",
        showImageInfo: false, viewport: { x: 0, y: 0, k: 1 }, previsScenes: [],
    };
    return {
        projectId: baseline.id,
        request: { mutationId: id, baseRevision: baseline.revision, operations: [{ type: "set_field", field: "title", beforeValue: baseline.title, value: id }] },
        baseline,
        prepared: { ...baseline, title: id },
        createdAt: "2026-01-02",
    };
}

describe("跨标签页画布操作日志", () => {
    test("两个实例同时保存与确认同画布请求时，仅移除已确认ID并隔离账号", async () => {
        const { first, second } = fixture();
        const one = mutation("one"), two = mutation("two"), three = mutation("three");
        await Promise.all([first.upsert("user", one), second.upsert("user", two), second.upsert("other-user", one)]);
        expect(await first.readAll("user")).toEqual([one, two]);

        await Promise.all([first.acknowledge("user", one.request.mutationId), second.upsert("user", three)]);

        expect(await first.readAll("user")).toEqual([two, three]);
        expect(await second.readAll("other-user")).toEqual([one]);
        await first.acknowledge("user", two.request.mutationId);
        await first.acknowledge("user", three.request.mutationId);
        expect(await second.readAll("user")).toEqual([]);
        expect(await second.readAll("other-user")).toEqual([one]);
    });

    test.each(["{broken", "{}", '[{"projectId":"canvas"}]'])("损坏记录显式报错并保留原文：%s", async (raw) => {
        const { data, first } = fixture();
        const key = "user:yingce:canvas-mutation-journal";
        data.set(key, raw);

        await expect(first.readAll("user")).rejects.toBeInstanceOf(Error);
        await expect(first.upsert("user", mutation("one"))).rejects.toBeInstanceOf(Error);
        await expect(first.acknowledge("user", "one")).rejects.toBeInstanceOf(Error);

        expect(data.get(key)).toBe(raw);
    });

    test("无法取得跨标签锁时不覆盖或清除已有请求", async () => {
        const { data, dependencies, first } = fixture();
        const pending = mutation("one");
        await first.upsert("user", pending);
        const lockError = new Error("cross-tab lock unavailable");
        const blocked = createCanvasMutationJournal({
            ...dependencies,
            withLock: async () => { throw lockError; },
        });

        await expect(blocked.upsert("user", mutation("two"))).rejects.toBe(lockError);
        await expect(blocked.acknowledge("user", pending.request.mutationId)).rejects.toBe(lockError);

        expect(await first.readAll("user")).toEqual([pending]);
        expect(data.has("user:yingce:canvas-mutation-journal")).toBe(true);
    });
});
