import { http } from "@/services/api/request";
import type { LocalUser } from "@/services/api/auth";
import type { CreditAccount, CreditLedgerEntry } from "@/services/api/wallet";
import type { RuntimeResourcePolicy } from "@/services/api/admin-runtime-policy";
import type { AccountFileStorageUsage } from "@/services/api/resources";

export type AdminUser = LocalUser & {
    availableMicrocredits: number;
    reservedMicrocredits: number;
    imageAvailableMicrocredits?: number;
    imageReservedMicrocredits?: number;
    videoAvailableMicrocredits?: number;
    videoReservedMicrocredits?: number;
    /** 仅用户列表返回：累计充值到账积分与累计已结算消耗。 */
    rechargedMicrocredits?: number;
    consumedMicrocredits?: number;
};

export type AdminAuditEvent = {
    id: string;
    actorUserId: string;
    action: string;
    targetType: string;
    targetId: string;
    summary: string;
    metadataJson?: string;
    createdAt: string;
};

export type AdminUserDetail = {
    user: LocalUser;
    account: {
        userId: string;
        availableMicrocredits: number;
        reservedMicrocredits: number;
        imageAvailableMicrocredits?: number;
        imageReservedMicrocredits?: number;
        videoAvailableMicrocredits?: number;
        videoReservedMicrocredits?: number;
        version: number;
    };
    counts: { ledgerEntries: number; tasks: number; apiCalls: number; auditEvents: number; rechargeMicrocredits: number; checkinMicrocredits: number };
    storageUsage: {
        assetCount: number;
        assetBytes: number;
        canvasCount: number;
        canvasBytes: number;
        taskCount: number;
        taskBytes: number;
        apiCallCount: number;
        agentBytes: number;
        agentLimitBytes: number;
        mcpBytes: number;
        mcpLimitBytes: number;
    };
    storedFileBytes: number;
    dailyUploadBytes: number;
    quota: RuntimeResourcePolicy;
    /** 包含已购扩容的有效容量与超额状态。 */
    storageCapacity: AccountFileStorageUsage;
};

export type AdminUserTask = {
    id: string;
    type: string;
    status: "queued" | "running" | "succeeded" | "failed" | "cancelled";
    stage: string;
    progress: number;
    model?: string;
    providerRequestId?: string;
    createdAt: string;
};

export type AdminReferenceData = {
    users: Array<{ id: string; username: string; displayName: string }>;
    channels: Array<{ id: string; name: string; enabled: boolean; models: string[]; modelCategories?: string[]; modelDisplayNames?: string[] }>;
};

export type AdminListParams = { keyword?: string; status?: string; role?: string; group?: string; page?: number; pageSize?: number };

export function listAdminUsers(params: AdminListParams = {}) {
    return http.get<{ users: AdminUser[]; total: number; page: number; pageSize: number }>("/admin/users", { params });
}

export function createAdminUser(input: { username: string; displayName: string; email?: string; password: string; role: LocalUser["role"]; status: LocalUser["status"]; userGroup?: string }) {
    return http.post<{ user: AdminUser }>("/admin/users", input);
}

export function getAdminReferences() {
    return http.get<AdminReferenceData>("/admin/references");
}

export function getAdminUserDetail(id: string) {
    return http.get<AdminUserDetail>(`/admin/users/${encodeURIComponent(id)}/detail`);
}

export function clearAdminUserAgentHistory(id: string) {
    return http.delete<{ freedBytes: number }>(`/admin/users/${encodeURIComponent(id)}/agent-history`);
}

export function listAdminUserLedger(id: string, params: { page?: number; pageSize?: number; type?: string } = {}) {
    return http.get<{ entries: CreditLedgerEntry[]; total: number; page: number; pageSize: number }>(`/admin/users/${encodeURIComponent(id)}/ledger`, { params });
}

export function listAdminUserTasks(id: string, params: { page?: number; pageSize?: number } = {}) {
    return http.get<{ tasks: AdminUserTask[]; total: number; page: number; pageSize: number }>(`/admin/users/${encodeURIComponent(id)}/tasks`, { params });
}

export function listAdminUserAuditEvents(id: string, params: { page?: number; pageSize?: number } = {}) {
    return http.get<{ events: AdminAuditEvent[]; total: number; page: number; pageSize: number }>(`/admin/users/${encodeURIComponent(id)}/audit-events`, { params });
}

export function updateAdminUser(id: string, input: Partial<Pick<LocalUser, "displayName" | "email" | "role" | "status" | "isPromoter" | "userGroup">> & { password?: string }) {
    return http.patch<{ user: LocalUser }>(`/admin/users/${encodeURIComponent(id)}`, input);
}

export function deleteAdminUser(id: string) {
    return http.delete<{ ok: boolean }>(`/admin/users/${encodeURIComponent(id)}`);
}

export function bulkDisableAdminUsers(userIds: string[]) {
    return http.post<{ users: LocalUser[]; disabledCount: number }>("/admin/users/bulk-disable", { userIds });
}

export function adjustAdminUserCredits(userId: string, input: { amountMicrocredits: number; note: string }) {
    return http.post<{ account: CreditAccount }>(`/admin/users/${encodeURIComponent(userId)}/credits/adjust`, input);
}
