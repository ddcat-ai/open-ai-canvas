import { describe, expect, test } from "bun:test";
import {
    benefitComparisonRows,
    benefitSummaryQuotaLabels,
    enabledQuotaEntries,
    planBenefitItems,
    orderedQuotaWindows,
    planCreditsTotal,
    planHasDiscount,
    planTagTone,
    primaryQuotaWindow,
    quotaSummaryText,
    secondaryQuotaLines,
} from "@/lib/subscription-display";
import type { PlanQuotaConfig, PublicSubscriptionPlan, SubscriptionQuotaWindow } from "@/services/api/subscriptions";

const M = 1_000_000;

function window(periodType: SubscriptionQuotaWindow["periodType"], granted: number, used: number): SubscriptionQuotaWindow {
    return { periodType, periodKey: "k", periodStartAt: "", periodEndAt: "", granted, used, remaining: granted - used };
}

describe("orderedQuotaWindows", () => {
    test("按 日→周→月→一次性 排序并输出展示字段", () => {
        const windows = orderedQuotaWindows([window("monthly", 50 * M, 9 * M), window("daily", 10 * M, 3.2 * M)]);
        expect(windows.map((item) => item.periodType)).toEqual(["daily", "monthly"]);
        expect(windows[0].label).toBe("今日");
        expect(windows[0].usedLabel).toBe("3.2");
        expect(windows[0].grantedLabel).toBe("10");
        expect(windows[0].tone).toBe("ok"); // 32%
        expect(windows[1].tone).toBe("ok"); // 18%
    });

    test("warn/critical 分级：70% 与 90% 阈值", () => {
        expect(orderedQuotaWindows([window("daily", 10 * M, 7 * M)])[0].tone).toBe("warn");
        expect(orderedQuotaWindows([window("daily", 10 * M, 9 * M)])[0].tone).toBe("critical");
        expect(orderedQuotaWindows([window("daily", 10 * M, 10 * M)])[0].full).toBe(true);
    });

    test("空与越界输入安全", () => {
        expect(orderedQuotaWindows(undefined)).toEqual([]);
        expect(orderedQuotaWindows([])).toEqual([]);
        expect(orderedQuotaWindows([window("daily", 0, 0)])).toHaveLength(1);
    });
});

describe("primaryQuotaWindow / secondaryQuotaLines", () => {
    test("主窗口取第一个启用周期，其余生成文本行", () => {
        const quota = [window("monthly", 50 * M, 9 * M), window("daily", 10 * M, 3.2 * M)];
        expect(primaryQuotaWindow(quota)?.periodType).toBe("daily");
        expect(secondaryQuotaLines(quota)).toEqual([`本月 9 / 50`]);
    });
});

describe("planCreditsTotal", () => {
    test("多个周期额度取共同上限的最小剩余额度", () => {
        expect(planCreditsTotal([window("daily", 10 * M, 3 * M), window("monthly", 50 * M, 9 * M)])).toBe(7 * M);
        expect(planCreditsTotal([])).toBe(0);
    });
});

describe("quotaSummaryText / enabledQuotaEntries", () => {
    test("额度摘要按启用周期顺序输出", () => {
        const quota: PlanQuotaConfig = {
            daily: { enabled: true, amountMicrocredits: 10 * M },
            weekly: { enabled: false, amountMicrocredits: 0 },
            monthly: { enabled: true, amountMicrocredits: 50 * M },
            oneTime: { enabled: false, amountMicrocredits: 0 },
        };
        expect(quotaSummaryText(quota)).toBe("日额度 10 积分 · 月额度 50 积分");
        expect(enabledQuotaEntries(quota)).toHaveLength(2);
    });

    test("未配置额度回退文案", () => {
        expect(quotaSummaryText(null)).toBe("未配置额度");
    });
});

