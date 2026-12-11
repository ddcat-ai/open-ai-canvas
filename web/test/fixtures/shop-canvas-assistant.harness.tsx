import { afterAll, beforeEach, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";

const team = process.env.SHOP_ASSISTANT_SPACE === "team";
const dom = new Window({ url: `http://localhost/${team ? "teams/testing/" : ""}shop` });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    SVGElement: dom.SVGElement,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const disk = new Map<string, string>();
const storageKey = `shop-canvas-assistant-v1:user:test-user${team ? ":team:testing" : ""}`;
let sentBody: Record<string, unknown> | undefined;
let handler: ((event: unknown) => void) | undefined;
let failOnce = false;
let storageFailure = false;
const submittedKeys: unknown[] = [];
mock.module("localforage", () => ({
    default: {
        config() {},
        getItem: async (key: string) => disk.get(key) ?? null,
        setItem: async (key: string, value: string) => {
            if (storageFailure) throw new Error("无法写入回执");
            disk.set(key, value);
            return value;
        },
    },
}));
mock.module("react-router", () => ({ useNavigate: () => () => {} }));
mock.module("@/pages/shop/shop-edits", () => ({ updateChatDraft() {} }));
mock.module("@/pages/shop/shop-context", () => ({ setShopFunction() {} }));
mock.module("@/pages/shop/shop-functions", () => ({ SHOP_IMAGE_FUNCTIONS: [] }));
mock.module("@/pages/shop/shop-canvas-catalog", () => ({ SHOP_CANVAS_IMAGE_PROMPTS: {} }));
mock.module("@/components/mode/mode-icons", () => ({ ToolIcon: () => null }));
mock.module("@/stores/use-user-store", () => ({
    useUserStore: (select: (state: { user: { id: string } }) => unknown) => select({ user: { id: "test-user" } }),
}));
mock.module("@/lib/canvas/cloud-agent-events", () => ({ upsertTextMessage: (messages: unknown[], id: string, text: string) => [...messages, { id, role: "assistant", text }] }));
mock.module("@/pages/ecommerce/admin-models", () => ({ useCommerceAdminModels: () => ({ planningModel: "shop-model", loaded: true, problem: "" }) }));
mock.module("@/stores/use-config-store", () => ({
    useEffectiveConfig: () => ({}),
    logicalModelIDForConfig: () => "logical-1",
    modelOptionName: () => "shop-model",
    resolveModelRequestConfig: () => ({}),
    selectableModelsByCapability: () => ["shop-model"],
    modelDisplayName: () => "商品策划",
}));
mock.module("@/services/api/agent", () => ({
    cancelAgentRun: async () => ({ accepted: true }),
    getAgentProfile: async () => ({ revision: "revision-1" }),
    createAgentRun: async (input: Record<string, unknown>) => {
        expect(JSON.parse(disk.get(storageKey)!).pending.input).toEqual(input);
        submittedKeys.push(input.idempotencyKey);
        if (failOnce) {
            failOnce = false;
            throw new Error("网络中断");
        }
        sentBody = input;
        return { run: { id: "run-1", status: "running", canvasId: "", permissionMode: "read_only" } };
    },
    sendAgentMessage: async () => {
        throw new Error("unexpected continuation");
    },
    subscribeAgentEvents: (_id: string, callback: (event: unknown) => void) => {
        handler = callback;
        return () => {};
    },
}));
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { ShopAgentHost } = await import("../../src/pages/shop/shop-agent-host");
const { useShopAgentStore } = await import("../../src/pages/shop/shop-agent-store");
const { setActiveUserScope } = await import("../../src/lib/user-scope");
beforeEach(() => {
    disk.clear();
    submittedKeys.length = 0;
    sentBody = undefined;
    handler = undefined;
    failOnce = false;
    storageFailure = false;
    setActiveUserScope("test-user");
    useShopAgentStore.setState({ open: true, prompt: "", drafts: {} });
});
afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, value] of originals) value ? Object.defineProperty(globalThis, key, value) : Reflect.deleteProperty(globalThis, key);
});

test("未确认请求重试使用同一个幂等标识", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    submittedKeys.length = 0;
    failOnce = true;
    try {
        await act(async () => root.render(<ShopAgentHost active />));
        const area = host.querySelector("textarea")!;
        await act(async () => {
            Object.getOwnPropertyDescriptor(dom.HTMLTextAreaElement.prototype, "value")!.set!.call(area, "商品视觉方案");
            area.dispatchEvent(new dom.Event("input", { bubbles: true }) as unknown as Event);
        });
        await act(async () => {
            host.querySelector<HTMLButtonElement>('button[aria-label="发送给电商助手"]')!.click();
            await new Promise((resolve) => setTimeout(resolve, 0));
        });
        expect(host.textContent).toContain("重试未确认的请求");
        // Remount the host to prove the retry is using the disk receipt, not a component ref.
        const original = JSON.parse(disk.get(storageKey)!).pending.input.idempotencyKey;
        await act(async () => root.render(null));
        await act(async () => root.render(<ShopAgentHost active />));
        expect(submittedKeys).toEqual([original]);
        await act(async () => {
            Array.from(host.querySelectorAll("button"))
                .find((button) => button.textContent?.includes("重试未确认"))!
                .click();
            await new Promise((resolve) => setTimeout(resolve, 0));
        });
        expect(submittedKeys).toHaveLength(2);
        expect(submittedKeys[1]).toBe(submittedKeys[0]);
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});

test("电商助手先保存请求再发送并显示真实流式回复", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    try {
        await act(async () => root.render(<ShopAgentHost active />));
        const area = host.querySelector("textarea")!;
        await act(async () => {
            Object.getOwnPropertyDescriptor(dom.HTMLTextAreaElement.prototype, "value")!.set!.call(area, "规划商品主图");
            area.dispatchEvent(new dom.Event("input", { bubbles: true }) as unknown as Event);
        });
        await act(async () => {
            host.querySelector<HTMLButtonElement>('button[aria-label="发送给电商助手"]')!.click();
            await new Promise((resolve) => setTimeout(resolve, 0));
        });
        expect(sentBody?.canvasId).toBe("");
        expect(sentBody?.permissionMode).toBe("read_only");
        expect(sentBody?.logicalModelId).toBe("logical-1");
        expect(sentBody?.pinnedSkillIds).toEqual([]);
        expect(handler).toBeDefined();
        await act(async () => handler?.({ runId: "run-1", seq: 1, eventId: "evt-1", type: "assistant_message", payload: { messageId: "answer-1", text: "突出商品材质" } }));
        expect(host.textContent).toContain("突出商品材质");
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});

test("助手回执写入失败不发送，存储恢复后才可提交原请求", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    try {
        await act(async () => root.render(<ShopAgentHost active />));
        await act(async () => useShopAgentStore.getState().prepare("为商品规划主图"));
        storageFailure = true;
        await act(async () => host.querySelector<HTMLButtonElement>('button[aria-label="发送给电商助手"]')!.click());
        expect(submittedKeys).toHaveLength(0);
        expect(disk.has(storageKey)).toBe(false);
        expect(host.textContent).toContain("无法写入回执");
        storageFailure = false;
        const retry = [...host.querySelectorAll("button")].find((button) => button.textContent?.includes("重试未确认"));
        expect(retry).toBeDefined();
        await act(async () => retry!.click());
        expect(submittedKeys).toHaveLength(1);
        expect(JSON.parse(disk.get(storageKey)!).run.id).toBe("run-1");
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});
