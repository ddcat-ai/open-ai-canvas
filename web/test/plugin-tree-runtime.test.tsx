import { afterAll, afterEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";

// 功能开放页「插件」视图里的「Agent 执行体」分组：候选、默认与边界。
//
// happy-dom 全局按仓内既有的「测试文件内联 setup」形态搭（同 test/agent-question-lifecycle.test.tsx）：
// AntD / React 需要 window/document；用完在 afterAll 还原，不把 DOM 留给同进程里的其它测试文件。
const dom = new Window({ url: "https://admin.example.com/admin/settings/features" });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    location: dom.location,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLAnchorElement: dom.HTMLAnchorElement,
    HTMLButtonElement: dom.HTMLButtonElement,
    HTMLInputElement: dom.HTMLInputElement,
    HTMLSelectElement: dom.HTMLSelectElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    KeyboardEvent: dom.KeyboardEvent,
    DOMParser: dom.DOMParser,
    ResizeObserver: dom.ResizeObserver,
    MutationObserver: dom.MutationObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    matchMedia: () => ({ matches: false, media: "", onchange: null, addListener: () => {}, removeListener: () => {}, addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false }),
    IS_REACT_ACT_ENVIRONMENT: true,
    // 构建期注入的版本号（vite define）：管理台外壳会 import 到它。
    __APP_VERSION__: "test",
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}

const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { MemoryRouter } = await import("react-router");
const { http } = await import("@/services/api/request");
const { DEPLOY_PLUGIN_TREE } = await import("@/lib/deploy-modules.generated");
const { default: FeatureAvailabilityPanel } = await import("@/pages/admin/components/feature-availability-panel");

let host: HTMLDivElement | undefined;
let root: ReturnType<typeof createRoot> | undefined;

afterEach(async () => {
    await act(async () => root?.unmount());
    root = undefined;
    host?.remove();
    host = undefined;
    mock.restore();
});

afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, value] of originals) {
        if (value) Object.defineProperty(globalThis, key, value);
        else Reflect.deleteProperty(globalThis, key);
    }
});

function featureFixture() {
    return {
        welcomeEnabled: true,
        shortDramaEnabled: true,
        taskCenterEnabled: true,
        creditsEnabled: true,
        teamsEnabled: true,
        customChannelsEnabled: true,
        frontendModelsEnabled: false,
        pluginCenterEnabled: true,
        systemPluginsVisibleToUsers: true,
        inspirationSourcesVisible: true,
        imageWorkbenchEnabled: true,
        videoWorkbenchEnabled: true,
        ecommerceEnabled: true,
        ecommerceVideoEnabled: true,
        homeHallMode: "inspirations" as const,
    };
}

/** 渲染「功能开放」页的插件视图（独立入口已撤，插件视图是功能开放的第三个看法）。 */
async function mountPluginView(): Promise<HTMLDivElement> {
    spyOn(http, "get").mockImplementation(() => Promise.resolve({ features: featureFixture() }) as never);

    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    await act(async () => {
        root!.render(
            <App>
                <MemoryRouter>
                    <FeatureAvailabilityPanel view="plugin" />
                </MemoryRouter>
            </App>,
        );
    });
    await act(async () => {});
    return host;
}

/**
 * 边界断言（03-R3）：插件视图**只读**执行体这一组 core plugin，
 * 不复制 Agent 运行时页的正文（逐个执行体的状态、还差什么、下一步、启停配置）。
 *
 * 这条断言原来不存在（旧版市场页把运行时页的表格正文复制了一份只读版），
 * 是边界收敛的判据：三个页面各说各的 —— 功能开放说能力、
 * 插件视图说插件、Agent 运行时说执行体。
 */
test("插件视图不复述 Agent 运行时页的正文（同一配置不出现第二个入口）", async () => {
    const tree = await mountPluginView();

    const text = tree.textContent ?? "";
    // 运行时页的正文词汇不该出现在插件视图上。
    for (const runtimePageWord of ["还差什么", "下一步：", "已停用", "适配器未接入", "CLI 未安装", "未配置模型"]) {
        expect(text).not.toContain(runtimePageWord);
    }
    // 插件视图只给摘要：默认执行体是谁 + 候选名 + 去配置的入口。
    expect(text).toContain("当前默认：Pi（pi）");
    expect(text).toContain("在「Agent 运行时」页配置执行体");
    expect(tree.querySelector('a[href="/admin/agent-runtimes"]')).not.toBeNull();
    // 插件视图不读执行体清单：不再向 /admin/agent-runtimes 发请求（那是运行时页的取值通道）。
    const requestedUrls = (http.get as unknown as { mock: { calls: unknown[][] } }).mock.calls.map((call) => String(call[0]));
    expect(requestedUrls.some((url) => url.startsWith("/admin/agent-runtimes"))).toBe(false);
});

test("插件树给出默认执行体与候选清单，两者都来自生成物", async () => {
    const tree = await mountPluginView();

    const text = tree.textContent ?? "";
    // 当前默认读生成物的 defaultExecutionBody（页面不写死 "pi"）。
    expect(DEPLOY_PLUGIN_TREE.defaultExecutionBody).toBe("pi");
    expect(text).toContain("当前默认：Pi（pi）");
    // 候选集合 = 生成物里的候选清单（前端不另抄一份）：名字逐个列出，但不带运行期状态。
    for (const candidate of DEPLOY_PLUGIN_TREE.executionBodies) {
        expect(text).toContain(candidate.displayName);
    }
    // 配置入口只有既有执行体管理页那一个：插件视图只读。
    expect(tree.querySelector('a[href="/admin/agent-runtimes"]')).not.toBeNull();
});

test("折叠核心插件节点时，候选数量与当前默认仍留在行内（窄屏退化不丢信息）", async () => {
    const tree = await mountPluginView();

    const toggle = Array.from(tree.querySelectorAll<HTMLButtonElement>("button")).find((element) => element.getAttribute("aria-label") === "Agent 执行体 的依赖");
    expect(toggle).not.toBeUndefined();
    await act(async () => toggle!.click());

    const text = tree.textContent ?? "";
    expect(text).toContain("个候选执行体，当前默认 Pi");
});
