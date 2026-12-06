import { App, Button, Skeleton } from "antd";
import { Check, CircleAlert, CreditCard, Gem, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { PaymentCheckoutCode } from "@/components/payment-checkout-code";
import { BenefitHelpMark } from "@/components/subscription/benefit-help-mark";
import { AppModal } from "@/components/ui/product/app-modal";
import { formatCredits } from "@/constant/credits";
import { announceSubscriptionUpdated, useSubscriptionQuota } from "@/hooks/use-subscription-quota";
import { benefitSummaryQuotaLabels, formatPlanPrice, planBenefitItems, planHasDiscount, planTagTone, type BenefitSummaryItem } from "@/lib/subscription-display";
import { cn } from "@/lib/utils";
import { paymentOptionsFromProviders } from "@/lib/payment-options";
import { paymentProviderLabel } from "@/lib/payment-provider-label";
import { closePaymentOrder, queryPaymentOrder, refreshPaymentCheckout, formatPaymentAmount, type PaymentOrder, type PaymentProvider } from "@/services/api/payments";
import { createSubscriptionOrder, listSubscriptionPlans, type PlanQuotaConfig, type PublicSubscriptionPlan, type PublicSubscriptionPlanSpec } from "@/services/api/subscriptions";
import { useBillingCopy } from "@/hooks/use-billing-copy";
import { useUserStore } from "@/stores/use-user-store";

// 积分中心"订阅套餐"标签页：套餐卡片网格（规格选择 + 购买）。
// 0 元规格直接开通；付费规格生成 plan 支付订单并复用现有收银弹窗交互。

export function SubscriptionPlansTab({ providers, providersLoading, initialSpecId = "", autoCheckout = false }: { providers: PaymentProvider[]; providersLoading: boolean; initialSpecId?: string; autoCheckout?: boolean }) {
    const { message } = App.useApp();
    const { data: billingCopy } = useBillingCopy();
    const user = useUserStore((state) => state.user);
    const { summary, refresh } = useSubscriptionQuota(user?.id, Boolean(user));
    const [plans, setPlans] = useState<PublicSubscriptionPlan[]>([]);
    const [plansLoading, setPlansLoading] = useState(false);
    const [plansError, setPlansError] = useState("");
    const [selectedSpecId, setSelectedSpecId] = useState("");
    const paymentOptions = useMemo(() => paymentOptionsFromProviders(providers), [providers]);
    const [selectedProviderId, setSelectedProviderId] = useState("");
    const [buying, setBuying] = useState(false);
    const [paymentOrder, setPaymentOrder] = useState<PaymentOrder | null>(null);
    const [paymentOpen, setPaymentOpen] = useState(false);
    const [paymentQuerying, setPaymentQuerying] = useState(false);
    const [clock, setClock] = useState(Date.now());
    const completedOrderId = useRef("");
    const plansSequence = useRef(0);
    const purchasePending = useRef(false);
    const autoCheckoutDone = useRef(false);
    const paymentPending = useRef(false);
    const purchaseRequest = useRef({ specId: "", providerId: "", key: "" });

    const reloadPlans = useCallback(async () => {
        const sequence = ++plansSequence.current;
        setPlansLoading(true);
        setPlansError("");
        try {
            const result = await listSubscriptionPlans();
            if (sequence === plansSequence.current) setPlans(result.plans);
        } catch (error) {
            if (sequence === plansSequence.current) setPlansError(error instanceof Error ? error.message : "读取套餐列表失败");
        } finally {
            if (sequence === plansSequence.current) setPlansLoading(false);
        }
    }, []);

    useEffect(() => {
        void reloadPlans();
        return () => {
            plansSequence.current++;
        };
    }, [reloadPlans]);

    useEffect(() => {
        if (plans.some((plan) => plan.specs.some((spec) => spec.id === selectedSpecId))) return;
        const firstSpec = plans.find((plan) => plan.specs.length > 0)?.specs[0];
        setSelectedSpecId(firstSpec?.id || "");
    }, [plans, selectedSpecId]);

    useEffect(() => {
        autoCheckoutDone.current = false;
    }, [autoCheckout, initialSpecId]);

    useEffect(() => {
        if (!initialSpecId) return;
        if (plans.some((plan) => plan.specs.some((spec) => spec.id === initialSpecId))) {
            setSelectedSpecId(initialSpecId);
        }
    }, [initialSpecId, plans]);

    useEffect(() => {
        if (paymentOptions.some((option) => option.key === selectedProviderId)) return;
        setSelectedProviderId(paymentOptions[0]?.key || "");
    }, [paymentOptions, selectedProviderId]);

    useEffect(() => {
        if (!paymentOpen || !paymentOrder || !["created", "pending", "closing"].includes(paymentOrder.status)) return;
        const interval = window.setInterval(() => void refreshPlanPayment(paymentOrder.id, true), 4_000);
        return () => window.clearInterval(interval);
    }, [paymentOpen, paymentOrder?.id, paymentOrder?.status]);

    useEffect(() => {
        if (!paymentOpen) return;
        const interval = window.setInterval(() => setClock(Date.now()), 1_000);
        return () => window.clearInterval(interval);
    }, [paymentOpen]);

    const selectedPlan = useMemo(() => plans.find((plan) => plan.specs.some((spec) => spec.id === selectedSpecId)), [plans, selectedSpecId]);
    const selectedSpec = useMemo(() => selectedPlan?.specs.find((spec) => spec.id === selectedSpecId) ?? null, [selectedPlan, selectedSpecId]);
    const selectedProvider = useMemo(() => paymentOptions.find((option) => option.key === selectedProviderId), [paymentOptions, selectedProviderId]);
    const activePlanId = summary?.subscription?.planId || "";

    const announcePlanUpdated = async (orderId?: string) => {
        if (orderId && completedOrderId.current === orderId) return;
        if (orderId) completedOrderId.current = orderId;
        await refresh();
        announceSubscriptionUpdated();
        window.dispatchEvent(new CustomEvent("wallet:updated"));
    };

    const buy = async () => {
        if (purchasePending.current) return;
        if (!selectedSpec) {
            message.error("请选择套餐规格");
            return;
        }
        if (selectedSpec.priceFen > 0 && !selectedProvider) {
            message.error("请选择支付方式");
            return;
        }
        purchasePending.current = true;
        setBuying(true);
        try {
            const providerId = selectedSpec.priceFen > 0 ? selectedProvider?.providerId : undefined;
            if (!purchaseRequest.current.key || purchaseRequest.current.specId !== selectedSpec.id || purchaseRequest.current.providerId !== selectedProviderId) {
                purchaseRequest.current = { specId: selectedSpec.id, providerId: selectedProviderId, key: `plan-order:${crypto.randomUUID()}` };
            }
            const result = await createSubscriptionOrder({ planSpecId: selectedSpec.id, providerId, method: providerId ? selectedProvider?.method : undefined, idempotencyKey: purchaseRequest.current.key });
            purchaseRequest.current.key = "";
            if (result.orderKind === "free") {
                message.success(`已开通${selectedPlan ? `「${selectedPlan.name}」` : "套餐"}`);
                await announcePlanUpdated();
                return;
            }
            if (result.order) {
                setPaymentOrder(result.order);
                if (result.order.status === "credited") await announcePlanUpdated(result.order.id);
                if (result.order.checkout.mode === "redirect" && result.order.checkout.url) {
                    window.location.assign(result.order.checkout.url);
                    return;
                }
                setPaymentOpen(true);
            }
        } catch (error) {
            message.error(error instanceof Error ? error.message : "套餐购买失败");
        } finally {
            purchasePending.current = false;
            setBuying(false);
        }
    };

    useEffect(() => {
        if (!autoCheckout || autoCheckoutDone.current || !selectedSpec) return;
        if (selectedSpec.priceFen > 0 && !selectedProvider) return;
        autoCheckoutDone.current = true;
        void buy();
    }, [autoCheckout, selectedProvider, selectedSpec]);

    async function refreshPlanPayment(orderId = paymentOrder?.id, silent = false) {
        if (!orderId || paymentPending.current) return;
        paymentPending.current = true;
        setPaymentQuerying(true);
        try {
            const result = await queryPaymentOrder(orderId);
            setPaymentOrder(result.order);
            if (result.order.status === "credited") {
                await announcePlanUpdated(result.order.id);
                if (!silent) message.success("支付已确认，订阅已生效");
            } else if (!silent && result.order.status === "closed") message.warning("订单已关闭，未开通订阅");
            else if (!silent) message.info("渠道尚未确认支付，请稍后再试");
        } catch (error) {
            if (!silent) message.error(error instanceof Error ? error.message : "查询支付结果失败");
        } finally {
            paymentPending.current = false;
            setPaymentQuerying(false);
        }
    }

    const updateCheckout = async (operation: "close" | "refresh") => {
        if (!paymentOrder || paymentPending.current) return;
        paymentPending.current = true;
        setPaymentQuerying(true);
        try {
            const result = await (operation === "close" ? closePaymentOrder(paymentOrder.id) : refreshPaymentCheckout(paymentOrder.id));
            setPaymentOrder(result.order);
            if (result.order.status === "credited") await announcePlanUpdated(result.order.id);
            if (operation === "refresh" && result.order.checkout.mode === "redirect" && result.order.checkout.url) {
                window.location.assign(result.order.checkout.url);
            }
        } catch (error) {
            message.error(error instanceof Error ? error.message : "更新支付订单失败");
        } finally {
            paymentPending.current = false;
            setPaymentQuerying(false);
        }
    };

    const copies = billingCopy;
    const planLabel = selectedPlan ? `${selectedPlan.name}${selectedSpec ? ` · ${selectedSpec.name}` : ""}` : "请选择套餐";
    const creditLabel = selectedPlan ? benefitSummaryQuotaLabels(selectedPlan.quota)[0] || "" : "";
    const discountFen = selectedSpec ? Math.max(0, selectedSpec.originalPriceFen - selectedSpec.priceFen) : 0;

    return (
        <div className="workspace-wallet-content is-plans">
            <div className="wallet-billing-c-head">
                <div>
                    <h3>{copies?.plansTitle || "订阅套餐"}</h3>
                    <p>{copies?.plansSubtitle || "选择适合你的套餐，支付前会确认金额、到账积分与有效期"}</p>
                    {summary?.subscription ? (
                        <p className="wallet-billing-c-current">
                            当前订阅「{summary.subscription.planName}」，有效期至 {new Date(summary.subscription.expireAt).toLocaleDateString("zh-CN")}；同套餐续购自动顺延。
                        </p>
                    ) : null}
                </div>
                <Button
                    type="text"
                    icon={<RefreshCw />}
                    loading={plansLoading}
                    onClick={() => {
                        void reloadPlans();
                        void refresh();
                    }}
                >
                    刷新
                </Button>
            </div>

            <div className="wallet-billing-c-grid">
                <div className="wallet-billing-c-left">
                    {plansError ? (
                        <div className="workspace-wallet-inline-state is-error">
                            <CircleAlert />
                            <div>
                                <strong>套餐加载失败</strong>
                                <span>{plansError}</span>
                            </div>
                        </div>
                    ) : plansLoading && plans.length === 0 ? (
                        <Skeleton active paragraph={{ rows: 4 }} />
                    ) : plans.length === 0 ? (
                        <div className="workspace-wallet-empty">
                            <Gem />
                            <strong>暂无可购买的套餐</strong>
                            <span>管理员尚未发布订阅套餐，请稍后再来。</span>
                        </div>
                    ) : (
                        <div className="wallet-plan-options" role="radiogroup" aria-label="订阅套餐">
                            {plans.flatMap((plan) =>
                                plan.specs.map((spec) => {
                                    const isSelected = selectedSpecId === spec.id;
                                    const hasDiscount = spec.originalPriceFen > spec.priceFen;
                                    return (
                                        <button key={spec.id} type="button" role="radio" aria-checked={isSelected} className={cn("wallet-plan-option", isSelected && "is-selected")} onClick={() => setSelectedSpecId(spec.id)}>
                                            <span className="wallet-plan-radio" aria-hidden="true" />
                                            <span className="wallet-plan-copy">
                                                <strong>{plan.name}</strong>
                                                <small>
                                                    {spec.name}
                                                    {plan.description ? ` · ${plan.description}` : ""}
                                                </small>
                                            </span>
                                            <span className="wallet-plan-price">
                                                <b>{formatPlanPrice(spec.priceFen)}</b>
                                                {hasDiscount ? <del>{formatPlanPrice(spec.originalPriceFen)}</del> : <em>{spec.validityDays} 天</em>}
                                            </span>
                                            {plan.tags.slice(0, 1).map((tag) => (
                                                <span key={tag.text} className="wallet-plan-flag">
                                                    {tag.text}
                                                </span>
                                            ))}
                                        </button>
                                    );
                                }),
                            )}
                        </div>
                    )}

                    <ul className="wallet-billing-c-notes">
                        {(copies?.noteLines || []).map((line) => (
                            <li key={line}>{line}</li>
                        ))}
                    </ul>
                </div>

                <aside className="wallet-plan-summary">
                    <span className="wallet-plan-summary-kicker">{copies?.summarySelected || "已选套餐"}</span>
                    <h4>{planLabel}</h4>
                    {selectedSpec ? (
                        <>
                            <div className="wallet-plan-summary-row">
                                <span>{copies?.summaryOriginal || "套餐价格"}</span>
                                <b>{formatPlanPrice(selectedSpec.originalPriceFen)}</b>
                            </div>
                            {discountFen > 0 ? (
                                <div className="wallet-plan-summary-row is-discount">
                                    <span>{copies?.summaryDiscount || "首充立享"}</span>
                                    <b>− {formatPlanPrice(discountFen)}</b>
                                </div>
                            ) : null}
                            <div className="wallet-plan-summary-row">
                                <span>{copies?.summaryCredits || "到账积分"}</span>
                                <b>{creditLabel || "—"}</b>
                            </div>
                            <div className="wallet-plan-summary-row">
                                <span>{copies?.summaryValidity || "有效期"}</span>
                                <b>{selectedSpec.validityDays} 天</b>
                            </div>
                            <div className="wallet-plan-summary-total">
                                <span>{copies?.summaryPayable || "应付"}</span>
                                <b>{formatPlanPrice(selectedSpec.priceFen)}</b>
                            </div>
                            <div className="wallet-plan-summary-providers" role="radiogroup" aria-label="支付方式">
                                {providersLoading ? (
                                    <span className="workspace-wallet-providers-loading">支付方式读取中…</span>
                                ) : (
                                    paymentOptions.map((provider) => (
                                        <button
                                            key={provider.key}
                                            type="button"
                                            role="radio"
                                            aria-checked={selectedProviderId === provider.key}
                                            className={selectedProviderId === provider.key ? "is-selected" : ""}
                                            onClick={() => setSelectedProviderId(provider.key)}
                                        >
                                            <CreditCard />
                                            {paymentProviderLabel(provider.name)}
                                        </button>
                                    ))
                                )}
                            </div>
                            <Button type="primary" size="large" block loading={buying} disabled={!selectedSpec || (selectedSpec.priceFen > 0 && !selectedProvider)} onClick={() => void buy()}>
                                {selectedSpec.priceFen === 0 ? "免费开通" : copies?.payButton || "确认支付"}
                            </Button>
                            <p className="wallet-plan-summary-safe">{copies?.securityNote || "微信 / 支付宝安全支付"}</p>
                            {copies?.highlightNote ? <div className="wallet-plan-summary-highlight">{copies.highlightNote}</div> : null}
                            {copies?.planFeatures?.length ? (
                                <ul className="wallet-plan-summary-features">
                                    {copies.planFeatures.map((line) => (
                                        <li key={line}>
                                            <Check />
                                            {line}
                                        </li>
                                    ))}
                                </ul>
                            ) : null}
                        </>
                    ) : (
                        <p className="wallet-plan-summary-empty">请选择左侧套餐</p>
                    )}
                </aside>
            </div>
            {copies?.footerNotes?.length ? (
                <div className="wallet-billing-c-footer">
                    {copies.footerNotes.map((line) => (
                        <span key={line}>{line}</span>
                    ))}
                </div>
            ) : null}

            <AppModal
                open={paymentOpen}
                title={paymentOrder?.status === "credited" ? "订阅开通成功" : paymentOrder?.checkout.mode === "qr_code" ? "扫码支付" : "确认支付结果"}
                centered
                width={430}
                onCancel={() => setPaymentOpen(false)}
                footer={paymentFooter(
                    paymentOrder,
                    paymentQuerying,
                    () => setPaymentOpen(false),
                    (id, silent) => refreshPlanPayment(id, silent),
                    updateCheckout,
                )}
            >
                {paymentOrder ? (
                    <div className="workspace-wallet-payment">
                        <span className="workspace-wallet-payment-icon">
                            <Gem />
                        </span>
                        <strong>{formatPaymentAmount(paymentOrder.amountFen, paymentOrder.currency)}</strong>
                        {paymentOrder.chargeCurrency && paymentOrder.chargeCurrency !== paymentOrder.currency ? (
                            <span>
                                实际支付 {formatPaymentAmount(paymentOrder.chargeAmountFen, paymentOrder.chargeCurrency)}
                                {paymentOrder.exchangeRate ? ` · 汇率 ${paymentOrder.exchangeRate}` : ""}
                            </span>
                        ) : null}
                        <p>{paymentOrder.productName}</p>
                        {paymentOrder.status === "pending" && paymentOrder.checkout.mode === "qr_code" && paymentOrder.checkout.value ? (
                            <>
                                <PaymentCheckoutCode value={paymentOrder.checkout.value} />
                                <span>请使用支付应用扫码完成支付</span>
                            </>
                        ) : null}
                        <PlanPaymentStatus order={paymentOrder} now={clock} />
                    </div>
                ) : null}
            </AppModal>
        </div>
    );
}

function PlanPaymentStatus({ order, now }: { order: PaymentOrder; now: number }) {
    if (order.status === "credited") return <div className="workspace-wallet-payment-status is-success">支付已确认，订阅已生效</div>;
    if (order.status === "closed") return <div className="workspace-wallet-payment-status">订单已关闭，未开通订阅</div>;
    if (order.status === "create_failed") return <div className="workspace-wallet-payment-status is-error">支付入口创建失败，请重新发起购买。</div>;
    const remaining = Math.max(0, Math.floor((new Date(order.expiresAt).getTime() - now) / 1000));
    const hours = Math.floor(remaining / 3600);
    const minutes = Math.floor((remaining % 3600) / 60);
    const seconds = remaining % 60;
    return (
        <div className="workspace-wallet-payment-status">
            订单剩余 {String(hours).padStart(2, "0")}:{String(minutes).padStart(2, "0")}:{String(seconds).padStart(2, "0")}，将自动确认支付结果
        </div>
    );
}

function paymentFooter(order: PaymentOrder | null, loading: boolean, close: () => void, query: (id?: string, silent?: boolean) => Promise<void>, update: (operation: "close" | "refresh") => Promise<void>) {
    if (order && ["created", "pending", "closing"].includes(order.status))
        return [
            <Button key="close" danger disabled={loading} onClick={() => void update("close")}>
                关闭订单
            </Button>,
            <Button key="query" type="primary" loading={loading} onClick={() => void query()}>
                我已完成支付
            </Button>,
        ];
    if (order?.status === "create_failed")
        return [
            <Button key="later" onClick={close}>
                稍后处理
            </Button>,
            <Button key="retry" type="primary" loading={loading} onClick={() => void update("refresh")}>
                重新生成支付入口
            </Button>,
        ];
    return [
        <Button key="done" type="primary" onClick={close}>
            完成
        </Button>,
    ];
}

function PlanCard({ plan, selectedSpecId, onSelectSpec, activePlanId }: { plan: PublicSubscriptionPlan; selectedSpecId: string; onSelectSpec: (id: string) => void; activePlanId: string }) {
    const benefits = planBenefitItems(plan);
    const isSelected = plan.specs.some((spec) => spec.id === selectedSpecId);
    return (
        <article className={cn("workspace-wallet-plan", isSelected && "is-selected", activePlanId === plan.id && "is-active")}>
            <header className="workspace-wallet-plan-head">
                <div className="workspace-wallet-plan-title">
                    <strong>{plan.name}</strong>
                    {plan.tags.map((tag) => {
                        const tone = planTagTone(tag);
                        return (
                            <span key={tag.text} className={cn("workspace-wallet-plan-tag", tone.className)} style={tone.style}>
                                {tag.text}
                            </span>
                        );
                    })}
                    {activePlanId === plan.id ? <span className="workspace-wallet-plan-active">当前订阅</span> : null}
                </div>
                <p>{plan.description}</p>
            </header>
            <div className="workspace-wallet-plan-specs" role="radiogroup" aria-label={`${plan.name}规格`}>
                {plan.specs.map((spec: PublicSubscriptionPlanSpec) => (
                    <button key={spec.id} type="button" role="radio" aria-checked={selectedSpecId === spec.id} className={cn("workspace-wallet-plan-spec", selectedSpecId === spec.id && "is-selected")} onClick={() => onSelectSpec(spec.id)}>
                        <span>{spec.name}</span>
                        <strong>{formatPlanPrice(spec.priceFen)}</strong>
                        {planHasDiscount(spec) ? (
                            <small>
                                <del>{formatPlanPrice(spec.originalPriceFen)}</del>
                            </small>
                        ) : (
                            <small>{spec.validityDays} 天</small>
                        )}
                        {selectedSpecId === spec.id ? <Check /> : null}
                    </button>
                ))}
            </div>
            <div className="workspace-wallet-plan-detail">
                <div className="workspace-wallet-plan-detail-group">
                    <span className="workspace-wallet-plan-detail-title">额度</span>
                    <ul className="workspace-wallet-plan-quotas">
                        {benefitSummaryQuotaLabels(plan.quota).map((line) => (
                            <li key={line}>{line}</li>
                        ))}
                    </ul>
                </div>
                {benefits.length > 0 ? (
                    <div className="workspace-wallet-plan-detail-group">
                        <span className="workspace-wallet-plan-detail-title">权益</span>
                        <ul className="workspace-wallet-plan-benefits">
                            {benefits.map((item) => (
                                <li key={item.key}>
                                    <span className="workspace-wallet-plan-benefit-label">{item.label}</span>
                                    <b>{item.value}</b>
                                    <BenefitHelpMark item={item} />
                                </li>
                            ))}
                        </ul>
                    </div>
                ) : null}
            </div>
        </article>
    );
}

/** 权益问号：点击弹出说明气泡；可用范围项展示渠道/模型清单（过长滚动）。 */
