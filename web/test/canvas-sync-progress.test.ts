import { afterAll, afterEach, beforeEach, describe, expect, test } from "bun:test";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve, sep } from "node:path";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";

// Isolate transport/storage without leaking module mocks into other test suites.
// Sync, resource conversion, content comparison and progress use production code.
const dir = mkdtempSync(join(tmpdir(), "canvas-sync-progress-"));
const root = new URL("../src/", import.meta.url);
const stubPath = join(dir, "dependencies.ts");
const paths: Record<string, string> = {
    "json-canonicalize": import.meta.resolve("json-canonicalize"),
    zustand: import.meta.resolve("zustand"),
    "@/services/api/resources": join(dir, "resources.ts"),
    "@/lib/canvas/canvas-content": join(dir, "content.ts"),
    "@/lib/canvas/agent-canvas-patch": join(dir, "agent-patch.ts"),
    "@/stores/use-sync-progress-store": join(dir, "progress.ts"),
    "./user-data-sync-media": join(dir, "media.ts"),
    "./canvas-mutation-journal": join(dir, "journal.ts"),
};
function copySource(source: string, name: string) {
    const code = readFileSync(new URL(source, root), "utf8");
    const imports = code.replace(/"(@\/[^\"]+|\.\/user-data-sync-media|\.\/canvas-mutation-journal|json-canonicalize|zustand)"/g, (_, specifier: string) => JSON.stringify(paths[specifier] ?? stubPath));
    writeFileSync(join(dir, name), "const window = { setTimeout, clearTimeout, addEventListener: () => {} };\n" + imports);
}
writeFileSync(
    stubPath,
    `
import { createStore } from ${JSON.stringify(import.meta.resolve("zustand/vanilla"))};
export const fixture = { scope: "sync-test-user", remote: undefined, remotes: new Map(), writes: [], writeIds: [], writeHook: undefined, reads: 0, flushes: 0, beforeFlush: undefined, readHook: undefined, flushError: undefined, storageGetHook: undefined, storageSetHook: undefined, data: new Map() };
export const useCanvasStore = createStore((set, get) => ({ projects: [], openProject: id => get().projects.find(project => project.id === id) ?? null, replaceProjects: projects => set({ projects }) }));
export const useAssetStore = createStore(set => ({ assets: [], replaceAssets: assets => set({ assets }) }));
export const getActiveUserScope = () => fixture.scope;
const storageKey = (scope, key) => scope === "sync-test-user" ? key : scope + "::" + key;
export const localForageStorageForScope = scope => ({
    getItem: async key => { await fixture.storageGetHook?.(scope, key); return fixture.data.get(storageKey(scope, key)) ?? null; },
    setItem: async (key, value) => { await fixture.storageSetHook?.(scope, key, value); fixture.data.set(storageKey(scope, key), value); },
    removeItem: async key => { fixture.data.delete(storageKey(scope, key)); }
});
let journalTail = Promise.resolve();
export async function withCanvasStorePersistenceLock(scope, operation) {
    const pending = journalTail.catch(() => {}).then(operation);
    journalTail = pending.then(() => {}, () => {});
    return pending;
}
export async function flushCanvasStorePersistence() { fixture.flushes++; const hook = fixture.beforeFlush; fixture.beforeFlush = undefined; hook?.(); if (fixture.flushError) throw fixture.flushError; }
export function restoreCanvasProjectDraft(scope, project) {
    const projects = useCanvasStore.getState().projects;
    useCanvasStore.setState({ projects: projects.some(item => item.id === project.id) ? projects.map(item => item.id === project.id ? project : item) : [...projects, project] });
}
export const flushAssetStorePersistence = async () => {};
export const getGenerationAssetDefaults = () => undefined;
export const appQueryClient = { invalidateQueries: async () => {} };
export const repairMissingCanvasAssets = () => ({ createdAssets: 0, updatedProjects: 0 });
export class ApiError extends Error { retryable = false; constructor(message, options = {}) { super(message); Object.assign(this, options); } }
export const apiBaseURL = "/api";
const unexpected = () => { throw new Error("unexpected dependency call"); };
export const http = { get: unexpected, post: unexpected, put: unexpected, patch: unexpected, delete: unexpected };
export async function applyRemoteCanvasOperations(id, request) {
    fixture.writes.push(structuredClone(request));
    fixture.writeIds.push(id);
    const response = await fixture.writeHook?.(id, request);
    if (response) return response;
    let project = fixture.remotes.get(id) ?? fixture.remote;
    for (const operation of request.operations) {
        if (operation.type !== "set_field") throw new Error("unexpected operation");
        if (project[operation.field] !== operation.beforeValue) throw new ApiError("invalid operation baseline", { status: 409, reason: "canvas_field_conflict" });
        project = { ...project, [operation.field]: operation.value };
    }
    project = { ...project, revision: project.revision + 1 };
    if (fixture.remotes.has(id)) fixture.remotes.set(id, project);
    else fixture.remote = project;
    return { project };
}
export async function getRemoteCanvasProject(id) { fixture.reads++; const hook = fixture.readHook; fixture.readHook = undefined; hook?.(); return { project: structuredClone(fixture.remotes.get(id) ?? fixture.remote) }; }
export const getRemoteUserDataSnapshot = async () => ({ projects: structuredClone([fixture.remote, ...fixture.remotes.values()]), assets: [] });
export const deleteRemoteAssets = unexpected, deleteRemoteCanvasProject = unexpected, getRemoteAsset = unexpected, getRemoteAssetsByIds = unexpected, listRemoteAssetsPage = unexpected, upsertRemoteAsset = unexpected;
export const parseAssetRecordList = assets => assets;
export const getImageBlob = unexpected, getMediaBlob = unexpected, assetForRemoteSync = unexpected, canvasNodeToAsset = unexpected;
export const applyAgentCanvasPatch = unexpected, mergeAgentCanvasEditor = unexpected, mergeThreeWayValue = unexpected;
export const useCanvasHistoryStore = {};
`,
);
copySource("services/api/resources.ts", "resources.ts");
copySource("services/user-data-sync-media.ts", "media.ts");
copySource("lib/canvas/canvas-content.ts", "content.ts");
copySource("lib/canvas/agent-canvas-patch.ts", "agent-patch.ts");
copySource("stores/use-sync-progress-store.ts", "progress.ts");
copySource("services/canvas-mutation-journal.ts", "journal.ts");
copySource("services/user-data-sync.ts", "sync.ts");
const sync: typeof import("@/services/user-data-sync") = await import(join(dir, "sync.ts"));
const { mergeAgentCanvasEditor }: typeof import("@/lib/canvas/agent-canvas-patch") = await import(join(dir, "agent-patch.ts"));
const { useSyncProgressStore }: typeof import("@/stores/use-sync-progress-store") = await import(join(dir, "progress.ts"));
const { fixture, useCanvasStore, useAssetStore, ApiError } = await import(stubPath);
sync.installRemoteUserDataAutoSync();

