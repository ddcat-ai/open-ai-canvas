import { App, Button, InputNumber, Switch } from "antd";
import { ChevronDown, ChevronUp, Plus, Save, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";

import { getAdminCustomTopupConfig, updateAdminCustomTopupConfig, type CustomTopupConfig } from "@/services/api/billing-copy";

const EMPTY: CustomTopupConfig = { enabled: false, minCredits: 10, maxCredits: 100000, tiers: [{ minCredits: 0, discountPermille: 1000 }] };

export function CustomTopupPanel() {
    const { message } = App.useApp();
    const [value, setValue] = useState<CustomTopupConfig>(EMPTY);
    const [loading, setLoading] = useState(true);
    const [saving, setSaving] = useState(false);
    const [expanded, setExpanded] = useState(false);

    useEffect(() => {
        let cancelled = false;
        getAdminCustomTopupConfig()
            .then((result) => { if (!cancelled) setValue(result); })
            .catch((error) => { if (!cancelled) message.error(error instanceof Error ? error.message : "读取自定义充值配置失败"); })
            .finally(() => { if (!cancelled) setLoading(false); });
        return () => { cancelled = true; };
    }, [message]);

    const save = async () => {
        setSaving(true);
        try {
            setValue(await updateAdminCustomTopupConfig(value));
            message.success("自定义充值配置已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setSaving(false);
        }
    };

    return (
        <section className="mb-4 rounded-xl border border-foreground/10 bg-background p-4">
            <div className="flex items-start justify-between gap-3">
                <div>
                    <strong className="text-sm">自定义充值</strong>
                    <p className="mt-1 text-xs text-foreground/55">用户输入积分数量，按阶梯折扣计算金额；¥1 = 1 积分，折扣按千分比（1000 = 原价）。</p>
                </div>
                <div className="flex shrink-0 items-center gap-2">
                    <Button icon={expanded ? <ChevronUp className="size-4" /> : <ChevronDown className="size-4" />} onClick={() => setExpanded((current) => !current)}>{expanded ? "收起" : "展开配置"}</Button>
                    <Button type="primary" icon={<Save className="size-4" />} loading={saving || loading} onClick={() => void save()}>保存配置</Button>
                </div>
            </div>
            {expanded ? (
                <div className="mt-3 grid gap-4">
                    <div className="flex flex-wrap items-center gap-4 text-xs">
                        <label className="flex items-center gap-2">启用自定义充值<Switch checked={value.enabled} onChange={(enabled) => setValue((current) => ({ ...current, enabled }))} /></label>
                        <label className="flex items-center gap-2">最低积分<InputNumber min={1} value={value.minCredits} onChange={(minCredits) => setValue((current) => ({ ...current, minCredits: Number(minCredits) || 1 }))} /></label>
                        <label className="flex items-center gap-2">最高积分<InputNumber min={1} value={value.maxCredits} onChange={(maxCredits) => setValue((current) => ({ ...current, maxCredits: Number(maxCredits) || 1 }))} /></label>
                    </div>
                    <div className="grid gap-2">
                        <div className="text-xs text-foreground/60">阶梯折扣（按起始积分从低到高；折扣填百分比，例如 95 表示 95 折）</div>
                        {value.tiers.map((tier, index) => (
                            <div key={index} className="flex items-center gap-2 text-xs">
                                <span className="text-foreground/55">满</span>
                                <InputNumber min={0} value={tier.minCredits} onChange={(minCredits) => setValue((current) => ({ ...current, tiers: current.tiers.map((item, i) => i === index ? { ...item, minCredits: Number(minCredits) || 0 } : item) }))} />
                                <span className="text-foreground/55">积分，折扣</span>
                                <InputNumber min={1} max={100} value={tier.discountPermille / 10} onChange={(discount) => setValue((current) => ({ ...current, tiers: current.tiers.map((item, i) => i === index ? { ...item, discountPermille: Math.round((Number(discount) || 100) * 10) } : item) }))} />
                                <span className="text-foreground/55">%</span>
                                <Button type="text" danger aria-label="删除该阶梯" icon={<Trash2 className="size-3.5" />} onClick={() => setValue((current) => ({ ...current, tiers: current.tiers.filter((_, i) => i !== index) }))} />
                            </div>
                        ))}
                        <Button type="dashed" size="small" icon={<Plus className="size-3.5" />} onClick={() => setValue((current) => ({ ...current, tiers: [...current.tiers, { minCredits: current.tiers.at(-1)?.minCredits ?? 0, discountPermille: 1000 }] }))}>添加阶梯</Button>
                        <p className="text-xs text-foreground/45">示例：满 0 积分 100%、满 500 积分 95%、满 2000 积分 90%。低于最低档的积分按第一档原价。</p>
                    </div>
                </div>
            ) : null}
        </section>
    );
}
