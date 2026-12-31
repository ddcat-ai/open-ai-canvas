import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { CreditAccount, WalletHistoryEntry, WalletHistoryType, WalletSummary } from "../../src/services/api/wallet";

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
const { MemoryRouter } = await import("react-router");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { WorkspaceWalletModal } = await import("../../src/components/layout/workspace-wallet-modal");
const { apiClient } = await import("../../src/services/api/request");

afterAll(() => dom.happyDOM.abort());

type WalletRequest = {
    type: WalletHistoryType;
    page: number;
    reply: (entries: WalletHistoryEntry[], total?: number, accountOverrides?: Partial<CreditAccount>) => void;
    fail: (message: string) => void;
};
const createdAt = "2026-11-17T10:47:32+08:00";
const billing: WalletHistoryEntry = {
    id: "billing",
    type: "billing",
    billingOrderId: "billing",
    billingStatus: "settled",
    reservedMicrocredits: 11_666,
    chargedMicrocredits: 3_904,
    refundedMicrocredits: 7_762,
    createdAt,
};
const income: WalletHistoryEntry = {
    id: "income",
    type: "payment_topup",
    amountMicrocredits: 1_000_000,
    paymentProviderId: "wechat-native",
    paymentProviderName: "微信支付",
    createdAt,
};

async function renderWallet(initialTab: "income" | "history" | "topup" = "history", { creditsEnabled = true, failProductsOnce = false, failStorage = false } = {}) {
    const requests: WalletRequest[] = [];
    apiClient.defaults.adapter = async (request) => {
        const response = (data: unknown) => ({ status: 200, statusText: "OK", headers: {}, config: request, data: { code: 0, data } });
        if (request.url === "/wallet") {
            return new Promise((resolve, reject) => {
                requests.push({
                    type: request.params.type,
                    page: request.params.page,
                    reply: (entries, total = entries.length, accountOverrides) =>
                        resolve(
                            response({
                                account: {
                                    userId: "member",
                                    availableMicrocredits: 1_000_000,
                                    reservedMicrocredits: 0,
                                    version: 1,
                                    createdAt,
                                    updatedAt: createdAt,
                                    ...accountOverrides,
                                },
                                entries,
                                total,
                                page: request.params.page,
                                pageSize: request.params.pageSize,
                                policy: { signupBonusMicrocredits: 0, checkinBonusMicrocredits: 0, checkedInToday: false },
                            } satisfies WalletSummary),
                        ),
                    fail: (message) => reject(new Error(message)),
                });
            });
        }
        switch (request.url) {
            case "/payments/products":
                if (failProductsOnce) {
                    failProductsOnce = false;
                    throw new Error("套餐服务暂不可用");
                }
                return response({ products: [] });
            case "/payments/providers":
                return response({ providers: [] });
            case "/payments/settings":
                return response({ settings: { defaultCurrency: "CNY", usdCnyRate: "" } });
            case "/resources/storage-grants":
                return response({ grants: [] });
            case "/resources/storage-usage":
                if (failStorage) throw new Error("容量服务暂不可用");
                return response({ usage: { usedBytes: 0, totalBytes: 1024 ** 3, baseBytes: 1024 ** 3, purchasedBytes: 0, overLimit: false, readOnly: false } });
            default:
                throw new Error(`Unexpected request ${request.url}`);
        }
    };
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } });
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    await act(async () => {
        root.render(
            <MemoryRouter>
                <QueryClientProvider client={queryClient}>
                    <App>
                        <WorkspaceWalletModal open creditsEnabled={creditsEnabled} initialTab={initialTab} onClose={() => {}} />
                    </App>
                </QueryClientProvider>
            </MemoryRouter>,
        );
    });
    return {
        requests,
        close: async () => {
            await act(async () => root.unmount());
            queryClient.clear();
            host.remove();
        },
    };
}

async function clickButton(label: string) {
    const button = [...document.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.replace(/\s/g, "") === label || item.getAttribute("aria-label") === label);
    expect(button).toBeDefined();
    expect(button!.disabled).toBe(false);
    await act(async () => button!.click());
}