const base = (): CanvasProject => ({
    id: "canvas",
    revision: 7,
    title: "Canvas",
    createdAt: "2026-01-01",
    updatedAt: "2026-01-01",
    nodes: [{ id: "image", type: "image", title: "Image", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { storageKey: "resource:image", assetId: "asset", content: "/api/resources/image/file" } }] as CanvasProject["nodes"],
    connections: [],
    chatSessions: [],
    activeChatId: null,
    backgroundMode: "dots",
    showImageInfo: false,
    viewport: { x: 0, y: 0, k: 1 },
    previsScenes: [],
});
function withCdnUrl(project = base()): CanvasProject {
    return { ...project, nodes: project.nodes.map((node) => ({ ...node, metadata: { ...node.metadata, content: "https://cdn.example.com/image.png" } })) };
}
function live(): CanvasProject {
    return useCanvasStore.getState().openProject("canvas");
}
function edit(patch: Partial<CanvasProject>) {
    useCanvasStore.setState({ projects: [{ ...live(), ...patch }] });
}
beforeEach(async () => {
    sync.resetRemoteUserDataSync();
    fixture.scope = "sync-test-user";
    fixture.remote = base();
    fixture.remotes.clear();
    fixture.data.clear();
    fixture.writes = [];
    fixture.writeIds = [];
    fixture.reads = fixture.flushes = 0;
    fixture.beforeFlush = fixture.readHook = fixture.flushError = fixture.writeHook = undefined;
    fixture.storageGetHook = fixture.storageSetHook = undefined;
    useCanvasStore.setState({ projects: [base()] });
    useAssetStore.setState({ assets: [] });
    await sync.initializeRemoteUserDataSession("sync-test-user");
});
afterEach(() => sync.resetRemoteUserDataSync());
afterAll(() => {
    if (!resolve(dir).startsWith(resolve(tmpdir()) + sep)) throw new Error("unexpected fixture directory");
    rmSync(dir, { recursive: true, force: true });
});

