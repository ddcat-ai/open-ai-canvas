import { describe, expect, test } from "bun:test";

import type { SubscriptionPlanView } from "../src/services/api/subscriptions";
import {
    applyQuotaToggle,
    benefitsConfigFromDraft,
    benefitsDraftFromConfig,
    bytesToStorageParts,
    defaultBenefitsDraft,
    defaultQuotaDraft,
    defaultSpecDraft,
    fenToYuan,
    formatPlanCredits,
    formatYuanFromFen,
    initialPlanFormValues,
    MAX_PLAN_SPECS,
    microcreditsToCredits,
    planBenefitsSummary,
    planEditorSectionForField,
    planInputFromFormValues,
    planInputFromView,
    planQuotaSummary,
    planTagDotStyle,
    planTagFromDraft,
    quotaConfigFromDraft,
    quotaDraftFromConfig,
    specDraftsFromPlan,
    specInputFromDraft,
    storageToBytes,
    validateQuotaDraft,
    validateSpecDrafts,
    validateSpecOriginalPrice,
    yuanToFen,
    type BenefitsDraft,
    type PlanFormValues,
    type QuotaDraft,
    type SpecDraft,
} from "../src/pages/admin/subscriptions/plan-editor-form";

function quotaDraft(partial: Partial<Record<keyof QuotaDraft, { enabled?: boolean; credits?: number | null }>>): QuotaDraft {
    const draft = defaultQuotaDraft();
    for (const key of Object.keys(partial) as Array<keyof QuotaDraft>) {
        const patch = partial[key];
        if (!patch) continue;
        draft[key] = {
            enabled: patch.enabled ?? draft[key].enabled,
            credits: patch.credits ?? draft[key].credits,
            disabled: key === "oneTime" ? false : Boolean(patch.enabled === false),
        };
    }
    return draft;
}

function benefitsDraft(partial: Partial<BenefitsDraft>): BenefitsDraft {
    return { ...defaultBenefitsDraft(), ...partial };
}

function specDraft(partial: Partial<SpecDraft>): SpecDraft {
    return { ...defaultSpecDraft(), ...partial };
}

function validFormValues(): PlanFormValues {
    return {
        name: "尝鲜月卡",
        description: "面向新用户的入门套餐",
        status: 0,
        sortOrder: 0,
        tags: [{ text: "限时", preset: "teal" }],
        specs: [specDraft({ name: "月卡", price: 19.9, originalPrice: 29.9, validityDays: 30, limitType: "monthly", limitCount: 1 })],
        quota: quotaDraft({ daily: { enabled: true, credits: 100 } }),
        benefits: benefitsDraft({
            priorityLevel: { enabled: true, value: 5 },
            maxConcurrentTasks: { enabled: true, value: 3 },
            requestsPerMinute: { enabled: true, value: 60 },
            storage: { enabled: true, value: 2, unit: "GB" },
            newModelEarlyAccess: true,
        }),
        channelIds: [],
        channelModelIds: [],
    };
}

const planViewStub = {
    id: "plan-1",
    name: "尝鲜月卡",
    description: "面向新用户的入门套餐",
    status: 0 as const,
    sortOrder: 3,
    tags: [{ text: "限时", preset: "teal" }],
    quota: {
        daily: { enabled: true, amountMicrocredits: 100_000_000 },
        weekly: { enabled: false, amountMicrocredits: 0 },
        monthly: { enabled: false, amountMicrocredits: 0 },
        oneTime: { enabled: false, amountMicrocredits: 0 },
    },
    benefits: {
        priorityLevel: 5,
        maxConcurrentTasks: 3,
        requestsPerMinute: 60,
        storageBytes: 2 * 1024 * 1024 * 1024,
        newModelEarlyAccess: true,
    },
    allowedScope: { channelIds: ["ch-1"], channelModelIds: ["cm-1"] },
    specs: [
        {
            id: "spec-1",
            name: "月卡",
            priceFen: 1990,
            originalPriceFen: 2990,
            validityDays: 30,
            status: 0 as const,
            purchaseLimitType: "monthly" as const,
            purchaseLimitCount: 1,
            sortOrder: 0,
        },
    ],
    activeSubscribers: 7,
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
} satisfies SubscriptionPlanView;

