import { useQuery } from "@tanstack/react-query";
import { Alert, Button, Table } from "antd";
import { useState } from "react";
import { formatPromotionCredits } from "@/services/api/promotion";
import { debitPageSize, getPromotionDebits, type DebitScope, type PromotionDebit } from "@/services/api/promotion-debit-snapshots";
import { useUserStore } from "@/stores/use-user-store";

export function PromotionDebits({ scope }: { scope: DebitScope }) {
    const actor = useUserStore((s) => s.user?.id);
    const [page, setPage] = useState(1);
    const review = scope.kind === "review";
    const query = useQuery({ queryKey: ["promotion-debits", actor, scope, page], queryFn: ({ signal }) => getPromotionDebits(scope, page, signal), enabled: Boolean(actor), retry: false });
    return (
        <div className="space-y-3">
            <p className="text-sm text-muted-foreground">
                {review ? "全平台所有月份的付款归属待核对订单，不按当前推广人或账期筛选。此处仅供查阅，不会更改归属。" : "仅列出本账期截止前、扣款时直接归属该推广人的原单。实扣积分不是返利金额；已计返利请看消费汇总。"}
            </p>
            {query.error ? (
                <Alert type="error" showIcon title={query.error.message} action={<Button onClick={() => void query.refetch()}>重试</Button>} />
            ) : (
                <Table<PromotionDebit>
                    size="small"
                    rowKey="orderId"
                    loading={query.isFetching}
                    dataSource={query.data?.items ?? []}
                    scroll={{ x: 760 }}
                    pagination={{ current: page, pageSize: debitPageSize, total: query.data?.total ?? 0, showSizeChanger: false, onChange: setPage }}
                    locale={{ emptyText: review ? "全平台暂无付款归属待核对的扣款订单" : "本账期没有直接归属该推广人的扣款快照" }}
                    columns={[
                        { title: "扣款订单号", dataIndex: "orderId", render: (id: string) => <span className="break-all">{id}</span> },
                        { title: "扣款时间（北京时间）", dataIndex: "settledAt", render: (at: string) => new Date(at).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" }) },
                        {
                            title: "付款主体",
                            key: "payer",
                            render: (_, row) =>
                                row.payerType === "company" ? (
                                    <>
                                        公司<small className="block break-all text-muted-foreground">{row.companyId}</small>
                                    </>
                                ) : row.payerType === "personal" ? (
                                    "个人"
                                ) : (
                                    "未确认"
                                ),
                        },
                        { title: "付款归属", dataIndex: "attributionState", render: (state: PromotionDebit["attributionState"]) => (state === "bound" ? "直接归属" : "待核对") },
                        { title: "原单实扣积分", dataIndex: "actualMicrocredits", align: "right", render: formatPromotionCredits },
                    ]}
                />
            )}
        </div>
    );
}
