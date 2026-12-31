import { http } from "@/services/api/request";

export type ModelPricing = {
    id: string;
    channelId?: string;
    model: string;
    capability: "text" | "image" | "video" | "audio";
    currency: string;
    inputPerMillionMicros: number;
    outputPerMillionMicros: number;
    cachedPerMillionMicros: number;
    perRequestMicros: number;
    perMediaMicros: number;
    perVideoSecondMicros: number;
    createdAt: string;
    updatedAt: string;
};

export type ImagePricing = {
    inputPriceMicrocredits: number;
    freeInputImages: number;
    outputTiers: Array<{ maxPixels: number; unitPriceMicrocredits: number }>;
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
    billingMode: import("@/services/api/admin-channels").ChannelModel["billingMode"];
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

export function listAdminModelPricings() {
    return http.get<{ pricings: ModelPricing[] }>("/admin/model-pricings");
}

export function createAdminModelPricing(input: Omit<ModelPricing, "id" | "createdAt" | "updatedAt">) {
    return http.post<{ pricing: ModelPricing }>("/admin/model-pricings", input);
}

export function updateAdminModelPricing(id: string, input: Omit<ModelPricing, "id" | "createdAt" | "updatedAt">) {
    return http.patch<{ pricing: ModelPricing }>(`/admin/model-pricings/${encodeURIComponent(id)}`, input);
}

export function deleteAdminModelPricing(id: string) {
    return http.delete<{ ok: boolean }>(`/admin/model-pricings/${encodeURIComponent(id)}`);
}

export function repriceAdminChannelModels(channelId: string, models: ChannelModelRepriceInput[]) {
    return http.post<{ updated: number }>(`/admin/channels/${encodeURIComponent(channelId)}/models/batch-reprice`, { models });
}

/** 跨渠道统一调价：所选模型可来自不同系统渠道，结构同单渠道调价。 */
export function repriceAdminAllChannelModels(models: ChannelModelRepriceInput[]) {
    return http.post<{ updated: number }>("/admin/channel-models/batch-reprice", { models });
}
