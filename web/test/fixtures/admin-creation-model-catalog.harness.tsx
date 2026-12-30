import { expect, spyOn, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/" });
for (const key of ["document", "navigator", "HTMLElement", "HTMLBodyElement", "HTMLHtmlElement", "HTMLAnchorElement", "HTMLInputElement", "Element", "SVGElement", "ShadowRoot", "Node", "CustomEvent", "MutationObserver", "ResizeObserver"] as const) {
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value: dom[key] });
}
Object.assign(globalThis, {
    window: dom,
    localStorage: dom.localStorage,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    requestAnimationFrame: dom.requestAnimationFrame.bind(dom),
    cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
    __APP_VERSION__: "test",
});
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App, ConfigProvider } = await import("antd");
const { MemoryRouter, Route, Routes, useLocation } = await import("react-router");
const { default: AdminPage } = await import("../../src/pages/admin");
const { default: ChannelsPage } = await import("../../src/pages/admin/channels/channels-page");
const { AGENT_CHANNELS_CHANGED } = await import("../../src/lib/agent-page-context");
const { suspendUserSession } = await import("../../src/lib/user-session");
const { setActiveUserScope } = await import("../../src/lib/user-scope");
const { http } = await import("../../src/services/api/request");
const { createModelChannel, normalizeConfigSnapshot, defaultConfig, useConfigStore } = await import("../../src/stores/use-config-store");
const { useUserStore } = await import("../../src/stores/use-user-store");
import type { PublicChannelModel } from "../../src/services/api/logical-models";

const model = (domain: string, displayName: string, available = true): PublicChannelModel => ({
    id: displayName,
    modelKey: `${domain}-${displayName}`,
    category: `${domain}分类`,
    displayName,
    channelLabel: `${displayName}线路`,
    icon: "",
    capability: domain,
    priceTiers: [],
    pricingMode: "fixed_request",
    priceLabel: "",
    available,
});

const button = (selector: string) => document.querySelector<HTMLButtonElement>(selector)!;
const menu = () => document.querySelector<HTMLElement>(".canvas-model-picker-menu")!;
const preview = () => document.querySelector<HTMLElement>(".admin-creation-catalog-dialog")!;
const previewTrigger = () => Array.from(document.querySelectorAll("button")).find((entry) => entry.textContent === "创作端模型预览");

function RouteProbe() {
    return <span data-test-search={useLocation().search} />;
}

async function chooseMode(value: string) {
    const labels: Record<string, string> = { video: "视频", image: "图片", text: "文本" };
    const item = Array.from(preview().querySelectorAll(".ant-segmented-item-label")).find((element) => element.textContent === labels[value]);
    await act(async () => item!.closest("label")!.querySelector<HTMLInputElement>("input")!.click());
    await act(async () => button(".creation-model-picker").click());
}

