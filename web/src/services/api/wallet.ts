import { http } from "@/services/api/request";
import type { ModelTag } from "@/lib/model-tags";
import type { AuthLoginMode } from "@/services/api/auth";

export type RedeemAllowedCapability = "" | "image" | "video";

export type CreditAccount = {
    userId: string;
    availableMicrocredits: number;
    reservedMicrocredits: number;
    giftAvailableMicrocredits?: number;
    giftReservedMicrocredits?: number;
    topupAvailableMicrocredits?: number;
    topupReservedMicrocredits?: number;
    legacyAvailableMicrocredits?: number;
    legacyReservedMicrocredits?: number;
    imageAvailableMicrocredits?: number;
    imageReservedMicrocredits?: number;
    videoAvailableMicrocredits?: number;
    videoReservedMicrocredits?: number;
    version: number;
    createdAt: string;
    updatedAt: string;
};

export type GeneralCreditSourceBreakdown =
    | {
          status: "ready";
          giftAvailableMicrocredits: number;
          giftReservedMicrocredits: number;
          topupAvailableMicrocredits: number;
          topupReservedMicrocredits: number;
          legacyAvailableMicrocredits: number;
          legacyReservedMicrocredits: number;
      }
    | {
          status: "unavailable";
          reason: "missing" | "mismatch";
      };

export function resolveGeneralCreditSources(
    account?: Pick<
        CreditAccount,
        "availableMicrocredits" | "reservedMicrocredits" | "giftAvailableMicrocredits" | "giftReservedMicrocredits" | "topupAvailableMicrocredits" | "topupReservedMicrocredits" | "legacyAvailableMicrocredits" | "legacyReservedMicrocredits"
    > | null,
): GeneralCreditSourceBreakdown {
    if (!account) return { status: "unavailable", reason: "missing" };
    const { availableMicrocredits, reservedMicrocredits, giftAvailableMicrocredits, giftReservedMicrocredits, topupAvailableMicrocredits, topupReservedMicrocredits, legacyAvailableMicrocredits, legacyReservedMicrocredits } = account;
    const fields = [giftAvailableMicrocredits, giftReservedMicrocredits, topupAvailableMicrocredits, topupReservedMicrocredits, legacyAvailableMicrocredits, legacyReservedMicrocredits];
    if (fields.some((value) => typeof value !== "number" || !Number.isFinite(value))) {
        return { status: "unavailable", reason: "missing" };
    }
    const availableSum = giftAvailableMicrocredits! + topupAvailableMicrocredits! + legacyAvailableMicrocredits!;
    const reservedSum = giftReservedMicrocredits! + topupReservedMicrocredits! + legacyReservedMicrocredits!;
    if (availableSum !== availableMicrocredits || reservedSum !== reservedMicrocredits) {
        return { status: "unavailable", reason: "mismatch" };
    }
    return {
        status: "ready",
        giftAvailableMicrocredits: giftAvailableMicrocredits!,
        giftReservedMicrocredits: giftReservedMicrocredits!,
        topupAvailableMicrocredits: topupAvailableMicrocredits!,
        topupReservedMicrocredits: topupReservedMicrocredits!,
        legacyAvailableMicrocredits: legacyAvailableMicrocredits!,
        legacyReservedMicrocredits: legacyReservedMicrocredits!,
    };
}

export function totalAvailableMicrocredits(account?: Pick<CreditAccount, "availableMicrocredits" | "imageAvailableMicrocredits" | "videoAvailableMicrocredits"> | null): number {
    if (!account) return 0;
    return (account.availableMicrocredits || 0) + (account.imageAvailableMicrocredits || 0) + (account.videoAvailableMicrocredits || 0);
}

export function totalReservedMicrocredits(account?: Pick<CreditAccount, "reservedMicrocredits" | "imageReservedMicrocredits" | "videoReservedMicrocredits"> | null): number {
    if (!account) return 0;
    return (account.reservedMicrocredits || 0) + (account.imageReservedMicrocredits || 0) + (account.videoReservedMicrocredits || 0);
}

