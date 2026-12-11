import { compactApiParams, http } from "./request";

export type EmailLogPurpose = "registration" | "password_reset" | "verification" | "profile_email" | "email_changed" | "test" | "consumption_report" | "admin_broadcast";
export type EmailLogStatus = "sent" | "failed" | "skipped" | "unknown";

export type EmailLog = {
    id: string;
    userId: string;
    purpose: EmailLogPurpose;
    recipient: string;
    subject: string;
    status: EmailLogStatus;
    stage: string;
    reason: string;
    smtpHost: string;
    durationMs: number;
    createdAt: string;
};

export type EmailLogParams = {
    keyword?: string;
    purpose?: string;
    status?: string;
    from?: string;
    to?: string;
    page?: number;
    pageSize?: number;
};

export type EmailLogPage = { logs: EmailLog[]; total: number; page: number; pageSize: number; last24h: Partial<Record<EmailLogStatus, number>> };

export function listAdminEmailLogs(params: EmailLogParams, signal?: AbortSignal) {
    return http.get<EmailLogPage>("/admin/email-logs", { params: compactApiParams(params), signal });
}

export function sendAdminTestEmail(recipient: string) {
    return http.post<{ sent: boolean }>("/admin/settings/email/test", { recipient });
}

export type EmailBatchMode = "all" | "emails" | "users";
export type EmailBatchStatus = "pending" | "sending" | "sent" | "failed" | "unknown";
export type EmailBatchDraft = { mode: EmailBatchMode; emails?: string; userIds?: string[]; subject: string; content: string; idempotencyKey: string };
export type EmailBatchSummary = {
    id: string;
    actorId: string;
    mode: EmailBatchMode;
    subject: string;
    content: string;
    skipped: number;
    createdAt: string;
    completedAt?: string | null;
    counts: Record<EmailBatchStatus, number>;
    total: number;
};
export type EmailBatchRecipient = { id: string; batchId: string; userId: string; email: string; status: EmailBatchStatus; reason: string; startedAt?: string | null; completedAt?: string | null };
export type EmailBatchPage = { batches: EmailBatchSummary[]; total: number; page: number; pageSize: number };
export type EmailBatchDetail = { batch: EmailBatchSummary; recipients: EmailBatchRecipient[]; total: number; page: number; pageSize: number };

export const createAdminEmailBatch = (input: EmailBatchDraft) => http.post<EmailBatchSummary>("/admin/email-batches", input);
export const listAdminEmailBatches = (page: number, signal?: AbortSignal) => http.get<EmailBatchPage>("/admin/email-batches", { params: { page, pageSize: 20 }, signal });
export const getAdminEmailBatch = (id: string, page: number, signal?: AbortSignal) => http.get<EmailBatchDetail>(`/admin/email-batches/${encodeURIComponent(id)}`, { params: { page, pageSize: 20 }, signal });

export type NotificationSettings = { consumptionReportEnabled: boolean; emailAvailable: boolean; email: string };

export function getNotificationSettings(signal?: AbortSignal) {
    return http.get<{ settings: NotificationSettings }>("/auth/notification-settings", { signal });
}

export function updateNotificationSettings(input: { consumptionReportEnabled: boolean }) {
    return http.put<{ settings: NotificationSettings }>("/auth/notification-settings", input);
}
