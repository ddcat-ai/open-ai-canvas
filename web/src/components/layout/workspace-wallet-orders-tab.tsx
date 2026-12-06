import { Button, Select, Skeleton } from "antd";
import { ChevronLeft, ChevronRight, CircleAlert, ReceiptText, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useState } from "react";

import { formatCredits } from "@/constant/credits";
import { formatPaymentAmount, listMyPaymentOrders, type MyPaymentOrder, type PaymentOrder, type MyPaymentOrderStatus } from "@/services/api/payments";

// 积分中心"我的订单"标签：本人支付订单（充值 + 订阅套餐）列表，支持按状态筛选。

type StatusFilter = "all" | "paid" | "pending" | "closed" | "failed";

const statusFilterOptions: Array<{ value: StatusFilter; label: string }> = [
    { value: "all", label: "全部" },
    { value: "paid", label: "已支付" },
    { value: "pending", label: "待支付" },
    { value: "closed", label: "已取消/关闭" },
    { value: "failed", label: "创建失败" },
];

const PAGE_SIZE = 8;

export function myPaymentOrderStatusLabel(status: MyPaymentOrderStatus) {
    switch (status) {
        case "credited":
            return "已支付";
        case "created":
        case "pending":
        case "closing":
            return "待支付";
        case "closed":
            return "已取消/关闭";
        case "create_failed":
            return "创建失败";
        default:
            return status;
    }
}

export function myPaymentOrderStatusTone(status: MyPaymentOrderStatus) {
    switch (status) {
        case "credited":
            return "is-success";
        case "created":
        case "pending":
        case "closing":
            return "is-warning";
        case "create_failed":
            return "is-error";
        default:
            return "is-muted";
    }
}

export function WorkspaceWalletOrdersTab({ onOpen, updatedOrder }: { onOpen: (id: string) => void; updatedOrder: PaymentOrder | null }) {
    const [status, setStatus] = useState<StatusFilter>("all");
    const [page, setPage] = useState(1);
    const [records, setRecords] = useState<MyPaymentOrder[]>([]);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState("");

    const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE));

    const load = useCallback(async (nextStatus: StatusFilter, nextPage: number, signal?: AbortSignal) => {
        setLoading(true);
        setError("");
        try {
            const result = await listMyPaymentOrders({ status: nextStatus, page: nextPage, pageSize: PAGE_SIZE, signal });
            setRecords(result.records);
            setTotal(result.total);
        } catch (cause) {
            if (signal?.aborted) return;
            setError(cause instanceof Error ? cause.message : "订单读取失败");
        } finally {
            if (!signal?.aborted) setLoading(false);
        }
    }, []);

    useEffect(() => {
        const controller = new AbortController();
        void load(status, page, controller.signal);
        return () => controller.abort();
    }, [load, page, status, updatedOrder]);

    const changeFilter = (value: StatusFilter) => {
        setStatus(value);
        setPage(1);
    };

    return (
        <div className="workspace-wallet-content is-orders">
            <div className="workspace-wallet-history-toolbar">
                <div>
                    <h3>我的订单</h3>
                    <p>充值与订阅套餐的支付订单记录；可继续付款、查询结果或关闭未支付订单。</p>
                </div>
                <Button type="text" icon={<RefreshCw />} loading={loading} onClick={() => void load(status, page)}>
                    刷新
                </Button>
            </div>

            <div className="workspace-wallet-orders-filter">
                <Select<StatusFilter> value={status} onChange={changeFilter} aria-label="按订单状态筛选" className="min-w-36" options={statusFilterOptions} />
                <span className="workspace-wallet-orders-total">共 {total} 笔</span>
            </div>

            <div className="workspace-wallet-history-scroll">
                {error ? (
                    <div className="workspace-wallet-inline-state is-error">
                        <CircleAlert />
                        <div>
                            <strong>订单加载失败</strong>
                            <span>{error}</span>
                        </div>
                        <Button onClick={() => void load(status, page)}>重试</Button>
                    </div>
                ) : loading && records.length === 0 ? (
                    <Skeleton active paragraph={{ rows: 5 }} />
                ) : records.length === 0 ? (
                    <div className="workspace-wallet-empty">
                        <ReceiptText />
                        <strong>还没有订单</strong>
                        <span>完成充值或开通套餐后，订单会显示在这里。</span>
                    </div>
                ) : (
                    <ul className="workspace-wallet-orders">
                        {records.map((order) => (
                            <li key={order.id} className="workspace-wallet-order">
                                <span className="workspace-wallet-order-kind" data-kind={order.orderKind}>
                                    {order.orderKind === "plan" ? "订阅" : order.productKind === "membership" ? "会员卡" : order.productKind === "storage" ? "扩容" : "充值"}
                                </span>
                                <div className="workspace-wallet-order-copy">
                                    <strong>{order.productName}</strong>
                                    <small>{new Date(order.createdAt).toLocaleString("zh-CN")}</small>
                                </div>
                                <div className="workspace-wallet-order-amount">
                                    <strong>{order.currency === "USD" || order.currency === "CNY" ? formatPaymentAmount(order.amountFen, order.currency) : [order.currency, (order.amountFen / 100).toFixed(2)].filter(Boolean).join(" ")}</strong>
                                    {order.orderKind === "credits" && order.productKind !== "storage" && order.creditsMicrocredits > 0 && order.status === "credited" ? <small>+{formatCredits(order.creditsMicrocredits, 6)} 积分</small> : null}
                                </div>
                                <span className={cnState(myPaymentOrderStatusTone(order.status))}>{myPaymentOrderStatusLabel(order.status)}</span>
                                <Button onClick={() => onOpen(order.id)}>{order.status === "pending" ? "继续付款" : "查看订单"}</Button>
                            </li>
                        ))}
                    </ul>
                )}
            </div>

            {total > PAGE_SIZE ? (
                <div className="workspace-wallet-pagination">
                    <span>
                        第 {page} / {totalPages} 页
                    </span>
                    <button
                        type="button"
                        disabled={page <= 1 || loading}
                        aria-label="上一页"
                        onClick={() => {
                            const next = page - 1;
                            setPage(next);
                        }}
                    >
                        <ChevronLeft />
                    </button>
                    <button
                        type="button"
                        disabled={page >= totalPages || loading}
                        aria-label="下一页"
                        onClick={() => {
                            const next = page + 1;
                            setPage(next);
                        }}
                    >
                        <ChevronRight />
                    </button>
                </div>
            ) : null}
        </div>
    );
}

function cnState(tone: string) {
    return `workspace-wallet-order-status ${tone}`;
}
