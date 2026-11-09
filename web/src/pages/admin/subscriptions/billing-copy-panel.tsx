import { App, Button, Input, Switch } from "antd";
import { Save, ChevronDown, ChevronUp } from "lucide-react";
import { useEffect, useState } from "react";

import { getAdminBillingCopy, updateAdminBillingCopy, type BillingCopy } from "@/services/api/billing-copy";

const EMPTY: BillingCopy = {
    walletTitle: "",
    walletSubtitle: "",
    plansTitle: "",
    plansSubtitle: "",
    topupTitle: "",
    topupSubtitle: "",
    planFeatures: [],
    noteLines: [],
    summarySelected: "",
    summaryOriginal: "",
    summaryDiscount: "",
    summaryCredits: "",
    summaryValidity: "",
    summaryPayable: "",
    payButton: "",
    securityNote: "",
    highlightNote: "",
    footerNotes: [],
    creditsMarketBadgeEnabled: true,
};

function lines(value: string[]) {
    return value.join("\n");
}

function splitLines(value: string) {
    return value.split("\n").map((line) => line.trim()).filter(Boolean);
}

export function BillingCopyPanel() {
    const { message } = App.useApp();
    const [value, setValue] = useState<BillingCopy>(EMPTY);
    const [loading, setLoading] = useState(true);
    const [saving, setSaving] = useState(false);
    const [expanded, setExpanded] = useState(false);

    useEffect(() => {
        let cancelled = false;
        getAdminBillingCopy()
            .then((result) => { if (!cancelled) setValue(result); })
            .catch((error) => { if (!cancelled) message.error(error instanceof Error ? error.message : "读取文案失败"); })
            .finally(() => { if (!cancelled) setLoading(false); });
        return () => { cancelled = true; };
    }, [message]);

    const set = (key: keyof BillingCopy) => (event: { target: { value: string } }) => {
        setValue((current) => ({ ...current, [key]: event.target.value }));
    };

    const save = async () => {
        setSaving(true);
        try {
            const saved = await updateAdminBillingCopy(value);
            setValue(saved);
            message.success("文案已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setSaving(false);
        }
    };

    return (
        <section className="mb-4 rounded-xl border border-foreground/10 bg-background p-4">
            <div className="mb-3 flex items-start justify-between gap-3">
                <div>
                    <strong className="text-sm">积分中心文案</strong>
                    <p className="mt-1 text-xs text-foreground/55">订阅套餐、充值与结算面板的展示字样；留空使用默认文案。</p>
                </div>
                <div className="flex shrink-0 items-center gap-2">
                    <Button icon={expanded ? <ChevronUp className="size-4" /> : <ChevronDown className="size-4" />} onClick={() => setExpanded((current) => !current)}>{expanded ? "收起" : "展开编辑"}</Button>
                    <Button type="primary" icon={<Save className="size-4" />} loading={saving || loading} onClick={() => void save()}>保存文案</Button>
                </div>
            </div>
            {expanded ? (
            <>
            <div className="grid gap-3 md:grid-cols-2">
                <label className="grid gap-1 text-xs">钱包标题<Input value={value.walletTitle} onChange={set("walletTitle")} maxLength={40} /></label>
                <label className="grid gap-1 text-xs">钱包副标题<Input value={value.walletSubtitle} onChange={set("walletSubtitle")} maxLength={120} /></label>
                <label className="grid gap-1 text-xs">订阅页标题<Input value={value.plansTitle} onChange={set("plansTitle")} maxLength={40} /></label>
                <label className="grid gap-1 text-xs">订阅页副标题<Input value={value.plansSubtitle} onChange={set("plansSubtitle")} maxLength={160} /></label>
                <label className="grid gap-1 text-xs">充值页标题<Input value={value.topupTitle} onChange={set("topupTitle")} maxLength={40} /></label>
                <label className="grid gap-1 text-xs">充值页副标题<Input value={value.topupSubtitle} onChange={set("topupSubtitle")} maxLength={160} /></label>
                <label className="grid gap-1 text-xs">已选套餐<Input value={value.summarySelected} onChange={set("summarySelected")} maxLength={20} /></label>
                <label className="grid gap-1 text-xs">原价标签<Input value={value.summaryOriginal} onChange={set("summaryOriginal")} maxLength={20} /></label>
                <label className="grid gap-1 text-xs">优惠标签<Input value={value.summaryDiscount} onChange={set("summaryDiscount")} maxLength={20} /></label>
                <label className="grid gap-1 text-xs">积分标签<Input value={value.summaryCredits} onChange={set("summaryCredits")} maxLength={20} /></label>
                <label className="grid gap-1 text-xs">有效期标签<Input value={value.summaryValidity} onChange={set("summaryValidity")} maxLength={20} /></label>
                <label className="grid gap-1 text-xs">应付标签<Input value={value.summaryPayable} onChange={set("summaryPayable")} maxLength={20} /></label>
                <label className="grid gap-1 text-xs">支付按钮<Input value={value.payButton} onChange={set("payButton")} maxLength={20} /></label>
                <label className="grid gap-1 text-xs">安全说明<Input value={value.securityNote} onChange={set("securityNote")} maxLength={60} /></label>
                <label className="grid gap-1 text-xs">高亮说明<Input value={value.highlightNote} onChange={set("highlightNote")} maxLength={60} /></label>
                <label className="grid gap-1 text-xs">顶栏积分超市
                    <span className="flex h-[32px] items-center gap-2 text-sm">
                        <Switch checked={value.creditsMarketBadgeEnabled} onChange={(checked) => setValue((current) => ({ ...current, creditsMarketBadgeEnabled: checked }))} />
                        <span className="text-xs text-foreground/55">显示「特惠」角标</span>
                    </span>
                </label>
            </div>
            <div className="mt-3 grid gap-3 md:grid-cols-3">
                <label className="grid gap-1 text-xs">套餐权益（每行一条，最多 8 条）
                    <Input.TextArea rows={5} value={lines(value.planFeatures)} onChange={(event) => setValue((current) => ({ ...current, planFeatures: splitLines(event.target.value) }))} />
                </label>
                <label className="grid gap-1 text-xs">说明（每行一条，最多 5 条）
                    <Input.TextArea rows={5} value={lines(value.noteLines)} onChange={(event) => setValue((current) => ({ ...current, noteLines: splitLines(event.target.value) }))} />
                </label>
                <label className="grid gap-1 text-xs">页脚说明（每行一条，最多 5 条）
                    <Input.TextArea rows={5} value={lines(value.footerNotes)} onChange={(event) => setValue((current) => ({ ...current, footerNotes: splitLines(event.target.value) }))} />
                </label>
            </div>
            </>
            ) : null}
        </section>
    );
}
