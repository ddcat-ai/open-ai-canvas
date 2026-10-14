import { compactApiParams, http } from "./request";

// 订阅套餐 API 模块（V1.0.0-mirror）：用户端触点与管理端全生命周期管理共用一份类型合同。
// 后端统一信封由 http 解包；失败以 ApiError.reason 分支（plan_migration_required 等）。

export type SubscriptionPlanStatus = 0 | 1 | 2; // 0 开启 / 1 下架 / 2 隐藏

export type PurchaseLimitType = "none" | "daily" | "monthly" | "yearly" | "total";

export type QuotaPeriodType = "daily" | "weekly" | "monthly" | "one_time";

export type SubscriptionPlanTag = {
    text: string;
    preset?: string;
    colorFg?: string;
    colorBg?: string;
};

export type PlanQuotaPeriodConfig = {
    enabled: boolean;
    amountMicrocredits: number;
};

export type PlanQuotaConfig = {
    daily: PlanQuotaPeriodConfig;
    weekly: PlanQuotaPeriodConfig;
    monthly: PlanQuotaPeriodConfig;
    oneTime: PlanQuotaPeriodConfig;
};

export type PlanBenefitsConfig = {
    priorityLevel: number;
    maxConcurrentTasks: number;
    requestsPerMinute: number;
    storageBytes: number;
    newModelEarlyAccess: boolean;
};

export type PlanAllowedScope = {
    channelIds: string[];
    channelModelIds: string[];
};

export type SubscriptionPlanSpec = {
    id: string;
    name: string;
    priceFen: number;
    originalPriceFen: number;
    validityDays: number;
    status: SubscriptionPlanStatus;
    purchaseLimitType: PurchaseLimitType;
    purchaseLimitCount: number;
    sortOrder: number;
    createdAt?: string;
};

export type SubscriptionPlanView = {
    id: string;
    name: string;
    description: string;
    status: SubscriptionPlanStatus;
    sortOrder: number;
    tags: SubscriptionPlanTag[];
    quota: PlanQuotaConfig;
    benefits: PlanBenefitsConfig;
    allowedScope: PlanAllowedScope;
    inheritsPlanId?: string;
    inheritsPlanName?: string;
    specs: SubscriptionPlanSpec[];
    activeSubscribers: number;
    createdAt: string;
    updatedAt: string;
};

export type SubscriptionPlanStats = {
    totalPlans: number;
    activePlans: number;
    activeSubscribers: number;
    monthlyNewPurchase: number;
};

export type AdminSubscriptionPlanPage = {
    plans: SubscriptionPlanView[];
    total: number;
    page: number;
    pageSize: number;
    stats: SubscriptionPlanStats;
};

export type AdminSubscriptionSubscriber = {
    subscriptionId: string;
    userId: string;
    username?: string;
    displayName?: string;
    startAt: string;
    expireAt: string;
    source: string;
};

export type SubscriptionSpecInput = {
    id?: string;
    name: string;
    priceFen: number;
    originalPriceFen: number;
    validityDays: number;
    status: SubscriptionPlanStatus;
    purchaseLimitType: PurchaseLimitType;
    purchaseLimitCount: number;
    sortOrder: number;
};

export type SubscriptionPlanInput = {
    name: string;
    description: string;
    status: SubscriptionPlanStatus;
    sortOrder: number;
    tags: SubscriptionPlanTag[];
    quota: PlanQuotaConfig;
    benefits: PlanBenefitsConfig;
    allowedScope: PlanAllowedScope;
    inheritsPlanId?: string;
    specs: SubscriptionSpecInput[];
};

export type PlanMigrationInput = {
    /** 目标套餐 ID；"none" 或空串表示迁移为无套餐。 */
    targetPlanId: string;
    compensateUnused: boolean;
};

export type PublicSubscriptionPlanSpec = {
    id: string;
    name: string;
    priceFen: number;
    originalPriceFen: number;
    validityDays: number;
    purchaseLimitType: PurchaseLimitType;
    purchaseLimitCount: number;
    sortOrder: number;
};

export type PlanAllowedScopeNames = {
    channels: string[];
    models: string[];
};

export type PublicSubscriptionPlan = {
    id: string;
    name: string;
    description: string;
    sortOrder: number;
    tags: SubscriptionPlanTag[];
    quota: PlanQuotaConfig;
    benefits: PlanBenefitsConfig;
    allowedScope: PlanAllowedScope;
    /** 可用范围的展示名称（渠道名 / 模型显示名）；仅限定了范围时返回。 */
    allowedScopeNames?: PlanAllowedScopeNames;
    specs: PublicSubscriptionPlanSpec[];
};

