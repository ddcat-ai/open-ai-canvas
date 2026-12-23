import { http, apiBaseURL, compactApiParams } from "@/services/api/request";

export type AdminStorageResource = {
    id: string;
    userId: string;
    userName: string;
    kind: "image" | "video" | "audio" | "file" | string;
    status: "pending" | "ready" | "failed" | "deleted" | string;
    provider: string;
    bucket?: string;
    objectKey: string;
    mimeType: string;
    size: number;
    physicalBytes: number;
    width: number;
    height: number;
    durationMs: number;
    fileUrl: string;
    createdAt: string;
    updatedAt: string;
};

export type AdminResourcePage = {
    items: AdminStorageResource[];
    total: number;
    page: number;
    pageSize: number;
};

export type AdminStorageDimensionStat = {
    count: number;
    logicalBytes: number;
    physicalBytes: number;
};

export type AdminStorageStats = {
    resourceCount: number;
    readyCount: number;
    logicalBytes: number;
    physicalBytes: number;
    localBytes: number;
    remoteBytes: number;
    byKind: Array<AdminStorageDimensionStat & { kind: string }>;
    byProvider: Array<AdminStorageDimensionStat & { provider: string }>;
    /** 对象存储写入失败后先保存到服务器、等待补传的生成作品。 */
    offload: AdminStorageOffloadSummary;
};
export type AdminStorageOffloadSummary = {
    pending: number;
    pendingBytes: number;
    failed: number;
    oldestPending?: string;
    lastErrorCode?: string;
};

export type AdminResourceQuery = {
    keyword?: string;
    kind?: string;
    status?: string;
    provider?: string;
    user?: string;
    userId?: string;
    page?: number;
    pageSize?: number;
};

export type AdminResourceReference = {
    kind: string;
    id: string;
    title: string;
};

export type AdminResourceDeleteBlocked = {
    id: string;
    reason: string;
    references: AdminResourceReference[];
};

export type AdminResourceDeleteResult = {
    deleted: string[];
    blocked: AdminResourceDeleteBlocked[];
};

export async function listAdminResources(query: AdminResourceQuery, signal?: AbortSignal) {
    return http.get<AdminResourcePage>("/admin/resources", { params: compactApiParams(query), signal });
}

export async function getAdminStorageStats(signal?: AbortSignal) {
    const result = await http.get<{ stats: AdminStorageStats }>("/admin/storage/stats", { signal });
    return result.stats;
}

export function deleteAdminResources(resourceIds: string[]) {
    return http.post<AdminResourceDeleteResult>("/admin/resources/delete", { resourceIds });
}

export type AdminS3MigrationTarget = {
    storageLocationId: string;
    provider: "s3";
    region: string;
    testedAt?: string | null;
};

export type AdminS3MigrationTotals = {
    objectCount: number;
    readyResourceCount: number;
    bytes: number;
};

export type AdminS3MigrationReason =
    | "already_target"
    | "source_not_ready"
    | "source_key_missing"
    | "source_local"
    | "source_not_s3"
    | "source_personal_storage"
    | "source_ownership_unknown"
    | "no_ready_resources"
    | "resource_not_ready"
    | "export_pinned"
    | "deletion_pending"
    | "thumbnail_busy"
    | "playback_busy"
    | "object_not_found"
    | "confirmation_required"
    | "target_changed"
    | "source_changed"
    | "source_busy"
    | "target_object_conflict"
    | string;

export type AdminS3MigrationVerification = "sha256_match" | "size_only" | "size_only_confirmed" | "size_mismatch" | "hash_mismatch" | "not_found" | "forbidden" | "timeout" | "unavailable" | "skipped";

export type AdminS3MigrationObject = {
    objectId: string;
    provider: string;
    storageSettingId?: string;
    kind?: string;
    mimeType?: string;
    size: number;
    resourceCount: number;
    eligible: boolean;
    reason?: AdminS3MigrationReason;
    message?: string;
};

export type AdminS3MigrationScanPage = {
    target: AdminS3MigrationTarget;
    items: AdminS3MigrationObject[];
    nextCursor?: string;
    hasMore: boolean;
    totals: AdminS3MigrationTotals;
};

export type AdminS3MigrationVerifyRequest = {
    cursor?: string;
    limit?: number;
    targetStorageLocationId?: string;
};

export type AdminS3MigrationVerifyItem = AdminS3MigrationObject & {
    verification: AdminS3MigrationVerification;
    readable: boolean;
    sizeMatched: boolean;
    contentVerified: boolean;
    requiresConfirmation: boolean;
    detail?: string;
};

export type AdminS3MigrationVerifyCounts = {
    contentVerified: number;
    sizeOnly: number;
    failed: number;
    skipped: number;
};

export type AdminS3MigrationVerifyPage = {
    target: AdminS3MigrationTarget;
    items: AdminS3MigrationVerifyItem[];
    nextCursor?: string;
    hasMore: boolean;
    needsConfirmation: string[];
    counts: AdminS3MigrationVerifyCounts;
};

export type AdminS3MigrationSwitchRequest = {
    targetStorageLocationId: string;
    objectIds: string[];
    confirmSizeOnly: boolean;
};

export type AdminS3MigrationSwitchItem = {
    objectId: string;
    size?: number;
    resourceCount?: number;
    targetObjectId?: string;
    resourceIds?: string[];
    verification?: AdminS3MigrationVerification | string;
    reason?: AdminS3MigrationReason;
    message?: string;
};

export type AdminS3MigrationSwitchResult = {
    target: AdminS3MigrationTarget;
    switched: AdminS3MigrationSwitchItem[];
    skipped: AdminS3MigrationSwitchItem[];
    needsConfirmation: string[];
    targetChanged: boolean;
};

export function listAdminS3MigrationCandidates(params: { cursor?: string; limit?: number } = {}, signal?: AbortSignal) {
    return http.get<AdminS3MigrationScanPage>("/admin/storage/s3-migration/candidates", {
        params: compactApiParams(params),
        signal,
    });
}

export function verifyAdminS3Migration(req: AdminS3MigrationVerifyRequest, signal?: AbortSignal) {
    return http.post<AdminS3MigrationVerifyPage>("/admin/storage/s3-migration/verify", req, { signal });
}

export function switchAdminS3Migration(req: AdminS3MigrationSwitchRequest, signal?: AbortSignal) {
    return http.post<AdminS3MigrationSwitchResult>("/admin/storage/s3-migration/switch", req, { signal });
}

export function adminResourceFileUrl(id: string, download = false) {
    const base = String(apiBaseURL).replace(/\/+$/, "");
    return `${base}/admin/resources/${encodeURIComponent(id)}/file${download ? "?download=1" : ""}`;
}

export async function downloadAdminResource(resource: AdminStorageResource) {
    const response = await fetch(adminResourceFileUrl(resource.id, true), { credentials: "include" });
    if (!response.ok) {
        let message = "下载资源失败";
        try {
            const body = (await response.json()) as { msg?: string };
            if (body.msg) message = body.msg;
        } catch {
            // 文件接口失败时不保证返回 JSON。
        }
        throw new Error(message);
    }
    return response.blob();
}
