import { useCallback, useEffect, useState } from "react";
import { App, Button } from "antd";
import { AlertTriangle, RefreshCw } from "lucide-react";

import { type AgentRuntimeView } from "@/lib/agent-runtime";
import { refreshFeatureAvailability } from "@/lib/user-session";
import { clearAgentRuntimeCache, getAdminAgentRuntimes, updateAdminAgentRuntime, type AgentRuntimeConfigPatch } from "@/services/api/agent-runtime";
import { listAdminChannels } from "@/services/api/auth";
import { AdminPageFrame } from "./components/admin-shell";
import { AGENT_RUNTIME_ROW_GRID, AgentRuntimeDetail, AgentRuntimeRow, type AgentRuntimeChannelOption } from "./components/agent-runtime-card";
import { AdminDrawer } from "./ui/overlays";

/**
 * Agent 运行时管理台（/admin/agent-runtimes）。
 *
 * 版式与管理台其它页同源（参考「渠道与模型」页：左列表 + 右详情）：
 *   - 一屏放得下：每个执行体一行（名称 + 状态 + 还差什么 + 绑定渠道 + 启用开关）；
 *   - 设置不进页面——点行从右侧滑出抽屉（窄屏从底部升起），页面本身不滚、不动；
 *   - 还没绑渠道时不摆模型控件；内部标识收进「技术详情」。
 *
 * 配置即时保存并回显；非法选择（模型不属于该渠道、默认模型不在允许范围内）由后端拒绝，
 * 这里把它的可读原因原样呈现，不静默改写管理员的选择。
 */