describe("planBenefitItems", () => {
    test("仅列出已配置权益并附带可用范围项", () => {
        const items = planBenefitItems({
            benefits: {
                priorityLevel: 3,
                maxConcurrentTasks: 10,
                requestsPerMinute: 0,
                storageBytes: 100 * 1024 * 1024 * 1024,
                newModelEarlyAccess: true,
            },
            allowedScope: { channelIds: ["c1"], channelModelIds: ["m1", "m2"] },
            allowedScopeNames: { channels: ["OpenAI生图"], models: ["gpt-image-2", "gpt-image-2.5-flare"] },
        });
        expect(items.map((item) => item.key)).toEqual(["priority", "concurrency", "storage", "earlyAccess", "scope"]);
        expect(items[2].value).toContain("GB");
        expect(items[4].value).toBe("1 渠道 / 2 模型");
        expect(items[4].scopeNames).toEqual({ channels: ["OpenAI生图"], models: ["gpt-image-2", "gpt-image-2.5-flare"] });
    });

    test("优先级 1 展示为任务优先处理，大于 1 为高峰期优先处理", () => {
        const level1 = planBenefitItems({ benefits: { priorityLevel: 1, maxConcurrentTasks: 0, requestsPerMinute: 0, storageBytes: 0, newModelEarlyAccess: false }, allowedScope: { channelIds: [], channelModelIds: [] } });
        expect(level1.find((item) => item.key === "priority")?.label).toBe("任务优先处理");
        const level5 = planBenefitItems({ benefits: { priorityLevel: 5, maxConcurrentTasks: 0, requestsPerMinute: 0, storageBytes: 0, newModelEarlyAccess: false }, allowedScope: { channelIds: [], channelModelIds: [] } });
        expect(level5.find((item) => item.key === "priority")?.label).toBe("高峰期优先处理");
    });

    test("范围未限定时 scope 项标记 all", () => {
        const items = planBenefitItems({ benefits: { priorityLevel: 0, maxConcurrentTasks: 0, requestsPerMinute: 0, storageBytes: 0, newModelEarlyAccess: false }, allowedScope: { channelIds: [], channelModelIds: [] } });
        expect(items.find((item) => item.key === "scope")?.value).toBe("全部");
        expect(items.find((item) => item.key === "scope")?.scopeNames).toBe("all");
    });
});

describe("benefitComparisonRows", () => {
    test("行集合为各套餐权益并集，缺失为 null", () => {
        const plans = [
            { benefits: { priorityLevel: 2, maxConcurrentTasks: 8, requestsPerMinute: 0, storageBytes: 0, newModelEarlyAccess: false }, allowedScope: { channelIds: [], channelModelIds: [] } },
            { benefits: { priorityLevel: 5, maxConcurrentTasks: 0, requestsPerMinute: 60, storageBytes: 0, newModelEarlyAccess: true }, allowedScope: { channelIds: [], channelModelIds: [] } },
        ] as unknown as PublicSubscriptionPlan[];
        const rows = benefitComparisonRows(plans);
        const concurrency = rows.find((row) => row.key === "concurrency");
        expect(concurrency?.values).toEqual(["8 项", null]);
        const requests = rows.find((row) => row.key === "requests");
        expect(requests?.values).toEqual([null, "60 次"]);
    });
});

describe("planTagTone / planHasDiscount", () => {
    test("自定义颜色走 style，内置预设走 class", () => {
        expect(planTagTone({ text: "x", colorFg: "#FFFFFF", colorBg: "#111111" }).style).toEqual({ color: "#FFFFFF", backgroundColor: "#111111" });
        expect(planTagTone({ text: "x", preset: "amber" }).className).toBe("plan-tag is-amber");
        expect(planTagTone({ text: "x" }).className).toBe("plan-tag is-teal");
    });

    test("划线价仅在高于售价时展示", () => {
        expect(planHasDiscount({ priceFen: 3000, originalPriceFen: 5000 })).toBe(true);
        expect(planHasDiscount({ priceFen: 5000, originalPriceFen: 5000 })).toBe(false);
        expect(planHasDiscount({ priceFen: 5000, originalPriceFen: 0 })).toBe(false);
    });
});
