import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/settings?section=credits" });
const originalGlobals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    ShadowRoot: dom.ShadowRoot,
    MutationObserver: dom.MutationObserver,
    ResizeObserver: dom.ResizeObserver,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originalGlobals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { I18nextProvider } = await import("react-i18next");
const { i18n } = await import("../src/i18n");
const { AccountBillingPane, AccountCreditsPane } = await import("../src/pages/settings/account-finance");
const { apiClient } = await import("../src/services/api/request");
afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, descriptor] of originalGlobals) descriptor ? Object.defineProperty(globalThis, key, descriptor) : Reflect.deleteProperty(globalThis, key);
});

test("billing filters real orders and credits tabs request expenses and purchases", async () => {
    const originalRequest = apiClient.request;
    const requests: Array<{ url: string; params?: Record<string, unknown> }> = [];
    apiClient.request = (async (config: { url: string; params?: Record<string, unknown> }) => {
        requests.push(config);
        const data =
            config.url === "/wallet"
                ? { account: { availableMicrocredits: 1234000000, reservedMicrocredits: 5000000, updatedAt: "2026-09-01T12:00:00Z" }, policy: { checkinBonusMicrocredits: 0 }, entries: [], total: 0 }
                : { records: [{ id: "payment", orderKind: "credits", productKind: "credits", productName: "Sample credits", status: "credited", amountFen: 1234, currency: "USD", createdAt: "2026-09-01T12:00:00Z" }], total: 1 };
        return { data: { code: 0, msg: "ok", data }, status: 200 };
    }) as typeof apiClient.request;
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
    const render = (section: "billing" | "credits") =>
        act(async () =>
            root.render(
                <I18nextProvider i18n={i18n}>
                    <QueryClientProvider client={client}>{section === "billing" ? <AccountBillingPane userId="user-a" /> : <AccountCreditsPane userId="user-a" />}</QueryClientProvider>
                </I18nextProvider>,
            ),
        );
    const settle = () =>
        act(async () => {
            await Bun.sleep(15);
        });
    try {
        await render("billing");
        await settle();
        expect(host.textContent).toContain("Sample credits");
        expect(host.textContent).toContain("12.34");
        expect(host.querySelectorAll("th")).toHaveLength(5);
        const select = host.querySelector("select")!;
        await act(async () => {
            select.value = "paid";
            select.dispatchEvent(new Event("change", { bubbles: true }));
        });
        await settle();
        expect(requests.at(-1)).toMatchObject({ url: "/payments/me/orders", params: { page: 1, status: "paid" } });
        await render("credits");
        await settle();
        expect(requests.at(-1)).toMatchObject({ url: "/wallet", params: { type: "all" } });
        expect(host.querySelector(".account-balance")?.textContent?.replace(/,/g, "")).toContain("1234");
        expect(host.querySelector("form button")?.hasAttribute("disabled")).toBe(true);
        await act(async () => host.querySelectorAll<HTMLButtonElement>(".account-history-tabs button")[1].click());
        await settle();
        expect(requests.at(-1)).toMatchObject({ url: "/wallet", params: { type: "expenses", pageSize: 30 } });
        const historyForm = host.querySelector<HTMLFormElement>(".account-history-filters")!;
        const typeFilter = historyForm.querySelector("select")!;
        await act(async () => {
            typeFilter.value = "refund";
            typeFilter.dispatchEvent(new Event("change", { bubbles: true }));
        });
        await act(async () => historyForm.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
        await settle();
        expect(requests.at(-1)).toMatchObject({ url: "/wallet", params: { type: "refund", page: 1, pageSize: 30 } });
        await act(async () => host.querySelectorAll<HTMLButtonElement>(".account-history-tabs button")[2].click());
        await settle();
        expect(host.querySelector("table")?.textContent).toContain("Sample credits");
    } finally {
        await act(async () => root.unmount());
        host.remove();
        client.clear();
        apiClient.request = originalRequest;
    }
});
