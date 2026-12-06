import { App, Button, Input, Skeleton } from "antd";
import { Check, ChevronLeft, ChevronRight, CircleAlert, Coins, CreditCard, Gem, HardDrive, History, ReceiptText, RefreshCw, TicketCheck, WalletCards } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { MembershipSchedule, membershipQueryKey, refreshMembershipAccess, useMembershipBoundary } from "@/components/payment/membership";
import { MembershipCard } from "./workspace-wallet-topup";
import { getMembership } from "@/services/api/membership";
import { usePaymentOrderFlow } from "@/components/payment/use-payment-order-flow";
import { WalletHistoryRow } from "./workspace-wallet-history-row";
import { SubscriptionPlansTab } from "./workspace-wallet-plans-tab";
import { WorkspaceWalletOrdersTab } from "./workspace-wallet-orders-tab";
import { AppModal } from "@/components/ui/product/app-modal";
import { formatCredits } from "@/constant/credits";
import { announceSubscriptionUpdated, useSubscriptionQuota } from "@/hooks/use-subscription-quota";
import { useBillingCopy, useCustomTopupConfig } from "@/hooks/use-billing-copy";
import { useAccountFileStorageUsage } from "@/hooks/use-account-file-storage-usage";
import { accountStorageMeter, formatStorageCapacity, formatStorageDuration } from "@/lib/account-storage-usage";
import { orderedQuotaWindows } from "@/lib/subscription-display";
import { fetchPublicAgreementsCached } from "@/services/api/agreements";
import { formatPaymentAmount, getPaymentSettings, listPaymentProviders, listTopupProducts, type PaymentProvider, type TopupProduct } from "@/services/api/payments";
import { getWallet, redeemCredits, type WalletHistoryType, type WalletSummary } from "@/services/api/wallet";
import { cn } from "@/lib/utils";
import { estimatePaymentCharge, paymentOptionsFromProviders } from "@/lib/payment-options";
import { openWorkspaceWallet, WORKSPACE_WALLET_OPEN_EVENT, type WorkspaceWalletOpenDetail } from "@/lib/workspace-wallet";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { useUserStore } from "@/stores/use-user-store";

type WalletModalTab = NonNullable<WorkspaceWalletOpenDetail["tab"]>;

