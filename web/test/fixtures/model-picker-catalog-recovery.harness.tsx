import { afterAll, afterEach, beforeEach, expect, mock, spyOn, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/" });
for (const key of ["document", "navigator", "HTMLElement", "HTMLBodyElement", "HTMLHtmlElement", "Element", "SVGElement", "ShadowRoot", "Node", "CustomEvent", "MutationObserver", "ResizeObserver"] as const) {
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value: dom[key] });
}
Object.assign(globalThis, {
    window: dom,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    requestAnimationFrame: dom.requestAnimationFrame.bind(dom),
    cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
});
const { act, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { ConfigProvider } = await import("antd");
let reloads = 0;
let missingConfigurations = 0;
mock.module("@/lib/user-session", () => ({
    refreshSystemChannels: async () => {
        reloads++;
        useModelCatalogStore.setState({ status: "loading" });
        await Promise.resolve();
        useConfigStore.setState({ config });
        useModelCatalogStore.setState({ status: "ready" });
    },
}));
const { ModelPicker } = await import("../../src/components/model-picker");
const { createModelChannel, defaultConfig, normalizeConfigSnapshot, useConfigStore } = await import("../../src/stores/use-config-store");
const { defaultModelCapabilityConfig } = await import("../../src/lib/model-capabilities");
const { useUserStore } = await import("../../src/stores/use-user-store");
const { useModelCatalogStore } = await import("../../src/stores/use-model-catalog-store");
const user = { id: "picker-user", username: "fixture", displayName: "fixture", role: "user" as const, status: "active" as const };
const channel = createModelChannel({
    id: "picker-test",
    name: "本地测试",
    scope: "system",
    models: ["image-a", "image-b"],
    modelCosts: ["a", "b"].map((suffix) => ({
        model: `image-${suffix}`,
        displayName: `分组${suffix.toUpperCase()}`,
        channelLabel: `线路${suffix.toUpperCase()}`,
        capability: "image" as const,
        unitPriceMicrocredits: 0,
        capabilityConfig: defaultModelCapabilityConfig("openai-image", `image-${suffix}`),
    })),
});
const config = normalizeConfigSnapshot({ config: { ...defaultConfig, channels: [channel], imageModel: "picker-test::image-a", imageModels: ["picker-test::image-a", "picker-test::image-b"] } }).config;
const roots: ReturnType<typeof createRoot>[] = [];

beforeEach(() => {
    reloads = 0;
    missingConfigurations = 0;
    useUserStore.setState((state) => ({ user, hydrated: true, features: { ...state.features, creditsEnabled: false, customChannelsEnabled: false } }));
    useModelCatalogStore.setState({ status: "ready" });
});

async function mount(initial = "picker-test::image-a", settings: { config?: typeof config; live?: boolean; modelFilter?: (model: string) => boolean; catalogSource?: "provided"; startClosed?: boolean } = {}) {
    const changes: string[] = [];
    function Harness() {
        const [value, setValue] = useState(initial);
        const storedConfig = useConfigStore((state) => state.config);
        return (
            <ModelPicker
                config={settings.live ? storedConfig : settings.config || config}
                value={value}
                capability="image"
                showSelectedPrice={false}
                onMissingConfig={() => missingConfigurations++}
                modelFilter={settings.modelFilter}
                catalogSource={settings.catalogSource}
                onChange={(next) => {
                    changes.push(next);
                    setValue(next);
                }}
            />
        );
    }
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    roots.push(root);
    await act(async () =>
        root.render(
            <ConfigProvider theme={{ token: { motion: false } }}>
                <Harness />
            </ConfigProvider>,
        ),
    );
    const trigger = host.querySelector<HTMLButtonElement>("button")!;
    if (!settings.startClosed) await act(async () => trigger.click());
    return { trigger, changes };
}
function menu() {
    return document.querySelector<HTMLElement>(".canvas-model-picker-menu")!;
}
function button(text: string) {
    return Array.from(menu().querySelectorAll<HTMLButtonElement>("button")).find((item) => item.textContent?.includes(text))!;
}
async function click(text: string) {
    const target = button(text);
    expect(target, `缺少按钮 ${text}`).toBeDefined();
    await act(async () => target.click());
}
afterEach(async () => {
    for (const root of roots.splice(0)) await act(async () => root.unmount());
    document.body.innerHTML = "";
});
afterAll(() => dom.happyDOM.abort());

test("更换参考视频时立即移除旧报价，忽略迟到的回执，失败时不复用历史金额", async () => {
    const api = await import("../../src/services/api/logical-models");
    const { useCurrentModelQuote } = await import("../../src/hooks/use-current-model-quote");
    type Response = Awaited<ReturnType<typeof api.quoteModel>>;
    const calls: Array<ReturnType<typeof Promise.withResolvers<Response>>> = [];
    const quote = spyOn(api, "quoteModel").mockImplementation(() => {
        const request = Promise.withResolvers<Response>();
        calls.push(request);
        return request.promise;
    });
    const host = document.createElement("div");
    const root = createRoot(host);
    roots.push(root);
    const renders: (number | undefined)[] = [];
    function Price({ ms }: { ms: number }) {
        const result = useCurrentModelQuote({ channelId: "a", modelKey: "video", intent: { capability: "video", inputs: { video: 1 }, referenceVideoDurationsMs: [ms] } }, true);
        renders.push(result?.amountMicrocredits);
        return <span>{result?.amountMicrocredits}</span>;
    }
    const render = (ms: number) => act(async () => root.render(<Price ms={ms} />));
    const respond = (index: number, amount: number) => act(async () => calls[index].resolve({ quote: { amountMicrocredits: amount } } as Response));
    try {
        await render(10000);
        await respond(0, 990000000);
        expect(host.textContent).toBe("990000000");
        renders.length = 0;
        await render(2000);
        expect(renders[0]).toBeUndefined();
        await render(3000);
        await respond(2, 612000000);
        await respond(1, 558000000);
        expect(host.textContent).toBe("612000000");
        await render(4000);
        await act(async () => calls[3].reject(new Error("quote unavailable")));
        expect(host.textContent).toBe("");
    } finally {
        quote.mockRestore();
    }
});

test("参数不变时会员到期、分组倍率和目录价格变化也会重新报价", async () => {
    const api = await import("../../src/services/api/logical-models");
    const { useCurrentModelQuote } = await import("../../src/hooks/use-current-model-quote");
    type Response = Awaited<ReturnType<typeof api.quoteModel>>;
    const calls: Array<ReturnType<typeof Promise.withResolvers<Response>>> = [];
    const quote = spyOn(api, "quoteModel").mockImplementation(() => {
        const request = Promise.withResolvers<Response>();
        calls.push(request);
        return request.promise;
    });
    const host = document.createElement("div");
    const root = createRoot(host);
    roots.push(root);
    const group = { code: "vip", name: "会员", badgeLabel: "", badgeStyle: "none" as const, ratioBasisPoints: 5000 };
    useUserStore.getState().setUserGroup(group);
    function Price({ inputRate }: { inputRate: number }) {
        const result = useCurrentModelQuote({ channelId: "a", modelKey: "video", intent: { capability: "video", inputs: { video: 1 }, referenceVideoDurationsMs: [10000] } }, true, [
            {
                model: "video",
                capability: "video",
                billingMode: "per_second",
                unitPriceMicrocredits: 90000000,
                referenceVideoBilling: true,
                logicalPriceTiers: [
                    {
                        selector: {},
                        resolution: "*",
                        videoSeconds: 0,
                        billingMode: "per_second",
                        unitPriceMicrocredits: 90000000,
                        referenceVideoUnitPriceMicrocredits: inputRate,
                        inputTokenPriceMicrocredits: 0,
                        outputTokenPriceMicrocredits: 0,
                        cachedTokenPriceMicrocredits: 0,
                    },
                ],
            },
        ]);
        return <span>{result?.amountMicrocredits}</span>;
    }
    const render = (inputRate: number) => act(async () => root.render(<Price inputRate={inputRate} />));
    const respond = (index: number, amount: number) => act(async () => calls[index].resolve({ quote: { amountMicrocredits: amount } } as Response));
    try {
        await render(54000000);
        await respond(0, 495000000);
        await render(54000000);
        expect(calls).toHaveLength(1);
        await act(async () => useUserStore.getState().setUserGroup({ ...group, code: "default", ratioBasisPoints: 10000 }));
        expect(host.textContent).toBe("");
        await respond(1, 990000000);
        expect(host.textContent).toBe("990000000");
        await render(90000000);
        expect(host.textContent).toBe("");
        await act(async () => useUserStore.getState().setUserGroup({ ...group, code: "default", ratioBasisPoints: 20000 }));
        await respond(3, 2700000000);
        await respond(2, 1350000000);
        expect(host.textContent).toBe("2700000000");
        expect(calls).toHaveLength(4);
    } finally {
        await act(async () => root.unmount());
        roots.splice(roots.indexOf(root), 1);
        useUserStore.getState().setUserGroup(null);
        quote.mockRestore();
    }
});

test("目录加载失败提供重试而不误跳配置，恢复后可选择模型", async () => {
    useConfigStore.setState({ config: defaultConfig });
    useModelCatalogStore.setState({ status: "loading" });
    const { changes } = await mount("", { live: true });
    expect(menu().textContent).toContain("正在加载模型");
    expect(button("重新加载")).toBeUndefined();
    expect(missingConfigurations).toBe(0);
    await act(async () => useModelCatalogStore.setState({ status: "error" }));
    expect(menu().textContent).toContain("模型列表加载失败");
    await click("重新加载");
    expect(reloads).toBe(1);
    await click("分组B");
    await click("线路B");
    expect(changes).toEqual(["picker-test::image-b"]);
});

test("目录刷新失败保留缓存模型的正常选择", async () => {
    useModelCatalogStore.setState({ status: "error" });
    const { changes } = await mount();
    expect(menu().textContent).toContain("仍可选择已加载模型");
    await act(async () => menu().dispatchEvent(new dom.KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }) as unknown as KeyboardEvent));
    await click("分组B");
    await click("线路B");
    expect(changes).toEqual(["picker-test::image-b"]);
    expect(reloads).toBe(0);
});

