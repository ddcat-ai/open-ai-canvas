import { afterAll, afterEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "https://shop.example.test/shop/script" });
for (const [key, value] of Object.entries({ window: dom, document: dom.document, localStorage: dom.localStorage, navigator: dom.navigator, HTMLElement: dom.HTMLElement, Element: dom.Element, Node: dom.Node, IS_REACT_ACT_ENVIRONMENT: true }))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const message = { warning: mock(), error: mock() };
mock.module("antd", () => ({ App: { useApp: () => ({ message }) } }));
mock.module("motion/react", () => ({ useReducedMotion: () => true }));
mock.module("../../src/stores/use-user-store", () => ({ useUserStore: (select: any) => select({ user: { id: "timer-test" } }) }));
mock.module("../../src/stores/use-config-store", () => ({ logicalModelIDForConfig: () => "model", modelDisplayName: () => "model", modelOptionName: (value: string) => value, resolveModelChannel: () => ({ id: "system" }) }));
const started = Date.parse("2026-11-17T00:00:00Z");
let now = started + 37000;
const clock = spyOn(Date, "now").mockImplementation(() => now);
let tick = () => {};
const interval = spyOn(dom, "setInterval").mockImplementation(((callback: () => void) => {
    tick = callback;
    return 1;
}) as any);
const clearInterval = spyOn(dom, "clearInterval").mockImplementation(() => {});
const originalProject = {
    id: "project",
    status: "analyzing",
    stage: "正在写脚本",
    progress: 60,
    analysisStartedAt: new Date(started).toISOString(),
    createdAt: "2026-11-10T00:00:00Z",
    updatedAt: new Date(now).toISOString(),
    parameters: { model: "model", targetSeconds: 15, viral: { mode: "studio", stage: "script" } },
    assets: [],
    runs: [],
};
let savedProject: any = { ...originalProject };
const getProject = mock(async () => savedProject);
const writes = { createVideoReplicationProject: mock(), updateVideoReplicationProject: mock(), analyzeVideoReplication: mock(), addVideoReplicationAsset: mock(), deleteVideoReplicationAsset: mock(), deleteVideoReplicationProject: mock() };
mock.module("../../src/services/api/video-replication", () => ({ ...writes, getVideoReplicationProject: getProject, listVideoReplicationProjects: mock(async () => [savedProject]) }));
mock.module("../../src/services/api/viral-plan", () => ({ deleteViralScriptBatch: mock(), generateViralVideo: mock(), saveViralStory: mock(), saveViralScript: mock() }));
const { useViralPlan } = await import("../../src/pages/ecommerce/video/use-viral-plan");
const { ScriptProgress } = await import("../../src/pages/shop/script/script-progress");
const state: any = {
    workspace: "script",
    draftOwner: "timer-test:script",
    feature: "viral",
    config: {},
    selectedModel: "model",
    publicConfig: { maxViralSeconds: 60 },
    profile: { duration: { selection: "enum", values: [15] }, references: { maxImages: 5 } },
    images: [],
    subjectHint: "",
    restoreViralProject() {},
    refreshProjects: async () => {},
    canGenerateAudio: false,
};
let latest: ReturnType<typeof useViralPlan>;
let root: ReturnType<typeof createRoot> | undefined;
let host: HTMLDivElement;
function Probe({ open = true, script = false }: { open?: boolean; script?: boolean }) {
    latest = useViralPlan(state, script);
    return open && latest.running ? <ScriptProgress p={latest} /> : null;
}
async function mount(element = <Probe />) {
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    await act(async () => {
        root!.render(element);
    });
}
function timer() {
    return host.querySelector(".ss-run-heading > small")?.textContent ?? null;
}
function assertReadOnly() {
    for (const write of Object.values(writes)) expect(write).not.toHaveBeenCalled();
}
afterEach(async () => {
    if (root) await act(async () => root!.unmount());
    root = undefined;
    host?.remove();
    dom.localStorage.clear();
    state.images = [];
    savedProject = { ...originalProject };
    now = started + 37000;
    getProject.mockClear();
    Object.values(writes).forEach((write) => write.mockClear());
});
afterAll(() => {
    clock.mockRestore();
    interval.mockRestore();
    clearInterval.mockRestore();
    dom.happyDOM.abort();
});

test("关闭重开同一任务立即恢复累计耗时，轮询不重置也不重复提交", async () => {
    dom.localStorage.setItem("ecv-viral-project:timer-test", "project");
    await mount();
    expect(timer()).toBe("37 秒");
    expect(dom.localStorage.getItem(`ecv-viral-project:${state.draftOwner}`)).toBe("project");
    await act(async () => root!.render(<Probe open={false} />));
    expect(timer()).toBeNull();
    expect(clearInterval).toHaveBeenCalled();
    now += 10000;
    await act(async () => root!.render(<Probe />));
    expect(timer()).toBe("47 秒");
    savedProject = { ...savedProject, progress: 80, updatedAt: new Date(now).toISOString() };
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 1350));
    });
    expect(getProject.mock.calls.length).toBeGreaterThan(1);
    expect(latest.project?.progress).toBe(80);
    expect(timer()).toBe("47 秒");
    now += 5000;
    await act(async () => tick());
    expect(timer()).toBe("52 秒");
    assertReadOnly();
});

