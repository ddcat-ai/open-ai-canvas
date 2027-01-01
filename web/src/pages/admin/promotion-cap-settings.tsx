import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Form, InputNumber, Switch } from "antd";
import { Save } from "lucide-react";
import { useState } from "react";
import { getPromotionCapPolicy, savePromotionCapPolicy } from "@/services/api/promotion";
import { useUserStore } from "@/stores/use-user-store";

export function PromotionCapSettings() {
    const actorId = useUserStore(s => s.user?.id);
    const cache = useQueryClient();
    const { message } = App.useApp();
    const [saving, setSaving] = useState(false);
    const policy = useQuery({ queryKey: ["promotion-cap-policy", actorId, true], queryFn: () => getPromotionCapPolicy(true), enabled: Boolean(actorId), retry: false });
    return <section className="space-y-3 border-b border-border pb-5">
        <h2 className="text-base font-semibold">毛利封顶</h2>
        {policy.error && <Alert showIcon type="error" title={policy.error.message} />}
        {policy.data && <Form key={policy.data.version} layout="inline" className="!gap-y-3" initialValues={{ enabled: policy.data.enabled, percent: policy.data.profitBasisPoints / 100 }} onFinish={async (values: { enabled: boolean; percent: number }) => {
            const profitBasisPoints = Math.round(values.percent * 100);
            if (!Number.isFinite(values.percent) || Math.abs(profitBasisPoints - values.percent * 100) > 0.000001) { message.error("比例最多两位小数"); return; }
            setSaving(true);
            try {
                await savePromotionCapPolicy({ version: policy.data!.version, enabled: values.enabled, profitBasisPoints });
                await cache.invalidateQueries({ queryKey: ["promotion-cap-policy", actorId] });
                await cache.invalidateQueries({ queryKey: ["promotion-notice"] });
                message.success("规则已保存，按后续订单的结算时间生效");
            } catch (error) { message.error(error instanceof Error ? error.message : "保存失败"); }
            finally { setSaving(false); }
        }}>
            <Form.Item name="enabled" label="启用封顶" valuePropName="checked"><Switch disabled={saving} /></Form.Item>
            <Form.Item name="percent" label="最多分出单笔毛利" rules={[{ required: true }]}><InputNumber min={0} max={100} precision={2} suffix="%" className="!w-28" disabled={saving} /></Form.Item>
            <Form.Item><Button htmlType="submit" icon={<Save className="size-4" />} loading={saving}>保存规则</Button></Form.Item>
        </Form>}
        <p className="text-sm text-muted-foreground">返利按实际消费比例计算，超过单笔毛利上限的部分不计入。毛利为实际消费减去上游成本，不含运营费用；缺少成本的订单暂缓核算。</p>
        {policy.data && <p className="text-xs text-muted-foreground">{policy.data.version ? `当前规则 v${policy.data.version} · 生效于 ${new Date(policy.data.startsAt).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" })}（北京时间）` : "尚未启用，原有订单按消费比例计算。"} 修改规则不追溯历史订单。</p>}
    </section>;
}
