import type { StateStorage } from "zustand/middleware";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";
import type { CanvasOperationsRequest } from "@/services/api/user-data";

export type PendingCanvasMutation = {
    projectId: string;
    request: CanvasOperationsRequest;
    baseline?: CanvasProject;
    prepared: CanvasProject;
    localPrepared?: CanvasProject;
    editVersions?: Record<string, number>;
    editSession?: string;
    createdAt: string;
};

const JOURNAL_KEY = "yingce:canvas-mutation-journal";

type JournalDependencies = {
    storageForScope: (scope: string) => StateStorage;
    withLock: <T>(scope: string, operation: () => Promise<T>) => Promise<T>;
};

export function createCanvasMutationJournal(dependencies: JournalDependencies) {
    async function readAll(scope: string): Promise<PendingCanvasMutation[]> {
        const raw = await dependencies.storageForScope(scope).getItem(JOURNAL_KEY);
        if (!raw) return [];
        const entries: unknown = JSON.parse(raw);
        if (!Array.isArray(entries) || entries.some((entry) => !entry?.projectId
            || !entry.request?.mutationId || !Array.isArray(entry.request.operations)
            || entry.prepared?.id !== entry.projectId)) {
            throw new Error("未确认的画布记录无法读取，已保留原始内容");
        }
        return entries;
    }

    async function upsert(scope: string, entry: PendingCanvasMutation) {
        await dependencies.withLock(scope, async () => {
            const entries = await readAll(scope);
            const index = entries.findIndex((candidate) => candidate.request.mutationId === entry.request.mutationId);
            if (index < 0) entries.push(entry);
            else {
                if (entries[index].projectId !== entry.projectId) throw new Error("画布操作标识冲突，已保留未确认内容");
                entries[index] = entry;
            }
            await dependencies.storageForScope(scope).setItem(JOURNAL_KEY, JSON.stringify(entries));
        });
    }

    async function acknowledge(scope: string, mutationId: string) {
        await dependencies.withLock(scope, async () => {
            const entries = await readAll(scope);
            const remaining = entries.filter((entry) => entry.request.mutationId !== mutationId);
            // Empty local state is not evidence that another tab has no pending work.
            await dependencies.storageForScope(scope).setItem(JOURNAL_KEY, JSON.stringify(remaining));
        });
    }

    async function replace(scope: string, mutationId: string, entry: PendingCanvasMutation) {
        await dependencies.withLock(scope, async () => {
            const entries = await readAll(scope);
            const index = entries.findIndex((candidate) => candidate.request.mutationId === mutationId);
            if (index < 0) throw new Error("未确认的画布操作已被其他页面改变，已保留当前内容");
            if (entries[index].projectId !== entry.projectId) throw new Error("画布操作标识冲突，已保留未确认内容");
            entries[index] = entry;
            await dependencies.storageForScope(scope).setItem(JOURNAL_KEY, JSON.stringify(entries));
        });
    }

    return { readAll, upsert, acknowledge, replace };
}
