import { afterAll, afterEach, beforeEach, expect, test } from "bun:test";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";

// Run the production lifecycle and merge logic, isolating React's scheduler and IO.
const dir = mkdtempSync(join(tmpdir(), "canvas-editor-refresh-"));
const root = new URL("../src/", import.meta.url);
const dependencies = join(dir, "dependencies.ts");
const paths: Record<string, string> = {
    "json-canonicalize": import.meta.resolve("json-canonicalize"),
    "@/lib/canvas/agent-canvas-patch": join(dir, "patch.ts"),
    "@/lib/canvas/canvas-sync-rebase": join(dir, "rebase.ts"),
    "@/lib/canvas/canvas-content": fileURLToPath(new URL("lib/canvas/canvas-content.ts", root)),
    "@/lib/canvas/canvas-text-merge": fileURLToPath(new URL("../src/lib/canvas/canvas-text-merge.ts", import.meta.url)),
    "@/lib/canvas/canvas-appearance": join(dir, "appearance.ts"),
    "@/lib/canvas-theme": join(dir, "theme.ts"),
    "@/lib/canvas/canvas-persistent-nodes": join(dir, "persistent-nodes.ts"),
    "@/lib/canvas/canvas-batch-input-signature": fileURLToPath(new URL("lib/canvas/canvas-batch-input-signature.ts", root)),
    "@/services/user-data-sync-media": join(dir, "media.ts"),
};
function copySource(source: string, name: string) {
    const code = readFileSync(new URL(source, root), "utf8");
    const imports = code.replace(/"(@\/[^"]+|react|antd|react-router|json-canonicalize)"/g, (_, specifier: string) => JSON.stringify(paths[specifier] ?? dependencies));
    writeFileSync(join(dir, name), "const setTimeout = () => 1; const clearTimeout = () => {};\n" + imports);
}
writeFileSync(
    dependencies,
    `
export const fixture = { project: undefined, updates: [], listeners: new Set(), hooks: [], cursor: 0, resets: 0, themeChanges: [], navigations: [] };
export const workspacePath = (path) => path;
const sameDeps = (a, b) => a && b && a.length === b.length && a.every((value, index) => Object.is(value, b[index]));
function slot(kind, create) {
    const index = fixture.cursor++;
    const current = fixture.hooks[index] ?? (fixture.hooks[index] = { kind, ...create() });
    if (current.kind !== kind) throw new Error("hook order changed");
    return current;
}
export const useRef = value => slot("ref", () => ({ ref: { current: value } })).ref;
export function useState(initial) {
    const state = slot("state", () => ({ value: typeof initial === "function" ? initial() : initial }));
    return [state.value, next => { state.value = typeof next === "function" ? next(state.value) : next; }];
}
export function useCallback(callback, deps) {
    const state = slot("callback", () => ({}));
    if (!sameDeps(state.deps, deps)) { state.deps = deps; state.callback = callback; }
    return state.callback;
}
export function useMemo(create, deps) {
    const state = slot("memo", () => ({}));
    if (!sameDeps(state.deps, deps)) { state.deps = deps; state.value = create(); }
    return state.value;
}
export function useEffect(effect, deps) {
    const state = slot("effect", () => ({}));
    if (!sameDeps(state.deps, deps)) { state.deps = deps; state.pending = effect; }
}
export function flushEffects() {
    for (const state of fixture.hooks) {
        if (!state.pending) continue;
        state.cleanup?.();
        const effect = state.pending;
        state.pending = undefined;
        state.cleanup = effect();
    }
}
export function dispose() {
    for (const state of fixture.hooks) state.cleanup?.();
    fixture.hooks = [];
    fixture.listeners.clear();
}
const message = { warning: () => {}, error: () => {}, success: () => {} };
const navigate = (...args) => fixture.navigations.push(args);
export const App = { useApp: () => ({ message }) };
export const useNavigate = () => navigate;
export const useLocation = () => ({ state: null });
export const useSkillLibraryAccess = () => false;
export const translate = key => key;
export const markAgentCanvasEntrance = () => {};
export const agentCanvasFocusTargets = () => null;
export const trackSiteTrafficAction = () => {};
export const canvasDraftNavigationState = project => ({ canvasDraft: project });
const updateProject = (id, patch) => { fixture.updates.push({ id, patch }); fixture.project = { ...fixture.project, ...patch }; };
const openProject = () => fixture.project;
const state = () => ({ hydrated: true, projects: [fixture.project], drafts: {}, createDraftProject: () => "new-id", getDraftProject: () => null, materializeDraft: () => {}, updateProject, openProject, renameProject: () => {} });
export const useCanvasStore = Object.assign(selector => selector(state()), { getState: state });
export const useUserStore = selector => selector({ hydrated: true });
export const useCanvasThemeStore = { getState: () => ({ theme: "dark", setTheme: theme => fixture.themeChanges.push(theme) }) };
export const useSyncProgressStore = { getState: () => ({ setProjectProgress: () => {} }) };
export const subscribeAgentCanvasRefresh = listener => { fixture.listeners.add(listener); return () => fixture.listeners.delete(listener); };
export const loadCanvasProjectForEditing = async () => fixture.project;
export const normalizeCanvasNodeTimestamps = nodes => nodes;
export const resetInterruptedGeneration = nodes => nodes;
export const hydrateAssistantImages = () => new Promise(() => {});
export const listAddedSkills = async () => ({ skills: [] });
export const flushCanvasStorePersistence = async () => {};
export const saveRemoteUserDataNow = async () => {};
export const prepareCanvasForCloudAction = async () => ({ source: "saved" });
export const refreshCanvasAfterAgent = async () => {};
export const getCanvasSyncStatus = async () => ({ leases: [], revision: fixture.project.revision });
export const canvasEditLeases = { tick: async () => {}, statusToken: () => undefined, status: () => {} };
export const startCanvasSyncPolling = () => () => {};
export const subscribeCanvasRealtime = () => () => {};
export const getActiveUserScope = () => "editor-test-user";
export const waitForCanvasSync = promise => promise;
export class CanvasSyncPendingError extends Error {
    constructor(message) { super(message); this.name = "CanvasSyncPendingError"; }
}
export const createCanvasProjectWithRemoteSync = async () => ({ id: "new" });
export const deleteCanvasProjectsWithRemoteSync = async () => {};
export const removeCanvasDrawing = async () => {};
export const scopedLocalStorage = { getItem: () => null };
export const resourceIdFromStorageKey = key => key?.startsWith("resource:") ? key.slice(9) : undefined;
export const resourceFileUrl = id => "/api/resources/" + id + "/file";
export const resourceStorageKey = id => "resource:" + id;
const unexpected = () => { throw new Error("unexpected media IO"); };
export const getResourceBlob = unexpected, isResourceUrl = unexpected, uploadResourceFile = unexpected, getImageBlob = unexpected, getMediaBlob = unexpected;
`,
);
copySource("lib/canvas/agent-canvas-patch.ts", "patch.ts");
copySource("lib/canvas/canvas-sync-rebase.ts", "rebase.ts");
copySource("lib/canvas/canvas-appearance.ts", "appearance.ts");
copySource("lib/canvas-theme.ts", "theme.ts");
copySource("lib/canvas/canvas-persistent-nodes.ts", "persistent-nodes.ts");
copySource("services/user-data-sync-media.ts", "media.ts");
copySource("pages/canvas/use-canvas-project-lifecycle.ts", "lifecycle.ts");
const { fixture, flushEffects, dispose } = await import(dependencies);
const { useCanvasProjectLifecycle }: typeof import("@/pages/canvas/use-canvas-project-lifecycle") = await import(join(dir, "lifecycle.ts"));
type Options = Parameters<typeof useCanvasProjectLifecycle>[0];
const base = (): CanvasProject => ({
    id: "canvas",
    revision: 2,
    title: "Canvas",
    nodes: [{ id: "image", type: "image", title: "Original", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { storageKey: "resource:image", content: "/api/resources/image/file" } }] as CanvasProject["nodes"],
    connections: [],
    chatSessions: [],
    activeChatId: null,
    appearance: { mode: "dark" },
    backgroundMode: "dots",
    showImageInfo: false,
    viewport: { x: 20, y: 40, k: 1 },
    previsScenes: [],
    createdAt: "2026-10-15T00:00:00Z",
    updatedAt: "2026-10-15T00:00:00Z",
});
function mount(project = base(), libraryPath = "/canvas") {
    fixture.project = project;
    const options = {
        projectId: project.id,
        libraryPath,
        projectLoaded: true,
        nodes: project.nodes,
        connections: project.connections,
        chatSessions: project.chatSessions,
        activeChatId: project.activeChatId,
        canvasAppearance: project.appearance!,
        backgroundMode: project.backgroundMode,
        showImageInfo: project.showImageInfo,
        viewport: project.viewport,
        nodesRef: { current: project.nodes },
        connectionsRef: { current: project.connections },
        chatSessionsRef: { current: project.chatSessions },
        activeChatIdRef: { current: project.activeChatId },
        viewportRef: { current: project.viewport },
        historyPausedRef: { current: false },
        setProjectLoaded: () => {},
        resetHistory: () => {
            fixture.resets++;
        },
        cleanupAssetImages: () => {},
        cleanupCanvasFiles: () => {},
    } as Options;
    for (const [setter, key] of [
        ["setNodes", "nodes"],
        ["setConnections", "connections"],
        ["setChatSessions", "chatSessions"],
        ["setActiveChatId", "activeChatId"],
        ["setCanvasAppearance", "canvasAppearance"],
        ["setBackgroundMode", "backgroundMode"],
        ["setShowImageInfo", "showImageInfo"],
        ["setViewport", "viewport"],
    ] as const) {
        Object.assign(options, {
            [setter]: (value: unknown) => {
                Object.assign(options, { [key]: typeof value === "function" ? value(options[key]) : value });
            },
        });
    }
    const render = (effects = true) => {
        fixture.cursor = 0;
        const result = useCanvasProjectLifecycle({ ...options });
        if (effects) flushEffects();
        return result;
    };
    render();
    render();
    fixture.updates = [];
    fixture.resets = 0;
    fixture.themeChanges = [];
    const refresh = (incoming: CanvasProject, previous = fixture.project, source: "sync" | "agent" = "sync") => {
        fixture.project = incoming;
        for (const listener of fixture.listeners) listener(incoming, previous, source);
    };
    return { options, render, refresh };
}
const session = (id: string) => ({ id, title: id, messages: [], createdAt: 1, updatedAt: 1 }) as CanvasProject["chatSessions"][number];
function remoteRoot(previous: CanvasProject): CanvasProject {
    return {
        ...previous,
        revision: previous.revision! + 1,
        nodes: [...previous.nodes.map((node) => ({ ...node, title: "Remote title" })), { ...previous.nodes[0], id: "text", title: "Remote target" }],
        connections: [{ id: "remote-edge", fromNodeId: "image", toNodeId: "text" }],
        chatSessions: [session("remote-chat")],
        activeChatId: "remote-chat",
        appearance: { mode: "light" },
        backgroundMode: "lines",
        showImageInfo: true,
        viewport: { x: -400, y: -200, k: 0.5 },
    };
}
beforeEach(() => {
    fixture.hooks = [];
    fixture.cursor = 0;
    fixture.listeners.clear();
    fixture.navigations = [];
});
afterEach(dispose);
afterAll(() => rmSync(dir, { recursive: true, force: true }));

