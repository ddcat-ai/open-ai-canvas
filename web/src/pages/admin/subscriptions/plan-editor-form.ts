import type {
    PlanBenefitsConfig,
    PlanQuotaConfig,
    PurchaseLimitType,
    SubscriptionPlanInput,
    SubscriptionPlanStatus,
    SubscriptionPlanTag,
    SubscriptionPlanView,
    SubscriptionSpecInput,
} from "@/services/api/subscriptions";

// 订阅套餐编辑器的表单纯函数：元/分、积分/微积分、存储单位换算，规格与额度校验，
// 以及表单草稿与 SubscriptionPlanInput 的双向组装。组件层保持薄，这里不依赖 antd。

export const MICRO_CREDITS_PER_CREDIT = 1_000_000;
export const FEN_PER_YUAN = 100;
export const MAX_PLAN_SPECS = 20;
export const MAX_PLAN_TAGS = 4;

// ---------- 套餐标签 ----------

export const PLAN_TAG_PRESETS = [
    { value: "teal", label: "青绿", fg: "#0f766e", bg: "#ccfbf1" },
    { value: "violet", label: "紫罗兰", fg: "#6d28d9", bg: "#ede9fe" },
    { value: "amber", label: "琥珀", fg: "#b45309", bg: "#fef3c7" },
    { value: "rose", label: "玫红", fg: "#be123c", bg: "#ffe4e6" },
    { value: "sky", label: "天蓝", fg: "#0369a1", bg: "#e0f2fe" },
    { value: "lime", label: "青柠", fg: "#4d7c0f", bg: "#ecfccb" },
    { value: "slate", label: "石板灰", fg: "#334155", bg: "#e2e8f0" },
] as const;

export type PlanTagPresetValue = (typeof PLAN_TAG_PRESETS)[number]["value"];
export const PLAN_TAG_CUSTOM_VALUE = "custom";

export type PlanTagDraft = {
    text: string;
    preset: PlanTagPresetValue | typeof PLAN_TAG_CUSTOM_VALUE;
    colorFg?: string;
    colorBg?: string;
};

export function planTagPresetColors(preset: string | undefined) {
    return PLAN_TAG_PRESETS.find((item) => item.value === preset) ?? null;
}

/** 卡片色点：预设标签用内置配色，自定义标签回退到存储的字色/背景色。 */
export function planTagDotStyle(tag: Pick<SubscriptionPlanTag, "preset" | "colorFg" | "colorBg">): { color: string; background: string } {
    const preset = tag.preset ? planTagPresetColors(tag.preset) : null;
    if (preset) return { color: preset.fg, background: preset.bg };
    return { color: tag.colorFg || "#334155", background: tag.colorBg || "#e2e8f0" };
}

export function planTagFromDraft(draft: PlanTagDraft | undefined): SubscriptionPlanTag | null {
    const text = draft?.text?.trim() || "";
    if (!text || !draft) return null;
    if (draft.preset !== PLAN_TAG_CUSTOM_VALUE) {
        return planTagPresetColors(draft.preset) ? { text, preset: draft.preset } : null;
    }
    if (!draft.colorFg || !draft.colorBg) return null;
    return { text, colorFg: draft.colorFg, colorBg: draft.colorBg };
}

export function planTagDraftsFromView(tags: SubscriptionPlanTag[]): PlanTagDraft[] {
    return (tags ?? []).map((tag) => ({
        text: tag.text,
        preset: tag.preset && planTagPresetColors(tag.preset) ? (tag.preset as PlanTagPresetValue) : PLAN_TAG_CUSTOM_VALUE,
        colorFg: tag.colorFg,
        colorBg: tag.colorBg,
    }));
}

// ---------- 金额与积分换算 ----------

export function yuanToFen(value: number | null | undefined): number | null {
    if (typeof value !== "number" || !Number.isFinite(value) || value < 0) return null;
    const fen = Math.round(value * FEN_PER_YUAN);
    return Number.isSafeInteger(fen) ? fen : null;
}

export function fenToYuan(fen: number): number {
    return Math.round(fen) / FEN_PER_YUAN;
}

