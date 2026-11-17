import { afterAll, beforeEach, expect, test } from "bun:test";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";
import { parseCanvasStorageDocument } from "@/lib/canvas/canvas-storage-revision";
import { useSyncProgressStore } from "@/stores/use-sync-progress-store";

// Each copy has its own real Zustand persistence queue, like a separate tab.
const dir = mkdtempSync(join(tmpdir(), "canvas-local-conflict-"));
const sourceRoot = new URL("../src/", import.meta.url);
const dependencyRoot = new URL("../node_modules/", import.meta.url);
const harnessPath = join(dir, "storage.ts");
writeFileSync(
    harnessPath,
    `
export const fixture = { scope: "", durable: new Map(), journals: new Map(), onWrite: undefined, failWrites: false, failJournals: false };
export const getActiveUserScope = () => fixture.scope;
export const recordDiagnosticEvent = () => {};
export const localForageStorageForScope = scope => ({
    getItem: async key => fixture.durable.get(scope + ":" + key) ?? null,
    setItem: async (key, value) => { if (fixture.failWrites) throw new Error("IndexedDB write failed"); fixture.durable.set(scope + ":" + key, value); await fixture.onWrite?.(); },
    removeItem: async key => { fixture.durable.delete(scope + ":" + key); },
});
`,
);
const { fixture } = await import(harnessPath);
const storage = {
    getItem: (key: string) => fixture.journals.get(key) ?? null,
    setItem: (key: string, value: string) => {
        if (fixture.failJournals) throw new Error("LocalStorage quota exceeded");
        fixture.journals.set(key, value);
    },
    removeItem: (key: string) => {
        fixture.journals.delete(key);
    },
    key: (index: number) => [...fixture.journals.keys()][index] ?? null,
    get length() {
        return fixture.journals.size;
    },
};
const previousWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
const previousNavigator = Object.getOwnPropertyDescriptor(globalThis, "navigator");
Object.defineProperty(globalThis, "window", {
    configurable: true,
    value: { localStorage: storage, addEventListener: () => {}, removeEventListener: () => {} },
});
const lockTails = new Map<string, Promise<void>>();
Object.defineProperty(globalThis, "navigator", {
    configurable: true,
    value: {
        locks: {
            request: async (name: string, operation: () => Promise<unknown>) => {
                const previous = lockTails.get(name) ?? Promise.resolve();
                const pending = previous.catch(() => {}).then(operation);
                lockTails.set(
                    name,
                    pending.then(
                        () => {},
                        () => {},
                    ),
                );
                return pending;
            },
        },
    },
});
let sequence = 0;
async function tab() {
    const text = readFileSync(new URL("stores/canvas/use-canvas-store.ts", sourceRoot), "utf8");
    const shimmed = new Set(["@/lib/localforage-storage", "@/lib/user-scope", "@/services/diagnostics/client-diagnostics"]);
    const code = text.replace(/"(@\/[^"]+|zustand(?:\/middleware)?|nanoid)"/g, (_, specifier: string) => {
        if (shimmed.has(specifier)) return JSON.stringify(harnessPath);
        if (specifier.startsWith("@/")) return JSON.stringify(fileURLToPath(new URL(specifier.slice(2) + ".ts", sourceRoot)));
        const relative = specifier === "zustand/middleware" ? "zustand/middleware.js" : specifier + "/index.js";
        return JSON.stringify(fileURLToPath(new URL(relative, dependencyRoot)));
    });
    const path = join(dir, `tab-${++sequence}.ts`);
    writeFileSync(path, "const setTimeout = () => 1; const clearTimeout = () => {};\n" + code);
    const module: typeof import("@/stores/canvas/use-canvas-store") = await import(path);
    await module.useCanvasStore.persist.rehydrate();
    return module;
}
const base = (id = "canvas"): CanvasProject => ({
    id,
    revision: 3,
    remoteContentHash: "last-confirmed-cloud-content",
    title: id,
    createdAt: "2026-10-15T00:00:00Z",
    updatedAt: "2026-10-15T00:00:00Z",
    nodes: [{ id: "text", type: "text", title: "Original", position: { x: 0, y: 0 }, width: 100, height: 80, metadata: { content: "Original" } }] as CanvasProject["nodes"],
    connections: [],
    chatSessions: [],
    activeChatId: null,
    backgroundMode: "dots",
    showImageInfo: false,
    viewport: { x: 0, y: 0, k: 1 },
    previsScenes: [],
});
function durable() {
    return parseCanvasStorageDocument(fixture.durable.get(fixture.scope + ":yingce:canvas_store") ?? null);
}
function localProject(module: Awaited<ReturnType<typeof tab>>, id = "canvas") {
    return module.useCanvasStore.getState().openProject(id)!;
}
function renameNode(module: Awaited<ReturnType<typeof tab>>, title: string) {
    const project = localProject(module);
    module.useCanvasStore.getState().updateProject(project.id, { nodes: project.nodes.map((node) => ({ ...node, title })) });
}
function journalProjects() {
    return [...fixture.journals.values()].flatMap((raw: string) => JSON.parse(raw).projects as CanvasProject[]);
}
beforeEach(() => {
    fixture.scope = "local-conflict-" + sequence;
    fixture.durable.clear();
    fixture.journals.clear();
    fixture.onWrite = undefined;
    fixture.failWrites = false;
    fixture.failJournals = false;
    useSyncProgressStore.getState().clearAll();
    const initial = parseCanvasStorageDocument(null, [base(), base("other")]);
    initial.storageRevision = 1;
    fixture.durable.set(fixture.scope + ":yingce:canvas_store", JSON.stringify(initial));
});
afterAll(() => {
    if (previousWindow) Object.defineProperty(globalThis, "window", previousWindow);
    else delete (globalThis as { window?: unknown }).window;
    if (previousNavigator) Object.defineProperty(globalThis, "navigator", previousNavigator);
    else delete (globalThis as { navigator?: unknown }).navigator;
    rmSync(dir, { recursive: true, force: true });
});

