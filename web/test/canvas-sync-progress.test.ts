import { afterAll, afterEach, beforeEach, describe, expect, test } from "bun:test";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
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
    "@/lib/canvas/sync-recovery": fileURLToPath(new URL("lib/canvas/sync-recovery.ts", root)),
    "@/lib/canvas/canvas-content": join(dir, "content.ts"),
    "@/lib/canvas/agent-canvas-patch": join(dir, "agent-patch.ts"),
    "@/stores/use-sync-progress-store": join(dir, "progress.ts"),
    "@/lib/canvas/canvas-task-mutation": fileURLToPath(new URL("../src/lib/canvas/canvas-task-mutation.ts", import.meta.url)),
    "./user-data-sync-media": join(dir, "media.ts"),
    "./canvas-mutation-journal": join(dir, "journal.ts"),
    "./canvas-edit-leases": stubPath,
};
function copySource(source: string, name: string) {
    const code = readFileSync(new URL(source, root), "utf8");
    const imports = code.replace(/"(@\/[^\"]+|\.\/user-data-sync-media|\.\/canvas-mutation-journal|\.\/canvas-edit-leases|json-canonicalize|zustand)"/g, (_, specifier: string) => JSON.stringify(paths[specifier] ?? stubPath));
    writeFileSync(join(dir, name), `import { fixtureWindow as window } from ${JSON.stringify(stubPath)};\n` + imports);
}
writeFileSync(
    stubPath,
    `
import { createStore } from ${JSON.stringify(import.meta.resolve("zustand/vanilla"))};
export const fixture = { scope: "sync-test-user", remote: undefined, remotes: new Map(), remoteById: new Map(), writes: [], writeIds: [], writeHook: undefined, writesById: new Map(), postHook: undefined, afterPostHook: undefined, errors: new Map(), receipts: new Map(), reads: 0, readsById: new Map(), remoteAssetsById: new Map(), assetReadErrors: new Map(), assetWriteErrors: new Map(), assetReads: [], assetWrites: [], flushes: 0, beforeFlush: undefined, readHook: undefined, flushError: undefined, storageGetHook: undefined, storageSetHook: undefined, contentHashHook: undefined, blobReadHook: undefined, proofsHook: undefined, resourceUploads: [], deleteProjectHook: undefined, deletedProjects: [], setError: undefined, saveHook: undefined, manualTimers: false, timers: new Map(), nextTimer: 100000, data: new Map(), editVersions: {}, editProofs: [], acknowledgedEdits: [], discardedEdits: [] };
export const fixtureWindow = {
    setTimeout: (callback, delay) => { if (!fixture.manualTimers) return setTimeout(callback, delay); const id = fixture.nextTimer++; fixture.timers.set(id, { callback, delay }); return id; },
    clearTimeout: id => { if (!fixture.timers.delete(id)) clearTimeout(id); },
    addEventListener: () => {},
};
const remoteFor = id => id === "canvas" ? fixture.remote : fixture.remoteById.get(id) ?? fixture.remotes.get(id);
const setRemote = (id, project) => { if (id === "canvas") fixture.remote = project; fixture.remoteById.set(id, project); fixture.remotes.set(id, project); };
export const useCanvasStore = createStore((set, get) => ({ projects: [], openProject: id => get().projects.find(project => project.id === id) ?? null, replaceProjects: projects => set({ projects }), deleteProjects: ids => set(state => ({ projects: state.projects.filter(project => !ids.includes(project.id)) })) }));
export const useAssetStore = createStore((set) => ({ assets: [], replaceAssets: assets => set({ assets }) }));
export const getActiveUserScope = () => fixture.scope;
const storageKey = (scope, key) => scope === "sync-test-user" ? key : scope + "::" + key;
export const localForageStorageForScope = scope => ({
    getItem: async key => { await fixture.storageGetHook?.(scope, key); return fixture.data.get(storageKey(scope, key)) ?? null; },
    setItem: async (key, value) => { await fixture.storageSetHook?.(scope, key, value); await fixture.saveHook?.(key, value); if (fixture.setError) throw fixture.setError; fixture.data.set(storageKey(scope, key), value); },
    removeItem: async key => { fixture.data.delete(storageKey(scope, key)); }
});
let journalTail = Promise.resolve();
export async function withCanvasStorePersistenceLock(scope, operation) {
    const pending = journalTail.catch(() => {}).then(operation);
    journalTail = pending.then(() => {}, () => {});
    return pending;
}
export async function flushCanvasStorePersistence() { fixture.flushes++; const hook = fixture.beforeFlush; fixture.beforeFlush = undefined; await hook?.(); if (fixture.flushError) throw fixture.flushError; }
export function restoreCanvasProjectDraft(scope, project, baseline) {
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
export const http = { get: unexpected, post: async (url, body) => { if (url !== "/resources") return unexpected(); fixture.resourceUploads.push({ scope: fixture.scope, body }); return { resource: { id: "uploaded-image", kind: "image" } }; }, put: unexpected, patch: unexpected, delete: unexpected };
export async function applyRemoteCanvasOperations(id, request) {
    fixture.writes.push(structuredClone(request));
    fixture.writeIds.push(id);
    const hookResponse = await fixture.writeHook?.(id, request);
    if (hookResponse) return hookResponse;
    const writes = fixture.writesById.get(id) ?? [];
    writes.push(structuredClone(request)); fixture.writesById.set(id, writes);
    await fixture.postHook?.(id, request, writes.length);
    const error = fixture.errors.get(id + ":" + writes.length);
    if (error) throw error;
    const key = id + ":" + request.mutationId;
    const { editProofs, ...durableRequest } = request;
    const digest = JSON.stringify(durableRequest);
    const receipt = fixture.receipts.get(key);
    if (receipt) {
        if (receipt.digest !== digest) throw new ApiError("mutation ID reused", { status: 409, reason: "canvas_mutation_id_reused" });
        return structuredClone(receipt.response);
    }
    // Model server transaction/receipt boundaries, not the client fence helper.
    let project = structuredClone(remoteFor(id));
    const conflict = () => { throw new ApiError("field conflict", { status: 409, reason: "canvas_field_conflict" }); };
    const equal = (a, b) => JSON.stringify(a ?? null) === JSON.stringify(b ?? null);
    const getPath = (node, path) => path.split(".").reduce((value, key) => value?.[key], node);
    const putPath = (node, path, value) => { const keys = path.split("."); const last = keys.pop(); let target = node; for (const key of keys) target = target[key] ??= {}; target[last] = value; };
    for (const operation of request.operations) {
        if (operation.type === "create_canvas") {
            if (project || operation.id !== id) conflict();
            project = { id, revision: 0, createdAt: "2026-01-01", nodes: [], connections: [], ...operation.patch };
        } else if (operation.type === "create_node") {
            if (!project || project.nodes.some(node => node.id === operation.node.id)) conflict();
            project.nodes.push(structuredClone(operation.node));
        } else if (operation.type === "set_field") {
            if (!equal(project[operation.field], operation.beforeValue)) conflict();
            project[operation.field] = operation.value;
        } else if (operation.type === "patch_node") {
            const node = project.nodes.find(node => node.id === operation.id);
            if (!node) conflict();
            const mergeTime = Object.hasOwn(operation.patch, "metadata.taskUpdatedAt") && !Object.hasOwn(operation.patch, "metadata.taskId") && !Object.hasOwn(operation.patch, "metadata") && typeof operation.before?.["metadata.taskId"] === "string" && operation.before["metadata.taskId"] === node.metadata?.taskId;
            for (const [path, before] of Object.entries(operation.before ?? {})) {
                if (path === "metadata.taskUpdatedAt" && mergeTime) continue;
                if (!equal(getPath(node, path), before) && !(mergeTime && path !== "metadata.taskId" && Object.hasOwn(operation.patch, path) && equal(getPath(node, path), operation.patch[path]))) conflict();
            }
            for (const [path, value] of Object.entries(operation.patch)) {
                if (mergeTime && path === "metadata.taskUpdatedAt" && Date.parse(node.metadata?.taskUpdatedAt) > Date.parse(value)) continue;
                putPath(node, path, value);
            }
        } else throw new Error("unexpected operation");
    }
    project.revision++;
    const response = { project };
    setRemote(id, project);
    fixture.receipts.set(key, { digest, response: structuredClone(response) });
    await fixture.afterPostHook?.(id, request, writes.length);
    return response;
}
export async function getRemoteCanvasProject(id) { fixture.reads++; fixture.readsById.set(id, (fixture.readsById.get(id) ?? 0) + 1); const hook = fixture.readHook; fixture.readHook = undefined; await hook?.(id); return { project: structuredClone(remoteFor(id)) }; }
export async function getRemoteAsset(id) { fixture.assetReads.push(id); if (fixture.assetReadErrors.has(id)) throw fixture.assetReadErrors.get(id); return { asset: structuredClone(fixture.remoteAssetsById.get(id)) }; }
export async function getRemoteAssetsByIds(ids) { fixture.assetReads.push(...ids); return { assets: ids.map(id => structuredClone(fixture.remoteAssetsById.get(id))).filter(Boolean) }; }
export async function upsertRemoteAsset(asset) { fixture.assetWrites.push(structuredClone(asset)); if (fixture.assetWriteErrors.has(asset.id)) throw fixture.assetWriteErrors.get(asset.id); fixture.remoteAssetsById.set(asset.id, structuredClone(asset)); }
export const assetForRemoteSync = asset => asset;
export async function getRemoteUserDataSnapshot() {
    const projects = new Map();
    for (const project of [fixture.remote, ...fixture.remoteById.values(), ...fixture.remotes.values()]) if (project) projects.set(project.id, project);
    return { projects: structuredClone([...projects.values()]), assets: structuredClone([...fixture.remoteAssetsById.values()]) };
}
export const parseAssetRecordList = assets => assets;
export const deleteRemoteAssets = unexpected, listRemoteAssetsPage = unexpected;
export async function deleteRemoteCanvasProject(id) { fixture.deletedProjects.push({ scope: fixture.scope, id }); await fixture.deleteProjectHook?.(id); }
export const getImageBlob = async key => fixture.blobReadHook ? fixture.blobReadHook(key) : unexpected(), getMediaBlob = getImageBlob, rebaseAssetSnapshot = ({ document }) => document, canvasNodeToAsset = unexpected;
export const canvasEditLeases = {
    reset() {},
    session: () => "test-session",
    versions: () => ({ ...fixture.editVersions }),
    proofs: async (_id, nodeIds) => { await fixture.proofsHook?.(); return fixture.editProofs.filter(proof => nodeIds.has(proof.nodeId)).map(proof => ({ ...proof })); },
    acknowledged: (id, versions) => fixture.acknowledgedEdits.push({ id, versions: { ...versions } }),
    discardLocalDraft: (id, versions) => fixture.discardedEdits.push({ id, versions: { ...versions } }),
};
export const useCanvasHistoryStore = {};
`,
);
copySource("services/api/resources.ts", "resources.ts");
copySource("services/user-data-sync-media.ts", "media.ts");
copySource("lib/canvas/canvas-content.ts", "content-implementation.ts");
writeFileSync(join(dir, "content.ts"), `
export * from "./content-implementation.ts";
import { canvasContentHash as hash } from "./content-implementation.ts";
import { fixture } from ${JSON.stringify(stubPath)};
export async function canvasContentHash(project) {
    await fixture.contentHashHook?.(project);
    return hash(project);
}
`);
copySource("lib/canvas/agent-canvas-patch.ts", "agent-patch.ts");
copySource("stores/use-sync-progress-store.ts", "progress.ts");
copySource("services/canvas-mutation-journal.ts", "journal.ts");
copySource("services/user-data-sync.ts", "sync.ts");
const sync: typeof import("@/services/user-data-sync") = await import(join(dir, "sync.ts"));
const { mergeAgentCanvasEditor }: typeof import("@/lib/canvas/agent-canvas-patch") = await import(join(dir, "agent-patch.ts"));
const { useSyncProgressStore }: typeof import("@/stores/use-sync-progress-store") = await import(join(dir, "progress.ts"));
const { fixture, useCanvasStore, useAssetStore, ApiError } = await import(stubPath);
const { canvasContentHash } = await import(join(dir, "content.ts"));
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
const journalKey = "yingce:canvas-mutation-journal";
const journal = () => JSON.parse(fixture.data.get(journalKey) ?? "[]");
function deferred() {
    let resolve!: () => void;
    const promise = new Promise<void>((done) => {
        resolve = done;
    });
    return { promise, resolve };
}
function taskProject(taskId = "task-1", taskUpdatedAt = "2026-01-01T00:00:00Z", prompt = "Original prompt"): CanvasProject {
    const project = base();
    return { ...project, nodes: project.nodes.map((node) => ({ ...node, metadata: { ...node.metadata, taskId, taskUpdatedAt, prompt } })) };
}
function oldTaskEntry() {
    const baseline = taskProject();
    const prepared = { ...taskProject("task-1", "2026-01-01T00:00:01Z", "Local prompt"), title: "Local title" };
    return {
        projectId: "canvas",
        baseline,
        prepared,
        createdAt: "2026-01-01",
        request: {
            mutationId: "old-task-mutation",
            baseRevision: 7,
            operations: [
                { type: "set_field", field: "title", beforeValue: "Canvas", value: "Local title" },
                { type: "patch_node", id: "image", patch: { "metadata.taskUpdatedAt": "2026-01-01T00:00:01Z", "metadata.prompt": "Local prompt" }, before: { "metadata.taskUpdatedAt": "2026-01-01T00:00:00Z", "metadata.prompt": "Original prompt" } },
            ],
        },
    };
}
async function restoreJournal(entries: ReturnType<typeof oldTaskEntry>[], projects = entries.map((entry) => entry.prepared)) {
    sync.resetRemoteUserDataSync();
    fixture.data.set(journalKey, JSON.stringify(entries));
    useCanvasStore.setState({ projects });
    await markConfirmedFixtureSnapshots();
    await sync.initializeRemoteUserDataSession("sync-test-user");
}
async function markConfirmedFixtureSnapshots() {
    // Only snapshots identical to our server fixture are acknowledged. Pending
    // journal projections must retain their older baseline and dirty contents.
    for (const project of useCanvasStore.getState().projects) {
        const remote = project.id === "canvas" ? fixture.remote : fixture.remoteById.get(project.id) ?? fixture.remotes.get(project.id);
        if (remote && (await canvasContentHash(project)) === (await canvasContentHash(remote))) {
            project.remoteContentHash = await canvasContentHash(remote);
        }
    }
}
async function reloadSession() {
    sync.resetRemoteUserDataSync();
    await markConfirmedFixtureSnapshots();
    await sync.initializeRemoteUserDataSession("sync-test-user");
}
function expectFencedRetry(original: ReturnType<typeof oldTaskEntry>["request"], replacement: typeof original) {
    expect(replacement.mutationId).not.toBe(original.mutationId);
    const expected = structuredClone(original);
    expected.mutationId = replacement.mutationId;
    Object.assign(expected.operations[1]!.before!, { "metadata.taskId": "task-1" });
    expect(replacement).toEqual(expected);
}
beforeEach(async () => {
    sync.resetRemoteUserDataSync();
    fixture.scope = "sync-test-user";
    fixture.remote = base();
    fixture.remotes.clear();
    fixture.data.clear();
    fixture.remoteById.clear();
    fixture.writesById.clear();
    fixture.readsById.clear();
    fixture.receipts.clear();
    fixture.errors.clear();
    fixture.remoteAssetsById.clear();
    fixture.assetReadErrors.clear();
    fixture.assetWriteErrors.clear();
    fixture.assetReads = [];
    fixture.assetWrites = [];
    useAssetStore.setState({ assets: [] });
    fixture.scope = "sync-test-user";
    fixture.manualTimers = false;
    fixture.timers.clear();
    fixture.postHook = fixture.afterPostHook = fixture.setError = fixture.saveHook = undefined;
    fixture.writes = [];
    fixture.writeIds = [];
    fixture.reads = fixture.flushes = 0;
    fixture.beforeFlush = fixture.readHook = fixture.flushError = fixture.writeHook = undefined;
    fixture.storageGetHook = fixture.storageSetHook = undefined;
    fixture.contentHashHook = undefined;
    fixture.blobReadHook = fixture.deleteProjectHook = undefined;
    fixture.proofsHook = undefined;
    fixture.resourceUploads = [];
    fixture.deletedProjects = [];
    fixture.editVersions = {};
    fixture.editProofs = [];
    fixture.acknowledgedEdits = [];
    fixture.discardedEdits = [];
    useCanvasStore.setState({ projects: [base()] });
    await markConfirmedFixtureSnapshots();
    await sync.initializeRemoteUserDataSession("sync-test-user");
});
afterEach(() => sync.resetRemoteUserDataSync());
afterAll(() => {
    if (!resolve(dir).startsWith(resolve(tmpdir()) + sep)) throw new Error("unexpected fixture directory");
    rmSync(dir, { recursive: true, force: true });
});