export type CreditLedgerEntry = {
    id: string;
    userId: string;
    type: "redeem" | "payment_topup" | "membership_bonus" | "admin_grant" | "consume" | "refund" | "admin_adjustment" | "signup_bonus" | "checkin_bonus" | "referral_commission" | "team_transfer";
    amountMicrocredits: number;
    availableAfterMicrocredits: number;
    reservedAfterMicrocredits: number;
    billingOrderId?: string;
    paymentOrderId?: string;
    model?: string;
    channelId?: string;
    scene?: string;
    note?: string;
    createdAt: string;
};

export type WalletBillingEntry = {
    id: string;
    type: "billing";
    billingOrderId: string;
    billingStatus: "reserved" | "running" | "settled" | "refunded" | "uncertain";
    reservedMicrocredits: number;
    chargedMicrocredits: number;
    refundedMicrocredits: number;
    model?: string;
    scene?: string;
    note?: string;
    createdAt: string;
};

export type WalletCreditEntry = Pick<CreditLedgerEntry, "id" | "type" | "amountMicrocredits" | "model" | "scene" | "note" | "createdAt"> & {
    paymentProviderId?: string;
    paymentProviderName?: string;
};

export type WalletHistoryEntry = WalletBillingEntry | WalletCreditEntry;
export type WalletHistoryType = "all" | "income" | "expenses" | "consume" | "refund";

export type WalletSummary = {
    account: CreditAccount;
    entries: WalletHistoryEntry[];
    total: number;
    page: number;
    pageSize: number;
    policy: {
        signupBonusMicrocredits: number;
        checkinBonusMicrocredits: number;
        checkedInToday: boolean;
    };
};

export type CreditPolicy = {
    signupBonusMicrocredits: number;
    checkinBonusMicrocredits: number;
    defaultMultiplierBasisPoints: number;
    modelMultiplierBasisPoints: Record<string, number>;
};

export type ChannelModel = {
    id: string;
    channelId: string;
    modelKey: string;
    providerModelKey: string;
    displayName: string;
    channelLabel?: string;
    tags?: ModelTag[];
    description?: string;
    sortOrder?: number;
    icon: string;
    capability: "text" | "image" | "video" | "audio" | "";
    protocol?: import("@/lib/model-protocols").ModelProtocol;
    protocolRelease?: string;
    billingMode: "fixed_request" | "per_second" | "token" | "image_usage";
    unitPriceMicrocredits: number;
    inputTokenPriceMicrocredits: number;
    outputTokenPriceMicrocredits: number;
    cachedTokenPriceMicrocredits: number;
    cacheWriteTokenPriceMicrocredits: number;
    priceConfigured: boolean;
    enabled: boolean;
    priceVersion: number;
    /** 价格档售价单位；USD/CNY 下单时按用户分组兑换比例换算成积分。 */
    priceCurrency?: import("@/services/api/user-groups").PriceCurrency;
    /** 仅视频模型：开启后挂参考视频的请求按价格档的带参考视频价格另计费。 */
    referenceVideoBilling?: boolean;
    capabilityVersion?: number;
    capabilityConfig?: import("@/lib/model-capabilities").ModelCapabilityConfig;
    priceTiers: ChannelModelPriceTier[];
    createdAt: string;
    updatedAt: string;
};

export type ChannelModelPriceTier = {
    imagePricing?: ImagePricing | null;
    /** 仅管理员模型编辑接口返回，不能复制到用户模型目录。 */
    costPricing?: CreditCostPricing;
    id: string;
    channelModelId: string;
    selector: Record<string, string>;
    selectorKey: string;
    resolution: string;
    videoSeconds: number;
    providerModelKey: string;
    billingMode: ChannelModel["billingMode"];
    unitPriceMicrocredits: number;
    inputTokenPriceMicrocredits: number;
    outputTokenPriceMicrocredits: number;
    cachedTokenPriceMicrocredits: number;
    cacheWriteTokenPriceMicrocredits: number;
    /** 文本 Token 档的分时与上下文价格开关；关闭时规则保留但不参与计费。 */
    tokenPriceRulesEnabled?: boolean;
    tokenPriceRules?: TokenPriceRule[] | null;
    /** 带参考视频价格：按秒档使用每秒价，视频 Token 档使用 Token 价；模型未开启参考视频计费时不生效。 */
    referenceVideoUnitPriceMicrocredits?: number;
    referenceVideoOutputTokenPriceMicrocredits?: number;
    priceConfigured: boolean;
    enabled: boolean;
    priceVersion: number;
    createdAt: string;
    updatedAt: string;
};