export function creditsToMicrocredits(value: number | null | undefined): number | null {
    if (typeof value !== "number" || !Number.isFinite(value) || value < 0) return null;
    const micro = Math.round(value * MICRO_CREDITS_PER_CREDIT);
    return Number.isSafeInteger(micro) ? micro : null;
}

export function microcreditsToCredits(microcredits: number): number {
    return Math.round(microcredits) / MICRO_CREDITS_PER_CREDIT;
}

export function formatYuanFromFen(fen: number): string {
    return `¥${(Math.round(fen) / FEN_PER_YUAN).toFixed(2)}`;
}

export function formatPlanCredits(microcredits: number): string {
    return (microcredits / MICRO_CREDITS_PER_CREDIT).toLocaleString("zh-CN");
}

// ---------- 存储单位 ----------

export const STORAGE_UNITS = [
    { value: "MB", label: "MB", factor: 1024 * 1024 },
    { value: "GB", label: "GB", factor: 1024 * 1024 * 1024 },
    { value: "TB", label: "TB", factor: 1024 * 1024 * 1024 * 1024 },
] as const;

export type StorageUnitValue = (typeof STORAGE_UNITS)[number]["value"];

export function storageUnitMeta(unit: string) {
    return STORAGE_UNITS.find((item) => item.value === unit) ?? null;
}

export function storageToBytes(value: number | null | undefined, unit: string): number | null {
    const meta = storageUnitMeta(unit);
    if (!meta) return null;
    if (typeof value !== "number" || !Number.isFinite(value) || value <= 0) return null;
    const bytes = Math.round(value * meta.factor);
    return Number.isSafeInteger(bytes) && bytes > 0 ? bytes : null;
}

/** 回显时选择能整除（或最多一位小数）的最大存储单位；无法用 MB/GB/TB 清晰表达时回退到带一位小数的 MB。 */
export function bytesToStorageParts(bytes: number): { value: number; unit: StorageUnitValue } {
    const candidates = [...STORAGE_UNITS].reverse();
    for (const meta of candidates) {
        const value = bytes / meta.factor;
        if (value < 1) continue;
        if (Number.isInteger(value)) return { value, unit: meta.value };
        if (Math.abs(value * 10 - Math.round(value * 10)) < 1e-6) return { value: Math.round(value * 10) / 10, unit: meta.value };
    }
    return { value: Math.round((bytes / (1024 * 1024)) * 10) / 10, unit: "MB" };
}

// ---------- 套餐额度 ----------

export const QUOTA_PERIOD_KEYS = ["daily", "weekly", "monthly", "oneTime"] as const;
export type QuotaPeriodKey = (typeof QUOTA_PERIOD_KEYS)[number];

export const QUOTA_PERIOD_DRAFT_LABELS: Record<QuotaPeriodKey, string> = {
    daily: "日额度",
    weekly: "周额度",
    monthly: "月额度",
    oneTime: "一次性额度",
};

export type QuotaPeriodDraft = { enabled: boolean; credits: number | null; disabled: boolean };
export type QuotaDraft = Record<QuotaPeriodKey, QuotaPeriodDraft>;

export function defaultQuotaDraft(): QuotaDraft {
    return {
        daily: { enabled: true, credits: null, disabled: false },
        weekly: { enabled: false, credits: null, disabled: false },
        monthly: { enabled: false, credits: null, disabled: false },
        oneTime: { enabled: false, credits: null, disabled: false },
    };
}

export function quotaDraftFromConfig(config: PlanQuotaConfig | undefined): QuotaDraft {
    const draft = defaultQuotaDraft();
    if (!config) return draft;
    const read = (enabled: boolean | undefined, amount: number | undefined): QuotaPeriodDraft => ({
        enabled: Boolean(enabled),
        credits: enabled ? microcreditsToCredits(amount ?? 0) : null,
        disabled: false,
    });
    draft.daily = read(config.daily?.enabled, config.daily?.amountMicrocredits);
    draft.weekly = read(config.weekly?.enabled, config.weekly?.amountMicrocredits);
    draft.monthly = read(config.monthly?.enabled, config.monthly?.amountMicrocredits);
    draft.oneTime = read(config.oneTime?.enabled, config.oneTime?.amountMicrocredits);
    if (draft.oneTime.enabled) {
        draft.daily = { ...draft.daily, enabled: false, disabled: true };
        draft.weekly = { ...draft.weekly, enabled: false, disabled: true };
        draft.monthly = { ...draft.monthly, enabled: false, disabled: true };
    }
    return draft;
}

