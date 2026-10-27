import { afterAll, afterEach, beforeEach, describe, expect, test } from "bun:test";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";
import { createCanvasEditLeaseClient } from "../src/services/canvas-edit-leases";
import type { changeCanvasEditLease } from "../src/services/api/user-data";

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
    "@/lib/canvas/canvas-sync-rebase": join(dir, "rebase.ts"),
    "@/lib/canvas/canvas-text-merge": fileURLToPath(new URL("lib/canvas/canvas-text-merge.ts", root)),
    "@/lib/canvas/canvas-content": join(dir, "content.ts"),
    "@/lib/canvas/agent-canvas-patch": join(dir, "agent-patch.ts"),
    "@/stores/use-sync-progress-store": join(dir, "progress.ts"),
    "@/lib/canvas/canvas-task-mutation": fileURLToPath(new URL("../src/lib/canvas/canvas-task-mutation.ts", import.meta.url)),
    "./canvas-mutation-batches": fileURLToPath(new URL("services/canvas-mutation-batches.ts", root)),
    "@/lib/canvas/canvas-batch-input-signature": fileURLToPath(new URL("lib/canvas/canvas-batch-input-signature.ts", root)),
    "./user-data-sync-media": join(dir, "media.ts"),
    "./canvas-mutation-journal": join(dir, "journal.ts"),
    "./canvas-edit-leases": stubPath,
};
function copySource(source: string, name: string) {
    const code = readFileSync(new URL(source, root), "utf8");
    const imports = code.replace(/"(@\/[^\"]+|\.\/user-data-sync-media|\.\/canvas-mutation-journal|\.\/canvas-edit-leases|\.\/canvas-mutation-batches|json-canonicalize|zustand)"/g, (_, specifier: string) => JSON.stringify(paths[specifier] ?? stubPath));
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
const remoteFor = id => id === "canvas" ? fixture.remoteState?.project ?? fixture.remote : fixture.remoteById.get(id) ?? fixture.remotes.get(id);
const setRemote = (id, project) => { if (id === "canvas") { fixture.remote = project; if (fixture.remoteState) fixture.remoteState.project = project; } fixture.remoteById.set(id, project); fixture.remotes.set(id, project); };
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
export const rebindInconsistentCanvasAssets = () => ({ createdAssets: 0, updatedProjects: 0, reboundNodes: 0 });
export const canvasPromptAssetMentionIds = text => [...new Set([...String(text).matchAll(/@\\[asset:([^\\]]+)\\]/g)].map(match => match[1]).filter(id => id === id.trim()))];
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
    const { editProofs, ...payload } = request;
    const digest = JSON.stringify(payload);
    const receipts = fixture.remoteState?.receipts ?? fixture.receipts;
    const receipt = receipts.get(key);
    if (receipt) {
        if (receipt.digest !== digest) throw new ApiError("mutation ID reused", { status: 409, reason: "canvas_mutation_id_reused" });
        return structuredClone(receipt.response);
    }
    // Model server transaction/receipt boundaries, not the client fence helper.
    const before = remoteFor(id);
    let project = structuredClone(before);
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
    fixture.checkLeases?.(before, project, request);
    project.revision++;
    const response = { project };
    setRemote(id, project);
    receipts.set(key, { digest, response: structuredClone(response) });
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
const defaultLeases = {
    reset() {},
    session: () => "test-session",
    versions: () => ({ ...fixture.editVersions }),
    proofs: async (_id, nodeIds) => { await fixture.proofsHook?.(); if (fixture.proofError) throw fixture.proofError; return fixture.editProofs.filter(proof => nodeIds.has(proof.nodeId)).map(proof => ({ ...proof })); },
    acknowledged: (id, versions) => fixture.acknowledgedEdits.push({ id, versions: { ...versions } }),
    discardLocalDraft: (id, versions) => fixture.discardedEdits.push({ id, versions: { ...versions } }),
    invalidate() {},
    async yield() {},
};
export let canvasEditLeases = defaultLeases;
export const setLeaseClient = client => { canvasEditLeases = client ?? defaultLeases; };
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
copySource("lib/canvas/canvas-sync-rebase.ts", "rebase.ts");
copySource("stores/use-sync-progress-store.ts", "progress.ts");
copySource("services/canvas-mutation-journal.ts", "journal.ts");
copySource("services/user-data-sync.ts", "sync.ts");
const sync: typeof import("@/services/user-data-sync") = await import(join(dir, "sync.ts"));
const { mergeAgentCanvasEditor }: typeof import("@/lib/canvas/agent-canvas-patch") = await import(join(dir, "agent-patch.ts"));
const { useSyncProgressStore }: typeof import("@/stores/use-sync-progress-store") = await import(join(dir, "progress.ts"));
const { fixture, useCanvasStore, useAssetStore, ApiError, setLeaseClient } = await import(stubPath);
const { canvasContentHash } = await import(join(dir, "content.ts"));
sync.installRemoteUserDataAutoSync();
// Independent module state/storage/session, sharing only the server fixture.
const peerDir = join(dir, "peer");
mkdirSync(peerDir);
for (const name of ["dependencies.ts", "resources.ts", "media.ts", "content.ts", "content-implementation.ts", "agent-patch.ts", "journal.ts", "rebase.ts", "progress.ts", "sync.ts"]) {
    const source = readFileSync(join(dir, name), "utf8");
    writeFileSync(join(peerDir, name), source.replaceAll(JSON.stringify(dir).slice(1, -1), JSON.stringify(peerDir).slice(1, -1)).replaceAll(dir, peerDir));
}
const peerSync: typeof sync = await import(join(peerDir, "sync.ts"));
const peer = await import(join(peerDir, "dependencies.ts"));
const peerProgress: typeof import("@/stores/use-sync-progress-store") = await import(join(peerDir, "progress.ts"));
peerSync.installRemoteUserDataAutoSync();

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

