import { useEffect, useMemo, useState } from "react";
import { AlertTriangle, Terminal } from "lucide-react";

import { agentRuntimeStatusMeta, type AgentRuntimeView } from "@/lib/agent-runtime";
import type { AgentRuntimeConfigPatch } from "@/services/api/agent-runtime";
import { AdminStatusBadge } from "./admin-ui";
import { Checkbox, Select, Switch } from "../ui/controls";

/** 管理台可选的受管渠道（渠道 id + 展示名 + 该渠道的模型 key）。 */
export type AgentRuntimeChannelOption = { id: string; name: string; models: string[] };

/**
 * 清单行的栅格：窄屏只留「执行体 + 状态 + 启用」，宽屏才铺开「还差什么 / 绑定渠道」。
 * 表头与数据行用同一份栅格，两边永远对齐。
 */
export const AGENT_RUNTIME_ROW_GRID = "grid grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-x-3 gap-y-1 md:grid-cols-[minmax(0,0.9fr)_92px_minmax(0,2.2fr)_120px_92px]";

/**
 * 一个执行 Agent 的状态：一行说清，不再用一排徽章。
 *
 * 旧版的问题是同一个事实说了两遍（「未配置模型」+「尚未配置」），
 * 且每条都是同权重的胶囊，管理员扫不出「现在该做什么」。
 * 现在只留一个状态标记，原因按条目拆开，管理员一眼能数出缺几项。
 */
export function runtimeState(runtime: AgentRuntimeView): { label: string; tone: "success" | "warning" | "neutral" | "info"; blockers: string[]; next: string } {
    const meta = agentRuntimeStatusMeta(runtime.status);
    const reason = runtime.reason
        .replace(/^尚未配置（/, "")
        .replace(/）$/, "")
        .replace(/^配置齐备，可以执行$/, "");
    const blockers = reason
        ? reason
              .split("；")
              .map((item) => item.trim())
              .filter(Boolean)
        : [];
    switch (runtime.status) {
        case "available":
            return { label: meta.label, tone: "success", blockers, next: "" };
        case "disabled":
            return { label: meta.label, tone: "neutral", blockers, next: "打开后画布才能选它" };
        case "cli_missing":
            return { label: meta.label, tone: "warning", blockers, next: `装上 ${runtime.cliCommand || "对应命令"} 才能用` };
        case "version_unsupported":
            return { label: meta.label, tone: "warning", blockers, next: `升级到 ${runtime.minVersion || "要求的版本"} 即可` };
        case "not_integrated":
            return { label: meta.label, tone: "warning", blockers, next: "候选执行体：画布里选不到" };
        default:
            return { label: meta.label, tone: "neutral", blockers, next: runtime.channelId ? "补上默认模型就能用" : "先绑定渠道，再选默认模型" };
    }
}

/** 还差什么：去掉「未启用」（右边就有开关），剩下的按条目给管理员数。 */
function pendingItems(runtime: AgentRuntimeView): string[] {
    return runtimeState(runtime).blockers.filter((item) => item !== "未启用");
}

/**
 * 清单行：一个执行 Agent 一行。
 *
 * 页面不滚、设置不摊在页面上——这一行只负责「扫得完」，点它才进抽屉看设置。
 */
export function AgentRuntimeRow({
    runtime,
    channels,
    saving,
    onOpen,
    onSave,
}: {
    runtime: AgentRuntimeView;
    channels: AgentRuntimeChannelOption[];
    saving: boolean;
    onOpen: () => void;
    onSave: (key: string, patch: AgentRuntimeConfigPatch) => Promise<void>;
}) {
    const [enabled, setEnabled] = useState(runtime.enabled);
    const [error, setError] = useState("");

    useEffect(() => {
        setEnabled(runtime.enabled);
        setError("");
    }, [runtime]);

    const state = runtimeState(runtime);
    const pending = pendingItems(runtime);
    const channel = channels.find((item) => item.id === runtime.channelId);

    const toggle = async (next: boolean) => {
        setError("");
        setEnabled(next);
        try {
            await onSave(runtime.key, { enabled: next });
        } catch (cause) {
            setEnabled(!next);
            setError(cause instanceof Error ? cause.message : "保存 Agent 运行时配置失败");
        }
    };

    return (
        <div className={`${AGENT_RUNTIME_ROW_GRID} border-b py-2.5`} style={{ borderColor: "var(--admin-divider)" }}>
            <button type="button" onClick={onOpen} className="flex min-w-0 items-center gap-2.5 text-left">
                <span className="flex size-6 shrink-0 items-center justify-center rounded" style={{ background: "var(--admin-surface-2)", color: "var(--admin-text-secondary)" }}>
                    <Terminal className="size-3.5" aria-hidden="true" />
                </span>
                <span className="flex min-w-0 flex-col">
                    <span className="truncate font-semibold" style={{ color: "var(--admin-text)" }}>
                        {runtime.displayName}
                    </span>
                    <span className="truncate text-xs" style={{ color: "var(--admin-text-muted)" }}>
                        {runtime.type === "builtin" ? "内置执行体" : "适配 CLI"} · {runtime.integration === "ready" ? "已接入生产路径" : "候选，适配器尚未接入"}
                    </span>
                </span>
            </button>
            <div className="flex justify-start">
                <AdminStatusBadge label={state.label} tone={state.tone} />
            </div>
            <div className="hidden min-w-0 md:block" title={pending.join("、")}>
                <span className="block truncate text-xs" style={{ color: pending.length ? "var(--admin-text-secondary)" : "var(--admin-text-muted)" }}>
                    {pending.length ? `${pending.length} 项待补：${pending.join("、")}` : "配置齐备"}
                </span>
            </div>
            <div className="hidden min-w-0 md:block">
                <span className="block truncate text-xs" style={{ color: "var(--admin-text-muted)" }}>
                    {channel ? channel.name : "未绑定"}
                </span>
            </div>
            <div className="flex items-center justify-end gap-2" onClick={(event) => event.stopPropagation()}>
                {error ? (
                    <span className="max-w-32 truncate text-xs" style={{ color: "var(--admin-status-error)" }} title={error}>
                        {error}
                    </span>
                ) : null}
                <Switch checked={enabled} loading={saving} onChange={(checked) => void toggle(checked)} aria-label={`启用执行 Agent ${runtime.displayName}`} />
            </div>
        </div>
    );
}

