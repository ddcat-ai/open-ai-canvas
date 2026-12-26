import { afterEach, beforeEach, expect, test } from "bun:test";
import localforage from "localforage";
import { setActiveUserScope } from "@/lib/user-scope";
import { flushCanvasStorePersistence, useCanvasStore, withCanvasStorePersistenceSuppressed } from "@/stores/canvas/use-canvas-store";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

const originalWindow = globalThis.window;
const originalGet = localforage.getItem;
const originalSet = localforage.setItem;
const originalRemove = localforage.removeItem;
const originalKeys = localforage.keys;
const disk = new Map<string, unknown>();
const local = new Map<string, string>();
let sequence = 0;
let scope: string;

beforeEach(async () => {
    disk.clear();
    local.clear();
    scope = `canvas-journal-audit-${++sequence}`;
    Object.defineProperty(globalThis, "window", {
        configurable: true,
        value: {
            addEventListener: () => {},
            removeEventListener: () => {},
            localStorage: {
                getItem: (key: string) => local.get(key) ?? null,
                setItem: (key: string, value: string) => local.set(key, value),
                removeItem: (key: string) => local.delete(key),
                key: (index: number) => [...local.keys()][index] ?? null,
                get length() {
                    return local.size;
                },
            },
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
    localforage.keys = async () => [...disk.keys()];
    setActiveUserScope(scope);
    withCanvasStorePersistenceSuppressed(() => useCanvasStore.setState({ projects: [], drafts: {} }));
    await useCanvasStore.persist.rehydrate();
    await flushCanvasStorePersistence();
});

afterEach(async () => {
    await flushCanvasStorePersistence();
    localforage.getItem = originalGet;
    localforage.setItem = originalSet;
    localforage.removeItem = originalRemove;
    localforage.keys = originalKeys;
    Object.defineProperty(globalThis, "window", { configurable: true, value: originalWindow });
});

test("接近 450KB 的画布先写入 IndexedDB journal 而不是 localStorage，刷新后可恢复", async () => {
    const store = useCanvasStore.getState();
    const id = store.createProject("大画布");
    const big = "x".repeat(420_000);
    store.updateProject(id, {
        nodes: [{ id: "big", type: CanvasNodeType.Text, title: "big.txt", position: { x: 0, y: 0 }, width: 200, height: 100, metadata: { content: big } } as CanvasNodeData],
    });

    for (let attempt = 0; attempt < 100 && ![...disk.keys()].some((key) => key.includes("canvas_store_journal")); attempt += 1) await new Promise((resolve) => setTimeout(resolve, 5));
    expect([...disk.keys()].some((key) => key.includes("canvas_store_journal"))).toBe(true);
    expect([...local.keys()].some((key) => key.includes("canvas_store_journal"))).toBe(false);

    withCanvasStorePersistenceSuppressed(() => useCanvasStore.setState({ projects: [] }));
    await useCanvasStore.persist.rehydrate();
    const restored = useCanvasStore.getState().openProject(id);
    expect(restored?.nodes[0]?.metadata?.content).toBe(big);
});