describe("money and credit conversion", () => {
    test("converts yuan to fen with rounding and rejects invalid input", () => {
        expect(yuanToFen(19.9)).toBe(1990);
        expect(yuanToFen(0.01)).toBe(1);
        expect(yuanToFen(0)).toBe(0);
        expect(yuanToFen(-1)).toBeNull();
        expect(yuanToFen(Number.NaN)).toBeNull();
        expect(yuanToFen(Number.POSITIVE_INFINITY)).toBeNull();
        expect(yuanToFen(null)).toBeNull();
        expect(fenToYuan(1990)).toBe(19.9);
    });
    test("converts credits to microcredits and back", () => {
        expect(microcreditsToCredits(1_000_000)).toBe(1);
        expect(microcreditsToCredits(1_500_000)).toBe(1.5);
        expect(formatPlanCredits(123_456_789)).toBe("123.457");
        expect(formatPlanCredits(1_500_000)).toBe("1.5");
        expect(formatYuanFromFen(1990)).toBe("¥19.90");
    });
    test("storage conversion keeps integer bytes and echoes readable units", () => {
        expect(storageToBytes(2, "GB")).toBe(2 * 1024 * 1024 * 1024);
        expect(storageToBytes(0, "GB")).toBeNull();
        expect(storageToBytes(10, "XX")).toBeNull();
        expect(bytesToStorageParts(1024 * 1024 * 1024)).toEqual({ value: 1, unit: "GB" });
        expect(bytesToStorageParts(1.5 * 1024 * 1024 * 1024)).toEqual({ value: 1.5, unit: "GB" });
        expect(bytesToStorageParts(500 * 1024 * 1024)).toEqual({ value: 500, unit: "MB" });
        expect(bytesToStorageParts(1024 ** 4)).toEqual({ value: 1, unit: "TB" });
    });
});

describe("quota drafts", () => {
    test("one-time quota is mutually exclusive with period quotas", () => {
        const enabled = applyQuotaToggle(defaultQuotaDraft(), "oneTime");
        expect(enabled.oneTime.enabled).toBe(true);
        expect(enabled.daily).toMatchObject({ enabled: false, disabled: true });
        expect(enabled.monthly).toMatchObject({ enabled: false, disabled: true });
        const disabled = applyQuotaToggle(enabled, "oneTime");
        expect(disabled.oneTime.enabled).toBe(false);
        expect(disabled.daily.disabled).toBe(false);
    });
    test("disabled period quotas cannot be toggled back on while one-time is active", () => {
        const draft = applyQuotaToggle(defaultQuotaDraft(), "oneTime");
        expect(applyQuotaToggle(draft, "daily")).toEqual(draft);
    });
    test("validation requires at least one enabled quota and valid amounts", () => {
        expect(() => validateQuotaDraft(quotaDraft({ daily: { enabled: true, credits: 100 } }))).not.toThrow();
        expect(() => validateQuotaDraft(defaultQuotaDraft())).toThrow("日额度");
        expect(() => validateQuotaDraft(quotaDraft({ daily: { enabled: false } }))).toThrow("至少启用一项");
        expect(() => validateQuotaDraft(quotaDraft({ daily: { enabled: true, credits: null } }))).toThrow("日额度");
        expect(() => validateQuotaDraft(quotaDraft({ daily: { enabled: true, credits: -1 } }))).toThrow();
    });
    test("config round trip preserves amounts and keeps one-time exclusivity", () => {
        const config = quotaConfigFromDraft(quotaDraft({ daily: { enabled: true, credits: 100 }, oneTime: { enabled: true, credits: 50 } }));
        expect(config.daily).toEqual({ enabled: true, amountMicrocredits: 100_000_000 });
        expect(config.oneTime).toEqual({ enabled: true, amountMicrocredits: 50_000_000 });
        const echoed = quotaDraftFromConfig(config);
        expect(echoed.daily).toMatchObject({ enabled: false, disabled: true });
        expect(echoed.oneTime).toMatchObject({ enabled: true, credits: 50 });
        expect(quotaDraftFromConfig(undefined)).toEqual(defaultQuotaDraft());
    });
});

