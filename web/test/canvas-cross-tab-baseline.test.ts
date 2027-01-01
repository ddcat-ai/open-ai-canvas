import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import localforage from "localforage";
import { apiClient } from "@/services/api/request";
import { setActiveUserScope } from "@/lib/user-scope";
import { initializeRemoteUserDataSession, loadCanvasProjectForEditing, resetRemoteUserDataSync, saveRemoteUserDataNow, usableCanvasBaseline } from "@/services/user-data-sync";
import { flushCanvasStorePersistence, useCanvasStore, type CanvasProject } from "@/stores/canvas/use-canvas-store";
import { flushAssetStorePersistence, useAssetStore } from "@/stores/use-asset-store";
import { CanvasNodeType } from "@/types/canvas";

const originalWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
const originalAdapter = apiClient.defaults.adapter;
const originalGet = localforage.getItem;
const originalSet = localforage.setItem;
const originalRemove = localforage.removeItem;
const disk = new Map<string, unknown>();
let scope = "";
let seq = 0;

function makeNode(id: string, content: string, updatedAt = "2026-12-17T08:00:00.000Z"): CanvasProject["nodes"][number] {
    return {
        id,
        type: CanvasNodeType.Text,
        position: { x: 0, y: 0 },
        width: 240,
        height: 120,
        title: id,
        updatedAt,
        metadata: { content },
    } as never;
}

function makeCanvas(id: string, revision: number, nodes: CanvasProject["nodes"], remoteContentHash?: string): CanvasProject {
    return {
        id,
        revision,
        ...(remoteContentHash ? { remoteContentHash } : {}),
        title: "跨标签页测试画布",
        createdAt: "2026-12-17T08:00:00.000Z",
        updatedAt: "2026-12-17T08:05:00.000Z",
        nodes,
        connections: [],
        chatSessions: [],
        activeChatId: null,
        backgroundMode: "dots",
        showImageInfo: false,
        viewport: { x: 0, y: 0, k: 1 },
        previsScenes: [],
    } as CanvasProject;
}

function ok(config: unknown, data: unknown) {
    return { config, status: 200, statusText: "", headers: {}, data: { code: 0, data, msg: "ok" } };
}

beforeEach(() => {
    resetRemoteUserDataSync();
    disk.clear();
    scope = `cross-tab-scope-${++seq}`;
    const storage = new Map<string, string>();
    Object.defineProperty(globalThis, "window", {
        configurable: true,
        value: {
            setTimeout: (cb: () => void, ms: number) => setTimeout(cb, ms),
            clearTimeout: (id: number) => clearTimeout(id),
            localStorage: {
                getItem: (k: string) => storage.get(k) ?? null,
                setItem: (k: string, v: string) => storage.set(k, v),
                removeItem: (k: string) => storage.delete(k),
            },
            addEventListener: () => {},
            removeEventListener: () => {},
        },
    });
    localforage.getItem = (async (key: string) => disk.get(key) ?? null) as typeof localforage.getItem;
    localforage.setItem = (async (key: string, value: unknown) => {
        disk.set(key, value);
        return value;
    }) as typeof localforage.setItem;
    localforage.removeItem = async (key: string) => {
        disk.delete(key);
    };
    setActiveUserScope(scope);
    useCanvasStore.setState({ projects: [] });
    useAssetStore.setState({ assets: [] });
});

afterEach(async () => {
    await flushCanvasStorePersistence();
    await flushAssetStorePersistence();
    resetRemoteUserDataSync();
    apiClient.defaults.adapter = originalAdapter;
    localforage.getItem = originalGet;
    localforage.setItem = originalSet;
    localforage.removeItem = originalRemove;
    if (originalWindow) Object.defineProperty(globalThis, "window", originalWindow);
    else Reflect.deleteProperty(globalThis, "window");
});

describe("OPS-20261217-01 cross-tab canvas baseline isolation", () => {
    test("usableCanvasBaseline rejects mismatched revision or remoteContentHash", () => {
        const base = makeCanvas("c1", 2810, [makeNode("n1", "A"), makeNode("n2", "B")], "hash-2810");
        const staleLocal = makeCanvas("c1", 2800, [makeNode("n1", "A-local")], "hash-2800");
        expect(usableCanvasBaseline(base, staleLocal)).toBeUndefined();
        expect(usableCanvasBaseline(base, makeCanvas("c1", 2810, [makeNode("n1", "A-local")], "hash-other"))).toBeUndefined();
        expect(usableCanvasBaseline(base, makeCanvas("c1", 2810, [makeNode("n1", "A-local")], "hash-2810"))).toBe(base);
    });

    test("stale tab with newer shared baseline reconciles cloud nodes instead of emitting remove_node", async () => {
        let cloud = makeCanvas("c1", 2, [makeNode("n1", "原始文本", "2026-12-17T08:00:00.000Z"), makeNode("n2", "另一标签页新增节点", "2026-12-17T08:03:00.000Z")]);
        const submittedOperations: Array<Record<string, unknown>> = [];
        apiClient.defaults.adapter = async (config) => {
            const url = String(config.url || "");
            const method = String(config.method || "get").toLowerCase();
            if (method === "get" && url.startsWith("/canvas-projects/c1")) {
                return ok(config, { project: cloud });
            }
            if (method === "patch" && url === "/canvas-projects/c1/operations") {
                const body = typeof config.data === "string" ? JSON.parse(config.data) : config.data;
                submittedOperations.push(...(body.operations || []));
                cloud = {
                    ...cloud,
                    revision: cloud.revision + 1,
                    nodes: cloud.nodes.map((node) => {
                        const patchOp = (body.operations || []).find((op: any) => op.type === "patch_node" && op.id === node.id);
                        return patchOp?.patch?.["metadata.content"] ? { ...node, metadata: { ...(node.metadata as any), content: patchOp.patch["metadata.content"] } } : node;
                    }),
                };
                return ok(config, { project: { id: cloud.id, title: cloud.title, revision: cloud.revision, createdAt: cloud.createdAt, updatedAt: cloud.updatedAt } });
            }
            throw new Error(`Unexpected request: ${method.toUpperCase()} ${url}`);
        };

        // Tab B loads rev 2 (n1 + n2) and writes the shared confirmed baseline into IndexedDB.
        await initializeRemoteUserDataSession("u");
        await loadCanvasProjectForEditing("c1");

        // Simulate stale Tab A initializing from the shared IndexedDB baseline (rev 2: n1 + n2),
        // while Tab A's local draft is still at rev 1 (only n1 edited locally; n2 absent).
        resetRemoteUserDataSync();
        const staleTabLocal = makeCanvas("c1", 1, [makeNode("n1", "旧标签页本地修改", "2026-12-17T08:06:00.000Z")], "stale-hash-rev1");
        useCanvasStore.setState({ projects: [staleTabLocal] });
        await initializeRemoteUserDataSession("u");
        useCanvasStore.setState({ projects: [{ ...staleTabLocal, updatedAt: "2026-12-17T08:07:00.000Z" }] });
        await saveRemoteUserDataNow("c1");

        expect(submittedOperations.filter((op) => op.type === "remove_node")).toHaveLength(0);
        const finalNodes = useCanvasStore.getState().openProject("c1")?.nodes || [];
        expect(finalNodes.map((node) => node.id).sort()).toEqual(["n1", "n2"]);
        expect((finalNodes.find((node) => node.id === "n1")?.metadata as any)?.content).toBe("旧标签页本地修改");
    });
});