export default function AgentRuntimesPage() {
    const { message } = App.useApp();
    const [runtimes, setRuntimes] = useState<AgentRuntimeView[]>([]);
    const [channels, setChannels] = useState<AgentRuntimeChannelOption[]>([]);
    const [loading, setLoading] = useState(true);
    const [refreshing, setRefreshing] = useState(false);
    const [loadError, setLoadError] = useState("");
    const [savingKey, setSavingKey] = useState("");
    const [openKey, setOpenKey] = useState("");

    const load = useCallback(async (initial = false) => {
        if (initial) setLoading(true);
        else setRefreshing(true);
        setLoadError("");
        try {
            const [runtimeList, firstChannelPage] = await Promise.all([getAdminAgentRuntimes(), listAdminChannels({ page: 1, pageSize: 100 })]);
            const remainingPages = await Promise.all(Array.from({ length: Math.max(0, Math.ceil(firstChannelPage.total / firstChannelPage.pageSize) - 1) }, (_, index) => listAdminChannels({ page: index + 2, pageSize: firstChannelPage.pageSize })));
            const allChannels = [firstChannelPage, ...remainingPages].flatMap((result) => result.channels);
            setRuntimes(runtimeList);
            setChannels(allChannels.map((channel) => ({ id: channel.id, name: channel.name, models: channel.models ?? [] })));
        } catch (cause) {
            setLoadError(cause instanceof Error ? cause.message : "读取 Agent 运行时清单失败");
        } finally {
            setLoading(false);
            setRefreshing(false);
        }
    }, []);

    useEffect(() => {
        void load(true);
    }, [load]);

    const save = async (key: string, patch: AgentRuntimeConfigPatch) => {
        setSavingKey(key);
        try {
            const updated = await updateAdminAgentRuntime(key, patch);
            // 画布面板与侧栏读的是同一份配置：保存后清缓存，下一次读取拿到最新值。
            clearAgentRuntimeCache();
            setRuntimes((current) => current.map((item) => (item.key === key ? updated : item)));
            // Agent 入口的显隐是这份配置的投影（widgets["agent-launcher"]）：保存后把投影刷回 store，
            // 停掉能跑的执行体时挂件当场收起，不用等下一次进工作台。刷新失败只记日志：配置本身已经保存。
            void refreshFeatureAvailability().catch((error) => console.warn("Agent 入口显隐刷新失败", error));
            message.success(`${updated.displayName} 配置已保存`);
        } finally {
            setSavingKey("");
        }
    };

    const availableCount = runtimes.filter((item) => item.status === "available").length;
    const pendingCount = runtimes.filter((item) => item.status !== "available").length;
    const opened = runtimes.find((item) => item.key === openKey);

    return (
        <AdminPageFrame
            title="Agent 运行时"
            description="画布「执行 Agent」选项由这里配置：启用状态、绑定渠道与模型范围"
            actions={
                <Button icon={<RefreshCw className="size-4" />} loading={refreshing} disabled={loading || savingKey !== ""} onClick={() => void load(false)}>
                    刷新清单
                </Button>
            }
        >
            <div className="flex flex-col gap-3">
                {loadError ? (
                    <div className="flex items-start gap-2 text-xs" role="alert" style={{ color: "var(--admin-status-error)" }}>
                        <AlertTriangle className="size-4 shrink-0" aria-hidden="true" />
                        <span>{loadError}</span>
                    </div>
                ) : null}

                {loading ? (
                    <p className="text-xs" style={{ color: "var(--admin-text-muted)" }}>
                        正在读取 Agent 运行时清单…
                    </p>
                ) : null}

                {!loading && runtimes.length === 0 && !loadError ? (
                    <p className="text-xs" style={{ color: "var(--admin-text-muted)" }}>
                        后端没有返回任何执行 Agent。
                    </p>
                ) : null}

                {runtimes.length > 0 ? (
                    <>
                        <p className="text-xs" style={{ color: "var(--admin-text-secondary)" }}>
                            <span className="font-semibold" style={{ color: "var(--admin-text)" }}>
                                {availableCount}
                            </span>
                            {" / "}
                            {runtimes.length} 个执行 Agent 可用
                            {pendingCount > 0 ? ` · ${pendingCount} 个待处理` : ""}
                        </p>
                        <div className="overflow-hidden" style={{ border: "1px solid var(--admin-border)", borderRadius: "var(--admin-radius-lg)", background: "var(--admin-surface)" }}>
                            <div className={`${AGENT_RUNTIME_ROW_GRID} px-3.5 py-2`} style={{ borderBottom: "1px solid var(--admin-divider)" }}>
                                <span className="text-xs" style={{ color: "var(--admin-text-muted)" }}>
                                    执行体
                                </span>
                                <span className="text-xs" style={{ color: "var(--admin-text-muted)" }}>
                                    状态
                                </span>
                                <span className="hidden text-xs md:block" style={{ color: "var(--admin-text-muted)" }}>
                                    还差什么
                                </span>
                                <span className="hidden text-xs md:block" style={{ color: "var(--admin-text-muted)" }}>
                                    绑定渠道
                                </span>
                                <span className="text-right text-xs" style={{ color: "var(--admin-text-muted)" }}>
                                    启用
                                </span>
                            </div>
                            {runtimes.map((runtime) => (
                                <AgentRuntimeRow key={runtime.key} runtime={runtime} channels={channels} saving={savingKey === runtime.key} onOpen={() => setOpenKey(runtime.key)} onSave={save} />
                            ))}
                        </div>
                    </>
                ) : null}
            </div>

            {/* 设置进抽屉：页面不滚、不动，窄屏从底部升起。 */}
            <AdminDrawer
                open={Boolean(opened)}
                title={opened ? opened.displayName : "执行 Agent"}
                onClose={() => setOpenKey("")}
                extra={
                    <span className="text-xs" style={{ color: "var(--admin-text-muted)" }}>
                        改动即时保存
                    </span>
                }
            >
                {opened ? <AgentRuntimeDetail runtime={opened} channels={channels} saving={savingKey === opened.key} onSave={save} /> : null}
            </AdminDrawer>
        </AdminPageFrame>
    );
}
