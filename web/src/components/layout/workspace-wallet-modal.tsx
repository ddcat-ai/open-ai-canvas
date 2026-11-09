import { createClientUUID } from "@/lib/client-id";
import { App, Button, Input, Skeleton } from "antd";
import { Check, ChevronLeft, ChevronRight, CircleAlert, Coins, CreditCard, Gem, HardDrive, History, ReceiptText, RefreshCw, TicketCheck, WalletCards } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router";

import { PaymentCheckoutCode } from "@/components/payment-checkout-code";
import { SubscriptionPlansTab } from "./workspace-wallet-plans-tab";
import { WorkspaceWalletOrdersTab } from "./workspace-wallet-orders-tab";
import { AppModal } from "@/components/ui/product/app-modal";
import { formatCredits } from "@/constant/credits";
import { announceSubscriptionUpdated, useSubscriptionQuota } from "@/hooks/use-subscription-quota";
import { useBillingCopy, useCustomTopupConfig } from "@/hooks/use-billing-copy";
import { useAccountFileStorageUsage } from "@/hooks/use-account-file-storage-usage";
import { accountStorageMeter, formatStorageCapacity, formatStorageDuration } from "@/lib/account-storage-usage";
import { generationErrorMessage, sanitizeUserVisibleError } from "@/lib/generation-error";
import { orderedQuotaWindows } from "@/lib/subscription-display";
import { fetchPublicAgreementsCached } from "@/services/api/agreements";
import { closePaymentOrder, createPaymentOrder, getPaymentOrder, listPaymentProviders, listTopupProducts, queryPaymentOrder, refreshPaymentCheckout, type PaymentOrder, type PaymentProvider, type TopupProduct } from "@/services/api/payments";
import { getWallet, redeemCredits, type CreditLedgerEntry, type WalletSummary } from "@/services/api/wallet";
import { cn } from "@/lib/utils";
import { paymentProviderLabel } from "@/lib/payment-provider-label";
import { openWorkspaceWallet, WORKSPACE_WALLET_OPEN_EVENT, type WorkspaceWalletOpenDetail } from "@/lib/workspace-wallet";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { modelDisplayName, useEffectiveConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

type WalletModalTab = NonNullable<WorkspaceWalletOpenDetail["tab"]>;

export function WorkspaceWalletHost() {
    const creditsEnabled = useUserStore((state) => state.features.creditsEnabled);
    const { pathname, search } = useLocation();
    const navigate = useNavigate();
    const [open, setOpen] = useState(false);
    const [pendingPaymentOrderId, setPendingPaymentOrderId] = useState("");
    const [paymentInvalid, setPaymentInvalid] = useState(false);
    const [initialTab, setInitialTab] = useState<WalletModalTab>("topup");
    const [marketMode, setMarketMode] = useState(false);
    const [balanceMode, setBalanceMode] = useState(false);
    const [initialProductId, setInitialProductId] = useState("");
    const [initialPlanSpecId, setInitialPlanSpecId] = useState("");
    const [autoPlanCheckout, setAutoPlanCheckout] = useState(false);

    const applyOpen = (detail: WorkspaceWalletOpenDetail = {}) => {
        if (!useUserStore.getState().features.creditsEnabled) return;
        setPendingPaymentOrderId(detail.paymentOrderId || "");
        setPaymentInvalid(Boolean(detail.paymentInvalid));
        setInitialTab(detail.tab || "topup");
        setMarketMode(Boolean(detail.market));
        setBalanceMode(Boolean(detail.balance));
        setInitialProductId(detail.productId || "");
        setInitialPlanSpecId(detail.planSpecId || "");
        setAutoPlanCheckout(Boolean(detail.autoCheckout));
        setOpen(true);
    };

    useEffect(() => {
        const handleOpen = (raw: Event) => {
            applyOpen((raw as CustomEvent<WorkspaceWalletOpenDetail>).detail || {});
        };
        window.addEventListener(WORKSPACE_WALLET_OPEN_EVENT, handleOpen);
        return () => window.removeEventListener(WORKSPACE_WALLET_OPEN_EVENT, handleOpen);
    }, []);

    useEffect(() => {
        if (pathname !== "/wallet") return;
        const params = new URLSearchParams(search);
        openWorkspaceWallet({
            paymentOrderId: params.get("paymentOrder") || undefined,
            paymentInvalid: params.get("payment") === "invalid",
        });
        navigate("/", { replace: true });
    }, [navigate, pathname, search]);

    if (!creditsEnabled) return null;
    return (
        <WorkspaceWalletModal
            open={open}
            pendingPaymentOrderId={pendingPaymentOrderId}
            paymentInvalid={paymentInvalid}
            initialTab={initialTab}
            marketMode={marketMode}
            balanceMode={balanceMode}
            initialProductId={initialProductId}
            initialPlanSpecId={initialPlanSpecId}
            autoPlanCheckout={autoPlanCheckout}
            onClose={() => {
                setOpen(false);
                setPendingPaymentOrderId("");
                setPaymentInvalid(false);
                setMarketMode(false);
                setBalanceMode(false);
                setInitialProductId("");
                setInitialPlanSpecId("");
                setAutoPlanCheckout(false);
            }}
        />
    );
}

export function WorkspaceWalletModal({
    open,
    onClose,
    pendingPaymentOrderId,
    paymentInvalid,
    initialTab = "topup",
    marketMode = false,
    balanceMode = false,
    initialProductId = "",
    initialPlanSpecId = "",
    autoPlanCheckout = false,
    standalone = false,
}: {
    open: boolean;
    onClose: () => void;
    pendingPaymentOrderId?: string;
    paymentInvalid?: boolean;
    initialTab?: WalletModalTab;
    marketMode?: boolean;
    balanceMode?: boolean;
    initialProductId?: string;
    initialPlanSpecId?: string;
    autoPlanCheckout?: boolean;
    standalone?: boolean;
}) {
    const { message } = App.useApp();
    const { data: billingCopy } = useBillingCopy();
    const { data: customTopup } = useCustomTopupConfig();
    const user = useUserStore((state) => state.user);
    const subscriptionsEnabled = useUserStore((state) => state.features.subscriptionsEnabled);
    const { subscription: activeSubscription, quota: activeQuota } = useSubscriptionQuota(user?.id, Boolean(user) && subscriptionsEnabled && open);
    const redeemPurchaseUrl = useAppearanceStore((state) => state.appearance.redeemPurchaseUrl);
    const [tab, setTab] = useState<WalletModalTab>("topup");
    const [wallet, setWallet] = useState<WalletSummary | null>(null);
    const [walletLoading, setWalletLoading] = useState(false);
    const [walletError, setWalletError] = useState("");
    const [page, setPage] = useState(1);
    const [products, setProducts] = useState<TopupProduct[]>([]);
    const [providers, setProviders] = useState<PaymentProvider[]>([]);
    const [paymentsLoading, setPaymentsLoading] = useState(false);
    const [selectedProductId, setSelectedProductId] = useState("");
    const [selectedProviderId, setSelectedProviderId] = useState("");
    const [customSelected, setCustomSelected] = useState(false);
    const [customCredits, setCustomCredits] = useState("200");
    const [code, setCode] = useState("");
    const [redeeming, setRedeeming] = useState(false);
    const [paymentCreating, setPaymentCreating] = useState(false);
    const [paymentQuerying, setPaymentQuerying] = useState(false);
    const [paymentOrder, setPaymentOrder] = useState<PaymentOrder | null>(null);
    const [paymentOpen, setPaymentOpen] = useState(false);
    const [clock, setClock] = useState(Date.now());
    const [creditsAgreementPublished, setCreditsAgreementPublished] = useState(false);
    const idempotencyKey = useRef("");
    const completedOrderId = useRef("");
    const requestSequence = useRef(0);

    const storageUsage = useAccountFileStorageUsage(Boolean(user) && open);
    const storageMeter = useMemo(() => accountStorageMeter(storageUsage.data), [storageUsage.data]);
    const creditProducts = useMemo(() => products.filter((item) => item.kind !== "storage"), [products]);
    const storageProducts = useMemo(() => products.filter((item) => item.kind === "storage"), [products]);
    const selectedProduct = useMemo(() => products.find((item) => item.id === selectedProductId), [products, selectedProductId]);
    const selectedProvider = useMemo(() => providers.find((item) => item.id === selectedProviderId), [providers, selectedProviderId]);

    useEffect(() => {
        if (!open) return;
        setTab(initialTab === "plans" && !subscriptionsEnabled ? "topup" : initialTab);
        let cancelled = false;
        fetchPublicAgreementsCached()
            .then((docs) => {
                if (!cancelled) setCreditsAgreementPublished(Boolean(docs.credits.content.trim()));
            })
            .catch(() => {
                if (!cancelled) setCreditsAgreementPublished(false);
            });
        return () => {
            cancelled = true;
        };
    }, [open, initialTab, subscriptionsEnabled]);

    const reloadWallet = async (targetPage = page) => {
        const sequence = ++requestSequence.current;
        setWalletLoading(true);
        setWalletError("");
        try {
            const result = await getWallet(targetPage, 20, "all");
            if (sequence === requestSequence.current) setWallet(result);
        } catch (error) {
            if (sequence === requestSequence.current) setWalletError(error instanceof Error ? error.message : "读取积分账户失败");
        } finally {
            if (sequence === requestSequence.current) setWalletLoading(false);
        }
    };

    useEffect(() => {
        if (!open) return;
        setPage(1);
        void reloadWallet(1);
        setPaymentsLoading(true);
        Promise.all([listTopupProducts(), listPaymentProviders()])
            .then(([productResult, providerResult]) => {
                setProducts(productResult.products.filter((item) => item.enabled));
                setProviders(providerResult.providers.filter((item) => item.enabled && item.pluginEnabled && item.configured));
                setSelectedProductId((current) => {
                    const requested = initialProductId ? productResult.products.find((item) => item.id === initialProductId) : undefined;
                    return requested?.id || current || productResult.products.find((item) => item.kind !== "storage" && item.canPurchase)?.id || productResult.products.find((item) => item.kind !== "storage" && item.enabled)?.id || "";
                });
                setSelectedProviderId((current) => current || providerResult.providers.find((item) => item.enabled && item.pluginEnabled && item.configured)?.id || "");
            })
            .catch((error) => message.error(error instanceof Error ? error.message : "读取充值配置失败"))
            .finally(() => setPaymentsLoading(false));
    }, [open, initialProductId]);

    useEffect(() => {
        if (!open || !paymentInvalid) return;
        message.error("支付结果无效，未产生积分充值");
    }, [open, paymentInvalid]);

    useEffect(() => {
        idempotencyKey.current = "";
    }, [selectedProductId, selectedProviderId]);

    useEffect(() => {
        if (!paymentOpen || !paymentOrder || !["created", "pending", "closing"].includes(paymentOrder.status)) return;
        const interval = window.setInterval(() => {
            void refreshPaymentStatus(paymentOrder.id, true);
        }, 4_000);
        return () => window.clearInterval(interval);
    }, [paymentOpen, paymentOrder?.id, paymentOrder?.status]);

    useEffect(() => {
        if (!paymentOpen) return;
        const interval = window.setInterval(() => setClock(Date.now()), 1_000);
        return () => window.clearInterval(interval);
    }, [paymentOpen]);

    const announceWalletUpdated = async (orderId?: string) => {
        if (orderId && completedOrderId.current === orderId) return;
        if (orderId) completedOrderId.current = orderId;
        setPage(1);
        await reloadWallet(1);
        window.dispatchEvent(new CustomEvent("wallet:updated"));
        announceSubscriptionUpdated();
    };

    useEffect(() => {
        if (!open || !pendingPaymentOrderId) return;
        getPaymentOrder(pendingPaymentOrderId)
            .then(async ({ order }) => {
                setPaymentOrder(order);
                setPaymentOpen(true);
                if (order.status === "credited") await announceWalletUpdated(order.id);
            })
            .catch((error) => message.error(error instanceof Error ? error.message : "读取支付结果失败"));
    }, [open, pendingPaymentOrderId]);

    const redeem = async () => {
        const normalized = code.trim().toLowerCase();
        if (normalized.length !== 32) {
            message.error("请输入完整的 32 位兑换码");
            return;
        }
        setRedeeming(true);
        try {
            const result = await redeemCredits(normalized);
            setCode("");
            await announceWalletUpdated();
            message.success(result.subscription ? `兑换成功，已获得套餐「${result.planName}」${result.grantAction === "renewed" ? "，有效期已顺延" : ""}` : "兑换成功，积分已到账");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "兑换失败");
        } finally {
            setRedeeming(false);
        }
    };

    const customCreditsNumber = Math.max(0, Math.floor(Number(customCredits) || 0));
    const customTier = [...(customTopup?.tiers || [])].reverse().find((tier) => customCreditsNumber >= tier.minCredits);
    const customAmountFen = customCreditsNumber > 0 ? Math.round((customCreditsNumber * 100 * (customTier?.discountPermille || 1000)) / 1000) : 0;
    const customValid = Boolean(customTopup?.enabled) && customCreditsNumber >= (customTopup?.minCredits || 10) && customCreditsNumber <= (customTopup?.maxCredits || 100000);

    const startPayment = async () => {
        if (!selectedProvider) {
            message.error("请选择支付方式");
            return;
        }
        if (customSelected && !customValid) {
            message.error(`自定义积分需在 ${customTopup?.minCredits || 10} 到 ${customTopup?.maxCredits || 100000} 之间`);
            return;
        }
        if (!customSelected && !selectedProduct) {
            message.error("请选择充值商品");
            return;
        }
        if (!customSelected && selectedProduct && !selectedProduct.canPurchase) {
            message.error("该充值商品当前不可购买，请刷新后重试");
            return;
        }
        setPaymentCreating(true);
        try {
            if (!idempotencyKey.current) idempotencyKey.current = createClientUUID();
            const result = await createPaymentOrder(
                customSelected ? { customCredits: customCreditsNumber, providerId: selectedProvider.id, idempotencyKey: idempotencyKey.current } : { productId: selectedProduct!.id, providerId: selectedProvider.id, idempotencyKey: idempotencyKey.current },
            );
            idempotencyKey.current = "";
            setPaymentOrder(result.order);
            if (result.order.status === "credited") await announceWalletUpdated(result.order.id);
            if (result.order.checkout.mode === "redirect" && result.order.checkout.url) {
                window.location.assign(result.order.checkout.url);
                return;
            }
            setPaymentOpen(true);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "创建支付订单失败");
        } finally {
            setPaymentCreating(false);
        }
    };

    async function refreshPaymentStatus(orderId = paymentOrder?.id, silent = false) {
        if (!orderId || paymentQuerying) return;
        setPaymentQuerying(true);
        try {
            const result = await queryPaymentOrder(orderId);
            setPaymentOrder(result.order);
            if (result.order.status === "credited") {
                await announceWalletUpdated(result.order.id);
                if (!silent) message.success(result.order.orderKind === "plan" ? "支付已确认，订阅已生效" : "支付已确认，积分已到账");
            } else if (!silent && result.order.status === "closed") message.warning("订单已关闭，未产生积分充值");
            else if (!silent) message.info("渠道尚未确认支付，请稍后再试");
        } catch (error) {
            if (!silent) message.error(error instanceof Error ? error.message : "查询支付结果失败");
        } finally {
            setPaymentQuerying(false);
        }
    }

    const cancelPayment = async () => {
        if (!paymentOrder) return;
        setPaymentQuerying(true);
        try {
            const result = await closePaymentOrder(paymentOrder.id);
            setPaymentOrder(result.order);
            if (result.order.status === "credited") await announceWalletUpdated(result.order.id);
            else message.success("未支付订单已关闭");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "关闭订单失败");
        } finally {
            setPaymentQuerying(false);
        }
    };

    const retryCheckout = async () => {
        if (!paymentOrder) return;
        setPaymentQuerying(true);
        try {
            const result = await refreshPaymentCheckout(paymentOrder.id);
            setPaymentOrder(result.order);
            if (result.order.checkout.mode === "redirect" && result.order.checkout.url) window.location.assign(result.order.checkout.url);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "刷新支付入口失败");
        } finally {
            setPaymentQuerying(false);
        }
    };

    const available = wallet?.account.availableMicrocredits ?? 0;
    const totalPages = Math.max(1, Math.ceil((wallet?.total || 0) / 20));

    const shell = (
        <div className="workspace-wallet-shell">
            <header className="workspace-wallet-header">
                <div>
                    <span className="workspace-wallet-kicker">
                        {marketMode ? <Gem /> : <Coins />}
                        {marketMode ? "积分超市" : balanceMode ? "积分余额" : "积分中心"}
                    </span>
                    <h2>{marketMode ? "积分充值与订阅套餐" : balanceMode ? "积分余额与记录" : billingCopy?.walletTitle || "充值、兑换与消费记录"}</h2>
                    <p>{marketMode ? "充值积分、选择订阅套餐或扩容存储空间" : balanceMode ? "查看积分明细、订单和兑换记录" : billingCopy?.walletSubtitle || "为下一次创作补充积分，随时查看每一笔收支。"}</p>
                </div>
                <div className="workspace-wallet-balance-row">
                    {subscriptionsEnabled && activeSubscription ? (
                        <button type="button" className="workspace-wallet-subscription" onClick={() => setTab("plans")} aria-label={`当前订阅 ${activeSubscription.planName}，点击查看套餐详情`}>
                            <span className="workspace-wallet-subscription-head">
                                <span className="workspace-wallet-subscription-name">{activeSubscription.planName}</span>
                                <span className="workspace-wallet-subscription-expire">有效期至 {new Date(activeSubscription.expireAt).toLocaleDateString("zh-CN")}</span>
                            </span>
                            <span className="workspace-wallet-subscription-windows">
                                {orderedQuotaWindows(activeQuota).map((window) => (
                                    <span key={window.periodType} className="workspace-wallet-subscription-window">
                                        <span className="workspace-wallet-subscription-window-copy">
                                            <span>{window.label}</span>
                                            <span className="workspace-wallet-subscription-window-usage">
                                                {window.usedLabel} / {window.grantedLabel}
                                            </span>
                                        </span>
                                        <span
                                            className={cn("workspace-wallet-subscription-track", window.tone === "warn" && "is-warn", window.tone === "critical" && "is-critical")}
                                            role="progressbar"
                                            aria-label={`${window.label}额度使用进度`}
                                            aria-valuemin={0}
                                            aria-valuemax={100}
                                            aria-valuenow={Math.round(window.percent)}
                                            aria-valuetext={`${window.label}已用 ${window.usedLabel} / ${window.grantedLabel}`}
                                        >
                                            <span style={{ width: `${window.percent}%` }} />
                                        </span>
                                    </span>
                                ))}
                            </span>
                        </button>
                    ) : null}
                    <div className="workspace-wallet-balance">
                        <span>账户积分</span>
                        <strong>{wallet ? formatCredits(available, 6) : "--"}</strong>
                        <small>冻结 {wallet ? formatCredits(wallet.account.reservedMicrocredits, 6) : "--"}</small>
                    </div>
                </div>
            </header>

            <div className="workspace-wallet-tabs" role="tablist" aria-label={marketMode ? "积分超市" : balanceMode ? "积分余额" : "积分中心"}>
                {!balanceMode ? (
                    <button type="button" role="tab" aria-selected={tab === "topup"} onClick={() => setTab("topup")}>
                        <WalletCards />
                        {marketMode ? "积分充值" : "充值"}
                    </button>
                ) : null}
                {!balanceMode ? (
                    <button
                        type="button"
                        role="tab"
                        aria-selected={tab === "storage"}
                        onClick={() => {
                            setTab("storage");
                            const first = storageProducts.find((item) => item.canPurchase) || storageProducts.find((item) => item.enabled);
                            if (first) setSelectedProductId(first.id);
                        }}
                    >
                        <HardDrive />
                        存储空间
                    </button>
                ) : null}
                {balanceMode || !marketMode ? (
                    <button type="button" role="tab" aria-selected={tab === "redeem"} onClick={() => setTab("redeem")}>
                        <TicketCheck />
                        兑换
                    </button>
                ) : null}
                {!balanceMode && subscriptionsEnabled ? (
                    <button type="button" role="tab" aria-selected={tab === "plans"} onClick={() => setTab("plans")}>
                        <Gem />
                        订阅套餐
                    </button>
                ) : null}
                {balanceMode || !marketMode ? (
                    <>
                        <button type="button" role="tab" aria-selected={tab === "orders"} onClick={() => setTab("orders")}>
                            <ReceiptText />
                            我的订单
                        </button>
                        <button type="button" role="tab" aria-selected={tab === "history"} onClick={() => setTab("history")}>
                            <History />
                            积分消耗历史
                        </button>
                    </>
                ) : null}
            </div>

            {tab === "storage" ? (
                <div className="workspace-wallet-content is-topup">
                    <section className="workspace-wallet-section">
                        <div className="workspace-wallet-section-heading">
                            <div>
                                <h3>存储空间</h3>
                                <p>账号画布、素材和上传文件共用一个容量池；扩容后立即生效。</p>
                            </div>
                            <HardDrive />
                        </div>
                        <div className={`workspace-wallet-storage-meter is-${storageMeter.tone}`}>
                            <div className="workspace-wallet-storage-copy">
                                <strong>{storageUsage.isLoading ? "加载中…" : `${storageMeter.usedLabel} / ${storageMeter.totalLabel}`}</strong>
                                <span>
                                    {storageMeter.percentLabel}
                                    {storageMeter.state === "read_only" ? " · 已超出宽限期，仅可读取、删除与扩容" : storageMeter.state === "grace" ? ` · 已超额，宽限期内仅可删除与扩容（${storageMeter.readOnlyAtLabel} 后转只读）` : " · 容量充足"}
                                </span>
                            </div>
                            <div className="workspace-wallet-storage-track" role="progressbar" aria-valuenow={Math.round(storageMeter.percent)} aria-valuemin={0} aria-valuemax={100}>
                                <span style={{ width: `${Math.max(2, storageMeter.percent)}%` }} />
                            </div>
                            <small>
                                基础容量 {storageMeter.baseLabel} · 已购扩容 {storageMeter.purchasedLabel} · 剩余 {storageMeter.remainingLabel}
                            </small>
                        </div>
                        {paymentsLoading ? (
                            <Skeleton active paragraph={{ rows: 4 }} />
                        ) : storageProducts.length && providers.length ? (
                            <>
                                <div className="workspace-wallet-products">
                                    {storageProducts.map((product) => (
                                        <button
                                            key={product.id}
                                            type="button"
                                            className={cn("workspace-wallet-product", selectedProductId === product.id && "is-selected")}
                                            aria-pressed={selectedProductId === product.id}
                                            disabled={!product.canPurchase}
                                            onClick={() => setSelectedProductId(product.id)}
                                        >
                                            <span>{product.name}</span>
                                            <strong>+{formatStorageCapacity(product.storageBytes)}</strong>
                                            <small>
                                                ¥ {(product.amountFen / 100).toFixed(2)} · {formatStorageDuration(product.storageDurationDays)}
                                                {product.description ? ` · ${product.description}` : ""}
                                            </small>
                                            {selectedProductId === product.id ? <Check /> : null}
                                        </button>
                                    ))}
                                </div>
                                <div className="workspace-wallet-provider-row">
                                    <div className="workspace-wallet-providers" role="radiogroup" aria-label="支付方式">
                                        {providers.map((provider) => (
                                            <button
                                                key={provider.id}
                                                type="button"
                                                role="radio"
                                                aria-checked={selectedProviderId === provider.id}
                                                className={selectedProviderId === provider.id ? "is-selected" : ""}
                                                onClick={() => setSelectedProviderId(provider.id)}
                                            >
                                                <CreditCard />
                                                {provider.name}
                                            </button>
                                        ))}
                                    </div>
                                    <Button type="primary" size="large" loading={paymentCreating} disabled={!selectedProduct || !selectedProvider} onClick={() => void startPayment()}>
                                        扩容
                                    </Button>
                                </div>
                            </>
                        ) : (
                            <div className="workspace-wallet-inline-state">
                                <CircleAlert />
                                <div>
                                    <strong>暂无可购买的存储扩容</strong>
                                    <span>请先在后台启用存储商品并配置支付渠道。</span>
                                </div>
                            </div>
                        )}
                    </section>
                </div>
            ) : tab === "plans" && subscriptionsEnabled ? (
                <SubscriptionPlansTab providers={providers} providersLoading={paymentsLoading} initialSpecId={initialPlanSpecId} autoCheckout={autoPlanCheckout} />
            ) : tab === "orders" ? (
                <WorkspaceWalletOrdersTab />
            ) : tab === "topup" ? (
                <div className="workspace-wallet-content is-topup">
                    <div className="wallet-billing-c-head">
                        <div>
                            <h3>{billingCopy?.topupTitle || "在线充值"}</h3>
                            <p>{billingCopy?.topupSubtitle || "选择积分套餐和支付方式。"}</p>
                        </div>
                        <CreditCard />
                    </div>
                    {paymentsLoading ? (
                        <Skeleton active paragraph={{ rows: 4 }} />
                    ) : providers.length && (creditProducts.length || customTopup?.enabled) ? (
                        <div className="wallet-billing-c-grid">
                            <div className="wallet-billing-c-left">
                                <div className="wallet-plan-options" role="radiogroup" aria-label="充值档位">
                                    {creditProducts.map((product) => {
                                        const unavailable = !product.canPurchase;
                                        return (
                                            <button
                                                key={product.id}
                                                type="button"
                                                role="radio"
                                                aria-checked={!customSelected && selectedProductId === product.id}
                                                className={cn("wallet-plan-option", !customSelected && selectedProductId === product.id && "is-selected")}
                                                disabled={unavailable}
                                                onClick={() => {
                                                    setCustomSelected(false);
                                                    setSelectedProductId(product.id);
                                                }}
                                            >
                                                <span className="wallet-plan-radio" aria-hidden="true" />
                                                <span className="wallet-plan-copy">
                                                    <strong>{product.name}</strong>
                                                    <small>
                                                        {product.description ||
                                                            `${formatCredits(product.creditsMicrocredits + (product.bonusCreditsMicrocredits || 0), 6)} 积分${product.bonusCreditsMicrocredits > 0 ? `（含加赠 ${formatCredits(product.bonusCreditsMicrocredits, 6)}）` : ""} · 不限购`}
                                                    </small>
                                                </span>
                                                <span className="wallet-plan-price">
                                                    <b>¥{(product.amountFen / 100).toFixed(2)}</b>
                                                    <em>{product.canPurchase ? "不限量" : "暂不可购"}</em>
                                                </span>
                                            </button>
                                        );
                                    })}
                                    {customTopup?.enabled ? (
                                        <div className={cn("wallet-plan-option wallet-custom-topup", customSelected && "is-selected")} role="radio" aria-checked={customSelected} onClick={() => setCustomSelected(true)}>
                                            <span className="wallet-plan-radio" aria-hidden="true" />
                                            <span className="wallet-plan-copy">
                                                <strong>自定义充值</strong>
                                                <small>
                                                    ¥1 = 1 积分 · 阶梯折扣 · {customTopup.minCredits} – {customTopup.maxCredits.toLocaleString("zh-CN")} 积分
                                                </small>
                                            </span>
                                            <span className="wallet-custom-input" onClick={(event) => event.stopPropagation()}>
                                                <Input
                                                    value={customCredits}
                                                    onChange={(event) => {
                                                        setCustomSelected(true);
                                                        setCustomCredits(event.target.value.replace(/[^0-9]/g, ""));
                                                    }}
                                                    suffix="积分"
                                                    aria-label="自定义积分"
                                                />
                                                <small>{customAmountFen > 0 ? `= ¥${(customAmountFen / 100).toFixed(2)}` : "输入积分数量"}</small>
                                            </span>
                                        </div>
                                    ) : null}
                                </div>
                            </div>
                            <aside className="wallet-plan-summary">
                                <span className="wallet-plan-summary-kicker">已选充值</span>
                                <h4>{customSelected ? `自定义 · ${customCreditsNumber.toLocaleString("zh-CN")} 积分` : selectedProduct?.name || "请选择档位"}</h4>
                                <div className="wallet-plan-summary-row">
                                    <span>到账积分</span>
                                    <b>{customSelected ? customCreditsNumber.toLocaleString("zh-CN") : selectedProduct ? formatCredits(selectedProduct.creditsMicrocredits + (selectedProduct.bonusCreditsMicrocredits || 0), 6) : "—"}</b>
                                </div>
                                <div className="wallet-plan-summary-row">
                                    <span>有效期</span>
                                    <b>365 天</b>
                                </div>
                                <div className="wallet-plan-summary-total">
                                    <span>应付</span>
                                    <b>¥{customSelected ? (customAmountFen / 100).toFixed(2) : selectedProduct ? (selectedProduct.amountFen / 100).toFixed(2) : "0.00"}</b>
                                </div>
                                <div className="wallet-plan-summary-providers" role="radiogroup" aria-label="支付方式">
                                    {providers.map((provider) => (
                                        <button
                                            key={provider.id}
                                            type="button"
                                            role="radio"
                                            aria-checked={selectedProviderId === provider.id}
                                            className={selectedProviderId === provider.id ? "is-selected" : ""}
                                            onClick={() => setSelectedProviderId(provider.id)}
                                        >
                                            <CreditCard />
                                            {paymentProviderLabel(provider.name)}
                                        </button>
                                    ))}
                                </div>
                                <Button type="primary" size="large" block loading={paymentCreating} disabled={!selectedProvider || (customSelected ? !customValid : !selectedProduct?.canPurchase)} onClick={() => void startPayment()}>
                                    立即充值
                                </Button>
                                <p className="wallet-plan-summary-safe">{billingCopy?.securityNote || "微信 / 支付宝安全支付"}</p>
                                {billingCopy?.highlightNote ? <div className="wallet-plan-summary-highlight">{billingCopy.highlightNote}</div> : null}
                            </aside>
                        </div>
                    ) : (
                        <div className="workspace-wallet-inline-state">
                            <CircleAlert />
                            <div>
                                <strong>在线充值暂不可用</strong>
                                <span>当前没有已启用的充值商品或支付渠道。</span>
                            </div>
                        </div>
                    )}
                </div>
            ) : tab === "redeem" ? (
                <div className="workspace-wallet-content is-redeem">
                    <section className="workspace-wallet-section is-redeem">
                        <div className="workspace-wallet-section-heading">
                            <div>
                                <h3>兑换码</h3>
                                <p>
                                    购买后请复制卡密，返回此处兑换。
                                    {redeemPurchaseUrl ? (
                                        <a className="workspace-wallet-redeem-link" href={redeemPurchaseUrl} target="_blank" rel="noopener noreferrer">
                                            获取兑换码
                                        </a>
                                    ) : null}
                                </p>
                            </div>
                            <TicketCheck />
                        </div>
                        <div className="workspace-wallet-redeem-row">
                            <Input size="large" value={code} maxLength={32} placeholder="输入 32 位兑换码" onChange={(event) => setCode(event.target.value.replace(/\s/g, ""))} onPressEnter={() => void redeem()} />
                            <Button size="large" loading={redeeming} disabled={code.trim().length !== 32} onClick={() => void redeem()}>
                                确认兑换
                            </Button>
                        </div>
                    </section>
                </div>
            ) : (
                <div className="workspace-wallet-content is-history">
                    <div className="workspace-wallet-history-toolbar">
                        <div>
                            <h3>积分消耗历史</h3>
                            <p>包含充值、兑换、套餐与账户积分消费及退款。</p>
                        </div>
                        <Button type="text" icon={<RefreshCw />} loading={walletLoading} onClick={() => void reloadWallet(page)}>
                            刷新
                        </Button>
                    </div>
                    <div className="workspace-wallet-history-scroll">
                        {walletError ? (
                            <div className="workspace-wallet-inline-state is-error">
                                <CircleAlert />
                                <div>
                                    <strong>记录加载失败</strong>
                                    <span>{walletError}</span>
                                </div>
                                <Button onClick={() => void reloadWallet(page)}>重试</Button>
                            </div>
                        ) : walletLoading && !wallet ? (
                            <Skeleton active paragraph={{ rows: 6 }} />
                        ) : wallet?.entries.length ? (
                            <div className="workspace-wallet-ledger">
                                {wallet.entries.map((entry) => (
                                    <WalletLedgerRow key={entry.id} entry={entry} />
                                ))}
                            </div>
                        ) : (
                            <div className="workspace-wallet-empty">
                                <History />
                                <strong>还没有积分记录</strong>
                                <span>完成充值、兑换或生成任务后，记录会显示在这里。</span>
                            </div>
                        )}
                    </div>
                    <div className="workspace-wallet-pagination">
                        <span>
                            第 {page} / {totalPages} 页
                        </span>
                        <button
                            type="button"
                            disabled={page <= 1 || walletLoading}
                            aria-label="上一页"
                            onClick={() => {
                                const next = page - 1;
                                setPage(next);
                                void reloadWallet(next);
                            }}
                        >
                            <ChevronLeft />
                        </button>
                        <button
                            type="button"
                            disabled={page >= totalPages || walletLoading}
                            aria-label="下一页"
                            onClick={() => {
                                const next = page + 1;
                                setPage(next);
                                void reloadWallet(next);
                            }}
                        >
                            <ChevronRight />
                        </button>
                    </div>
                </div>
            )}
            {creditsAgreementPublished && (tab === "topup" || tab === "redeem" || tab === "plans") ? (
                <p className="workspace-wallet-agreement">
                    购买、兑换与消费前请阅读
                    <Link to="/agreement/credits" target="_blank" rel="noopener noreferrer">
                        《积分协议》
                    </Link>
                </p>
            ) : null}
        </div>
    );

    return (
        <>
            {standalone ? (
                <div className="workspace-wallet-standalone">{shell}</div>
            ) : (
                <AppModal flush open={open} title={null} footer={null} centered width="min(880px, calc(100vw - 28px))" onCancel={onClose} rootClassName="workspace-wallet-modal">
                    {shell}
                </AppModal>
            )}

            <AppModal
                open={paymentOpen}
                title={paymentOrder?.status === "credited" ? (paymentOrder.orderKind === "plan" ? "订阅已生效" : "充值完成") : paymentOrder?.checkout.mode === "qr_code" ? "扫码支付" : "确认支付结果"}
                centered
                width={430}
                onCancel={() => setPaymentOpen(false)}
                footer={paymentFooter(paymentOrder, paymentQuerying, () => setPaymentOpen(false), cancelPayment, refreshPaymentStatus, retryCheckout)}
            >
                {paymentOrder ? (
                    <div className="workspace-wallet-payment">
                        <span className="workspace-wallet-payment-icon">
                            <CreditCard />
                        </span>
                        <strong>¥ {(paymentOrder.amountFen / 100).toFixed(2)}</strong>
                        <p>
                            {paymentOrder.productName}
                            {paymentOrder.orderKind === "plan" ? "" : ` · ${formatCredits(paymentOrder.creditsMicrocredits, 6)} 积分`}
                        </p>
                        {paymentOrder.status === "pending" && paymentOrder.checkout.mode === "qr_code" && paymentOrder.checkout.value ? (
                            <>
                                <PaymentCheckoutCode value={paymentOrder.checkout.value} />
                                <span>请使用支付应用扫码完成支付</span>
                            </>
                        ) : null}
                        <PaymentStatus order={paymentOrder} now={clock} />
                    </div>
                ) : null}
            </AppModal>
        </>
    );
}