for (const libraryPath of ["/canvas", "/shop/canvas/cloud", "/teams/team-id/canvas"]) {
    test(`新建草稿与删除返回均保留画布来源 ${libraryPath}`, async () => {
        const lifecycle = mount(base(), libraryPath).render();
        lifecycle.createAndOpenProject();
        await lifecycle.deleteCurrentProject();
        expect(fixture.navigations).toEqual([[`${libraryPath}/new-id`, { state: { canvasDraft: "new-id" } }], [libraryPath]]);
    });
}

test("refresh updates live root state and keeps an unsaved drag in the next persisted edit", () => {
    const before = base();
    const { options, refresh, render } = mount(before);
    options.nodesRef.current = [{ ...before.nodes[0], position: { x: 64, y: 0 } }];
    const incoming = remoteRoot(before);
    refresh(incoming, before);
    expect(options.nodesRef.current[0].title).toBe("Remote title");
    expect(options.nodesRef.current[0].position.x).toBe(64);
    expect(options.connectionsRef.current).toEqual(incoming.connections);
    expect(options.chatSessionsRef.current).toEqual(incoming.chatSessions);
    expect(options.activeChatIdRef.current).toBe("remote-chat");
    expect(options.canvasAppearance.mode).toBe("light");
    expect(options.backgroundMode).toBe("lines");
    expect(options.showImageInfo).toBe(true);
    expect(options.viewportRef.current).toBe(before.viewport);
    expect(options.viewport).toBe(before.viewport);
    expect(fixture.resets).toBe(0);
    render();
    expect(fixture.updates).toHaveLength(1);
    expect(fixture.project.nodes[0].position.x).toBe(64);
    expect(fixture.project.nodes[0].title).toBe("Remote title");
    expect(fixture.project.chatSessions).toEqual(incoming.chatSessions);
    expect(fixture.project.appearance.mode).toBe("light");
    expect(fixture.project.backgroundMode).toBe("lines");
    expect(fixture.project.showImageInfo).toBe(true);
});

