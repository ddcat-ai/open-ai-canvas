import { http } from "./request";
import { parseAgentRuntimeList, parseAgentRuntimeView, type AgentRuntimeView } from "@/lib/agent-runtime";

/**
 * Agent 运行时管理台接口。
 *
 * 清单与配置只有这一处来源：后端 `agent_runtime_configs` 表 + 候选清单聚合出的
 * `GET /api/admin/agent-runtimes`。前端不再自带执行 Agent 白名单。
 */

/** 写入单个执行 Agent 的配置；字段缺省 = 本次不提交（后端指针语义）。 */
export type AgentRuntimeConfigPatch = {
    enabled?: boolean;
    channelId?: string;
    defaultModelKey?: string;
    allowedModelKeys?: string[];
};

/** 管理台清单：全部可选执行 Agent（含尚未接入生产路径的候选）。 */
export async function getAdminAgentRuntimes(): Promise<AgentRuntimeView[]> {
    const result = await http.get<unknown>("/admin/agent-runtimes");
    return parseAgentRuntimeList(result);
}

/** 写入单个执行 Agent 的配置；校验失败由后端给可读原因（这里原样抛出）。 */
export async function updateAdminAgentRuntime(key: string, patch: AgentRuntimeConfigPatch): Promise<AgentRuntimeView> {
    const result = await http.patch<{ runtime: unknown }>(`/admin/agent-runtimes/${encodeURIComponent(key)}`, patch);
    return parseAgentRuntimeView(result.runtime);
}

let runtimeListPromise: Promise<AgentRuntimeView[]> | null = null;

/**
 * 共享读取：侧栏与画布面板各挂载一次，共用同一个请求。
 *
 * 后端每次列清单都会探测 CLI 版本，重复请求既慢又吵；这里按会话缓存一次。
 * 读失败就清掉缓存：失败原因会变（未登录 → 登录后；普通用户 → 换管理员账号），
 * 缓存住一次失败会让后面所有读取都拿不到配置。
 */
export function loadAgentRuntimes(): Promise<AgentRuntimeView[]> {
    if (!runtimeListPromise) {
        runtimeListPromise = getAdminAgentRuntimes().catch((error: unknown) => {
            runtimeListPromise = null;
            throw error;
        });
    }
    return runtimeListPromise;
}

/** 管理台保存后清掉缓存：下一次读取拿到最新配置。 */
export function clearAgentRuntimeCache(): void {
    runtimeListPromise = null;
}
