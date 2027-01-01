import { useQuery } from "@tanstack/react-query";
import { Alert, App, Button, InputNumber, Table, Tag } from "antd";
import { RefreshCw } from "lucide-react";
import { useState } from "react";
import { AppModal } from "@/components/ui/product/app-modal";
import { formatBeijingTime } from "@/pages/promotion/format";
import {
    getPromotionDownlineParameters,
    promotionRateStatusLabels,
    submitPromotionRateChange,
    withdrawPromotionRateChange,
    type PromotionDownlineParameters,
    type PromotionParameterValue,
    type PromotionRateChange,
    type PromotionRateStatus,
} from "@/services/api/promotion-rates";

const statusColors: Record<PromotionRateStatus, string> = {
    pending: "gold",
    approved: "green",
    rejected: "red",
    withdrawn: "default",
    superseded: "default",
};

const formatParams = (value: PromotionParameterValue | null) =>
    value ? `消费返利 ${value.rateBasisPoints / 100}% · 毛利封顶 ${value.capBasisPoints === null ? "未配置" : `${value.capBasisPoints / 100}%`}` : "无生效参数";

export function PromotionDownlineParametersPanel({ userId }: { userId: string }) {
    const { message } = App.useApp();
    const query = useQuery({ queryKey: ["promotion-downline-parameters", userId], queryFn: getPromotionDownlineParameters, retry: false });
    const [selected, setSelected] = useState<PromotionDownlineParameters>();
    const [rate, setRate] = useState<number | null>(null);
    const [cap, setCap] = useState<number | null>(null);
    const [busy, setBusy] = useState(false);

    function open(row: PromotionDownlineParameters) {
        if (!row.canSubmit) return;
        const baseline = row.scheduled || row.current;
        setRate(baseline ? baseline.rateBasisPoints / 100 : null);
        setCap(baseline?.capBasisPoints == null ? null : baseline.capBasisPoints / 100);
        setSelected(row);
    }

    const baseline = selected?.scheduled || selected?.current;
    const unchanged = Boolean(
        baseline &&
            rate !== null &&
            cap !== null &&
            Math.round(rate * 100) === baseline.rateBasisPoints &&
            Math.round(cap * 100) === baseline.capBasisPoints,
    );
    const valid =
        rate !== null &&
        cap !== null &&
        query.data?.maxCapBasisPoints != null &&
        rate >= 0 &&
        cap >= 0 &&
        Math.round(rate * 100) <= query.data.maxRateBasisPoints &&
        Math.round(cap * 100) <= query.data.maxCapBasisPoints;

    async function submit() {
        if (!selected || !valid || unchanged || busy || rate === null || cap === null) return;
        setBusy(true);
        try {
            await submitPromotionRateChange({
                l2PartnerId: selected.partnerId,
                rateBasisPoints: Math.round(rate * 100),
                capBasisPoints: Math.round(cap * 100),
            });
            setSelected(undefined);
            message.success("参数调整申请已提交，等待管理员审批");
        } catch (error) {
            setSelected(undefined);
            message.error(error instanceof Error ? error.message : "申请失败，请刷新后重试");
        } finally {
            await query.refetch();
            setBusy(false);
        }
    }

    async function withdraw(row: PromotionRateChange) {
        if (busy || row.status !== "pending") return;
        setBusy(true);
        try {
            await withdrawPromotionRateChange(row.id);
            message.success("申请已撤回，原参数不变");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "撤回失败，请刷新状态");
        } finally {
            await query.refetch();
            setBusy(false);
        }
    }

    const items = query.error ? [] : query.data?.items || [];

    return (
        <section className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <h3 className="text-sm font-semibold">二级代理分成参数</h3>
                <Button size="small" icon={<RefreshCw className="size-3.5" />} loading={query.isFetching} onClick={() => void query.refetch()}>
                    刷新
                </Button>
            </div>
            <div className="promo-note-bar">
                <span>参数调整须管理员审批，批准后次日北京时间零点生效；待审批或被驳回期间，原生效参数保持不变。</span>
            </div>
            {query.error ? <Alert type="error" showIcon title={query.error.message} /> : null}

            {!query.isFetching && items.length === 0 ? (
                <div className="promo-empty">
                    <span className="promo-empty-title">暂无二级代理</span>
                    <span className="text-xs">发送二级代理邀请且对方接受后，可在此管理分成比例与变更申请</span>
                </div>
            ) : (
                <Table<PromotionDownlineParameters>
                    size="middle"
                    rowKey="partnerId"
                    loading={query.isFetching}
                    dataSource={items}
                    pagination={{ pageSize: 10, showSizeChanger: false, hideOnSinglePage: true }}
                    columns={[
                        {
                            title: "二级代理",
                            render: (_, row) => {
                                const active = row.enabled && row.accountActive;
                                return (
                                    <div className="flex flex-wrap items-center gap-2">
                                        <span className="font-medium text-foreground">{row.label}</span>
                                        <span className={`promo-status ${active ? "is-active" : ""}`}>
                                            <span className={`promo-dot ${active ? "is-active" : ""}`} aria-hidden />
                                            {active ? "有效" : "已停用"}
                                        </span>
                                    </div>
                                );
                            },
                        },
                        { title: "当前生效参数", render: (_, row) => <span className="text-sm tabular-nums">{formatParams(row.current)}</span> },
                        {
                            title: "待生效安排",
                            render: (_, row) =>
                                row.scheduled ? (
                                    <div className="space-y-0.5 text-xs tabular-nums">
                                        <div className="text-foreground">{formatParams(row.scheduled)}</div>
                                        <div className="text-muted-foreground">{formatBeijingTime(row.scheduled.startsAt)} 生效</div>
                                    </div>
                                ) : (
                                    <span className="text-xs text-muted-foreground">无</span>
                                ),
                        },
                        {
                            title: "操作",
                            width: 140,
                            align: "right",
                            render: (_, row) => (
                                <div className="flex flex-col items-end gap-1">
                                    <Button size="small" disabled={busy || !row.canSubmit} onClick={() => open(row)}>
                                        申请调整
                                    </Button>
                                    {row.disabledReason ? <span className="text-xs text-muted-foreground">{row.disabledReason}</span> : null}
                                </div>
                            ),
                        },
                    ]}
                    expandable={{
                        expandedRowRender: (row) =>
                            row.requests.length === 0 ? (
                                <p className="py-2 text-xs text-muted-foreground">暂无参数变更记录</p>
                            ) : (
                                <Table<PromotionRateChange>
                                    rowKey="id"
                                    dataSource={row.requests}
                                    size="small"
                                    pagination={false}
                                    columns={[
                                        {
                                            title: "参数变化（原 → 新）",
                                            render: (_, req) => (
                                                <span className="text-xs tabular-nums">
                                                    返利 {req.oldRateBasisPoints / 100}% → <strong>{req.newRateBasisPoints / 100}%</strong> · 封顶{" "}
                                                    {req.oldCapBasisPoints / 100}% → <strong>{req.newCapBasisPoints / 100}%</strong>
                                                </span>
                                            ),
                                        },
                                        {
                                            title: "审批状态与说明",
                                            render: (_, req) => (
                                                <div className="space-y-0.5">
                                                    <div className="flex flex-wrap items-center gap-2">
                                                        <Tag color={statusColors[req.status]}>{promotionRateStatusLabels[req.status]}</Tag>
                                                        <span className="text-xs text-muted-foreground">申请于 {formatBeijingTime(req.createdAt)}</span>
                                                    </div>
                                                    {req.effectiveAt ? <div className="text-xs text-muted-foreground">生效时间：{formatBeijingTime(req.effectiveAt)}</div> : null}
                                                    {req.reviewNote ? <div className="text-xs text-foreground">审批说明：{req.reviewNote}</div> : null}
                                                </div>
                                            ),
                                        },
                                        {
                                            title: "操作",
                                            width: 110,
                                            align: "right",
                                            render: (_, req) =>
                                                req.status === "pending" ? (
                                                    <Button size="small" disabled={busy} onClick={() => void withdraw(req)}>
                                                        撤回申请
                                                    </Button>
                                                ) : req.status === "rejected" && row.canSubmit ? (
                                                    <Button type="link" size="small" className="!px-0" onClick={() => open(row)}>
                                                        重新申请
                                                    </Button>
                                                ) : null,
                                        },
                                    ]}
                                />
                            ),
                    }}
                />
            )}

            <AppModal
                title="申请调整二级参数"
                open={Boolean(selected)}
                onCancel={() => !busy && setSelected(undefined)}
                onOk={() => void submit()}
                okText="提交审批"
                confirmLoading={busy}
                okButtonProps={{ disabled: !valid || unchanged }}
            >
                <div className="space-y-4">
                    <div className="promo-rate-panel text-sm">
                        <div className="font-medium">{selected?.label}</div>
                        <div className="text-xs text-muted-foreground">当前：{formatParams(selected?.current || null)}</div>
                    </div>
                    {selected?.scheduled ? (
                        <Alert
                            type="warning"
                            showIcon
                            title={`已有待生效参数：${formatParams(selected.scheduled)}`}
                            description="再次申请并获批准将替换同一零点的安排；表单以最新待生效参数为修改基准。"
                        />
                    ) : null}
                    <label className="block space-y-1.5 text-sm">
                        <span>消费返利比例</span>
                        <div>
                            <InputNumber
                                aria-label="申请消费返利比例"
                                min={0}
                                max={(query.data?.maxRateBasisPoints ?? 0) / 100}
                                precision={2}
                                suffix="%"
                                value={rate}
                                disabled={busy}
                                onChange={setRate}
                            />
                        </div>
                    </label>
                    <label className="block space-y-1.5 text-sm">
                        <span>毛利封顶比例</span>
                        <div>
                            <InputNumber
                                aria-label="申请毛利封顶比例"
                                min={0}
                                max={(query.data?.maxCapBasisPoints ?? 0) / 100}
                                precision={2}
                                suffix="%"
                                value={cap}
                                disabled={busy}
                                onChange={setCap}
                            />
                        </div>
                    </label>
                    {unchanged ? <p className="text-xs text-muted-foreground">参数与当前基准一致，无需提交。</p> : null}
                    <p className="text-xs text-muted-foreground">比例上限以提交及审批时服务端实时校验为准。</p>
                </div>
            </AppModal>
        </section>
    );
}
