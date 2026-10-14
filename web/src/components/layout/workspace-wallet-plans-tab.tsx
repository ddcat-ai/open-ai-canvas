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
import { closePaymentOrder, queryPaymentOrder, refreshPaymentCheckout, type PaymentOrder, type PaymentProvider } from "@/services/api/payments";
import { createSubscriptionOrder, listSubscriptionPlans, type PlanQuotaConfig, type PublicSubscriptionPlan, type PublicSubscriptionPlanSpec } from "@/services/api/subscriptions";
import { useUserStore } from "@/stores/use-user-store";

// 积分中心"订阅套餐"标签页：套餐卡片网格（规格选择 + 购买）。
// 0 元规格直接开通；付费规格生成 plan 支付订单并复用现有收银弹窗交互。

export function SubscriptionPlansTab({ providers, providersLoading }: { providers: PaymentProvider[]; providersLoading: boolean }) {
    const { message } = App.useApp();
    const user = useUserStore((state) => state.user);
    const { summary, refresh } = useSubscriptionQuota(user?.id, Boolean(user));
    const [plans, setPlans] = useState<PublicSubscriptionPlan[]>([]);
    const [plansLoading, setPlansLoading] = useState(false);
    const [plansError, setPlansError] = useState("");
    const [selectedSpecId, setSelectedSpecId] = useState("");
    const [selectedProviderId, setSelectedProviderId] = useState("");
    const [buying, setBuying] = useState(false);
    const [paymentOrder, setPaymentOrder] = useState<PaymentOrder | null>(null);
    const [paymentOpen, setPaymentOpen] = useState(false);
    const [paymentQuerying, setPaymentQuerying] = useState(false);
    const [clock, setClock] = useState(Date.now());
    const completedOrderId = useRef("");
    const plansSequence = useRef(0);
    const purchasePending = useRef(false);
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
        return () => { plansSequence.current++; };
    }, [reloadPlans]);

    useEffect(() => {
        if (plans.some((plan) => plan.specs.some((spec) => spec.id === selectedSpecId))) return;
        const firstSpec = plans.find((plan) => plan.specs.length > 0)?.specs[0];
        setSelectedSpecId(firstSpec?.id || "");
    }, [plans, selectedSpecId]);

    useEffect(() => {
        if (selectedProviderId || providers.length === 0) return;
        setSelectedProviderId(providers[0].id);
    }, [providers, selectedProviderId]);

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
    const selectedProvider = useMemo(() => providers.find((provider) => provider.id === selectedProviderId), [providers, selectedProviderId]);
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
            const providerId = selectedProvider?.id || "";
            if (!purchaseRequest.current.key || purchaseRequest.current.specId !== selectedSpec.id || purchaseRequest.current.providerId !== providerId) {
                purchaseRequest.current = { specId: selectedSpec.id, providerId, key: `plan-order:${crypto.randomUUID()}` };
            }
            const result = await createSubscriptionOrder({ planSpecId: selectedSpec.id, providerId, idempotencyKey: purchaseRequest.current.key });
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

    return (
        <div className="workspace-wallet-content is-plans">
            <div className="workspace-wallet-history-toolbar">
                <div>
                    <h3>订阅套餐</h3>
                    <p>{summary?.subscription ? `当前订阅「${summary.subscription.planName}」，有效期至 ${new Date(summary.subscription.expireAt).toLocaleDateString("zh-CN")}。同套餐续购自动顺延。` : "开通套餐获得额度与权益；更换套餐会替换当前订阅（未用完额度不作补偿）。"}</p>
                </div>
                <Button type="text" icon={<RefreshCw />} loading={plansLoading} onClick={() => { void reloadPlans(); void refresh(); }}>刷新</Button>
            </div>
            <div className="workspace-wallet-plans-scroll">
                {plansError ? (
                    <div className="workspace-wallet-inline-state is-error"><CircleAlert /><div><strong>套餐加载失败</strong><span>{plansError}</span></div></div>
                ) : plansLoading && plans.length === 0 ? (
                    <Skeleton active paragraph={{ rows: 4 }} />
                ) : plans.length === 0 ? (
                    <div className="workspace-wallet-empty"><Gem /><strong>暂无可购买的套餐</strong><span>管理员尚未发布订阅套餐，请稍后再来。</span></div>
                ) : (
                    <div className="workspace-wallet-plan-grid">
                        {plans.map((plan) => (
                            <PlanCard
                                key={plan.id}
                                plan={plan}
                                selectedSpecId={selectedSpecId}
                                onSelectSpec={setSelectedSpecId}
                                activePlanId={summary?.subscription?.planId || ""}
                            />
                        ))}
                    </div>
                )}
            </div>
            {plans.length > 0 ? (
                <div className="workspace-wallet-provider-row">
                    <div className="workspace-wallet-providers" role="radiogroup" aria-label="支付方式">
                        {providersLoading ? <span className="workspace-wallet-providers-loading">支付方式读取中…</span> : providers.map((provider) => (
                            <button key={provider.id} type="button" role="radio" aria-checked={selectedProviderId === provider.id} className={selectedProviderId === provider.id ? "is-selected" : ""} onClick={() => setSelectedProviderId(provider.id)}><CreditCard />{provider.name}</button>
                        ))}
                    </div>
                    <Button type="primary" size="large" loading={buying} disabled={!selectedSpec || (Boolean(selectedSpec && selectedSpec.priceFen > 0) && !selectedProvider)} onClick={() => void buy()}>
                        {/* 选中的是当前订阅套餐时展示"续费"（服务端同套餐续购自动顺延）。 */}
                        {selectedSpec && selectedSpec.priceFen === 0 ? "免费开通" : selectedPlan && selectedPlan.id === activePlanId ? "续费" : "立即购买"}
                    </Button>
                </div>
            ) : null}

            <AppModal
                open={paymentOpen}
                title={paymentOrder?.status === "credited" ? "订阅开通成功" : paymentOrder?.checkout.mode === "qr_code" ? "扫码支付" : "确认支付结果"}
                centered
                width={430}
                onCancel={() => setPaymentOpen(false)}
                footer={paymentFooter(paymentOrder, paymentQuerying, () => setPaymentOpen(false), (id, silent) => refreshPlanPayment(id, silent), updateCheckout)}
            >
                {paymentOrder ? (
                    <div className="workspace-wallet-payment">
                        <span className="workspace-wallet-payment-icon"><Gem /></span>
                        <strong>{formatPlanPrice(paymentOrder.amountFen)}</strong>
                        <p>{paymentOrder.productName}</p>
                        {paymentOrder.status === "pending" && paymentOrder.checkout.mode === "qr_code" && paymentOrder.checkout.value ? (
                            <><PaymentCheckoutCode value={paymentOrder.checkout.value} /><span>请使用支付应用扫码完成支付</span></>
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
    return <div className="workspace-wallet-payment-status">订单剩余 {String(hours).padStart(2, "0")}:{String(minutes).padStart(2, "0")}:{String(seconds).padStart(2, "0")}，将自动确认支付结果</div>;
}

function paymentFooter(order: PaymentOrder | null, loading: boolean, close: () => void, query: (id?: string, silent?: boolean) => Promise<void>, update: (operation: "close" | "refresh") => Promise<void>) {
    if (order && ["created", "pending", "closing"].includes(order.status)) return [
        <Button key="close" danger disabled={loading} onClick={() => void update("close")}>关闭订单</Button>,
        <Button key="query" type="primary" loading={loading} onClick={() => void query()}>我已完成支付</Button>,
    ];
    if (order?.status === "create_failed") return [
        <Button key="later" onClick={close}>稍后处理</Button>,
        <Button key="retry" type="primary" loading={loading} onClick={() => void update("refresh")}>重新生成支付入口</Button>,
    ];
    return [<Button key="done" type="primary" onClick={close}>完成</Button>];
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
                        return <span key={tag.text} className={cn("workspace-wallet-plan-tag", tone.className)} style={tone.style}>{tag.text}</span>;
                    })}
                    {activePlanId === plan.id ? <span className="workspace-wallet-plan-active">当前订阅</span> : null}
                </div>
                <p>{plan.description}</p>
            </header>
            <div className="workspace-wallet-plan-specs" role="radiogroup" aria-label={`${plan.name}规格`}>
                {plan.specs.map((spec: PublicSubscriptionPlanSpec) => (
                    <button
                        key={spec.id}
                        type="button"
                        role="radio"
                        aria-checked={selectedSpecId === spec.id}
                        className={cn("workspace-wallet-plan-spec", selectedSpecId === spec.id && "is-selected")}
                        onClick={() => onSelectSpec(spec.id)}
                    >
                        <span>{spec.name}</span>
                        <strong>{formatPlanPrice(spec.priceFen)}</strong>
                        {planHasDiscount(spec) ? <small><del>{formatPlanPrice(spec.originalPriceFen)}</del></small> : <small>{spec.validityDays} 天</small>}
                        {selectedSpecId === spec.id ? <Check /> : null}
                    </button>
                ))}
            </div>
            <div className="workspace-wallet-plan-detail">
                <div className="workspace-wallet-plan-detail-group">
                    <span className="workspace-wallet-plan-detail-title">额度</span>
                    <ul className="workspace-wallet-plan-quotas">
                        {benefitSummaryQuotaLabels(plan.quota).map((line) => <li key={line}>{line}</li>)}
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
