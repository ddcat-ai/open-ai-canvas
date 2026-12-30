import { http } from "@/services/api/request";
import type { ChannelModel } from "@/services/api/admin-channels";
import type { ImagePricing } from "@/services/api/admin-pricing";

export type RedeemAllowedCapability = "" | "image" | "video";

export type CreditPolicy = {
    signupBonusMicrocredits: number;
    checkinBonusMicrocredits: number;
    defaultMultiplierBasisPoints: number;
    modelMultiplierBasisPoints: Record<string, number>;
};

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

export type BillingAutoRefundSetting = { enabled: boolean; updatedAt?: string };

export type AdminFinanceListParams = { keyword?: string; status?: string; validity?: string; page?: number; pageSize?: number };

export function getAdminCreditPolicy() {
    return http.get<{ policy: CreditPolicy }>("/admin/settings/credits");
}

export function updateAdminCreditPolicy(policy: CreditPolicy) {
    return http.patch<{ policy: CreditPolicy }>("/admin/settings/credits", policy);
}

export function getAdminBillingAutoRefund() {
    return http.get<{ setting: BillingAutoRefundSetting }>("/admin/settings/billing-auto-refund");
}

export function updateAdminBillingAutoRefund(enabled: boolean) {
    return http.patch<{ setting: BillingAutoRefundSetting }>("/admin/settings/billing-auto-refund", { enabled });
}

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

export function listAdminBillingOrders(params: AdminFinanceListParams = {}) {
    return http.get<{ orders: BillingOrder[]; total: number; page: number; pageSize: number }>("/admin/billing-orders", { params });
}

export function resolveAdminBillingOrder(id: string, input: { action: "settle" | "refund"; note: string }) {
    return http.post<{ order: BillingOrder }>(`/admin/billing-orders/${encodeURIComponent(id)}/resolve`, input);
}

export function resolveAdminBillingOrders(input: { ids: string[]; action: "settle" | "refund"; note: string }) {
    return http.post<{ resolvedCount: number; failed: Array<{ id: string; message: string }> }>("/admin/billing-orders/batch-resolve", input);
}