describe("benefits drafts", () => {
    test("disabled benefits submit zero values", () => {
        const config = benefitsConfigFromDraft(defaultBenefitsDraft());
        expect(config).toEqual({ priorityLevel: 0, maxConcurrentTasks: 0, requestsPerMinute: 0, storageBytes: 0, newModelEarlyAccess: false });
    });
    test("enabled benefits validate ranges and convert storage to bytes", () => {
        const config = benefitsConfigFromDraft(
            benefitsDraft({
                priorityLevel: { enabled: true, value: 99 },
                maxConcurrentTasks: { enabled: true, value: 3 },
                requestsPerMinute: { enabled: true, value: 60 },
                storage: { enabled: true, value: 2, unit: "GB" },
                newModelEarlyAccess: true,
            }),
        );
        expect(config).toMatchObject({ priorityLevel: 99, maxConcurrentTasks: 3, requestsPerMinute: 60, storageBytes: 2 * 1024 * 1024 * 1024, newModelEarlyAccess: true });
        expect(() => benefitsConfigFromDraft(benefitsDraft({ priorityLevel: { enabled: true, value: 100 } }))).toThrow("1–99");
        expect(() => benefitsConfigFromDraft(benefitsDraft({ maxConcurrentTasks: { enabled: true, value: 0 } }))).toThrow();
        expect(() => benefitsConfigFromDraft(benefitsDraft({ storage: { enabled: true, value: 0, unit: "GB" } }))).toThrow("空间");
    });
    test("echo builds drafts from config and picks storage units", () => {
        const draft = benefitsDraftFromConfig({
            priorityLevel: 5,
            maxConcurrentTasks: 0,
            requestsPerMinute: 0,
            storageBytes: 2 * 1024 * 1024 * 1024,
            newModelEarlyAccess: true,
        });
        expect(draft.priorityLevel).toEqual({ enabled: true, value: 5 });
        expect(draft.maxConcurrentTasks.enabled).toBe(false);
        expect(draft.storage).toEqual({ enabled: true, value: 2, unit: "GB" });
        expect(draft.newModelEarlyAccess).toBe(true);
        expect(benefitsDraftFromConfig(undefined)).toEqual(defaultBenefitsDraft());
    });
});

