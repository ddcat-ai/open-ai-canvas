import { afterAll, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { GenerationTask } from "../../src/services/api/task-center";
import type { TryOnState } from "../../src/pages/ecommerce/tryon/use-tryon";
import type { EcommerceBatchExecutionRequest, EcommerceProject } from "../../src/services/api/ecommerce";

const dom = new Window({ url: "http://localhost/shop/image" });
for (const [key, value] of Object.entries({ window: dom, document: dom.document, navigator: dom.navigator, HTMLElement: dom.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true }))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
const disk = new Map<string, string>();
const storage = (scope: string) => ({
    getItem: async (key: string) => disk.get(`${scope}:${key}`) || null,
    setItem: async (key: string, value: string) => {
        disk.set(`${scope}:${key}`, value);
    },
    removeItem: async (key: string) => {
        disk.delete(`${scope}:${key}`);
    },
});
const saveRequiredLocalItem = mock((scope: string, key: string, value: string) => storage(scope).setItem(key, value));
mock.module("@/lib/localforage-storage", () => ({ localForageStorage: storage("global"), localForageStorageForScope: storage, submissionStorageForScope: storage, saveRequiredLocalItem }));
const taskApi = await import("../../src/services/api/task-center");
const watchers: Array<{ ids: string[]; listener(task: GenerationTask): void }> = [];
mock.module("@/services/api/task-center", () => ({
    ...taskApi,
    subscribeGenerationTasks: (ids: string[], listener: (task: GenerationTask) => void) => {
        watchers.push({ ids, listener });
        return () => undefined;
    },
}));
const { http, ApiError } = await import("../../src/services/api/request");
let projects: EcommerceProject[] = [];
let polls = 0;
spyOn(http, "get").mockImplementation(async (path: string) => {
    const project = projects.find((item) => path === "/ecommerce/projects/" + item.id);
    if (project) return project as never;
    if (!path.startsWith("/ecommerce/projects?")) throw new Error("unexpected API " + path);
    polls++;
    return { projects, total: projects.length, page: 1, pageSize: 100 } as never;
});
const { act, useSyncExternalStore } = await import("react");
const { createRoot } = await import("react-dom/client");
const { setActiveUserScope } = await import("../../src/lib/user-scope");
const { useShopEdits, submitShopEdits, removeShopEdit, retryShopEdit } = await import("../../src/pages/shop/shop-edits");
const { useShopItems } = await import("../../src/pages/shop/shop-items");
const { tryOnState, subscribeTryOn, watchTryOnTasks, resumeTryOnBatches, retryTryOnJob } = await import("../../src/pages/ecommerce/tryon/tryon-runtime");
const { defaultTryOnDraft } = await import("../../src/pages/ecommerce/tryon/tryon-plan");
const { cachedWorkbenchTasks, loadWorkbenchTaskHistory, rememberWorkbenchTasks } = await import("../../src/services/workbench-task-history");
const { cacheGenerationTasks } = await import("../../src/services/generation-task-cache");

function receipt(id: string): GenerationTask {
    return {
        id,
        type: "canvas_image",
        status: "succeeded",
        prompt: "",
        attempts: 1,
        createdAt: "2026-11-21T01:00:00Z",
        updatedAt: "2026-11-21T01:01:00Z",
        previewUrl: `/api/resources/${id}-image/file`,
        resultJson: JSON.stringify({ images: [{ storageKey: `resource:${id}-image` }] }),
        outputs: [{ outputIndex: 0, mediaType: "image", materializedAssetId: `${id}-asset` }],
    };
}

function seed(scope: string, task = receipt("finished")) {
    disk.set(`${scope}:generation-result-snapshots-v1`, JSON.stringify([task]));
    disk.set(`${scope}:shop-edit-records`, JSON.stringify([{ id: "edit", group: "group", index: 0, kind: "chat", state: "submitted", taskId: task.id, text: "商品图", references: [], createdAt: task.createdAt }]));
    disk.set(`${scope}:ecommerce-tryon-batches`, JSON.stringify([{ id: "batch", fn: "outfit", createdAt: task.createdAt, source: defaultTryOnDraft(), jobs: [{ key: "job", state: "submitted", taskId: task.id, references: [] }] }]));
    return task;
}

const observed: Array<{ loaded: boolean; items: Array<{ status: string; resourceId: string }> }> = [];
function ImageHistory({ scope }: { scope: string }) {
    const edits = useShopEdits(scope);
    const runtime = useSyncExternalStore(subscribeTryOn, () => tryOnState(scope));
    const items = useShopItems({ shown: runtime.batches, tasks: runtime.tasks } as TryOnState, edits.records, edits.tasks);
    const loaded = edits.loaded && runtime.batchesLoaded;
    observed.push({ loaded, items });
    return <div>{loaded ? items.map((item) => <img key={item.key} data-status={item.status} src={item.resourceId} />) : "读取记录"}</div>;
}

afterAll(() => dom.happyDOM.abort());

function EditHistory({ scope }: { scope: string }) {
    const { records } = useShopEdits(scope);
    return (
        <div>
            {records.map((record) => (
                <span key={record.id} data-id={record.id}>
                    {record.state}
                </span>
            ))}
        </div>
    );
}

for (const status of [403, 408]) {
    test(status === 403 ? "明确拒绝后重进不再提交，手动重试复用原请求" : "超时后重进仅按原回执对账", async () => {
        const scope = "edit-response-" + status;
        const model = "gpt-image-1";
        const ctx = { scope, config: { channels: [{ id: "c", models: [model], interfaceType: "openai_images" }], model, models: [model] } as never };
        setActiveUserScope(scope);
        const requests: string[] = [];
        const post = spyOn(http, "post").mockImplementation(async (path: string, input: unknown) => {
            if (path !== "/ecommerce/executions/batch") throw new Error("unexpected API " + path);
            const request = input as EcommerceBatchExecutionRequest;
            requests.push(request.id);
            if (requests.length === 1) throw new ApiError("未提交", { status, retryable: status === 408 });
            const execution = { kind: "shop-edit", clientState: request.clientState, jobs: [{ key: request.jobs[0].key, taskId: "task" }], status: "running" };
            return { id: "project", revision: 1, draftJson: JSON.stringify({ execution }) } as never;
        });
        const host = document.createElement("div");
        const root = createRoot(host);
        try {
            await act(async () => root.render(<EditHistory scope={scope} />));
            await act(async () => {
                submitShopEdits(ctx, { model, modelLabel: model, ratio: "1:1", resolution: "1K" }, [{ kind: "chat", text: "商品", prompt: "商品", submitRefs: [], references: [] }]);
            });
            expect(requests).toHaveLength(1);
            const key = scope + ":shop-detail-request:" + requests[0];
            expect(disk.has(key)).toBe(status === 408);
            await act(async () => root.render(null));
            await act(async () => root.render(<EditHistory scope={scope} />));
            if (status === 403) {
                expect(requests).toHaveLength(1);
                expect(host.textContent).toBe("failed");
                await act(async () => retryShopEdit(ctx, host.querySelector("span")!.dataset.id!));
            }
            expect(requests).toEqual([requests[0], requests[0]]);
            expect(host.textContent).toBe("submitted");
            expect(disk.has(key)).toBe(false);
        } finally {
            await act(async () => root.unmount());
            post.mockRestore();
        }
    });
}

test("换装提交已被拒绝时不自动重发，手动重试失败后单张卡片显示原因", async () => {
    const scope = "tryon-refused";
    const id = "tryon_outfit_abc1234567";
    const ctx = { scope } as Parameters<typeof resumeTryOnBatches>[0];
    const batch = { id, fn: "outfit", source: defaultTryOnDraft(), jobs: [{ key: "job", state: "waiting", references: [] }], executionRequest: { id, kind: "tryon", jobs: [{ key: "job" }] } };
    disk.set(`${scope}:ecommerce-tryon-batches`, JSON.stringify([batch]));
    setActiveUserScope(scope);
    const post = spyOn(http, "post").mockRejectedValue(new ApiError("换装功能暂未开放", { status: 403, retryable: false }));
    const host = document.createElement("div");
    const root = createRoot(host);
    try {
        await act(async () => root.render(<ImageHistory scope={scope} />));
        await act(async () => resumeTryOnBatches(ctx));
        expect(post).not.toHaveBeenCalled();
        expect(host.querySelector("img")?.dataset.status).toBe("failed");
        await act(async () => retryTryOnJob(ctx, id, "job"));
        expect(post).toHaveBeenCalledTimes(1);
        expect(tryOnState(scope).batches[0].jobs[0].error).toContain("换装功能暂未开放");
        expect(disk.has(scope + ":shop-detail-request:" + id)).toBe(false);
    } finally {
        await act(async () => root.unmount());
        post.mockRestore();
    }
});

test("连续移除两张回写服务端，空闲时不全量轮询，重新加载只恢复同批保留的图片", async () => {
    const scope = "edit-delete";
    setActiveUserScope(scope);
    const clientState = ["a", "b", "keep"].map((id) => ({ id, group: "group", kind: "chat", workspace: "image", text: "商品图", references: [] }));
    const execution = { kind: "shop-edit", status: "completed", clientState, jobs: clientState.map(({ id }) => ({ key: id, taskId: "task-" + id })) };
    const project = { id: "project", revision: 1, draftJson: JSON.stringify({ execution }) } as EcommerceProject;
    projects = [project];
    const host = document.createElement("div");
    const root = createRoot(host);
    const shown = () => Array.from(host.querySelectorAll("span"), (element) => element.dataset.id).sort();
    const saved: string[][] = [];
    const put = spyOn(http, "put").mockImplementation(async (path, data) => {
        const request = data as { revision: number; draft: { execution: typeof execution } };
        if (path !== "/ecommerce/projects/project" || request.revision !== projects[0].revision) throw new Error("提交版本错误");
        saved.push(request.draft.execution.clientState.map((row) => row.id));
        projects = [{ ...project, revision: request.revision + 1, draftJson: JSON.stringify(request.draft) }];
        return projects[0] as never;
    });
    try {
        await act(async () => root.render(<EditHistory scope={scope} />));
        expect(shown()).toEqual(["a", "b", "keep"]);
        saveRequiredLocalItem.mockRejectedValueOnce(new Error("quota"));
        await expect(removeShopEdit(scope, "keep")).rejects.toThrow("quota");
        expect(shown()).toEqual(["a", "b", "keep"]);
        await act(async () => {
            expect(await Promise.all([removeShopEdit(scope, "a"), removeShopEdit(scope, "b")])).toEqual([true, true]);
        });
        const before = polls;
        await act(async () => {
            await new Promise((resolve) => setTimeout(resolve, 6300));
        });
        expect(saved).toEqual([["b", "keep"], ["keep"]]);
        expect(polls).toBe(before);
        expect(shown()).toEqual(["keep"]);
        projects = [];
        setActiveUserScope("other");
        await act(async () => root.render(<EditHistory scope="other" />));
        setActiveUserScope(scope);
        projects = [project];
        await act(async () => root.render(<EditHistory scope={scope} />));
        expect(shown()).toEqual(["keep"]);
    } finally {
        put.mockRestore();
        projects = [];
        await act(async () => root.unmount());
    }
}, 10000);

test("刷新生图记录时，完成结果和历史一起恢复；断网期间不闪回生成中", async () => {
    const scope = "image-refresh";
    const task = seed(scope);
    setActiveUserScope(scope);
    const host = document.createElement("div");
    const root = createRoot(host);
    observed.length = 0;
    try {
        await act(async () => {
            root.render(<ImageHistory scope={scope} />);
            await Promise.resolve();
        });
        expect(host.querySelectorAll('img[data-status="done"]').length).toBe(2);
        expect(observed.filter((view) => view.loaded).every((view) => view.items.every((item) => item.status === "done" && item.resourceId === `${task.id}-image`))).toBe(true);
        expect(watchers.some((watch) => watch.ids.includes(task.id))).toBe(true);
        // The real TryOn subscription still checks the server in the background.
        watchTryOnTasks(scope, [task.id])();
        expect(watchers.at(-1)?.ids).toEqual([task.id]);
        await act(async () => {
            watchers.at(-1)!.listener({ ...task, status: "running", updatedAt: "2026-11-21T01:00:30Z" });
        });
        expect(host.querySelectorAll('img[data-status="done"]').length).toBe(2);
    } finally {
        await act(async () => root.unmount());
    }
});

test("切换页面回到生图时首帧保留已完成图片，切换账号不复用前一账号结果", async () => {
    const scope = "image-navigation";
    seed(scope);
    setActiveUserScope(scope);
    const first = createRoot(document.createElement("div"));
    await act(async () => {
        first.render(<ImageHistory scope={scope} />);
    });
    await act(async () => first.unmount());
    const host = document.createElement("div");
    const second = createRoot(host);
    observed.length = 0;
    try {
        await act(async () => {
            second.render(<ImageHistory scope={scope} />);
        });
        expect(observed[0].loaded).toBe(true);
        expect(observed[0].items.every((item) => item.status === "done")).toBe(true);
        setActiveUserScope("other-image-user");
        await act(async () => {
            second.render(<ImageHistory scope="other-image-user" />);
        });
        expect(host.querySelectorAll("img").length).toBe(0);
    } finally {
        await act(async () => second.unmount());
    }
});

test("首次安装尚未缓存的旧任务显示读取作品，不冒充正在生成", async () => {
    const scope = "image-no-cache";
    seed(scope);
    disk.delete(`${scope}:generation-result-snapshots-v1`);
    setActiveUserScope(scope);
    const host = document.createElement("div");
    const root = createRoot(host);
    try {
        await act(async () => {
            root.render(<ImageHistory scope={scope} />);
        });
        expect(host.querySelectorAll('img[data-status="loading"]').length).toBe(2);
        expect(host.querySelectorAll('img[data-status="running"]').length).toBe(0);
    } finally {
        await act(async () => root.unmount());
    }
});

test("工作台仅恢复当前画廊成员，列表摘要不会抹掉完整结果，刷新不会恢复其他账号结果", async () => {
    const scope = "workbench-refresh";
    const completed = receipt("workbench-done");
    disk.set(`${scope}:generation-result-snapshots-v1`, JSON.stringify([completed, receipt("unrelated")]));
    disk.set(`${scope}:workbench-history-image`, JSON.stringify([completed.id]));
    expect((await loadWorkbenchTaskHistory(scope, "image")).map((task) => task.id)).toEqual([completed.id]);
    expect(rememberWorkbenchTasks(scope, "image", [{ ...completed, resultJson: undefined }])[0].resultJson).toBe(completed.resultJson);
    expect(cachedWorkbenchTasks(scope, "image")[0].status).toBe("succeeded");
    expect(await loadWorkbenchTaskHistory("other-workbench-user", "image")).toEqual([]);
    expect(rememberWorkbenchTasks(scope, "image", [{ ...completed, status: "running", updatedAt: "2026-11-21T02:00:00Z", resultJson: undefined }])[0].resultJson).toBeUndefined();
    cacheGenerationTasks([{ ...completed, updatedAt: "2026-11-21T02:01:00Z" }], scope);
    expect(cachedWorkbenchTasks(scope, "image")[0].status).toBe("succeeded");
    expect(cachedWorkbenchTasks(scope, "image")[0].resultJson).toBe(completed.resultJson);
});
