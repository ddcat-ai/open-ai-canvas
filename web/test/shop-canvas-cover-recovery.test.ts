import { afterAll, beforeEach, expect, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import localforage from "localforage";
import { createCanvasNode } from "../src/lib/canvas/canvas-project-domain";
import { setActiveUserScope } from "../src/lib/user-scope";
import { readCanvasProjectCovers } from "../src/pages/shop/shop-canvas-project-actions";
import { addShopCanvasProject, readShopCanvasCoverCandidates, readShopCanvasProjects, shopCanvasProjectLayerKey, watchShopCanvasProjects } from "../src/pages/shop/shop-canvas-projects";
import { copyWorkflowProject, saveShopWorkflow } from "../src/pages/shop/shop-canvas-workflows";
import { fillPendingShopMedia, importShopLayers } from "../src/pages/shop/shop-workflow-import";
import type { CanvasLayer } from "../src/pages/shop/shop-workflow-layer";
import { http } from "../src/services/api/request";
import { useCanvasStore, withCanvasStorePersistenceSuppressed } from "../src/stores/canvas/use-canvas-store";
import type { CanvasNodeData } from "../src/types/canvas";

const dom = new Window({ url: "http://localhost" });
const previous = Object.getOwnPropertyDescriptor(globalThis, "window");
Object.defineProperty(globalThis, "window", { configurable: true, value: dom });
const values = new Map<string, string>();
const read = spyOn(localforage, "getItem").mockImplementation(async (key) => (values.get(key) as never) || null);
const write = spyOn(localforage, "setItem").mockImplementation(async (_key, value) => value);
const get = spyOn(http, "get");
const post = spyOn(http, "post");
const { recoverCanvasCoverNodes, readLegacyShopLayers, hasPendingVideo } = await import("../src/pages/shop/shop-canvas-cover-recovery");
const task = { type: "canvas_image", prompt: "test", attempts: 1, createdAt: "2026-11-26T00:00:00Z", updatedAt: "2026-11-26T00:00:00Z" };
beforeEach(() => {
    values.clear();
    dom.localStorage.clear();
    get.mockReset();
    post.mockReset();
    setActiveUserScope("owner");
});

test("工作流快照写入失败或超时不新增卡片，正常写入后才登记项目", async () => {
    const template = { id: "template", name: "商品", nodes: [] };
    write.mockRejectedValueOnce(new Error("quota"));
    await expect(copyWorkflowProject("owner", "owner", template)).rejects.toThrow("quota");
    write.mockImplementationOnce(() => new Promise<never>(() => {}));
    await expect(copyWorkflowProject("owner", "owner", template)).rejects.toThrow("保存超时");
    expect(readShopCanvasProjects("owner")).toEqual([]);
    read.mockRejectedValueOnce(new Error("offline"));
    await expect(saveShopWorkflow("owner", template)).rejects.toThrow("offline");
    const project = await copyWorkflowProject("owner", "owner", template);
    expect(readShopCanvasProjects("owner")).toEqual([project]);
    expect(write).toHaveBeenCalledWith(`${shopCanvasProjectLayerKey("owner", project.id)}:user:owner`, "[]");
}, 6000);

test("跨页新建合并最新卡片，订阅仅响应当前账号的索引", async () => {
    const a = { id: "a", name: "A", updatedAt: "2026-12-15" };
    const b = { ...a, id: "b", name: "B" };
    const snapshots: string[][] = [];
    const stop = watchShopCanvasProjects("owner", (projects) => snapshots.push(projects.map((item) => item.id)));
    try {
        await addShopCanvasProject("owner", a);
        await addShopCanvasProject("owner", b);
        await addShopCanvasProject("owner", a);
        dom.dispatchEvent(new dom.StorageEvent("storage", { key: "shop-canvas-projects:other" }));
        dom.dispatchEvent(new dom.StorageEvent("storage", { key: "shop-canvas-projects:owner" }));
        expect(snapshots).toEqual([["b", "a"]]);
        expect(readShopCanvasProjects("owner")).toEqual([b, a]);
    } finally {
        stop();
    }
});

test("旧项目保留未完成的生图任务号，清理生图历史后仍可补回空节点，保留用户换图和新任务", async () => {
    const ids = ["running", "offline", "new-job", "failed", "cancelled"];
    const raw = ids.map((id) => ({ id, type: "generation", generationKey: "e:" + id, x: 10, y: 20 }));
    values.set(`${shopCanvasProjectLayerKey("owner", "legacy")}:user:owner`, JSON.stringify(raw));
    values.set("shop-edit-records:user:owner", JSON.stringify(ids.map((id) => ({ id, taskId: id, state: "submitted" }))));
    get.mockImplementation(async (path) => {
        const id = path.split("/").pop();
        if (id === "offline") throw new Error("offline");
        return { ...task, id, status: id === "new-job" ? "running" : id } as never;
    });
    const first = await readLegacyShopLayers("owner", "legacy", {});
    const pendingImages = first.flatMap(({ id, imagePending }) => (imagePending ? [{ id, ...imagePending }] : []));
    expect(pendingImages).toEqual(ids.slice(0, 3).map((id) => ({ id, taskId: id })));
    const { nodes } = importShopLayers(first);
    nodes[1].metadata = { storageKey: "resource:replacement", status: "success" };
    nodes[2].metadata = { taskId: "new-task" };
    values.delete("shop-edit-records:user:owner");
    get.mockResolvedValue({ ...task, id: "running", status: "succeeded", previewUrl: "/api/resources/finished/file" } as never);
    const layers = await readLegacyShopLayers("owner", "legacy", { pendingImages });
    expect(layers.some((layer) => layer.imagePending)).toBe(false);
    const filled = fillPendingShopMedia(nodes, layers);
    expect(filled.map((node) => node.metadata?.storageKey)).toEqual(["resource:finished", "resource:replacement", undefined, undefined, undefined]);
    expect(filled[2]).toBe(nodes[2]);
    expect(get).toHaveBeenCalledTimes(8);
    expect(post).not.toHaveBeenCalled();
});

test("旧草稿、独立复刻配置和普通视频提交回执一起恢复，卡片与导入结果一致", async () => {
    const project = { id: "pending", name: "旧项目", updatedAt: "2026-12-14" };
    const layers = ["chat", "video-replace", "product-video"].map((draftKind) => ({ id: draftKind, draftKind, type: "draft", prompt: "模板", x: 0, y: 0 }));
    Object.assign(layers[1], { videoProjectId: "replication" });
    Object.assign(layers[2], { videoTaskId: "earlier", videoFailed: true });
    values.set(`${shopCanvasProjectLayerKey("owner", project.id)}:user:owner`, JSON.stringify(layers));
    values.set("shop-canvas-drafts:pending:user:owner", JSON.stringify([["chat", { chat: { text: "草稿" } }]]));
    dom.localStorage.setItem("ecv-draft:v1:owner:canvas:pending:video-replace", JSON.stringify({ images: [], notes: "复刻草稿" }));
    values.set("shop-canvas-video:shop-canvas:owner:pending:product-video:user:owner", JSON.stringify({ id: "receipt", draft: { references: [], prompt: "提交提示" }, taskId: "submitted" }));
    get.mockImplementation(async (path) => {
        if (path === "/tasks/submitted") return { ...task, id: "submitted", status: "succeeded", previewUrl: "/api/resources/normal/file" } as never;
        if (path === "/video-replication/projects/replication")
            return {
                status: "completed",
                outputs: [
                    { resourceId: "clip", status: "completed" },
                    { resourceId: "bad", status: "failed" },
                ],
            } as never;
        throw new Error(String(path));
    });
    const restored = await readLegacyShopLayers("owner", project.id);
    const { nodes } = importShopLayers(restored);
    expect(nodes.map((node) => node.metadata?.prompt)).toEqual(["草稿", "复刻草稿", "提交提示"]);
    expect(nodes.map((node) => node.metadata?.storageKey)).toEqual([undefined, "resource:clip", "resource:normal"]);
    expect(nodes.every((node) => !node.metadata?.taskId)).toBe(true);
    expect(restored.some(hasPendingVideo)).toBe(false);
    expect(await readCanvasProjectCovers("owner", "owner", project)).toEqual([
        { kind: "video", resourceId: "clip" },
        { kind: "video", resourceId: "normal" },
    ]);
    expect(post).not.toHaveBeenCalled();
});

test("未完成或暂时读不到的旧视频可重开补回，失败或取消的视频不取封面，不覆盖后来已编辑的结果", async () => {
    const raw = ["running", "unreachable", "failed", "cancelled"].map((id) => ({ id, type: "draft", draftKind: "product-video", videoTaskId: id, x: 0, y: 0 }));
    values.set(`${shopCanvasProjectLayerKey("owner", "reopen")}:user:owner`, JSON.stringify(raw));
    get.mockImplementation(async (path) => {
        const id = path.split("/").pop();
        if (id === "unreachable") throw new Error("offline");
        return { ...task, id, status: id, previewUrl: "/api/resources/ignored/file" } as never;
    });
    const first = await readLegacyShopLayers("owner", "reopen");
    const pending = first.filter(hasPendingVideo).map((node) => node.id);
    expect(pending).toEqual(["running", "unreachable"]);
    const { nodes } = importShopLayers(first);
    expect(nodes.every((node) => !node.metadata?.storageKey)).toBe(true);
    nodes[1].metadata = { storageKey: "resource:replacement", status: "success" };
    get.mockResolvedValue({ ...task, id: "running", status: "succeeded", previewUrl: "/api/resources/recovered/file" } as never);
    const next = await readLegacyShopLayers("owner", "reopen", { pendingVideoIds: pending, pendingImages: [] });
    expect(next.some(hasPendingVideo)).toBe(false);
    const filled = fillPendingShopMedia(nodes, next);
    expect(filled.map((node) => node.metadata?.storageKey)).toEqual(["resource:recovered", "resource:replacement", undefined, undefined]);
    expect(nodes[0].metadata?.storageKey).toBeUndefined();
    expect(get).toHaveBeenCalledTimes(6);
    expect(post).not.toHaveBeenCalled();
});
afterAll(() => {
    for (const spy of [read, write, get, post]) spy.mockRestore();
    if (previous) Object.defineProperty(globalThis, "window", previous);
    else Reflect.deleteProperty(globalThis, "window");
    dom.happyDOM.abort();
});

test("a task completed away from the canvas supplies a cover without rewriting nodes or submitting", async () => {
    values.set("shop-edit-records:user:owner", JSON.stringify([{ id: "edit", taskId: "original-task", state: "submitted" }]));
    get.mockResolvedValue({ ...task, id: "original-task", status: "succeeded", previewUrl: "/api/resources/finished/file" } as never);
    const nodes = [{ id: "node", type: "generation", generationKey: "e:edit" }];
    const recovered = await recoverCanvasCoverNodes("owner", nodes);
    expect(recovered[0].resourceId).toBe("finished");
    expect(nodes[0]).not.toHaveProperty("resourceId");
    expect(post).not.toHaveBeenCalled();
    expect(get).toHaveBeenCalledTimes(1);
});

test("batch output recovery is exact and a deleted/unrelated result is not added", async () => {
    values.set(
        "ecommerce-tryon-batches:user:owner",
        JSON.stringify([
            {
                id: "batch",
                fn: "outfit",
                jobs: [
                    { key: "job", taskId: "matched" },
                    { key: "removed", taskId: "wrong" },
                ],
            },
        ]),
    );
    get.mockResolvedValue({ ...task, id: "matched", status: "succeeded", previewUrl: "/api/resources/output/file" } as never);
    const recovered = await recoverCanvasCoverNodes("owner", [{ id: "node", type: "generation", generationKey: "t:batch:job" }]);
    expect(recovered).toHaveLength(1);
    expect(recovered[0].resourceId).toBe("output");
    expect(get).toHaveBeenCalledTimes(1);
    expect(get.mock.calls[0][0]).toBe("/tasks/matched");
});

test("pending and failed tasks stay without a cover and account changes discard results", async () => {
    values.set("shop-edit-records:user:owner", JSON.stringify([{ id: "edit", taskId: "task", state: "submitted" }]));
    const nodes = [{ id: "node", type: "generation", generationKey: "e:edit" }];
    for (const status of ["running", "failed"]) {
        get.mockResolvedValue({ ...task, id: "task", status, previewUrl: "/api/resources/invalid/file" } as never);
        expect((await recoverCanvasCoverNodes("owner", nodes))[0].resourceId).toBeUndefined();
    }
    get.mockImplementation(async () => {
        setActiveUserScope("other");
        return { ...task, id: "task", status: "succeeded", previewUrl: "/api/resources/private/file" } as never;
    });
    expect(await recoverCanvasCoverNodes("owner", nodes)).toEqual([]);
    expect(post).not.toHaveBeenCalled();
});

async function readUnifiedCovers(nodes: CanvasNodeData[], coverKey: string) {
    const store = useCanvasStore.getState();
    const id = withCanvasStorePersistenceSuppressed(() => store.importProject({ nodes }));
    try {
        return await readCanvasProjectCovers("owner", "owner", { id, name: "统一画布", updatedAt: "2026-12-14", unified: true, coverKey });
    } finally {
        withCanvasStorePersistenceSuppressed(() => store.deleteProjects([id]));
    }
}

test("旧画布仅有普通图片时，存储读取和项目卡片都能找到封面", async () => {
    const project = { id: "image-only", name: "商品", updatedAt: "2026-12-14" };
    const key = shopCanvasProjectLayerKey("owner", project.id);
    values.set(`${key}:user:owner`, JSON.stringify([{ type: "image", resourceId: "product" }]));
    expect(await readShopCanvasCoverCandidates("owner", key)).toEqual(["product"]);
    expect(await readCanvasProjectCovers("owner", "owner", project)).toEqual([{ kind: "image", resourceId: "product" }]);
});

test("项目卡片在旧画布导入前后都按自定义封面、生成图片、已有图片和成功视频的顺序降级", async () => {
    const project = { id: "legacy", name: "旧画布", updatedAt: "2026-12-14", coverKey: "shop-canvas-cover:manual" };
    const layers: CanvasLayer[] = [
        { id: "video", type: "video", videoProjectId: "job", resourceId: "clip", x: 0, y: 0 },
        { id: "input", type: "image", resourceId: "product", x: 10, y: 0 },
        { id: "output", type: "generation", generationKey: "e:edit", resourceId: "result", x: 20, y: 0 },
        { id: "copy", type: "image", resourceId: "product", x: 30, y: 0 },
        { id: "failed", type: "video", videoTaskId: "failed-job", videoFailed: true, resourceId: "failed-clip", x: 40, y: 0 },
    ];
    values.set(`${shopCanvasProjectLayerKey("owner", project.id)}:user:owner`, JSON.stringify(layers));
    values.set(`${project.coverKey}:user:owner`, "data:image/webp;base64,YQ==");
    const expected = [
        { kind: "custom", src: "data:image/webp;base64,YQ==" },
        { kind: "image", resourceId: "result" },
        { kind: "image", resourceId: "product" },
        { kind: "video", resourceId: "clip" },
    ];
    expect(await readCanvasProjectCovers("owner", "owner", project)).toEqual(expected);
    expect(await readUnifiedCovers(importShopLayers(layers).nodes, project.coverKey)).toEqual(expected);
});

test("统一画布卡片跳过失败和进行中的视频，按资源去重并优先使用生成图片", async () => {
    const position = { x: 0, y: 0 };
    const nodes = [
        createCanvasNode("video", position, { storageKey: "resource:failed", status: "error", taskStatus: "failed" }),
        createCanvasNode("video", position, { storageKey: "resource:pending", status: "loading", taskStatus: "running" }),
        createCanvasNode("video", position, { storageKey: "resource:cancelled", status: "success", taskStatus: "cancelled" }),
        createCanvasNode("video", position, { storageKey: "resource:clip", status: "success", taskId: "video-job" }),
        createCanvasNode("image", position, { storageKey: "resource:uploaded", status: "success", generationMode: "image" }),
        createCanvasNode("image", position, { storageKey: "resource:output", status: "success" }),
        createCanvasNode("image", position, { storageKey: "resource:output", status: "success", taskId: "image-job" }),
    ];
    expect(await readUnifiedCovers(nodes, "shop-canvas-cover:missing")).toEqual([
        { kind: "image", resourceId: "output" },
        { kind: "image", resourceId: "uploaded" },
        { kind: "video", resourceId: "clip" },
    ]);
});
