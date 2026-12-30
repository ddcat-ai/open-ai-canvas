import { http } from "./request";

export type AgentMemoryStep = { tool: string; action: string; note?: string };

export type AgentMemoryStatus = "pending" | "approved" | "rejected" | "expired" | string;

export type AgentMemory = {
    id: string;
    topic: string;
    category?: string;
    situation: string;
    lesson?: string;
    steps?: AgentMemoryStep[];
    source?: string;
    originRunId?: string;
    evidence?: Array<{ sequence: number; callId?: string; tool: string }>;
    status: AgentMemoryStatus;
    injected: number;
    hits: number;
    lastVerifiedAt?: string;
    createdAt: string;
    updatedAt: string;
};

export type AgentMemoryBundle = {
    version: number;
    kind: string;
    exportedAt: string;
    memories: Array<{
        topic: string;
        category: string;
        situation: string;
        lesson?: string;
        steps?: AgentMemoryStep[];
        source?: string;
        status?: string;
    }>;
};

export const AGENT_MEMORY_CATEGORIES = [
    { key: "storyboard", label: "分镜" },
    { key: "video", label: "视频生成" },
    { key: "image", label: "图像生成" },
    { key: "canvas", label: "画布操作" },
    { key: "asset", label: "资产" },
    { key: "model", label: "模型选择" },
    { key: "workflow", label: "流程顺序" },
    { key: "billing", label: "计费" },
    { key: "other", label: "其他" },
] as const;

export function agentMemoryCategoryLabel(key?: string) {
    return AGENT_MEMORY_CATEGORIES.find((entry) => entry.key === key)?.label || "其他";
}

export function exportAgentMemories() {
    return http.get<AgentMemoryBundle>("/agent/memories/export", { timeout: 30_000 });
}