/**
 * 分时与上下文 Token 规则：时段按任务创建时的上海时间判定，上下文按上游真实输入 Token 判定；
 * 按顺序取首条命中，全部未命中时使用价格档的基础 Token 单价。
 */
export type TokenPriceRule = {
    enabled: boolean;
    /** 1 = 周一 … 7 = 周日。 */
    weekdays: number[];
    /** HH:MM，含。 */
    start: string;
    /** HH:MM，不含；24:00 表示当天结束。 */
    end: string;
    /** 输入上下文下限（含）。 */
    minInputTokens: number;
    /** 输入上下文上限（不含），0 表示不限。 */
    maxInputTokens: number;
    inputTokenPriceMicrocredits: number;
    outputTokenPriceMicrocredits: number;
    cachedTokenPriceMicrocredits: number;
    cacheWriteTokenPriceMicrocredits: number;
};

export type CreditCostPricing = {
    imagePricing?: ImagePricing | null;
    configured: boolean;
    unitPriceMicrocredits: number;
    inputTokenPriceMicrocredits: number;
    outputTokenPriceMicrocredits: number;
    cachedTokenPriceMicrocredits: number;
    cacheWriteTokenPriceMicrocredits: number;
    /** 带参考视频的成本价：按秒档为每秒成本，视频 Token 档为 Token 成本；模型未开启参考视频计费时不生效。 */
    referenceVideoUnitPriceMicrocredits?: number;
    referenceVideoOutputTokenPriceMicrocredits?: number;
};

export type ImagePricing = {
    inputPriceMicrocredits: number;
    freeInputImages: number;
    outputTiers: Array<{ maxPixels: number; unitPriceMicrocredits: number }>;
};

// 系统渠道模型的写入合同。标量价格只用于兼容旧管理请求；新的后台界面只提交 priceTiers。
export type ChannelModelMutation = {
    expectedUpdatedAt?: string;
    expectedPriceVersion?: number;
    protocolSelectionExplicit?: boolean;
    modelKey: string;
    providerModelKey?: string;
    displayName?: string;
    channelLabel?: string;
    tags?: ModelTag[];
    description?: string;
    icon?: string;
    capability: ChannelModel["capability"];
    protocol?: ChannelModel["protocol"];
    protocolRelease?: string;
    enabled?: boolean;
    priceCurrency?: ChannelModel["priceCurrency"];
    referenceVideoBilling?: boolean;
    capabilityConfig?: ChannelModel["capabilityConfig"];
    priceTiers?: Array<Omit<ChannelModelPriceTier, "id" | "channelModelId" | "selectorKey" | "priceVersion" | "createdAt" | "updatedAt">>;
    billingMode?: ChannelModel["billingMode"];
    unitPriceMicrocredits?: number;
    inputTokenPriceMicrocredits?: number;
    outputTokenPriceMicrocredits?: number;
    cachedTokenPriceMicrocredits?: number;
    cacheWriteTokenPriceMicrocredits?: number;
    priceConfigured?: boolean;
};

export type LinuxDOSetting = {
    enabled: boolean;
    clientId: string;
    clientSecret?: string;
    hasClientSecret: boolean;
    authorizationUrl: string;
    tokenUrl: string;
    userInfoUrl: string;
    redirectUrl: string;
    scopes: string[];
    clientAuthMethod: "client_secret_post" | "client_secret_basic";
    subjectField: string;
    usernameField: string;
    displayNameField: string;
    emailField: string;
    avatarField: string;
    updatedAt?: string;
};

export type RegistrationSetting = {
    enabled: boolean;
    agreementTitle?: string;
    agreementContent?: string;
    /** 旧服务端未返回时按弹窗处理。 */
    loginMode?: AuthLoginMode;
    /** 注册必须填写邮箱。 */
    emailRequired?: boolean;
    /** 注册必须先通过验证码；关闭后邮箱按未验证保存，用户可在账号设置中验证。 */
    emailVerificationRequired?: boolean;
    updatedBy?: string;
    createdAt?: string;
    updatedAt?: string;
};