const LEDGER_MODEL_TOKENS: Record<string, string> = {
    gpt: "GPT",
    ai: "AI",
    glm: "GLM",
    h3: "H3",
    minimax: "MiniMax",
    deepseek: "DeepSeek",
    seedance: "Seedance",
    yingce: "Yingce",
    kling: "Kling",
    nano: "Nano",
    banana: "Banana",
    wan: "Wan",
};

/** 流水里只展示用户能理解的模型展示名，不把渠道内部字段直接摊开。 */
function ledgerModelLabel(model?: string): string {
    const raw = (model || "").trim();
    if (!raw) return "";
    return raw
        .split(/[-_\s]+/)
        .filter(Boolean)
        .map((part) => {
            const known = LEDGER_MODEL_TOKENS[part.toLowerCase()];
            if (known) return known;
            return part === part.toLowerCase() ? `${part.charAt(0).toUpperCase()}${part.slice(1)}` : part;
        })
        .join(" ");
}

export function WalletLedgerRow({ entry }: { entry: CreditLedgerEntry }) {
    const config = useEffectiveConfig();
    const positive = entry.amountMicrocredits > 0;
    const negative = entry.amountMicrocredits < 0;
    const note = entry.note ? (entry.type === "refund" ? generationErrorMessage(entry.note) : sanitizeUserVisibleError(entry.note)) : "";
    const configuredModel = entry.channelId ? `${entry.channelId}::${entry.model}` : entry.model;
    const displayName = entry.model ? modelDisplayName(config, configuredModel || "") : "";
    const model = displayName && displayName !== "系统模型" ? displayName : ledgerModelLabel(entry.model);
    const title =
        entry.type === "consume"
            ? model
                ? `使用${model}生成内容`
                : "生成内容"
            : entry.type === "refund"
              ? "任务失败自动退还积分"
              : entry.type === "payment_topup"
                ? "充值积分"
                : entry.type === "redeem"
                  ? "兑换码充值"
                  : entry.type === "signup_bonus"
                    ? "新用户注册赠送"
                    : entry.type === "checkin_bonus"
                      ? "每日签到奖励（限时有效）"
                      : entry.type === "checkin_expire"
                        ? "签到积分到期清零"
                        : entry.type === "admin_grant"
                          ? "管理员赠送积分"
                          : entry.type === "admin_adjustment"
                            ? "积分调整"
                            : entry.type === "plan_compensation"
                              ? "套餐补偿积分"
                              : entry.type === "invite_transfer"
                                ? "邀请奖励"
                                : entry.type === "referral_commission"
                                  ? "推广返佣"
                                  : note || "积分变动";
    const source = entry.planAmountMicrocredits > 0 ? `套餐积分 ${formatCredits(entry.planAmountMicrocredits, 6)}${entry.accountAmountMicrocredits > 0 ? ` · 账户积分 ${formatCredits(entry.accountAmountMicrocredits, 6)}` : ""}` : "";
    const task = entry.taskId ? `任务编号：${entry.taskId}` : "";
    const detail = [source, task, note].filter(Boolean).join(" · ");
    const tone = positive ? "is-income" : negative ? "is-consume" : "is-neutral";
    return (
        <article className="workspace-wallet-ledger-row">
            <span className={cn("workspace-wallet-ledger-icon", tone)}>{positive ? <Coins /> : <CreditCard />}</span>
            <div>
                <strong>{title}</strong>
                {detail ? <span title={detail}>{detail}</span> : null}
            </div>
            <time>{new Date(entry.createdAt).toLocaleString("zh-CN", { hour12: false })}</time>
            <b className={tone}>
                {positive ? "+" : ""}
                {formatCredits(entry.amountMicrocredits, 6)}
            </b>
        </article>
    );
}