test("a refresh without local edits does not save the server projection back as a local edit", () => {
    const before = base();
    const { refresh, render } = mount(before);
    refresh(remoteRoot(before), before);
    render();
    expect(fixture.updates).toEqual([]);
    expect(fixture.resets).toBe(0);
    expect(fixture.themeChanges).toEqual([]);
});

test("locally saved settings survive a remote update from the earlier baseline", () => {
    const before = base();
    const { options, refresh, render } = mount(before);
    options.backgroundMode = "blank";
    render();
    fixture.updates = [];
    refresh({ ...remoteRoot(before), backgroundMode: "dots" }, before);
    expect(options.backgroundMode).toBe("blank");
    render();
    expect(fixture.updates).toHaveLength(1);
    expect(fixture.project.backgroundMode).toBe("blank");
    expect(fixture.project.activeChatId).toBe("remote-chat");
});

test("an uncommitted local chat edit survives a remote session addition", () => {
    const before = { ...base(), chatSessions: [session("shared-chat")], activeChatId: "shared-chat" };
    const { options, refresh, render } = mount(before);
    options.chatSessionsRef.current = [{ ...before.chatSessions[0], title: "Local chat title" }];
    const incoming = { ...before, chatSessions: [...before.chatSessions, session("remote-chat")] };
    refresh(incoming, before);
    expect(options.chatSessionsRef.current.map((chat) => chat.id)).toEqual(["shared-chat", "remote-chat"]);
    expect(options.chatSessionsRef.current[0].title).toBe("Local chat title");
    render();
    expect(fixture.updates).toHaveLength(1);
    expect(fixture.project.chatSessions[0].title).toBe("Local chat title");
    expect(fixture.project.chatSessions[1].id).toBe("remote-chat");
});