export type SubscriptionView = {
    id: string;
    planId: string;
    planName: string;
    tags?: SubscriptionPlanTag[];
    status: string;
    source: string;
    startAt: string;
    expireAt: string;
    priceFen?: number;
    validityDays?: number;
};

export type SubscriptionQuotaWindow = {
    periodType: QuotaPeriodType;
    periodKey: string;
    periodStartAt: string;
    periodEndAt: string;
    granted: number;
    used: number;
    remaining: number;
};

export type ResolvedBenefitsView = {
    priorityLevel: number;
    maxConcurrentTasks: number;
    requestsPerMinute: number;
    storageBytes: number;
    newModelEarlyAccess: boolean;
};

export type MySubscriptionSummary = {
    subscription: SubscriptionView | null;
    quota: SubscriptionQuotaWindow[];
    benefits: ResolvedBenefitsView;
    planCredits: number;
};

export type SubscriptionOrderResult = {
    /** free：0 元规格已直接开通；payment：返回支付订单参数，接入现有收银流程。 */
    orderKind: "free" | "payment";
    subscription?: SubscriptionView;
    order?: import("./payments").PaymentOrder;
};

export const SUBSCRIPTION_PLAN_STATUS_LABELS: Record<SubscriptionPlanStatus, string> = {
    0: "开启",
    1: "下架",
    2: "隐藏",
};

export const PURCHASE_LIMIT_TYPE_LABELS: Record<PurchaseLimitType, string> = {
    none: "不限购",
    daily: "每日限购",
    monthly: "每月限购",
    yearly: "每年限购",
    total: "累计限购",
};

export const QUOTA_PERIOD_LABELS: Record<QuotaPeriodType, string> = {
    daily: "日额度",
    weekly: "周额度",
    monthly: "月额度",
    one_time: "一次性额度",
};

// ---------- 用户端 ----------

export function listSubscriptionPlans(signal?: AbortSignal) {
    return http.get<{ plans: PublicSubscriptionPlan[] }>("/subscription-plans", { signal });
}

export function getMySubscription(signal?: AbortSignal) {
    return http.get<MySubscriptionSummary>("/subscriptions/me", { signal });
}

export function createSubscriptionOrder(input: { planSpecId: string; providerId?: string; idempotencyKey: string }) {
    return http.post<SubscriptionOrderResult>("/subscription-orders", input, { timeout: 30_000 });
}

// ---------- 管理端 ----------

export type AdminSubscriptionPlanParams = {
    status?: number | "";
    keyword?: string;
    page?: number;
    pageSize?: number;
};

export function listAdminSubscriptionPlans(params: AdminSubscriptionPlanParams = {}) {
    return http.get<AdminSubscriptionPlanPage>("/admin/subscription-plans", { params: compactApiParams(params) });
}

export function getAdminSubscriptionPlan(id: string) {
    return http.get<{ plan: SubscriptionPlanView }>(`/admin/subscription-plans/${encodeURIComponent(id)}`);
}

export function createAdminSubscriptionPlan(input: SubscriptionPlanInput) {
    return http.post<{ plan: SubscriptionPlanView }>("/admin/subscription-plans", input, { timeout: 30_000 });
}

export function updateAdminSubscriptionPlan(id: string, input: SubscriptionPlanInput, migration?: PlanMigrationInput) {
    return http.patch<{ plan: SubscriptionPlanView }>(
        `/admin/subscription-plans/${encodeURIComponent(id)}`,
        migration ? { ...input, migration } : input,
        { timeout: 30_000 },
    );
}

export function deleteAdminSubscriptionPlan(id: string) {
    return http.delete<{ ok: boolean }>(`/admin/subscription-plans/${encodeURIComponent(id)}`, { timeout: 30_000 });
}

export function migrateAdminSubscriptionPlan(id: string, input: PlanMigrationInput) {
    return http.post<{ activeSubscribers: number }>(`/admin/subscription-plans/${encodeURIComponent(id)}/migrate`, input, { timeout: 30_000 });
}

export function listAdminSubscriptionPlanSubscribers(id: string, params: { page?: number; pageSize?: number } = {}) {
    return http.get<{ subscribers: AdminSubscriptionSubscriber[]; total: number; page: number; pageSize: number }>(
        `/admin/subscription-plans/${encodeURIComponent(id)}/subscribers`,
        { params: compactApiParams(params) },
    );
}