/** 一次性额度与周期额度互斥：开启 oneTime 时关闭并禁用其余三项，关闭时恢复可用。 */
export function applyQuotaToggle(draft: QuotaDraft, key: QuotaPeriodKey): QuotaDraft {
    if (key === "oneTime") {
        const oneTimeOn = !draft.oneTime.enabled;
        return {
            daily: { ...draft.daily, enabled: oneTimeOn ? false : draft.daily.enabled, disabled: oneTimeOn },
            weekly: { ...draft.weekly, enabled: oneTimeOn ? false : draft.weekly.enabled, disabled: oneTimeOn },
            monthly: { ...draft.monthly, enabled: oneTimeOn ? false : draft.monthly.enabled, disabled: oneTimeOn },
            oneTime: { ...draft.oneTime, enabled: oneTimeOn },
        };
    }
    if (draft[key].disabled) return draft;
    return { ...draft, [key]: { ...draft[key], enabled: !draft[key].enabled } };
}

export function validateQuotaDraft(draft: QuotaDraft): void {
    const enabledKeys = QUOTA_PERIOD_KEYS.filter((key) => draft[key]?.enabled);
    if (enabledKeys.length === 0) throw new Error("请至少启用一项套餐额度");
    for (const key of enabledKeys) {
        const value = draft[key].credits;
        if (typeof value !== "number" || !Number.isFinite(value) || value < 0) {
            throw new Error(`请填写有效的${QUOTA_PERIOD_DRAFT_LABELS[key]}`);
        }
    }
}

export function quotaConfigFromDraft(draft: QuotaDraft): PlanQuotaConfig {
    const build = (key: QuotaPeriodKey) => ({
        enabled: Boolean(draft[key]?.enabled),
        amountMicrocredits: draft[key]?.enabled ? creditsToMicrocredits(draft[key].credits) ?? 0 : 0,
    });
    return {
        daily: build("daily"),
        weekly: build("weekly"),
        monthly: build("monthly"),
        oneTime: build("oneTime"),
    };
}

// ---------- 套餐权益 ----------

export type BenefitValueDraft = { enabled: boolean; value: number | null };
export type BenefitsDraft = {
    priorityLevel: BenefitValueDraft;
    maxConcurrentTasks: BenefitValueDraft;
    requestsPerMinute: BenefitValueDraft;
    storage: { enabled: boolean; value: number | null; unit: StorageUnitValue };
    newModelEarlyAccess: boolean;
};

export function defaultBenefitsDraft(): BenefitsDraft {
    return {
        priorityLevel: { enabled: false, value: 1 },
        maxConcurrentTasks: { enabled: false, value: null },
        requestsPerMinute: { enabled: false, value: null },
        storage: { enabled: false, value: null, unit: "GB" },
        newModelEarlyAccess: false,
    };
}

export function benefitsDraftFromConfig(config: PlanBenefitsConfig | undefined): BenefitsDraft {
    const draft = defaultBenefitsDraft();
    if (!config) return draft;
    if (config.priorityLevel > 0) draft.priorityLevel = { enabled: true, value: config.priorityLevel };
    if (config.maxConcurrentTasks > 0) draft.maxConcurrentTasks = { enabled: true, value: config.maxConcurrentTasks };
    if (config.requestsPerMinute > 0) draft.requestsPerMinute = { enabled: true, value: config.requestsPerMinute };
    if (config.storageBytes > 0) {
        const parts = bytesToStorageParts(config.storageBytes);
        draft.storage = { enabled: true, value: parts.value, unit: parts.unit };
    }
    draft.newModelEarlyAccess = Boolean(config.newModelEarlyAccess);
    return draft;
}

