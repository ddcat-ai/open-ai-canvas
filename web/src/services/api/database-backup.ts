import { apiBaseURL, http } from "./request";
import type { OSSProvider, S3Preset } from "@/lib/oss-settings";

export type BackupSchedule = { kind: "daily" | "weekly" | "interval"; time: string; weekday: number; intervalHours: number; timezone: string };
export type BackupStorage = {
    mode: "local" | "platform" | "independent";
    independent: { provider: OSSProvider; endpoint: string; region: string; bucket: string; pathPrefix: string; accessKeyId: string; hasAccessKeySecret: boolean; s3Preset: S3Preset; pathStyle: boolean; hasSessionToken: boolean };
};
export type BackupStorageDraft = Omit<BackupStorage, "independent"> & { independent: BackupStorage["independent"] & { accessKeySecret?: string; sessionToken?: string } };
export type DatabaseBackupSetting = { enabled: boolean; schedule: BackupSchedule; storage: BackupStorage; localKeepCount: number; remoteKeepCount: number; maxRateMiB: number; timeoutMinutes: number; revision: string };
export type DatabaseBackupDraft = Omit<DatabaseBackupSetting, "storage"> & { storage: BackupStorageDraft };
export type BackupKeyStatus = { configured: boolean; fingerprint: string; exported: boolean };
export type DatabaseBackupSettings = { setting: DatabaseBackupSetting; capability: { databaseType: string; available: boolean; message: string }; key: BackupKeyStatus; nextRunAt: string | null };
export type DatabaseBackupStatus = "queued" | "exporting" | "uploading" | "succeeded" | "failed" | "cancelled" | "interrupted";
export type DatabaseBackupRecord = {
    id: string;
    status: DatabaseBackupStatus;
    trigger: "manual" | "scheduled";
    databaseType: string;
    filename: string;
    size: number;
    sha256: string;
    createdAt: string;
    startedAt?: string;
    finishedAt?: string;
    error?: string;
    cleanupError?: string;
    localAvailable: boolean;
    remoteAvailable: boolean;
    storageLabel: string;
    keyFingerprint: string;
};

export const getDatabaseBackupSettings = (signal?: AbortSignal) => http.get<DatabaseBackupSettings>("/admin/settings/database-backup", { signal });
export const updateDatabaseBackupSettings = (setting: DatabaseBackupDraft) => http.patch<DatabaseBackupSettings>("/admin/settings/database-backup", setting);
export const testDatabaseBackupStorage = (storage: BackupStorageDraft) => http.post<{ ok: boolean }>("/admin/settings/database-backup/test-storage", { storage });
export const generateDatabaseBackupKey = () => http.post<{ key: BackupKeyStatus }>("/admin/database-backups/key");
export const startDatabaseBackup = () => http.post<{ backup: DatabaseBackupRecord }>("/admin/database-backups");
export const listDatabaseBackups = (signal?: AbortSignal) => http.get<{ items: DatabaseBackupRecord[]; nextRunAt: string | null }>("/admin/database-backups", { params: { limit: 30 }, signal });
export const cancelDatabaseBackup = (id: string) => http.post<{ backup: DatabaseBackupRecord }>(`/admin/database-backups/${encodeURIComponent(id)}/cancel`);

export async function downloadDatabaseBackupKey() {
    const response = await http.raw<Blob>({ method: "get", url: "/admin/database-backups/key/download", responseType: "blob" });
    return response.data;
}

/** Let the browser stream large attachments to disk; authentication stays in the session cookie. */
export function databaseBackupDownloadURL(id: string) {
    return `${apiBaseURL.replace(/\/$/, "")}/admin/database-backups/${encodeURIComponent(id)}/download`;
}