describe("画布云端同步状态收尾", () => {
    test("资源地址差异产生空操作时结束同步，后续保存不再重复处理", async () => {
        useCanvasStore.setState({ projects: [withCdnUrl()] });
        await sync.saveRemoteUserDataNow("canvas");
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({ phase: "done", total: 0, pendingChanges: 0, cloudRevision: 7 });
        expect(useSyncProgressStore.getState().isAnySyncing()).toBe(false);
        expect(live().nodes[0].metadata?.content).toBe("/api/resources/image/file");
        expect(fixture.writes).toHaveLength(0);
        expect(fixture.reads).toBe(0);
        expect(fixture.flushes).toBe(1);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.flushes).toBe(1);
    });

    test("实际提交后采用云端资源地址，只保存一次并结束同步", async () => {
        useCanvasStore.setState({ projects: [withCdnUrl({ ...base(), title: "Renamed" })] });
        await sync.saveRemoteUserDataNow("canvas");
        expect(live().title).toBe("Renamed");
        expect(live().nodes[0].metadata?.content).toBe("/api/resources/image/file");
        expect(fixture.writes).toHaveLength(1);
        expect(fixture.reads).toBe(1);
        expect(fixture.flushes).toBe(1);
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({ phase: "done", pendingChanges: 0, cloudRevision: 8 });
    });

    test("空操作收尾期间的新编辑保留并继续提交", async () => {
        useCanvasStore.setState({ projects: [withCdnUrl()] });
        fixture.beforeFlush = () => edit({ title: "Edited during persistence" });
        const phases: string[] = [];
        const stop = useSyncProgressStore.subscribe((state) => phases.push(state.syncingProjects.canvas?.phase));
        try {
            await sync.saveRemoteUserDataNow("canvas");
        } finally {
            stop();
        }
        expect(phases).toContain("pending");
        expect(live().title).toBe("Edited during persistence");
        expect(fixture.remote.title).toBe(live().title);
        expect(fixture.writes).toHaveLength(1);
        expect(useSyncProgressStore.getState().syncingProjects.canvas.phase).toBe("done");
    });

    test("云端回读期间的视口更新保留", async () => {
        useCanvasStore.setState({ projects: [withCdnUrl({ ...base(), title: "Renamed" })] });
        const viewport = { x: 40, y: 90, k: 2 };
        fixture.readHook = () => edit({ viewport });
        await sync.saveRemoteUserDataNow("canvas");
        expect(live().viewport).toEqual(viewport);
        expect(fixture.writes).toHaveLength(1);
        expect(useSyncProgressStore.getState().syncingProjects.canvas.phase).toBe("done");
    });

    test("空操作收尾的本地保存失败仍显示错误", async () => {
        useCanvasStore.setState({ projects: [withCdnUrl()] });
        fixture.flushError = new Error("local persistence failed");
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("local persistence failed");
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({ phase: "error", pendingChanges: 1, errorKind: "local" });
        expect(useSyncProgressStore.getState().isAnySyncing()).toBe(true);
    });

    test.each([false, true])("重放 journal 时保留后续编辑（有新编辑：%s）", async (newerEdit) => {
        sync.resetRemoteUserDataSync();
        const prepared = { ...base(), title: "Queued edit" };
        fixture.data.set(
            "yingce:canvas-mutation-journal",
            JSON.stringify([
                { projectId: "canvas", request: { mutationId: "pending-mutation", baseRevision: 7, operations: [{ type: "set_field", field: "title", value: prepared.title, beforeValue: "Canvas" }] }, baseline: base(), prepared, createdAt: "2026-01-01" },
            ]),
        );
        const title = newerEdit ? "Newer edit" : prepared.title;
        useCanvasStore.setState({ projects: [withCdnUrl({ ...base(), title })] });
        await sync.initializeRemoteUserDataSession("sync-test-user");
        await sync.saveRemoteUserDataNow("canvas");
        expect(live().title).toBe(title);
        expect(fixture.remote.title).toBe(title);
        expect(fixture.writes).toHaveLength(newerEdit ? 2 : 1);
        expect(fixture.writes[0].mutationId).toBe("pending-mutation");
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal"))).toEqual([]);
        expect(useSyncProgressStore.getState().syncingProjects.canvas.phase).toBe("done");
    });
});

