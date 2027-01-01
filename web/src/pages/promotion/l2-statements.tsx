import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Alert, Button, Table, Tag, Tabs } from "antd";
import { formatPromotionCredits, promotionCents, promotionDecimal } from "@/services/api/promotion";
import { getPromotionL2Statement, getPromotionL2Statements, getPromotionL2Refunds, type PromotionL2Statement, type PromotionL2Summary, type PromotionL2Refund } from "@/services/api/promotion-l2";
import { beijingTime } from "./customers";

const statuses = { draft: "待审核", approved: "待打款", paid: "已打款", carried: "已结转" };
export function PromotionL2StatementsPanel({ userId }: { userId: string }) {
    const [selected, setSelected] = useState<string>();
    const [page, setPage] = useState(1);
    const [detailPage, setDetailPage] = useState(1);
    const [refundPage, setRefundPage] = useState(1);
    const list = useQuery({ queryKey: ["promotion-l2-statements", userId, page], queryFn: () => getPromotionL2Statements(page), retry: false });
    const detail = useQuery({ queryKey: ["promotion-l2-statement", userId, selected, detailPage], queryFn: () => getPromotionL2Statement(selected!, detailPage), enabled: Boolean(selected), retry: false });
    const refunds = useQuery({ queryKey: ["promotion-l2-refunds", userId, selected, refundPage], queryFn: () => getPromotionL2Refunds(selected!, refundPage), enabled: Boolean(selected), retry: false });
    const statement = detail.data?.statement;
    const choose = (id?: string) => { setSelected(id); setDetailPage(1); setRefundPage(1); };
    return <section className="space-y-4">
        <div className="flex gap-2">{selected && <Button onClick={() => choose()}>返回月度账单</Button>}<Button loading={list.isFetching || detail.isFetching || refunds.isFetching} onClick={() => { void list.refetch(); if (selected) { void detail.refetch(); void refunds.refetch(); } }}>刷新账单</Button></div>
        {!selected ? <>
            {list.error && <Alert type="error" title={list.error.message} />}
            <Table<PromotionL2Statement> rowKey="id" loading={list.isFetching} dataSource={list.error ? [] : list.data?.items || []} locale={{ emptyText: "暂无月度账单" }} scroll={{ x: 650 }} pagination={{ current: page, pageSize: 12, total: list.data?.total || 0, onChange: setPage, showSizeChanger: false }} columns={[
                { title: "月份", dataIndex: "month" }, { title: "状态", render: (_, row) => <Tag>{statuses[row.status]}</Tag> },
                { title: "消费积分", dataIndex: "consumptionMicrocredits", render: formatPromotionCredits },
                { title: "自己的返利（元）", dataIndex: "commissionYuan", render: promotionDecimal },
                { title: "结算金额（元）", render: (_, row) => row.status === "draft" ? "待审核" : promotionCents(row.payableCents) },
                { title: "操作", render: (_, row) => <Button onClick={() => choose(row.id)}>查看账单</Button> },
            ]} />
        </> : <>
            {detail.error && <Alert type="error" title={detail.error.message} />}
            {!detail.error && statement && <>
                <h2 className="text-lg font-semibold">{statement.month} 收益账单 · {statuses[statement.status]}</h2>
                <p className="text-muted-foreground">消费截至 {beijingTime(statement.cutoffAt)}（北京时间，不含该时刻）</p>
                <p>有效比例为该批消费结算时适用的比例，不代表当前或待生效设置；最终返利以核算金额为准。</p>
                {statement.pendingOrderCount > 0 && <Alert type="warning" title={`${statement.pendingOrderCount} 笔订单待核算，核算完成后才能审核。`} />}
                <dl className="grid grid-cols-2 gap-4 border-y border-border py-4">
                    <div><dt>自己的返利（退款前）</dt><dd>¥{promotionDecimal(statement.commissionYuan)}</dd></div>
                    <div><dt>退款调整</dt><dd>¥{promotionDecimal(statement.adjustmentYuan)}</dd></div>
                    <div><dt>上期结转</dt><dd>{statement.status === "draft" ? "审核时确认" : `¥${promotionDecimal(statement.carryInYuan)}`}</dd></div>
                    <div><dt>结算金额</dt><dd>{statement.status === "draft" ? "待审核" : `¥${promotionCents(statement.payableCents)}`}</dd></div>
                </dl>
                <Tabs items={[
                    { key: "summary", label: "客户消费", children: <Table<PromotionL2Summary> rowKey="id" loading={detail.isFetching} dataSource={detail.data?.items || []} locale={{ emptyText: "暂无消费" }} scroll={{ x: 520 }} pagination={{ current: detailPage, pageSize: 15, total: detail.data?.total || 0, onChange: setDetailPage, showSizeChanger: false }} columns={[
                        { title: "客户", dataIndex: "customerLabel" }, { title: "消费积分", dataIndex: "microcredits", render: formatPromotionCredits }, { title: "订单数", dataIndex: "orderCount" }, { title: "消费适用有效比例", render: (_, row) => `${row.effectiveRateBasisPoints / 100}%` }, { title: "自己的返利（元）", render: (_, row) => row.pending ? "待核算" : promotionDecimal(row.commissionYuan) },
                    ]} /> },
                    { key: "refunds", label: "退款调整", children: <>{refunds.error && <Alert type="error" title={refunds.error.message} />}<Table<PromotionL2Refund> rowKey="id" loading={refunds.isFetching} dataSource={refunds.error ? [] : refunds.data?.items || []} locale={{ emptyText: "暂无退款调整" }} scroll={{ x: 600 }} pagination={{ current: refundPage, pageSize: 10, total: refunds.data?.total || 0, onChange: setRefundPage, showSizeChanger: false }} columns={[
                        { title: "客户", dataIndex: "customerLabel" }, { title: "原账期", dataIndex: "originalMonth" }, { title: "退回积分", dataIndex: "microcredits", render: formatPromotionCredits }, { title: "返利扣回（元）", render: (_, row) => row.calculationPending ? "待核算" : promotionDecimal(row.commissionYuan) }, { title: "计入状态", render: (_, row) => row.calculationPending ? "待核算" : row.included ? "已计入" : "待下次汇总" },
                    ]} /></> },
                    { key: "payment", label: "结算状态", children: <div className="space-y-2"><p>审核时间：{statement.approvedAt ? beijingTime(statement.approvedAt) : "待审核"}</p><p>打款时间：{statement.paidAt ? beijingTime(statement.paidAt) : "待打款"}</p><p>已打款：¥{promotionCents(statement.paidCents)}</p><p>下期结转：{statement.status === "draft" ? "审核时确认" : `¥${promotionDecimal(statement.carryOutYuan)}`}</p><p className="text-muted-foreground">时间均为北京时间。</p></div> },
                ]} />
            </>}
        </>}
    </section>;
}
