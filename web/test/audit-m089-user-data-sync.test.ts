import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import localforage from "localforage";
import { apiClient } from "@/services/api/request";
import { setActiveUserScope } from "@/lib/user-scope";
import { hasRemoteUserDataSyncSession, initializeRemoteUserDataSession, loadCanvasProjectForEditing, resetRemoteUserDataSync, saveRemoteUserDataNow } from "@/services/user-data-sync";
import { flushCanvasStorePersistence, useCanvasStore, type CanvasProject } from "@/stores/canvas/use-canvas-store";
import { flushAssetStorePersistence, useAssetStore, type Asset } from "@/stores/use-asset-store";
import { CanvasNodeType } from "@/types/canvas";

const originalWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
const originalAdapter = apiClient.defaults.adapter;
const originalGet = localforage.getItem;
const originalSet = localforage.setItem;
const originalRemove = localforage.removeItem;
const disk = new Map<string, unknown>();
let scope: string;
let sequence = 0;
let timers: Array<{ callback: () => void; delay: number }> = [];
let manualTimers = false;

function canvasProject(id: string, nodes: CanvasProject["nodes"] = []): CanvasProject {
    return {
        id,
        revision: 1,
        title: id,
        createdAt: "2026-10-15",
        updatedAt: "2026-10-15",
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

function textAsset(id: string): Asset {
    return {
        id,
        kind: "text",
        title: id,
        coverUrl: "",
        tags: [],
        createdAt: "2026-09-21T00:00:00.000Z",
        updatedAt: "2026-09-21T00:00:00.000Z",
        data: { content: "测试素材" },
    } as Asset;
}

function ok(config: unknown, data: unknown) {
    return { config, status: 200, statusText: "", headers: {}, data: { code: 0, data, msg: "ok" } };
}

beforeEach(() => {
    resetRemoteUserDataSync();
    disk.clear();
    timers = [];
    manualTimers = false;
    scope = `m089-scope-${++sequence}`;
    const storage = new Map<string, string>();
    Object.defineProperty(globalThis, "window", {
        configurable: true,
        value: {
            setTimeout: (callback: () => void, delay: number) => {
                if (!manualTimers) return setTimeout(callback, delay);
                timers.push({ callback, delay });
                return timers.length;
            },
            clearTimeout: (id: number) => {
                if (!manualTimers) clearTimeout(id);
            },
            localStorage: {
                getItem: (key: string) => storage.get(key) ?? null,
                setItem: (key: string, value: string) => storage.set(key, value),
                removeItem: (key: string) => storage.delete(key),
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
    else delete (globalThis as { window?: unknown }).window;
});

describe("M089 user-data-sync 初始化与错误上抛", () => {
    test("06-001 同批次有脏画布时，素材写失败仍会抛出", async () => {
        await initializeRemoteUserDataSession("u");
        const project = canvasProject("canvas", [{ id: "node", type: CanvasNodeType.Image, title: "img", position: { x: 0, y: 0 }, width: 10, height: 10, metadata: { assetId: "a1" } } as never]);
        useCanvasStore.setState({ projects: [project] });
        useAssetStore.setState({ assets: [textAsset("a1")] });
        apiClient.defaults.adapter = async (config) => {
            if (String(config.url) === "/assets/a1" && config.method === "put") {
                return { config, status: 403, statusText: "", headers: {}, data: { code: 403, reason: "forbidden", msg: "forbidden" } };
            }
            throw new Error(`unexpected request: ${config.method} ${config.url}`);
        };

        await expect(saveRemoteUserDataNow()).rejects.toThrow();
    });

    test("06-002 初始化失败后标记失败并退避重试，成功建立会话", async () => {
        manualTimers = true;
        useCanvasStore.setState({ projects: [canvasProject("canvas")] });
        let rejectFirst = true;
        localforage.getItem = (async (key: string) => {
            if (rejectFirst && String(key).includes("canvas-mutation-journal")) {
                rejectFirst = false;
                throw new Error("IndexedDB 读取失败");
            }
            return disk.get(key) ?? null;
        }) as typeof localforage.getItem;

        await expect(initializeRemoteUserDataSession("u")).rejects.toThrow();
        expect(hasRemoteUserDataSyncSession()).toBe(false);
        expect(timers).toHaveLength(1);

        timers.shift()!.callback();
        await new Promise((resolve) => setTimeout(resolve, 20));
        expect(hasRemoteUserDataSyncSession()).toBe(true);
    });

    test("06-003 初始化期间的编辑加载等待初始化完成后再执行", async () => {
        const events: string[] = [];
        let release!: () => void;
        const gate = new Promise<void>((resolve) => {
            release = resolve;
        });
        localforage.getItem = (async (key: string) => {
            events.push("get-start");
            if (String(key).includes("canvas-mutation-journal")) await gate;
            events.push("get-end");
            return disk.get(key) ?? null;
        }) as typeof localforage.getItem;
        apiClient.defaults.adapter = async (config) => {
            if (String(config.url) === "/canvas-projects/canvas" && config.method === "get") {
                events.push("canvas-get");
                return ok(config, { project: canvasProject("canvas") });
            }
            throw new Error(`unexpected request: ${config.method} ${config.url}`);
        };

        const init = initializeRemoteUserDataSession("u");
        await new Promise((resolve) => setTimeout(resolve, 5));
        const load = loadCanvasProjectForEditing("canvas");
        await new Promise((resolve) => setTimeout(resolve, 10));
        expect(events).not.toContain("canvas-get");
        release();
        await init;
        await load;
        expect(events.indexOf("canvas-get")).toBeGreaterThan(events.indexOf("get-end"));
    });
});
