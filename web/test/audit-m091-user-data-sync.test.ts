import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import localforage from "localforage";
import { apiClient } from "@/services/api/request";
import { setActiveUserScope } from "@/lib/user-scope";
import { deleteCanvasProjectsWithRemoteSync, initializeRemoteUserDataSession, resetRemoteUserDataSync, saveRemoteUserDataNow } from "@/services/user-data-sync";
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

function imageNode(id: string, assetId: string) {
    return { id, type: CanvasNodeType.Image, title: id, position: { x: 0, y: 0 }, width: 10, height: 10, metadata: { assetId } } as never;
}

function textAsset(id: string, title: string, canvasId: string, updatedAt = "2026-09-21T00:00:00.000Z"): Asset {
    return {
        id,
        kind: "text",
        title,
        coverUrl: "",
        tags: [],
        createdAt: "2026-09-21T00:00:00.000Z",
        updatedAt,
        status: "confirmed",
        metadata: { canvasId },
        data: { content: "测试素材" },
    } as Asset;
}

function ok(config: unknown, data: unknown) {
    return { config, status: 200, statusText: "", headers: {}, data: { code: 0, data, msg: "ok" } };
}

beforeEach(() => {
    resetRemoteUserDataSync();
    disk.clear();
    scope = `m091-scope-${++sequence}`;
    const storage = new Map<string, string>();
    Object.defineProperty(globalThis, "window", {
        configurable: true,
        value: {
            setTimeout: globalThis.setTimeout,
            clearTimeout: globalThis.clearTimeout,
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

describe("M091 user-data-sync 删除归档与冲突恢复", () => {
    test("06-007 登录态删除画布同样归档素材，仍被其他画布引用的素材保留", async () => {
        const deleted = canvasProject("deleted", [imageNode("n1", "a1"), imageNode("n2", "a2")]);
        const keep = canvasProject("keep", [imageNode("n3", "a2")]);
        const a1 = textAsset("a1", "归档素材", "deleted");
        const a2 = textAsset("a2", "保留素材", "deleted");
        useCanvasStore.setState({ projects: [deleted, keep] });
        useAssetStore.setState({ assets: [a1, a2] });
        await initializeRemoteUserDataSession("u");
        apiClient.defaults.adapter = async (config) => {
            const url = String(config.url);
            if (url === "/canvas-projects/deleted" && config.method === "delete") return ok(config, { id: "deleted" });
            if (url === "/assets/a1" && config.method === "get") return ok(config, { asset: a1 });
            if (url === "/assets/a1" && config.method === "put") return ok(config, { asset: JSON.parse(String(config.data)).asset });
            throw new Error(`unexpected request: ${config.method} ${url}`);
        };

        await deleteCanvasProjectsWithRemoteSync(["deleted"]);

        const assets = useAssetStore.getState().assets;
        expect(assets.find((asset) => asset.id === "a1")?.status).toBe("archived");
        expect(assets.find((asset) => asset.id === "a2")?.status).not.toBe("archived");
    });

    test("06-008 冲突恢复副本落盘失败时保留本地素材并令保存失败", async () => {
        const baseline = textAsset("a1", "原名", "canvas");
        const remote = textAsset("a1", "远端改名", "canvas", "2026-10-20T00:00:00.000Z");
        useAssetStore.setState({ assets: [baseline] });
        await initializeRemoteUserDataSession("u");
        useAssetStore.setState({ assets: [textAsset("a1", "本地编辑", "canvas", "2026-10-21T00:00:00.000Z")] });
        apiClient.defaults.adapter = async (config) => {
            const url = String(config.url);
            if (url === "/assets/a1" && config.method === "get") return ok(config, { asset: remote });
            throw new Error(`unexpected request: ${config.method} ${url}`);
        };
        localforage.setItem = (async (key: string, value: unknown) => {
            if (String(key).includes("canvas-recovery")) throw new Error("IndexedDB 写入失败");
            disk.set(key, value);
            return value;
        }) as typeof localforage.setItem;

        await expect(saveRemoteUserDataNow()).rejects.toThrow();
        expect(useAssetStore.getState().assets.find((asset) => asset.id === "a1")?.title).toBe("本地编辑");
    });
});
