import { afterAll, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "https://shop.example.test/shop/script" });
for (const [key, value] of Object.entries({ window: dom, document: dom.document, navigator: dom.navigator, HTMLElement: dom.HTMLElement, Element: dom.Element, Node: dom.Node, IS_REACT_ACT_ENVIRONMENT: true }))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
const { act, createElement, forwardRef } = await import("react");
mock.module("../../src/pages/shop/script/library/studio-covers", () => ({ studioCover: () => "" }));
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const animated = new Map();
mock.module("motion/react", () => ({
    AnimatePresence: ({ children }: any) => children,
    LayoutGroup: ({ children }: any) => children,
    useReducedMotion: () => true,
    motion: new Proxy(
        {},
        {
            get: (_, tag: string) => {
                if (!animated.has(tag))
                    animated.set(
                        tag,
                        forwardRef(({ initial, animate, exit, transition, layoutId, children, ...props }: any, ref) => createElement(tag, { ...props, ref }, children)),
                    );
                return animated.get(tag);
            },
        },
    ),
}));
mock.module("antd", () => ({
    App: { useApp: () => ({ message: { error() {}, warning() {}, success() {} } }) },
    Input: (props: any) => createElement("input", props),
    Modal: () => null,
    Popover: ({ children }: any) => children,
    Switch: () => null,
    Tooltip: ({ children }: any) => children,
}));
mock.module("react-router", () => ({ useLocation: () => ({ pathname: "/shop/script", search: "" }), useNavigate: () => () => {} }));
mock.module("../../src/stores/use-user-store", () => ({ useUserStore: (selector: any) => selector({ user: { id: "test" } }) }));
const state: any = { feature: "viral", publicConfig: {}, disabledKinds: [], setFeature: mock(), refreshProjects: async () => {}, images: [] };
let plan: any;
mock.module("../../src/pages/ecommerce/video/use-ecommerce-video", () => ({ useEcommerceVideo: () => state }));
const usePlan = mock(() => plan);
mock.module("../../src/pages/ecommerce/video/use-viral-plan", () => ({ useViralPlan: usePlan }));
mock.module("../../src/pages/ecommerce/video/video-results", () => ({ EcommerceVideoResults: () => null }));
mock.module("../../src/pages/shop/resizable-panes", () => ({ ResizablePanes: ({ center }: any) => center }));
mock.module("../../src/pages/shop/script/script-drafts", () => ({ useScriptDrafts: () => ({ refetch: async () => {} }), ScriptDrafts: () => null }));
mock.module("../../src/pages/shop/script/script-spec", () => ({ ScriptPop: () => null }));
mock.module("../../src/pages/shop/script/script-composer", () => ({ ScriptComposer: () => <textarea aria-label="AI 输入框" /> }));
mock.module("../../src/pages/shop/script/script-studio-catalog", () => ({ useStudioCatalog: () => ({}), StudioTemplateGallery: () => null, applyStudioChoicePrompt: mock() }));
const { default: ShopScript } = await import("../../src/pages/shop/shop-script");
const { ShopScriptAccess } = await import("../../src/pages/shop/script/script-access");
const host = document.createElement("div");
document.body.append(host);
const root = createRoot(host);
const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });

async function render(mode: "studio" | "direct", running: boolean, error = "", stage = "素材检查") {
    plan = {
        options: { mode, format: "", scene: "free" },
        hydrating: false,
        running,
        busy: running,
        error,
        project: { id: "draft", stage, status: running ? "analyzing" : "analyzed", progress: 10, analysisPreview: "测试分析内容", parameters: { viral: { mode } } },
        patch() {},
    };
    await act(async () => root.render(<QueryClientProvider client={queryClient}><ShopScript /></QueryClientProvider>));
    return host.querySelector(".ss-center-body")!;
}

test("弹窗识别和写脚本期间，背景均不显示分析，输入框仍在", async () => {
    for (const stage of ["素材检查", "正在写脚本"]) {
        const body = await render("studio", true, "", stage);
        expect(body.querySelector(".ss-run-progress")).toBeNull();
        expect(body.hasAttribute("data-session")).toBe(false);
        expect(host.querySelector("textarea")).not.toBeNull();
    }
});
test("弹窗错误不会泄露到背景", async () => {
    expect((await render("studio", false, "识别失败")).querySelector('[role="alert"]')).toBeNull();
});
test("直接生成保留背景进度、失败和完成状态", async () => {
    expect((await render("direct", true)).textContent).toContain("测试分析内容");
    expect((await render("direct", false, "提交失败")).querySelector('[role="alert"]')?.textContent).toBe("提交失败");
    expect((await render("direct", false, "", "已提交视频")).textContent).toContain("已提交视频");
});
test("直接生成切换回弹窗策划会移除背景进度，恢复直接任务时重新显示", async () => {
    await render("direct", true);
    expect((await render("studio", true)).querySelector(".ss-run-progress")).toBeNull();
    expect((await render("direct", true)).querySelector(".ss-run-progress")).not.toBeNull();
});
test.each(["script", "home"] as const)("后台关闭 viral 后 %s 不切换功能、不启动或重试策划", async (workspace) => {
    const mount = async () =>
        act(async () =>
            root.render(
                workspace === "script" ? (
                    <ShopScript />
                ) : (
                    <ShopScriptAccess workspace="home">
                        {() => {
                            usePlan();
                            return <textarea />;
                        }}
                    </ShopScriptAccess>
                ),
            ),
        );
    try {
        state.disabledKinds = ["viral"];
        state.setFeature.mockClear();
        usePlan.mockClear();
        for (const feature of ["viral", "replace"]) {
            state.feature = feature;
            await mount();
            expect(host.textContent).toContain("暂未开放");
            expect(host.querySelector("textarea")).toBeNull();
        }
        expect(usePlan).not.toHaveBeenCalled();
        expect(state.setFeature).not.toHaveBeenCalled();
        state.disabledKinds = [];
        await mount();
        expect(state.setFeature).toHaveBeenCalledTimes(1);
        expect(state.setFeature).toHaveBeenCalledWith("viral");
    } finally {
        state.feature = "viral";
        state.disabledKinds = [];
    }
});
afterAll(async () => {
    await act(async () => root.unmount());
    dom.happyDOM.abort();
});