function PaymentStatus({ order, now }: { order: PaymentOrder; now: number }) {
    if (order.status === "credited") return <div className="workspace-wallet-payment-status is-success">{order.orderKind === "plan" ? "支付已确认，订阅已生效" : "支付已确认，积分已经到账"}</div>;
    if (order.status === "closed") return <div className="workspace-wallet-payment-status">{order.orderKind === "plan" ? "订单已关闭，未开通订阅" : "订单已关闭，未产生积分充值"}</div>;
    if (order.status === "create_failed") return <div className="workspace-wallet-payment-status is-error">支付入口创建失败，请重新生成支付入口。</div>;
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

function paymentFooter(order: PaymentOrder | null, loading: boolean, close: () => void, cancel: () => Promise<void>, query: (id?: string, silent?: boolean) => Promise<void>, retry: () => Promise<void>) {
    if (order?.status === "pending")
        return [
            <Button key="cancel" danger disabled={loading} onClick={() => void cancel()}>
                关闭订单
            </Button>,
            <Button key="query" type="primary" loading={loading} onClick={() => void query()}>
                我已完成支付
            </Button>,
        ];
    if (order?.status === "create_failed")
        return [
            <Button key="close" onClick={close}>
                稍后处理
            </Button>,
            <Button key="retry" type="primary" loading={loading} onClick={() => void retry()}>
                重新生成支付入口
            </Button>,
        ];
    return [
        <Button key="done" type="primary" onClick={close}>
            完成
        </Button>,
    ];
}