async function twoDevices() {
    sync.resetRemoteUserDataSync(); peerSync.resetRemoteUserDataSync();
    const project = base();
    delete project.nodes[0]!.metadata!.assetId;
    project.nodes[0]!.metadata!.prompt = "场景：";
    project.remoteContentHash = await canvasContentHash(project);
    let now = 0;
    const server = { project, receipts: new Map(), lease: undefined as { sessionId: string; token: string; expires: number } | undefined, sequence: 0 };
    const change = (async (_id, proof, action) => {
        if (server.lease && server.lease.expires <= now) server.lease = undefined;
        const matches = server.lease?.sessionId === proof.sessionId && server.lease.token === proof.token;
        const LeaseError = proof.sessionId.startsWith("device-b") ? peer.ApiError : ApiError;
        if (server.lease && !matches || action !== "acquire" && !matches) throw new LeaseError("another device owns the lease", { status: 409, reason: "canvas_edit_lease_conflict" });
        if (action === "release") { server.lease = undefined; return { serverTime: new Date(now).toISOString() }; }
        server.lease ??= { sessionId: proof.sessionId, token: `token-${++server.sequence}`, expires: now + 30000 };
        server.lease.expires = now + 30000;
        return { serverTime: new Date(now).toISOString(), token: server.lease.token, lease: { nodeId: "image", sessionId: proof.sessionId, expiresAt: new Date(now + 30000).toISOString() } };
    }) as typeof changeCanvasEditLease;
    const clients = ["device-a", "device-b"].map((device) => {
        let session = 0;
        return createCanvasEditLeaseClient({ now: () => now, scope: () => "sync-test-user", sessionId: () => `${device}-${++session}`, change });
    });
    const checkLeases = (before: CanvasProject, after: CanvasProject, request: { editProofs?: { nodeId: string; sessionId: string; token: string }[] }) => {
        const beforePrompt = before.nodes[0]?.metadata?.prompt, afterPrompt = after.nodes[0]?.metadata?.prompt;
        if (beforePrompt === afterPrompt) return;
        if (!server.lease || !request.editProofs?.some((proof) => proof.nodeId === "image" && proof.sessionId === server.lease?.sessionId && proof.token === server.lease.token)) throw new ApiError("invalid proof", { status: 409, reason: "canvas_edit_lease_conflict" });
    };
    setLeaseClient(clients[0]); peer.setLeaseClient(clients[1]);
    for (const device of [fixture, peer.fixture]) {
        device.data.clear(); device.remoteState = server; device.checkLeases = checkLeases;
        device.manualTimers = true; device.timers.clear(); device.proofError = undefined;
        device.writes = []; device.writesById.clear(); device.errors.clear();
        device.afterPostHook = device.postHook = device.setError = device.saveHook = undefined;
        device.flushError = device.beforeFlush = undefined;
        device.scope = "sync-test-user";
    }
    useCanvasStore.setState({ projects: [structuredClone(project)] });
    peer.useCanvasStore.setState({ projects: [structuredClone(project)] });
    await sync.initializeRemoteUserDataSession("sync-test-user");
    await peerSync.initializeRemoteUserDataSession("sync-test-user");
    const type = (index: number, suffix: string) => {
        const store = index === 0 ? useCanvasStore : peer.useCanvasStore;
        expect(clients[index]!.input("canvas", "image")).toBe(true);
        store.setState((state: { projects: CanvasProject[] }) => ({ projects: state.projects.map((item) => ({ ...item, nodes: item.nodes.map((node) => ({ ...node, metadata: { ...node.metadata, prompt: node.metadata?.prompt + suffix } })) })) }));
    };
    return { server, clients, type, time: (value: number) => { now = value; } };
}

