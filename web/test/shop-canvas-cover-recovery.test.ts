import { afterAll, beforeEach, expect, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import localforage from "localforage";
import { setActiveUserScope } from "../src/lib/user-scope";
import { http } from "../src/services/api/request";

const dom = new Window({ url: "http://localhost" });
const previous = Object.getOwnPropertyDescriptor(globalThis, "window");
Object.defineProperty(globalThis, "window", { configurable: true, value: dom });
const values = new Map<string, string>();
const read = spyOn(localforage, "getItem").mockImplementation(async (key) => (values.get(key) as never) || null);
const write = spyOn(localforage, "setItem").mockImplementation(async (_key, value) => value);
const get = spyOn(http, "get");
const post = spyOn(http, "post");
const { recoverCanvasCoverNodes } = await import("../src/pages/shop/shop-canvas-cover-recovery");
const task = { type: "canvas_image", prompt: "test", attempts: 1, createdAt: "2026-11-26T00:00:00Z", updatedAt: "2026-11-26T00:00:00Z" };
beforeEach(() => {
    values.clear();
    get.mockReset();
    post.mockReset();
    setActiveUserScope("owner");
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