function deferred() {
    let resolve!: () => void;
    const promise = new Promise<void>((done) => { resolve = done; });
    return { promise, resolve };
}

async function initializeTwoCanvases() {
    sync.resetRemoteUserDataSync();
    const other = { ...base(), id: "other", title: "Other" };
    fixture.remotes.set(other.id, other);
    useCanvasStore.setState({ projects: [base(), other] });
    await sync.initializeRemoteUserDataSession("sync-test-user");
    useCanvasStore.setState({ projects: [{ ...base(), title: "Current edit" }, { ...other, title: "Other edit" }] });
}

describe("按画布保存与旧请求恢复", () => {
    test("刷新时共享缓存已被另一标签确认，仍从未确认请求恢复自己的草稿", async () => {
        sync.resetRemoteUserDataSync();
        const { canvasContentHash } = await import(join(dir, "content.ts"));
        const baseline = { ...base(), nodes: [] };
        const remote = { ...baseline, title: "Other tab confirmed", revision: 8 };
        const prepared = { ...baseline, title: "My unresolved draft" };
        const entry = {
            projectId: "canvas",
            request: { mutationId: "reload-conflict", baseRevision: 7, operations: [{ type: "set_field", field: "title", beforeValue: baseline.title, value: prepared.title }] },
            baseline,
            prepared,
            createdAt: "2026-01-02",
        };
        fixture.remote = remote;
        fixture.data.set("yingce:canvas-mutation-journal", JSON.stringify([entry]));
        useCanvasStore.setState({ projects: [{ ...remote, remoteContentHash: await canvasContentHash(remote) }] });
        await sync.initializeRemoteUserDataSession("sync-test-user");

        const opened = await sync.loadCanvasProjectForEditing("canvas");

        expect(opened?.title).toBe(prepared.title);
        expect(live().title).toBe(prepared.title);
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toMatchObject({ status: 409 });
        expect(fixture.writes[0]).toEqual(entry.request);
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal"))).toEqual([entry]);
    });

    test.each([false, true])("聚合快照恢复未确认草稿并优先保留更新的本地编辑（有新编辑：%s）", async (newerEdit) => {
        sync.resetRemoteUserDataSync();
        const { canvasContentHash } = await import(join(dir, "content.ts"));
        const baseline = { ...base(), nodes: [] };
        const remote = { ...baseline, title: "Other tab confirmed", revision: 8 };
        const prepared = { ...baseline, title: "Unresolved draft" };
        const entry = {
            projectId: "canvas",
            request: { mutationId: "hydrate-conflict", baseRevision: 7, operations: [{ type: "set_field", field: "title", beforeValue: baseline.title, value: prepared.title }] },
            baseline,
            prepared,
            createdAt: "2026-01-02",
        };
        const title = newerEdit ? "Newer local draft" : prepared.title;
        fixture.remote = remote;
        fixture.data.set("yingce:canvas-mutation-journal", JSON.stringify([entry]));
        useCanvasStore.setState({ projects: [{ ...remote, title: newerEdit ? title : remote.title, remoteContentHash: await canvasContentHash(remote) }] });

        await sync.syncRemoteUserData("sync-test-user");

        expect(live().title).toBe(title);
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toMatchObject({ status: 409 });
        expect(live().title).toBe(title);
        expect(fixture.writes[0]).toEqual(entry.request);
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal"))).toEqual([entry]);
    });

    test.each(["read", "repair"])("journal %s 失败后保留原文，下次同步重新读取并恢复", async (failure) => {
        sync.resetRemoteUserDataSync();
        const baseline = { ...base(), nodes: [] };
        const prepared = { ...baseline, title: "Recovered edit" };
        const entry = {
            projectId: "canvas",
            request: { mutationId: "recover-storage-failure", baseRevision: 7, operations: [{ type: "set_field", field: "title", value: prepared.title }] },
            baseline,
            prepared,
            createdAt: "2026-01-02",
        };
        const raw = JSON.stringify([entry]);
        const storageError = new Error("journal storage unavailable");
        fixture.remote = baseline;
        fixture.data.set("yingce:canvas-mutation-journal", raw);
        useCanvasStore.setState({ projects: [] });
        if (failure === "read") fixture.storageGetHook = () => { throw storageError; };
        else fixture.storageSetHook = () => { throw storageError; };

        await expect(sync.syncRemoteUserData("sync-test-user")).rejects.toBe(storageError);
        expect(fixture.data.get("yingce:canvas-mutation-journal")).toBe(raw);
        expect(fixture.writes).toEqual([]);
        fixture.storageGetHook = fixture.storageSetHook = undefined;

        await sync.syncRemoteUserData("sync-test-user");
        expect(live().title).toBe(prepared.title);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes[0]).toEqual({ ...entry.request, operations: [{ ...entry.request.operations[0], beforeValue: baseline.title }] });
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal"))).toEqual([]);
    });

    test("读取未确认操作期间切换账号，不恢复到新账号且保留旧账号记录", async () => {
        sync.resetRemoteUserDataSync();
        const baseline = { ...base(), nodes: [] };
        const prepared = { ...baseline, title: "Old account private draft" };
        const entry = {
            projectId: "canvas",
            request: { mutationId: "old-account-operation", baseRevision: 7, operations: [{ type: "set_field", field: "title", beforeValue: baseline.title, value: prepared.title }] },
            baseline,
            prepared,
            createdAt: "2026-01-02",
        };
        const raw = JSON.stringify([entry]);
        fixture.data.set("yingce:canvas-mutation-journal", raw);
        const entered = deferred(), release = deferred();
        fixture.storageGetHook = async () => { entered.resolve(); await release.promise; };
        const oldSession = sync.initializeRemoteUserDataSession("sync-test-user").catch((error: unknown) => error);
        await entered.promise;
        fixture.scope = "next-user";
        sync.resetRemoteUserDataSync();
        const nextProject = { ...baseline, title: "Next account canvas" };
        useCanvasStore.setState({ projects: [nextProject] });
        fixture.storageGetHook = undefined;
        release.resolve();

        expect(await oldSession).toMatchObject({ message: "账号已切换，未确认画布操作已保留" });
        await sync.initializeRemoteUserDataSession("next-user");
        expect(live()).toBe(nextProject);
        expect(fixture.data.get("yingce:canvas-mutation-journal")).toBe(raw);
        expect(fixture.data.has("next-user::yingce:canvas-mutation-journal")).toBe(false);
        expect(fixture.writes).toEqual([]);
    });

    test("画布保存回读期间另一标签切换账号，不将旧画布写入新账号", async () => {
        const submitted = { ...base(), title: "Old account edit" };
        useCanvasStore.setState({ projects: [submitted] });
        const nextProject = { ...submitted, revision: 100 };
        fixture.readHook = () => {
            fixture.scope = "next-user";
            useCanvasStore.setState({ projects: [nextProject] });
        };

        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("账号已切换");

        expect(live()).toBe(nextProject);
        expect(live().revision).toBe(100);
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal"))[0].request).toEqual(fixture.writes[0]);
        expect(fixture.data.has("next-user::yingce:canvas-mutation-journal")).toBe(false);
    });

    test("刷新恢复同画布多条请求时逐条确认并保留真正冲突的草稿", async () => {
        sync.resetRemoteUserDataSync();
        const pending = (mutationId: string, title: string) => ({
            projectId: "canvas",
            request: { mutationId, baseRevision: 7, operations: [{ type: "set_field", field: "title", beforeValue: base().title, value: title }] },
            baseline: base(),
            prepared: { ...base(), title },
            createdAt: "2026-01-01",
        });
        const first = pending("first-tab", "First tab title");
        const second = pending("second-tab", "Second tab draft");
        fixture.data.set("yingce:canvas-mutation-journal", JSON.stringify([first, second]));
        useCanvasStore.setState({ projects: [second.prepared] });
        await sync.initializeRemoteUserDataSession("sync-test-user");

        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toMatchObject({ status: 409 });

        expect(fixture.writes.map((request: { mutationId: string }) => request.mutationId)).toEqual(["first-tab", "second-tab"]);
        expect(fixture.remote.title).toBe(first.prepared.title);
        expect(live().title).toBe(second.prepared.title);
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal"))).toEqual([second]);
    });

    test("当前标签确认后仍保留另一标签在同画布的未确认请求", async () => {
        const prepared = { ...base(), title: "Other tab draft" };
        const otherPending = {
            projectId: "canvas",
            request: { mutationId: "other-tab-conflict", baseRevision: 7, operations: [{ type: "set_field", field: "title", beforeValue: base().title, value: prepared.title }] },
            baseline: base(),
            prepared,
            createdAt: "2026-01-02",
        };
        edit({ title: "Current tab title" });
        fixture.beforeFlush = () => {
            const saved = JSON.parse(fixture.data.get("yingce:canvas-mutation-journal") || "[]");
            fixture.data.set("yingce:canvas-mutation-journal", JSON.stringify([...saved, otherPending]));
        };

        await sync.saveRemoteUserDataNow("canvas");

        expect(fixture.remote.title).toBe("Current tab title");
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal") || "[]")).toEqual([otherPending]);
    });

    test("只保存当前画布，不重放其他画布的冲突 journal", async () => {
        sync.resetRemoteUserDataSync();
        const other = { ...base(), id: "other", title: "Other" };
        const prepared = { ...other, title: "Pending other edit" };
        const entry = {
            projectId: other.id,
            request: { mutationId: "other-conflict", baseRevision: 7, operations: [{ type: "set_field", field: "title", beforeValue: "Old other title", value: prepared.title }] },
            baseline: other,
            prepared,
            createdAt: "2026-01-01",
        };
        fixture.data.set("yingce:canvas-mutation-journal", JSON.stringify([entry]));
        fixture.remotes.set(other.id, { ...other, title: "Concurrent other edit" });
        useCanvasStore.setState({ projects: [base(), prepared] });
        await sync.initializeRemoteUserDataSession("sync-test-user");
        useCanvasStore.setState({ projects: [{ ...base(), title: "Current edit" }, prepared] });

        await sync.saveRemoteUserDataNow("canvas");

        expect(fixture.writeIds).toEqual(["canvas"]);
        expect(fixture.remote.title).toBe("Current edit");
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal"))).toEqual([entry]);
        expect(useCanvasStore.getState().openProject("other").title).toBe(prepared.title);
    });

    test("并发保存不同画布时，等待后仍提交自己指定的画布", async () => {
        await initializeTwoCanvases();
        const entered = deferred(), release = deferred();
        fixture.writeHook = async (id: string) => {
            if (id === "other") { entered.resolve(); await release.promise; }
        };
        const otherSave = sync.saveRemoteUserDataNow("other");
        await entered.promise;
        const currentSave = sync.saveRemoteUserDataNow("canvas");
        release.resolve();
        await Promise.all([otherSave, currentSave]);

        expect(fixture.writeIds).toEqual(["other", "canvas"]);
        expect(fixture.remotes.get("other").title).toBe("Other edit");
        expect(fixture.remote.title).toBe("Current edit");
    });

    test("其他画布的在途保存失败，不阻断当前画布自己的保存", async () => {
        await initializeTwoCanvases();
        const entered = deferred(), release = deferred();
        const conflict = new ApiError("Other canvas conflict", { status: 409, reason: "canvas_field_conflict" });
        fixture.writeHook = async (id: string) => {
            if (id === "other") { entered.resolve(); await release.promise; throw conflict; }
        };
        const otherSave = sync.saveRemoteUserDataNow("other").catch((error: unknown) => error);
        await entered.promise;
        const currentSave = sync.saveRemoteUserDataNow("canvas");
        release.resolve();
        expect(await otherSave).toBe(conflict);
        await currentSave;

        expect(fixture.writeIds).toEqual(["other", "canvas"]);
        expect(fixture.remote.title).toBe("Current edit");
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal"))[0].projectId).toBe("other");
    });

    test("当前画布的真实冲突仍向调用方抛出并保留待确认请求", async () => {
        await initializeTwoCanvases();
        const conflict = new ApiError("Current canvas conflict", { status: 409, reason: "canvas_field_conflict" });
        fixture.writeHook = async () => { throw conflict; };

        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toBe(conflict);

        expect(fixture.writeIds).toEqual(["canvas"]);
        expect(live().title).toBe("Current edit");
        expect(fixture.remote.title).toBe("Canvas");
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal"))[0].projectId).toBe("canvas");
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({ phase: "error", errorKind: "conflict", pendingChanges: 1 });
    });

    test("当前画布保存不处理无关的待同步素材", async () => {
        edit({ title: "Current edit" });
        useAssetStore.setState({ assets: [{ id: "unrelated-asset", kind: "text", updatedAt: "2026-01-02", data: { text: "Unrelated edit" } }] });

        await sync.saveRemoteUserDataNow("canvas");

        expect(fixture.writeIds).toEqual(["canvas"]);
        expect(fixture.remote.title).toBe("Current edit");
        expect(useAssetStore.getState().assets[0].id).toBe("unrelated-asset");
    });

    test.each([false, true])("旧时间戳 journal 与后续编辑合并，显示地址不产生冲突（云端更换媒体：%s）", async (replaceRemoteMedia) => {
        sync.resetRemoteUserDataSync();
        const baseline = { ...base(), nodes: base().nodes.map((node) => ({ ...node, updatedAt: "2026-01-01T00:00:00.000Z" })) };
        const prepared = { ...baseline, nodes: baseline.nodes.map((node) => ({ ...node, position: { ...node.position, x: 64 }, updatedAt: "2026-01-01T00:00:02.000Z" })) };
        const request = {
            mutationId: "legacy-timestamp-mutation",
            baseRevision: 7,
            operations: [{ type: "patch_node", id: "image", patch: { "position.x": 64, updatedAt: "2026-01-01T00:00:02.000Z" }, before: { "position.x": 0, updatedAt: "2026-01-01T00:00:00.000Z" } }],
        };
        fixture.data.set("yingce:canvas-mutation-journal", JSON.stringify([{ projectId: "canvas", request, baseline, prepared, createdAt: "2026-01-01" }]));
        fixture.remote = {
            ...baseline,
            revision: 8,
            nodes: baseline.nodes.map((node) => ({
                ...node,
                title: "Cloud title",
                updatedAt: "2026-01-01T00:00:01.000Z",
                metadata: replaceRemoteMedia ? { ...node.metadata, storageKey: "resource:new-image", content: "/api/resources/new-image/file" } : node.metadata,
            })),
        };
        fixture.writeHook = async (_id: string, actualRequest: { mutationId: string }) => {
            if (actualRequest.mutationId !== request.mutationId) return;
            fixture.remote = { ...fixture.remote, revision: 9, nodes: fixture.remote.nodes.map((node: CanvasProject["nodes"][number]) => ({ ...node, position: { ...node.position, x: 64 }, updatedAt: prepared.nodes[0].updatedAt })) };
            return { project: fixture.remote };
        };
        useCanvasStore.setState({ projects: [withCdnUrl({ ...prepared, backgroundMode: "grid" })] });
        await sync.initializeRemoteUserDataSession("sync-test-user");

        await sync.saveRemoteUserDataNow("canvas");

        expect(fixture.writes).toHaveLength(2);
        expect(fixture.writes[0]).toEqual(request);
        expect(fixture.writes[1].operations).toEqual([{ type: "set_field", field: "backgroundMode", value: "grid", beforeValue: "dots" }]);
        expect(live().nodes[0]).toMatchObject({ title: "Cloud title", position: { x: 64 }, updatedAt: "2026-01-01T00:00:02.000Z" });
        expect(live().nodes[0].metadata?.content).toBe(replaceRemoteMedia ? "/api/resources/new-image/file" : "/api/resources/image/file");
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal"))).toEqual([]);
        expect(useSyncProgressStore.getState().syncingProjects.canvas.phase).toBe("done");
    });

    test("保存期间继续编辑时，合并云端其他字段，下一轮不会反向覆盖", async () => {
        useCanvasStore.setState({ projects: [withCdnUrl({ ...base(), title: "Renamed" })] });
        fixture.writeHook = async () => {
            if (fixture.writes.length === 1) {
                fixture.remote = { ...fixture.remote, nodes: fixture.remote.nodes.map((node: CanvasProject["nodes"][number]) => ({ ...node, title: "Other writer image title" })) };
            }
        };
        fixture.readHook = () => edit({ backgroundMode: "grid" });

        await sync.saveRemoteUserDataNow("canvas");

        expect(fixture.writes).toHaveLength(2);
        expect(fixture.writes[1].operations).toEqual([{ type: "set_field", field: "backgroundMode", value: "grid", beforeValue: "dots" }]);
        expect(live().nodes[0].title).toBe("Other writer image title");
        expect(fixture.remote.nodes[0].title).toBe("Other writer image title");
        expect(live().nodes[0].metadata?.content).toBe("/api/resources/image/file");
        expect(fixture.remote.backgroundMode).toBe("grid");
    });

    test("保存回读与后续编辑存在真实冲突时，保留请求和本地内容，不覆盖云端", async () => {
        edit({ backgroundMode: "grid" });
        fixture.writeHook = async () => { fixture.remote = { ...fixture.remote, title: "Other writer title" }; };
        fixture.readHook = () => edit({ title: "Local follow-up title" });

        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("冲突");

        expect(fixture.writes).toHaveLength(1);
        expect(fixture.remote.title).toBe("Other writer title");
        expect(live().title).toBe("Local follow-up title");
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal"))[0].request).toEqual(fixture.writes[0]);
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({ phase: "error", errorKind: "conflict", pendingChanges: 1 });
    });

    test("提交成功但回读失败时，下一次仍用原请求恢复", async () => {
        edit({ title: "Renamed" });
        fixture.readHook = () => { throw new Error("Snapshot read failed"); };
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("Snapshot read failed");
        expect(fixture.remote.title).toBe("Renamed");
        const request = structuredClone(fixture.writes[0]);
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal"))[0].request).toEqual(request);

        // The server returns the recorded result for the already committed mutation.
        fixture.writeHook = async () => ({ project: fixture.remote });
        await sync.saveRemoteUserDataNow("canvas");

        expect(fixture.writes).toEqual([request, request]);
        expect(live().title).toBe("Renamed");
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal"))).toEqual([]);
    });

    test("云端合并结果同步到活动编辑器，监听器失败时保留原请求", async () => {
        const initial = withCdnUrl({ ...base(), title: "Renamed" });
        let editor = initial;
        useCanvasStore.setState({ projects: [initial] });
        fixture.writeHook = async () => {
            fixture.remote = { ...fixture.remote, nodes: fixture.remote.nodes.map((node: CanvasProject["nodes"][number]) => ({ ...node, title: "Cloud image title" })) };
        };
        const stop = sync.subscribeAgentCanvasRefresh((project, previous) => {
            expect(previous).toBe(initial);
            editor = mergeAgentCanvasEditor(previous!, project, editor.nodes, editor.connections, editor);
        });
        try {
            await sync.saveRemoteUserDataNow("canvas");
        } finally {
            stop();
        }
        expect(editor.nodes[0].title).toBe("Cloud image title");
        expect(editor.nodes).toEqual(live().nodes);
        expect(fixture.writes).toHaveLength(1);

        edit({ title: "Another rename" });
        const editorError = new Error("Editor projection failed");
        const stopFailing = sync.subscribeAgentCanvasRefresh(() => { throw editorError; });
        fixture.writeHook = async () => {
            fixture.remote = { ...fixture.remote, nodes: fixture.remote.nodes.map((node: CanvasProject["nodes"][number]) => ({ ...node, title: "Next cloud image title" })) };
        };
        try {
            await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toBe(editorError);
        } finally {
            stopFailing();
        }
        expect(JSON.parse(fixture.data.get("yingce:canvas-mutation-journal"))[0].request).toEqual(fixture.writes[1]);
        expect(live().nodes[0].title).toBe("Cloud image title");
    });
});
