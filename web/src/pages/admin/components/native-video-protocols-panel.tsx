import { Alert, App, Button, Checkbox, Skeleton, Tag } from "antd";
import { RotateCcw, Save, Video } from "lucide-react";
import { useEffect, useMemo, useState } from "react";

import { fetchPluginProviderCatalog } from "@/services/api/plugin-catalog";
import type { ModelProtocolDefinition } from "@/lib/model-protocols";
import { getNativeVideoProtocols, resetNativeVideoProtocols, updateNativeVideoProtocols, type NativeVideoProtocolSetting } from "@/services/api/native-video-protocols";

type ProtocolOption = Pick<ModelProtocolDefinition, "value" | "label" | "vendor">;

function optionsWithSaved(catalog: ProtocolOption[], setting: NativeVideoProtocolSetting | null): ProtocolOption[] {
    const byValue = new Map(catalog.map((item) => [item.value, item]));
    for (const protocol of setting?.protocols || []) {
        if (!byValue.has(protocol)) byValue.set(protocol, { value: protocol, label: protocol, vendor: "已保存配置" });
    }
    for (const protocol of setting?.defaults || []) {
        if (!byValue.has(protocol)) byValue.set(protocol, { value: protocol, label: protocol, vendor: "默认协议" });
    }
    return [...byValue.values()].sort((left, right) => left.label.localeCompare(right.label, "zh-CN"));
}

function sameSelection(left: string[], right: string[]) {
    if (left.length !== right.length) return false;
    const values = new Set(right);
    return left.every((item) => values.has(item));
}

export default function NativeVideoProtocolsPanel() {
    const { message } = App.useApp();
    const [setting, setSetting] = useState<NativeVideoProtocolSetting | null>(null);
    const [catalog, setCatalog] = useState<ModelProtocolDefinition[]>([]);
    const [selected, setSelected] = useState<string[]>([]);
    const [loading, setLoading] = useState(true);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState("");

    const load = async () => {
        setLoading(true);
        setError("");
        const [settingResult, catalogResult] = await Promise.allSettled([getNativeVideoProtocols(), fetchPluginProviderCatalog("admin.system-channel", "text")]);
        if (settingResult.status === "fulfilled") {
            setSetting(settingResult.value);
            setSelected(settingResult.value.protocols);
        } else {
            setError(settingResult.reason instanceof Error ? settingResult.reason.message : "读取原生视频协议失败");
        }
        if (catalogResult.status === "fulfilled") setCatalog(catalogResult.value);
        setLoading(false);
    };

    useEffect(() => {
        void load();
    }, []);

    const options = useMemo(() => optionsWithSaved(catalog, setting), [catalog, setting]);
    const dirty = setting ? !sameSelection(selected, setting.protocols) : selected.length > 0;

    const toggle = (protocol: string, checked: boolean) => {
        setSelected((current) => (checked ? [...new Set([...current, protocol])] : current.filter((item) => item !== protocol)));
    };

    const save = async () => {
        setSaving(true);
        try {
            const next = await updateNativeVideoProtocols(selected);
            setSetting(next);
            setSelected(next.protocols);
            message.success("原生视频协议已保存，下一次视频拆解立即生效");
        } catch (reason) {
            message.error(reason instanceof Error ? reason.message : "保存原生视频协议失败");
        } finally {
            setSaving(false);
        }
    };

    const reset = async () => {
        setSaving(true);
        try {
            const next = await resetNativeVideoProtocols();
            setSetting(next);
            setSelected(next.protocols);
            message.success("已恢复默认原生视频协议");
        } catch (reason) {
            message.error(reason instanceof Error ? reason.message : "恢复默认失败");
        } finally {
            setSaving(false);
        }
    };

    if (loading) {
        return (
            <div className="admin-settings-stack" aria-busy="true">
                <Skeleton active paragraph={{ rows: 8 }} />
            </div>
        );
    }

    return (
        <div className="admin-settings-stack">
            <section className="admin-settings-card">
                <div className="flex flex-wrap items-start justify-between gap-4">
                    <div className="min-w-0">
                        <h2 className="flex items-center gap-2 text-base font-semibold">
                            <Video className="size-4" aria-hidden="true" />
                            原生视频分析协议
                        </h2>
                        <p className="mt-1 text-sm text-foreground/60">只有在这里启用的文本协议，才允许 Agent 把画布视频直接作为原生视频输入发送。模型自身仍必须配置 `maxVideos &gt; 0`。</p>
                    </div>
                    <div className="flex shrink-0 gap-2">
                        <Button icon={<RotateCcw className="size-4" />} disabled={saving} onClick={() => void reset()}>
                            恢复默认
                        </Button>
                        <Button type="primary" icon={<Save className="size-4" />} loading={saving} disabled={!dirty} onClick={() => void save()}>
                            保存
                        </Button>
                    </div>
                </div>

                <Alert className="mt-4" type="warning" showIcon title="只启用确认支持原生视频输入的协议" description="协议白名单只负责放行，不会替上游补齐字段。启用错误的协议可能导致上游拒绝请求；失败时会自动回退到关键帧分析。" />

                {error ? <Alert className="mt-4" type="error" showIcon title={error} /> : null}

                <div className="mt-5 grid gap-2 md:grid-cols-2">
                    {options.map((item) => (
                        <label key={item.value} className="flex cursor-pointer items-start gap-3 rounded-xl border border-border/70 bg-surface px-4 py-3 transition hover:border-border">
                            <Checkbox checked={selected.includes(item.value)} disabled={saving} onChange={(event) => toggle(item.value, event.target.checked)} />
                            <span className="min-w-0">
                                <span className="flex flex-wrap items-center gap-2 text-sm font-medium">
                                    {item.label}
                                    <Tag bordered={false}>{item.value}</Tag>
                                </span>
                                {item.vendor ? <span className="mt-0.5 block text-xs text-foreground/50">{item.vendor}</span> : null}
                            </span>
                        </label>
                    ))}
                </div>

                {options.length === 0 ? <p className="mt-4 text-sm text-foreground/55">没有发现可用的文本协议。请先安装并启用协议插件。</p> : null}

                <div className="mt-4 flex flex-wrap items-center gap-2 text-xs text-foreground/50">
                    <span>已启用 {selected.length} 个协议</span>
                    {setting?.updatedAt ? <span>· 上次保存 {new Date(setting.updatedAt).toLocaleString("zh-CN")}</span> : null}
                </div>
            </section>
        </div>
    );
}