test("without credits, storage errors do not imply a zero quota or offer redemption", async () => {
    const modal = await renderWallet("topup", { creditsEnabled: false, failStorage: true });
    try {
        await act(async () => {
            await new Promise((resolve) => setTimeout(resolve, 0));
        });
        expect(document.querySelector('[role="tablist"]')?.getAttribute("aria-label")).toBe("充值中心");
        expect(document.querySelectorAll('[role="tab"]')).toHaveLength(2);
        expect(document.querySelector(".workspace-wallet-balance.is-storage")?.textContent).toContain("容量统计暂时不可用");
        expect(document.querySelector('.wallet-topup-storage [role="progressbar"]')).toBeNull();
        expect(document.body.textContent).not.toContain("兑换码");
        expect(modal.requests).toHaveLength(0);
    } finally {
        await modal.close();
    }
});

test("payment configuration failure offers retry before the empty-state redemption action", async () => {
    const modal = await renderWallet("topup", { failProductsOnce: true });
    try {
        await act(async () => modal.requests[0]!.reply([]));
        expect(document.querySelector('[role="alert"]')?.textContent).toContain("套餐服务暂不可用");
        expect(document.body.textContent).not.toContain("在线充值暂不可用");
        await clickButton("重试");
        expect(document.body.textContent).toContain("在线充值暂不可用");
        await clickButton("兑换码");
        const selected = document.querySelector('[role="tab"][aria-selected="true"]');
        expect(selected?.textContent).toBe("兑换");
        expect(document.activeElement).toBe(selected);
    } finally {
        await modal.close();
    }
});

test("wallet keyboard navigation moves the single tab stop and keeps the selected panel labelled", async () => {
    const modal = await renderWallet("history");
    try {
        const selected = () => document.querySelector<HTMLButtonElement>('[role="tab"][aria-selected="true"]')!;
        await act(async () => modal.requests[0]!.reply([]));
        selected().focus();
        for (const [key, label] of [
            ["ArrowRight", "充值"],
            ["End", "积分消耗历史"],
            ["ArrowLeft", "充值记录"],
            ["Home", "充值"],
        ]) {
            await act(async () => {
                selected().dispatchEvent(new window.KeyboardEvent("keydown", { key, bubbles: true }));
            });
            expect(selected().textContent).toBe(label);
            expect(document.activeElement).toBe(selected());
            expect(document.querySelectorAll('[role="tab"][tabindex="0"]')).toHaveLength(1);
            expect(document.getElementById(selected().getAttribute("aria-controls")!)?.getAttribute("aria-labelledby")).toBe(selected().id);
        }
    } finally {
        await modal.close();
    }
});

test("income sits before expenses, paginates separately and ignores late responses from the other tab", async () => {
    const modal = await renderWallet();
    try {
        const labels = [...document.querySelectorAll('[role="tab"]')].map((item) => item.textContent);
        expect(labels.indexOf("充值记录") + 1).toBe(labels.indexOf("积分消耗历史"));
        expect(modal.requests[0]).toMatchObject({ type: "expenses", page: 1 });
        await act(async () => modal.requests[0]!.reply([billing], 21));
        expect(document.body.textContent).toContain("实际消耗 0.003904 积分");
        await clickButton("下一页");
        expect(modal.requests[1]).toMatchObject({ type: "expenses", page: 2 });

        await clickButton("充值记录");
        expect(modal.requests[2]).toMatchObject({ type: "income", page: 1 });
        expect(document.body.textContent).not.toContain("实际消耗 0.003904 积分");
        await act(async () => modal.requests[2]!.reply([income], 21));
        expect(document.body.textContent).toContain("充值渠道：微信支付");
        expect(document.body.textContent).toContain("第 1 / 2 页");
        await act(async () => modal.requests[1]!.reply([{ ...billing, note: "过期消费响应" }], 41));
        expect(document.body.textContent).not.toContain("过期消费响应");
        expect(document.body.textContent).toContain("充值渠道：微信支付");

        await clickButton("下一页");
        expect(modal.requests[3]).toMatchObject({ type: "income", page: 2 });
        await act(async () => modal.requests[3]!.reply([{ ...income, id: "redeem", type: "redeem" }], 21));
        expect(document.body.textContent).toContain("兑换码充值");
        expect(document.body.textContent).toContain("第 2 / 2 页");

        await clickButton("积分消耗历史");
        expect(modal.requests[4]).toMatchObject({ type: "expenses", page: 1 });
        expect(document.body.textContent).not.toContain("兑换码充值");
        await act(async () => modal.requests[4]!.reply([]));
        expect(document.body.textContent).toContain("提交生成任务后，消费与结算记录会显示在这里。");
        expect(document.body.textContent).not.toContain("还没有充值记录");
    } finally {
        await modal.close();
    }
});

