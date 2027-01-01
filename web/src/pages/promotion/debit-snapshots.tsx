import { useQuery } from "@tanstack/react-query";
import { Alert, App, Button, Table, Tooltip } from "antd";
import { Copy } from "lucide-react";
import { useState } from "react";
import { formatBeijingTime } from "@/pages/promotion/format";
import { formatPromotionCredits } from "@/services/api/promotion";
import { debitPageSize, getPromotionDebits, type DebitScope, type PromotionDebit } from "@/services/api/promotion-debit-snapshots";
import { useUserStore } from "@/stores/use-user-store";

function shortOrderId(id: string): string {
    if (id.length <= 18) return id;
    return `${id.slice(0, 8)}…${id.slice(-6)}`;
}

export function PromotionDebits({ scope }: { scope: DebitScope }) {
    const actor = useUserStore((s) => s.user?.id);
    const { message } = App.useApp();
    const [page, setPage] = useState(1);
    const review = scope.kind === "review";
    const query = useQuery({
        queryKey: ["promotion-debits", actor, scope, page],
        queryFn: ({ signal }) => getPromotionDebits(scope, page, signal),
        enabled: Boolean(actor),
        retry: false,
    });

    const items = query.data?.items ?? [];

    const copyId = async (id: string) => {
        try {
            await navigator.clipboard.writeText(id);
            message.success("已复制订单号");
        } catch {
            message.error("复制失败");
        }
    };

    return (
        <div className="space-y-4">
            <div className="promo-note-bar">
                <span>
                    {review
                        ? "以下为全平台付款归属待核对的消费订单（仅作核查展示，不改变现有归属）。"
                        : "仅列示本账期截止前、扣款时直接归属该推广者的消费原单；已计返利请查看「消费汇总」。"}
                </span>
            </div>

            {query.error ? (
                <Alert
                    type="error"
                    showIcon
                    title={query.error instanceof Error ? query.error.message : "读取订单失败"}
                    action={<Button onClick={() => void query.refetch()}>重试</Button>}
                />
            ) : !query.isFetching && items.length === 0 ? (
                <div className="promo-empty">
                    <span className="promo-empty-title">{review ? "暂无待核对订单" : "暂无消费订单"}</span>
                    <span className="text-xs">{review ? "当前全平台所有消费订单归属均已确认" : "本账期没有直接归属该推广者的扣款记录"}</span>
                </div>
            ) : (
                <Table<PromotionDebit>
                    size="middle"
                    rowKey="orderId"
                    loading={query.isFetching}
                    dataSource={items}
                    pagination={{
                        current: page,
                        pageSize: debitPageSize,
                        total: query.data?.total ?? 0,
                        showSizeChanger: false,
                        hideOnSinglePage: true,
                        onChange: setPage,
                    }}
                    columns={[
                        {
                            title: "订单号",
                            dataIndex: "orderId",
                            render: (id: string) => (
                                <Tooltip title={`点击复制完整单号：${id}`}>
                                    <button
                                        type="button"
                                        className="inline-flex items-center gap-1.5 font-mono text-xs text-foreground hover:text-primary"
                                        onClick={() => void copyId(id)}
                                    >
                                        <span>{shortOrderId(id)}</span>
                                        <Copy className="size-3 opacity-60" />
                                    </button>
                                </Tooltip>
                            ),
                        },
                        {
                            title: "扣款时间",
                            dataIndex: "settledAt",
                            width: 170,
                            render: (at: string) => <span className="text-xs text-muted-foreground">{formatBeijingTime(at)}</span>,
                        },
                        {
                            title: "付款主体",
                            key: "payer",
                            width: 110,
                            render: (_, row) =>
                                row.payerType === "company" ? (
                                    <span className="promo-pill promo-pill-l2">企业付款</span>
                                ) : row.payerType === "personal" ? (
                                    <span className="promo-pill promo-pill-partner">个人付款</span>
                                ) : (
                                    <span className="promo-pill promo-pill-standard">待确认</span>
                                ),
                        },
                        {
                            title: "归属状态",
                            dataIndex: "attributionState",
                            width: 110,
                            render: (state: PromotionDebit["attributionState"]) => (
                                <span className={`promo-status ${state === "bound" ? "is-active" : ""}`}>
                                    <span className={`promo-dot ${state === "bound" ? "is-active" : ""}`} aria-hidden />
                                    {state === "bound" ? "直接归属" : "待核对"}
                                </span>
                            ),
                        },
                        {
                            title: "实扣积分",
                            dataIndex: "actualMicrocredits",
                            width: 120,
                            align: "right",
                            render: (v: string) => <span className="font-medium tabular-nums">{formatPromotionCredits(v)}</span>,
                        },
                    ]}
                />
            )}
        </div>
    );
}
