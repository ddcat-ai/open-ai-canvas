import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Descriptions, Form, Grid, Input, Pagination, Popover, Select, Skeleton, Table, Tabs, Tag, Upload } from "antd";
import { ArrowLeft, ArrowRight, Check, ChevronDown, ChevronRight, FileImage, Info, Pencil, RefreshCw, RotateCcw, Upload as UploadIcon, Wallet } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useSearchParams } from "react-router";
import { AppModal } from "@/components/ui/product/app-modal";
import {
    approvePromotionStatement,
    formatPromotionCredits,
    getPromotionCapPolicy,
    getPromotionPayout,
    getPromotionPendingCosts,
    getPromotionProof,
    getPromotionRefunds,
    getPromotionStatement,
    getPromotionStatements,
    promotionCents,
    promotionCurrentMonth,
    promotionDecimal,
    promotionParseCredits,
    promotionSpec,
    recordPromotionPayment,
    refreshPromotionStatement,
    refundPromotionConsumption,
    resolvePromotionCost,
    type PromotionPendingCost,
    type PromotionRefund,
    type PromotionStatement,
    type PromotionSummary,
} from "@/services/api/promotion";
import { useUserStore } from "@/stores/use-user-store";
import { formatBeijingTime } from "./format";
import { PromotionCapExplanation } from "./cap-explanation";
import { PromotionDebits } from "./debit-snapshots";
import { PromotionPayoutDetails } from "./payout-account";
import "./statements.css";

const statuses = { draft: "待审核", approved: "待打款", paid: "已打款", carried: "已结转" };
const colors = { draft: "default", approved: "gold", paid: "green", carried: "blue" };
const timeLabel = (v: string | null) => formatBeijingTime(v, "待处理");
const capability = (v: string) => ({ image: "图片", video: "视频", text: "文本", audio: "音频" }[v] || v || "未记录类型");

function formatMonthLabel(month: string): string {
    const match = /^(\d{4})-(\d{2})$/.exec(month);
    if (!match) return month;
    return `${match[1]} 年 ${Number(match[2])} 月`;
}

/** 规范人民币展示：至少两位小数，保留有效厘位（如 0.003 不截断为 0.00），带千分位与等宽对齐。 */
function formatYuan(raw: string | undefined | null, forceNegative = false): { text: string; isZero: boolean } {
    if (raw == null || raw === "") return { text: "¥0.00", isZero: true };
    const clean = promotionDecimal(String(raw).trim());
    const negative = forceNegative || clean.startsWith("-");
    const unsigned = clean.replace(/^-/, "");
    const [intRaw = "0", fracRaw = ""] = unsigned.split(".");
    const intNum = Number(intRaw);
    const intFormatted = Number.isFinite(intNum) ? intNum.toLocaleString("en-US") : intRaw;
    const frac = fracRaw.length >= 2 ? fracRaw : fracRaw.padEnd(2, "0");
    const isZero = /^0+$/.test(intRaw) && /^0*$/.test(fracRaw);
    const prefix = !isZero && negative ? "−¥" : "¥";
    return { text: `${prefix}${intFormatted}.${frac}`, isZero };
}

function MoneyCell({ value, bold = false, forceNegative = false }: { value: string; bold?: boolean; forceNegative?: boolean }) {
    const { text, isZero } = formatYuan(value, forceNegative);
    return (
        <span className={`${bold ? "font-semibold" : ""} ${isZero ? "text-muted-foreground" : "text-foreground"}`} style={{ fontVariantNumeric: "tabular-nums" }}>
            {text}
        </span>
    );
}

function price(row: PromotionSummary) {
    if (row.billingMode === "token") {
        return (
            <span>
                输入 {formatPromotionCredits(row.inputPriceMicrocredits)} / 输出 {formatPromotionCredits(row.outputPriceMicrocredits)} / 缓存{" "}
                {formatPromotionCredits(row.cachedPriceMicrocredits)}
                <small className="block text-muted-foreground">积分 / 百万 Token</small>
            </span>
        );
    }
    return `${formatPromotionCredits(row.unitPriceMicrocredits)} 积分/${row.billingMode === "per_second" ? "秒" : "次"}`;
}