describe("spec drafts", () => {
    test("original price must not fall below the selling price", () => {
        expect(validateSpecOriginalPrice(19.9, 29.9)).toBeUndefined();
        expect(validateSpecOriginalPrice(19.9, null)).toBeUndefined();
        expect(validateSpecOriginalPrice(19.9, 0)).toBeUndefined();
        expect(validateSpecOriginalPrice(19.9, 9.9)).toBe("划线价不能低于售价");
        expect(validateSpecOriginalPrice(null, 9.9)).toBeUndefined();
    });
    test("list validation enforces names, prices, validity and purchase limits", () => {
        expect(() => validateSpecDrafts([])).toThrow("至少配置一个");
        expect(() => validateSpecDrafts(Array.from({ length: MAX_PLAN_SPECS + 1 }, () => specDraft({ name: "规格", price: 1 })))).toThrow("最多配置");
        expect(() => validateSpecDrafts([specDraft({ name: "", price: 1 })])).toThrow("1–10 字");
        expect(() => validateSpecDrafts([specDraft({ name: "规格", price: null })])).toThrow("售价");
        expect(() => validateSpecDrafts([specDraft({ name: "规格", price: 19.9, originalPrice: 9.9 })])).toThrow("划线价");
        expect(() => validateSpecDrafts([specDraft({ name: "规格", price: 19.9, validityDays: 0 })])).toThrow("有效天数");
        expect(() => validateSpecDrafts([specDraft({ name: "规格", price: 19.9, limitType: "monthly", limitCount: 0 })])).toThrow("限购阈值");
        expect(() => validateSpecDrafts([specDraft({ name: "规格", price: 19.9, limitType: "monthly", limitCount: 3 })])).not.toThrow();
    });
    test("spec input converts yuan to fen and normalizes empty original price and limits", () => {
        const input = specInputFromDraft(
            specDraft({ id: "spec-1", name: "月卡", price: 19.9, originalPrice: null, limitType: "none", limitCount: null }),
            2,
        );
        expect(input).toMatchObject({ id: "spec-1", name: "月卡", priceFen: 1990, originalPriceFen: 0, purchaseLimitType: "none", purchaseLimitCount: 0, sortOrder: 2, status: 0, validityDays: 30 });
    });
    test("plan specs echo as yuan drafts without the strikethrough for zero original price", () => {
        const drafts = specDraftsFromPlan(planViewStub);
        expect(drafts).toHaveLength(1);
        expect(drafts[0]).toMatchObject({ id: "spec-1", price: 19.9, originalPrice: 29.9, limitType: "monthly", limitCount: 1 });
        expect(specDraftsFromPlan(null)).toEqual([defaultSpecDraft()]);
    });
});

describe("tags", () => {
    test("preset tags use the builtin palette and custom tags require both colors", () => {
        expect(planTagDotStyle({ preset: "teal" })).toMatchObject({ color: "#0f766e", background: "#ccfbf1" });
        expect(planTagFromDraft({ text: "限时", preset: "teal" })).toEqual({ text: "限时", preset: "teal" });
        expect(planTagFromDraft({ text: "自定义", preset: "custom" })).toBeNull();
        expect(planTagFromDraft({ text: "自定义", preset: "custom", colorFg: "#ffffff", colorBg: "#111111" })).toEqual({ text: "自定义", colorFg: "#ffffff", colorBg: "#111111" });
        expect(planTagFromDraft({ text: "  ", preset: "teal" })).toBeNull();
    });
    test("unknown stored presets fall back to custom drafts", () => {
        const drafts = planViewStub.tags;
        expect(planTagDotStyle({ colorFg: "#ffffff", colorBg: "#111111" })).toEqual({ color: "#ffffff", background: "#111111" });
        expect(drafts[0].preset).toBe("teal");
    });
});

