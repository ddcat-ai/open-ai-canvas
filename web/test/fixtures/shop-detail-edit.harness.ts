import { afterAll, afterEach, beforeEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type * as EcommerceTypes from "../../src/services/api/ecommerce";
import type { DetailPlanSource } from "../../src/pages/shop/detail-regenerate";
import type { GenerationTask } from "../../src/services/api/task-center";

const dom = new Window({ url: "http://localhost/" });
const previousWindow = Object.getOwnPropertyDescriptor(globalThis, "window");
Object.defineProperty(globalThis, "window", { configurable: true, value: dom });
const storage = new Map<string, string>();
// Replace the storage driver before loading stores; keep the application's
// scoped persistence wrapper and edit submission logic real.
const memoryDriver = {
    config: () => undefined,
    getItem: async (key: string) => storage.get(key) ?? null,
    setItem: async (key: string, value: unknown) => {
        storage.set(key, String(value));
        return value;
    },
    removeItem: async (key: string) => {
        storage.delete(key);
    },
    keys: async () => [...storage.keys()],
    clear: async () => {
        storage.clear();
    },
    createInstance: () => memoryDriver,
};
mock.module("localforage", () => ({ default: memoryDriver }));
const { default: localforage } = await import("localforage");
const ecommerce = await import("../../src/services/api/ecommerce");
const workbench = await import("../../src/services/api/workbench");
const { setActiveUserScope } = await import("../../src/lib/user-scope");
const { defaultModelCapabilityConfig } = await import("../../src/lib/model-capabilities");
const { createModelChannel, defaultConfig, normalizeConfigSnapshot } = await import("../../src/stores/use-config-store");
const { completeDetailEditAttempt, editDetailImage, regenerateDetailImage } = await import("../../src/pages/shop/detail-regenerate");
const { resumeDetailImages, submitDetailImage } = await import("../../src/pages/shop/detail-image-recovery");
const { retryStoredDetailRequest, sendDetailRequest, resumeDetailRequests } = await import("../../src/pages/shop/detail-outbox");
const { deliverDetailRecognition } = await import("../../src/pages/shop/detail-recognition-recovery");
const { submitWorkbenchBatchSlot, loadWorkbenchBatches } = await import("../../src/services/workbench-submission-recovery");
const profile = defaultModelCapabilityConfig();
profile.image!.references.maxImages = 2;
profile.image!.size = { parameter: "size", values: ["1:1", "3:4"], default: "1:1", allowCustom: false };
profile.image!.resolution = { supported: true, values: ["1k", "2k"], default: "1k" };
const imageModel = "edit-test::image";
const config = normalizeConfigSnapshot({
    config: {
        ...defaultConfig,
        model: imageModel,
        imageModel,
        channels: [
            createModelChannel({
                id: "edit-test",
                name: "测试改图",
                scope: "system",
                models: ["image"],
                modelCosts: [{ model: "image", capability: "image", capabilityConfig: profile, pricePolicy: "channel", billingMode: "fixed_request", unitPriceMicrocredits: 100_000 }],
            }),
        ],
    },
}).config;
const task: GenerationTask = { id: "edited-task", type: "canvas_image", status: "queued", prompt: "保存后的真实任务提示词", attempts: 0, createdAt: "2026-11-21", updatedAt: "2026-11-21" };
let source: DetailPlanSource;
let latest: EcommerceTypes.EcommerceProject;
let create: ReturnType<typeof spyOn<typeof workbench, "createWorkbenchTask">>;
let save: ReturnType<typeof spyOn<typeof ecommerce, "saveEcommerceProject">>;

beforeEach(() => {
    storage.clear();
    spyOn(localforage, "getItem").mockImplementation(async (key) => storage.get(key) ?? (null as never));
    spyOn(localforage, "setItem").mockImplementation(async (key, value) => {
        storage.set(key, String(value));
        return value;
    });
    spyOn(localforage, "removeItem").mockImplementation(async (key) => {
        storage.delete(key);
    });
    setActiveUserScope("edit-owner");
    const image: EcommerceTypes.EcommercePlanImage = {
        id: "image-1",
        taskId: "original-task",
        imageType: "detail",
        platform: "taobao",
        language: "zh-CN",
        goal: "场景",
        theme: "自然",
        composition: "左文右图",
        mainVisual: "商品",
        verifiedClaims: "",
        copy: "原文案",
        lighting: "日光",
        fidelity: "保留外观",
        prompt: "原提示词",
        negativePrompt: "",
        imageModel,
        ratio: "3:4",
        resolution: "2k",
    };
    const plan: EcommerceTypes.EcommercePlan = { productSummary: "商品", confirmedFacts: [], uncertainFacts: [], qualityChecks: [], visualStrategy: "绿色外景", images: [image, { ...image, id: "image-2", taskId: "untouched-task" }] };
    const project: EcommerceTypes.EcommerceProject = {
        id: "detail-project",
        name: "详情项目",
        status: "draft",
        revision: 3,
        draftJson: JSON.stringify(ecommerce.emptyEcommerceDraft()),
        planJson: JSON.stringify(plan),
        createdAt: "2026-11-21",
        updatedAt: "2026-11-21",
    };
    source = { image, plan, project, round: null };
    latest = structuredClone(project);
    create = spyOn(workbench, "createWorkbenchTask").mockResolvedValue(task);
    spyOn(ecommerce, "getEcommerceProject").mockImplementation(async () => latest);
    save = spyOn(ecommerce, "saveEcommerceProject").mockImplementation(async (project, draft, plan) => ({ ...project, revision: project.revision + 1, draftJson: JSON.stringify(draft), planJson: JSON.stringify(plan) }));
});

afterEach(() => {
    setActiveUserScope(null);
    mock.restore();
});
afterAll(() => {
    if (previousWindow) Object.defineProperty(globalThis, "window", previousWindow);
    else Reflect.deleteProperty(globalThis, "window");
    dom.happyDOM.abort();
});

test("只提交选中成片一张，携带实际模型、比例与清晰度", async () => {
    await editDetailImage(config, source, "selected-output", "把主标题改为清润日常", "submission-one");
    expect(create).toHaveBeenCalledTimes(1);
    const request = create.mock.calls[0][0];
    expect(request.references).toEqual([{ resourceId: "selected-output", kind: "image", role: "reference" }]);
    expect(request.parameters).toMatchObject({ count: 1, size: "3:4", imageResolution: "2k" });
    expect(request).toMatchObject({ ecommerceProjectId: "detail-project", clientSubmissionId: "submission-one", model: "image", channelId: "edit-test" });
    expect(request.prompt).toContain("把主标题改为清润日常");
    expect(save.mock.calls[0][2]?.images[1]).toEqual(source.plan.images[1]);
});

test("网络结果不确定后重新打开沿用原提交编号，改要求才建立新编号", async () => {
    create.mockRejectedValueOnce(new Error("连接中断"));
    await expect(editDetailImage(config, source, "selected-output", "改标题", "submission-one")).rejects.toThrow("连接中断");
    expect(save).not.toHaveBeenCalled();
    await editDetailImage(config, structuredClone(source), "selected-output", "改标题", "reopened-id");
    expect(create.mock.calls.map(([request]) => request.clientSubmissionId)).toEqual(["submission-one", "submission-one"]);
    await editDetailImage(config, source, "selected-output", "删除标题", "changed-id");
    expect(create.mock.calls.at(-1)?.[0].clientSubmissionId).toBe("changed-id");
});

test("持久化失败时不发送会计费的任务", async () => {
    spyOn(localforage, "setItem").mockRejectedValueOnce(new Error("存储失败"));
    await expect(editDetailImage(config, source, "selected-output", "改标题", "submission-one")).rejects.toThrow("存储失败");
    expect(create).not.toHaveBeenCalled();
    expect(save).not.toHaveBeenCalled();
});

test("保存使用最新版本并保留其他窗口新改的图文元数据", async () => {
    const plan = structuredClone(source.plan);
    plan.images[0] = { ...plan.images[0], copy: "另一个窗口确认的新文案", composition: "新排版", resourceId: "current-resource" };
    plan.images[1].copy = "另一张图的新文案";
    latest = { ...latest, revision: 9, planJson: JSON.stringify(plan) };
    await editDetailImage(config, source, "selected-output", "改标题", "submission-one");
    expect(save.mock.calls[0][0].revision).toBe(9);
    expect(save.mock.calls[0][2]?.images[0]).toMatchObject({ copy: "另一个窗口确认的新文案", composition: "新排版", resourceId: "current-resource", taskId: task.id, prompt: "原提示词" });
    expect(save.mock.calls[0][2]?.images[0]?.manualPrompt).toBeFalsy();
    expect(save.mock.calls[0][2]?.images[1]).toEqual(plan.images[1]);
});

test("当前图已换到另一个任务时保留已提交回执并拒绝覆盖新任务", async () => {
    const plan = structuredClone(source.plan);
    plan.images[0].taskId = "concurrent-task";
    latest.planJson = JSON.stringify(plan);
    await expect(editDetailImage(config, source, "selected-output", "改标题", "submission-one")).rejects.toThrow("修改任务已提交，但这张图的方案已更新");
    expect(save).not.toHaveBeenCalled();
    const receipt = [...storage.entries()].find(([key]) => key.startsWith("detail-image-request:"));
    expect(JSON.parse(receipt![1])).toMatchObject({ input: { clientSubmissionId: "submission-one" }, task: { id: task.id } });
});

test("任务完成仅移除匹配回执，旧完成事件不能清理新任务", async () => {
    await editDetailImage(config, source, "selected-output", "改标题", "submission-one");
    await completeDetailEditAttempt(source.project.id, source.image.id, "older-task");
    expect([...storage.keys()].filter((key) => key.startsWith("detail-edit-attempt:"))).toHaveLength(1);
    await completeDetailEditAttempt(source.project.id, source.image.id, task.id);
    expect([...storage.keys()].filter((key) => key.startsWith("detail-edit-attempt:"))).toHaveLength(0);
});

test("任务受理后保存失败，刷新从回执恢复关联且不再创建收费任务", async () => {
    save.mockRejectedValueOnce(new Error("保存响应丢失"));
    await expect(editDetailImage(config, source, "selected-output", "改标题", "submission-one")).rejects.toThrow("保存响应丢失");
    let restored: EcommerceTypes.EcommerceProject | undefined;
    await resumeDetailImages("edit-owner", (project) => {
        restored = project;
    });
    expect(create).toHaveBeenCalledTimes(1);
    expect(ecommerce.projectPlan(restored!)?.images[0].taskId).toBe(task.id);
    expect([...storage.keys()].some((key) => key.startsWith("detail-image-request:"))).toBe(false);
});

test("服务端重绘在写盘后提交，响应丢失后沿用同一编号", async () => {
    source.project.draftJson = JSON.stringify({ autoPackage: {}, execution: { status: "completed" } });
    const edit = { prompt: "新的构图", copy: "原文案", imageModel, ratio: "3:4", resolution: "2k" };
    const remote = spyOn(ecommerce, "regenerateEcommerceExecutionImage").mockImplementation(async (_, request) => {
        expect([...storage.values()].some((value) => value.includes(request.clientSubmissionId!))).toBe(true);
        throw new Error("重绘响应丢失");
    });
    for (let i = 0; i < 2; i++) await expect(regenerateDetailImage(config, source, edit)).rejects.toThrow("重绘响应丢失");
    const ids = remote.mock.calls.map(([, request]) => request.clientSubmissionId);
    expect(ids[0]).toBeTruthy();
    expect(ids[1]).toBe(ids[0]);
    expect(create).not.toHaveBeenCalled();
});

test("重新生成提交响应丢失，切账号不重放，切回后原编号恢复", async () => {
    const input = { kind: "image" as const, ecommerceProjectId: source.project.id, prompt: "新的构图", model: "image", channelId: "edit-test" };
    create.mockRejectedValueOnce(new Error("提交响应丢失"));
    await expect(submitDetailImage(input, source.image, undefined, { prompt: input.prompt })).rejects.toThrow("提交响应丢失");
    const originalId = create.mock.calls[0][0].clientSubmissionId;
    expect(originalId).toBeTruthy();
    setActiveUserScope("another-owner");
    await resumeDetailImages("edit-owner", () => {
        throw new Error("wrong account");
    });
    expect(create).toHaveBeenCalledTimes(1);
    setActiveUserScope("edit-owner");
    await resumeDetailImages("edit-owner", () => undefined);
    expect(create.mock.calls.map(([request]) => request.clientSubmissionId)).toEqual([originalId, originalId]);
    expect(save.mock.calls.at(-1)?.[2]?.images[0].taskId).toBe(task.id);
});

test("已有版本的在途重新生成在网络中断和恢复后仍用原编号", async () => {
    const { prompt, copy, imageModel, ratio, resolution } = source.image;
    const edit = { prompt, copy, imageModel, ratio, resolution };
    const key = `detail-regenerate:${source.project.id}:${source.image.id}:user:edit-owner`;
    storage.set(key, JSON.stringify({ signature: JSON.stringify([source.image.taskId, edit]), id: "pre-upgrade-id" }));
    const random = spyOn(Math, "random").mockReturnValue(0);
    create.mockRejectedValueOnce(new Error("断线"));
    await expect(regenerateDetailImage(config, source, edit)).rejects.toThrow("断线");
    expect(storage.has(key)).toBe(true);
    random.mockReturnValue(0.95);
    await expect(regenerateDetailImage(config, source, { ...edit, prompt: "不同要求" })).rejects.toThrow("上一张图片任务正在恢复");
    await regenerateDetailImage(config, source, edit);
    expect(create.mock.calls[0][0]).toEqual(create.mock.calls[1][0]);
    expect(create.mock.calls.map(([input]) => input.clientSubmissionId)).toEqual(["pre-upgrade-id", "pre-upgrade-id"]);
    expect(storage.has(key)).toBe(false);
});

test("读取旧回执期间换账号，不能从新账号发出原图生成", async () => {
    const { prompt, copy, imageModel, ratio, resolution } = source.image;
    spyOn(localforage, "getItem").mockImplementationOnce(async () => {
        setActiveUserScope("other-owner");
        return null;
    });
    await expect(regenerateDetailImage(config, source, { prompt, copy, imageModel, ratio, resolution })).rejects.toThrow("账号已切换");
    expect(create).not.toHaveBeenCalled();
    expect(storage.size).toBe(0);
});

test("新回执首次写入失败时，重新生成、识别和批量执行都不出网", async () => {
    const submit = mock(async () => task);
    const start = spyOn(ecommerce, "startEcommercePackageExecution").mockResolvedValue(latest);
    const draft = { ...ecommerce.emptyEcommerceDraft(), autoPackage: { slots: [] } };
    const storageWrite = spyOn(localforage, "setItem").mockRejectedValue(new Error("存储空间不足"));
    await expect(submitDetailImage({ kind: "image", ecommerceProjectId: latest.id, prompt: "构图", model: "image" }, source.image, undefined, {})).rejects.toThrow("存储空间不足");
    await expect(deliverDetailRecognition("edit-owner", { id: "vision", source: draft, inputSignature: "input", settingsSignature: "settings" }, submit)).rejects.toThrow("存储空间不足");
    await expect(sendDetailRequest("edit-owner", { id: "package", draft, prompt: "plan", inputSignature: "input", referenceImages: [], image: { kind: "image", model: "image", prompt: "image" } })).rejects.toThrow("存储空间不足");
    expect(storageWrite).toHaveBeenCalled();
    expect(create).not.toHaveBeenCalled();
    expect(submit).not.toHaveBeenCalled();
    expect(start).not.toHaveBeenCalled();
});

test("旧版参考详情回执只从原账号用原包接口及完整请求恢复", async () => {
    const draft = { ...ecommerce.emptyEcommerceDraft(), autoPackage: { slots: [] } };
    const input = { id: "old-package", draft, inputSignature: "signature", prompt: "原策划", referenceImages: [], image: { kind: "image" as const, model: "image", prompt: "image" } };
    const key = "reference-detail-request:old-package:user:edit-owner";
    storage.set(key, JSON.stringify(input));
    const start = spyOn(ecommerce, "startEcommercePackageExecution").mockRejectedValueOnce(new Error("断线")).mockResolvedValue(latest);
    const other = spyOn(ecommerce, "startEcommerceExecution");
    setActiveUserScope("other");
    await resumeDetailRequests("edit-owner", () => undefined);
    expect(start).not.toHaveBeenCalled();
    setActiveUserScope("edit-owner");
    await expect(retryStoredDetailRequest("edit-owner", input.id, true)).rejects.toThrow("断线");
    expect(storage.has(key)).toBe(true);
    const saved = mock();
    await resumeDetailRequests("edit-owner", saved);
    expect(start.mock.calls.map(([body]) => body)).toEqual([input, input]);
    expect(other).not.toHaveBeenCalled();
    expect(saved).toHaveBeenCalledWith(latest);
    expect(storage.has(key)).toBe(false);
});

test("工作台写盘失败不创建任务，响应丢失后恢复同一槽位，已获回执不再提交", async () => {
    const batch: import("../../src/services/workbench-submission-recovery").LocalBatch = {
        id: "wb-batch",
        createdAt: task.createdAt,
        prompt: "作品",
        modelLabel: "model",
        parameters: {},
        plan: [1, 1],
        states: ["created", "submitting"],
        receipts: { 0: task },
        submitting: true,
        request: { kind: "video", route: "workbench", prompt: "作品", model: "model", parameters: {}, references: [], generationConfig: {} },
    };
    const remote = mock(async (_request: typeof batch.request, _plan: number[], index: number, id: string, submissionId: string) => {
        expect(JSON.parse(storage.get(`workbench-submission:${id}:user:edit-owner`)!).request).toEqual(batch.request);
        expect(submissionId).toBe(`${id}:${index}`);
        return task;
    });
    spyOn(localforage, "setItem").mockRejectedValueOnce(new Error("只读磁盘"));
    await expect(submitWorkbenchBatchSlot("edit-owner", batch, 1, remote)).rejects.toThrow("只读磁盘");
    expect(remote).not.toHaveBeenCalled();
    remote.mockRejectedValueOnce(new Error("响应丢失"));
    await expect(submitWorkbenchBatchSlot("edit-owner", batch, 1, remote)).rejects.toThrow("响应丢失");
    setActiveUserScope("other");
    expect(await loadWorkbenchBatches("edit-owner", "video")).toEqual([]);
    setActiveUserScope("edit-owner");
    const [restored] = await loadWorkbenchBatches("edit-owner", "video");
    expect(restored.states).toEqual(["created", "failed"]);
    await submitWorkbenchBatchSlot("edit-owner", restored, 0, remote);
    await submitWorkbenchBatchSlot("edit-owner", restored, 1, remote);
    expect(remote.mock.calls.map((args) => args[4])).toEqual(["wb-batch:1", "wb-batch:1"]);
});

test("有商品原图时改图自动附带原商品图锚定外观，且不覆写原策划提示词", async () => {
    const draft = ecommerce.emptyEcommerceDraft();
    draft.geometryLock = "宽扁圆形磨砂盒，高宽比约 1:1.6";
    draft.references = [
        { resourceId: "product-main", role: "primary" },
        { resourceId: "product-detail", role: "detail" },
    ];
    source.project.draftJson = JSON.stringify(draft);
    latest.draftJson = source.project.draftJson;
    await editDetailImage(config, source, "selected-output", "把背景换成暖木桌面", "submission-anchor");
    const request = create.mock.calls[0][0];
    // profile.image.references.maxImages === 2 => output + primary product photo
    expect(request.references).toEqual([
        { resourceId: "selected-output", kind: "image", role: "reference" },
        { resourceId: "product-main", kind: "image", role: "reference" },
    ]);
    expect(request.prompt).toContain("输入图 1 是需要局部修改的当前成片");
    expect(request.prompt).toContain("输入图 2 是商品原始实拍图");
    expect(request.prompt).toContain("宽扁圆形磨砂盒");
    expect(save.mock.calls[0][2]?.images[0].prompt).toBe("原提示词");
});