test("a real node conflict leaves every editor ref and root field untouched", () => {
    const before = base();
    const { options, refresh } = mount(before);
    const local = [{ ...before.nodes[0], title: "Local title" }];
    options.nodesRef.current = local;
    expect(() => refresh(remoteRoot(before), before, "agent")).toThrow("冲突");
    expect(options.nodesRef.current).toBe(local);
    expect(options.chatSessionsRef.current).toBe(before.chatSessions);
    expect(options.activeChatIdRef.current).toBeNull();
    expect(options.canvasAppearance.mode).toBe("dark");
    expect(options.backgroundMode).toBe("dots");
    expect(fixture.themeChanges).toEqual([]);
});

test("hydrating the same resource cannot conflict with the server merge", () => {
    const before = base();
    before.nodes[0].metadata!.content = "https://cdn.example.com/image.png";
    const { options, refresh } = mount(before);
    options.nodesRef.current = [{ ...before.nodes[0], metadata: { ...before.nodes[0].metadata, content: "blob:decoded-image" } }];
    const incoming = remoteRoot(before);
    incoming.nodes[0].metadata = { ...incoming.nodes[0].metadata, content: "/api/resources/image/file" };
    expect(() => refresh(incoming, before)).not.toThrow();
    expect(options.nodesRef.current[0].title).toBe("Remote title");
    expect(options.nodesRef.current[0].metadata?.storageKey).toBe("resource:image");
});