test("两端在两秒轮询前同时输入：拒绝端保持可编辑，定时自动交接并收敛，不出现错误状态或新画布", async () => {
    const { server, clients, type } = await twoDevices();
    type(0, "甲"); type(1, "乙");
    await expect(peerSync.saveRemoteUserDataNow("canvas")).rejects.toThrow("another device owns the lease");
    expect(peerProgress.useSyncProgressStore.getState().syncingProjects.canvas.errorKind).toBeUndefined();
    clients[1]!.status("canvas", { revision: 7, serverTime: new Date(0).toISOString(), leases: [{ nodeId: "image", sessionId: "device-a", expiresAt: new Date(30000).toISOString() }] });
    expect(clients[1]!.state("canvas", "image").blocked).toBe(false);
    type(1, "丙");
    await sync.saveRemoteUserDataNow("canvas");
    expect(server.lease).toBeUndefined();
    const retry = [...peer.fixture.timers.values()].find((timer: any) => timer.delay === 1200);
    expect(retry).toBeDefined();
    retry.callback();
    await new Promise((resolve) => setTimeout(resolve, 0));
    await peerSync.withRemoteUserDataSyncExclusive(async () => {});
    expect(server.project.nodes[0]!.metadata!.prompt).toBe("场景：甲乙丙");
    expect(clients[1]!.pending("canvas", "image")).toBe(false);
    await sync.refreshCanvasAfterAgent("canvas", "sync");
    expect(live().nodes[0]!.metadata!.prompt).toBe("场景：甲乙丙");
    const writes = fixture.writes.length + peer.fixture.writes.length;
    await sync.saveRemoteUserDataNow("canvas"); await peerSync.saveRemoteUserDataNow("canvas");
    await sync.refreshCanvasAfterAgent("canvas", "sync"); await peerSync.refreshCanvasAfterAgent("canvas", "sync");
    expect(fixture.writes.length + peer.fixture.writes.length).toBe(writes);
    expect(useCanvasStore.getState().projects.map((project) => project.id)).toEqual(["canvas"]);
    expect(peer.useCanvasStore.getState().projects.map((project: CanvasProject) => project.id)).toEqual(["canvas"]);
});

test("双端持续输入期间也交出写入租约，保存途中新输入进入后续批次", async () => {
    const { server, type } = await twoDevices();
    type(0, "甲"); type(1, "乙");
    fixture.afterPostHook = () => { fixture.afterPostHook = undefined; type(0, "新"); };
    await sync.saveRemoteUserDataNow("canvas");
    expect(server.lease).toBeUndefined();
    await peerSync.saveRemoteUserDataNow("canvas");
    await sync.refreshCanvasAfterAgent("canvas", "sync");
    expect(live().nodes[0]!.metadata!.prompt).toBe("场景：甲新乙");
    expect(server.project.nodes[0]!.metadata!.prompt).toBe("场景：甲新乙");
});

test("已提交但响应丢失时，轮询和刷新先保留 journal，重放 receipt 不重复合入自己的输入", async () => {
    const { server, type } = await twoDevices();
    type(0, "甲"); type(1, "乙");
    fixture.afterPostHook = () => { fixture.afterPostHook = undefined; throw new Error("response lost"); };
    await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("response lost");
    const original = structuredClone(journal()[0].request);
    type(0, "新");
    await sync.refreshCanvasAfterAgent("canvas", "sync");
    await sync.loadCanvasProjectForEditing("canvas");
    expect(live().nodes[0]!.metadata!.prompt).toBe("场景：甲新");
    expect(journal()[0].request).toEqual(original);
    await sync.saveRemoteUserDataNow("canvas");
    expect(fixture.writes[1]).toEqual(original);
    await peerSync.saveRemoteUserDataNow("canvas");
    await sync.refreshCanvasAfterAgent("canvas", "sync");
    expect(server.project.nodes[0]!.metadata!.prompt).toBe("场景：甲新乙");
    expect(live().nodes[0]!.metadata!.prompt).toBe("场景：甲新乙");
    expect(journal()).toEqual([]);
});