test("opening income directly uses its own empty state and retry filter", async () => {
    const modal = await renderWallet("income");
    try {
        expect(modal.requests[0]).toMatchObject({ type: "income", page: 1 });
        expect(document.querySelector('[role="tab"][aria-selected="true"]')?.textContent).toBe("充值记录");
        await act(async () => modal.requests[0]!.fail("充值历史暂时无法读取"));
        expect(document.body.textContent).toContain("充值历史暂时无法读取");
        expect(document.body.textContent).not.toContain("还没有充值记录");
        await clickButton("重试");
        expect(modal.requests[1]).toMatchObject({ type: "income", page: 1 });
        await act(async () => modal.requests[1]!.reply([]));
        expect(document.body.textContent).toContain("还没有充值记录");
        expect(document.body.textContent).not.toContain("充值历史暂时无法读取");
        expect(document.body.textContent).not.toContain("提交生成任务后，消费与结算记录会显示在这里。");
    } finally {
        await modal.close();
    }
});

test("balance card keeps exact totals visible and expands long credit sources separately", async () => {
    const modal = await renderWallet("history");
    try {
        await act(async () =>
            modal.requests[0]!.reply([], 0, {
                availableMicrocredits: 912_345_678_901,
                reservedMicrocredits: 4_123_456,
                giftAvailableMicrocredits: 0,
                giftReservedMicrocredits: 0,
                topupAvailableMicrocredits: 0,
                topupReservedMicrocredits: 0,
                legacyAvailableMicrocredits: 912_345_678_901,
                legacyReservedMicrocredits: 4_123_456,
            }),
        );
        const value = document.querySelector('[data-testid="wallet-balance-value"]')!;
        const button = value.closest("button")!;
        const details = document.getElementById(button.getAttribute("aria-controls")!)!;
        expect(value.textContent).toBe("912,345.678901");
        expect(button.textContent).toContain("冻结 4.123456");
        expect(button.textContent).not.toContain("历史未拆分");
        expect(button.getAttribute("aria-expanded")).toBe("false");
        expect(details.hidden).toBe(true);
        await act(async () => button.click());
        expect(button.getAttribute("aria-expanded")).toBe("true");
        expect(details.hidden).toBe(false);
        expect(details.textContent).toContain("历史未拆分 912,345.678901 (冻结 4.123456)");
        await act(async () => button.click());
        expect(details.hidden).toBe(true);
        expect(modal.requests).toHaveLength(1);
    } finally {
        await modal.close();
    }
});

test("balance card always shows total reserved and general-only source breakdown with restricted pools", async () => {
    const modal = await renderWallet("history");
    try {
        await act(async () =>
            modal.requests[0]!.reply([], 0, {
                availableMicrocredits: 1_500_000,
                reservedMicrocredits: 300_000,
                giftAvailableMicrocredits: 500_000,
                giftReservedMicrocredits: 100_000,
                topupAvailableMicrocredits: 700_000,
                topupReservedMicrocredits: 150_000,
                legacyAvailableMicrocredits: 300_000,
                legacyReservedMicrocredits: 50_000,
                imageAvailableMicrocredits: 200_000,
                imageReservedMicrocredits: 20_000,
                videoAvailableMicrocredits: 400_000,
                videoReservedMicrocredits: 40_000,
            }),
        );
        expect(document.querySelector('[data-testid="wallet-balance-value"]')?.textContent).toBe("2.1");
        const reservedText = document.querySelector('[data-testid="wallet-balance-reserved"]')?.textContent ?? "";
        expect(reservedText).toContain("冻结 0.36");
        expect(reservedText).toContain("通用 0.3");
        expect(reservedText).toContain("仅图片 0.02");
        expect(reservedText).toContain("仅视频 0.04");
        const poolsText = document.querySelector('[data-testid="wallet-balance-pools"]')?.textContent ?? "";
        expect(poolsText).toContain("通用 1.5");
        expect(poolsText).toContain("仅图片 0.2");
        expect(poolsText).toContain("仅视频 0.4");
        const sourcesText = document.querySelector('[data-testid="wallet-credit-source-breakdown"]')?.textContent ?? "";
        expect(sourcesText).toContain("已含于通用，勿重复计入总可用");
        expect(sourcesText).toContain("赠送 0.5 (冻结 0.1)");
        expect(sourcesText).toContain("充值 0.7 (冻结 0.15)");
        expect(sourcesText).toContain("历史未拆分 0.3 (冻结 0.05)");
        expect(sourcesText).toContain("仅拆通用冻结，不含专用冻结");
    } finally {
        await modal.close();
    }
});