test("整个页面卸载后恢复同一服务端任务，不从零计时", async () => {
    dom.localStorage.setItem("ecv-viral-project:timer-test", "project");
    await mount();
    await act(async () => root!.unmount());
    host.remove();
    root = undefined;
    now += 60000;
    await mount();
    expect(timer()).toBe("97 秒");
    expect(latest.project?.id).toBe("project");
    assertReadOnly();
});

test("无本地缓存时从服务端项目列表恢复，不重复分析", async () => {
    await mount();
    expect(timer()).toBe("37 秒");
    assertReadOnly();
});

test("同一项目的新一轮写脚本使用新起点，阶段更新保留同一起点", async () => {
    const plan: any = { project: savedProject, options: { mode: "studio" }, scriptRunning: true };
    await mount(<ScriptProgress p={plan} />);
    expect(timer()).toBe("37 秒");
    now += 10000;
    plan.project = { ...plan.project, analysisStartedAt: new Date(now - 4000).toISOString() };
    await act(async () => root!.render(<ScriptProgress p={plan} />));
    expect(timer()).toBe("4 秒");
    plan.project = { ...plan.project, progress: 36, stage: "匹配相关知识", updatedAt: new Date(now).toISOString() };
    await act(async () => root!.render(<ScriptProgress p={plan} />));
    expect(timer()).toBe("4 秒");
});

test("开始时间未知时不冒充从零开始，客户端时间落后时不显示负数", async () => {
    const plan: any = { project: savedProject, options: { mode: "studio" }, scriptRunning: true };
    await mount(<ScriptProgress p={plan} />);
    for (const value of [undefined, "bad-date"]) {
        plan.project = { ...plan.project, analysisStartedAt: value };
        await act(async () => root!.render(<ScriptProgress p={plan} />));
        expect(timer()).toBeNull();
    }
    plan.project = { ...plan.project, analysisStartedAt: new Date(now + 3000).toISOString() };
    await act(async () => root!.render(<ScriptProgress p={plan} />));
    expect(timer()).toBe("0 秒");
    plan.project = { ...plan.project, status: "analyzed" };
    await act(async () => root!.render(<ScriptProgress p={plan} />));
    expect(timer()).toBeNull();
});

const product = { slot: "viral-product", category: "product_image", resourceId: "product", name: "商品" };
const person = { slot: "viral-reference", category: "viral_reference_image", resourceId: "person", name: "人物" };

function completedScript(batchDigest = "current-materials") {
    state.images = [product, person];
    savedProject = {
        ...originalProject,
        status: "analyzed",
        stage: "脚本已生成",
        parameters: {
            ...originalProject.parameters,
            targetSeconds: 30,
            viral: { ...originalProject.parameters.viral, format: "talking-sell", supplement: "拍摄日常使用场景", confirmed: true, conflictResolution: "旧素材冲突说明" },
        },
        assets: state.images,
        analysis: {
            mediaDigest: "current-materials",
            viral: {
                format: "talking-sell",
                subjectHint: "",
                sourceTrimStartMs: 0,
                sourceTrimEndMs: 0,
                materials: state.images.map((image: typeof product) => ({ ...image, description: image.name })),
                insight: { name: "旧商品" },
                batches: [{ id: "batch", seconds: 30, inputs: { mediaDigest: batchDigest }, scripts: [{ id: "old-script", title: "旧剧本" }] }],
            },
        },
    };
    dom.localStorage.setItem("ecv-viral-project:timer-test", "project");
}

for (const replaced of [product, person]) {
    test(`替换${replaced.name}后重置灵犀中枢，刷新也不会回到原草稿`, async () => {
        completedScript();
        await mount(<Probe script />);
        expect(latest.selected?.id).toBe("old-script");
        expect(latest.insight.name).toBe("旧商品");
        await act(async () => {
            state.images = state.images.map((image: typeof product) => (image === replaced ? { ...image, resourceId: `new-${image.resourceId}` } : image));
            root!.render(<Probe script />);
        });
        expect(latest.project).toBeNull();
        expect(latest.selected).toBeNull();
        expect(latest.analysis).toBeUndefined();
        expect(latest.insight.name).toBe("");
        expect(latest.step).toBe(0);
        expect(latest.confirmed).toBe(false);
        expect(latest.options).toMatchObject({ stage: "recognize", descriptions: {}, conflictResolution: "", format: "talking-sell", supplement: "拍摄日常使用场景" });
        expect(latest.seconds).toBe(30);
        expect(latest.materialReset).toBe(1);
        expect(latest.images.some((image) => image.resourceId === `new-${replaced.resourceId}`)).toBe(true);
        expect(dom.localStorage.getItem(`ecv-viral-project:${state.draftOwner}`)).toBeNull();
        await act(async () => root!.unmount());
        host.remove();
        await mount(<Probe script />);
        expect(latest.project).toBeNull();
        expect(latest.options.supplement).toBe("拍摄日常使用场景");
        expect(latest.seconds).toBe(30);
        assertReadOnly();
    });
}

test("恢复旧草稿时排除属于其他素材的脚本批次", async () => {
    completedScript("previous-materials");
    await mount(<Probe script />);
    expect(latest.project?.id).toBe("project");
    expect(latest.insight.name).toBe("旧商品");
    expect(latest.scripts).toEqual([]);
    expect(latest.selected).toBeNull();
    assertReadOnly();
});