export type EmailSetting = {
    enabled: boolean;
    host: string;
    port: number;
    username: string;
    password?: string;
    encryption: "starttls" | "tls" | "none";
    fromEmail: string;
    fromName: string;
    fromNameInherited: boolean;
    hasPassword: boolean;
    registrationAllowedDomains: string[];
    updatedBy?: string;
    createdAt?: string;
    updatedAt?: string;
};

export function redeemCapabilityLabel(capability?: RedeemAllowedCapability | string): string {
    switch (capability) {
        case "image":
            return "仅限图片";
        case "video":
            return "仅限视频";
        default:
            return "无限制";
    }
}

export type RedeemBatch = {
    id: string;
    amountMicrocredits: number;
    count: number;
    note?: string;
    onePerUser?: boolean;
    allowedCapability?: RedeemAllowedCapability;
    createdBy: string;
    expiresAt?: string;
    createdAt: string;
    availableCount: number;
    redeemedCount: number;
    disabledCount: number;
    expiredCount: number;
};

export type AdminRedeemCode = {
    id: string;
    code?: string;
    codeSuffix: string;
    status: "unused" | "redeemed" | "disabled" | "expired";
    redeemedBy?: string;
    redeemedUsername?: string;
    redeemedDisplayName?: string;
    redeemedAt?: string;
    redeemedIp?: string;
    expiresAt?: string;
    amountMicrocredits: number;
};

export type AdminRedeemCodePage = {
    batch: RedeemBatch;
    codes: AdminRedeemCode[];
    plaintextAvailable: boolean;
    total: number;
    page: number;
    pageSize: number;
};

export type BillingOrder = {
    imagePricing?: ImagePricing | null;
    imageUsage?: { inputImages: number; outputs: Array<{ index: number; width: number; height: number }>; source: string } | null;
    imageInputImages?: number;
    imageMaxOutputImages?: number;
    id: string;
    userId: string;
    /** 仅管理端计费核对列表返回。 */
    userDisplayName?: string;
    userAccount?: string;
    taskId?: string;
    channelId: string;
    model: string;
    capability: string;
    scene: string;
    billingMode: ChannelModel["billingMode"];
    unitPriceMicrocredits: number;
    multiplierBasisPoints: number;
    quantity: number;
    amountMicrocredits: number;
    reservedAmountMicrocredits: number;
    chargeLimitMicrocredits?: number;
    actualAmountMicrocredits: number;
    refundedAmountMicrocredits: number;
    inputTokenPriceMicrocredits: number;
    outputTokenPriceMicrocredits: number;
    cachedTokenPriceMicrocredits: number;
    cacheWriteTokenPriceMicrocredits?: number;
    inputTokens: number;
    outputTokens: number;
    cachedTokens: number;
    cacheWriteTokens?: number;
    usageAvailable: boolean;
    videoFormulaTokens?: number;
    usageSource?: "provider" | "video_formula" | "provider_and_request" | "provider_and_media";
    status: "reserved" | "running" | "settled" | "refunded" | "uncertain";
    providerRequestId?: string;
    error?: string;
    resolvedBy?: string;
    resolutionNote?: string;
    createdAt: string;
    updatedAt: string;
};

export function getWallet(page = 1, pageSize = 30, type: WalletHistoryType = "all") {
    return http.get<WalletSummary>("/wallet", { params: { type, page, pageSize } });
}

export function redeemCredits(code: string) {
    return http.post<{ account: CreditAccount }>("/wallet/redeem", { code });
}

export function checkinCredits() {
    return http.post<{ account: CreditAccount; granted: boolean }>("/wallet/checkin");
}

export function getAdminCreditPolicy() {
    return http.get<{ policy: CreditPolicy }>("/admin/settings/credits");
}

export function updateAdminCreditPolicy(policy: CreditPolicy) {
    return http.patch<{ policy: CreditPolicy }>("/admin/settings/credits", policy);
}

export type BillingAutoRefundSetting = { enabled: boolean; updatedAt?: string };

export function getAdminBillingAutoRefund() {
    return http.get<{ setting: BillingAutoRefundSetting }>("/admin/settings/billing-auto-refund");
}