test("changing the resource identity on both sides still fails without updating editor refs", () => {
    const before = base();
    const { options, refresh } = mount(before);
    const local = [{ ...before.nodes[0], metadata: { storageKey: "resource:local-image", content: "/api/resources/local-image/file" } }];
    options.nodesRef.current = local;
    const incoming = remoteRoot(before);
    incoming.nodes[0].metadata = { storageKey: "resource:remote-image", content: "/api/resources/remote-image/file" };
    expect(() => refresh(incoming, before, "agent")).toThrow("冲突");
    expect(options.nodesRef.current).toBe(local);
    expect(options.chatSessionsRef.current).toBe(before.chatSessions);
    expect(options.canvasAppearance.mode).toBe("dark");
});

// The current sync contract rebases in place; it no longer emits a recovery
// event that replaces the editor from a backup and resets its history.
test.each([true, false])("sync refresh preserves local input and merges remote root fields (already persisted: %s)", (persisted) => {
    const before = base();
    before.nodes[0].title = "Scene:";
    const { options, refresh, render } = mount(before);
    options.nodesRef.current = [{ ...before.nodes[0], title: "Scene:local" }];
    options.nodes = options.nodesRef.current;
    render(persisted);
    fixture.updates = [];
    const incoming = remoteRoot(before);
    incoming.nodes[0].title = "Scene:remote";
    refresh(incoming, before, "sync");
    expect(options.nodesRef.current[0].title).toBe("Scene:remotelocal");
    expect(options.connectionsRef.current).toEqual(incoming.connections);
    expect(options.chatSessionsRef.current).toEqual(incoming.chatSessions);
    expect(options.activeChatIdRef.current).toBe("remote-chat");
    expect(options.canvasAppearance.mode).toBe("light");
    expect(options.backgroundMode).toBe("lines");
    expect(options.showImageInfo).toBe(true);
    expect(options.viewportRef.current).toBe(before.viewport);
    expect(fixture.resets).toBe(0);
    render();
    expect(fixture.updates).toHaveLength(1);
    expect(fixture.project.nodes[0].title).toBe("Scene:remotelocal");
});

test("sync refresh merges concurrent authored text while preserving unpersisted editor input", () => {
    const before = base();
    before.nodes[0]!.title = "场景：";
    const { options, refresh, render } = mount(before);
    const latest = [{ ...before.nodes[0]!, title: "场景：乙" }];
    options.nodesRef.current = latest;
    options.nodes = latest;
    render(false);
    const incoming = { ...before, revision: 3, nodes: [{ ...before.nodes[0]!, title: "场景：甲" }] };

    refresh(incoming, before, "sync");

    expect(options.nodesRef.current[0]!.title).toBe("场景：甲乙");
    expect(fixture.resets).toBe(0);
    render();
    expect(fixture.project.nodes[0]!.title).toBe("场景：甲乙");
});
