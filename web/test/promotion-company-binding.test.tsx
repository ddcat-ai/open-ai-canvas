import { expect, test } from "bun:test";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { App } from "antd";
import { renderToStaticMarkup } from "react-dom/server";
import { PromotionCustomersPanel } from "../src/pages/promotion/customers";
import { PromotionOwnershipHistoryPanel } from "../src/pages/admin/promotion-ownership-history";

const company = { customerType: "company", companyName: "独立公司名称", companyId: "b".repeat(32), customerLabel: "不作为个人客户展示的标签" };
const partnerId = "owner";

test("partner customer table keeps both subjects and reserves company transfers for admins", () => {
    const cache = new QueryClient();
    cache.setQueryData(["promotion-customers", partnerId], {
        items: [
            { ...company, partnerId, canTransfer: false },
            { customerType: "personal", customerId: "one-person", customerLabel: "个人客户名", partnerId, canTransfer: true },
        ],
    });
    const html = renderToStaticMarkup(
        <QueryClientProvider client={cache}>
            <App>
                <PromotionCustomersPanel access={{ enabled: true, role: "l1", userId: partnerId, pendingInvitationCount: 0, downlines: [] }} />
            </App>
        </QueryClientProvider>,
    );
    expect(html).toContain("独立公司名称");
    expect(html).toContain("个人客户名");
    expect(html).toContain("由管理员转移");
    expect(html).not.toContain(company.customerLabel);
});

test("admin ownership history renders company names without treating them as user names", () => {
    const cache = new QueryClient();
    cache.setQueryData(["promotion-ownership-history", undefined, partnerId], { items: [{ ...company, id: "interval", startsAt: "2025-01-01T00:00:00Z", endsAt: null, state: "current", partnerId, operator: "admin", reason: "测试归属" }] });
    const html = renderToStaticMarkup(
        <QueryClientProvider client={cache}>
            <PromotionOwnershipHistoryPanel partnerId={partnerId} />
        </QueryClientProvider>,
    );
    expect(html).toContain("独立公司名称");
    expect(html).toContain("测试归属");
    expect(html).not.toContain(company.customerLabel);
});