function requireInteger(value: number | null | undefined, label: string, min: number, max?: number): number {
    if (typeof value !== "number" || !Number.isInteger(value) || value < min || (max !== undefined && value > max)) {
        throw new Error(label);
    }
    return value;
}

export function benefitsConfigFromDraft(draft: BenefitsDraft): PlanBenefitsConfig {
    const priorityLevel = draft.priorityLevel.enabled ? requireInteger(draft.priorityLevel.value, "高峰处理优先级须为 1–99 的整数", 1, 99) : 0;
    const maxConcurrentTasks = draft.maxConcurrentTasks.enabled ? requireInteger(draft.maxConcurrentTasks.value, "同时任务数须为不小于 1 的整数", 1) : 0;
    const requestsPerMinute = draft.requestsPerMinute.enabled ? requireInteger(draft.requestsPerMinute.value, "每分钟请求数须为不小于 1 的整数", 1) : 0;
    let storageBytes = 0;
    if (draft.storage.enabled) {
        const bytes = storageToBytes(draft.storage.value, draft.storage.unit);
        if (bytes === null) throw new Error("请填写有效的空间大小");
        storageBytes = bytes;
    }
    return {
        priorityLevel,
        maxConcurrentTasks,
        requestsPerMinute,
        storageBytes,
        newModelEarlyAccess: Boolean(draft.newModelEarlyAccess),
    };
}

// ---------- 套餐规格 ----------

export type SpecDraft = {
    id?: string;
    name: string;
    price: number | null;
    originalPrice: number | null;
    validityDays: number | null;
    status: SubscriptionPlanStatus;
    limitType: PurchaseLimitType;
    limitCount: number | null;
};

export function defaultSpecDraft(): SpecDraft {
    return { name: "", price: null, originalPrice: null, validityDays: 30, status: 0, limitType: "none", limitCount: null };
}

export function specDraftsFromPlan(plan: SubscriptionPlanView | null): SpecDraft[] {
    if (!plan?.specs?.length) return [defaultSpecDraft()];
    return plan.specs.map((spec) => ({
        id: spec.id,
        name: spec.name,
        price: fenToYuan(spec.priceFen),
        originalPrice: spec.originalPriceFen > 0 ? fenToYuan(spec.originalPriceFen) : null,
        validityDays: spec.validityDays,
        status: spec.status,
        limitType: spec.purchaseLimitType,
        limitCount: spec.purchaseLimitType === "none" ? null : spec.purchaseLimitCount,
    }));
}

/** 划线价（元）> 0 时不得低于售价；未填写或为 0 视为无划线价。 */
export function validateSpecOriginalPrice(price: number | null | undefined, originalPrice: number | null | undefined): string | undefined {
    if (typeof originalPrice !== "number" || !Number.isFinite(originalPrice) || originalPrice <= 0) return undefined;
    if (typeof price !== "number" || !Number.isFinite(price)) return undefined;
    if (originalPrice < price) return "划线价不能低于售价";
    return undefined;
}

export function validateSpecDrafts(specs: SpecDraft[] | undefined): void {
    const list = specs ?? [];
    if (list.length < 1) throw new Error("请至少配置一个套餐规格");
    if (list.length > MAX_PLAN_SPECS) throw new Error(`最多配置 ${MAX_PLAN_SPECS} 个套餐规格`);
    list.forEach((spec, index) => {
        const label = `第 ${index + 1} 个规格`;
        const nameLength = Array.from(spec.name?.trim() ?? "").length;
        if (nameLength < 1 || nameLength > 10) throw new Error(`${label}名称须为 1–10 字`);
        const priceFen = yuanToFen(spec.price);
        if (priceFen === null) throw new Error(`${label}请填写有效的售价`);
        const originalError = validateSpecOriginalPrice(spec.price, spec.originalPrice);
        if (originalError) throw new Error(`${label}${originalError}`);
        if (typeof spec.validityDays !== "number" || !Number.isInteger(spec.validityDays) || spec.validityDays < 1) {
            throw new Error(`${label}有效天数须为不小于 1 的整数`);
        }
        if (spec.limitType !== "none") {
            const count = spec.limitCount;
            if (typeof count !== "number" || !Number.isInteger(count) || count < 1) {
                throw new Error(`${label}限购阈值须为不小于 1 的整数`);
            }
        }
    });
}

