// Agent 运行时（可选执行 Agent）的类型与纯函数。
//
// 与 `services/api/agent-runtime.ts` 分开：这里不 import 任何运行时依赖（axios / i18n /
// 浏览器 API），`node --test` 与 `bun test` 都能直接加载，便于对「执行 Agent 选项来源」
// 与「侧栏三闸判定」做单测。
//
// 数据来源只有一处：管理台清单接口（`GET /api/admin/agent-runtimes`）。前端不再自带
// 一份执行 Agent 白名单——清单里没启用的执行体，用户就选不到。

import { decodeChannelModel } from "./channel-model";

/** 执行体类型：内置执行体（随服务部署）或适配 CLI（依赖 PATH 上的外部命令）。 */
export type AgentRuntimeType = "builtin" | "cli";

/** 接入状态：ready = 已接入生产路径；pending = 候选，适配器尚未接入生产路径。 */
export type AgentRuntimeIntegration = "ready" | "pending";

/** 可用性状态闭集（与后端 `AgentRuntimeStatus` 一致）；每一项都带可读原因。 */
export type AgentRuntimeStatus = "available" | "cli_missing" | "version_unsupported" | "not_integrated" | "model_unconfigured" | "disabled";

/** 管理台一行执行 Agent 的读模型。 */
export type AgentRuntimeView = {
    key: string;
    displayName: string;
    type: AgentRuntimeType;
    integration: AgentRuntimeIntegration;
    /** Node 侧适配器 key；内置执行体为空。 */
    adapterKey?: string;
    /** 内置执行体的入口文件；CLI 型为空。 */
    entry?: string;
    /** 适配 CLI 依赖的命令；内置执行体为空。 */
    cliCommand?: string;
    /** 该 CLI 适配要求的最低版本。 */
    minVersion?: string;
    /** 本次探测到的 CLI 版本。 */
    detectedVersion?: string;
    description?: string;
    /** 是否已有落库配置（false = 尚未配置）。 */
    configured: boolean;
    enabled: boolean;
    channelId: string;
    channelName?: string;
    defaultModelKey: string;
    /** 允许被选到的模型范围；空数组 = 不额外限制。 */
    allowedModelKeys: string[];
    status: AgentRuntimeStatus;
    /** 可读原因（管理台直接展示，不隐藏）。 */
    reason: string;
    updatedAt?: string;
    updatedBy?: string;
};

/** 任务级 runConfig 里与执行 Agent 相关的两个键。 */
export type AgentRuntimeRunConfig = { runtime?: string; agent?: string };

const RUNTIME_TYPES: readonly AgentRuntimeType[] = ["builtin", "cli"];
const RUNTIME_INTEGRATIONS: readonly AgentRuntimeIntegration[] = ["ready", "pending"];
const RUNTIME_STATUSES: readonly AgentRuntimeStatus[] = ["available", "cli_missing", "version_unsupported", "not_integrated", "model_unconfigured", "disabled"];

function invalid(message: string): never {
    throw new Error(message);
}

function optionalString(value: unknown): string | undefined {
    return typeof value === "string" && value.trim() ? value : undefined;
}

/**
 * 解析一行执行 Agent。形状不对就抛可读错误，不把坏数据当成「空清单」静默吞掉。
 */