test("a conflicting save keeps the later draft across refresh and still commits another canvas", async () => {
    const first = await tab(),
        later = await tab();
    renameNode(first, "First tab");
    await first.flushCanvasStorePersistence();
    renameNode(later, "Later tab");
    later.useCanvasStore.getState().renameProject("other", "Other canvas saved");
    await later.flushCanvasStorePersistence();

    expect(durable().state.projects.find((project) => project.id === "canvas")?.nodes[0]?.title).toBe("First tab");
    expect(durable().state.projects.find((project) => project.id === "other")?.title).toBe("Other canvas saved");
    expect(journalProjects().find((project) => project.id === "canvas")?.nodes[0]?.title).toBe("Later tab");

    const refreshed = await tab();
    expect(localProject(refreshed).nodes[0]?.title).toBe("Later tab");
    expect(localProject(refreshed).remoteContentHash).toBe(base().remoteContentHash);
    const project = localProject(refreshed);
    refreshed.useCanvasStore.getState().updateProject("canvas", {
        nodes: [
            { ...project.nodes[0]!, position: { x: 120, y: 40 } },
            { ...project.nodes[0]!, id: "later-node", title: "After conflict" },
        ],
    });
    await refreshed.flushCanvasStorePersistence();
    expect(durable().state.projects.find((item) => item.id === "canvas")?.nodes[0]?.title).toBe("First tab");
    const refreshedAgain = await tab();
    expect(localProject(refreshedAgain).nodes).toMatchObject([
        { title: "Later tab", position: { x: 120, y: 40 } },
        { id: "later-node", title: "After conflict" },
    ]);
    expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({
        phase: "pending",
        errorKind: "conflict",
        pendingChanges: 1,
    });
});

test("recovery preserves a conflicting unflushed journal instead of acknowledging it", async () => {
    const first = await tab(),
        later = await tab();
    renameNode(first, "First tab");
    await first.flushCanvasStorePersistence();
    renameNode(later, "Unflushed later tab");
    const beforeTokens = durable().journalTokens;

    const refreshed = await tab();
    expect(localProject(refreshed).nodes[0]?.title).toBe("Unflushed later tab");
    expect(durable().state.projects[0]?.nodes[0]?.title).toBe("First tab");
    expect(durable().journalTokens).toEqual(beforeTokens);
    expect(journalProjects().some((project) => project.nodes[0]?.title === "Unflushed later tab")).toBe(true);
    await later.flushCanvasStorePersistence();
});

test("an oversized conflicting recovery draft reports a local error instead of saved", async () => {
    const first = await tab(),
        later = await tab();
    renameNode(first, "First tab");
    await first.flushCanvasStorePersistence();
    renameNode(later, "x".repeat(460_000));
    await later.flushCanvasStorePersistence();

    expect(durable().state.projects[0]?.nodes[0]?.title).toBe("First tab");
    expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({
        localPhase: "error",
        pendingWrites: 1,
    });
    expect(useSyncProgressStore.getState().syncingProjects.canvas?.localError).toBeTruthy();
});

test("continuing a recovered draft retires the old writer only after the replacement exists", async () => {
    const first = await tab(),
        later = await tab();
    renameNode(first, "First tab");
    await first.flushCanvasStorePersistence();
    renameNode(later, "Later tab");
    await later.flushCanvasStorePersistence();
    const refreshed = await tab();
    expect(localProject(refreshed).nodes[0]?.title).toBe("Later tab");
    expect(journalProjects()).toHaveLength(1);
    renameNode(refreshed, "First tab");
    await refreshed.flushCanvasStorePersistence();
    expect(journalProjects()).toHaveLength(0);
    expect(localProject(await tab()).nodes[0]?.title).toBe("First tab");
});

