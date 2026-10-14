import assert from "node:assert/strict";
import test from "node:test";

import type { SubscriptionQuotaWindow } from "@/services/api/subscriptions";
import { nextQuotaRefetchDelay, planCreditsTotal, quotaWindowEndText } from "./subscription-display";

test("套餐积分取周期上限的最小剩余额度", () => {
    const windows: SubscriptionQuotaWindow[] = [
        { periodType: "weekly", periodKey: "w0", periodStartAt: "", periodEndAt: "", granted: 10_000_000, used: 5_000_000, remaining: 5_000_000 },
        { periodType: "monthly", periodKey: "m0", periodStartAt: "", periodEndAt: "", granted: 25_000_000, used: 5_000_000, remaining: 20_000_000 },
    ];
    assert.equal(planCreditsTotal(windows), 5_000_000);
    windows[0].used = 12_000_000;
    assert.equal(planCreditsTotal(windows), 0);
});

test("侧栏展示每个额度窗口的本地下次刷新时间，到期窗口不误报刷新", () => {
    const now = new Date(2026, 8, 26, 12, 0);
    const dailyEnd = new Date(2026, 8, 27, 0, 0).toISOString();
    const weeklyEnd = new Date(2026, 9, 3, 15, 30).toISOString();
    const expiry = new Date(2026, 9, 10, 18, 0).toISOString();
    assert.equal(quotaWindowEndText({ periodType: "daily", periodEndAt: dailyEnd }, expiry, now), "下次刷新 9月27日 00:00");
    assert.equal(quotaWindowEndText({ periodType: "weekly", periodEndAt: weeklyEnd }, expiry, now), "下次刷新 10月3日 15:30");
    assert.equal(quotaWindowEndText({ periodType: "monthly", periodEndAt: expiry }, expiry, now), "额度到期 10月10日 18:00");
    assert.equal(quotaWindowEndText({ periodType: "one_time", periodEndAt: expiry }, expiry, now), "额度到期 10月10日 18:00");
    assert.equal(quotaWindowEndText({ periodType: "daily", periodEndAt: "" }, expiry, now), null);
});

test("跨年刷新时间显示年份", () => {
    const end = new Date(2027, 0, 1, 0, 0).toISOString();
    const expiry = new Date(2027, 1, 1).toISOString();
    assert.equal(quotaWindowEndText({ periodType: "daily", periodEndAt: end }, expiry, new Date(2026, 11, 31)), "下次刷新 2027年1月1日 00:00");
});

test("额度查询在最近的窗口结束时刷新，远期窗口定期校准", () => {
    const now = Date.UTC(2026, 8, 26, 12);
    const window = (periodType: SubscriptionQuotaWindow["periodType"], endAt: number): SubscriptionQuotaWindow => ({
        periodType, periodKey: "", periodStartAt: "", periodEndAt: new Date(endAt).toISOString(),
        granted: 1, used: 0, remaining: 1,
    });
    assert.equal(nextQuotaRefetchDelay([window("weekly", now + 7 * 86_400_000), window("daily", now + 300_000)], now), 301_000);
    assert.equal(nextQuotaRefetchDelay([window("monthly", now + 30 * 86_400_000)], now), 86_400_000);
    assert.equal(nextQuotaRefetchDelay([window("daily", now - 1_000)], now), 60_000);
    assert.equal(nextQuotaRefetchDelay([], now), false);
});
