import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, InputNumber, Switch } from "antd";
import { useEffect, useState } from "react";
import { formatBeijingTime } from "@/pages/promotion/format";
import { getPromotionCapPolicy, savePromotionCapPolicy } from "@/services/api/promotion";
import { useUserStore } from "@/stores/use-user-store";

export function PromotionCapSettings() {
    const actorId = useUserStore((s) => s.user?.id);
    const cache = useQueryClient();
    const { message } = App.useApp();
    const [enabled, setEnabled] = useState(false);
    const [percent, setPercent] = useState(50);
    const [saving, setSaving] = useState(false);
    const policy = useQuery({
        queryKey: ["promotion-cap-policy", actorId, true],
        queryFn: () => getPromotionCapPolicy(true),
        enabled: Boolean(actorId),
        retry: false,
    });

    useEffect(() => {
        if (!policy.data) return;
        setEnabled(policy.data.enabled);
        setPercent(policy.data.profitBasisPoints / 100);
    }, [policy.data]);

    const dirty = Boolean(
        policy.data && (enabled !== policy.data.enabled || Math.round(percent * 100) !== policy.data.profitBasisPoints),
    );

    async function save() {
        if (!policy.data || saving) return;
        const profitBasisPoints = Math.round(percent * 100);
        if (!Number.isFinite(percent) || Math.abs(profitBasisPoints - percent * 100) > 0.000001) {
            message.error("比例最多两位小数");
            return;
        }
        setSaving(true);
        try {
            await savePromotionCapPolicy({ version: policy.data.version, enabled, profitBasisPoints });
            await Promise.all([
                cache.invalidateQueries({ queryKey: ["promotion-cap-policy", actorId] }),
                cache.invalidateQueries({ queryKey: ["promotion-notice"] }),
            ]);
            message.success("毛利封顶规则已保存，对后续结算订单生效");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setSaving(false);
        }
    }

    if (policy.error) {
        return <Alert showIcon type="error" title={policy.error instanceof Error ? policy.error.message : "读取毛利封顶规则失败"} />;
    }

    return (
        <div className="space-y-4">
            <div className="promo-rate-row">
                <div>
                    <div className="text-sm font-medium">启用单笔毛利封顶</div>
                    <div className="text-xs text-muted-foreground">防止单笔订单返利超过平台毛利上限</div>
                </div>
                <Switch aria-label="启用单笔毛利封顶" checked={enabled} disabled={saving || !policy.data} onChange={setEnabled} />
            </div>

            <div className="promo-rate-row">
                <span className="text-sm text-muted-foreground">最多分出单笔毛利</span>
                <InputNumber
                    aria-label="最多分出单笔毛利"
                    min={0}
                    max={100}
                    step={1}
                    precision={2}
                    suffix="%"
                    className="!w-28"
                    value={percent}
                    disabled={saving || !policy.data}
                    onChange={(v) => setPercent(Number(v ?? 0))}
                />
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border/60 pt-3">
                <span className="text-xs text-muted-foreground">
                    {policy.data?.version
                        ? `规则 v${policy.data.version} · 生效于 ${formatBeijingTime(policy.data.startsAt)}（不追溯旧单）`
                        : "尚未启用，按约定消费比例计算"}
                </span>
                <Button size="small" type="primary" loading={saving} disabled={!dirty} onClick={() => void save()}>
                    保存封顶规则
                </Button>
            </div>
        </div>
    );
}