test("a failed replacement journal keeps the old writer recoverable and does not acknowledge its draft", async () => {
    const first = await tab(),
        later = await tab();
    renameNode(first, "First tab");
    await first.flushCanvasStorePersistence();
    renameNode(later, "Later tab");
    await later.flushCanvasStorePersistence();
    const originals = new Map(fixture.journals);
    const receipts = durable().journalTokens;
    fixture.failJournals = true;
    const refreshed = await tab();
    expect(localProject(refreshed).nodes[0]?.title).toBe("Later tab");
    expect(fixture.journals).toEqual(originals);
    expect(durable().journalTokens).toEqual(receipts);
    expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({ localPhase: "error", pendingWrites: 1 });
    fixture.failJournals = false;
    const retried = await tab();
    expect(localProject(retried).nodes[0]?.title).toBe("Later tab");
    expect(journalProjects()).toHaveLength(1);
    expect([...originals.keys()].every((key) => !fixture.journals.has(key))).toBe(true);
});

test("an edit made while a conflicting write awaits IndexedDB keeps its newer recovery record", async () => {
    const first = await tab(),
        later = await tab();
    renameNode(first, "First tab");
    await first.flushCanvasStorePersistence();
    renameNode(later, "Later tab");
    let entered!: () => void, release!: () => void;
    const ready = new Promise<void>((resolve) => {
        entered = resolve;
    });
    const gate = new Promise<void>((resolve) => {
        release = resolve;
    });
    fixture.onWrite = async () => {
        fixture.onWrite = undefined;
        entered();
        await gate;
    };
    const writing = later.flushCanvasStorePersistence();
    await ready;
    const project = localProject(later);
    later.useCanvasStore.getState().updateProject("canvas", {
        nodes: [{ ...project.nodes[0]!, position: { x: 250, y: 90 } }],
    });
    release();
    await writing;

    expect(durable().state.projects[0]?.nodes[0]?.title).toBe("First tab");
    expect(localProject(await tab()).nodes[0]).toMatchObject({
        title: "Later tab",
        position: { x: 250, y: 90 },
    });
});

test("an edit of a concurrently deleted canvas retains upstream resurrection and survives refresh", async () => {
    const first = await tab(),
        later = await tab();
    first.useCanvasStore.getState().deleteProjects(["canvas"]);
    await first.flushCanvasStorePersistence();
    renameNode(later, "Keep my deleted-canvas draft");
    await later.flushCanvasStorePersistence();
    expect(durable().state.projects.find((project) => project.id === "canvas")?.nodes[0]?.title).toBe("Keep my deleted-canvas draft");
    expect(localProject(await tab()).nodes[0]?.title).toBe("Keep my deleted-canvas draft");
    expect(durable().state.projects.find((project) => project.id === "canvas")?.nodes[0]?.title).toBe("Keep my deleted-canvas draft");
});

test("the first local draft remains visible if no durable record exists and recovery cannot write", async () => {
    fixture.durable.clear();
    const writer = await tab();
    const id = writer.useCanvasStore.getState().createProject("First unsaved draft");
    fixture.failWrites = true;
    const refreshed = await tab();
    expect(localProject(refreshed, id)?.title).toBe("First unsaved draft");
    expect(journalProjects().some((project) => project.id === id)).toBe(true);
    expect(useSyncProgressStore.getState().syncingProjects[id]).toMatchObject({ localPhase: "error", pendingWrites: 1 });
    fixture.failWrites = false;
    await writer.flushCanvasStorePersistence();
});

test("rehydrating a persisted draft uses its original baseline and preserves the shared confirmation", async () => {
    const first = await tab();
    renameNode(first, "First tab confirmed");
    await first.flushCanvasStorePersistence();
    expect(journalProjects()).toHaveLength(0);
    const pending = {
        baseline: base(),
        prepared: {
            ...base(),
            nodes: base().nodes.map((node) => ({ ...node, title: "Cloud-pending later draft" })),
        },
    };
    const writerId = "interrupted-tab";
    fixture.journals.set(
        `yingce:canvas_store_journal:user:${encodeURIComponent(fixture.scope)}:${writerId}`,
        JSON.stringify({
            version: 1,
            name: "yingce:canvas_store",
            scope: fixture.scope,
            writerId,
            token: 1,
            savedAt: new Date().toISOString(),
            baseRevision: 1,
            baseProjects: [pending.baseline],
            projects: [pending.prepared],
        }),
    );
    const refreshed = await tab();
    refreshed.useCanvasStore.getState().renameProject("other", "Independent save");
    await refreshed.flushCanvasStorePersistence();

    expect(durable().state.projects.find((project) => project.id === "canvas")?.nodes[0]?.title).toBe("First tab confirmed");
    expect(durable().state.projects.find((project) => project.id === "other")?.title).toBe("Independent save");
    expect(localProject(await tab()).nodes[0]?.title).toBe("Cloud-pending later draft");
});