test("balance card distinguishes initial loading, initial error, and successful zero", async () => {
    const modal = await renderWallet("history");
    try {
        expect(document.querySelector('[data-testid="wallet-balance-value"]')?.textContent).toBe("加载中…");
        expect(document.querySelector('[data-testid="wallet-balance-loading"]')?.textContent).toBe("正在加载内容");
        expect(document.querySelector('[data-testid="wallet-balance-error"]')).toBeNull();
        expect(document.querySelector('[data-testid="wallet-balance-reserved"]')).toBeNull();

        await act(async () => modal.requests[0]!.fail("余额服务暂不可用"));
        expect(document.querySelector('[data-testid="wallet-balance-value"]')?.textContent).toBe("--");
        expect(document.querySelector('[data-testid="wallet-balance-error"]')?.textContent).toContain("余额服务暂不可用");
        expect(document.querySelector('[data-testid="wallet-balance-loading"]')).toBeNull();
        expect(document.querySelector('[data-testid="wallet-balance-reserved"]')).toBeNull();

        await clickButton("重试");
        await act(async () =>
            modal.requests[1]!.reply([], 0, {
                availableMicrocredits: 0,
                reservedMicrocredits: 0,
                giftAvailableMicrocredits: 0,
                giftReservedMicrocredits: 0,
                topupAvailableMicrocredits: 0,
                topupReservedMicrocredits: 0,
                legacyAvailableMicrocredits: 0,
                legacyReservedMicrocredits: 0,
            }),
        );
        expect(document.querySelector('[data-testid="wallet-balance-value"]')?.textContent).toBe("0");
        expect(document.querySelector('[data-testid="wallet-balance-reserved"]')?.textContent).toBe("冻结 0");
        expect(document.querySelector('[data-testid="wallet-balance-error"]')).toBeNull();
        expect(document.querySelector('[data-testid="wallet-balance-stale"]')).toBeNull();
    } finally {
        await modal.close();
    }
});

test("balance card keeps last loaded snapshot with stale warning when refresh fails", async () => {
    const modal = await renderWallet("history");
    try {
        await act(async () =>
            modal.requests[0]!.reply([], 0, {
                availableMicrocredits: 1_200_000,
                reservedMicrocredits: 100_000,
                giftAvailableMicrocredits: 200_000,
                giftReservedMicrocredits: 0,
                topupAvailableMicrocredits: 1_000_000,
                topupReservedMicrocredits: 100_000,
                legacyAvailableMicrocredits: 0,
                legacyReservedMicrocredits: 0,
            }),
        );
        expect(document.querySelector('[data-testid="wallet-balance-value"]')?.textContent).toBe("1.2");
        expect(document.querySelector('[data-testid="wallet-balance-stale"]')).toBeNull();

        await clickButton("刷新");
        await act(async () => modal.requests[1]!.fail("刷新超时"));
        expect(document.querySelector('[data-testid="wallet-balance-value"]')?.textContent).toBe("1.2");
        expect(document.querySelector('[data-testid="wallet-balance-reserved"]')?.textContent).toBe("冻结 0.1");
        expect(document.querySelector('[data-testid="wallet-balance-error"]')).toBeNull();
        expect(document.querySelector('[data-testid="wallet-balance-stale"]')?.textContent).toContain("当前展示为上次结果");
        expect(document.querySelector('[data-testid="wallet-balance-stale"]')?.textContent).toContain("刷新超时");
    } finally {
        await modal.close();
    }
});
