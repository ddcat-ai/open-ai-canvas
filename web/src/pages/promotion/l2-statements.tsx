import { useQuery } from "@tanstack/react-query";
import { Alert, Button, Descriptions, Skeleton, Table, Tabs, Tag } from "antd";
import { ArrowLeft, RefreshCw } from "lucide-react";
import { useEffect, useState } from "react";
import { formatBeijingTime, formatPromotionMonth, formatPromotionYuan } from "@/pages/promotion/format";
import { formatPromotionCredits, promotionCents } from "@/services/api/promotion";
import {
    getPromotionL2Refunds,
    getPromotionL2Statement,
    getPromotionL2Statements,
    type PromotionL2Refund,
    type PromotionL2Statement,
    type PromotionL2Summary,
} from "@/services/api/promotion-l2";

const statuses = { draft: "待审核", approved: "待打款", paid: "已打款", carried: "已结转" };
const statusColors = { draft: "default", approved: "gold", paid: "green", carried: "blue" };

function Money({ value, bold = false, forceNegative = false }: { value: string; bold?: boolean; forceNegative?: boolean }) {
    const { text, isZero } = formatPromotionYuan(value, forceNegative);
    return (
        <span className={`${bold ? "font-semibold" : ""} ${isZero ? "text-muted-foreground" : "text-foreground"}`} style={{ fontVariantNumeric: "tabular-nums" }}>
            {text}
        </span>
    );
}