export function specInputFromDraft(spec: SpecDraft, index: number): SubscriptionSpecInput {
    const nameLength = Array.from(spec.name?.trim() ?? "").length;
    if (nameLength < 1 || nameLength > 10) throw new Error("规格名称须为 1–10 字");
    const priceFen = yuanToFen(spec.price);
    if (priceFen === null) throw new Error("请填写有效的售价");
    let originalPriceFen = 0;
    if (spec.originalPrice !== null && spec.originalPrice !== undefined) {
        const original = yuanToFen(spec.originalPrice);
        if (original === null) throw new Error("请填写有效的划线价");
        originalPriceFen = original;
    }
    if (typeof spec.validityDays !== "number" || !Number.isInteger(spec.validityDays) || spec.validityDays < 1) {
        throw new Error("有效天数须为不小于 1 的整数");
    }
    if (spec.limitType !== "none") {
        const count = spec.limitCount;
        if (typeof count !== "number" || !Number.isInteger(count) || count < 1) {
            throw new Error("限购阈值须为不小于 1 的整数");
        }
    }
    return {
        id: spec.id,
        name: spec.name.trim(),
        priceFen,
        originalPriceFen,
        validityDays: spec.validityDays,
        status: spec.status,
        purchaseLimitType: spec.limitType,
        purchaseLimitCount: spec.limitType === "none" ? 0 : spec.limitCount ?? 0,
        sortOrder: index,
    };
}

// ---------- 表单组装 ----------

export type PlanFormValues = {
    name: string;
    description: string;
    status: SubscriptionPlanStatus;
    sortOrder: number | null;
    tags: PlanTagDraft[];
    specs: SpecDraft[];
    quota: QuotaDraft;
    benefits: BenefitsDraft;
    inheritPlanId?: string;
    channelIds: string[];
    channelModelIds: string[];
};

export type PlanEditorSection = "basic" | "specs" | "quota" | "benefits" | "scope";

export function planEditorSectionForField(field: readonly (string | number)[] | undefined): PlanEditorSection {
    const root = field?.[0];
    if (root === "specs") return "specs";
    if (root === "quota") return "quota";
    if (root === "benefits") return "benefits";
    if (root === "channelIds" || root === "channelModelIds" || root === "inheritPlanId") return "scope";
    return "basic";
}

export function initialPlanFormValues(plan: SubscriptionPlanView | null): PlanFormValues {
    return {
        name: plan?.name ?? "",
        description: plan?.description ?? "",
        status: plan?.status ?? 0,
        sortOrder: plan?.sortOrder ?? 0,
        tags: plan ? planTagDraftsFromView(plan.tags ?? []) : [],
        specs: specDraftsFromPlan(plan ?? null),
        quota: quotaDraftFromConfig(plan?.quota),
        benefits: benefitsDraftFromConfig(plan?.benefits),
        inheritPlanId: plan?.inheritsPlanId || undefined,
        channelIds: plan?.allowedScope?.channelIds ? [...plan.allowedScope.channelIds] : [],
        channelModelIds: plan?.allowedScope?.channelModelIds ? [...plan.allowedScope.channelModelIds] : [],
    };
}

