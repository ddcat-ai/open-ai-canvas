import { http } from "@/services/api/request";

export type BridgeConnectionState = "online" | "suspect" | "offline";
export type BridgeExecutionPhase = "queued" | "offered" | "prepared" | "awaiting_local_elevation" | "start_authorized" | "starting" | "submitted" | "running" | "succeeded" | "failed" | "cancelled" | "rejected";
export type BridgeReconcileState = "observed" | "stale" | "reconciling" | "outcome_unknown" | "human_reconciled";
export type BridgeCancelIntent = "not_requested" | "requested" | "confirmed" | "not_supported" | "too_late";

export type BridgeWorkspaceAlias = {
    alias: string;
    allowRead: boolean;
    allowWrite: boolean;
    allowShellCwd: boolean;
};

export type BridgeMCPToolSummary = {
    name: string;
    description?: string;
    inputSchema?: Record<string, unknown>;
    whitelisted: boolean;
    readOnlyHint?: boolean;
};

export type BridgeMCPServerSnapshot = {
    serverId: string;
    alias: string;
    revision: number;
    status: string;
    tools?: BridgeMCPToolSummary[];
};

export type BridgeDeviceRole = "compute" | "rag" | "editor" | "general";

export type BridgeArtifactRef = {
    artifactId: string;
    filename: string;
    mimeType?: string;
    sizeBytes?: number;
    sha256?: string;
    downloadUrl?: string;
    uploadUrl?: string;
    resourceId?: string;
};

export type BridgeArtifact = {
    id: string;
    userId: string;
    sourceDeviceId?: string;
    jobId?: string;
    filename: string;
    mimeType?: string;
    sizeBytes: number;
    sha256?: string;
    resourceId?: string;
    status: "pending_upload" | "ready" | "deleted";
    downloadUrl?: string;
    completedAt?: string;
    createdAt: string;
    updatedAt: string;
};

export type BridgeSessionGrant = {
    id: string;
    userId: string;
    label: string;
    projectId?: string;
    canvasId?: string;
    allowedDeviceIds?: string[];
    allowedRoles?: BridgeDeviceRole[];
    allowedCommands?: string[];
    maxJobs: number;
    usedJobs: number;
    expiresAt: string;
    revokedAt?: string;
    active: boolean;
    createdAt: string;
};

export type BridgeCapabilitySnapshot = {
    protocol: string;
    grantRevision: number;
    manifestDigest: string;
    probe: {
        os: string;
        arch: string;
        numCpu?: number;
        memoryMb?: number;
        freeDiskBytes?: number;
        freeDiskMb?: number;
        gpuName?: string;
        gpuVramMb?: number;
        jianyingDraftsDetected?: boolean;
        jianyingDraftsCount?: number;
        adapters?: string[];
        detectedTools?: Record<string, string>;
        keystoreStatus?: string;
    };
    trustProfile: {
        grantRevision: number;
        expiresAt?: string;
        workspaceRoots?: BridgeWorkspaceAlias[];
        shell: {
            mode: "off" | "workspace_confirm" | "trusted_presets";
            allowedShells?: string[];
            maxTimeoutSec: number;
            maxOutputBytes: number;
            presets?: Array<{ id: string; title: string; description?: string }>;
        };
    };
    mcpServers?: BridgeMCPServerSnapshot[];
    observedAt: string;
};

export type BridgeDevice = {
    id: string;
    name: string;
    roles?: BridgeDeviceRole[];
    tags?: string[];
    description?: string;
    maxConcurrency?: number;
    platform: string;
    arch: string;
    clientVersion: string;
    protocolVersion: string;
    keyThumbprint: string;
    status: "active" | "revoked";
    connectionState: BridgeConnectionState;
    paused: boolean;
    capabilityRevision: number;
    grantRevision: number;
    lastSeenAt?: string;
    revokedAt?: string;
    revokeReason?: string;
    capabilities?: BridgeCapabilitySnapshot;
    createdAt: string;
    updatedAt: string;
};