export function PromotionStatementsPanel({
    partnerId,
    onDetailChange,
}: {
    partnerId?: string;
    onDetailChange?: (viewingDetail: boolean) => void;
}) {
    const actorId = useUserStore((s) => s.user?.id);
    const { message } = App.useApp();
    const cache = useQueryClient();
    const admin = Boolean(partnerId);
    const screens = Grid.useBreakpoint();
    const compact = !screens.md;
    const [month, setMonth] = useState(promotionCurrentMonth);
    const [listPage, setListPage] = useState(1);
    const [adminSelected, setAdminSelected] = useState<string>();
    const [searchParams, setSearchParams] = useSearchParams();
    const selected = admin ? adminSelected : searchParams.get("statement") || undefined;
    const panel = useRef<HTMLElement>(null);
    const [rowPage, setRowPage] = useState(1);
    const [refundPage, setRefundPage] = useState(1);
    const [costPage, setCostPage] = useState(1);
    const [costOrder, setCostOrder] = useState<PromotionPendingCost>();
    const [capExplanation, setCapExplanation] = useState<PromotionSummary>();
    const [busy, setBusy] = useState(false);
    const [approve, setApprove] = useState(false);
    const [payment, setPayment] = useState(false);
    const payout = useQuery({ queryKey: ["promotion-payout", actorId, partnerId], queryFn: () => getPromotionPayout(partnerId), enabled: admin && payment, retry: false });
    const [refund, setRefund] = useState(false);
    const [proof, setProof] = useState(false);
    const [proofURL, setProofURL] = useState<string>();
    const [proofError, setProofError] = useState("");
    const [proofFile, setProofFile] = useState<File>();
    const [requestID, setRequestID] = useState("");
    const [reviewModal, setReviewModal] = useState(false);
    const [paymentForm] = Form.useForm<{ paidAt: string; method: string; reference: string; note: string }>();
    const [refundForm] = Form.useForm<{ orderId: string; credits: string; reason: string }>();
    const [costForm] = Form.useForm<{ credits: string; reason: string }>();
    const policy = useQuery({ queryKey: ["promotion-cap-policy", actorId, admin], queryFn: () => getPromotionCapPolicy(admin), enabled: Boolean(actorId), retry: false });
    const list = useQuery({ queryKey: ["promotion-statements", actorId, partnerId, listPage], queryFn: () => getPromotionStatements(listPage, partnerId), enabled: Boolean(actorId), retry: false });
    const detail = useQuery({ queryKey: ["promotion-statement", actorId, admin, selected, rowPage], queryFn: () => getPromotionStatement(selected!, rowPage, admin), enabled: Boolean(actorId && selected), retry: false });
    const adjustments = useQuery({ queryKey: ["promotion-refunds", actorId, admin, selected, refundPage], queryFn: () => getPromotionRefunds(selected!, refundPage, admin), enabled: Boolean(actorId && selected), retry: false });
    const statement = detail.error ? undefined : detail.data?.statement;
    const paidPayout = useQuery({ queryKey: ["promotion-paid-payout", actorId, partnerId, statement?.payoutAccountId], queryFn: () => getPromotionPayout(partnerId, statement!.payoutAccountId), enabled: Boolean(statement?.payoutAccountId), retry: false });
    const pendingCosts = useQuery({ queryKey: ["promotion-pending-costs", actorId, selected, costPage], queryFn: () => getPromotionPendingCosts(selected!, costPage), enabled: Boolean(admin && actorId && selected && statement && (statement.pendingOrderCount > 0 || statement.downlinePending)), retry: false });

    useEffect(() => {
        onDetailChange?.(Boolean(selected));
        return () => onDetailChange?.(false);
    }, [selected, onDetailChange]);

    useEffect(() => {
        if (!proof || !selected) return;
        const controller = new AbortController();
        let url = "";
        setProofError("");
        setProofURL(undefined);
        void getPromotionProof(selected, admin, controller.signal)
            .then((blob) => {
                if (controller.signal.aborted) return;
                url = URL.createObjectURL(blob);
                setProofURL(url);
            })
            .catch((error) => {
                if (!controller.signal.aborted) setProofError(error instanceof Error ? error.message : "凭证读取失败");
            });
        return () => {
            controller.abort();
            if (url) URL.revokeObjectURL(url);
        };
    }, [proof, selected, admin, actorId]);

    function choose(id?: string) {
        if (admin) setAdminSelected(id);
        else
            setSearchParams((previous) => {
                const next = new URLSearchParams(previous);
                if (id) next.set("statement", id);
                else next.delete("statement");
                return next;
            });
    }

    useEffect(() => {
        setRowPage(1);
        setRefundPage(1);
        setCostPage(1);
        setCostOrder(undefined);
        setProof(false);
        setCapExplanation(undefined);
        if (!admin) {
            panel.current?.closest(".app-workspace-scroll")?.scrollTo({ top: 0 });
            panel.current?.focus({ preventScroll: true });
        }
    }, [selected, admin]);

    async function invalidate() {
        await cache.invalidateQueries({ queryKey: ["promotion-statements", actorId] });
        await cache.invalidateQueries({ queryKey: ["promotion-statement", actorId] });
        await cache.invalidateQueries({ queryKey: ["promotion-refunds", actorId] });
        await cache.invalidateQueries({ queryKey: ["promotion-pending-costs", actorId] });
    }

    async function action(work: () => Promise<void>) {
        setBusy(true);
        try {
            await work();
            await invalidate();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "操作失败");
        } finally {
            setBusy(false);
        }
    }

    const capButton = (row: PromotionSummary) => (
        <Button size="small" type="link" className="!h-auto !p-0 text-xs" icon={<Info className="size-3" />} onClick={() => setCapExplanation(row)}>
            已达上限
        </Button>
    );

    const rulesContent = (
        <div className="max-w-xs space-y-2 text-xs leading-relaxed text-muted-foreground">
            <p className="font-medium text-foreground">收益计算规则</p>
            <p>
                {policy.data?.enabled
                    ? `按实际消费比例计提，单笔最高不超过毛利的 ${policy.data.profitBasisPoints / 100}%，超出部分不计入。`
                    : "按实际消费比例计提。"}
            </p>
            <p>下级分成已在计算「退款前收益」时扣除，不再重复扣减；退款按原单重新核算后扣回差额。换算基准：10 积分 = 1 元。</p>
        </div>
    );

    const cleanSummaryColumns = [
        {
            title: "客户 / 模型",
            key: "model",
            render: (_: unknown, row: PromotionSummary) => (
                <div className="min-w-0">
                    <div className="font-medium text-foreground break-all">{row.model || "未记录模型"}</div>
                    <div className="text-xs text-muted-foreground">
                        {row.customerLabel} · {capability(row.capability)}
                        {row.role === "downline_share" ? " · 划给下级" : ""}
                    </div>
                </div>
            ),
        },
        ...(!compact
            ? [
                  {
                      title: "消费用量",
                      key: "usage",
                      width: 150,
                      render: (_: unknown, row: PromotionSummary) =>
                          row.role === "downline_share" ? (
                              <span className="text-muted-foreground">—</span>
                          ) : (
                              <div>
                                  <div className="text-sm">{formatPromotionCredits(row.microcredits)} 积分</div>
                                  <div className="text-xs text-muted-foreground">{row.orderCount} 次调用</div>
                              </div>
                          ),
                  },
                  {
                      title: "返利比例",
                      dataIndex: "rateBasisPoints",
                      width: 96,
                      align: "right" as const,
                      render: (v: number, row: PromotionSummary) => (row.role === "downline_share" ? "—" : `${v / 100}%`),
                  },
                  {
                      title: "封顶调整",
                      key: "cap",
                      width: 120,
                      align: "right" as const,
                      render: (_: unknown, row: PromotionSummary) => {
                          if (row.role === "downline_share") return <span className="text-muted-foreground">—</span>;
                          if (row.capState === "pending_cost") return <Tag color="gold">待核算</Tag>;
                          return (
                              <div className="flex flex-col items-end gap-0.5">
                                  <MoneyCell value={row.capReductionYuan} forceNegative />
                                  {row.capState === "capped" ? capButton(row) : null}
                              </div>
                          );
                      },
                  },
              ]
            : []),
        {
            title: "计入收益",
            key: "commission",
            width: 130,
            align: "right" as const,
            render: (_: unknown, row: PromotionSummary) =>
                row.capState === "pending_cost" ? (
                    <Tag color="gold">待核算</Tag>
                ) : (
                    <MoneyCell value={row.commissionYuan} bold forceNegative={row.role === "downline_share"} />
                ),
        },
    ];

    const summaryItems = detail.data?.items || [];

    return (
        <section ref={panel} tabIndex={-1} aria-label={selected ? "月度收益详情" : "月度账单列表"} className="promotion-statements min-w-0 space-y-5 outline-none">
            {!selected ? (
                <>
                    {policy.error ? <Alert type="error" showIcon title={policy.error.message} /> : null}
                    <div className="flex flex-wrap items-center justify-between gap-3">
                        <div className="flex items-center gap-2.5">
                            <h2 className="text-base font-semibold">月度账单</h2>
                            <Popover content={rulesContent} trigger="click" placement="bottomLeft">
                                <button type="button" className="promo-ghost-pill !h-7 !px-2.5 !text-xs">
                                    <Info className="size-3.5" />
                                    <span>收益规则</span>
                                </button>
                            </Popover>
                        </div>
                        <div className="flex flex-wrap items-center gap-2">
                            {admin ? (
                                <>
                                    <Input aria-label="汇总月份" type="month" size="small" className="!w-36" value={month} onChange={(e) => setMonth(e.target.value)} />
                                    <Button
                                        type="primary"
                                        size="small"
                                        loading={busy}
                                        disabled={!/^\d{4}-\d{2}$/.test(month)}
                                        onClick={() =>
                                            void action(async () => {
                                                const row = await refreshPromotionStatement(partnerId!, month);
                                                choose(row.id);
                                                message.success("汇总已更新");
                                            })
                                        }
                                    >
                                        更新汇总
                                    </Button>
                                    <Button
                                        size="small"
                                        type="text"
                                        icon={<RotateCcw className="size-3.5" />}
                                        onClick={() => {
                                            setRequestID(crypto.randomUUID());
                                            refundForm.resetFields();
                                            setRefund(true);
                                        }}
                                    >
                                        关联退款
                                    </Button>
                                </>
                            ) : null}
                            <button
                                type="button"
                                className="promo-ghost-pill promo-ghost-pill-icon"
                                aria-label="刷新账单列表"
                                title="刷新账单列表"
                                onClick={() => void invalidate()}
                            >
                                <RefreshCw className={`size-3.5 ${list.isFetching ? "animate-spin" : ""}`} />
                            </button>
                        </div>
                    </div>

                    {list.error ? <Alert showIcon type="error" title={list.error.message} /> : null}

                    {!admin && compact ? (
                        <div className="promotion-months-mobile">
                            {list.isPending ? (
                                <Skeleton active />
                            ) : !list.data?.items.length ? (
                                <p className="text-sm text-muted-foreground">暂无月度账单</p>
                            ) : (
                                list.data.items.map((row) => (
                                    <article key={row.id} className="promotion-month-card">
                                        <header>
                                            <h3 className="font-semibold">{formatMonthLabel(row.month)}</h3>
                                            <Tag color={colors[row.status]}>{statuses[row.status]}</Tag>
                                        </header>
                                        <dl>
                                            <div>
                                                <dt>退款前收益</dt>
                                                <dd>
                                                    <MoneyCell value={row.commissionYuan} />
                                                </dd>
                                            </div>
                                            <div>
                                                <dt>应结收益</dt>
                                                <dd>{row.status === "draft" ? "待审核" : <MoneyCell value={promotionCents(row.payableCents)} bold />}</dd>
                                            </div>
                                        </dl>
                                        <Button block icon={<ArrowRight className="size-4" />} onClick={() => choose(row.id)}>
                                            查看账单
                                        </Button>
                                    </article>
                                ))
                            )}
                            <Pagination size="small" current={listPage} pageSize={12} total={list.data?.total || 0} onChange={setListPage} showSizeChanger={false} hideOnSinglePage />
                        </div>
                    ) : !list.isFetching && !(list.data?.items?.length) ? (
                        <div className="promo-empty">
                            <span className="promo-empty-title">暂无月度账单</span>
                            <span className="text-xs">归属客户产生有效消费后，系统将按月自动汇总账单</span>
                        </div>
                    ) : (
                        <Table<PromotionStatement>
                            size="middle"
                            rowKey="id"
                            loading={list.isFetching}
                            dataSource={list.error ? [] : list.data?.items || []}
                            pagination={{ current: listPage, pageSize: 12, total: list.data?.total || 0, onChange: setListPage, showSizeChanger: false, hideOnSinglePage: true }}
                            locale={{ emptyText: "暂无月度账单" }}
                            columns={[
                                {
                                    title: "账单月份",
                                    dataIndex: "month",
                                    render: (v: string, row) => (
                                        <button type="button" className="font-medium text-foreground hover:text-primary" onClick={() => choose(row.id)}>
                                            {formatMonthLabel(v)}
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
                                    render: (v: string) => <MoneyCell value={v} />,
                                },
                                {
                                    title: "下级分成",
                                    dataIndex: "downlineYuan",
                                    align: "right",
                                    render: (v: string) => <MoneyCell value={v} />,
                                },
                                {
                                    title: "应结收益",
                                    align: "right",
                                    render: (_, row) =>
                                        row.status === "draft" ? (
                                            <span className="text-xs text-muted-foreground">待审核</span>
                                        ) : (
                                            <MoneyCell value={promotionCents(row.payableCents)} bold />
                                        ),
                                },
                                {
                                    title: "状态",
                                    dataIndex: "status",
                                    width: 100,
                                    render: (v: PromotionStatement["status"]) => <Tag color={colors[v]}>{statuses[v]}</Tag>,
                                },
                                {
                                    title: "操作",
                                    key: "action",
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
                <section className="min-w-0 space-y-6">
                    <div className="flex flex-wrap items-center justify-between gap-3">
                        <Button type="text" className="!px-1" icon={<ArrowLeft className="size-4" />} onClick={() => choose(undefined)}>
                            返回月度结算
                        </Button>
                        <div className="flex flex-wrap items-center gap-2">
                            {admin ? (
                                <Button size="small" type="text" onClick={() => setReviewModal(true)}>
                                    待核对订单
                                </Button>
                            ) : null}
                            <Select
                                aria-label="切换账单月份"
                                size="small"
                                className="!w-44"
                                value={selected}
                                onChange={choose}
                                options={(list.data?.items.some((row) => row.id === selected) ? list.data.items : [...(statement ? [statement] : []), ...(list.data?.items || [])]).map((row) => ({
                                    value: row.id,
                                    label: `${formatMonthLabel(row.month)} · ${statuses[row.status]}`,
                                }))}
                            />
                        </div>
                    </div>

                    {detail.isPending ? <Skeleton active paragraph={{ rows: 5 }} /> : null}
                    {detail.error ? (
                        <Alert showIcon type="error" title={detail.error.message} action={<Button onClick={() => void detail.refetch()}>重试</Button>} />
                    ) : null}

                    {statement ? (
                        <>
                            <div className="flex flex-wrap items-start justify-between gap-4">
                                <div className="space-y-1">
                                    <div className="flex flex-wrap items-center gap-2.5">
                                        <h3 className="text-xl font-semibold">{formatMonthLabel(statement.month)}收益账单</h3>
                                        <Tag color={colors[statement.status]}>{statuses[statement.status]}</Tag>
                                    </div>
                                    <div className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
                                        <span>统计截至 {timeLabel(statement.cutoffAt)}（北京时间）</span>
                                        <Popover content={rulesContent} trigger="click" placement="bottomLeft">
                                            <button type="button" className="inline-flex items-center gap-1 text-primary hover:underline">
                                                <Info className="size-3" />
                                                <span>查看计算规则</span>
                                            </button>
                                        </Popover>
                                    </div>
                                </div>
                                <div className="flex flex-wrap items-center gap-2">
                                    {admin && statement.status === "draft" ? (
                                        <Button
                                            type="primary"
                                            icon={<Check className="size-4" />}
                                            disabled={statement.month >= promotionCurrentMonth() || statement.pendingOrderCount > 0 || statement.downlinePending}
                                            onClick={() => setApprove(true)}
                                        >
                                            审核通过
                                        </Button>
                                    ) : null}
                                    {admin && statement.status === "approved" ? (
                                        <Button
                                            type="primary"
                                            icon={<Wallet className="size-4" />}
                                            onClick={() => {
                                                paymentForm.resetFields();
                                                setProofFile(undefined);
                                                setPayment(true);
                                            }}
                                        >
                                            登记已打款
                                        </Button>
                                    ) : null}
                                    {statement.status === "paid" && statement.hasPaymentProof ? (
                                        <Button icon={<FileImage className="size-4" />} onClick={() => setProof(true)}>
                                            查看打款凭证
                                        </Button>
                                    ) : null}
                                </div>
                            </div>

                            {statement.pendingOrderCount > 0 || statement.downlinePending ? (
                                <Alert
                                    type="warning"
                                    showIcon
                                    title={`本级待核算订单 ${statement.pendingOrderCount} 笔${statement.downlinePending ? "，另有下级分成待核算" : ""}。需补录成本并更新汇总后再审核。`}
                                />
                            ) : null}

                            <div className="promo-hero-strip !pb-5">
                                <div className="promo-metrics">
                                    <div className="promo-metric">
                                        <span className="promo-metric-label">{statement.status === "paid" ? "已打款金额" : "本月应结收益"}</span>
                                        <span className="promo-metric-value">
                                            {statement.status === "draft" ? (
                                                <span className="text-lg font-medium text-muted-foreground">待审核</span>
                                            ) : (
                                                formatYuan(promotionCents(statement.payableCents)).text
                                            )}
                                        </span>
                                    </div>
                                    <div className="promo-metric">
                                        <span className="promo-metric-label">退款前收益</span>
                                        <span className="promo-metric-value">
                                            {formatYuan(statement.commissionYuan).text}
                                            {!formatYuan(statement.downlineYuan).isZero ? (
                                                <span className="promo-metric-sub">已扣下级 {formatYuan(statement.downlineYuan).text}</span>
                                            ) : null}
                                        </span>
                                    </div>
                                    <div className="promo-metric">
                                        <span className="promo-metric-label">退款调整</span>
                                        <span className="promo-metric-value">{formatYuan(statement.adjustmentYuan).text}</span>
                                    </div>
                                    <div className="promo-metric">
                                        <span className="promo-metric-label">上期结转</span>
                                        <span className="promo-metric-value">
                                            {statement.status === "draft" ? (
                                                <span className="text-lg font-medium text-muted-foreground">审核时确认</span>
                                            ) : (
                                                formatYuan(statement.carryInYuan).text
                                            )}
                                        </span>
                                    </div>
                                </div>
                            </div>

                            <Tabs
                                key={selected}
                                items={[
                                    {
                                        key: "summary",
                                        label: "消费汇总",
                                        children:
                                            !detail.isFetching && summaryItems.length === 0 ? (
                                                <div className="promo-empty">
                                                    <span className="promo-empty-title">暂无消费记录</span>
                                                    <span className="text-xs">本月尚未产生符合结算条件的消费订单</span>
                                                </div>
                                            ) : (
                                                <Table<PromotionSummary>
                                                    className="promotion-summary-table"
                                                    size="middle"
                                                    rowKey="id"
                                                    loading={detail.isFetching}
                                                    dataSource={summaryItems}
                                                    columns={cleanSummaryColumns}
                                                    expandable={{
                                                        columnTitle: "",
                                                        columnWidth: 44,
                                                        expandIcon: ({ expanded, onExpand, record }) => (
                                                            <Button
                                                                type="text"
                                                                size="small"
                                                                aria-label={`${expanded ? "收起" : "展开"}计费明细`}
                                                                icon={expanded ? <ChevronDown className="size-4" /> : <ChevronRight className="size-4" />}
                                                                onClick={(event) => onExpand(record, event)}
                                                            />
                                                        ),
                                                        expandedRowRender: (row) =>
                                                            row.role === "downline_share" ? (
                                                                <p className="text-xs text-muted-foreground">此行为划给下级的分成扣减，已包含在本月退款前收益中，不重复扣除。</p>
                                                            ) : (
                                                                <Descriptions
                                                                    size="small"
                                                                    column={{ xs: 1, md: 3 }}
                                                                    items={[
                                                                        { key: "spec", label: "规格", children: promotionSpec(row.usageSpecJson) },
                                                                        { key: "price", label: "历史单价", children: price(row) },
                                                                        { key: "multiplier", label: "消费倍率", children: row.multiplierBasisPoints ? `${row.multiplierBasisPoints / 10000}` : "—" },
                                                                        {
                                                                            key: "usage",
                                                                            label: "详细用量",
                                                                            children:
                                                                                row.billingMode === "token"
                                                                                    ? `输入 ${row.inputTokens} / 输出 ${row.outputTokens} / 缓存 ${row.cachedTokens} Token`
                                                                                    : row.billingMode === "per_second"
                                                                                      ? `计费 ${row.quantity} 秒`
                                                                                      : `实扣 ${formatPromotionCredits(row.fixedAmountMicrocredits)} 积分/次`,
                                                                        },
                                                                        { key: "nominal", label: "按比例返利", children: formatYuan(row.nominalYuan).text },
                                                                        {
                                                                            key: "limit",
                                                                            label: "毛利封顶",
                                                                            children:
                                                                                row.capState === "uncapped"
                                                                                    ? "未启用"
                                                                                    : row.capState === "pending_cost"
                                                                                      ? "待核算"
                                                                                      : `上限 ${formatYuan(row.capLimitYuan).text}（毛利 ${row.profitBasisPoints / 100}%）`,
                                                                        },
                                                                    ]}
                                                                />
                                                            ),
                                                    }}
                                                    pagination={{ current: rowPage, pageSize: 15, total: detail.data?.total || 0, showSizeChanger: false, hideOnSinglePage: true, onChange: setRowPage }}
                                                />
                                            ),
                                    },
                                    ...(admin
                                        ? [
                                              {
                                                  key: "debits",
                                                  label: "消费订单",
                                                  children: <PromotionDebits scope={{ kind: "statement", statementId: statement.id, cutoffAt: statement.cutoffAt }} />,
                                              },
                                          ]
                                        : []),
                                    {
                                        key: "refunds",
                                        label: `退款调整${adjustments.data?.total ? ` (${adjustments.data.total})` : ""}`,
                                        children: (
                                            <>
                                                {adjustments.error ? <Alert type="error" title={adjustments.error.message} /> : null}
                                                {!adjustments.isFetching && !(adjustments.data?.items?.length) ? (
                                                    <div className="promo-empty">
                                                        <span className="promo-empty-title">暂无退款调整</span>
                                                        <span className="text-xs">本账期没有关联的消费退款记录</span>
                                                    </div>
                                                ) : (
                                                    <Table
                                                        size="middle"
                                                        rowKey="id"
                                                        loading={adjustments.isFetching}
                                                        dataSource={adjustments.error ? [] : adjustments.data?.items || []}
                                                        pagination={{ current: refundPage, pageSize: 10, total: adjustments.data?.total || 0, showSizeChanger: false, hideOnSinglePage: true, onChange: setRefundPage }}
                                                        columns={[
                                                            { title: "客户", dataIndex: "customerLabel" },
                                                            { title: "原账期", dataIndex: "originalMonth", render: formatMonthLabel },
                                                            { title: "退回积分", dataIndex: "microcredits", align: "right", render: formatPromotionCredits },
                                                            {
                                                                title: "收益调整",
                                                                key: "amount",
                                                                align: "right",
                                                                render: (_: unknown, row: PromotionRefund) =>
                                                                    row.calculationPending ? "待核算" : <MoneyCell value={row.commissionYuan} forceNegative />,
                                                            },
                                                            {
                                                                title: "状态",
                                                                key: "included",
                                                                render: (_: unknown, row: PromotionRefund) => (
                                                                    <Tag color={row.included ? "default" : "gold"}>
                                                                        {row.calculationPending ? "待核算" : row.included ? "已计入" : "待下次汇总"}
                                                                    </Tag>
                                                                ),
                                                            },
                                                            { title: "原因", dataIndex: "reason" },
                                                            { title: "时间", dataIndex: "createdAt", render: timeLabel },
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
                                            <div className="space-y-5">
                                                {statement.payoutAccountId ? (
                                                    <section>
                                                        <h3 className="mb-3 text-sm font-semibold">本次打款收款资料</h3>
                                                        {paidPayout.error ? (
                                                            <Alert type="error" title={paidPayout.error.message} />
                                                        ) : paidPayout.data ? (
                                                            <PromotionPayoutDetails row={paidPayout.data} partnerId={partnerId} />
                                                        ) : (
                                                            <p className="text-sm text-muted-foreground">正在加载收款资料…</p>
                                                        )}
                                                    </section>
                                                ) : null}
                                                <Descriptions
                                                    size="small"
                                                    column={{ xs: 1, md: 2 }}
                                                    items={[
                                                        { key: "nominal", label: "按比例返利", children: formatYuan(statement.nominalYuan).text },
                                                        { key: "cap", label: "封顶扣减", children: `${formatYuan(statement.capReductionYuan, true).text}（${statement.cappedOrderCount} 笔）` },
                                                        { key: "pending", label: "待核算收益", children: `${formatYuan(statement.pendingYuan).text}（${statement.pendingOrderCount} 笔）` },
                                                        { key: "next", label: "下期结转", children: statement.status === "draft" ? "审核时确认" : formatYuan(statement.carryOutYuan).text },
                                                        { key: "approved", label: "审核时间", children: timeLabel(statement.approvedAt) },
                                                        { key: "updated", label: "账单更新", children: timeLabel(statement.calculatedAt) },
                                                    ]}
                                                />
                                                {statement.status === "paid" ? (
                                                    <Descriptions
                                                        size="small"
                                                        column={{ xs: 1, md: 2 }}
                                                        items={[
                                                            { key: "time", label: "打款时间", children: timeLabel(statement.paidAt) },
                                                            { key: "method", label: "支付方式", children: statement.paymentMethod },
                                                            { key: "ref", label: "流水号", children: <span className="break-all font-mono">{statement.paymentReference}</span> },
                                                            { key: "note", label: "备注", children: statement.paymentNote || "无" },
                                                            {
                                                                key: "proof",
                                                                label: "打款凭证",
                                                                children: statement.hasPaymentProof ? (
                                                                    <Button size="small" icon={<FileImage className="size-3.5" />} onClick={() => setProof(true)}>
                                                                        查看打款凭证
                                                                    </Button>
                                                                ) : (
                                                                    "未上传"
                                                                ),
                                                            },
                                                        ]}
                                                    />
                                                ) : (
                                                    <p className="text-sm text-muted-foreground">
                                                        {statement.status === "approved"
                                                            ? "账单已审核，等待线下打款。"
                                                            : statement.status === "carried"
                                                              ? "本期金额已结转至下月。"
                                                              : "账单尚未审核，最终结算金额待确认。"}
                                                    </p>
                                                )}
                                            </div>
                                        ),
                                    },
                                    ...(admin && (statement.pendingOrderCount > 0 || statement.downlinePending)
                                        ? [
                                              {
                                                  key: "costs",
                                                  label: `待核算成本${pendingCosts.data ? ` (${pendingCosts.data.total})` : ""}`,
                                                  children: (
                                                      <div className="space-y-3">
                                                          <div className="promo-note-bar">
                                                              <span>以下订单缺少上游成本记录，补录并更新汇总后即可审核账单。</span>
                                                          </div>
                                                          {pendingCosts.error ? <Alert type="error" title={pendingCosts.error.message} /> : null}
                                                          <Table<PromotionPendingCost>
                                                              size="middle"
                                                              rowKey="orderId"
                                                              loading={pendingCosts.isFetching}
                                                              dataSource={pendingCosts.error ? [] : pendingCosts.data?.items || []}
                                                              pagination={{ current: costPage, pageSize: 10, total: pendingCosts.data?.total || 0, showSizeChanger: false, hideOnSinglePage: true, onChange: setCostPage }}
                                                              columns={[
                                                                  {
                                                                      title: "客户 / 模型",
                                                                      render: (_, row) => (
                                                                          <>
                                                                              <div className="font-medium">{row.customerLabel}</div>
                                                                              <div className="text-xs text-muted-foreground break-all">{row.model}</div>
                                                                          </>
                                                                      ),
                                                                  },
                                                                  { title: "消费积分", dataIndex: "microcredits", align: "right", render: formatPromotionCredits },
                                                                  { title: "结算时间", dataIndex: "settledAt", render: timeLabel },
                                                                  {
                                                                      title: "操作",
                                                                      align: "right",
                                                                      render: (_, row) => (
                                                                          <Button
                                                                              size="small"
                                                                              icon={<Pencil className="size-3.5" />}
                                                                              onClick={() => {
                                                                                  costForm.resetFields();
                                                                                  setCostOrder(row);
                                                                              }}
                                                                          >
                                                                              补录成本
                                                                          </Button>
                                                                      ),
                                                                  },
                                                              ]}
                                                          />
                                                      </div>
                                                  ),
                                              },
                                          ]
                                        : []),
                                ]}
                            />
                        </>
                    ) : null}
                </section>
            )}

            <AppModal title="待核对付款归属订单（全局）" open={reviewModal} onCancel={() => setReviewModal(false)} footer={null} width={1040} destroyOnHidden>
                {reviewModal ? <PromotionDebits scope={{ kind: "review" }} /> : null}
            </AppModal>

            <PromotionCapExplanation row={capExplanation} month={statement?.month} onClose={() => setCapExplanation(undefined)} />

            <AppModal
                title="审核月账单"
                open={approve}
                onCancel={() => !busy && setApprove(false)}
                confirmLoading={busy}
                okText="确认审核"
                onOk={() =>
                    statement &&
                    void action(async () => {
                        await approvePromotionStatement(statement.id, statement.version);
                        setApprove(false);
                        message.success("账单已审核");
                    })
                }
            >
                <p>
                    {statement ? formatMonthLabel(statement.month) : ""} · 退款前收益 {statement ? formatYuan(statement.commissionYuan).text : ""} · 退款调整{" "}
                    {statement ? formatYuan(statement.adjustmentYuan).text : ""}
                </p>
                <p className="mt-3 text-muted-foreground">审核后账单金额固定。上期余数或退款扣回一并计入，不足一分钱的部分结转下月。</p>
            </AppModal>

            <AppModal title="补录订单成本" open={Boolean(costOrder)} onCancel={() => !busy && setCostOrder(undefined)} confirmLoading={busy} okText="确认成本并重新核算" onOk={() => costForm.submit()}>
                <p className="mb-1 break-all font-medium">
                    {costOrder?.customerLabel} · {costOrder?.model}
                </p>
                <p className="mb-4 break-all font-mono text-xs text-muted-foreground">{costOrder?.orderId}</p>
                <Form
                    form={costForm}
                    layout="vertical"
                    onFinish={(values) =>
                        partnerId &&
                        costOrder &&
                        void action(async () => {
                            await resolvePromotionCost(partnerId, {
                                orderId: costOrder.orderId,
                                microcredits: promotionParseCredits(values.credits, true),
                                reason: values.reason.trim(),
                            });
                            setCostOrder(undefined);
                            setCostPage(1);
                            message.success("成本已确认，相关返利与退款已重新核算");
                        })
                    }
                >
                    <Form.Item name="credits" label="该笔订单的上游成本（积分）" extra="10 积分 = 1 元；确认无成本时可填 0。" rules={[{ required: true }]}>
                        <Input inputMode="decimal" />
                    </Form.Item>
                    <Form.Item name="reason" label="核对依据（仅管理员可见）" rules={[{ required: true, whitespace: true }]}>
                        <Input.TextArea maxLength={200} rows={3} />
                    </Form.Item>
                    <Alert type="warning" showIcon title="确认后保存为该订单的历史成本，不随以后调价或客户退款自动改变。" />
                </Form>
            </AppModal>

            <AppModal
                title="登记线下打款"
                open={payment}
                onCancel={() => !busy && setPayment(false)}
                confirmLoading={busy}
                okButtonProps={{ disabled: payout.isFetching || payout.isError || payout.data?.status !== "approved" }}
                okText="确认已打款"
                onOk={() => paymentForm.submit()}
            >
                <p className="mb-4 font-semibold">
                    {statement ? formatMonthLabel(statement.month) : ""} · 实付 {statement ? formatYuan(promotionCents(statement.payableCents)).text : ""}
                </p>
                {payout.data?.status === "approved" ? (
                    <div className="mb-4">
                        <PromotionPayoutDetails row={payout.data} partnerId={partnerId} />
                    </div>
                ) : (
                    <Alert className="mb-4" type="warning" showIcon title={payout.isFetching ? "正在核对收款资料" : payout.error?.message || "请先在收款资料中完成审核，再登记打款"} />
                )}
                <Form
                    form={paymentForm}
                    layout="vertical"
                    onFinish={(values) =>
                        statement &&
                        void action(async () => {
                            if (payout.data?.status !== "approved") throw new Error("请先审核收款资料");
                            const data = new FormData();
                            data.set("payoutAccountId", payout.data.id);
                            data.set("version", String(statement.version));
                            data.set("amountCents", statement.payableCents);
                            data.set("paidAt", new Date(values.paidAt).toISOString());
                            data.set("method", values.method);
                            data.set("reference", values.reference);
                            data.set("note", values.note || "");
                            if (proofFile) data.set("proof", proofFile);
                            await recordPromotionPayment(statement.id, data);
                            setPayment(false);
                            message.success("已登记打款，推广者可查看结算信息");
                        })
                    }
                >
                    <Form.Item name="paidAt" label="实际打款时间（当前设备时区）" rules={[{ required: true }]}>
                        <Input type="datetime-local" />
                    </Form.Item>
                    <Form.Item name="method" label="支付方式" rules={[{ required: true }]}>
                        <Select options={["银行转账", "支付宝", "微信支付", "其他"].map((value) => ({ value, label: value }))} />
                    </Form.Item>
                    <Form.Item name="reference" label="交易流水号" rules={[{ required: true, whitespace: true }]}>
                        <Input maxLength={120} />
                    </Form.Item>
                    <Form.Item name="note" label="备注">
                        <Input.TextArea maxLength={500} rows={2} />
                    </Form.Item>
                    <Form.Item label="打款凭证（选填）" extra="PNG / JPEG，最多 2MB">
                        <Upload
                            accept="image/png,image/jpeg"
                            maxCount={1}
                            disabled={busy}
                            fileList={proofFile ? [{ uid: "promotion-proof", name: proofFile.name }] : []}
                            beforeUpload={(file) => {
                                if (!["image/png", "image/jpeg"].includes(file.type) || file.size <= 0 || file.size > 2 * 1024 * 1024) {
                                    message.error("凭证应为不超过 2MB 的 PNG 或 JPEG 图片");
                                    return Upload.LIST_IGNORE;
                                }
                                setProofFile(file);
                                return false;
                            }}
                            onRemove={() => {
                                setProofFile(undefined);
                            }}
                        >
                            <Button icon={<UploadIcon className="size-4" />} disabled={busy}>
                                上传截图或回执
                            </Button>
                        </Upload>
                    </Form.Item>
                </Form>
            </AppModal>

            <AppModal title="已结算消费退款" open={refund} onCancel={() => !busy && setRefund(false)} confirmLoading={busy} okText="确认退回积分" onOk={() => refundForm.submit()}>
                <Form
                    form={refundForm}
                    layout="vertical"
                    onFinish={(values) =>
                        partnerId &&
                        void action(async () => {
                            await refundPromotionConsumption(partnerId, {
                                orderId: values.orderId.trim(),
                                requestId: requestID,
                                microcredits: promotionParseCredits(values.credits),
                                reason: values.reason.trim(),
                            });
                            setRefund(false);
                            message.success("积分已退回，返利调整已记录");
                        })
                    }
                >
                    <Form.Item name="orderId" label="原消费账单编号" rules={[{ required: true, whitespace: true }]}>
                        <Input maxLength={80} />
                    </Form.Item>
                    <Form.Item name="credits" label="退回积分" rules={[{ required: true }]}>
                        <Input inputMode="decimal" />
                    </Form.Item>
                    <Form.Item name="reason" label="退款原因（推广者可见）" rules={[{ required: true, whitespace: true }]}>
                        <Input.TextArea rows={3} maxLength={500} />
                    </Form.Item>
                    <Alert type="warning" showIcon title="确认后将实际退回客户积分，并扣回对应返利。已审核账期的调整计入当前月份。" />
                </Form>
            </AppModal>

            <AppModal title={`${statement ? formatMonthLabel(statement.month) : ""} 打款凭证`} open={proof} onCancel={() => setProof(false)} footer={null} width={760}>
                {proofError ? <Alert type="error" title={proofError} /> : proofURL ? <img src={proofURL} alt="该月账单的打款凭证" className="max-h-[70vh] w-full object-contain" /> : <p>正在读取凭证</p>}
            </AppModal>
        </section>
    );
}