export function planInputFromFormValues(values: PlanFormValues): SubscriptionPlanInput {
    const name = values.name?.trim() ?? "";
    const nameLength = Array.from(name).length;
    if (nameLength < 1 || nameLength > 10) throw new Error("套餐名称须为 1–10 字");
    const description = values.description?.trim() ?? "";
    const descriptionLength = Array.from(description).length;
    if (descriptionLength < 2 || descriptionLength > 50) throw new Error("套餐介绍须为 2–50 字");
    const tags: SubscriptionPlanTag[] = [];
    for (const draft of values.tags ?? []) {
        const tag = planTagFromDraft(draft);
        if (!tag) throw new Error("标签信息不完整，请检查标签文字与颜色");
        tags.push(tag);
    }
    validateQuotaDraft(values.quota);
    validateSpecDrafts(values.specs);
    const specs = (values.specs ?? []).map((spec, index) => specInputFromDraft(spec, index));
    const benefits = benefitsConfigFromDraft(values.benefits);
    return {
        name,
        description,
        status: values.status,
        sortOrder: typeof values.sortOrder === "number" && Number.isInteger(values.sortOrder) ? values.sortOrder : 0,
        tags,
        quota: quotaConfigFromDraft(values.quota),
        benefits,
        allowedScope: {
            channelIds: [...(values.channelIds ?? [])],
            channelModelIds: [...(values.channelModelIds ?? [])],
        },
        inheritsPlanId: values.inheritPlanId || undefined,
        specs,
    };
}

/** 上架/下架只改 status：由当前视图重建输入载荷，避免覆盖时丢失其他配置。 */
export function planInputFromView(plan: SubscriptionPlanView): SubscriptionPlanInput {
    return {
        name: plan.name,
        description: plan.description,
        status: plan.status,
        sortOrder: plan.sortOrder,
        tags: (plan.tags ?? []).map((tag) =>
            tag.preset ? { text: tag.text, preset: tag.preset } : { text: tag.text, colorFg: tag.colorFg, colorBg: tag.colorBg },
        ),
        quota: plan.quota,
        benefits: plan.benefits,
        allowedScope: {
            channelIds: [...(plan.allowedScope?.channelIds ?? [])],
            channelModelIds: [...(plan.allowedScope?.channelModelIds ?? [])],
        },
        inheritsPlanId: plan.inheritsPlanId || undefined,
        specs: (plan.specs ?? []).map((spec) => ({
            id: spec.id,
            name: spec.name,
            priceFen: spec.priceFen,
            originalPriceFen: spec.originalPriceFen,
            validityDays: spec.validityDays,
            status: spec.status,
            purchaseLimitType: spec.purchaseLimitType,
            purchaseLimitCount: spec.purchaseLimitCount,
            sortOrder: spec.sortOrder,
        })),
    };
}

// ---------- 卡片摘要 ----------

export function planQuotaSummary(plan: Pick<SubscriptionPlanView, "quota">): string[] {
    const quota = plan.quota;
    if (!quota) return [];
    const parts: string[] = [];
    if (quota.daily?.enabled) parts.push(`每日 ${formatPlanCredits(quota.daily.amountMicrocredits)} 积分`);
    if (quota.weekly?.enabled) parts.push(`每周 ${formatPlanCredits(quota.weekly.amountMicrocredits)} 积分`);
    if (quota.monthly?.enabled) parts.push(`每月 ${formatPlanCredits(quota.monthly.amountMicrocredits)} 积分`);
    if (quota.oneTime?.enabled) parts.push(`一次性 ${formatPlanCredits(quota.oneTime.amountMicrocredits)} 积分`);
    return parts;
}

export function planBenefitsSummary(plan: Pick<SubscriptionPlanView, "benefits" | "inheritsPlanName">): string[] {
    const benefits = plan.benefits;
    if (!benefits) return plan.inheritsPlanName ? [`继承自 ${plan.inheritsPlanName}`] : [];
    const parts: string[] = [];
    if (benefits.priorityLevel > 0) parts.push(`高峰优先级 ${benefits.priorityLevel}`);
    if (benefits.maxConcurrentTasks > 0) parts.push(`并发任务 ${benefits.maxConcurrentTasks}`);
    if (benefits.requestsPerMinute > 0) parts.push(`每分钟 ${benefits.requestsPerMinute} 次请求`);
    if (benefits.newModelEarlyAccess) parts.push("新模型尝鲜");
    if (plan.inheritsPlanName) parts.push(`继承自 ${plan.inheritsPlanName}`);
    return parts;
}
