import { apiBaseURL, http } from "@/services/api/request";
import type { GenerationTask, TaskStatus } from "@/services/api/task-center";
import type { BillingOrder } from "@/services/api/admin-finance";
import type { AnalyticsFilters } from "@/services/api/admin-analytics";
import type { AdminListParams } from "@/services/api/admin-users";

export type ApiLogGenerationReference = {
    id: string;
    kind: "image" | "video" | "audio";
    label: string;
    name: string;
    role?: string;
    available: boolean;
    unavailableReason?: string;
    mediaUrl?: string;
};

export type ApiLogGenerationContent = {
    prompt: string;
    references: ApiLogGenerationReference[];
    source: "snapshot" | "task" | "request";
    incomplete: boolean;
    note?: string;
};

export type ApiCallLog = {
    id: string;
    userId: string;
    userDisplayName?: string;
    userAccount?: string;
    channelId: string;
    channelName: string;
    taskId?: string;
    taskStatus?: TaskStatus;
    mediaStage?: GenerationTask["mediaStage"];
    billingOrderId?: string;
    billingStatus?: BillingOrder["status"];
    /** 订单预授权额；与实收分列，未结算时不能当成扣费额。 */
    billingReservedMicrocredits: number;
    /** 仅已结算订单返回实收。 */
    billingSettledMicrocredits?: number;
    billingAvailable: boolean;
    source: string;
    capability: "text" | "image" | "video" | "audio" | "";
    operation?: string;
    requestKind: "create" | "poll" | "download" | "upload" | "local_save" | "local_fallback" | "offload" | "register" | "repair" | "";
    billable: boolean;
    apiFormat: string;
    protocolPluginId?: string;
    protocolPluginName?: string;
    protocolPluginVersion?: string;
    protocolProviderId?: string;
    method: string;
    path: string;
    model: string;
    status: "succeeded" | "failed";
    statusCode: number;
    durationMs: number;
    pollCount: number;
    providerStatus?: string;
    inputTokens: number;
    outputTokens: number;
    cachedTokens: number;
    cacheWriteTokens?: number;
    usageAvailable: boolean;
    mediaCount: number;
    mediaPreviewUrl?: string;
    mediaPreviewKind?: "image" | "video";
    mediaWidth?: number;
    mediaHeight?: number;
    videoSeconds: number;
    providerRequestId?: string;
    estimatedCostMicros: number;
    creditCostConfigured?: boolean;
    creditCostMicrocredits?: number;
    costAvailable: boolean;
    currency?: string;
    errorCode?: string;
    error?: string;
    concurrencyLimit: number;
    upstreamUrl: string;
    requestContentType?: string;
    requestBody?: string;
    responseBody?: string;
    generationContent?: ApiLogGenerationContent;
    startedAt?: string;
    createdAt: string;
};

export function adminApiLogReferenceMediaURL(logId: string, referenceId: string) {
    return `${String(apiBaseURL).replace(/\/+$/, "")}/admin/api-logs/${encodeURIComponent(logId)}/references/${encodeURIComponent(referenceId)}/media`;
}

export type AdminProviderTaskQueryResult = {
    task: GenerationTask;
    providerStatus: string;
    recovered: boolean;
    billingSettled: boolean;
};

export type AdminApiLogParams = AdminListParams & Pick<AnalyticsFilters, "from" | "to" | "userId" | "model" | "channelId"> & { recordType?: "request" | "download" | "all"; capability?: "text" | "image" | "video" | "audio" };

export function listAdminApiLogs(params: AdminApiLogParams = {}) {
    return http.get<{ logs: ApiCallLog[]; total: number; page: number; pageSize: number }>("/admin/api-logs", { params });
}

export function getAdminApiLog(id: string) {
    return http.get<{ log: ApiCallLog }>(`/admin/api-logs/${encodeURIComponent(id)}`);
}

export function queryAdminApiLogTask(id: string, providerRequestId?: string) {
    return http.post<AdminProviderTaskQueryResult>(`/admin/api-logs/${encodeURIComponent(id)}/query-task`, providerRequestId ? { providerRequestId } : undefined, { timeout: 120_000 });
}

export function recoverAdminApiLogVideoByURL(id: string, url: string, providerRequestId?: string) {
    return http.post<AdminProviderTaskQueryResult>(`/admin/api-logs/${encodeURIComponent(id)}/recover-url`, { url, providerRequestId }, { timeout: 120_000 });
}

/** 重新保存“作品已生成但保存失败”的任务。订单已退款时必须选择补扣（charge）或免除（waive）。 */
export function recoverAdminApiLogTaskMedia(id: string, refundedBilling?: "charge" | "waive") {
    return http.post<{ task: GenerationTask }>(`/admin/api-logs/${encodeURIComponent(id)}/recover-media`, refundedBilling ? { refundedBilling } : undefined);
}

export function batchRecoverAdminApiLogs(ids: string[]) {
    return http.post<{ items: Array<{ logId: string; recovered: boolean; providerStatus?: string; error?: string }>; success: number; failed: number; skipped: number }>("/admin/api-logs/recover-batch", { ids }, { timeout: 180_000 });
}

export async function exportAdminApiLogs(params: AdminApiLogParams & { ids?: string[] } = {}) {
    const response = await http.raw<Blob>({ method: "get", url: "/admin/api-logs-export.csv", params: { ...params, ids: params.ids?.join(",") }, responseType: "blob" });
    return response.data;
}
