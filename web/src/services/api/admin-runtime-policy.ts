import { http } from "@/services/api/request";

export type RuntimeResourcePolicy = {
    resourceUploadMB: number;
    generatedFileMB: number;
    dailyUploadMB: number;
    storedFileGB: number;
    structuredDataMB: number;
    agentHistoryMB: number;
    agentHistoryGlobalMB: number;
    taskDataGB: number;
    assetCount: number;
    canvasCount: number;
    taskCount: number;
    apiCallLogCount: number;
    recycleBinRetentionDays?: number;
};

export type RuntimeStoragePolicy = {
    transferTimeoutSeconds: number;
    accessURLTTLSeconds: number;
    providerAccessURLTTLSeconds: number;
    nonSeekableBufferMB: number;
    errorBodyKB: number;
};

export type RuntimeTaskPolicy = {
    workerConcurrency: number;
    channelConcurrency: number;
    activeTaskLimit: number;
    /** 单账号进行中的 Agent 轮次上限，包含排队与等待确认。 */
    agentMaxRunsPerUser: number;
    imageTimeoutMinutes: number;
    textTimeoutMinutes: number;
    audioTimeoutMinutes: number;
    videoTimeoutMinutes: number;
    storyboardTimeoutMinutes: number;
    defaultTimeoutMinutes: number;
    /** 画布 Agent 单步模型调用的输出上限（思考 + 正文 + 工具参数）；0 表示不限制。 */
    agentStepMaxOutputTokens: number;
    /** 画布 Agent 单步模型调用的秒级墙钟；0 表示沿用文本任务超时。 */
    agentStepTimeoutSeconds: number;
    /** 同时进行中的画布 Agent 轮次上限。审批等待不占用名额。 */
    agentMaxSessions: number;
};

export type RuntimeRequestPolicy = {
    taskCreatePerMinute: number;
    resourceUploadPerMinute: number;
    resourceImportPerMinute: number;
    assetWritePerMinute: number;
    canvasWritePerMinute: number;
    registerPerHour: number;
    emailCodePerHour: number;
    loginIPPerTenMinutes: number;
    loginAccountPerTenMinutes: number;
    systemRelayPerMinute: number;
    customRelayPerMinute: number;
    customRelayConcurrency: number;
    customRelayRequestMB: number;
    customRelayResponseMB: number;
    customRelayTimeoutMinutes: number;
    systemRelayRequestMB: number;
    systemRelayResponseMB: number;
    channelCircuitFailureCount: number;
    channelCircuitOpenSeconds: number;
};

export type RuntimePolicySetting = {
    resource: RuntimeResourcePolicy;
    storage: RuntimeStoragePolicy;
    task: RuntimeTaskPolicy;
    request: RuntimeRequestPolicy;
    configured?: boolean;
    updatedBy?: string;
    createdAt?: string;
    updatedAt?: string;
};

export function getAdminRuntimePolicySetting() {
    return http.get<{ setting: RuntimePolicySetting }>("/admin/settings/runtime-policy");
}

export function getAdminSelfUseRuntimePolicy() {
    return http.get<{ setting: RuntimePolicySetting }>("/admin/settings/runtime-policy/self-use");
}

export function updateAdminRuntimePolicySetting(input: Pick<RuntimePolicySetting, "resource" | "storage" | "task" | "request">) {
    return http.put<{ setting: RuntimePolicySetting }>("/admin/settings/runtime-policy", input);
}

export function resetAdminRuntimePolicySetting() {
    return http.delete<{ setting: RuntimePolicySetting }>("/admin/settings/runtime-policy");
}