export function PromotionL2StatementsPanel({ userId, onDetailChange }: { userId: string; onDetailChange?: (viewingDetail: boolean) => void }) {
    const [selected, setSelected] = useState<string>();
    const [page, setPage] = useState(1);
    const [detailPage, setDetailPage] = useState(1);
    const [refundPage, setRefundPage] = useState(1);

    useEffect(() => {
        onDetailChange?.(Boolean(selected));
        return () => onDetailChange?.(false);
    }, [selected, onDetailChange]);

    const list = useQuery({ queryKey: ["promotion-l2-statements", userId, page], queryFn: () => getPromotionL2Statements(page), retry: false });
    const detail = useQuery({
        queryKey: ["promotion-l2-statement", userId, selected, detailPage],
        queryFn: () => getPromotionL2Statement(selected!, detailPage),
        enabled: Boolean(selected),
        retry: false,
    });
    const refunds = useQuery({
        queryKey: ["promotion-l2-refunds", userId, selected, refundPage],
        queryFn: () => getPromotionL2Refunds(selected!, refundPage),
        enabled: Boolean(selected),
        retry: false,
    });
    const statement = detail.data?.statement;
    const choose = (id?: string) => {
        setSelected(id);
        setDetailPage(1);
        setRefundPage(1);
    };

    const refresh = () => {
        void list.refetch();
        if (selected) {
            void detail.refetch();
            void refunds.refetch();
        }
    };

    const listItems = list.error ? [] : list.data?.items || [];
    const summaryItems = detail.data?.items || [];
    const refundItems = refunds.error ? [] : refunds.data?.items || [];

    return (
        <section className="space-y-5">
            {!selected ? (
                <>
                    <div className="flex items-center justify-between gap-3">
                        <h2 className="text-base font-semibold">月度账单</h2>
                        <Button size="small" icon={<RefreshCw className="size-3.5" />} loading={list.isFetching} onClick={refresh}>
                            刷新
                        </Button>
                    </div>
                    {list.error ? <Alert type="error" showIcon title={list.error.message} /> : null}
                    {!list.isFetching && listItems.length === 0 ? (
                        <div className="promo-empty">
                            <span className="promo-empty-title">暂无月度账单</span>
                            <span className="text-xs">归属客户产生有效消费后，系统将按月自动汇总账单</span>
                        </div>
                    ) : (
                        <Table<PromotionL2Statement>
                            size="middle"
                            rowKey="id"
                            loading={list.isFetching}
                            dataSource={listItems}
                            pagination={{ current: page, pageSize: 12, total: list.data?.total || 0, onChange: setPage, showSizeChanger: false, hideOnSinglePage: true }}
                            columns={[
                                {
                                    title: "账单月份",
                                    dataIndex: "month",
                                    render: (v: string, row) => (
                                        <button type="button" className="font-medium text-foreground hover:text-primary" onClick={() => choose(row.id)}>
                                            {formatPromotionMonth(v)}
                                        </button>
                                    ),
                                },
                                {
                                    title: "消费积分",
                                    dataIndex: "consumptionMicrocredits",
                                    align: "right",
                                    render: (v: string) => <span className="tabular-nums">{formatPromotionCredits(v)}</span>,
                                },
                                {
                                    title: "退款前收益",
                                    dataIndex: "commissionYuan",
                                    align: "right",
                                    render: (v: string) => <Money value={v} />,
                                },
                                {
                                    title: "应结收益",
                                    align: "right",
                                    render: (_, row) =>
                                        row.status === "draft" ? (
                                            <span className="text-xs text-muted-foreground">待审核</span>
                                        ) : (
                                            <Money value={promotionCents(row.payableCents)} bold />
                                        ),
                                },
                                {
                                    title: "状态",
                                    width: 100,
                                    render: (_, row) => <Tag color={statusColors[row.status]}>{statuses[row.status]}</Tag>,
                                },
                                {
                                    title: "操作",
                                    width: 110,
                                    align: "right",
                                    render: (_, row) => (
                                        <Button type="link" size="small" className="!px-0" onClick={() => choose(row.id)}>
                                            查看账单 →
                                        </Button>
                                    ),
                                },
                            ]}
                        />
                    )}
                </>
            ) : (
                <div className="space-y-6">
                    <div className="flex items-center justify-between gap-3">
                        <Button type="text" className="!px-1" icon={<ArrowLeft className="size-4" />} onClick={() => choose()}>
                            返回月度账单
                        </Button>
                        <Button size="small" icon={<RefreshCw className="size-3.5" />} loading={detail.isFetching || refunds.isFetching} onClick={refresh}>
                            刷新
                        </Button>
                    </div>

                    {detail.isPending ? <Skeleton active paragraph={{ rows: 4 }} /> : null}
                    {detail.error ? <Alert type="error" showIcon title={detail.error.message} /> : null}

                    {!detail.error && statement ? (
                        <>
                            <div className="space-y-1">
                                <div className="flex flex-wrap items-center gap-2.5">
                                    <h3 className="text-xl font-semibold">{formatPromotionMonth(statement.month)}收益账单</h3>
                                    <Tag color={statusColors[statement.status]}>{statuses[statement.status]}</Tag>
                                </div>
                                <p className="text-xs text-muted-foreground">统计截至 {formatBeijingTime(statement.cutoffAt)}（北京时间）</p>
                            </div>

                            {statement.pendingOrderCount > 0 ? (
                                <Alert type="warning" showIcon title={`${statement.pendingOrderCount} 笔订单待核算，核算完成后即可审核。`} />
                            ) : null}

                            <div className="promo-hero-strip !pb-5">
                                <div className="promo-metrics">
                                    <div className="promo-metric">
                                        <span className="promo-metric-label">本月应结收益</span>
                                        <span className="promo-metric-value">
                                            {statement.status === "draft" ? (
                                                <span className="text-lg font-medium text-muted-foreground">待审核</span>
                                            ) : (
                                                formatPromotionYuan(promotionCents(statement.payableCents)).text
                                            )}
                                        </span>
                                    </div>
                                    <div className="promo-metric">
                                        <span className="promo-metric-label">退款前收益</span>
                                        <span className="promo-metric-value">{formatPromotionYuan(statement.commissionYuan).text}</span>
                                    </div>
                                    <div className="promo-metric">
                                        <span className="promo-metric-label">退款调整</span>
                                        <span className="promo-metric-value">{formatPromotionYuan(statement.adjustmentYuan).text}</span>
                                    </div>
                                    <div className="promo-metric">
                                        <span className="promo-metric-label">上期结转</span>
                                        <span className="promo-metric-value">
                                            {statement.status === "draft" ? (
                                                <span className="text-lg font-medium text-muted-foreground">审核时确认</span>
                                            ) : (
                                                formatPromotionYuan(statement.carryInYuan).text
                                            )}
                                        </span>
                                    </div>
                                </div>
                            </div>

                            <Tabs
                                items={[
                                    {
                                        key: "summary",
                                        label: "客户消费",
                                        children:
                                            !detail.isFetching && summaryItems.length === 0 ? (
                                                <div className="promo-empty">
                                                    <span className="promo-empty-title">暂无消费记录</span>
                                                    <span className="text-xs">本月尚未产生符合条件的客户消费</span>
                                                </div>
                                            ) : (
                                                <Table<PromotionL2Summary>
                                                    size="middle"
                                                    rowKey="id"
                                                    loading={detail.isFetching}
                                                    dataSource={summaryItems}
                                                    pagination={{ current: detailPage, pageSize: 15, total: detail.data?.total || 0, onChange: setDetailPage, showSizeChanger: false, hideOnSinglePage: true }}
                                                    columns={[
                                                        { title: "客户", dataIndex: "customerLabel", render: (v: string) => <span className="font-medium">{v}</span> },
                                                        { title: "消费积分", dataIndex: "microcredits", align: "right", render: (v: string) => <span className="tabular-nums">{formatPromotionCredits(v)}</span> },
                                                        { title: "订单数", dataIndex: "orderCount", align: "right", width: 90 },
                                                        { title: "适用比例", align: "right", width: 100, render: (_, row) => `${row.effectiveRateBasisPoints / 100}%` },
                                                        {
                                                            title: "计入收益",
                                                            align: "right",
                                                            width: 130,
                                                            render: (_, row) => (row.pending ? <Tag color="gold">待核算</Tag> : <Money value={row.commissionYuan} bold />),
                                                        },
                                                    ]}
                                                />
                                            ),
                                    },
                                    {
                                        key: "refunds",
                                        label: `退款调整${refunds.data?.total ? ` (${refunds.data.total})` : ""}`,
                                        children: (
                                            <>
                                                {refunds.error ? <Alert type="error" title={refunds.error.message} /> : null}
                                                {!refunds.isFetching && refundItems.length === 0 ? (
                                                    <div className="promo-empty">
                                                        <span className="promo-empty-title">暂无退款调整</span>
                                                        <span className="text-xs">本账期没有关联的退款记录</span>
                                                    </div>
                                                ) : (
                                                    <Table<PromotionL2Refund>
                                                        size="middle"
                                                        rowKey="id"
                                                        loading={refunds.isFetching}
                                                        dataSource={refundItems}
                                                        pagination={{ current: refundPage, pageSize: 10, total: refunds.data?.total || 0, onChange: setRefundPage, showSizeChanger: false, hideOnSinglePage: true }}
                                                        columns={[
                                                            { title: "客户", dataIndex: "customerLabel" },
                                                            { title: "原账期", dataIndex: "originalMonth", render: formatPromotionMonth },
                                                            { title: "退回积分", dataIndex: "microcredits", align: "right", render: formatPromotionCredits },
                                                            {
                                                                title: "收益调整",
                                                                align: "right",
                                                                render: (_, row) => (row.calculationPending ? "待核算" : <Money value={row.commissionYuan} forceNegative />),
                                                            },
                                                            {
                                                                title: "状态",
                                                                render: (_, row) => (
                                                                    <Tag color={row.included ? "default" : "gold"}>
                                                                        {row.calculationPending ? "待核算" : row.included ? "已计入" : "待下次汇总"}
                                                                    </Tag>
                                                                ),
                                                            },
                                                        ]}
                                                    />
                                                )}
                                            </>
                                        ),
                                    },
                                    {
                                        key: "payment",
                                        label: "结算信息",
                                        children: (
                                            <Descriptions
                                                size="small"
                                                column={{ xs: 1, md: 2 }}
                                                items={[
                                                    { key: "approved", label: "审核时间", children: formatBeijingTime(statement.approvedAt, "待审核") },
                                                    { key: "paidAt", label: "打款时间", children: formatBeijingTime(statement.paidAt, "待打款") },
                                                    { key: "paid", label: "已打款金额", children: formatPromotionYuan(promotionCents(statement.paidCents)).text },
                                                    {
                                                        key: "carryOut",
                                                        label: "下期结转",
                                                        children: statement.status === "draft" ? "审核时确认" : formatPromotionYuan(statement.carryOutYuan).text,
                                                    },
                                                ]}
                                            />
                                        ),
                                    },
                                ]}
                            />
                        </>
                    ) : null}
                </div>
            )}
        </section>
    );
}
