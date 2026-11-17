import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { WalletHistoryRow } from "../src/components/layout/workspace-wallet-history-row";
import type { CreditLedgerEntry } from "../src/services/api/wallet";

const entry: CreditLedgerEntry = {
    id: "wallet-entry",
    userId: "wallet-user",
    type: "payment_topup",
    amountMicrocredits: 500_000_000,
    planAmountMicrocredits: 0,
    accountAmountMicrocredits: 0,
    availableAfterMicrocredits: 500_000_000,
    reservedAfterMicrocredits: 0,
    createdAt: "2026-10-16T00:00:00Z",
};

test.each([401, 403, 404, 429, 500, 502, 503, 504])("wallet keeps a %d credit product name", (amount) => {
    const note = `${amount} 积分充值包`;
    const html = renderToStaticMarkup(<WalletHistoryRow entry={{ ...entry, note }} />);
    expect(html).toContain(note);
    expect(html).not.toContain("网络异常");
    expect(html).not.toContain("鉴权失败");
});

test("wallet keeps ordinary grants while redacting endpoints and diagnostics", () => {
    const html = renderToStaticMarkup(<WalletHistoryRow entry={{ ...entry, type: "admin_grant", note: "补发 500 积分 https://private.test/v1?token=secret task_private123；上游：request_id=private" }} />);
    expect(html).toContain("补发 500 积分");
    expect(html).not.toContain("private.test");
    expect(html).not.toContain("secret");
    expect(html).not.toContain("task_private123");
    expect(html).not.toContain("request_id");
    expect(html).not.toContain("上游");
});

test("wallet refund still shows an actionable task error", () => {
    const html = renderToStaticMarkup(<WalletHistoryRow entry={{ ...entry, type: "refund", note: "HTTP 503" }} />);
    expect(html).toContain("模型服务暂时不可用，请稍后再试。");
});

test("wallet preserves subscription and account consumption sources", () => {
    const html = renderToStaticMarkup(<WalletHistoryRow entry={{ ...entry, type: "consume", amountMicrocredits: -5_000_000, planAmountMicrocredits: 3_000_000, accountAmountMicrocredits: 2_000_000, note: "已消费 500 个 Token" }} />);
    expect(html).toContain("套餐积分 3");
    expect(html).toContain("账户积分 2");
    expect(html).toContain("已消费 500 个 Token");
});