export type BridgeJob = {
    id: string;
    userId: string;
    operationId: string;
    deviceId: string;
    deviceName?: string;
    command: string;
    summary: string;
    timeoutSec: number;
    executionPhase: BridgeExecutionPhase;
    reconcileState: BridgeReconcileState;
    cancelIntent: BridgeCancelIntent;
    effectState: string;
    elevationReason?: string;
    elevationDetail?: string;
    elevationExpiresAt?: string;
    outputTail?: string;
    outputTruncated: boolean;
    progressPct?: number;
    progressMessage?: string;
    inputArtifacts?: BridgeArtifactRef[];
    outputArtifacts?: BridgeArtifactRef[];
    exitCode?: number;
    errorReason?: string;
    errorMessage?: string;
    arguments?: Record<string, unknown>;
    result?: Record<string, unknown>;
    createdAt: string;
    updatedAt: string;
    completedAt?: string;
};

export type BridgeReleaseArtifact = {
    platform: string;
    arch: string;
    label: string;
    format: string;
    filename: string;
    url: string;
    sizeLabel?: string;
};

export type BridgeReleaseManifest = {
    version: string;
    baseUrl: string;
    installScript: string;
    windowsScript: string;
    checksumsUrl: string;
    downloadReady: boolean;
    unsignedNotice?: string;
    artifacts: BridgeReleaseArtifact[];
};

export type BridgePairingPreview = {
    userCode: string;
    deviceName: string;
    platform: string;
    arch: string;
    clientVersion: string;
    keyThumbprint: string;
    serverInstance: string;
    status: "pending" | "approved" | "denied" | "consumed" | "expired";
    expiresAt: string;
};

export function getBridgeLatestRelease(signal?: AbortSignal) {
    return http.get<BridgeReleaseManifest>("/bridge/releases/latest", { signal });
}

export function listBridgeDevices(signal?: AbortSignal) {
    return http.get<{ devices: BridgeDevice[] }>("/bridge/devices", { signal });
}

export function updateBridgeDevice(id: string, input: { name?: string; paused?: boolean; roles?: BridgeDeviceRole[]; tags?: string[]; description?: string; maxConcurrency?: number }) {
    return http.patch<BridgeDevice>(`/bridge/devices/${encodeURIComponent(id)}`, input);
}

export function listBridgeArtifacts(limit = 40, signal?: AbortSignal) {
    return http.get<{ artifacts: BridgeArtifact[] }>("/bridge/artifacts", { params: { limit }, signal });
}

export function deleteBridgeArtifact(id: string) {
    return http.delete<{ deleted: boolean }>(`/bridge/artifacts/${encodeURIComponent(id)}`);
}

export function listBridgeSessionGrants(signal?: AbortSignal) {
    return http.get<{ grants: BridgeSessionGrant[] }>("/bridge/session-grants", { signal });
}

export function createBridgeSessionGrant(input: { label: string; projectId?: string; canvasId?: string; allowedDeviceIds?: string[]; allowedRoles?: BridgeDeviceRole[]; allowedCommands: string[]; maxJobs?: number; ttlMinutes?: number }) {
    return http.post<BridgeSessionGrant>("/bridge/session-grants", input);
}

export function revokeBridgeSessionGrant(id: string) {
    return http.delete<{ revoked: boolean }>(`/bridge/session-grants/${encodeURIComponent(id)}`);
}

export function revokeBridgeDevice(id: string) {
    return http.delete<{ revoked: boolean }>(`/bridge/devices/${encodeURIComponent(id)}`);
}

export function listBridgeJobs(params?: { deviceId?: string; limit?: number }, signal?: AbortSignal) {
    return http.get<{ jobs: BridgeJob[] }>("/bridge/jobs", { params, signal });
}

export function createBridgeJob(input: { deviceId: string; command: string; arguments: Record<string, unknown>; timeoutSec?: number; summary?: string }) {
    return http.post<BridgeJob>("/bridge/jobs", input);
}

export function cancelBridgeJob(id: string, reason = "user_cancelled") {
    return http.post<BridgeJob>(`/bridge/jobs/${encodeURIComponent(id)}/cancel`, { reason });
}

export function reconcileBridgeJob(id: string, input: { outcome: "succeeded" | "failed" | "cancelled"; note: string }) {
    return http.post<BridgeJob>(`/bridge/jobs/${encodeURIComponent(id)}/reconcile`, input);
}

export function previewBridgePairing(code: string, signal?: AbortSignal) {
    return http.get<BridgePairingPreview>("/bridge/device-authorizations/preview", { params: { code }, signal });
}

export function decideBridgePairing(input: { userCode: string; decision: "approve" | "deny"; deviceName?: string }) {
    return http.post<BridgePairingPreview>("/bridge/device-authorizations/approve", input);
}