/**
 * 抽屉内容：选中的那一个执行体的设置。
 *
 * 渠道 / 模型 / 允许范围这些设置**只在这里出现一次**，不再给每个执行体都摆一份空控件；
 * 内部标识（入口文件 / 适配器 key / CLI 命令与版本）收进「技术详情」。
 * 每次改动即时保存（PATCH）；保存失败把后端的可读原因原样呈现，并把改动退回保存前状态。
 */
export function AgentRuntimeDetail({ runtime, channels, saving, onSave }: { runtime: AgentRuntimeView; channels: AgentRuntimeChannelOption[]; saving: boolean; onSave: (key: string, patch: AgentRuntimeConfigPatch) => Promise<void> }) {
    const [channelId, setChannelId] = useState(runtime.channelId);
    const [defaultModelKey, setDefaultModelKey] = useState(runtime.defaultModelKey);
    const [allowedModelKeys, setAllowedModelKeys] = useState<string[]>(runtime.allowedModelKeys);
    const [error, setError] = useState("");

    useEffect(() => {
        setChannelId(runtime.channelId);
        setDefaultModelKey(runtime.defaultModelKey);
        setAllowedModelKeys(runtime.allowedModelKeys);
        setError("");
    }, [runtime]);

    const state = runtimeState(runtime);
    const channel = useMemo(() => channels.find((item) => item.id === channelId), [channels, channelId]);
    const modelOptions = useMemo(() => (channel?.models ?? []).map((model) => ({ value: model, label: model })), [channel]);
    const channelOptions = useMemo(() => [{ value: "", label: "不绑定渠道" }, ...channels.map((item) => ({ value: item.id, label: item.name }))], [channels]);

    const apply = async (next: { channelId?: string; defaultModelKey?: string; allowedModelKeys?: string[] }, patch: AgentRuntimeConfigPatch) => {
        const previous = { channelId, defaultModelKey, allowedModelKeys };
        setError("");
        if (next.channelId !== undefined) setChannelId(next.channelId);
        if (next.defaultModelKey !== undefined) setDefaultModelKey(next.defaultModelKey);
        if (next.allowedModelKeys !== undefined) setAllowedModelKeys(next.allowedModelKeys);
        try {
            await onSave(runtime.key, patch);
        } catch (cause) {
            setChannelId(previous.channelId);
            setDefaultModelKey(previous.defaultModelKey);
            setAllowedModelKeys(previous.allowedModelKeys);
            setError(cause instanceof Error ? cause.message : "保存 Agent 运行时配置失败");
        }
    };

    const toggleAllowedModel = (model: string, checked: boolean) => {
        const next = checked ? [...new Set([...allowedModelKeys, model])] : allowedModelKeys.filter((item) => item !== model);
        void apply({ allowedModelKeys: next }, { allowedModelKeys: next });
    };

    const hasChannel = Boolean(channelId);
    const technical = [
        runtime.key ? `key: ${runtime.key}` : "",
        runtime.type === "builtin" ? (runtime.entry ? `入口: ${runtime.entry}` : "") : "",
        runtime.cliCommand ? `命令: ${runtime.cliCommand}` : "",
        runtime.minVersion ? `最低版本: ${runtime.minVersion}` : "",
        runtime.detectedVersion ? `实测版本: ${runtime.detectedVersion}` : "",
        runtime.adapterKey ? `适配器: ${runtime.adapterKey}` : "",
        runtime.updatedAt ? `更新于: ${new Date(runtime.updatedAt).toLocaleString("zh-CN")}` : "",
    ].filter(Boolean);

    return (
        <div className="flex flex-col gap-5">
            <div className="flex flex-col gap-1">
                <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-semibold" style={{ color: "var(--admin-text)" }}>
                        {runtime.displayName}
                    </span>
                    <AdminStatusBadge label={state.label} tone={state.tone} />
                </div>
                <p className="text-xs" style={{ color: "var(--admin-text-muted)" }}>
                    {runtime.type === "builtin" ? "内置执行体，随服务部署" : "适配 CLI，由 Dramagon 骨架拉起"}
                    {runtime.integration === "ready" ? " · 已接入生产路径" : " · 候选，适配器尚未接入"}
                </p>
                {runtime.description ? (
                    <p className="text-xs" style={{ color: "var(--admin-text-secondary)" }}>
                        {runtime.description}
                    </p>
                ) : null}
            </div>

            {/* 还差什么：后端给的阻断项拆成条目，管理员一眼能数出缺几项。 */}
            {state.blockers.length ? (
                <ul className="flex flex-col gap-1.5">
                    {state.blockers.map((blocker) => (
                        <li key={blocker} className="flex items-start gap-2 text-xs" style={{ color: "var(--admin-text-secondary)" }}>
                            <span className="mt-1.5 size-1 shrink-0 rounded-full" style={{ background: "var(--admin-text-placeholder)" }} aria-hidden="true" />
                            <span>{blocker}</span>
                        </li>
                    ))}
                </ul>
            ) : null}
            {state.next ? (
                <p className="text-xs" style={{ color: "var(--admin-text-secondary)" }}>
                    下一步：{state.next}
                </p>
            ) : null}

            <div className="grid gap-4 sm:grid-cols-2">
                <label className="flex min-w-0 flex-col gap-1.5">
                    <span className="text-xs" style={{ color: "var(--admin-text-secondary)" }}>
                        绑定渠道
                    </span>
                    <Select
                        value={channelId}
                        options={channelOptions}
                        disabled={saving}
                        ariaLabel={`${runtime.displayName} 的绑定渠道`}
                        onChange={(next) => {
                            // 换渠道等于换模型集合：同一 PATCH 里清掉旧模型，避免留下不属于新渠道的模型。
                            void apply({ channelId: next, defaultModelKey: "", allowedModelKeys: [] }, { channelId: next, defaultModelKey: "", allowedModelKeys: [] });
                        }}
                    />
                </label>
                {hasChannel ? (
                    <label className="flex min-w-0 flex-col gap-1.5">
                        <span className="text-xs" style={{ color: "var(--admin-text-secondary)" }}>
                            默认模型
                        </span>
                        <Select
                            value={defaultModelKey}
                            options={modelOptions}
                            disabled={saving}
                            placeholder="选择默认模型"
                            ariaLabel={`${runtime.displayName} 的默认模型`}
                            onChange={(next) => void apply({ defaultModelKey: next }, { defaultModelKey: next })}
                        />
                    </label>
                ) : null}
            </div>

            {hasChannel ? (
                <fieldset className="flex flex-col gap-2">
                    <legend className="text-xs" style={{ color: "var(--admin-text-secondary)" }}>
                        允许模型范围
                    </legend>
                    {modelOptions.length ? (
                        <div className="flex flex-wrap gap-x-4 gap-y-1">
                            {modelOptions.map((option) => (
                                <Checkbox key={option.value} checked={allowedModelKeys.includes(option.value)} disabled={saving} onChange={(event) => toggleAllowedModel(option.value, event.target.checked)}>
                                    <span className="font-mono text-xs">{option.value}</span>
                                </Checkbox>
                            ))}
                        </div>
                    ) : (
                        <p className="text-xs" style={{ color: "var(--admin-text-muted)" }}>
                            该渠道下没有可选模型。
                        </p>
                    )}
                    <p className="text-xs" style={{ color: "var(--admin-text-muted)" }}>
                        不勾选 = 不额外限制（该渠道全部模型可选）；默认模型必须落在允许范围内。
                    </p>
                </fieldset>
            ) : null}

            {error ? (
                <div className="flex items-start gap-2 text-xs" role="alert" style={{ color: "var(--admin-status-error)" }}>
                    <AlertTriangle className="size-4 shrink-0" aria-hidden="true" />
                    <span>{error}</span>
                </div>
            ) : null}

            {/* 内部标识收进折叠区：管理员扫列表时不需要看入口文件与适配器 key。 */}
            <details className="text-xs" style={{ color: "var(--admin-text-muted)" }}>
                <summary className="cursor-pointer select-none">技术详情</summary>
                <ul className="mt-1.5 flex flex-wrap gap-x-4 gap-y-1 font-mono">
                    {technical.map((item) => (
                        <li key={item}>{item}</li>
                    ))}
                </ul>
            </details>
        </div>
    );
}
