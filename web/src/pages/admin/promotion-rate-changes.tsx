import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Input, Select, Table, Tag } from "antd";
import { RefreshCw } from "lucide-react";
import { useState } from "react";
import { AppModal } from "@/components/ui/product/app-modal";
import { formatBeijingTime, isLikelyUuid } from "@/pages/promotion/format";
import {
    getAdminPromotionRateChanges,
    promotionRateStatusLabels,
    reviewPromotionRateChange,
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

function formatPartnerName(id: string, resolveUser?: (id: string) => { primary: string; username: string }, fallback = "已注销推广者"): string {
    if (!id) return fallback;
    if (resolveUser) {
        const hit = resolveUser(id);
        if (hit.primary && hit.primary !== id) return hit.username ? `${hit.primary} (@${hit.username})` : hit.primary;
    }
    return isLikelyUuid(id) ? fallback : id;
}

export function PromotionRateChangesPanel({
    actorId,
    resolveUser,
}: {
    actorId?: string;
    resolveUser?: (id: string) => { primary: string; username: string };
}) {
    const { message } = App.useApp();
    const cache = useQueryClient();
    const [status, setStatus] = useState<PromotionRateStatus | "">("pending");
    const query = useQuery({
        queryKey: ["admin-promotion-rate-changes", actorId, status],
        queryFn: () => getAdminPromotionRateChanges(status),
        retry: false,
    });
    const [decision, setDecision] = useState<{ row: PromotionRateChange; approve: boolean }>();
    const [note, setNote] = useState("");
    const [busy, setBusy] = useState(false);

    function open(row: PromotionRateChange, approve: boolean) {
        if (row.status !== "pending") return;
        setDecision({ row, approve });
        setNote("");
    }

    async function submit() {
        if (!decision || busy) return;
        if (!decision.approve && !note.trim()) {
            message.error("拒绝申请时请填写原因，方便一级推广者知悉并重新提交");
            return;
        }
        setBusy(true);
        try {
            const reviewed = await reviewPromotionRateChange(decision.row.id, decision.approve, note.trim());
            setDecision(undefined);
            message.success(
                reviewed.status === "approved"
                    ? `已批准，将于 ${formatBeijingTime(reviewed.effectiveAt)}（北京时间）生效`
                    : "已拒绝，原参数保持不变",
            );
            await Promise.all([
                cache.invalidateQueries({ queryKey: ["promotion-downline-parameters"] }),
                cache.invalidateQueries({ queryKey: ["admin", "promotion-rate-changes"] }),
            ]);
        } catch (error) {
            setDecision(undefined);
            message.error(error instanceof Error ? error.message : "审批失败，请刷新申请状态");
        } finally {
            await cache.invalidateQueries({ queryKey: ["admin-promotion-rate-changes", actorId] });
            setBusy(false);
        }
    }

    const items = query.error ? [] : query.data?.items || [];

    return (
        <section className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="promo-note-bar flex-1">
                    <span>批准后按次日北京时间零点生效并自动校验上级与全局封顶；拒绝不改变原参数，原因将同步至申请方。</span>
                </div>
                <div className="flex items-center gap-2">
                    <Select
                        aria-label="参数申请状态"
                        size="small"
                        className="!w-32"
                        value={status}
                        onChange={setStatus}
                        options={[{ value: "", label: "全部状态" }, ...Object.entries(promotionRateStatusLabels).map(([value, label]) => ({ value, label }))]}
                    />
                    <Button size="small" icon={<RefreshCw className="size-3.5" />} loading={query.isFetching} onClick={() => void query.refetch()}>
                        刷新
                    </Button>
                </div>
            </div>

            {query.error ? <Alert type="error" showIcon title={query.error instanceof Error ? query.error.message : "读取审批列表失败"} /> : null}

            {!query.isFetching && items.length === 0 ? (
                <div className="promo-empty">
                    <span className="promo-empty-title">暂无{status ? promotionRateStatusLabels[status] : ""}的参数变更申请</span>
                    <span className="text-xs">一级合作级推广者提交二级分成比例调整后，会出现在这里等待审核</span>
                </div>
            ) : (
                <Table<PromotionRateChange>
                    size="middle"
                    rowKey="id"
                    dataSource={items}
                    loading={query.isFetching}
                    pagination={{ pageSize: 10, showSizeChanger: false, hideOnSinglePage: true }}
                    columns={[
                        {
                            title: "代理关系",
                            render: (_, row) => (
                                <div className="space-y-0.5">
                                    <div className="font-medium text-foreground">二级：{formatPartnerName(row.l2PartnerId, resolveUser)}</div>
                                    <div className="text-xs text-muted-foreground">上级：{formatPartnerName(row.l1PartnerId, resolveUser)}</div>
                                </div>
                            ),
                        },
                        {
                            title: "参数调整（原 → 新）",
                            render: (_, row) => (
                                <div className="space-y-0.5 text-sm tabular-nums">
                                    <div>
                                        消费返利：<span className="text-muted-foreground">{row.oldRateBasisPoints / 100}%</span> →{" "}
                                        <strong>{row.newRateBasisPoints / 100}%</strong>
                                    </div>
                                    <div>
                                        毛利封顶：<span className="text-muted-foreground">{row.oldCapBasisPoints / 100}%</span> →{" "}
                                        <strong>{row.newCapBasisPoints / 100}%</strong>
                                    </div>
                                </div>
                            ),
                        },
                        {
                            title: "状态与时间",
                            render: (_, row) => (
                                <div className="space-y-1">
                                    <Tag color={statusColors[row.status]}>{promotionRateStatusLabels[row.status]}</Tag>
                                    <div className="text-xs text-muted-foreground">申请：{formatBeijingTime(row.createdAt)}</div>
                                    {row.effectiveAt ? <div className="text-xs text-muted-foreground">生效：{formatBeijingTime(row.effectiveAt)}</div> : null}
                                    {row.reviewNote ? <div className="text-xs text-foreground">备注：{row.reviewNote}</div> : null}
                                </div>
                            ),
                        },
                        {
                            title: "操作",
                            width: 140,
                            align: "right",
                            render: (_, row) =>
                                row.status === "pending" ? (
                                    <div className="flex justify-end gap-2">
                                        <Button type="primary" size="small" disabled={busy} onClick={() => open(row, true)}>
                                            批准
                                        </Button>
                                        <Button size="small" disabled={busy} onClick={() => open(row, false)}>
                                            拒绝
                                        </Button>
                                    </div>
                                ) : null,
                        },
                    ]}
                />
            )}

            <AppModal
                title={decision?.approve ? "批准二级参数调整" : "拒绝二级参数调整"}
                open={Boolean(decision)}
                onCancel={() => !busy && setDecision(undefined)}
                onOk={() => void submit()}
                okText={decision?.approve ? "确认批准" : "确认拒绝"}
                okButtonProps={{ danger: !decision?.approve }}
                confirmLoading={busy}
            >
                {decision ? (
                    <div className="space-y-4">
                        <div className="promo-rate-panel text-sm">
                            <div>
                                二级推广者：<strong>{formatPartnerName(decision.row.l2PartnerId, resolveUser)}</strong>
                            </div>
                            <div className="tabular-nums">
                                消费返利：{decision.row.oldRateBasisPoints / 100}% → <strong>{decision.row.newRateBasisPoints / 100}%</strong> · 毛利封顶：
                                {decision.row.oldCapBasisPoints / 100}% → <strong>{decision.row.newCapBasisPoints / 100}%</strong>
                            </div>
                        </div>
                        <p className="text-xs text-muted-foreground">
                            {decision.approve ? "批准后将于次日北京时间零点生效，生效前仍按原参数结算。" : "拒绝后原参数保持不变，填写的原因会回传给一级推广者。"}
                        </p>
                        <Input.TextArea
                            aria-label="审批说明"
                            value={note}
                            maxLength={400}
                            rows={3}
                            disabled={busy}
                            onChange={(event) => setNote(event.target.value)}
                            placeholder={decision.approve ? "审批备注（选填）" : "请填写拒绝原因（必填）"}
                        />
                    </div>
                ) : null}
            </AppModal>
        </section>
    );
}
