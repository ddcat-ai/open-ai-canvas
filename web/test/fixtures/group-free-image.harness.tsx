import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { UserGroup } from "../../src/services/api/user-groups";

const dom = new Window({ url: "http://localhost/" });
Object.defineProperty(dom.Element.prototype, "animate", { configurable: true, value: undefined });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLBodyElement: dom.HTMLBodyElement,
    HTMLHtmlElement: dom.HTMLHtmlElement,
    HTMLInputElement: dom.HTMLInputElement,
    HTMLTextAreaElement: dom.HTMLTextAreaElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    ResizeObserver: dom.ResizeObserver,
    MutationObserver: dom.MutationObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    requestAnimationFrame: dom.requestAnimationFrame.bind(dom),
    cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });

const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App, ConfigProvider } = await import("antd");
const { AdminProvider } = await import("../../src/pages/admin/admin-context");
const { UserGroupEditor } = await import("../../src/pages/admin/user-groups/user-group-editor");
const { apiClient } = await import("../../src/services/api/request");
const { ModelPicker } = await import("../../src/components/model-picker");
const { createModelChannel, defaultConfig } = await import("../../src/stores/use-config-store");
const { useUserStore } = await import("../../src/stores/use-user-store");
const { defaultModelCapabilityConfig } = await import("../../src/lib/model-capabilities");
const { MemoryRouter } = await import("react-router");
afterAll(() => dom.happyDOM.abort());
const noop = () => {};
function input(id: string, value: string) {
    const element = document.getElementById(id) as HTMLInputElement;
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(element, value);
    element.dispatchEvent(new Event("input", { bubbles: true }));
}

test("真实抽屉配置新分组、校验时间、回显并关闭活动", async () => {
    const original = apiClient.defaults.adapter;
    const writes: Array<{ method: string; body: UserGroup }> = [];
    const channel = { id: "row", channelName: "渠道 A", modelKey: "draw", displayName: "画图", capability: "image" };
    const logical = { id: "logic", code: "img", name: "画师", capability: "image" };
    apiClient.defaults.adapter = async (config) => {
        let data;
        if (config.url === "/admin/references") data = { users: [], channels: [] };
        else if (config.url === "/admin/channel-models") data = { models: [channel, { ...channel, id: "video", capability: "video", displayName: "视频" }] };
        else if (config.url === "/admin/logical-models") data = { models: [logical] };
        else {
            const group = { ...JSON.parse(config.data), id: "group" };
            writes.push({ method: config.method!, body: group });
            data = { group };
        }
        return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data } };
    };
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const render = (group: UserGroup | null) =>
        act(async () =>
            root.render(
                <ConfigProvider theme={{ token: { motion: false } }}>
                    <App>
                        <AdminProvider>
                            <UserGroupEditor open group={group} onClose={noop} onSaved={noop} />
                        </AdminProvider>
                    </App>
                </ConfigProvider>,
            ),
        );
    const save = async () => {
        await act(async () => {
            const btn = Array.from(document.querySelectorAll("button")).find((b) => b.textContent?.replace(/\s/g, "") === "保存");
            btn!.click();
        });
        await act(async () => {
            await new Promise((r) => setTimeout(r, 180));
        });
    };
    const toggle = () => act(async () => (document.querySelector('[aria-label="限时免费生图"]') as HTMLElement).click());
    try {
        await render(null);
        await toggle();
        await act(async () => {
            input("code", "promo");
            input("name", "活动");
        });
        await save();
        expect(writes).toHaveLength(0);
        expect(document.getElementById("freeImageModels")!.getAttribute("aria-invalid")).toBe("true");
        await act(async () => {
            document.getElementById("freeImageModels")!.dispatchEvent(new dom.MouseEvent("mousedown", { bubbles: true }) as unknown as Event);
        });
        const options = Array.from(document.querySelectorAll<HTMLElement>(".ant-select-item-option"));
        expect(options.map((o) => o.textContent)).toEqual(["渠道 A · 画图 (draw)", "画师 (img)"]);
        for (const option of options) await act(async () => option.click());
        await act(async () => {
            input("freeImageStart", "2027-01-01T00:15");
            input("freeImageEnd", "2027-01-01T00:15");
        });
        await save();
        expect(writes).toHaveLength(0);
        expect(document.getElementById("freeImageEnd")!.getAttribute("aria-invalid")).toBe("true");
        await act(async () => input("freeImageEnd", "2027-01-01T01:15"));
        await save();
        expect(writes[0]?.method).toBe("post");
        expect(writes[0].body.freeImagePromotion).toEqual({ channelModelIds: ["row"], logicalModelIds: ["logic"], startsAt: new Date(2027, 0, 1, 0, 15).toISOString(), endsAt: new Date(2027, 0, 1, 1, 15).toISOString() });
        await render(writes[0].body);
        expect((document.getElementById("freeImageStart") as HTMLInputElement).value).toContain("2027-01-01T00:15");
        expect(document.querySelectorAll(".ant-select-selection-item").length).toBeGreaterThanOrEqual(2);
        await save();
        expect(writes[1]?.body.freeImagePromotion).toEqual(writes[0].body.freeImagePromotion);
        await toggle();
        await save();
        expect(writes[2]).toMatchObject({ method: "patch", body: { freeImagePromotion: null } });
    } finally {
        await act(async () => root.unmount());
        host.remove();
        apiClient.defaults.adapter = original;
    }
});

test("同一请求跨开始及结束时间自动显示实际价格", async () => {
    const original = apiClient.defaults.adapter;
    let calls = 0;
    apiClient.defaults.adapter = async (config) => {
        ++calls;
        const quote = { amountMicrocredits: calls === 2 ? 0 : 5000000, nextPriceChangeAt: calls < 3 ? new Date(Date.now() + 100).toISOString() : undefined };
        return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data: { quote } } };
    };
    const channel = createModelChannel({
        id: "channel",
        scope: "system",
        models: ["draw"],
        modelCosts: [
            {
                model: "draw",
                modelKey: "draw",
                channelId: "channel",
                displayName: "画图",
                capability: "image",
                protocol: "openai-image",
                billingMode: "fixed_request",
                unitPriceMicrocredits: 5000000,
                capabilityConfig: defaultModelCapabilityConfig("openai-image"),
            },
        ],
    });
    const config = { ...defaultConfig, channels: [channel], imageModel: "channel::draw", model: "channel::draw" };
    const previousUser = useUserStore.getState().user;
    useUserStore.setState({ user: { id: "member", username: "member", displayName: "会员", role: "user", status: "active" }, hydrated: true });
    const host = document.createElement("div");
    const root = createRoot(host);
    try {
        await act(async () =>
            root.render(
                <MemoryRouter>
                    <App>
                        <ModelPicker config={config} value={config.model} capability="image" onChange={noop} />
                    </App>
                </MemoryRouter>,
            ),
        );
        expect(host.querySelector(".model-picker-price")?.textContent).toBe("5");
        await act(async () => {
            await new Promise((r) => setTimeout(r, 190));
        });
        expect(host.querySelector(".model-picker-price")?.textContent).toBe("0");
        await act(async () => {
            await new Promise((r) => setTimeout(r, 190));
        });
        expect(host.querySelector(".model-picker-price")?.textContent).toBe("5");
        expect(calls).toBe(3);
    } finally {
        await act(async () => root.unmount());
        useUserStore.setState({ user: previousUser });
        apiClient.defaults.adapter = original;
    }
});