describe("定向保存与旧 journal 的真实同步集成", () => {
    test("素材上传失败只暂停引用它的画布，其他画布仍保存完成", async () => {
        fixture.manualTimers = true;
        const asset = { id: "asset", kind: "text", title: "Asset", data: { content: "Original" }, metadata: {}, createdAt: "2026-01-01", updatedAt: "2026-01-01" };
        fixture.remoteAssetsById.set(asset.id, asset);
        useAssetStore.setState({ assets: [asset] });
        const b = { ...base(), id: "canvas-b", nodes: [], title: "B" };
        fixture.remoteById.set(b.id, structuredClone(b));
        useCanvasStore.setState({ projects: [base(), b] });
        await reloadSession();
        useAssetStore.setState({ assets: [{ ...asset, title: "Edited asset" }] });
        useCanvasStore.setState({
            projects: [
                { ...base(), title: "A edit" },
                { ...b, title: "B edit" },
            ],
        });
        fixture.assetWriteErrors.set(asset.id, new ApiError("upload unavailable", { status: 503, retryable: true }));
        await expect(sync.saveRemoteUserDataNow()).rejects.toThrow("upload unavailable");
        expect(fixture.remoteById.get(b.id).title).toBe("B edit");
        expect(fixture.writesById.has("canvas")).toBe(false);
        expect(useSyncProgressStore.getState().syncingProjects.canvas.phase).toBe("pending");
        expect(useSyncProgressStore.getState().syncingProjects[b.id].phase).toBe("done");
        fixture.assetWriteErrors.clear();
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.remote.title).toBe("A edit");
    });

    test("素材版本冲突自动备份并采用云端素材，不再永久阻止画布保存", async () => {
        fixture.manualTimers = true;
        const asset = { id: "asset", kind: "text", title: "Original", data: { content: "Original" }, metadata: {}, createdAt: "2026-01-01", updatedAt: "2026-01-01" };
        useAssetStore.setState({ assets: [asset] });
        fixture.remoteAssetsById.set(asset.id, { ...asset, title: "Cloud title", updatedAt: "2026-01-02" });
        await reloadSession();
        useAssetStore.setState({ assets: [{ ...asset, title: "Local title" }] });
        edit({ title: "Canvas edit" });
        await sync.saveRemoteUserDataNow("canvas");
        expect(useAssetStore.getState().assets[0].title).toBe("Cloud title");
        expect(fixture.remote.title).toBe("Canvas edit");
        expect([...fixture.data.keys()].some((key) => key.startsWith("yingce:canvas-recovery:asset:asset:"))).toBe(true);
    });

    test("本地保存失败时 Agent 可读取已确认云端快照继续，未保存编辑仍保留", async () => {
        fixture.manualTimers = true;
        edit({ title: "Local unsaved" });
        fixture.setError = new Error("IndexedDB unavailable");
        const result = await sync.prepareCanvasForCloudAction("canvas");
        expect(result.source).toBe("cloud");
        if (result.source === "cloud") expect(result.project.title).toBe("Canvas");
        expect(live().title).toBe("Local unsaved");
        expect(fixture.writes).toHaveLength(0);
    });

    test.each([{ status: 400 }, { status: 422 }, { status: 409, reason: "canvas_mutation_id_reused" }])("旧后端和未细分明确拒绝也能自动采用云端：%j", async (options) => {
        fixture.manualTimers = true;
        edit({ title: "Rejected local edit" });
        fixture.errors.set("canvas:1", new ApiError("rejected", options));
        await sync.saveRemoteUserDataNow("canvas");
        expect(live().title).toBe("Canvas");
        expect(journal()).toEqual([]);
        expect(fixture.writes).toHaveLength(1);
    });

    test("旧账号读取卡住时新账号不等待旧队列，晚响应不能覆盖新编辑", async () => {
        fixture.manualTimers = true;
        const entered = deferred();
        const release = deferred();
        fixture.readHook = async () => {
            entered.resolve();
            await release.promise;
        };
        const loading = sync.loadCanvasProjectForEditing("canvas").catch((error: unknown) => error);
        await entered.promise;
        sync.resetRemoteUserDataSync();
        fixture.scope = "new-account";
        await sync.withRemoteUserDataSyncExclusive(async () => {
            edit({ title: "New account edit" });
        });
        expect(live().title).toBe("New account edit");
        release.resolve();
        expect(await loading).toBeInstanceOf(Error);
        expect(live().title).toBe("New account edit");
    });

    test("同一画布重复保存只提交一个事务，不重复堆积请求", async () => {
        fixture.manualTimers = true;
        edit({ title: "Single flight" });
        const entered = deferred();
        const release = deferred();
        fixture.postHook = async () => {
            entered.resolve();
            await release.promise;
        };
        const first = sync.saveRemoteUserDataNow("canvas");
        await entered.promise;
        const second = sync.saveRemoteUserDataNow("canvas");
        release.resolve();
        await Promise.all([first, second]);
        expect(fixture.writes).toHaveLength(1);
        expect(fixture.remote.title).toBe("Single flight");
    });
    test("媒体绑定拒绝后备份草稿和旧请求，自动采用云端且下一次编辑可保存", async () => {
        fixture.manualTimers = true;
        delete fixture.remote.nodes[0].metadata.assetId;
        edit({ title: "Local draft" });
        fixture.errors.set("canvas:1", new ApiError("media pending", { status: 400, reason: "canvas_media_assets_pending" }));
        await sync.saveRemoteUserDataNow("canvas");
        expect(live().title).toBe("Canvas");
        expect(journal()).toEqual([]);
        const backups = [...fixture.data.entries()].filter(([key]) => key.startsWith("yingce:canvas-recovery:canvas:"));
        expect(backups).toHaveLength(1);
        const backup = JSON.parse(backups[0][1]);
        expect(backup.project.title).toBe("Local draft");
        expect(backup.journal[0].request.mutationId).toBe(fixture.writes[0].mutationId);
        expect(useSyncProgressStore.getState().syncingProjects.canvas.phase).toBe("done");
        edit({ title: "Next edit" });
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.remote.title).toBe("Next edit");
        expect(fixture.writes[1].mutationId).not.toBe(fixture.writes[0].mutationId);
    });

    test("云端恢复落盘期间的新编辑继续保存，不被旧恢复结果覆盖", async () => {
        fixture.manualTimers = true;
        delete fixture.remote.nodes[0].metadata.assetId;
        edit({ title: "Rejected draft" });
        fixture.errors.set("canvas:1", new ApiError("conflict", { status: 409, reason: "canvas_field_conflict" }));
        fixture.beforeFlush = () => edit({ title: "Typed during recovery" });
        await sync.saveRemoteUserDataNow("canvas");
        expect(live().title).toBe("Typed during recovery");
        expect(fixture.remote.title).toBe("Typed during recovery");
        expect(journal()).toEqual([]);
    });

    test("云端恢复备份期间切换账号不覆盖新账号画布", async () => {
        fixture.manualTimers = true;
        delete fixture.remote.nodes[0].metadata.assetId;
        edit({ title: "Old account draft" });
        fixture.errors.set("canvas:1", new ApiError("conflict", { status: 409, reason: "canvas_field_conflict" }));
        fixture.saveHook = (key: string) => {
            if (!key.startsWith("yingce:canvas-recovery:")) return;
            sync.resetRemoteUserDataSync();
            fixture.scope = "another-account";
            edit({ title: "New account canvas" });
        };
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("账号已切换");
        expect(live().title).toBe("New account canvas");
        expect(fixture.remote.title).toBe("Canvas");
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toBeUndefined();
    });

    test("冲突恢复备份不可落盘时内存保留可导出草稿，仍可采用云端继续", async () => {
        fixture.manualTimers = true;
        delete fixture.remote.nodes[0].metadata.assetId;
        edit({ title: "Local draft" });
        fixture.errors.set("canvas:1", new ApiError("conflict", { status: 409, reason: "canvas_field_conflict" }));
        fixture.saveHook = (key: string) => {
            if (key.startsWith("yingce:canvas-recovery:")) throw new Error("backup unavailable");
        };
        await sync.saveRemoteUserDataNow("canvas");
        expect(live().title).toBe("Canvas");
        expect(journal()).toEqual([]);
        const exported = sync.canvasRecoveryExport("canvas");
        expect(Object.values(exported.recoveryCopies).some((copy: any) => copy.project?.title === "Local draft")).toBe(true);
        expect(fixture.remote.title).toBe("Canvas");
    });
    test("旧空缓存打开更新的云端画布不能转成删除节点操作", async () => {
        fixture.manualTimers = true;
        const cached = { ...base(), nodes: [], revision: 7 };
        useCanvasStore.setState({ projects: [cached] });
        await reloadSession();
        fixture.remote = { ...base(), revision: 8 };
        delete fixture.remote.nodes[0].metadata.assetId;
        let displayed: CanvasProject | undefined;
        await sync.loadCanvasProjectForEditing("canvas", {
            onLoad: (project) => {
                displayed = project;
            },
        });
        expect(displayed?.nodes.map((node) => node.id)).toEqual(["image"]);
        expect(live().nodes.map((node) => node.id)).toEqual(["image"]);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toHaveLength(0);
        expect(fixture.remote.nodes).toHaveLength(1);
        const recovery = JSON.parse(fixture.data.get("yingce:canvas-unverified-recovery:canvas"));
        expect(recovery.at(-1).project.nodes).toEqual([]);
    });

    test("打开期间的标题修改与云端新增节点三方合并，只提交真实标题修改", async () => {
        fixture.manualTimers = true;
        const cached = { ...base(), nodes: [], revision: 7 };
        useCanvasStore.setState({ projects: [cached] });
        await reloadSession();
        fixture.remote = { ...base(), revision: 8 };
        delete fixture.remote.nodes[0].metadata.assetId;
        edit({ title: "Local title" });
        const displayed = await sync.loadCanvasProjectForEditing("canvas");
        expect(displayed?.title).toBe("Local title");
        expect(displayed?.nodes.map((node) => node.id)).toEqual(["image"]);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toHaveLength(1);
        expect(fixture.writes[0].operations).toEqual([{ type: "set_field", field: "title", beforeValue: "Canvas", value: "Local title" }]);
        expect(fixture.remote.nodes).toHaveLength(1);
    });

    test("已落盘的明确删除意图仍保留，但不会删除其他设备新增的节点", async () => {
        fixture.manualTimers = true;
        const baseline = base();
        delete baseline.nodes[0]!.metadata!.assetId;
        const prepared = { ...baseline, nodes: [] };
        const request = { mutationId: "explicit-delete", baseRevision: 7, operations: [{ type: "remove_node", id: "image", expected: baseline.nodes[0] }] };
        sync.resetRemoteUserDataSync();
        fixture.data.set(journalKey, JSON.stringify([{ projectId: "canvas", baseline, prepared, request, createdAt: "2026-01-01" }]));
        useCanvasStore.setState({ projects: [prepared] });
        await sync.initializeRemoteUserDataSession("sync-test-user");
        fixture.remote = { ...baseline, revision: 8, nodes: [...baseline.nodes, { ...baseline.nodes[0], id: "remote-new" }] };
        const loaded = await sync.loadCanvasProjectForEditing("canvas");
        expect(loaded?.nodes.map((node) => node.id)).toEqual(["remote-new"]);
        expect(journal()[0].request).toEqual(request);
        expect(fixture.writes).toHaveLength(0);
    });

    test("旧缓存恢复副本写入失败时不覆盖本地、不向云端发送删除请求", async () => {
        fixture.manualTimers = true;
        useCanvasStore.setState({ projects: [{ ...base(), nodes: [] }] });
        await reloadSession();
        fixture.remote = { ...base(), revision: 8 };
        delete fixture.remote.nodes[0].metadata.assetId;
        fixture.setError = new Error("recovery write failed");
        await sync.loadCanvasProjectForEditing("canvas");
        expect(live().nodes).toHaveLength(1);
        expect(Object.values(sync.canvasRecoveryExport("canvas").recoveryCopies).some((copy: any) => copy.project?.nodes?.length === 0)).toBe(true);
        expect(useSyncProgressStore.getState().syncingProjects.canvas.localPhase).toBe("error");
        expect(fixture.remote.nodes).toHaveLength(1);
        expect(fixture.writes).toHaveLength(0);
    });

    test("本地与云端修改同一标题时备份草稿并自动采用云端", async () => {
        fixture.manualTimers = true;
        edit({ title: "Local title" });
        fixture.remote = { ...base(), revision: 8, title: "Remote title" };
        delete fixture.remote.nodes[0].metadata.assetId;
        await sync.loadCanvasProjectForEditing("canvas");
        expect(live().title).toBe("Remote title");
        expect(fixture.remote.title).toBe("Remote title");
        expect(fixture.writes).toHaveLength(0);
    });

    test("A 全局后台 409 失败不复用给已排队 B，B 自己的新编辑必须提交", async () => {
        const entry = oldTaskEntry();
        const b = { ...base(), id: "canvas-b", title: "B" };
        fixture.remote = taskProject("rebound-task", "2026-01-01T00:00:02Z");
        fixture.remoteById.set(b.id, structuredClone(b));
        await restoreJournal([entry], [entry.prepared, b]);
        const entered = deferred();
        const release = deferred();
        fixture.postHook = async (id: string) => {
            if (id === "canvas") {
                entered.resolve();
                await release.promise;
            }
        };
        const background = sync.saveRemoteUserDataNow().then(
            () => undefined,
            (error: unknown) => error,
        );
        await entered.promise;
        useCanvasStore.setState({ projects: [entry.prepared, { ...b, title: "B own edit" }] });
        const foreground = sync.saveRemoteUserDataNow(b.id);
        release.resolve();
        expect(await background).toBeUndefined();
        await foreground;
        expect(fixture.writesById.get(b.id)).toHaveLength(1);
        expect(fixture.writesById.get(b.id)[0].operations).toContainEqual({ type: "set_field", field: "title", beforeValue: "B", value: "B own edit" });
        expect(fixture.remoteById.get(b.id).title).toBe("B own edit");
        expect(fixture.writesById.get("canvas")).toHaveLength(2);
        expect(journal()).toEqual([]);
        expect(useSyncProgressStore.getState().syncingProjects[b.id]).toMatchObject({ phase: "done", pendingChanges: 0 });
        expect(useSyncProgressStore.getState().syncingProjects.canvas.phase).toBe("done");
    });

    test("A 旧冲突后台在途时，revision0 且无 remote 的新建 B 仍能 scoped create_canvas 成功", async () => {
        const entry = oldTaskEntry();
        fixture.remote = taskProject("rebound-task", "2026-01-01T00:00:02Z");
        await restoreJournal([entry]);
        const entered = deferred();
        const release = deferred();
        fixture.postHook = async (id: string) => {
            if (id === "canvas") {
                entered.resolve();
                await release.promise;
            }
        };
        const background = sync.saveRemoteUserDataNow().then(
            () => undefined,
            (error: unknown) => error,
        );
        await entered.promise;
        // Insert only after session initialization: B has no acknowledged or remote baseline.
        const b = { ...base(), id: "new-canvas-b", revision: 0, title: "Brand new B" };
        useCanvasStore.setState({ projects: [entry.prepared, b] });
        expect(fixture.remoteById.has(b.id)).toBe(false);
        expect(useCanvasStore.getState().openProject(b.id).revision).toBe(0);
        const creating = sync.saveRemoteUserDataNow(b.id);
        release.resolve();
        expect(await background).toBeUndefined();
        await creating;
        const writes = fixture.writesById.get(b.id);
        expect(writes).toHaveLength(1);
        expect(writes[0].baseRevision).toBeUndefined();
        expect(writes[0].operations.map((operation: { type: string }) => operation.type)).toEqual(["create_canvas", "create_node"]);
        expect(writes[0].operations[0]).toMatchObject({ type: "create_canvas", id: b.id, patch: { title: b.title } });
        expect(writes[0].operations[1]).toEqual({ type: "create_node", node: b.nodes[0] });
        expect(fixture.remoteById.get(b.id)).toMatchObject({ id: b.id, title: b.title, revision: 1, nodes: b.nodes });
        expect(useCanvasStore.getState().openProject(b.id)).toMatchObject({ id: b.id, title: b.title, revision: 1 });
        expect(fixture.readsById.get(b.id)).toBe(1);
        expect(fixture.writesById.get("canvas")).toHaveLength(2);
        expect(journal()).toEqual([]);
        expect(useSyncProgressStore.getState().syncingProjects[b.id]).toMatchObject({ phase: "done", pendingChanges: 0, cloudRevision: 1 });
        expect(useSyncProgressStore.getState().syncingProjects.canvas.phase).toBe("done");
    });

    test("单独保存 B 不读取、不提交或重写 A pending entry", async () => {
        const entry = oldTaskEntry();
        const b = { ...base(), id: "canvas-b" };
        fixture.remoteById.set(b.id, structuredClone(b));
        await restoreJournal([entry], [entry.prepared, b]);
        useCanvasStore.setState({ projects: [entry.prepared, { ...b, title: "B edit" }] });
        await sync.saveRemoteUserDataNow(b.id);
        expect(fixture.writesById.has("canvas")).toBe(false);
        expect(fixture.readsById.has("canvas")).toBe(false);
        expect(journal()).toEqual([entry]);
    });

    test("B 定向保存忙时 A 的新编辑会另排全局自动保存，不被 scoped drain 消费", async () => {
        const b = { ...base(), id: "canvas-b" };
        fixture.remoteById.set(b.id, structuredClone(b));
        useCanvasStore.setState({ projects: [base(), b] });
        await reloadSession();
        fixture.manualTimers = true;
        useCanvasStore.setState({ projects: [base(), { ...b, title: "B edit" }] });
        const entered = deferred();
        const release = deferred();
        fixture.postHook = async (id: string) => {
            if (id === b.id) {
                entered.resolve();
                await release.promise;
            }
        };
        const saving = sync.saveRemoteUserDataNow(b.id);
        await entered.promise;
        // Model a consumed background timer: only the edit during B can re-arm it.
        fixture.timers.clear();
        useCanvasStore.setState({ projects: [{ ...base(), title: "A while B saving" }, useCanvasStore.getState().openProject(b.id)] });
        release.resolve();
        await saving;
        expect(fixture.writesById.has("canvas")).toBe(false);
        expect(fixture.writesById.get(b.id)).toHaveLength(1);
        expect(fixture.timers.size).toBe(1);
        const [timerId, timer] = [...fixture.timers][0];
        expect(timer.delay).toBe(1200);
        fixture.timers.delete(timerId);
        const autoPosted = deferred();
        fixture.postHook = (id: string) => {
            if (id === "canvas") autoPosted.resolve();
        };
        timer.callback();
        await autoPosted.promise;
        await sync.withRemoteUserDataSyncExclusive(async () => {});
        expect(fixture.writesById.get("canvas")).toHaveLength(1);
        expect(fixture.remote.title).toBe("A while B saving");
        expect(useSyncProgressStore.getState().syncingProjects.canvas.phase).toBe("done");
    });

    test("B 定向保存不继承 A 正在进行的 load 失败", async () => {
        const b = { ...base(), id: "canvas-b" };
        fixture.remoteById.set(b.id, structuredClone(b));
        useCanvasStore.setState({ projects: [base(), b] });
        await reloadSession();
        useCanvasStore.setState({ projects: [base(), { ...b, title: "B edit" }] });
        const entered = deferred();
        const release = deferred();
        fixture.readHook = async () => {
            entered.resolve();
            await release.promise;
            throw new Error("A load failed");
        };
        const loading = sync.loadCanvasProjectForEditing("canvas").then(
            () => undefined,
            (error: unknown) => error,
        );
        await entered.promise;
        const saving = sync.saveRemoteUserDataNow(b.id);
        release.resolve();
        expect(await loading).toMatchObject({ message: "A load failed" });
        await saving;
        expect(fixture.writesById.get(b.id)).toHaveLength(1);
        expect(fixture.remoteById.get(b.id).title).toBe("B edit");
        expect(useSyncProgressStore.getState().syncingProjects[b.id].phase).toBe("done");
    });

    test("B 仅同步 dirty 且引用或 own 的 assets，不碰 A 或无关素材", async () => {
        const b = { ...base(), id: "canvas-b" };
        fixture.remoteById.set(b.id, structuredClone(b));
        const assets = [
            { id: "asset", metadata: {}, title: "Referenced" },
            { id: "owned", metadata: { canvasId: b.id }, title: "Owned" },
            { id: "clean-owned", metadata: { canvasId: b.id }, title: "Clean owned" },
            { id: "a-only", metadata: { canvasId: "canvas" }, title: "A only" },
            { id: "unrelated", metadata: {}, title: "Unrelated" },
        ].map((asset) => ({ ...asset, kind: "text", data: { content: "Original" }, createdAt: "2026-01-01", updatedAt: "2026-01-01" }));
        for (const asset of assets) fixture.remoteAssetsById.set(asset.id, structuredClone(asset));
        useAssetStore.setState({ assets });
        useCanvasStore.setState({ projects: [base(), b] });
        await reloadSession();
        useAssetStore.setState({ assets: assets.map((asset) => (asset.id === "clean-owned" ? asset : { ...asset, title: asset.title + " edited" })) });
        useCanvasStore.setState({ projects: [base(), { ...b, title: "B edit" }] });
        await sync.saveRemoteUserDataNow(b.id);
        expect(fixture.assetReads).toEqual(["asset", "owned"]);
        expect(fixture.assetWrites.map((asset: { id: string }) => asset.id)).toEqual(["asset", "owned"]);
        expect(fixture.writesById.has("canvas")).toBe(false);
        expect(fixture.writesById.get(b.id)).toHaveLength(1);
    });

    test("assets-only [] 保存 dirty asset，但即使有 dirty canvas 与 pending journal 也不 POST 画布", async () => {
        const entry = oldTaskEntry();
        const asset = { id: "library", kind: "text", title: "Library asset", data: { content: "Original" }, metadata: {}, createdAt: "2026-01-01", updatedAt: "2026-01-01" };
        fixture.remoteAssetsById.set(asset.id, structuredClone(asset));
        useAssetStore.setState({ assets: [asset] });
        await restoreJournal([entry]);
        useAssetStore.setState({ assets: [{ ...asset, title: "Edited asset" }] });
        await sync.saveRemoteUserDataNow([]);
        expect(fixture.assetWrites).toHaveLength(1);
        expect(fixture.assetWrites[0].title).toBe("Edited asset");
        expect(fixture.writes).toHaveLength(0);
        expect(fixture.reads).toBe(0);
        expect(journal()).toEqual([entry]);
    });

    test("旧无 fence timestamp journal 409 后先持久化新 ID 与 fence，业务 before 原封不动", async () => {
        const entry = oldTaskEntry();
        fixture.remote = taskProject("task-1", "2026-01-01T00:00:02Z");
        await restoreJournal([entry]);
        fixture.postHook = (_id: string, request: unknown) => {
            expect(journal()[0].request).toEqual(request);
        };
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toHaveLength(2);
        expectFencedRetry(entry.request, fixture.writes[1]);
        expect(fixture.remote.title).toBe("Local title");
        expect(fixture.remote.nodes[0].metadata).toMatchObject({ taskId: "task-1", taskUpdatedAt: "2026-01-01T00:00:02Z", prompt: "Local prompt" });
        expect(fixture.receipts.size).toBe(1);
        expect(journal()).toEqual([]);
    });

    test("同 task 业务字段已精确收敛时仍保留旧 before，补 fence 后完成旧 journal", async () => {
        const entry = oldTaskEntry();
        fixture.remote = taskProject("task-1", "2026-01-01T00:00:02Z", "Local prompt");
        await restoreJournal([entry]);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toHaveLength(2);
        expectFencedRetry(entry.request, fixture.writes[1]);
        expect(fixture.writes[1].operations[1].before["metadata.prompt"]).toBe("Original prompt");
        expect(fixture.remote.nodes[0].metadata.prompt).toBe("Local prompt");
        expect(journal()).toEqual([]);
    });

    test("journal 自身 task 换绑时不补 fence，也不换 ID 重试", async () => {
        const entry = oldTaskEntry();
        entry.prepared.nodes[0]!.metadata!.taskId = "new-task";
        Object.assign(entry.request.operations[1]!.patch!, { "metadata.taskId": "new-task" });
        Object.assign(entry.request.operations[1]!.before!, { "metadata.taskId": "task-1" });
        fixture.remote = taskProject("task-1", "2026-01-01T00:00:02Z");
        const originalRemote = structuredClone(fixture.remote);
        await restoreJournal([entry]);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toEqual([entry.request]);
        expect(journal()).toEqual([]);
        expect(fixture.remote).toEqual(originalRemote);
        expect(fixture.receipts.size).toBe(0);
    });

    test("补 fence 第二 POST 已提交但响应 unknown，reload 后按 exact same ID/body receipt 重放", async () => {
        const entry = oldTaskEntry();
        fixture.remote = taskProject("task-1", "2026-01-01T00:00:02Z");
        await restoreJournal([entry]);
        fixture.afterPostHook = (_id: string, _request: unknown, ordinal: number) => {
            if (ordinal === 2) throw new Error("response lost");
        };
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("response lost");
        const retry = structuredClone(fixture.writes[1]);
        expectFencedRetry(entry.request, retry);
        expect(journal()[0].request).toEqual(retry);
        const revision = fixture.remote.revision;
        fixture.afterPostHook = undefined;
        await reloadSession();
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toHaveLength(3);
        expect(fixture.writes[2]).toEqual(retry);
        expect(fixture.remote.revision).toBe(revision);
        expect(fixture.receipts.size).toBe(1);
        expect(journal()).toEqual([]);
    });

    test("原请求第一次 unknown 不补 fence、不换 ID，reload 仍逐字重放", async () => {
        const entry = oldTaskEntry();
        fixture.remote = structuredClone(entry.baseline);
        await restoreJournal([entry]);
        fixture.afterPostHook = () => {
            throw new Error("response lost");
        };
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("response lost");
        expect(fixture.writes).toEqual([entry.request]);
        expect(journal()).toEqual([entry]);
        const revision = fixture.remote.revision;
        fixture.afterPostHook = undefined;
        await reloadSession();
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toEqual([entry.request, entry.request]);
        expect(fixture.remote.revision).toBe(revision);
    });

    test("新 journal 落盘失败不发送第二 POST，原内存 entry 下次安全重试", async () => {
        const entry = oldTaskEntry();
        fixture.remote = taskProject("task-1", "2026-01-01T00:00:02Z");
        await restoreJournal([entry]);
        fixture.saveHook = (_key: string, value: string) => {
            if (JSON.parse(value)[0].request.mutationId !== entry.request.mutationId) throw new Error("journal disk full");
        };
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("journal disk full");
        expect(fixture.writes).toEqual([entry.request]);
        expect(journal()).toEqual([entry]);
        expect(fixture.receipts.size).toBe(0);
        fixture.saveHook = undefined;
        fixture.postHook = (_id: string, request: unknown) => {
            expect(journal()[0].request).toEqual(request);
        };
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toHaveLength(3);
        expect(fixture.writes[1]).toEqual(entry.request);
        expectFencedRetry(entry.request, fixture.writes[2]);
        expect(journal()).toEqual([]);
    });

    test("首次 journal persist 失败也不 POST，下次先持久化才发送", async () => {
        edit({ title: "New edit" });
        fixture.setError = new Error("journal unavailable");
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("journal unavailable");
        expect(fixture.writes).toHaveLength(0);
        fixture.setError = undefined;
        fixture.postHook = (_id: string, request: unknown) => {
            expect(journal()[0].request).toEqual(request);
        };
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toHaveLength(1);
        expect(fixture.remote.title).toBe("New edit");
    });

    test.each(["task", "prompt"])("%s 真实业务冲突不会被 timestamp fence 吞掉或部分 apply", async (kind) => {
        const entry = oldTaskEntry();
        fixture.remote = taskProject(kind === "task" ? "other-task" : "task-1", "2026-01-01T00:00:02Z", kind === "prompt" ? "Remote prompt" : "Original prompt");
        const originalRemote = structuredClone(fixture.remote);
        await restoreJournal([entry]);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toHaveLength(2);
        const fenced = structuredClone(fixture.writes[1]);
        expectFencedRetry(entry.request, fenced);
        expect(fixture.remote).toEqual(originalRemote);
        expect(fixture.receipts.size).toBe(0);
        expect(journal()).toEqual([]);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toHaveLength(2);
        expect(live().nodes).toEqual(originalRemote.nodes);
    });

    test("v1.6.8.5 journal 把新 taskId 写进 before 时，409 后按原快照修复基线并提交", async () => {
        const baseline = taskProject("task-1", "2026-01-01T00:00:00Z");
        baseline.nodes = baseline.nodes.map((node) => ({ ...node, metadata: { ...node.metadata, taskId: undefined, taskUpdatedAt: undefined, status: "idle" } }));
        const prepared = taskProject("task-new", "2026-01-01T00:00:05Z");
        prepared.nodes = prepared.nodes.map((node) => ({ ...node, metadata: { ...node.metadata, status: "loading" } }));
        fixture.remote = structuredClone(baseline);
        const entry = {
            projectId: "canvas",
            baseline,
            prepared,
            createdAt: "2026-01-01",
            request: {
                mutationId: "legacy-bind",
                baseRevision: 7,
                operations: [
                    {
                        type: "patch_node",
                        id: "image",
                        patch: { "metadata.taskId": "task-new", "metadata.taskUpdatedAt": "2026-01-01T00:00:05Z", "metadata.status": "loading" },
                        before: { "metadata.taskId": "task-new", "metadata.taskUpdatedAt": null, "metadata.status": "idle" },
                    },
                ],
            },
        };
        await restoreJournal([entry as unknown as ReturnType<typeof oldTaskEntry>]);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toHaveLength(2);
        expect(fixture.writes[1].mutationId).not.toBe("legacy-bind");
        expect(fixture.writes[1].operations[0].before["metadata.taskId"]).toBeNull();
        expect(fixture.remote.nodes[0].metadata).toMatchObject({ taskId: "task-new", status: "loading", taskUpdatedAt: "2026-01-01T00:00:05Z" });
        expect(journal()).toEqual([]);
    });

    test.each([
        { status: 409, reason: "canvas_concurrent_write" },
        { status: 500, reason: "canvas_field_conflict" },
        { status: 401, reason: "unauthorized" },
        { status: 403, reason: "forbidden" },
    ])("未知结果、瞬时并发和鉴权拒绝保留原请求：%j", async (options) => {
        const entry = oldTaskEntry();
        await restoreJournal([entry]);
        fixture.errors.set("canvas:1", new ApiError("other rejection", options));
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("other rejection");
        expect(fixture.writes).toEqual([entry.request]);
        expect(journal()).toEqual([entry]);
    });

    test("一条 canvas 失败不妨碍同批另一个 canvas POST 并结束 progress", async () => {
        const b = { ...base(), id: "canvas-b", title: "B" };
        fixture.remoteById.set(b.id, structuredClone(b));
        useCanvasStore.setState({ projects: [base(), b] });
        await reloadSession();
        useCanvasStore.setState({
            projects: [
                { ...base(), title: "A edit" },
                { ...b, title: "B edit" },
            ],
        });
        fixture.errors.set("canvas:1", new ApiError("A conflict", { status: 409, reason: "canvas_field_conflict" }));
        await sync.saveRemoteUserDataNow();
        expect(fixture.writesById.get(b.id)).toHaveLength(1);
        expect(useSyncProgressStore.getState().syncingProjects.canvas.phase).toBe("done");
        expect(useSyncProgressStore.getState().syncingProjects[b.id]).toMatchObject({ phase: "done", pendingChanges: 0 });
        expect(journal()).toEqual([]);
    });

    test("本地 flush 失败保留已提交 journal，reload receipt 重放不重复 apply", async () => {
        edit({ title: "Saved remotely" });
        fixture.flushError = new Error("local flush failed");
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("local flush failed");
        expect(journal()).toHaveLength(1);
        const request = structuredClone(journal()[0].request);
        const revision = fixture.remote.revision;
        fixture.flushError = undefined;
        await reloadSession();
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toEqual([request, request]);
        expect(fixture.remote.revision).toBe(revision);
        expect(journal()).toEqual([]);
    });

    test.each(["persist", "get", "flush"])("会话在 %s 期间切换后不再 POST 或写新会话状态", async (stage) => {
        edit({ title: "Old account edit" });
        let switchedState: unknown;
        const switchScope = () => {
            fixture.scope = "other-user";
            sync.resetRemoteUserDataSync();
            useCanvasStore.setState({ projects: [{ ...base(), title: "Other account canvas" }] });
            switchedState = useCanvasStore.getState().projects;
        };
        if (stage === "persist")
            fixture.saveHook = () => {
                fixture.saveHook = undefined;
                switchScope();
            };
        if (stage === "get") fixture.readHook = switchScope;
        if (stage === "flush") fixture.beforeFlush = switchScope;
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("账号已切换");
        expect(fixture.writes).toHaveLength(stage === "persist" ? 0 : 1);
        expect(useCanvasStore.getState().projects).toBe(switchedState);
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toBeUndefined();
    });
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
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({ phase: "pending", pendingChanges: 1, errorKind: "local" });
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