export function updateAdminBillingAutoRefund(enabled: boolean) {
    return http.patch<{ setting: BillingAutoRefundSetting }>("/admin/settings/billing-auto-refund", { enabled });
}

export function getAdminLinuxDOSetting() {
    return http.get<{ setting: LinuxDOSetting }>("/admin/settings/linuxdo");
}

export function updateAdminLinuxDOSetting(input: Partial<LinuxDOSetting>) {
    return http.patch<{ setting: LinuxDOSetting }>("/admin/settings/linuxdo", input);
}

export function getAdminRegistrationSetting() {
    return http.get<{ setting: RegistrationSetting }>("/admin/settings/registration");
}

export function updateAdminRegistrationSetting(input: { enabled: boolean; agreementTitle?: string; agreementContent?: string; loginMode?: AuthLoginMode; emailRequired?: boolean; emailVerificationRequired?: boolean } | boolean) {
    const payload = typeof input === "boolean" ? { enabled: input } : input;
    return http.patch<{ setting: RegistrationSetting }>("/admin/settings/registration", payload);
}

export function getAdminEmailSetting() {
    return http.get<{ setting: EmailSetting }>("/admin/settings/email");
}

export function updateAdminEmailSetting(input: Partial<EmailSetting>) {
    return http.patch<{ setting: EmailSetting }>("/admin/settings/email", input);
}

export function listAdminChannelModels(channelId: string) {
    return http.get<{ models: ChannelModel[] }>(`/admin/channels/${encodeURIComponent(channelId)}/models`);
}

export type AdminChannelModelListItem = ChannelModel & { channelName: string; channelEnabled: boolean };

/** 全部系统渠道（含停用渠道）的模型，供跨渠道按模型名称筛选。 */
export function listAdminAllChannelModels() {
    return http.get<{ models: AdminChannelModelListItem[] }>("/admin/channel-models");
}

/** 模型调用稳定性：只统计模型生成请求（create），不设最少样本门槛，小样本按真实计数展示。 */
export type AdminChannelModelHealth = {
    channelId: string;
    modelKey: string;
    requests24h: number;
    succeeded24h: number;
    failed24h: number;
    successRate24h: number | null;
    requests7d: number;
    successRate7d: number | null;
    p95DurationMs24h: number;
    recentResults: boolean[];
    lastErrorCode?: string;
    lastFailedAt?: string;
    lastCalledAt?: string;
};

export function getAdminChannelModelHealth(channelId?: string) {
    return http.get<{ items: AdminChannelModelHealth[]; computedAt: string; truncated: boolean }>("/admin/channel-models/health", { params: channelId ? { channelId } : undefined });
}

/** 只改启停，不重写价格与能力配置。 */
export function setAdminChannelModelEnabled(channelId: string, id: string, enabled: boolean) {
    return http.patch<{ model: ChannelModel }>(`/admin/channels/${encodeURIComponent(channelId)}/models/${encodeURIComponent(id)}/enabled`, { enabled });
}

// 管理员从上游读取模型目录；确认导入后才会写入渠道模型，价格和启用仍需人工确认。
export type ChannelCatalogDiff = {
    models: string[];
    added: string[];
    retained: string[];
    missing: string[];
    disabled?: string[];
    unavailable?: string[];
    firstRead: boolean;
    baselineReset: boolean;
    readAt: string;
    previousReadAt?: string;
};

export type ChannelCatalogStatus = { models: string[]; readAt?: string; stale: boolean };

export function getAdminChannelCatalogStatus(channelId: string) {
    return http.get<ChannelCatalogStatus>(`/admin/channels/${encodeURIComponent(channelId)}/catalog-status`);
}

export type ChannelProtocolSuggestion = {
    protocol?: string;
    source: "selection" | "history" | "conflict" | "none" | "invalid";
    reason?: string;
    candidates: string[];
    selectedAt?: string;
};

export function getAdminChannelProtocolSuggestion(channelId: string, providerModelKey: string, capability: string) {
    return http.get<ChannelProtocolSuggestion>(`/admin/channels/${encodeURIComponent(channelId)}/protocol-suggestion`, { params: { providerModelKey, capability } });
}

