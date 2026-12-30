import { http } from "@/services/api/request";
import type { ModelChannel } from "@/stores/use-config-store";
import type { ModelTag } from "@/lib/model-tags";
import type { AdminListParams } from "@/services/api/admin-users";
import type { ChannelModelPriceTier } from "@/services/api/admin-pricing";

export type ChannelModel = {
    id: string;
    channelId: string;
    modelKey: string;
    providerModelKey: string;
    category: string;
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

// 系统渠道模型的写入合同。标量价格只用于兼容旧管理请求；新的后台界面只提交 priceTiers。
export type ChannelModelMutation = {
    expectedUpdatedAt?: string;
    expectedPriceVersion?: number;
    protocolSelectionExplicit?: boolean;
    modelKey: string;
    providerModelKey?: string;
    category?: string;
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

export type SystemChannelExport = { format: string; version: number; exportedAt: string; channels: Array<{ name: string; models: unknown[] } & Record<string, unknown>> };
export type SystemChannelImportResult = { createdChannels: string[]; updatedChannels: string[]; savedModels: number; errors: string[] };

export type AdminChannelModelListItem = ChannelModel & { channelName: string; channelEnabled: boolean };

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

export type ChannelProtocolSuggestion = {
    protocol?: string;
    source: "selection" | "history" | "conflict" | "none" | "invalid";
    reason?: string;
    candidates: string[];
    selectedAt?: string;
};

export type ChannelModelProtocolGroup = { modelIds: string[]; protocol: string };

export type BatchChannelModelChanges = {
    /** 仅初始化未设置类型的模型；已有类型不能跨类型修改。 */
    capability?: Exclude<ChannelModel["capability"], "">;
    protocol?: string;
    /** 目标插件发行版 SHA-256 摘要；传空串切换到当前发行版，省略沿用原行为。 */
    protocolRelease?: string;
    category?: string;
    displayName?: string;
    channelLabel?: string;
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

export function listAdminChannels(params: AdminListParams = {}) {
    return http.get<{ channels: ModelChannel[]; total: number; page: number; pageSize: number }>("/admin/channels", { params });
}

export function createAdminChannel(input: Partial<ModelChannel> & { useGlobalConcurrency?: boolean }) {
    return http.post<{ channel: ModelChannel }>("/admin/channels", input);
}

export function duplicateAdminChannel(id: string) {
    return http.post<{ channel: ModelChannel }>(`/admin/channels/${encodeURIComponent(id)}/duplicate`);
}

export function exportAdminChannels(ids?: string[]) {
    return http.post<SystemChannelExport>("/admin/channels/export", { ids: ids || [] });
}

export function importAdminChannels(payload: SystemChannelExport) {
    return http.post<SystemChannelImportResult>("/admin/channels/import", payload);
}

export function updateAdminChannel(id: string, input: Partial<ModelChannel> & { useGlobalConcurrency?: boolean; expectedUpdatedAt?: string }) {
    return http.patch<{ channel: ModelChannel }>(`/admin/channels/${encodeURIComponent(id)}`, input);
}

export function deleteAdminChannel(id: string) {
    return http.delete<{ ok: boolean }>(`/admin/channels/${encodeURIComponent(id)}`);
}

export function listAdminChannelModels(channelId: string) {
    return http.get<{ models: ChannelModel[] }>(`/admin/channels/${encodeURIComponent(channelId)}/models`);
}

/** 全部系统渠道（含停用渠道）的模型，供跨渠道按模型名称筛选。 */
export function listAdminAllChannelModels() {
    return http.get<{ models: AdminChannelModelListItem[] }>("/admin/channel-models");
}

export function getAdminChannelModelHealth(channelId?: string) {
    return http.get<{ items: AdminChannelModelHealth[]; computedAt: string; truncated: boolean }>("/admin/channel-models/health", { params: channelId ? { channelId } : undefined });
}

/** 只改启停，不重写价格与能力配置。 */
export function setAdminChannelModelEnabled(channelId: string, id: string, enabled: boolean) {
    return http.patch<{ model: ChannelModel }>(`/admin/channels/${encodeURIComponent(channelId)}/models/${encodeURIComponent(id)}/enabled`, { enabled });
}

export function getAdminChannelCatalogStatus(channelId: string) {
    return http.get<ChannelCatalogStatus>(`/admin/channels/${encodeURIComponent(channelId)}/catalog-status`);
}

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

/** 跨渠道批量切换调用协议：所选模型可来自不同系统渠道，规则同单渠道批量切换。 */
export function updateAdminAllChannelModelsProtocol(modelIds: string[], protocol: string) {
    return http.post<{ updated: number }>("/admin/channel-models/batch-protocol", { modelIds, protocol });
}

/** 批量切换同一系统渠道内模型的调用协议；能力配置和价格档保留，任一模型不兼容时整批拒绝。 */
export function updateAdminChannelModelsProtocol(channelId: string, modelIds: string[], protocol: string) {
    return http.post<{ updated: number }>(`/admin/channels/${encodeURIComponent(channelId)}/models/batch-protocol`, { modelIds, protocol });
}

export function updateAdminChannelModelsProtocolGroups(channelId: string, groups: ChannelModelProtocolGroup[]) {
    return http.post<{ updated: number }>(`/admin/channels/${encodeURIComponent(channelId)}/models/batch-protocol`, { groups });
}

export function updateAdminAllChannelModelsProtocolGroups(groups: ChannelModelProtocolGroup[]) {
    return http.post<{ updated: number }>("/admin/channel-models/batch-protocol", { groups });
}

export function updateAdminChannelModels(channelId: string, models: BatchChannelModelUpdate[]) {
    return http.post<{ updated: number }>(`/admin/channels/${encodeURIComponent(channelId)}/models/batch-update`, { models });
}

export function updateAdminAllChannelModels(models: BatchChannelModelUpdate[]) {
    return http.post<{ updated: number }>("/admin/channel-models/batch-update", { models });
}