describe("plan input assembly", () => {
    test("valid form values assemble a full SubscriptionPlanInput", () => {
        const input = planInputFromFormValues(validFormValues());
        expect(input.name).toBe("尝鲜月卡");
        expect(input.specs[0]).toMatchObject({ priceFen: 1990, originalPriceFen: 2990, purchaseLimitType: "monthly", purchaseLimitCount: 1, validityDays: 30 });
        expect(input.quota.daily).toEqual({ enabled: true, amountMicrocredits: 100_000_000 });
        expect(input.benefits).toMatchObject({ priorityLevel: 5, storageBytes: 2 * 1024 * 1024 * 1024, newModelEarlyAccess: true });
        expect(input.tags).toEqual([{ text: "限时", preset: "teal" }]);
        expect(input.allowedScope).toEqual({ channelIds: [], channelModelIds: [] });
        expect(input.inheritsPlanId).toBeUndefined();
    });
    test("rejects invalid basic fields and incomplete tags", () => {
        expect(() => planInputFromFormValues({ ...validFormValues(), name: "" })).toThrow("套餐名称");
        expect(() => planInputFromFormValues({ ...validFormValues(), name: "这个套餐名字实在是太长了" })).toThrow("套餐名称");
        expect(() => planInputFromFormValues({ ...validFormValues(), description: "短" })).toThrow("套餐介绍");
        expect(() => planInputFromFormValues({ ...validFormValues(), tags: [{ text: "自定义", preset: "custom" }] })).toThrow("标签");
        expect(() => planInputFromFormValues({ ...validFormValues(), quota: quotaDraft({ daily: { enabled: false } }) })).toThrow("至少启用一项");
    });
    test("initial values echo a stored plan and default new plans", () => {
        const values = initialPlanFormValues(planViewStub);
        expect(values).toMatchObject({ name: "尝鲜月卡", sortOrder: 3, inheritPlanId: undefined });
        expect(values.tags[0]).toMatchObject({ text: "限时", preset: "teal" });
        expect(values.specs[0]).toMatchObject({ price: 19.9, originalPrice: 29.9 });
        expect(values.quota.daily).toMatchObject({ enabled: true, credits: 100 });
        expect(values.benefits.storage).toEqual({ enabled: true, value: 2, unit: "GB" });
        expect(values.channelIds).toEqual(["ch-1"]);
        const fresh = initialPlanFormValues(null);
        expect(fresh.specs).toHaveLength(1);
        expect(fresh.quota.daily.enabled).toBe(true);
        expect(fresh.specs[0].validityDays).toBe(30);
        expect(fresh.specs[0].price).toBeNull();
        expect(fresh.name).toBe("");
    });
    test("planInputFromView keeps the stored shape so status toggles only change status", () => {
        const input = planInputFromView(planViewStub);
        expect(input).toMatchObject({ name: "尝鲜月卡", status: 0, sortOrder: 3 });
        expect(input.specs[0]).toMatchObject({ id: "spec-1", priceFen: 1990 });
        expect(input.quota).toEqual(planViewStub.quota);
        expect(input.benefits).toEqual(planViewStub.benefits);
        expect(input.allowedScope).toEqual({ channelIds: ["ch-1"], channelModelIds: ["cm-1"] });
        expect(planInputFromFormValues(initialPlanFormValues(planViewStub))).toEqual(input);
    });
    test("validation errors map to their mounted tab", () => {
        expect(planEditorSectionForField(["specs", 2, "price"])).toBe("specs");
        expect(planEditorSectionForField(["quota", "oneTime", "credits"])).toBe("quota");
        expect(planEditorSectionForField(["benefits", "storage", "value"])).toBe("benefits");
        expect(planEditorSectionForField(["channelModelIds"])).toBe("scope");
        expect(planEditorSectionForField(["tags", 0, "text"])).toBe("basic");
        expect(planEditorSectionForField(undefined)).toBe("basic");
    });
});

describe("card summaries", () => {
    test("quota summary lists only enabled periods with readable credits", () => {
        expect(planQuotaSummary(planViewStub)).toEqual(["每日 100 积分"]);
        expect(planQuotaSummary({ quota: { daily: { enabled: false, amountMicrocredits: 0 }, weekly: { enabled: false, amountMicrocredits: 0 }, monthly: { enabled: false, amountMicrocredits: 0 }, oneTime: { enabled: true, amountMicrocredits: 1_500_000 } } })).toEqual([
            "一次性 1.5 积分",
        ]);
    });
    test("benefits summary skips zero values and appends inheritance", () => {
        expect(planBenefitsSummary(planViewStub)).toEqual(["高峰优先级 5", "并发任务 3", "每分钟 60 次请求", "新模型尝鲜"]);
        expect(planBenefitsSummary({ benefits: { priorityLevel: 0, maxConcurrentTasks: 0, requestsPerMinute: 0, storageBytes: 0, newModelEarlyAccess: false }, inheritsPlanName: "旗舰年卡" })).toEqual(["继承自 旗舰年卡"]);
        expect(planBenefitsSummary({ benefits: { priorityLevel: 0, maxConcurrentTasks: 0, requestsPerMinute: 0, storageBytes: 0, newModelEarlyAccess: false } })).toEqual([]);
    });
});