export function fetchAdminChannelModels(channelId: string) {
    return http.post<ChannelCatalogDiff>(`/admin/channels/${encodeURIComponent(channelId)}/models/fetch`);
}

export function importAdminChannelModels(channelId: string, models: string[]) {
    return http.post<{ models: string[]; added: number }>(`/admin/channels/${encodeURIComponent(channelId)}/models/import`, { models });
}

export function testAdminChannelModel(channelId: string, input: Pick<ChannelModel, "modelKey" | "providerModelKey" | "capability" | "protocol" | "protocolRelease"> & { capabilityConfig?: ChannelModel["capabilityConfig"] }) {
    return http.post<{ durationMs: number }>(`/admin/channels/${encodeURIComponent(channelId)}/models/test`, input, { timeout: 10 * 60 * 1000 });
}

export function createAdminChannelModel(channelId: string, input: ChannelModelMutation) {
    return http.post<{ model: ChannelModel }>(`/admin/channels/${encodeURIComponent(channelId)}/models`, input);
}

export function updateAdminChannelModel(channelId: string, id: string, input: ChannelModelMutation) {
    return http.patch<{ model: ChannelModel }>(`/admin/channels/${encodeURIComponent(channelId)}/models/${encodeURIComponent(id)}`, input);
}

export function saveDisplayGroupModelOrder(group: string, ids: string[], expected: Record<string, number>) {
    return http.put<{ saved: boolean }>("/admin/channel-models/group-order", { group, ids, expected });
}

export function updateAdminChannelModelSort(channelId: string, id: string, sortOrder: number) {
    return http.patch<{ updated: boolean }>(`/admin/channels/${encodeURIComponent(channelId)}/models/${encodeURIComponent(id)}/sort`, { sortOrder });
}

export function deleteAdminChannelModel(channelId: string, id: string) {
    return http.delete<{ ok: boolean }>(`/admin/channels/${encodeURIComponent(channelId)}/models/${encodeURIComponent(id)}`);
}

export function deleteAdminChannelModels(channelId: string, modelIds: string[]) {
    return http.post<{ deleted: number }>(`/admin/channels/${encodeURIComponent(channelId)}/models/batch-delete`, { modelIds });
}

export type ChannelModelRepriceInput = {
    modelId: string;
    priceVersion: number;
    priceTiers: {
        id: string;
        priceVersion: number;
        prices: Partial<
            Record<
                | "unitPriceMicrocredits"
                | "inputTokenPriceMicrocredits"
                | "outputTokenPriceMicrocredits"
                | "cachedTokenPriceMicrocredits"
                | "cacheWriteTokenPriceMicrocredits"
                | "referenceVideoUnitPriceMicrocredits"
                | "referenceVideoOutputTokenPriceMicrocredits",
                number
            >
        >;
    }[];
};

export function repriceAdminChannelModels(channelId: string, models: ChannelModelRepriceInput[]) {
    return http.post<{ updated: number }>(`/admin/channels/${encodeURIComponent(channelId)}/models/batch-reprice`, { models });
}

/** 跨渠道统一调价：所选模型可来自不同系统渠道，结构同单渠道调价。 */
export function repriceAdminAllChannelModels(models: ChannelModelRepriceInput[]) {
    return http.post<{ updated: number }>("/admin/channel-models/batch-reprice", { models });
}

/** 跨渠道批量切换调用协议：所选模型可来自不同系统渠道，规则同单渠道批量切换。 */
export function updateAdminAllChannelModelsProtocol(modelIds: string[], protocol: string) {
    return http.post<{ updated: number }>("/admin/channel-models/batch-protocol", { modelIds, protocol });
}

/** 批量切换同一系统渠道内模型的调用协议；能力配置和价格档保留，任一模型不兼容时整批拒绝。 */
export function updateAdminChannelModelsProtocol(channelId: string, modelIds: string[], protocol: string) {
    return http.post<{ updated: number }>(`/admin/channels/${encodeURIComponent(channelId)}/models/batch-protocol`, { modelIds, protocol });
}

export type ChannelModelProtocolGroup = { modelIds: string[]; protocol: string };

export function updateAdminChannelModelsProtocolGroups(channelId: string, groups: ChannelModelProtocolGroup[]) {
    return http.post<{ updated: number }>(`/admin/channels/${encodeURIComponent(channelId)}/models/batch-protocol`, { groups });
}