export function WorkspaceWalletHost() {
    useMembershipBoundary();
    const creditsEnabled = useUserStore((state) => state.features.creditsEnabled);
    const loggedIn = useUserStore((state) => Boolean(state.user));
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
        setPendingPaymentOrderId(detail.paymentOrderId || "");
        setPaymentInvalid(Boolean(detail.paymentInvalid));
        setInitialTab(detail.category === "storage" ? "storage" : detail.tab || "topup");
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

    if (!loggedIn) return null;
    return (
        <WorkspaceWalletModal
            open={open}
            creditsEnabled={creditsEnabled}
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
    creditsEnabled = true,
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
    creditsEnabled?: boolean;
    marketMode?: boolean;
    balanceMode?: boolean;
    initialProductId?: string;
    initialPlanSpecId?: string;
    autoPlanCheckout?: boolean;
    standalone?: boolean;
}) {
    const queryClient = useQueryClient();
    const { t } = useTranslation();
    const { message } = App.useApp();
    const { data: billingCopy } = useBillingCopy();
    const { data: customTopup } = useCustomTopupConfig();
    const user = useUserStore((state) => state.user);
    const subscriptionsEnabled = useUserStore((state) => state.features.subscriptionsEnabled);
    const { subscription: activeSubscription, quota: activeQuota } = useSubscriptionQuota(user?.id, Boolean(user) && subscriptionsEnabled && open);
    const redeemPurchaseUrl = useAppearanceStore((state) => state.appearance.redeemPurchaseUrl);
    const [tab, setTab] = useState<WalletModalTab>("topup");
    const [walletResult, setWalletResult] = useState<{ type: WalletHistoryType; data: WalletSummary } | null>(null);
    const historyType = tab === "income" ? "income" : "expenses";
    const wallet = walletResult?.data;
    const historyWallet = walletResult?.type === historyType ? wallet : undefined;
    const [walletLoading, setWalletLoading] = useState(false);
    const [walletError, setWalletError] = useState("");
    const [page, setPage] = useState(1);
    const [products, setProducts] = useState<TopupProduct[]>([]);
    const [usdCnyRate, setUsdCnyRate] = useState("");
    const [providers, setProviders] = useState<PaymentProvider[]>([]);
    const [paymentsLoading, setPaymentsLoading] = useState(false);
    const [selectedProductId, setSelectedProductId] = useState("");
    const [selectedProviderId, setSelectedProviderId] = useState("");
    const [customSelected, setCustomSelected] = useState(false);
    const [customCredits, setCustomCredits] = useState("200");
    const [code, setCode] = useState("");
    const [redeeming, setRedeeming] = useState(false);
    const [creditsAgreementPublished, setCreditsAgreementPublished] = useState(false);
    const requestSequence = useRef(0);

    const storageUsage = useAccountFileStorageUsage(Boolean(user) && open);
    const storageMeter = useMemo(() => accountStorageMeter(storageUsage.data), [storageUsage.data]);
    const creditProducts = useMemo(() => products.filter((item) => item.kind === "credits"), [products]);
    const membershipProducts = useMemo(() => products.filter((item) => item.kind === "membership").sort((a, b) => (a.membershipDays ?? a.sortOrder) - (b.membershipDays ?? b.sortOrder)), [products]);
    const membershipEnd = useUserStore((state) => state.userGroup?.membershipEndsAt);
    const membership = useQuery({ queryKey: [...membershipQueryKey, user?.id], queryFn: getMembership, enabled: open && (Boolean(membershipEnd) || membershipProducts.length > 0) });
    const storageProducts = useMemo(() => products.filter((item) => item.kind === "storage"), [products]);
    const selectedProduct = useMemo(() => products.find((item) => item.id === selectedProductId), [products, selectedProductId]);
    const selectedMembership = !customSelected && selectedProduct?.kind === "membership" ? selectedProduct : undefined;
    const membershipUnavailable = Boolean(selectedMembership && (!membership.data?.salesEnabled || membership.error));
    const paymentOptions = useMemo(() => paymentOptionsFromProviders(providers), [providers]);
    const selectedProvider = useMemo(() => paymentOptions.find((item) => item.key === selectedProviderId), [paymentOptions, selectedProviderId]);

    useEffect(() => {
        if (!open) return;
        setTab(!creditsEnabled && initialTab !== "orders" ? "storage" : initialTab === "plans" && !subscriptionsEnabled ? "topup" : initialTab);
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
    }, [open, initialTab, subscriptionsEnabled, creditsEnabled]);

    const reloadWallet = async (targetPage = page, targetType: WalletHistoryType = historyType) => {
        if (!creditsEnabled) return;
        const sequence = ++requestSequence.current;
        setWalletLoading(true);
        setWalletError("");
        try {
            const result = await getWallet(targetPage, 20, targetType);
            if (sequence === requestSequence.current) setWalletResult({ type: targetType, data: result });
        } catch (error) {
            if (sequence === requestSequence.current) setWalletError(error instanceof Error ? error.message : "读取积分账户失败");
        } finally {
            if (sequence === requestSequence.current) setWalletLoading(false);
        }
    };

    useEffect(() => {
        if (!open) return;
        setPage(1);
        void reloadWallet(1, initialTab === "income" ? "income" : "expenses");
        setPaymentsLoading(true);
        Promise.all([listTopupProducts(), listPaymentProviders(), getPaymentSettings()])
            .then(([productResult, providerResult, settings]) => {
                setUsdCnyRate(settings.settings.usdCnyRate || "");
                setProducts(productResult.products.filter((item) => item.enabled));
                setProviders(providerResult.providers.filter((item) => item.enabled && item.pluginEnabled && item.configured));
                setSelectedProductId((current) => {
                    const requested = initialProductId ? productResult.products.find((item) => item.id === initialProductId) : undefined;
                    const kind = !creditsEnabled || initialTab === "storage" ? "storage" : "credits";
                    return (
                        requested?.id ||
                        (productResult.products.some((item) => item.id === current && item.kind === kind) ? current : "") ||
                        productResult.products.find((item) => item.kind === kind && item.canPurchase)?.id ||
                        productResult.products.find((item) => item.kind === kind && item.enabled)?.id ||
                        ""
                    );
                });
                const options = paymentOptionsFromProviders(providerResult.providers.filter((item) => item.enabled && item.pluginEnabled && item.configured));
                setSelectedProviderId((current) => (options.some((item) => item.key === current) ? current : options[0]?.key || ""));
            })
            .catch((error) => message.error(error instanceof Error ? error.message : "读取充值配置失败"))
            .finally(() => setPaymentsLoading(false));
    }, [open, initialProductId, initialTab, creditsEnabled]);

    useEffect(() => {
        if (!open || !paymentInvalid) return;
        message.error("支付结果无效，未产生积分充值");
    }, [open, paymentInvalid]);

    const announceWalletUpdated = async () => {
        setPage(1);
        await reloadWallet(1);
        window.dispatchEvent(new CustomEvent("wallet:updated"));
        announceSubscriptionUpdated();
    };

    const customCreditsNumber = Math.max(0, Math.floor(Number(customCredits) || 0));
    const customTier = [...(customTopup?.tiers || [])].reverse().find((tier) => customCreditsNumber >= tier.minCredits);
    const customAmountFen = customCreditsNumber > 0 ? Math.round((customCreditsNumber * 100 * (customTier?.discountPermille || 1000)) / 1000) : 0;
    const customValid = Boolean(customTopup?.enabled) && customCreditsNumber >= (customTopup?.minCredits || 10) && customCreditsNumber <= (customTopup?.maxCredits || 100000);

    const charge =
        selectedProvider && (customSelected || selectedProduct)
            ? estimatePaymentCharge(customSelected ? customAmountFen : selectedProduct!.amountFen, customSelected ? "CNY" : selectedProduct!.currency, selectedProvider.settlementCurrency, usdCnyRate)
            : null;

    const payment = usePaymentOrderFlow({
        onGranted: async (order) => {
            if (order.productKind === "membership") {
                await Promise.all([announceWalletUpdated(), membership.refetch({ throwOnError: true }), refreshMembershipAccess(), queryClient.invalidateQueries({ queryKey: ["drama-models"] })]);
                return;
            }
            if (order.productKind === "storage") await storageUsage.refetch();
            await announceWalletUpdated();
        },
    });

    useEffect(() => {
        payment.resetIdempotency();
    }, [selectedProductId, selectedProviderId, selectedMembership?.updatedAt, customSelected, customCredits]);

    useEffect(() => {
        if (!open || !pendingPaymentOrderId) return;
        void payment.showOrder(pendingPaymentOrderId);
    }, [open, pendingPaymentOrderId]);

    const openHistory = (nextTab: "income" | "history") => {
        setTab(nextTab);
        setPage(1);
        void reloadWallet(1, nextTab === "income" ? "income" : "expenses");
    };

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
        if (membershipUnavailable) {
            message.error(membership.error?.message || t("membership.empty"));
            return;
        }
        if (!charge) {
            message.error("当前商品无法通过该支付方式结算，请选择其他支付方式");
            return;
        }
        await payment.start(customSelected ? { customCredits: customCreditsNumber } : { productId: selectedProduct!.id, membershipVersion: selectedMembership?.updatedAt }, selectedProvider.providerId, selectedProvider.method);
    };

    const account = wallet?.account;
    const totalPages = Math.max(1, Math.ceil((historyWallet?.total || 0) / 20));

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
                    {creditsEnabled ? (
                        <div className="workspace-wallet-balance">
                            <span>账户积分</span>
                            <strong>{account ? formatCredits(account.availableMicrocredits, 6) : "--"}</strong>
                            <small>冻结 {account ? formatCredits(account.reservedMicrocredits, 6) : "--"}</small>
                        </div>
                    ) : null}
                </div>
            </header>

            <div className="workspace-wallet-tabs" role="tablist" aria-label={marketMode ? "积分超市" : balanceMode ? "积分余额" : "积分中心"}>
                {creditsEnabled && !balanceMode ? (
                    <button
                        type="button"
                        role="tab"
                        aria-selected={tab === "topup"}
                        onClick={() => {
                            setTab("topup");
                            if (selectedProduct?.kind === "storage") setSelectedProductId(creditProducts.find((item) => item.canPurchase)?.id || "");
                        }}
                    >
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
                            setCustomSelected(false);
                            const first = storageProducts.find((item) => item.canPurchase) || storageProducts.find((item) => item.enabled);
                            if (first) setSelectedProductId(first.id);
                        }}
                    >
                        <HardDrive />
                        存储空间
                    </button>
                ) : null}
                {creditsEnabled && (balanceMode || !marketMode) ? (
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
                        {creditsEnabled ? (
                            <>
                                <button type="button" role="tab" aria-selected={tab === "income"} onClick={() => openHistory("income")}>
                                    <Coins />
                                    充值记录
                                </button>
                                <button type="button" role="tab" aria-selected={tab === "history"} onClick={() => openHistory("history")}>
                                    <History />
                                    积分消耗历史
                                </button>
                            </>
                        ) : null}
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
                                                {formatPaymentAmount(product.amountFen, product.currency)} · {formatStorageDuration(product.storageDurationDays)}
                                                {product.description ? ` · ${product.description}` : ""}
                                            </small>
                                            {selectedProductId === product.id ? <Check /> : null}
                                        </button>
                                    ))}
                                </div>
                                <div className="workspace-wallet-provider-row">
                                    <div className="workspace-wallet-providers" role="radiogroup" aria-label="支付方式">
                                        {paymentOptions.map((provider) => (
                                            <button
                                                key={provider.key}
                                                type="button"
                                                role="radio"
                                                aria-checked={selectedProviderId === provider.key}
                                                className={selectedProviderId === provider.key ? "is-selected" : ""}
                                                onClick={() => setSelectedProviderId(provider.key)}
                                            >
                                                <CreditCard />
                                                {provider.name}
                                            </button>
                                        ))}
                                    </div>
                                    <Button type="primary" size="large" loading={payment.creating} disabled={!selectedProduct || !selectedProvider || !charge} onClick={() => void startPayment()}>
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
                <WorkspaceWalletOrdersTab onOpen={(id) => void payment.showOrder(id)} updatedOrder={payment.order} />
            ) : tab === "topup" ? (
                <div className="workspace-wallet-content is-topup">
                    <div className="wallet-billing-c-head">
                        <div>
                            <h3>{billingCopy?.topupTitle || "在线充值"}</h3>
                            <p>{billingCopy?.topupSubtitle || "选择积分套餐和支付方式。"}</p>
                        </div>
                        <CreditCard />
                    </div>
                    {membershipProducts.length || membership.data?.periods.length || membership.error ? (
                        <section data-topup-kind="membership" className="wallet-topup-group is-membership" aria-label={t("membership.group")}>
                            <h3>{t("membership.group")}</h3>
                            <p>{t("membership.description")}</p>
                            <div className="wallet-topup-grid">
                                {membershipProducts.map((product) => (
                                    <MembershipCard
                                        key={product.id}
                                        product={product}
                                        selected={selectedMembership?.id === product.id}
                                        onSelect={() => {
                                            setCustomSelected(false);
                                            setSelectedProductId(product.id);
                                        }}
                                    />
                                ))}
                            </div>
                            {membership.error ? <p role="alert">{membership.error.message}</p> : membership.data && <MembershipSchedule state={membership.data} selected={selectedMembership} />}
                        </section>
                    ) : null}
                    {paymentsLoading ? (
                        <Skeleton active paragraph={{ rows: 4 }} />
                    ) : providers.length && (creditProducts.length || membershipProducts.length || customTopup?.enabled) ? (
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
                                                    <b>{formatPaymentAmount(product.amountFen, product.currency)}</b>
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
                                    <b>{selectedMembership ? t("membership.duration", { days: selectedMembership.membershipDays }) : "365 天"}</b>
                                </div>
                                <div className="wallet-plan-summary-total">
                                    <span>应付</span>
                                    <b>{formatPaymentAmount(customSelected ? customAmountFen : selectedProduct?.amountFen || 0, customSelected ? "CNY" : selectedProduct?.currency || "CNY")}</b>
                                </div>
                                {charge && charge.currency !== (customSelected ? "CNY" : selectedProduct?.currency) ? <p>实际支付 {formatPaymentAmount(charge.amountFen, charge.currency)}</p> : null}
                                <div className="wallet-plan-summary-providers" role="radiogroup" aria-label="支付方式">
                                    {paymentOptions.map((provider) => (
                                        <button
                                            key={provider.key}
                                            type="button"
                                            role="radio"
                                            aria-checked={selectedProviderId === provider.key}
                                            className={selectedProviderId === provider.key ? "is-selected" : ""}
                                            onClick={() => setSelectedProviderId(provider.key)}
                                        >
                                            <CreditCard />
                                            {provider.name}
                                        </button>
                                    ))}
                                </div>
                                <Button
                                    type="primary"
                                    size="large"
                                    block
                                    loading={payment.creating}
                                    disabled={!selectedProvider || !charge || membershipUnavailable || (customSelected ? !customValid : !selectedProduct?.canPurchase)}
                                    onClick={() => void startPayment()}
                                >
                                    {selectedMembership ? t("account.wallet.topup.payNow") : "立即充值"}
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
                            <h3>{tab === "income" ? "充值记录" : "积分消耗历史"}</h3>
                            <p>{tab === "income" ? "包含在线充值、兑换与积分赠送。" : "按订单查看套餐与账户积分消费、结算及退款。"}</p>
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
                        ) : walletLoading && !historyWallet ? (
                            <Skeleton active paragraph={{ rows: 6 }} />
                        ) : historyWallet?.entries.length ? (
                            <div className="workspace-wallet-ledger">
                                {historyWallet.entries.map((entry) => (
                                    <WalletHistoryRow key={entry.id} entry={entry} />
                                ))}
                            </div>
                        ) : (
                            <div className="workspace-wallet-empty">
                                <History />
                                <strong>{tab === "income" ? "还没有充值记录" : "还没有积分记录"}</strong>
                                <span>{tab === "income" ? "完成充值、兑换或领取奖励后，记录会显示在这里。" : "提交生成任务后，消费与结算记录会显示在这里。"}</span>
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

            {payment.dialog}
        </>
    );
}
