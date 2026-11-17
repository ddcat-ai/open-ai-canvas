import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { PaymentOrder } from "../../src/services/api/payments";

const dom = new Window({ url: "https://canvas.example/" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    localStorage: dom.localStorage,
    HTMLElement: dom.HTMLElement,
    SVGElement: dom.SVGElement,
    Element: dom.Element,
    ShadowRoot: dom.ShadowRoot,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { usePaymentOrderFlow } = await import("../../src/components/payment/use-payment-order-flow");
const { apiClient } = await import("../../src/services/api/request");
afterAll(() => dom.happyDOM.abort());

const order: PaymentOrder = {
    id: "existing-order",
    merchantOrderNo: "PAY-EXISTING",
    productId: "product",
    productName: "500 积分充值包",
    productKind: "credits",
    providerId: "pay",
    amountFen: 50000,
    chargeAmountFen: 50000,
    chargeCurrency: "CNY",
    exchangeRate: 1,
    paymentMethod: "wechat",
    currency: "CNY",
    creditsMicrocredits: 550_000_000,
    status: "pending",
    checkout: { mode: "qr_code", value: "weixin://pay/existing" },
    expiresAt: "2099-01-01T00:00:00Z",
    createdAt: "2026-11-17T00:00:00Z",
    updatedAt: "2026-11-17T00:00:00Z",
};

async function renderFlow(initial: PaymentOrder, closeStatus: PaymentOrder["status"] = "closed") {
    const requests: Array<{ url: string; method: string; data: unknown }> = [];
    const granted: string[] = [];
    let current = initial;
    apiClient.defaults.adapter = async (request) => {
        requests.push({ url: request.url!, method: request.method!, data: typeof request.data === "string" ? JSON.parse(request.data) : request.data });
        if (request.url?.endsWith("/close")) current = { ...current, status: closeStatus };
        if (request.url === "/payments/orders" && request.method === "post") current = initial;
        return { status: 200, statusText: "OK", headers: {}, config: request, data: { code: 0, data: { order: current } } };
    };
    let payment!: ReturnType<typeof usePaymentOrderFlow>;
    function Probe() {
        payment = usePaymentOrderFlow({
            onGranted: (value) => {
                granted.push(value.id);
            },
        });
        return payment.dialog;
    }
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    await act(async () =>
        root.render(
            <App>
                <Probe />
            </App>,
        ),
    );
    return {
        requests,
        granted,
        get payment() {
            return payment;
        },
        close: async () => {
            await act(async () => root.unmount());
            host.remove();
        },
    };
}

async function click(label: string) {
    const button = [...document.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.replace(/\s/g, "") === label);
    expect(button).toBeDefined();
    expect(button!.disabled).toBe(false);
    await act(async () => button!.click());
}

test("recovers an existing checkout after remount without creating another order", async () => {
    let flow = await renderFlow(order);
    await act(async () => flow.payment.showOrder(order.id));
    await flow.close();
    flow = await renderFlow(order);
    try {
        await act(async () => flow.payment.showOrder(order.id));
        expect(flow.requests).toEqual([{ url: "/payments/orders/existing-order", method: "get", data: undefined }]);
        expect(document.body.textContent).toContain("PAY-EXISTING");
        expect(document.body.textContent).toContain("复制付款链接");
        await click("关闭订单");
        expect(flow.requests.at(-1)?.url).toBe("/payments/orders/existing-order/close");
        expect(flow.payment.order?.status).toBe("closed");
        expect(flow.granted).toEqual([]);
    } finally {
        await flow.close();
    }
});

test("allows closing unfinished states and handles a credited subscription race once", async () => {
    for (const status of ["created", "closing", "create_failed"] as const) {
        const flow = await renderFlow({ ...order, status, orderKind: "plan", productName: "专业订阅" }, "credited");
        try {
            await act(async () => flow.payment.showOrder(order.id));
            await click("关闭订单");
            expect(flow.granted).toEqual([order.id]);
            expect(document.body.textContent).toContain("支付已确认，订阅已生效");
            await act(async () => flow.payment.showOrder(order.id));
            expect(flow.granted).toEqual([order.id]);
        } finally {
            await flow.close();
        }
    }
});

test("preserves custom credit requests and upstream payment methods", async () => {
    const flow = await renderFlow(order);
    try {
        await act(async () => flow.payment.start({ customCredits: 500 }, "pay", "wechat"));
        expect(flow.requests[0]).toMatchObject({ url: "/payments/orders", method: "post", data: { customCredits: 500, providerId: "pay", method: "wechat" } });
        expect((flow.requests[0].data as Record<string, unknown>).productId).toBeUndefined();
        expect((flow.requests[0].data as Record<string, unknown>).idempotencyKey).toBeTruthy();
        expect(document.body.textContent).toContain("550");
    } finally {
        await flow.close();
    }
});