async function initializeTwoCanvases() {
    sync.resetRemoteUserDataSync();
    const other = { ...base(), id: "other", title: "Other" };
    fixture.remotes.set(other.id, other);
    useCanvasStore.setState({ projects: [base(), other] });
    await markConfirmedFixtureSnapshots();
    await sync.initializeRemoteUserDataSession("sync-test-user");
    useCanvasStore.setState({ projects: [{ ...base(), title: "Current edit" }, { ...other, title: "Other edit" }] });
}

describe("按画布保存与旧请求恢复", () => {
    test("已提交但响应丢失的请求刷新租约凭据后仍复用同一回执，只确认提交时的编辑版本", async () => {
        fixture.manualTimers = true;
        fixture.editVersions = { image: 1 };
        fixture.editProofs = [{ nodeId: "image", sessionId: "test-session", token: "first-token" }];
        edit({ nodes: live().nodes.map((node) => ({ ...node, title: "Leased text" })) });
        fixture.afterPostHook = () => { throw new Error("response lost"); };

        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("response lost");
        const original = structuredClone(fixture.writes[0]);
        const committedRevision = fixture.remote.revision;
        expect(journal()[0].editVersions).toEqual({ image: 1 });
        expect(journal()[0].editSession).toBe("test-session");
        expect(fixture.acknowledgedEdits).toEqual([]);
        fixture.afterPostHook = undefined;
        fixture.editProofs = [{ nodeId: "image", sessionId: "test-session", token: "renewed-token" }];
        fixture.editVersions = { image: 2 };
        fixture.postHook = (_id: string, request: unknown) => {
            expect(journal()[0].request).toEqual(request);
        };

        await sync.saveRemoteUserDataNow("canvas");

        const { editProofs: oldProofs, ...originalDocument } = original;
        const { editProofs: newProofs, ...replayedDocument } = fixture.writes[1];
        expect(oldProofs[0].token).toBe("first-token");
        expect(newProofs[0].token).toBe("renewed-token");
        expect(replayedDocument).toEqual(originalDocument);
        expect(fixture.remote.revision).toBe(committedRevision);
        expect(fixture.receipts.size).toBe(1);
        expect(fixture.acknowledgedEdits).toEqual([{ id: "canvas", versions: { image: 1 } }]);
        expect(journal()).toEqual([]);
    });

    test("保存期间继续输入时，租约只逐轮确认对应快照的版本", async () => {
        fixture.manualTimers = true;
        fixture.editVersions = { image: 1 };
        fixture.editProofs = [{ nodeId: "image", sessionId: "test-session", token: "editing-token" }];
        edit({ nodes: live().nodes.map((node) => ({ ...node, title: "First edit" })) });
        fixture.readHook = () => {
            fixture.editVersions = { image: 2 };
            edit({ nodes: live().nodes.map((node) => ({ ...node, title: "Typed while saving" })) });
        };

        await sync.saveRemoteUserDataNow("canvas");

        expect(fixture.remote.nodes[0].title).toBe("Typed while saving");
        expect(fixture.writes).toHaveLength(2);
        expect(fixture.acknowledgedEdits).toEqual([
            { id: "canvas", versions: { image: 1 } },
            { id: "canvas", versions: { image: 2 } },
        ]);
        expect(journal()).toEqual([]);
    });

    test("明确拒绝后的恢复只移除自身请求，保留恢复期间另一标签追加的同画布请求", async () => {
        fixture.manualTimers = true;
        const otherPrepared = { ...base(), title: "Other tab unsaved" };
        const otherPending = {
            projectId: "canvas",
            request: { mutationId: "other-tab-during-recovery", baseRevision: 7, operations: [{ type: "set_field", field: "title", beforeValue: "Canvas", value: otherPrepared.title }] },
            baseline: base(),
            prepared: otherPrepared,
            editSession: "another-session",
            createdAt: "2026-01-02",
        };
        edit({ title: "Rejected own draft" });
        fixture.errors.set("canvas:1", new ApiError("stale lease", { status: 428, reason: "canvas_edit_proof_required" }));
        fixture.beforeFlush = () => fixture.data.set(journalKey, JSON.stringify([...journal(), otherPending]));

        await sync.saveRemoteUserDataNow("canvas");

        expect(journal()).toEqual([otherPending]);
        expect(fixture.writes).toHaveLength(1);
        expect(live().title).toBe("Canvas");
        const copies = Object.values(sync.canvasRecoveryExport("canvas").recoveryCopies) as { project?: CanvasProject; journal?: { request: { mutationId: string } }[] }[];
        expect(copies.some((copy) => copy.project?.title === "Rejected own draft" && copy.journal?.[0].request.mutationId === fixture.writes[0].mutationId)).toBe(true);
    });

    test("刷新时共享缓存已被另一标签确认，原草稿先备份再采用云端并按原请求校验", async () => {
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

        expect(opened?.title).toBe(remote.title);
        expect(live().title).toBe(remote.title);
        expect(journal()).toEqual([entry]);
        const copies = Object.values(sync.canvasRecoveryExport("canvas").recoveryCopies) as { project?: CanvasProject; journal?: unknown[] }[];
        expect(copies.some((copy) => copy.project?.title === prepared.title && JSON.stringify(copy.journal) === JSON.stringify([entry]))).toBe(true);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes[0]).toEqual(entry.request);
        expect(journal()).toEqual([]);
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
        await sync.saveRemoteUserDataNow("canvas");
        expect(live().title).toBe(remote.title);
        expect(fixture.writes[0]).toEqual(entry.request);
        expect(journal()).toEqual([]);
        const copies = Object.values(sync.canvasRecoveryExport("canvas").recoveryCopies) as { project?: CanvasProject; journal?: unknown[] }[];
        expect(copies.some((copy) => copy.project?.title === title && JSON.stringify(copy.journal) === JSON.stringify([entry]))).toBe(true);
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

    test("会话边界：旧账号初始化仍在排队时切换账号，晚启动不能重置新会话", async () => {
        fixture.manualTimers = true;
        const entered = deferred(), release = deferred();
        const previousGate = sync.withRemoteUserDataSyncExclusive(async () => { entered.resolve(); await release.promise; });
        await entered.promise;
        const previousSession = sync.initializeRemoteUserDataSession("sync-test-user").catch((error: unknown) => error);
        sync.resetRemoteUserDataSync();
        fixture.scope = "next-user";
        const nextProject = { ...base(), title: "Next account canvas" };
        useCanvasStore.setState({ projects: [nextProject] });
        await sync.initializeRemoteUserDataSession("next-user");
        useSyncProgressStore.getState().setProjectProgress("canvas", { phase: "pending", message: "Next account progress" });
        const nextProgress = useSyncProgressStore.getState().syncingProjects.canvas;
        release.resolve();
        await previousGate;

        expect(await previousSession).toMatchObject({ message: expect.stringContaining("账号已切换") });
        expect(live()).toBe(nextProject);
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toBe(nextProgress);
        expect(sync.hasRemoteUserDataSyncSession()).toBe(true);
    });

    test.each(["confirmed-read", "content-hash"])("会话边界：初始化停在 %s 时，旧账号不能提前完成新账号初始化", async (stage) => {
        const previousProject = { ...base(), title: "Previous account private canvas" };
        previousProject.remoteContentHash = await canvasContentHash(previousProject);
        sync.resetRemoteUserDataSync();
        fixture.manualTimers = true;
        useCanvasStore.setState({ projects: [previousProject] });
        const entered = deferred(), release = deferred();
        fixture.storageGetHook = async (scope: string, key: string) => {
            if (stage === "confirmed-read" && scope === "sync-test-user" && key === "yingce:canvas-confirmed-baselines") {
                entered.resolve();
                await release.promise;
            }
        };
        fixture.contentHashHook = async (project: CanvasProject) => {
            if (stage === "content-hash" && project === previousProject) {
                entered.resolve();
                await release.promise;
            }
        };
        const previousSession = sync.initializeRemoteUserDataSession("sync-test-user").catch((error: unknown) => error);
        await entered.promise;
        sync.resetRemoteUserDataSync();
        fixture.scope = "next-user";
        fixture.editVersions = { image: 12 };
        const nextProject = { ...base(), title: "Next account canvas", revision: 90 };
        useCanvasStore.setState({ projects: [nextProject] });
        const nextEntered = deferred(), nextRelease = deferred();
        fixture.storageGetHook = async (scope: string, key: string) => {
            if (scope === "next-user" && key === "yingce:canvas-confirmed-baselines") {
                nextEntered.resolve();
                await nextRelease.promise;
            }
        };
        const nextSession = sync.initializeRemoteUserDataSession("next-user");
        await nextEntered.promise;
        release.resolve();
        const previousResult = await previousSession;
        const becameReadyBeforeOwnRead = sync.hasRemoteUserDataSyncSession();
        const nextJournal = sync.canvasRecoveryExport("canvas").journal;
        nextRelease.resolve();
        await nextSession;

        expect(previousResult).toMatchObject({ message: expect.stringContaining("账号已切换") });
        expect(becameReadyBeforeOwnRead).toBe(false);
        expect(nextJournal).toBeUndefined();
        expect(live()).toBe(nextProject);
        expect(fixture.editVersions).toEqual({ image: 12 });
        expect(fixture.acknowledgedEdits).toEqual([]);
        expect(fixture.discardedEdits).toEqual([]);
        expect(fixture.data.has("next-user::yingce:canvas-mutation-journal")).toBe(false);
        expect(sync.hasRemoteUserDataSyncSession()).toBe(true);
    });

    test.each(["confirmed-read", "local-hash", "remote-hash"])("会话边界：聚合恢复停在 %s 时，旧账号不得写入新账号操作或进度", async (stage) => {
        sync.resetRemoteUserDataSync();
        fixture.manualTimers = true;
        const previousProject = { ...base(), title: "Previous account private draft", revision: 0, remoteContentHash: "stale-cache-hash" };
        fixture.remote = stage === "remote-hash" ? previousProject : undefined;
        useCanvasStore.setState({ projects: stage === "remote-hash" ? [] : [previousProject] });
        const entered = deferred(), release = deferred();
        fixture.storageGetHook = async (scope: string, key: string) => {
            if (stage === "confirmed-read" && scope === "sync-test-user" && key === "yingce:canvas-confirmed-baselines") {
                entered.resolve();
                await release.promise;
            }
        };
        fixture.contentHashHook = async (project: CanvasProject) => {
            if ((stage === "local-hash" && project === previousProject) || (stage === "remote-hash" && project.title === previousProject.title)) {
                entered.resolve();
                await release.promise;
            }
        };
        const previousSync = sync.syncRemoteUserData("sync-test-user").catch((error: unknown) => error);
        await entered.promise;
        sync.resetRemoteUserDataSync();
        fixture.scope = "next-user";
        const nextProject = { ...base(), title: "Next account confirmed", revision: 91 };
        useCanvasStore.setState({ projects: [nextProject] });
        fixture.remote = nextProject;
        fixture.storageGetHook = undefined;
        fixture.contentHashHook = undefined;
        await sync.initializeRemoteUserDataSession("next-user");
        useSyncProgressStore.getState().setProjectProgress("canvas", { phase: "pending", message: "Next account progress" });
        const nextProgress = useSyncProgressStore.getState().syncingProjects.canvas;
        release.resolve();
        const previousResult = await previousSync;

        expect(previousResult).toMatchObject({ message: expect.stringContaining("账号已切换") });
        expect(live()).toBe(nextProject);
        expect(sync.canvasRecoveryExport("canvas").journal).toBeUndefined();
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toBe(nextProgress);
        expect(fixture.data.has("next-user::yingce:canvas-mutation-journal")).toBe(false);
        expect(fixture.data.has("next-user::yingce:canvas-confirmed-baselines")).toBe(false);
        expect(fixture.writes).toEqual([]);
        expect(sync.hasRemoteUserDataSyncSession()).toBe(true);
    });

    test("会话边界：本地媒体读取期间切换账号，不向新账号上传旧文件", async () => {
        fixture.manualTimers = true;
        const mediaProject = { ...base(), nodes: base().nodes.map((node) => ({ ...node, metadata: { storageKey: "image:private", content: "blob:private" } })) };
        useCanvasStore.setState({ projects: [mediaProject] });
        const entered = deferred(), release = deferred();
        fixture.blobReadHook = async () => {
            entered.resolve();
            await release.promise;
            return new Blob(["previous-account-private-media"], { type: "image/png" });
        };
        const previousSave = sync.saveRemoteUserDataNow("canvas").catch((error: unknown) => error);
        await entered.promise;
        sync.resetRemoteUserDataSync();
        fixture.scope = "next-user";
        const nextProject = { ...base(), title: "Next account canvas" };
        useCanvasStore.setState({ projects: [nextProject] });
        await sync.initializeRemoteUserDataSession("next-user");
        release.resolve();

        expect(await previousSave).toMatchObject({ message: expect.stringContaining("账号已切换") });
        expect(fixture.resourceUploads).toEqual([]);
        expect(fixture.writes).toEqual([]);
        expect(live()).toBe(nextProject);
        expect(useSyncProgressStore.getState().syncingProjects).toEqual({});
        expect(sync.canvasRecoveryExport("canvas").journal).toBeUndefined();
    });

    test("会话边界：重放请求等待编辑租约期间切换账号，不把旧请求写入新 journal", async () => {
        fixture.manualTimers = true;
        const entry = oldTaskEntry();
        fixture.data.set(journalKey, JSON.stringify([entry]));
        useCanvasStore.setState({ projects: [entry.prepared] });
        await sync.initializeRemoteUserDataSession("sync-test-user");
        fixture.editProofs = [{ nodeId: "image", token: "previous-user-proof" }];
        const entered = deferred(), release = deferred();
        fixture.proofsHook = async () => { entered.resolve(); await release.promise; };
        const previousSave = sync.saveRemoteUserDataNow("canvas").catch((error: unknown) => error);
        await entered.promise;
        const previousRaw = fixture.data.get(journalKey);
        sync.resetRemoteUserDataSync();
        fixture.scope = "next-user";
        const nextProject = { ...base(), title: "Next account canvas" };
        useCanvasStore.setState({ projects: [nextProject] });
        await sync.initializeRemoteUserDataSession("next-user");
        release.resolve();

        expect(await previousSave).toMatchObject({ message: expect.stringContaining("账号已切换") });
        expect(live()).toBe(nextProject);
        expect(sync.canvasRecoveryExport("canvas").journal).toBeUndefined();
        expect(fixture.data.has("next-user::yingce:canvas-mutation-journal")).toBe(false);
        expect(fixture.data.get(journalKey)).toBe(previousRaw);
        expect(fixture.writes).toEqual([]);
    });

    test("会话边界：批量删除等待旧账号响应时切换账号，不删除新账号同 ID 或继续发送", async () => {
        fixture.manualTimers = true;
        const entered = deferred(), release = deferred();
        fixture.deleteProjectHook = async () => { entered.resolve(); await release.promise; };
        const previousDelete = sync.deleteCanvasProjectsWithRemoteSync(["canvas", "second"]).catch((error: unknown) => error);
        await entered.promise;
        sync.resetRemoteUserDataSync();
        fixture.scope = "next-user";
        const nextProject = { ...base(), title: "Next account canvas" };
        useCanvasStore.setState({ projects: [nextProject] });
        await sync.initializeRemoteUserDataSession("next-user");
        release.resolve();

        expect(await previousDelete).toMatchObject({ message: expect.stringContaining("账号已切换") });
        expect(fixture.deletedProjects).toEqual([{ scope: "sync-test-user", id: "canvas" }]);
        expect(live()).toBe(nextProject);
        expect(fixture.writes).toEqual([]);
    });

    test.each(["load", "agent-refresh"])("会话边界：%s 本地持久化等待期间切换账号，不持久化基线或覆盖新进度", async (operation) => {
        fixture.manualTimers = true;
        const entered = deferred(), release = deferred();
        fixture.beforeFlush = async () => { entered.resolve(); await release.promise; };
        const previousLoad = (operation === "load" ? sync.loadCanvasProjectForEditing("canvas") : sync.refreshCanvasAfterAgent("canvas")).catch((error: unknown) => error);
        await entered.promise;
        sync.resetRemoteUserDataSync();
        fixture.scope = "next-user";
        const nextProject = { ...base(), title: "Next account canvas", revision: 92 };
        useCanvasStore.setState({ projects: [nextProject] });
        await sync.initializeRemoteUserDataSession("next-user");
        useSyncProgressStore.getState().setProjectProgress("canvas", { phase: "pending", message: "Next account progress" });
        const nextProgress = useSyncProgressStore.getState().syncingProjects.canvas;
        release.resolve();

        expect(await previousLoad).toMatchObject({ message: expect.stringContaining("账号已切换") });
        expect(live()).toBe(nextProject);
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toBe(nextProgress);
        expect(fixture.data.has("next-user::yingce:canvas-confirmed-baselines")).toBe(false);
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

    test("刷新恢复同画布多条请求时逐条确认，真正冲突的草稿及请求保存在恢复副本", async () => {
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

        await sync.saveRemoteUserDataNow("canvas");

        expect(fixture.writes.map((request: { mutationId: string }) => request.mutationId)).toEqual(["first-tab", "second-tab"]);
        expect(fixture.remote.title).toBe(first.prepared.title);
        expect(live().title).toBe(first.prepared.title);
        expect(journal()).toEqual([]);
        const copies = Object.values(sync.canvasRecoveryExport("canvas").recoveryCopies) as { project?: CanvasProject; journal?: unknown[] }[];
        expect(copies.some((copy) => copy.project?.title === second.prepared.title && JSON.stringify(copy.journal) === JSON.stringify([second]))).toBe(true);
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
        await markConfirmedFixtureSnapshots();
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
        const conflict = new ApiError("Other canvas unavailable", { status: 503, reason: "unavailable", retryable: true });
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

    test("当前画布明确拒绝时备份原草稿和请求，采用云端后允许继续编辑", async () => {
        await initializeTwoCanvases();
        const conflict = new ApiError("Current canvas conflict", { status: 409, reason: "canvas_field_conflict" });
        fixture.writeHook = async () => { throw conflict; };

        await sync.saveRemoteUserDataNow("canvas");

        expect(fixture.writeIds).toEqual(["canvas"]);
        expect(live().title).toBe("Canvas");
        expect(fixture.remote.title).toBe("Canvas");
        expect(journal()).toEqual([]);
        const copies = Object.values(sync.canvasRecoveryExport("canvas").recoveryCopies) as { project?: CanvasProject; journal?: { projectId: string }[] }[];
        expect(copies.some((copy) => copy.project?.title === "Current edit" && copy.journal?.[0].projectId === "canvas")).toBe(true);
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({ phase: "done", pendingChanges: 0 });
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
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({ phase: "pending", errorKind: "conflict", pendingChanges: 1 });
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