test("合并缓存写入失败后另一端又输入，重建请求使用 journal 的新基线，不重复云端文字", async () => {
    const { server, type, time } = await twoDevices();
    type(0, "甲"); type(1, "乙");
    await sync.saveRemoteUserDataNow("canvas");
    peer.fixture.flushError = new Error("cache unavailable");
    await expect(peerSync.saveRemoteUserDataNow("canvas")).rejects.toThrow("cache unavailable");
    expect(peer.useCanvasStore.getState().openProject("canvas").nodes[0].metadata.prompt).toBe("场景：甲乙");
    time(30001);
    type(0, "丙");
    await sync.saveRemoteUserDataNow("canvas");
    peer.fixture.flushError = undefined;
    await peerSync.saveRemoteUserDataNow("canvas");
    expect(server.project.nodes[0]!.metadata!.prompt).toBe("场景：甲丙乙");
});

test("新 journal 落盘但投影缓存尚未写入就刷新，后续输入先接上投影再重放", async () => {
    const { server, type, time } = await twoDevices();
    type(0, "甲"); type(1, "乙");
    await sync.saveRemoteUserDataNow("canvas");
    peer.fixture.saveHook = (key: string, value: string) => {
        const pending = JSON.parse(value);
        if (key !== journalKey || !pending[0]?.rebaseSource) return;
        peer.fixture.data.set(key, value);
        throw new Error("browser interrupted before cache projection");
    };
    await expect(peerSync.saveRemoteUserDataNow("canvas")).rejects.toThrow("browser interrupted before cache projection");
    expect(peer.useCanvasStore.getState().openProject("canvas").nodes[0].metadata.prompt).toBe("场景：乙");
    peer.fixture.saveHook = undefined;
    peerSync.resetRemoteUserDataSync();
    await peerSync.initializeRemoteUserDataSession("sync-test-user");
    time(30001);
    type(1, "新");
    await peerSync.saveRemoteUserDataNow("canvas");
    expect(server.project.nodes[0]!.metadata!.prompt).toBe("场景：甲乙新");
    expect(JSON.parse(peer.fixture.data.get(journalKey) ?? "[]")).toEqual([]);
});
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
    peerSync.resetRemoteUserDataSync();
    setLeaseClient();
    peer.setLeaseClient();
    fixture.remoteState = fixture.checkLeases = undefined;
    peer.fixture.remoteState = peer.fixture.checkLeases = undefined;
    fixture.proofError = undefined;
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
afterEach(() => { sync.resetRemoteUserDataSync(); peerSync.resetRemoteUserDataSync(); });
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

    test("本地保存失败时 Agent 不用旧云端画布冒充当前编辑，保存预检如实失败", async () => {
        fixture.manualTimers = true;
        edit({ title: "Local unsaved" });
        fixture.setError = new Error("IndexedDB unavailable");
        await expect(sync.prepareCanvasForCloudAction("canvas")).rejects.toThrow("IndexedDB unavailable");
        expect(live().title).toBe("Local unsaved");
        expect(fixture.writes).toHaveLength(0);
        expect(fixture.reads).toBe(0);
    });

    test("请求 ID 已被另一份内容占用时按 journal 基线重建新请求，不永久卡在重放", async () => {
        fixture.manualTimers = true;
        edit({ title: "Reused id edit" });
        fixture.errors.set("canvas:1", new ApiError("mutation ID reused", { status: 409, reason: "canvas_mutation_id_reused" }));
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toHaveLength(2);
        expect(fixture.writes[1].mutationId).not.toBe(fixture.writes[0].mutationId);
        expect(fixture.remote.title).toBe("Reused id edit");
        expect(live().title).toBe("Reused id edit");
        expect(journal()).toEqual([]);
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({ phase: "done", errorKind: undefined });
    });

    test("瞬时并发写入按原 mutationId 原样重放，不重建基线也不标记冲突", async () => {
        fixture.manualTimers = true;
        edit({ title: "Concurrent write edit" });
        fixture.errors.set("canvas:1", new ApiError("画布正在更新，将自动重放原请求", { status: 409, reason: "canvas_concurrent_write" }));
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toHaveLength(2);
        expect(fixture.writes[1]).toEqual(fixture.writes[0]);
        expect(fixture.remote.title).toBe("Concurrent write edit");
        expect(journal()).toEqual([]);
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({ phase: "done", errorKind: undefined });
    });

    test("持续并发写入超过重放次数后保留原请求等待后台重试，标记为瞬时而非冲突", async () => {
        fixture.manualTimers = true;
        edit({ title: "Busy canvas edit" });
        for (let write = 1; write <= 4; write++) fixture.errors.set(`canvas:${write}`, new ApiError("busy", { status: 409, reason: "canvas_concurrent_write" }));
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("busy");
        expect(fixture.writes).toHaveLength(4);
        expect(new Set(fixture.writes.map((write) => write.mutationId)).size).toBe(1);
        expect(journal()).toHaveLength(1);
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({ phase: "pending", errorKind: "network" });
    });

    test.each([{ status: 400 }, { status: 422 }])("未识别的拒绝保留当前编辑和原请求，不伪报成功：%j", async (options) => {
        fixture.manualTimers = true;
        edit({ title: "Rejected local edit" });
        fixture.errors.set("canvas:1", new ApiError("rejected", options));
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("rejected");
        expect(live().title).toBe("Rejected local edit");
        expect(journal()).toHaveLength(1);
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

    test("连接恢复后定时任务自动重放原请求，无需点击重连或新建画布", async () => {
        fixture.manualTimers = true;
        edit({ title: "Offline edit" });
        fixture.errors.set("canvas:1", new ApiError("offline", { status: 503, retryable: true }));
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("offline");
        const retry = [...fixture.timers.values()].find((timer: any) => timer.delay === 2000);
        expect(retry).toBeDefined();
        retry.callback();
        await new Promise((resolve) => setTimeout(resolve, 0));
        await sync.withRemoteUserDataSyncExclusive(async () => {});
        expect(fixture.writes).toHaveLength(2);
        expect(fixture.writes[1]).toEqual(fixture.writes[0]);
        expect(fixture.remote).toMatchObject({ id: "canvas", title: "Offline edit" });
        expect(useCanvasStore.getState().projects).toHaveLength(1);
        expect(useSyncProgressStore.getState().syncingProjects.canvas.phase).toBe("done");
    });

    test("持续冲突有界退出且保留当前编辑与待提交请求，不假报已同步", async () => {
        fixture.manualTimers = true;
        edit({ title: "Current edit" });
        fixture.postHook = async () => { throw new ApiError("concurrent edit", { status: 409, reason: "canvas_field_conflict" }); };
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("新修改已保留");
        expect(fixture.writes).toHaveLength(3);
        expect(live().title).toBe("Current edit");
        expect(journal()).toHaveLength(1);
        expect(useSyncProgressStore.getState().syncingProjects.canvas.phase).toBe("pending");
    });
    test("媒体绑定拒绝后重新校验绑定并保存原画布，不替换本地草稿", async () => {
        fixture.manualTimers = true;
        delete fixture.remote.nodes[0].metadata.assetId;
        edit({ title: "Local draft" });
        fixture.errors.set("canvas:1", new ApiError("media pending", { status: 400, reason: "canvas_media_assets_pending" }));
        await sync.saveRemoteUserDataNow("canvas");
        expect(live().title).toBe("Local draft");
        expect(fixture.remote.title).toBe("Local draft");
        expect(journal()).toEqual([]);
        expect(fixture.writes).toHaveLength(2);
        expect([...fixture.data.keys()].some((key) => key.startsWith("yingce:canvas-recovery:canvas:"))).toBe(false);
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

    test("冲突重建基线期间切换账号不覆盖新账号画布", async () => {
        fixture.manualTimers = true;
        delete fixture.remote.nodes[0].metadata.assetId;
        edit({ title: "Old account draft" });
        fixture.errors.set("canvas:1", new ApiError("conflict", { status: 409, reason: "canvas_field_conflict" }));
        fixture.saveHook = (key: string) => {
            if (key !== "yingce:canvas-confirmed-baselines") return;
            sync.resetRemoteUserDataSync();
            fixture.scope = "another-account";
            edit({ title: "New account canvas" });
        };
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("账号已切换");
        expect(live().title).toBe("New account canvas");
        expect(fixture.remote.title).toBe("Canvas");
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toBeUndefined();
    });

    test("冲突恢复不依赖恢复副本，当前编辑直接保存到原画布", async () => {
        fixture.manualTimers = true;
        delete fixture.remote.nodes[0].metadata.assetId;
        edit({ title: "Local draft" });
        fixture.errors.set("canvas:1", new ApiError("conflict", { status: 409, reason: "canvas_field_conflict" }));
        fixture.saveHook = (key: string) => {
            if (key.startsWith("yingce:canvas-recovery:")) throw new Error("backup unavailable");
        };
        await sync.saveRemoteUserDataNow("canvas");
        expect(live().title).toBe("Local draft");
        expect(journal()).toEqual([]);
        expect(fixture.remote.title).toBe("Local draft");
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
        // Unconfirmed operations resolve their receipt before snapshot merging.
        expect(loaded?.nodes).toEqual([]);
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
        await expect(sync.loadCanvasProjectForEditing("canvas")).rejects.toThrow("recovery write failed");
        expect(live().nodes).toHaveLength(0);
        expect(fixture.remote.nodes).toHaveLength(1);
        expect(fixture.writes).toHaveLength(0);
    });

    test("冲突新 journal 已落盘但缓存 flush 失败，刷新按新基线重放且不覆盖后续云端字段", async () => {
        fixture.manualTimers = true;
        edit({ title: "Local title" });
        fixture.remote = { ...base(), title: "Remote title", revision: 8, nodes: base().nodes.map((node) => ({ ...node, height: 200 })) };
        fixture.flushError = new Error("cache flush unavailable");
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("cache flush unavailable");
        const replacement = journal()[0];
        expect(replacement.request.mutationId).not.toBe(fixture.writes[0].mutationId);
        expect(replacement.baseline.nodes[0].height).toBe(200);
        expect(replacement.request.operations).toEqual([{ type: "set_field", field: "title", beforeValue: "Remote title", value: "Local title" }]);
        fixture.remote = { ...fixture.remote, revision: 9, nodes: fixture.remote.nodes.map((node: any) => ({ ...node, height: 300 })) };
        fixture.flushError = undefined;
        await reloadSession();
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes[1]).toEqual(replacement.request);
        expect(live().title).toBe("Local title");
        expect(live().nodes[0]!.height).toBe(300);
        expect(journal()).toEqual([]);
    });

    test("冲突替换 journal 写入失败保留旧请求与本地编辑，恢复后直接保存原画布", async () => {
        fixture.manualTimers = true;
        edit({ title: "Local title" });
        fixture.remote = { ...base(), title: "Remote title", revision: 8 };
        fixture.saveHook = (key: string, value: string) => {
            if (key !== journalKey || !fixture.writes.length) return;
            if (JSON.parse(value)[0]?.request.mutationId !== fixture.writes[0].mutationId) throw new Error("replacement disk full");
        };
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("replacement disk full");
        expect(live().title).toBe("Local title");
        expect(journal()[0].request).toEqual(fixture.writes[0]);
        expect(fixture.writes).toHaveLength(1);
        fixture.saveHook = undefined;
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.remote.title).toBe("Local title");
        expect(journal()).toEqual([]);
    });

    test("租约申请被拒绝不意味着原画布请求回滚，不清理或替换未知 journal", async () => {
        fixture.manualTimers = true;
        const entry = oldTaskEntry();
        await restoreJournal([entry]);
        fixture.proofError = new ApiError("another window owns text", { status: 409, reason: "canvas_edit_lease_conflict" });
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("another window owns text");
        expect(journal()).toEqual([entry]);
        expect(fixture.writes).toHaveLength(0);
        expect(fixture.reads).toBe(0);
        expect(live().title).toBe("Local title");
        fixture.proofError = undefined;
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes[0]).toEqual(entry.request);
        expect(fixture.remote.title).toBe("Local title");
    });

    test("本地与云端修改同一标题时保留当前标题并保存到原画布", async () => {
        fixture.manualTimers = true;
        edit({ title: "Local title" });
        fixture.remote = { ...base(), revision: 8, title: "Remote title" };
        delete fixture.remote.nodes[0].metadata.assetId;
        await sync.loadCanvasProjectForEditing("canvas");
        expect(live().title).toBe("Local title");
        expect(fixture.remote.title).toBe("Remote title");
        expect(fixture.writes).toHaveLength(0);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.remote.title).toBe("Local title");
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
        expect(fixture.writesById.get("canvas")).toHaveLength(3);
        expect(fixture.remote.title).toBe("Local title");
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
        expect(fixture.writesById.get("canvas")).toHaveLength(3);
        expect(fixture.remote.title).toBe("Local title");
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

    test("journal 显式换绑不补时间 fence，拒绝后按最新基线提交用户的新绑定", async () => {
        const entry = oldTaskEntry();
        entry.prepared.nodes[0]!.metadata!.taskId = "new-task";
        Object.assign(entry.request.operations[1]!.patch!, { "metadata.taskId": "new-task" });
        Object.assign(entry.request.operations[1]!.before!, { "metadata.taskId": "task-1" });
        fixture.remote = taskProject("task-1", "2026-01-01T00:00:02Z");
        await restoreJournal([entry]);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes[0]).toEqual(entry.request);
        expect(fixture.writes).toHaveLength(2);
        expect(fixture.writes[1].mutationId).not.toBe(entry.request.mutationId);
        expect(journal()).toEqual([]);
        expect(fixture.remote.nodes[0].metadata.taskId).toBe("new-task");
        expect(fixture.remote.title).toBe("Local title");
        expect(fixture.receipts.size).toBe(1);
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

    test.each(["task", "prompt"])("%s 冲突不被 fence 吞掉，重建基线后保留当前编辑与云端任务", async (kind) => {
        const entry = oldTaskEntry();
        fixture.remote = taskProject(kind === "task" ? "other-task" : "task-1", "2026-01-01T00:00:02Z", kind === "prompt" ? "Remote prompt" : "Original prompt");
        await restoreJournal([entry]);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toHaveLength(3);
        const fenced = structuredClone(fixture.writes[1]);
        expectFencedRetry(entry.request, fenced);
        expect(fixture.remote.title).toBe("Local title");
        expect(fixture.remote.nodes[0].metadata.prompt).toBe(kind === "prompt" ? "RemoteLocal prompt" : "Local prompt");
        expect(fixture.remote.nodes[0].metadata.taskId).toBe(kind === "task" ? "other-task" : "task-1");
        expect(fixture.remote.nodes[0].metadata.taskUpdatedAt).toBe("2026-01-01T00:00:02Z");
        expect(fixture.receipts.size).toBe(1);
        expect(journal()).toEqual([]);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes).toHaveLength(3);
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

    test("明确拒绝后的重建只替换自身请求，保留恢复期间另一标签追加的同画布请求", async () => {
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
        fixture.errors.set("canvas:1", new ApiError("stale lease", { status: 409, reason: "canvas_edit_lease_conflict" }));
        fixture.beforeFlush = () => fixture.data.set(journalKey, JSON.stringify([...journal(), otherPending]));

        await sync.saveRemoteUserDataNow("canvas");

        expect(journal()).toEqual([otherPending]);
        expect(fixture.writes).toHaveLength(2);
        expect(fixture.writes[1].mutationId).not.toBe(fixture.writes[0].mutationId);
        expect(live().title).toBe("Rejected own draft");
        expect(fixture.remote.title).toBe("Rejected own draft");
    });

    test("刷新时共享缓存已被另一标签确认，原草稿先恢复并按原请求校验后重建保存", async () => {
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
        expect(journal()).toEqual([entry]);
        await sync.saveRemoteUserDataNow("canvas");
        expect(fixture.writes[0]).toEqual(entry.request);
        expect(fixture.remote.title).toBe(prepared.title);
        expect(live().title).toBe(prepared.title);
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
        expect(live().title).toBe(title);
        expect(fixture.remote.title).toBe(title);
        expect(fixture.writes[0]).toEqual(entry.request);
        expect(journal()).toEqual([]);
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

    test("刷新恢复同画布多条请求时逐条确认，明确拒绝的后续草稿重建后保存", async () => {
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

        expect(fixture.writes.slice(0, 2).map((request: { mutationId: string }) => request.mutationId)).toEqual(["first-tab", "second-tab"]);
        expect(fixture.writes).toHaveLength(3);
        expect(fixture.writes[2].mutationId).not.toBe("second-tab");
        expect(fixture.remote.title).toBe(second.prepared.title);
        expect(live().title).toBe(second.prepared.title);
        expect(journal()).toEqual([]);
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

    test("显式采用云端先备份当前草稿且只确认自身请求，不清理另一标签新追加的请求", async () => {
        fixture.manualTimers = true;
        edit({ title: "Own unresolved draft" });
        fixture.editVersions = { image: 1 };
        fixture.errors.set("canvas:1", new ApiError("network unavailable", { status: 503, retryable: true }));
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("network unavailable");
        const own = structuredClone(journal()[0]);
        const other = {
            ...own, request: { ...own.request, mutationId: "other-tab-explicit-recovery" }, editSession: "another-session",
        };
        fixture.beforeFlush = () => fixture.data.set(journalKey, JSON.stringify([...journal(), other]));

        await sync.restoreCanvasCloudVersion("canvas");

        expect(live().title).toBe("Canvas");
        expect(journal()).toEqual([other]);
        expect(fixture.discardedEdits).toEqual([{ id: "canvas", versions: { image: 1 } }]);
        const copies = Object.values(sync.canvasRecoveryExport("canvas").recoveryCopies) as { project?: CanvasProject; journal?: unknown[] }[];
        expect(copies.some((copy) => copy.project?.title === "Own unresolved draft" && JSON.stringify(copy.journal) === JSON.stringify([own]))).toBe(true);
    });

    test("显式恢复备份写入期间继续编辑时保留最新草稿与原请求，等待新快照后再恢复", async () => {
        fixture.manualTimers = true;
        edit({ title: "Own unresolved draft" });
        fixture.errors.set("canvas:1", new ApiError("network unavailable", { status: 503, retryable: true }));
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("network unavailable");
        const own = structuredClone(journal()[0]);
        fixture.saveHook = (key: string) => {
            if (key.startsWith("yingce:canvas-recovery:canvas:")) edit({ title: "Newest editor input" });
        };

        await expect(sync.restoreCanvasCloudVersion("canvas")).rejects.toThrow("检测到新的本地编辑");

        expect(live().title).toBe("Newest editor input");
        expect(journal()).toEqual([own]);
        expect(fixture.discardedEdits).toEqual([]);
    });

    test("分批提交逐批替换自身回执检查点，保留另一标签追加的同画布请求", async () => {
        fixture.manualTimers = true;
        const otherPrepared = { ...base(), title: "Other tab draft" };
        const otherPending = {
            projectId: "canvas",
            request: { mutationId: "other-tab-during-batches", baseRevision: 7, operations: [{ type: "set_field", field: "title", beforeValue: base().title, value: otherPrepared.title }] },
            baseline: base(), prepared: otherPrepared, createdAt: "2026-01-02",
        };
        const nodes = Array.from({ length: 501 }, (_, index) => ({
            ...base().nodes[0]!, id: `new-${index}`, type: "text" as const, metadata: { content: `Text ${index}` },
        }));
        edit({ nodes: [...live().nodes, ...nodes] });
        fixture.afterPostHook = (_id: string, _request: unknown, count: number) => {
            if (count === 1) fixture.data.set(journalKey, JSON.stringify([...journal(), otherPending]));
        };

        await sync.saveRemoteUserDataNow("canvas");

        expect(fixture.writes.map((request: { operations: unknown[] }) => request.operations.length)).toEqual([500, 1]);
        expect(fixture.writes[1].mutationId).not.toBe(fixture.writes[0].mutationId);
        expect(fixture.remote.nodes).toHaveLength(502);
        expect(journal()).toEqual([otherPending]);
    });

    test("分批第二次响应丢失后刷新，只重放该批原ID及正文，再提交剩余操作", async () => {
        fixture.manualTimers = true;
        const nodes = Array.from({ length: 1001 }, (_, index) => ({
            ...base().nodes[0]!, id: `new-${index}`, type: "text" as const, metadata: { content: `Text ${index}` },
        }));
        edit({ nodes: [...live().nodes, ...nodes] });
        fixture.afterPostHook = (_id: string, _request: unknown, count: number) => {
            if (count === 2) throw new Error("second batch response lost");
        };
        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("second batch response lost");
        const checkpoint = structuredClone(journal()[0]);
        expect(checkpoint.request).toEqual(fixture.writes[1]);
        expect(checkpoint.remainingOperations).toHaveLength(1);
        expect(fixture.remote.nodes).toHaveLength(1001);
        fixture.afterPostHook = undefined;
        await reloadSession();

        await sync.saveRemoteUserDataNow("canvas");

        expect(fixture.writes[2]).toEqual(checkpoint.request);
        expect(fixture.writes.map((request: { operations: unknown[] }) => request.operations.length)).toEqual([500, 500, 500, 1]);
        expect(fixture.remote.nodes).toHaveLength(1002);
        expect(journal()).toEqual([]);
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

    test("当前画布持续明确拒绝时保留原草稿和新请求，有界退出等待重试", async () => {
        await initializeTwoCanvases();
        const conflict = new ApiError("Current canvas conflict", { status: 409, reason: "canvas_field_conflict" });
        fixture.writeHook = async () => { throw conflict; };

        await expect(sync.saveRemoteUserDataNow("canvas")).rejects.toThrow("新修改已保留");

        expect(fixture.writeIds).toEqual(["canvas", "canvas", "canvas"]);
        expect(live().title).toBe("Current edit");
        expect(fixture.remote.title).toBe("Canvas");
        expect(journal()).toHaveLength(1);
        expect(journal()[0].localPrepared.title).toBe("Current edit");
        expect(useSyncProgressStore.getState().syncingProjects.canvas).toMatchObject({ phase: "pending", pendingChanges: 1 });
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

    test("已成功提交后的回读与新编辑存在真实字段冲突时，保留原回执请求和本地内容，不自动覆盖云端", async () => {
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
