import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import localforage from "localforage";
import { apiClient } from "@/services/api/request";
import { setActiveUserScope } from "@/lib/user-scope";
import { deleteCanvasProjectsWithRemoteSync, initializeRemoteUserDataSession, loadCanvasProjectForEditing, resetRemoteUserDataSync } from "@/services/user-data-sync";
import { flushCanvasStorePersistence, useCanvasStore, type CanvasProject } from "@/stores/canvas/use-canvas-store";
import { flushAssetStorePersistence, useAssetStore } from "@/stores/use-asset-store";

const originalWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
const originalAdapter = apiClient.defaults.adapter;
const originalGet = localforage.getItem;
const originalSet = localforage.setItem;
const originalRemove = localforage.removeItem;
const disk = new Map<string, unknown>();
let scope: string;
let sequence = 0;

function canvasProject(id: string, title = id): CanvasProject {
    return {
        id,
        revision: 1,
        title,
        createdAt: "2026-10-15",
        updatedAt: "2026-10-15",
        nodes: [],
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
    scope = `m090-scope-${++sequence}`;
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

describe("M090 user-data-sync 删除清理与切号基线校验", () => {
    test("06-004 删除画布后清理待同步 journal 与已确认基线", async () => {
        const baseline = canvasProject("canvas", "baseline");
        const prepared = canvasProject("canvas", "updated");
        disk.set(
            `yingce:canvas-mutation-journal:user:${scope}`,
            JSON.stringify([
                {
                    projectId: "canvas",
                    request: { mutationId: "m1", operations: [{ type: "set_field", field: "title", value: "updated", beforeValue: "baseline" }] },
                    baseline,
                    prepared,
                    localPrepared: prepared,
                    createdAt: "2026-10-15T00:00:00.000Z",
                },
            ]),
        );
        disk.set(`yingce:canvas-confirmed-baselines:user:${scope}`, JSON.stringify([baseline]));
        useCanvasStore.setState({ projects: [baseline] });
        await initializeRemoteUserDataSession("u");
        apiClient.defaults.adapter = async (config) => {
            if (String(config.url) === "/canvas-projects/canvas" && config.method === "delete") return ok(config, { id: "canvas" });
            throw new Error(`unexpected request: ${config.method} ${config.url}`);
        };

        await deleteCanvasProjectsWithRemoteSync(["canvas"]);

        const journal = JSON.parse(String(disk.get(`yingce:canvas-mutation-journal:user:${scope}`) || "[]")) as Array<{ projectId: string }>;
        const baselines = JSON.parse(String(disk.get(`yingce:canvas-confirmed-baselines:user:${scope}`) || "[]")) as Array<{ id: string }>;
        expect(journal.some((entry) => entry.projectId === "canvas")).toBe(false);
        expect(baselines.some((entry) => entry.id === "canvas")).toBe(false);
    });

    test("06-006 flush 期间切号不会把旧基线写入新账号 scope", async () => {
        const otherScope = `${scope}-other`;
        await initializeRemoteUserDataSession("u");
        apiClient.defaults.adapter = async (config) => {
            if (String(config.url) === "/canvas-projects/canvas" && config.method === "get") return ok(config, { project: canvasProject("canvas") });
            throw new Error(`unexpected request: ${config.method} ${config.url}`);
        };
        let switched = false;
        localforage.setItem = (async (key: string, value: unknown) => {
            if (!switched && String(key) === `yingce:canvas_store:user:${scope}`) {
                switched = true;
                setActiveUserScope(otherScope);
            }
            disk.set(key, value);
            return value;
        }) as typeof localforage.setItem;

        await expect(loadCanvasProjectForEditing("canvas")).rejects.toThrow("账号已切换");
        expect(disk.has(`yingce:canvas-confirmed-baselines:user:${otherScope}`)).toBe(false);
    });
});
