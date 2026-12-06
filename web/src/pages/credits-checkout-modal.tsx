import { App, Skeleton } from "antd";
import { Check, CreditCard, LoaderCircle, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link } from "react-router";

import { PaymentBrandIcon } from "@/components/payment-brand-icons";
import { PaymentCheckoutCode } from "@/components/payment-checkout-code";
import { AppModal } from "@/components/ui/product/app-modal";
import { paymentOptionsFromProviders, type PaymentOption } from "@/lib/payment-options";
import { paymentProviderLabel } from "@/lib/payment-provider-label";
import { closePaymentOrder, createPaymentOrder, formatPaymentAmount, listPaymentProviders, queryPaymentOrder, type PaymentOrder } from "@/services/api/payments";
import { createSubscriptionOrder } from "@/services/api/subscriptions";
import "./credits-checkout-modal.css";

export type CreditsCheckoutTarget = { kind: "product"; id: string; title: string; amountFen: number } | { kind: "plan"; id: string; title: string; amountFen: number };

export function CreditsCheckoutModal({ target, onClose, onSuccess }: { target: CreditsCheckoutTarget | null; onClose: () => void; onSuccess: () => void }) {
    const { message } = App.useApp();
    const [providers, setProviders] = useState<PaymentOption[]>([]);
    const [providersLoading, setProvidersLoading] = useState(false);
    const [optionKey, setOptionKey] = useState("");
    const [order, setOrder] = useState<PaymentOrder | null>(null);
    const [creating, setCreating] = useState(false);
    const [querying, setQuerying] = useState(false);
    const [error, setError] = useState("");
    const [now, setNow] = useState(Date.now());
    const createGuard = useRef("");
    const creatingRef = useRef(false);

    useEffect(() => {
        if (!target) return;
        let cancelled = false;
        setProvidersLoading(true);
        setOptionKey("");
        setOrder(null);
        setError("");
        createGuard.current = "";
        listPaymentProviders()
            .then((result) => {
                if (cancelled) return;
                const available = paymentOptionsFromProviders(result.providers.filter((provider) => provider.enabled && provider.pluginEnabled && provider.configured));
                setProviders(available);
                setOptionKey(available[0]?.key || "");
                if (available.length === 0) setError("当前没有可用的支付方式，请联系管理员。");
            })
            .catch((reason) => {
                if (!cancelled) setError(reason instanceof Error ? reason.message : "读取支付方式失败");
            })
            .finally(() => {
                if (!cancelled) setProvidersLoading(false);
            });
        return () => {
            cancelled = true;
        };
    }, [target]);

    const selectedProvider = providers.find((option) => option.key === optionKey);
    useEffect(() => {
        if (!target || !selectedProvider) return;
        const { providerId, method } = selectedProvider;
        const sameOption = order?.providerId === providerId && (!method || order.paymentMethod === method);
        if (order && sameOption && !["closed", "create_failed"].includes(order.status)) return;
        const guardKey = `${target.kind}:${target.id}:${optionKey}`;
        if (createGuard.current === guardKey || creatingRef.current) return;
        createGuard.current = guardKey;
        creatingRef.current = true;
        setCreating(true);
        setError("");
        let cancelled = false;
        void (async () => {
            try {
                if (order && !sameOption && order.status !== "credited") {
                    await closePaymentOrder(order.id).catch(() => undefined);
                }
                const idempotencyKey = `credits-market:${crypto.randomUUID()}`;
                if (target.kind === "plan") {
                    const result = await createSubscriptionOrder({ planSpecId: target.id, providerId, method, idempotencyKey });
                    if (cancelled) return;
                    if (result.orderKind === "free") {
                        message.success("套餐已开通");
                        onSuccess();
                        return;
                    }
                    if (result.order) {
                        setOrder(result.order);
                        if (result.order.checkout.mode === "redirect" && result.order.checkout.url) {
                            window.location.assign(result.order.checkout.url);
                        }
                    }
                } else {
                    const result = await createPaymentOrder({ productId: target.id, providerId, method, idempotencyKey });
                    if (cancelled) return;
                    setOrder(result.order);
                    if (result.order.checkout.mode === "redirect" && result.order.checkout.url) {
                        window.location.assign(result.order.checkout.url);
                    }
                }
            } catch (reason) {
                if (!cancelled) setError(reason instanceof Error ? reason.message : "创建支付订单失败");
                createGuard.current = "";
            } finally {
                if (!cancelled) setCreating(false);
                creatingRef.current = false;
            }
        })();
        return () => {
            cancelled = true;
        };
    }, [message, onSuccess, order, optionKey, selectedProvider, target]);

    useEffect(() => {
        if (!order || !["created", "pending", "closing"].includes(order.status)) return;
        const interval = window.setInterval(() => {
            void queryPaymentOrder(order.id)
                .then((result) => {
                    setOrder(result.order);
                    if (result.order.status === "credited") {
                        message.success("支付已确认");
                        onSuccess();
                    }
                })
                .catch(() => undefined);
        }, 4_000);
        return () => window.clearInterval(interval);
    }, [message, onSuccess, order?.id, order?.status]);

    useEffect(() => {
        if (!order) return;
        const interval = window.setInterval(() => setNow(Date.now()), 1_000);
        return () => window.clearInterval(interval);
    }, [order?.id]);

    const amountFen = (order?.chargeCurrency ? order.chargeAmountFen : order?.amountFen) ?? target?.amountFen ?? 0;
    const expiresIn = order && order.expiresAt ? Math.max(0, Math.floor((new Date(order.expiresAt).getTime() - now) / 1_000)) : 0;

    const close = () => {
        if (order && ["created", "pending", "closing"].includes(order.status)) {
            void closePaymentOrder(order.id).catch(() => undefined);
        }
        onClose();
    };

    const refresh = async () => {
        if (!order || querying) return;
        setQuerying(true);
        try {
            const result = await queryPaymentOrder(order.id);
            setOrder(result.order);
            if (result.order.status === "credited") {
                message.success("支付已确认");
                onSuccess();
            }
        } catch (reason) {
            message.error(reason instanceof Error ? reason.message : "查询支付结果失败");
        } finally {
            setQuerying(false);
        }
    };

    return (
        <AppModal open={Boolean(target)} title={null} footer={null} centered width={480} onCancel={close} rootClassName="credits-checkout-modal">
            <div className="credits-checkout-shell">
                <header className="credits-checkout-head">
                    <div>
                        <span>账户充值</span>
                        <h2>{order?.productName || target?.title || "确认支付"}</h2>
                    </div>
                    <button type="button" className="credits-checkout-close" aria-label="关闭" onClick={close}>
                        <X aria-hidden="true" />
                    </button>
                </header>
                <div className="credits-checkout-amount">
                    <span>支付金额</span>
                    <strong>{formatPaymentAmount(amountFen, order?.chargeCurrency || order?.currency)}</strong>
                </div>
                {order?.exchangeRate && order.chargeCurrency !== order.currency ? <small>汇率 {order.exchangeRate}</small> : null}
                {providersLoading ? (
                    <Skeleton active paragraph={{ rows: 4 }} />
                ) : (
                    <>
                        <div className="credits-checkout-providers" role="radiogroup" aria-label="支付方式">
                            {providers.map((provider) => (
                                <button
                                    key={provider.key}
                                    type="button"
                                    role="radio"
                                    disabled={creating}
                                    aria-checked={provider.key === optionKey}
                                    className={provider.key === optionKey ? "is-selected" : ""}
                                    onClick={() => {
                                        if (provider.key !== optionKey) {
                                            createGuard.current = "";
                                            setOptionKey(provider.key);
                                        }
                                    }}
                                >
                                    <PaymentBrandIcon providerId={provider.providerId} icon={provider.icon} compact />
                                    <span>{paymentProviderLabel(provider.name)}</span>
                                    {provider.key === optionKey ? <Check aria-hidden="true" /> : null}
                                </button>
                            ))}
                        </div>
                        {error ? <div className="credits-checkout-error">{error}</div> : null}
                        {creating ? (
                            <div className="credits-checkout-loading">
                                <LoaderCircle aria-hidden="true" />
                                正在生成支付二维码…
                            </div>
                        ) : order?.status === "credited" ? (
                            <div className="credits-checkout-success">
                                <Check aria-hidden="true" />
                                支付已确认，权益已到账
                            </div>
                        ) : order?.checkout.mode === "qr_code" && order.checkout.value ? (
                            <div className="credits-checkout-qr">
                                <PaymentCheckoutCode value={order.checkout.value} />
                                <span className="credits-checkout-qr-tip">
                                    <i aria-hidden="true" />
                                    打开微信或支付宝扫码完成支付
                                </span>
                                <small>
                                    二维码有效期 {String(Math.floor(expiresIn / 60)).padStart(2, "0")}:{String(expiresIn % 60).padStart(2, "0")}
                                </small>
                                <button type="button" className="credits-checkout-refresh" disabled={querying} onClick={() => void refresh()}>
                                    {querying ? "查询中…" : "我已支付，刷新结果"}
                                </button>
                            </div>
                        ) : order?.checkout.mode === "redirect" && order.checkout.url ? (
                            <a className="credits-checkout-redirect" href={order.checkout.url} target="_blank" rel="noopener noreferrer">
                                <CreditCard aria-hidden="true" />
                                前往支付
                            </a>
                        ) : order?.status === "closed" ? (
                            <div className="credits-checkout-error">订单已关闭，请重新发起支付。</div>
                        ) : (
                            <div className="credits-checkout-loading">
                                <LoaderCircle aria-hidden="true" />
                                正在准备支付…
                            </div>
                        )}
                    </>
                )}
                <p className="credits-checkout-disclaimer">平台基于人工智能模型提供生成服务。受算法与模型能力所限，生成内容可能存在不准确、不完整或与您预期不符的情形，生成内容仅供参考，您应自行判断并审慎使用。积分属于虚拟商品，一经消耗不支持退款。</p>
                <footer className="credits-checkout-agreement">
                    充值即代表同意{" "}
                    <Link to="/agreement/credits" target="_blank" rel="noopener noreferrer">
                        《积分协议》
                    </Link>
                </footer>
            </div>
        </AppModal>
    );
}