export function parseAgentRuntimeView(value: unknown): AgentRuntimeView {
    if (!value || typeof value !== "object") invalid("Agent 运行时配置响应格式无效");
    const record = value as Record<string, unknown>;
    const key = typeof record.key === "string" ? record.key.trim() : "";
    if (!key) invalid("Agent 运行时配置缺少标识");
    const type = record.type;
    if (typeof type !== "string" || !RUNTIME_TYPES.includes(type as AgentRuntimeType)) invalid(`Agent 运行时 ${key} 的类型无效`);
    const integration = record.integration;
    if (typeof integration !== "string" || !RUNTIME_INTEGRATIONS.includes(integration as AgentRuntimeIntegration)) invalid(`Agent 运行时 ${key} 的接入状态无效`);
    const status = record.status;
    if (typeof status !== "string" || !RUNTIME_STATUSES.includes(status as AgentRuntimeStatus)) invalid(`Agent 运行时 ${key} 的可用性状态无效`);
    const allowed = record.allowedModelKeys;
    if (allowed !== undefined && !Array.isArray(allowed)) invalid(`Agent 运行时 ${key} 的允许模型范围无效`);
    return {
        key,
        displayName: typeof record.displayName === "string" && record.displayName.trim() ? record.displayName : key,
        type: type as AgentRuntimeType,
        integration: integration as AgentRuntimeIntegration,
        adapterKey: optionalString(record.adapterKey),
        entry: optionalString(record.entry),
        cliCommand: optionalString(record.cliCommand),
        minVersion: optionalString(record.minVersion),
        detectedVersion: optionalString(record.detectedVersion),
        description: optionalString(record.description),
        configured: record.configured === true,
        enabled: record.enabled === true,
        channelId: typeof record.channelId === "string" ? record.channelId : "",
        channelName: optionalString(record.channelName),
        defaultModelKey: typeof record.defaultModelKey === "string" ? record.defaultModelKey : "",
        allowedModelKeys: Array.isArray(allowed) ? allowed.filter((item): item is string => typeof item === "string" && item.trim() !== "") : [],
        status: status as AgentRuntimeStatus,
        reason: typeof record.reason === "string" ? record.reason : "",
        updatedAt: optionalString(record.updatedAt),
        updatedBy: optionalString(record.updatedBy),
    };
}

/** 解析管理台清单；形状不对抛可读错误。 */
export function parseAgentRuntimeList(payload: unknown): AgentRuntimeView[] {
    if (!payload || typeof payload !== "object") invalid("Agent 运行时清单响应格式无效");
    const runtimes = (payload as Record<string, unknown>).runtimes;
    if (!Array.isArray(runtimes)) invalid("Agent 运行时清单响应缺少 runtimes 列表");
    return runtimes.map(parseAgentRuntimeView);
}

/**
 * 可选执行体：管理员已启用、依赖齐备（status=available）、且适配器已接入生产路径。
 * 停用、未安装 CLI、版本不满足、未接入、未配置模型的都不列——用户选不到跑不起来的执行体。
 */
export function selectableAgentRuntimes(runtimes: AgentRuntimeView[]): AgentRuntimeView[] {
    return runtimes.filter((runtime) => runtime.enabled && runtime.integration === "ready" && runtime.status === "available");
}

/** 可用性状态 → 中文标签与色调（管理台直接展示，不隐藏原因）。 */
export function agentRuntimeStatusMeta(status: AgentRuntimeStatus): { label: string; tone: "neutral" | "success" | "warning" | "error" | "info" } {
    switch (status) {
        case "available":
            return { label: "可用", tone: "success" };
        case "cli_missing":
            return { label: "CLI 未安装", tone: "warning" };
        case "version_unsupported":
            return { label: "版本不满足", tone: "warning" };
        case "not_integrated":
            return { label: "适配器未接入", tone: "warning" };
        case "model_unconfigured":
            return { label: "未配置模型", tone: "neutral" };
        case "disabled":
            return { label: "已停用", tone: "neutral" };
        default:
            return { label: status, tone: "neutral" };
    }
}

/**
 * 执行 Agent → 任务级 runConfig。
 *
 * 内置执行体：runtime = 自身 key。
 * 已接入生产路径的 CLI 执行体（integration = "ready"）：runtime = 自身 key ——
 * 服务端注册表里它有**自己的入口**（DSH 执行体是注册表里的第二个 runtime key），
 * 选中即切到那个执行形态，不是「同一个 runtime 换 adapter」那种假切换。
 * 尚未生产化的候选（integration = "pending"）：runtime = 内置宿主 runtime、
 * agent = adapterKey —— 它们还没有自己的入口。
 *
 * 清单里找不到该执行体时返回 undefined：不静默回退到别的执行体。
 */
export function agentRuntimeRunConfig(runtimes: AgentRuntimeView[], key: string): AgentRuntimeRunConfig | undefined {
    const runtime = runtimes.find((item) => item.key === key);
    if (!runtime) return undefined;
    if (runtime.type === "builtin") return { runtime: runtime.key };
    if (runtime.integration === "ready") return { runtime: runtime.key };
    if (!runtime.adapterKey) return undefined;
    const host = runtimes.find((item) => item.type === "builtin");
    if (!host) return undefined;
    return { runtime: host.key, agent: runtime.adapterKey };
}