test("渠道页仅向管理员展示只读创作模型预览，并保留服务商向导和目录刷新", async () => {
    setActiveUserScope("catalog-admin");
    useUserStore.setState((state) => ({
        user: { id: "catalog-admin", username: "catalog-admin", displayName: "catalog-admin", role: "user", status: "active" },
        hydrated: true,
        features: { ...state.features, creditsEnabled: true, customChannelsEnabled: false },
    }));
    const personal = createModelChannel({ id: "private-channel", name: "未开放个人线路", scope: "user", models: ["private-video"] });
    useConfigStore.setState({ config: normalizeConfigSnapshot({ config: { ...defaultConfig, channels: [personal] } }).config });
    const list = [model("video", "可见视频"), model("image", "可见图片"), model("text", "可见文本"), model("video", "停用视频", false)];
    let activeModels = list;
    let catalogRequests = 0;
    let catalogAvailable = false;
    const get = spyOn(http, "get").mockImplementation(async (path) => {
        switch (path) {
            case "/admin/references":
                return { users: [], channels: [] };
            case "/admin/channels":
                return { channels: [], total: 0 };
            case "/admin/channel-websites":
                return { websites: [] };
            case "/admin/channel-models/health":
                return { items: [] };
            case "/admin/provider-catalog":
                return { providers: [], tags: [] };
            case "/model-catalog":
                catalogRequests += 1;
                if (!catalogAvailable) throw new Error("目录暂不可用");
                return { source: "system", channels: [{ id: "test-channel", name: "授权渠道", displayName: "授权渠道", models: activeModels }] };
            default:
                throw new Error(`未声明的请求：${path}`);
        }
    });
    const quoteRequests: Array<{ channelId?: string; modelKey?: string; intent: { capability: string; options?: Record<string, unknown> } }> = [];
    const post = spyOn(http, "post").mockImplementation(async (path, body) => {
        if (path !== "/model-catalog/quote") throw new Error(`预览不应发送生成请求：${path}`);
        const request = body as (typeof quoteRequests)[number];
        quoteRequests.push(request);
        const seconds = Number(request.intent.options?.videoSeconds) || 1;
        return {
            quote:
                request.intent.capability === "video"
                    ? { logicalModelId: "", billingMode: "per_second", quantity: seconds, amountMicrocredits: seconds * 10_000_000, estimated: false }
                    : { logicalModelId: "", billingMode: "fixed_request", quantity: 1, amountMicrocredits: 5_000_000, estimated: true },
        };
    });
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    try {
        await act(async () =>
            root.render(
                <ConfigProvider theme={{ token: { motion: false } }}>
                    <App>
                        <MemoryRouter initialEntries={["/admin/channels?setup=new&filter=kept"]}>
                            <RouteProbe />
                            <Routes>
                                <Route path="/admin" element={<AdminPage />}>
                                    <Route path="channels" element={<ChannelsPage />} />
                                </Route>
                            </Routes>
                        </MemoryRouter>
                    </App>
                </ConfigProvider>,
            ),
        );
        expect(document.body.textContent).toContain("无权限");
        expect(previewTrigger()).toBeUndefined();
        expect(get).not.toHaveBeenCalled();
        await act(async () => useUserStore.setState(({ user }) => ({ user: { ...user!, role: "admin" } })));
        expect(document.querySelector("[data-test-search]")?.getAttribute("data-test-search")).toBe("?filter=kept");
        expect(document.querySelector(".pcw-root [aria-label='接入步骤']")).not.toBe(null);
        await act(async () => button(".pcw-root .ant-modal-close").click());

        await act(async () => previewTrigger()!.click());
        expect(preview().querySelector('[role="status"]')?.textContent).toContain("读取创作端模型失败");
        catalogAvailable = true;
        const retry = Array.from(preview().querySelectorAll("button")).find((entry) => entry.textContent?.replace(/\s/g, "") === "重试")!;
        await act(async () => retry.click());
        expect(Array.from(preview().querySelectorAll(".ant-segmented-item-label"), (element) => element.textContent)).toEqual(["视频", "图片", "文本"]);
        await act(async () => button(".creation-model-picker").click());
        expect(menu().textContent).toContain("video分类");
        const group = Array.from(menu().querySelectorAll("button")).find((entry) => entry.textContent?.includes("video分类"))!;
        await act(async () => group.click());
        expect(menu().textContent).not.toContain("可见视频线路");
        expect(menu().textContent).not.toContain("停用视频");
        expect(menu().textContent).not.toContain("private-video");
        const route = Array.from(menu().querySelectorAll<HTMLButtonElement>('[role="option"]')).find((entry) => entry.textContent?.includes("可见视频"))!;
        await act(async () => route.click());
        expect(button(".creation-model-picker").textContent).toContain("可见视频");
        // 视频模拟计价：默认时长报价后显示原价与倍率乘积，改倍率只做前端乘积不发新请求。
        await act(async () => new Promise((resolve) => setTimeout(resolve, 450)));
        expect(quoteRequests.length).toBe(1);
        expect(quoteRequests[0].intent.capability).toBe("video");
        const simResult = () => preview().querySelector(".admin-creation-catalog-sim-result")!.textContent!;
        expect(simResult()).toContain("原价");
        expect(simResult()).toContain("按秒计费");
        const multiplierInput = preview().querySelector<HTMLInputElement>('[aria-label="模拟倍率"]')!;
        const setNativeValue = (input: HTMLInputElement, value: string) => {
            const setter = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(input), "value")?.set;
            setter?.call(input, value);
            input.dispatchEvent(new dom.Event("input", { bubbles: true }));
            input.dispatchEvent(new dom.Event("change", { bubbles: true }));
        };
        await act(async () => setNativeValue(multiplierInput, "2"));
        await act(async () => multiplierInput.dispatchEvent(new dom.Event("blur", { bubbles: true })));
        expect(simResult()).toContain("× 2 = 模拟");
        expect(quoteRequests.length).toBe(1);
        // 参考音频上限为 0 时不展示控件；视频条数只做前端乘数不发新请求。
        expect(preview().querySelector('[aria-label="参考音频段数"]')).toBe(null);
        const countInput = preview().querySelector<HTMLInputElement>('[aria-label="生成条数"]')!;
        await act(async () => setNativeValue(countInput, "3"));
        await act(async () => countInput.dispatchEvent(new dom.Event("blur", { bubbles: true })));
        expect(simResult()).toContain("× 3 条");
        expect(quoteRequests.length).toBe(1);
        await chooseMode("image");
        const imageGroup = Array.from(menu().querySelectorAll("button")).find((entry) => entry.textContent?.includes("image分类"))!;
        await act(async () => imageGroup.click());
        expect(menu().textContent).not.toContain("可见图片线路");
        const imageRoute = Array.from(menu().querySelectorAll<HTMLButtonElement>('[role="option"]')).find((entry) => entry.textContent?.includes("可见图片"))!;
        await act(async () => imageRoute.click());
        await act(async () => new Promise((resolve) => setTimeout(resolve, 450)));
        expect(quoteRequests.at(-1)?.intent.capability).toBe("image");
        expect(simResult()).toContain("预估 原价 5 积分");
        await chooseMode("text");
        expect(menu().textContent).toContain("text分类");
        expect(preview().querySelector(".admin-creation-catalog-sim")).toBe(null);
        activeModels = list.filter((entry) => entry.displayName !== "可见视频").concat(model("video", "新增视频"));
        await act(async () => dom.dispatchEvent(new dom.Event(AGENT_CHANNELS_CHANGED)));
        await chooseMode("video");
        await act(async () => menu().querySelector<HTMLButtonElement>(".canvas-model-picker-brand")!.click());
        expect(menu().textContent).toContain("新增视频");
        expect(menu().textContent).not.toContain("可见视频");
        await act(async () => button(".admin-creation-catalog-dialog .ant-modal-close").click());
        expect(preview()).toBe(null);
        await act(async () => previewTrigger()!.click());
        expect(button(".creation-model-picker").textContent).toContain("选择视频模型");
        expect(catalogRequests).toBe(4);
        expect(quoteRequests.length).toBeGreaterThan(0);
        expect(post.mock.calls.every(([path]) => path === "/model-catalog/quote")).toBe(true);
    } finally {
        await act(async () => root.unmount());
        get.mockRestore();
        post.mockRestore();
        suspendUserSession();
        dom.happyDOM.abort();
    }
});