export function updateAdminAllChannelModelsProtocolGroups(groups: ChannelModelProtocolGroup[]) {
    return http.post<{ updated: number }>("/admin/channel-models/batch-protocol", { groups });
}

export type BatchChannelModelChanges = {
    /** 仅初始化未设置类型的模型；已有类型不能跨类型修改。 */
    capability?: Exclude<ChannelModel["capability"], "">;
    protocol?: string;
    /** 目标插件发行版 SHA-256 摘要；传空串切换到当前发行版，省略沿用原行为。 */
    protocolRelease?: string;
    displayName?: string;
    description?: string;
    icon?: string;
    enabled?: boolean;
    /** 价格档的“可供用户使用”开关，应用于全部价格档，与模型启用独立。 */
    pricingEnabled?: boolean;
    capabilityTemplate?: {
        capabilityConfig: NonNullable<ChannelModel["capabilityConfig"]>;
    };
    pricingTemplate?: {
        priceCurrency: NonNullable<ChannelModel["priceCurrency"]>;
        referenceVideoBilling: boolean;
        priceTiers: NonNullable<ChannelModelMutation["priceTiers"]>;
    };
};

export type BatchChannelModelUpdate = {
    modelId: string;
    priceVersion: number;
    capabilityVersion: number;
    updatedAt: string;
    changes: BatchChannelModelChanges;
};

export function updateAdminChannelModels(channelId: string, models: BatchChannelModelUpdate[]) {
    return http.post<{ updated: number }>(`/admin/channels/${encodeURIComponent(channelId)}/models/batch-update`, { models });
}

export function updateAdminAllChannelModels(models: BatchChannelModelUpdate[]) {
    return http.post<{ updated: number }>("/admin/channel-models/batch-update", { models });
}

export type AdminFinanceListParams = { keyword?: string; status?: string; validity?: string; page?: number; pageSize?: number };

export function listAdminRedeemBatches(params: AdminFinanceListParams = {}) {
    return http.get<{ batches: RedeemBatch[]; total: number; page: number; pageSize: number }>("/admin/redeem-batches", { params });
}

export function createAdminRedeemBatch(input: { amountMicrocredits: number; count: number; note?: string; onePerUser?: boolean; allowedCapability?: RedeemAllowedCapability; expiresAt?: string }) {
    return http.post<{ batch: RedeemBatch; codes: string[] }>("/admin/redeem-batches", input, { timeout: 30_000 });
}

export function listAdminRedeemBatchCodes(batchId: string, params: { status?: string; page?: number; pageSize?: number } = {}) {
    return http.get<AdminRedeemCodePage>(`/admin/redeem-batches/${encodeURIComponent(batchId)}/codes`, { params });
}

export function disableAdminRedeemBatch(batchId: string) {
    return http.post<{ disabledCount: number }>(`/admin/redeem-batches/${encodeURIComponent(batchId)}/disable`);
}

export function disableAdminRedeemCode(batchId: string, codeId: string) {
    return http.post<{ ok: boolean }>(`/admin/redeem-batches/${encodeURIComponent(batchId)}/codes/${encodeURIComponent(codeId)}/disable`);
}

export function adjustAdminUserCredits(userId: string, input: { amountMicrocredits: number; note: string }) {
    return http.post<{ account: CreditAccount }>(`/admin/users/${encodeURIComponent(userId)}/credits/adjust`, input);
}

export function listAdminBillingOrders(params: AdminFinanceListParams = {}) {
    return http.get<{ orders: BillingOrder[]; total: number; page: number; pageSize: number }>("/admin/billing-orders", { params });
}

export function resolveAdminBillingOrder(id: string, input: { action: "settle" | "refund"; note: string }) {
    return http.post<{ order: BillingOrder }>(`/admin/billing-orders/${encodeURIComponent(id)}/resolve`, input);
}

export function resolveAdminBillingOrders(input: { ids: string[]; action: "settle" | "refund"; note: string }) {
    return http.post<{ resolvedCount: number; failed: Array<{ id: string; message: string }> }>("/admin/billing-orders/batch-resolve", input);
}