/**
 * 选中执行 Agent 时使用的默认模型：模型 key + 它所属的渠道。
 *
 * 前端的模型 id 带渠道前缀（`渠道::模型`），配置里的 default_model_key 只是模型 key，
 * 两者要靠 channelId 对上号。
 */
export function agentRuntimeDefaultModel(runtimes: AgentRuntimeView[], key: string): { modelKey: string; channelId: string } {
    const runtime = runtimes.find((item) => item.key === key);
    return { modelKey: runtime?.defaultModelKey ?? "", channelId: runtime?.channelId ?? "" };
}

/**
 * 执行 Agent 是否允许它对应的入口出现。
 *
 * - 配置读不到（普通用户没有管理台权限）或清单里没有这一项 → 放行，退回今天的行为；
 * - 尚未配置（没有配置行）→ 放行，平台默认链路仍然可用；
 * - 已配置但被管理员停用 → 不放行；
 * - 已启用但依赖缺失 / 不可用（CLI 未安装、版本不满足、未接入、未配置模型）→ 不放行。
 */
export function agentRuntimeAllowsEntry(runtimes: AgentRuntimeView[] | undefined | null, agentKey: string): boolean {
    if (!runtimes || runtimes.length === 0) return true;
    const runtime = runtimes.find((item) => item.key === agentKey);
    if (!runtime) return true;
    if (!runtime.configured) return true;
    if (!runtime.enabled) return false;
    return runtime.status === "available";
}

/**
 * 侧栏条目的三闸判定：编译期档位 AND 运行期功能开关 AND 执行 Agent 配置。
 *
 * 三个闸分别取自既有标记：档位常量（vite define 注入的 `__M_*`）、`feature_availability`、
 * Agent 配置表（管理台清单）。不新增第二套开关来源。
 */
export function sidebarEntryVisible(params: { moduleEnabled: boolean; featureEnabled: boolean; agentKey?: string; runtimes?: AgentRuntimeView[] | null }): boolean {
    if (!params.moduleEnabled) return false;
    if (!params.featureEnabled) return false;
    if (!params.agentKey) return true;
    return agentRuntimeAllowsEntry(params.runtimes, params.agentKey);
}

/**
 * 执行 Agent 的模型范围：绑定渠道 + 允许的模型 key 集合。
 *
 * 语义与后端一致（`agent_runtime_configs`）：允许集合为空 = 该渠道的模型都可选。
 * 该执行 Agent 没有配置行时返回 undefined —— 未配置不施加范围限制。
 */
export type AgentRuntimeModelScope = {
    channelId: string;
    allowedModelKeys: string[];
};

export function agentRuntimeModelScope(runtimes: AgentRuntimeView[], key: string): AgentRuntimeModelScope | undefined {
    const runtime = runtimes.find((item) => item.key === key);
    if (!runtime) return undefined;
    if (!runtime.configured) return undefined;
    return { channelId: runtime.channelId, allowedModelKeys: [...(runtime.allowedModelKeys ?? [])] };
}

/**
 * 按执行 Agent 的模型范围过滤模型选项。
 *
 * 选项值是 `渠道::模型` 编码（与配置目录同形，见 lib/channel-model.ts）：
 *   - 范围里有渠道 → 只保留该渠道的模型；
 *   - 范围里有允许集合 → 再按模型 key 收窄；
 *   - 范围里的渠道为空（配置了但没绑渠道）→ 一个模型都不给。
 * 没有范围（未选执行 Agent，或该执行 Agent 未配置）→ 原样返回。
 */
export function filterModelOptionsByAgentScope(options: string[], scope?: AgentRuntimeModelScope | null): string[] {
    if (!scope) return options;
    if (!scope.channelId) return [];
    const allowed = new Set(scope.allowedModelKeys ?? []);
    return options.filter((option) => {
        const decoded = decodeChannelModel(option);
        if (!decoded || decoded.channelId !== scope.channelId) return false;
        if (allowed.size > 0 && !allowed.has(decoded.model)) return false;
        return true;
    });
}
