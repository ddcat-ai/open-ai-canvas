import { afterAll, afterEach, beforeEach, expect, mock, test } from "bun:test";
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
mock.module("@/components/model-logo", () => ({
    ModelLogo: ({ icon }: { icon?: string }) => <svg data-icon={icon} />,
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
        category: `分组${suffix.toUpperCase()}`,
        displayName: `模型${suffix.toUpperCase()}`,
        channelLabel: `线路${suffix.toUpperCase()}`,
        icon: suffix === "a" ? "OpenAI" : "Azure",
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

async function mount(
    initial = "picker-test::image-a",
    settings: { config?: typeof config; live?: boolean; modelFilter?: (model: string) => boolean; modelDisabledReason?: (model: string) => string; catalogSource?: "provided"; startClosed?: boolean } = {},
) {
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
                showOptionPrices
                onMissingConfig={() => missingConfigurations++}
                modelFilter={settings.modelFilter}
                modelDisabledReason={settings.modelDisabledReason}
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
    await click("模型B");
    expect(changes).toEqual(["picker-test::image-b"]);
});

test("目录刷新失败保留缓存模型的正常选择", async () => {
    useModelCatalogStore.setState({ status: "error" });
    const { changes } = await mount();
    expect(menu().textContent).toContain("仍可选择已加载模型");
    await act(async () => menu().dispatchEvent(new dom.KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }) as unknown as KeyboardEvent));
    await click("分组B");
    await click("模型B");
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

test("过滤后只剩一个渠道时直接选择模型，保留价格、标签和调用标识", async () => {
    useUserStore.setState((state) => ({ features: { ...state.features, creditsEnabled: true } }));
    const shared = {
        ...channel,
        modelCosts: channel.modelCosts!.map((item) => ({ ...item, category: "图片", displayName: "绘图", unitPriceMicrocredits: 250_000, tags: [{ text: "限时特价", color: "green" as const }] })),
    };
    const { trigger, changes } = await mount("", { config: { ...config, channels: [shared] }, modelFilter: (model) => model.endsWith("image-b") });
    await click("图片");
    expect(menu().querySelectorAll('[role="option"]')).toHaveLength(1);
    expect(menu().querySelector(".canvas-model-picker-channel-list")).toBeNull();
    expect(menu().querySelector(".canvas-model-picker-model-heading")).toBeNull();
    expect(menu().textContent).not.toContain("线路B");
    const option = button("绘图");
    expect(option.querySelector(".canvas-model-picker-option-title > svg")?.getAttribute("data-icon")).toBe("Azure");
    expect(option.querySelector(".model-picker-price")?.textContent).toContain("0.25 积分/次");
    const tags = option.querySelector(".canvas-model-picker-option-copy .canvas-model-picker-channel-tags")!;
    expect(tags.id).toBe(option.getAttribute("aria-describedby"));
    expect(tags.textContent).toContain("限时特价");
    await click("绘图");
    expect(changes).toEqual(["picker-test::image-b"]);
    await act(async () => trigger.click());
    expect(button("绘图").getAttribute("aria-selected")).toBe("true");
    expect(button("绘图").querySelector(".model-tag")?.textContent).toBe("限时特价");
});

test("同一分类下同名模型只有一个标题，每条渠道独立禁用、选中并回显", async () => {
    const shared = {
        ...channel,
        modelCosts: channel.modelCosts!.map((item) => ({ ...item, category: "图片", displayName: "绘图", tags: item.model === "image-b" ? [{ text: "推荐渠道", color: "green" as const }] : [] })),
    };
    const { trigger, changes } = await mount("", { config: { ...config, channels: [shared] }, modelDisabledReason: (model) => (model.endsWith("image-a") ? "当前线路不可用" : "") });
    expect(button("图片").textContent).toContain("1 个模型");
    await click("图片");
    const families = menu().querySelectorAll('[role="group"][aria-label="绘图"]');
    expect(families).toHaveLength(1);
    expect(families[0].querySelectorAll('[role="option"]')).toHaveLength(2);
    expect(menu().querySelector(".canvas-model-picker-mobile-header strong")?.textContent).toBe("图片");
    expect(families[0].querySelectorAll(".canvas-model-picker-model-heading")).toHaveLength(1);
    expect(families[0].querySelector(".canvas-model-picker-model-heading > svg")?.getAttribute("data-icon")).toBe("OpenAI");
    expect(families[0].querySelectorAll('[role="option"] [data-icon]')).toHaveLength(0);
    expect(button("线路A").hasAttribute("aria-describedby")).toBe(false);
    expect(button("线路B").getAttribute("aria-selected")).toBe("false");
    expect(button("线路B").querySelector(".canvas-model-picker-option-check")).not.toBeNull();
    const tags = button("线路B").querySelector(".canvas-model-picker-option-copy .canvas-model-picker-channel-tags")!;
    expect(tags.id).toBe(button("线路B").getAttribute("aria-describedby"));
    expect(tags.querySelector('.model-tag[data-color="green"]')?.textContent).toBe("推荐渠道");
    expect(button("线路A").disabled).toBe(true);
    expect(button("线路A").textContent).toContain("当前线路不可用");
    await act(async () => tags.querySelector<HTMLElement>(".model-tag")!.click());
    expect(changes).toEqual(["picker-test::image-b"]);
    expect(trigger.textContent).toContain("绘图 · 线路B");
    await act(async () => trigger.click());
    expect(button("线路B").getAttribute("aria-selected")).toBe("true");
    expect(button("线路B").querySelector(".canvas-model-picker-option-copy .model-tag")?.textContent).toBe("推荐渠道");
    expect(button("线路B").querySelector(".canvas-model-picker-option-check svg")).not.toBeNull();
    expect(button("线路A").querySelector(".canvas-model-picker-option-check svg")).toBeNull();
});

test("同名模型从键盘展开时焦点落在已选渠道，而不是首条渠道", async () => {
    const shared = { ...channel, modelCosts: channel.modelCosts!.map((item) => ({ ...item, category: "图片", displayName: "绘图" })) };
    const { trigger } = await mount("picker-test::image-b", { config: { ...config, channels: [shared] }, startClosed: true });
    await act(async () => trigger.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }) as unknown as KeyboardEvent));
    await act(async () => new Promise<void>((resolve) => window.requestAnimationFrame(() => resolve())));
    expect(document.activeElement === button("线路B")).toBe(true);
    await act(async () => menu().dispatchEvent(new dom.KeyboardEvent("keydown", { key: "ArrowUp", bubbles: true }) as unknown as KeyboardEvent));
    expect(document.activeElement === button("线路A")).toBe(true);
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
    expect(button("模型A").getAttribute("aria-selected")).toBe("true");
    await click("分组B");
    await click("模型B");
    expect(changes).toEqual(["picker-test::image-b"]);
    expect(document.querySelector(".canvas-model-picker-menu")).toBeNull();

    await act(async () => trigger.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }) as unknown as KeyboardEvent));
    expect(button("模型B").getAttribute("aria-selected")).toBe("true");
    await act(async () => menu().dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Escape", bubbles: true }) as unknown as KeyboardEvent));
    expect(trigger.getAttribute("aria-expanded")).toBe("false");
    expect(document.activeElement).toBe(trigger);
});