test("目录错误不影响纯个人配置和独立传入的预览目录", async () => {
    useModelCatalogStore.setState({ status: "error" });
    const personal = { ...config, channels: config.channels.map((item) => ({ ...item, scope: "user" as const })) };
    await mount(undefined, { config: personal });
    expect(menu().querySelector('[role="option"]')).not.toBeNull();
    expect(menu().textContent).not.toContain("加载失败");
    await act(async () => roots.pop()!.unmount());
    document.body.innerHTML = "";
    await mount(undefined, { catalogSource: "provided" });
    expect(menu().querySelector('[role="option"]')).not.toBeNull();
    expect(menu().textContent).not.toContain("加载失败");
});

test("已成功读取的空目录仍保留原有缺少配置回调", async () => {
    useConfigStore.setState({ config: defaultConfig });
    const { changes } = await mount("", { live: true });
    expect(missingConfigurations).toBe(1);
    expect(menu().querySelector('[role="option"]')).toBeNull();
    expect(button("重新加载")).toBeUndefined();
    expect(changes).toEqual([]);
});

test("模型菜单仅在打开时计算目录，键盘重新打开定位到新选中的模型", async () => {
    let otherModelLabelReads = 0;
    const [selectedModel, otherModel] = channel.modelCosts!;
    const measuredChannel = {
        ...channel,
        modelCosts: [
            selectedModel,
            {
                ...otherModel,
                get displayName() {
                    otherModelLabelReads++;
                    return otherModel.displayName;
                },
            },
        ],
    };
    const { trigger, changes } = await mount(undefined, { config: { ...config, channels: [measuredChannel] }, startClosed: true });

    expect(otherModelLabelReads).toBe(0);
    await act(async () => trigger.click());
    expect(otherModelLabelReads).toBeGreaterThan(0);
    expect(button("线路A").getAttribute("aria-selected")).toBe("true");
    await click("分组B");
    await click("线路B");
    expect(changes).toEqual(["picker-test::image-b"]);
    expect(document.querySelector(".canvas-model-picker-menu")).toBeNull();

    await act(async () => trigger.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }) as unknown as KeyboardEvent));
    expect(button("线路B").getAttribute("aria-selected")).toBe("true");
    await act(async () => menu().dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Escape", bubbles: true }) as unknown as KeyboardEvent));
    expect(trigger.getAttribute("aria-expanded")).toBe("false");
    expect(document.activeElement).toBe(trigger);
});
