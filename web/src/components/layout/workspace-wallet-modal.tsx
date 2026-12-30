import { useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Input, Skeleton } from "antd";
import { ChevronDown, ChevronLeft, ChevronRight, CircleAlert, Coins, CreditCard, HardDrive, History, RefreshCw, TicketCheck, WalletCards } from "lucide-react";
import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { useLocation, useNavigate } from "react-router";
import { useTranslation } from "react-i18next";

import { WalletTopupPanel, type TopupCategory } from "@/components/layout/workspace-wallet-topup";
import { WalletHistoryRow } from "@/components/layout/workspace-wallet-history-row";
import { WorkspaceErrorState } from "@/components/layout/workspace-state";
import { usePaymentOrderFlow } from "@/components/payment/use-payment-order-flow";
import { membershipQueryKey, refreshMembershipAccess, useMembershipBoundary } from "@/components/payment/membership";
import { getMembership } from "@/services/api/membership";
import { PaymentOrdersPanel, paymentOrdersQueryKey } from "@/components/payment/payment-orders-panel";
import { AppModal } from "@/components/ui/product/app-modal";
import { formatCredits } from "@/constant/credits";
import { useAccountFileStorageUsage } from "@/hooks/use-account-file-storage-usage";
import { accountFileStorageUsageQueryKey, accountStorageMeter } from "@/lib/account-storage-usage";
import { progressFillStyle } from "@/lib/progress-fill";
import { estimatePaymentCharge, paymentOptionsFromProviders, type PaymentOption } from "@/lib/payment-options";
import { getPaymentSettings, listPaymentProviders, listTopupProducts, type PaymentOrder, type TopupProduct, type TopupProductKind } from "@/services/api/payments";
import { listMyStorageGrants } from "@/services/api/storage-grants";
import { getWallet, redeemCredits, resolveGeneralCreditSources, totalAvailableMicrocredits, totalReservedMicrocredits, type WalletHistoryType, type WalletSummary } from "@/services/api/wallet";
import { openWorkspaceWallet, WORKSPACE_WALLET_OPEN_EVENT, type WorkspaceWalletOpenDetail } from "@/lib/workspace-wallet";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { useUserStore } from "@/stores/use-user-store";

const walletTabs = [
    { id: "topup", label: "account.wallet.tabTopup", icon: WalletCards },
    { id: "orders", label: "account.payment.ordersTitle", icon: CreditCard },
    { id: "redeem", label: "account.wallet.tabRedeem", icon: TicketCheck },
    { id: "income", label: "account.wallet.tabIncome", icon: Coins },
    { id: "history", label: "account.wallet.tabHistory", icon: History },
] as const;

type WalletModalTab = (typeof walletTabs)[number]["id"];

function navigateTabs(event: KeyboardEvent<HTMLDivElement>) {
    if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
    event.preventDefault();
    const tabs = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('[role="tab"]'));
    const current = tabs.findIndex((item) => item.getAttribute("aria-selected") === "true");
    const step = event.key === "ArrowRight" ? 1 : -1;
    const next = event.key === "Home" ? 0 : event.key === "End" ? tabs.length - 1 : (current + step + tabs.length) % tabs.length;
    tabs[next].focus();
    if (current !== next) tabs[next].click();
}

const storageGrantsQueryKey = ["account-storage-grants"] as const;

export function WorkspaceWalletHost() {
    useMembershipBoundary();
    const creditsEnabled = useUserStore((state) => state.features.creditsEnabled);
    const loggedIn = useUserStore((state) => Boolean(state.user));
    const { pathname, search } = useLocation();
    const navigate = useNavigate();
    const [open, setOpen] = useState(false);
    const [openDetail, setOpenDetail] = useState<WorkspaceWalletOpenDetail>({});

    // 积分关闭时仍要能打开充值页购买存储空间，只是隐藏积分余额、兑换和积分记录。
    const applyOpen = (detail: WorkspaceWalletOpenDetail = {}) => {
        setOpenDetail(detail);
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
            initialTab={openDetail.tab}
            initialCategory={openDetail.category}
            pendingPaymentOrderId={openDetail.paymentOrderId}
            paymentInvalid={openDetail.paymentInvalid}
            onClose={() => {
                setOpen(false);
                setOpenDetail({});
            }}
        />
    );
}

export function WorkspaceWalletModal({
    open,
    onClose,
    creditsEnabled = true,
    initialTab,
    initialCategory,
    pendingPaymentOrderId,
    paymentInvalid,
}: {
    open: boolean;
    onClose: () => void;
    creditsEnabled?: boolean;
    initialTab?: WalletModalTab;
    initialCategory?: TopupCategory;
    pendingPaymentOrderId?: string;
    paymentInvalid?: boolean;
}) {
    const { t } = useTranslation();
    const { message } = App.useApp();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const redeemPurchaseUrl = useAppearanceStore((state) => state.appearance.redeemPurchaseUrl);
    const [tab, setTab] = useState<WalletModalTab>("topup");
    const panelId = useId();
    const redeemTabRef = useRef<HTMLButtonElement>(null);
    const creditDetailsId = useId();
    const [creditDetailsOpen, setCreditDetailsOpen] = useState(false);
    const [focusKind, setFocusKind] = useState<TopupProductKind | undefined>();
    const [focusToken, setFocusToken] = useState(0);
    const [walletResult, setWalletResult] = useState<{ type: WalletHistoryType; data: WalletSummary } | null>(null);
    const [walletLoading, setWalletLoading] = useState(false);
    const [walletError, setWalletError] = useState("");
    const [page, setPage] = useState(1);
    const [products, setProducts] = useState<TopupProduct[]>([]);
    const [paymentOptions, setPaymentOptions] = useState<PaymentOption[]>([]);
    const [usdCnyRate, setUsdCnyRate] = useState("");
    const [paymentsLoading, setPaymentsLoading] = useState(false);
    const [paymentsError, setPaymentsError] = useState("");
    const [paymentRetry, setPaymentRetry] = useState(0);
    const [selectedProductId, setSelectedProductId] = useState("");
    const [selectedOptionKey, setSelectedOptionKey] = useState("");
    const [code, setCode] = useState("");
    const [redeeming, setRedeeming] = useState(false);
    const requestSequence = useRef(0);
    const storageQuery = useAccountFileStorageUsage(open);
    const membershipEnd = useUserStore((state) => state.userGroup?.membershipEndsAt);
    const userId = useUserStore((state) => state.user?.id);
    const membership = useQuery({ queryKey: [...membershipQueryKey, userId], queryFn: getMembership, enabled: open && (Boolean(membershipEnd) || products.some((p) => p.kind === "membership")) });
    const grantsQuery = useQuery({ queryKey: storageGrantsQueryKey, queryFn: listMyStorageGrants, enabled: open });
    const storageMeter = accountStorageMeter(storageQuery.data);

    const selectedProduct = useMemo(() => products.find((item) => item.id === selectedProductId), [products, selectedProductId]);
    const selectedOption = useMemo(() => paymentOptions.find((item) => item.key === selectedOptionKey), [paymentOptions, selectedOptionKey]);
    const activeTab: WalletModalTab = creditsEnabled || tab === "orders" ? tab : "topup";
    const historyType = activeTab === "income" ? "income" : "expenses";
    const wallet = walletResult?.data;
    const historyWallet = walletResult?.type === historyType ? wallet : undefined;

    const reloadWallet = async (targetPage = page, targetType: WalletHistoryType = historyType) => {
        if (!creditsEnabled) return;
        const sequence = ++requestSequence.current;
        setWalletLoading(true);
        setWalletError("");
        try {
            const result = await getWallet(targetPage, 20, targetType);
            if (sequence === requestSequence.current) setWalletResult({ type: targetType, data: result });
        } catch (error) {
            if (sequence === requestSequence.current) setWalletError(error instanceof Error ? error.message : t("account.wallet.loadFailed"));
        } finally {
            if (sequence === requestSequence.current) setWalletLoading(false);
        }
    };

    const openHistory = (nextTab: "income" | "history") => {
        setTab(nextTab);
        setPage(1);
        void reloadWallet(1, nextTab === "income" ? "income" : "expenses");
    };

    useEffect(() => {
        if (!open) return;
        setTab(initialTab || "topup");
        setCreditDetailsOpen(false);
        setFocusKind(initialCategory && initialCategory !== "all" ? initialCategory : undefined);
        setPage(1);
        void reloadWallet(1, initialTab === "income" ? "income" : "expenses");
    }, [open]);

    useEffect(() => {
        if (!open) return;
        let disposed = false;
        setPaymentsLoading(true);
        setPaymentsError("");
        Promise.all([listTopupProducts(), listPaymentProviders(), getPaymentSettings()])
            .then(([productResult, providerResult, settingsResult]) => {
                if (disposed) return;
                const enabledProducts = productResult.products.filter((item) => item.enabled);
                const usableProviders = providerResult.providers.filter((item) => item.enabled && item.pluginEnabled && item.configured);
                const options = paymentOptionsFromProviders(usableProviders);
                setProducts(enabledProducts);
                setPaymentOptions(options);
                setUsdCnyRate(settingsResult.settings.usdCnyRate || "");
                // 从容量入口进入时优先选中存储空间套餐。
                const preferred = enabledProducts.filter((item) => !initialCategory || initialCategory === "all" || item.kind === initialCategory);
                setSelectedProductId((current) =>
                    current && enabledProducts.some((item) => item.id === current) && !initialCategory ? current : preferred.find((item) => item.canPurchase)?.id || enabledProducts.find((item) => item.canPurchase)?.id || "",
                );
                setSelectedOptionKey((current) => (current && options.some((item) => item.key === current) ? current : options[0]?.key || ""));
            })
            .catch((error) => {
                if (!disposed) setPaymentsError((error instanceof Error && error.message) || t("account.wallet.configLoadFailed"));
            })
            .finally(() => {
                if (!disposed) setPaymentsLoading(false);
            });
        return () => {
            disposed = true;
        };
    }, [open, initialCategory, paymentRetry]);

    useEffect(() => {
        if (!open || !paymentInvalid) return;
        message.error(t("account.wallet.paymentInvalid"));
    }, [open, paymentInvalid]);

    const announceWalletUpdated = async () => {
        setPage(1);
        await reloadWallet(1);
        window.dispatchEvent(new CustomEvent("wallet:updated"));
    };

    const announceGranted = async (order: PaymentOrder) => {
        if (order.productKind === "membership") {
            await Promise.all([announceWalletUpdated(), membership.refetch({ throwOnError: true }), refreshMembershipAccess(), queryClient.invalidateQueries({ queryKey: ["drama-models"] })]);
            return;
        }
        if (order.productKind === "storage") {
            await Promise.all([queryClient.invalidateQueries({ queryKey: accountFileStorageUsageQueryKey }), queryClient.invalidateQueries({ queryKey: storageGrantsQueryKey })]);
            return;
        }
        await announceWalletUpdated();
    };

    const payment = usePaymentOrderFlow({ onGranted: announceGranted });

    useEffect(() => {
        if (payment.order) void queryClient.invalidateQueries({ queryKey: paymentOrdersQueryKey });
    }, [payment.order, queryClient]);

    useEffect(() => {
        payment.resetIdempotency();
    }, [selectedProductId, selectedOptionKey]);

    // 换了套餐后，当前支付入口可能因币种无法换算而不可用，改选第一个可用入口。
    useEffect(() => {
        if (!selectedProduct || !paymentOptions.length) return;
        const payable = (option: PaymentOption) => Boolean(estimatePaymentCharge(selectedProduct.amountFen, selectedProduct.currency, option.settlementCurrency, usdCnyRate));
        if (selectedOption && payable(selectedOption)) return;
        const next = paymentOptions.find(payable);
        if (next) setSelectedOptionKey(next.key);
    }, [selectedProduct, paymentOptions, selectedOption, usdCnyRate]);

    useEffect(() => {
        if (!open || !pendingPaymentOrderId) return;
        void payment.showOrder(pendingPaymentOrderId);
    }, [open, pendingPaymentOrderId]);

    const redeem = async () => {
        const normalized = code.trim().toLowerCase();
        if (normalized.length !== 32) {
            message.error(t("account.wallet.redeemCodeInvalid"));
            return;
        }
        setRedeeming(true);
        try {
            await redeemCredits(normalized);
            setCode("");
            await announceWalletUpdated();
            message.success(t("account.wallet.redeemSuccess"));
        } catch (error) {
            message.error(error instanceof Error ? error.message : t("account.wallet.redeemFailed"));
        } finally {
            setRedeeming(false);
        }
    };

    const startPayment = async () => {
        if (!selectedProduct || !selectedOption) {
            message.error(t("account.wallet.selectRequired"));
            return;
        }
        if (!selectedProduct.canPurchase) {
            message.error(t("account.wallet.productUnavailable"));
            return;
        }
        await payment.start(selectedProduct.id, selectedOption.providerId, selectedOption.method, selectedProduct.kind === "membership" ? selectedProduct.updatedAt : undefined);
    };

    // 定位到某类套餐：滚动到分组，并在当前选中项不属于该类时改选该类第一个可买套餐。
    const focusProducts = (kind: TopupProductKind) => {
        setTab("topup");
        setFocusKind(kind);
        setFocusToken((value) => value + 1);
        if (selectedProduct?.kind === kind) return;
        const next = products.find((item) => item.kind === kind && item.canPurchase);
        if (next) setSelectedProductId(next.id);
    };

    const account = wallet?.account;
    const available = totalAvailableMicrocredits(account);
    const reserved = totalReservedMicrocredits(account);
    const generalSources = resolveGeneralCreditSources(account);
    const hasRestrictedCredits = Boolean(account && ((account.imageAvailableMicrocredits || 0) > 0 || (account.videoAvailableMicrocredits || 0) > 0));
    const hasRestrictedReserved = Boolean(account && ((account.imageReservedMicrocredits || 0) > 0 || (account.videoReservedMicrocredits || 0) > 0));
    const walletInitialLoading = walletLoading && !account && !walletError;
    const walletInitialError = Boolean(walletError) && !account;
    const walletStale = Boolean(walletError) && Boolean(account);
    const totalPages = Math.max(1, Math.ceil((historyWallet?.total || 0) / 20));
    const centerName = creditsEnabled ? t("nav.tools.wallet") : t("account.wallet.topupCenter");

    return (
        <>
            <AppModal flush open={open} title={null} footer={null} centered width="min(920px, calc(100vw - 28px))" onCancel={onClose} rootClassName="workspace-wallet-modal">
                <div className="workspace-wallet-shell" data-compact={!products.length || undefined}>
                    <header className="workspace-wallet-header">
                        <div>
                            <span className="workspace-wallet-kicker">
                                <Coins />
                                {centerName}
                            </span>
                            <h2>{creditsEnabled ? t("account.wallet.title") : t("account.wallet.titleStorage")}</h2>
                            <p>{creditsEnabled ? t("account.wallet.description") : t("account.wallet.descriptionStorage")}</p>
                        </div>
                        <div className="workspace-wallet-stats">
                            {creditsEnabled ? (
                                <button
                                    type="button"
                                    className="workspace-wallet-balance"
                                    aria-expanded={account ? creditDetailsOpen : undefined}
                                    aria-controls={account ? creditDetailsId : undefined}
                                    disabled={!account}
                                    onClick={() => setCreditDetailsOpen((visible) => !visible)}
                                >
                                    <span className="workspace-wallet-balance-label">
                                        {wallet?.zenoManaged ? "Zeno 可用余额" : t("shell.account.availableCredits")}
                                        {account ? <ChevronDown aria-hidden="true" /> : null}
                                    </span>
                                    <strong data-testid="wallet-balance-value">{account ? formatCredits(available, 6) : walletInitialLoading ? t("nav.sidebar.loading") : "--"}</strong>
                                    {wallet?.zenoManaged ? (
                                        <small data-testid="wallet-balance-reserved">
                                            {`已关联 Zeno${wallet.zenoEmail ? `（${wallet.zenoEmail}）` : ""} · 消耗由 Zeno 账户实时扣减`}
                                        </small>
                                    ) : account ? (
                                        <small data-testid="wallet-balance-reserved">
                                            {t("account.wallet.reserved", { amount: formatCredits(reserved, 6) })}
                                            {hasRestrictedReserved
                                                ? `（${[
                                                      `${t("account.wallet.sources.general")} ${formatCredits(account.reservedMicrocredits, 6)}`,
                                                      (account.imageReservedMicrocredits || 0) > 0 ? `${t("account.wallet.sources.imageOnly")} ${formatCredits(account.imageReservedMicrocredits || 0, 6)}` : null,
                                                      (account.videoReservedMicrocredits || 0) > 0 ? `${t("account.wallet.sources.videoOnly")} ${formatCredits(account.videoReservedMicrocredits || 0, 6)}` : null,
                                                  ]
                                                      .filter(Boolean)
                                                      .join(" · ")}）`
                                                : null}
                                        </small>
                                    ) : walletInitialLoading ? (
                                        <small data-testid="wallet-balance-loading">{t("account.layout.state.loading")}</small>
                                    ) : (
                                        <small>{t("account.wallet.reserved", { amount: "--" })}</small>
                                    )}
                                </button>
                            ) : null}
                            <button
                                type="button"
                                className="workspace-wallet-balance is-storage"
                                aria-label={storageQuery.isError ? t("account.layout.storage.retryLabel") : t("account.wallet.viewStorage")}
                                onClick={() => (storageQuery.isError ? void storageQuery.refetch() : focusProducts("storage"))}
                            >
                                <span className="workspace-wallet-balance-label">
                                    <HardDrive aria-hidden="true" /> {t("account.wallet.storage")}
                                    <ChevronRight aria-hidden="true" />
                                </span>
                                <strong>{storageQuery.isError ? t("account.layout.storage.retryTitle") : storageQuery.data ? `${storageMeter.usedLabel} / ${storageMeter.totalLabel}` : "--"}</strong>
                                {storageQuery.data && !storageQuery.isError ? (
                                    <small className="workspace-wallet-storage-meta">
                                        <span className="wallet-topup-storage-track" aria-hidden="true">
                                            <span style={progressFillStyle(storageMeter.percent)} />
                                        </span>
                                        {storageMeter.state === "read_only"
                                            ? t("account.wallet.storageReadOnly")
                                            : storageMeter.state === "grace"
                                              ? t("account.wallet.storageGrace")
                                              : storageMeter.purchasedLabel
                                                ? t("account.wallet.storagePurchased", { size: storageMeter.purchasedLabel })
                                                : t("account.layout.storage.remaining", { size: storageMeter.remainingLabel })}
                                    </small>
                                ) : null}
                            </button>
                        </div>
                        {creditsEnabled && (walletInitialError || walletStale) ? (
                            <p className="workspace-wallet-load-error" data-testid={walletStale ? "wallet-balance-stale" : "wallet-balance-error"} role={walletStale ? "status" : "alert"}>
                                {t("account.wallet.loadFailed")}
                                {walletStale ? ` · ${t("account.wallet.sources.stale")}` : ""} · {walletError}
                            </p>
                        ) : null}
                        {creditsEnabled && account ? (
                            <div id={creditDetailsId} className="workspace-wallet-credit-details" hidden={!creditDetailsOpen}>
                                {hasRestrictedCredits ? (
                                    <p data-testid="wallet-balance-pools">
                                        {t("shell.account.availableCredits")} ·{" "}
                                        {[
                                            `${t("account.wallet.sources.general")} ${formatCredits(account.availableMicrocredits, 6)}`,
                                            (account.imageAvailableMicrocredits || 0) > 0 ? `${t("account.wallet.sources.imageOnly")} ${formatCredits(account.imageAvailableMicrocredits || 0, 6)}` : null,
                                            (account.videoAvailableMicrocredits || 0) > 0 ? `${t("account.wallet.sources.videoOnly")} ${formatCredits(account.videoAvailableMicrocredits || 0, 6)}` : null,
                                        ]
                                            .filter(Boolean)
                                            .join(" · ")}
                                    </p>
                                ) : null}
                                <div data-testid="wallet-credit-source-breakdown">
                                    {generalSources.status === "ready" ? (
                                        <>
                                            <p>
                                                {t("account.wallet.sources.summary")}
                                                {hasRestrictedReserved ? ` · ${t("account.wallet.sources.reservedNote")}` : ""}
                                            </p>
                                            <ul>
                                                {[
                                                    { label: t("account.wallet.sources.gift"), amount: generalSources.giftAvailableMicrocredits, frozen: generalSources.giftReservedMicrocredits },
                                                    { label: t("account.wallet.sources.topup"), amount: generalSources.topupAvailableMicrocredits, frozen: generalSources.topupReservedMicrocredits },
                                                    { label: t("account.wallet.sources.legacy"), amount: generalSources.legacyAvailableMicrocredits, frozen: generalSources.legacyReservedMicrocredits },
                                                ].map(({ label, amount, frozen }) => (
                                                    <li key={label}>
                                                        {label} <b>{formatCredits(amount, 6)}</b>
                                                        {frozen > 0 ? ` (${t("account.wallet.reserved", { amount: formatCredits(frozen, 6) })})` : ""}
                                                    </li>
                                                ))}
                                            </ul>
                                        </>
                                    ) : generalSources.reason === "mismatch" ? (
                                        t("account.wallet.sources.mismatch")
                                    ) : (
                                        t("account.wallet.sources.unavailable")
                                    )}
                                </div>
                            </div>
                        ) : null}
                    </header>

                    <div className="workspace-wallet-tabs" role="tablist" aria-label={centerName} onKeyDown={navigateTabs}>
                        {walletTabs.map(({ id, label, icon: Icon }) =>
                            creditsEnabled || id === "topup" || id === "orders" ? (
                                <button
                                    key={id}
                                    ref={id === "redeem" ? redeemTabRef : undefined}
                                    type="button"
                                    role="tab"
                                    id={`${panelId}-${id}`}
                                    aria-controls={panelId}
                                    aria-selected={activeTab === id}
                                    tabIndex={activeTab === id ? 0 : -1}
                                    onClick={() => (id === "income" || id === "history" ? openHistory(id) : setTab(id))}
                                >
                                    <Icon aria-hidden="true" />
                                    {t(label)}
                                </button>
                            ) : null,
                        )}
                    </div>
                    <div className="workspace-wallet-panel" role="tabpanel" id={panelId} aria-labelledby={`${panelId}-${activeTab}`}>
                        {activeTab === "orders" ? (
                            <PaymentOrdersPanel onOpen={(id) => void payment.showOrder(id)} />
                        ) : activeTab === "topup" && paymentsError ? (
                            <div className="workspace-wallet-content">
                                <WorkspaceErrorState compact title={t("account.wallet.configLoadFailed")} description={paymentsError} actionLabel={t("common.retry")} onRetry={() => setPaymentRetry((attempt) => attempt + 1)} />
                            </div>
                        ) : activeTab === "topup" ? (
                            <>
                                {wallet?.zenoManaged ? (
                                    <div className="mx-6 mt-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-border bg-muted/40 px-4 py-3 text-sm">
                                        <div className="min-w-0">
                                            <strong className="block font-medium text-foreground">已通过 Zeno 授权接入</strong>
                                            <span className="text-xs text-muted-foreground">
                                                画布、短剧与全系模型已自动使用您的 Zeno 账号密钥并直接从 Zeno 余额扣费，无需在影绘单独充值积分。
                                            </span>
                                        </div>
                                        <div className="flex shrink-0 items-center gap-2">
                                            <Button size="small" icon={<RefreshCw className="size-3.5" />} loading={walletLoading} onClick={() => void reloadWallet(1)}>
                                                刷新余额
                                            </Button>
                                            {wallet.zenoRechargeUrl ? (
                                                <Button type="primary" size="small" href={wallet.zenoRechargeUrl} target="_blank" rel="noopener noreferrer">
                                                    前往 Zeno 充值
                                                </Button>
                                            ) : null}
                                        </div>
                                    </div>
                                ) : null}
                                <WalletTopupPanel
                                    onRedeem={
                                        creditsEnabled
                                            ? () => {
                                                  setTab("redeem");
                                                  redeemTabRef.current?.focus();
                                              }
                                            : undefined
                                    }
                                    loading={paymentsLoading}
                                    products={products}
                                    membership={membership.data}
                                    membershipError={membership.error?.message}
                                    paymentOptions={paymentOptions}
                                    usdCnyRate={usdCnyRate}
                                    focusKind={focusKind}
                                    focusToken={focusToken}
                                    selectedProduct={selectedProduct}
                                    onSelectProduct={setSelectedProductId}
                                    selectedOptionKey={selectedOptionKey}
                                    onSelectOption={setSelectedOptionKey}
                                    creating={payment.creating}
                                    onPay={() => void startPayment()}
                                    storageUsage={storageQuery.isError ? undefined : storageQuery.data}
                                    storageGrants={grantsQuery.data?.grants || []}
                                    onCleanAssets={() => {
                                        onClose();
                                        navigate("/assets");
                                    }}
                                />
                            </>
                        ) : activeTab === "redeem" ? (
                            <div className="workspace-wallet-content is-redeem">
                                <section className="workspace-wallet-section is-redeem">
                                    <div className="workspace-wallet-section-heading">
                                        <div>
                                            <h3>{t("account.wallet.redeemTitle")}</h3>
                                            <p>
                                                {t("account.wallet.redeemDescription")}
                                                {redeemPurchaseUrl ? (
                                                    <a className="workspace-wallet-redeem-link" href={redeemPurchaseUrl} target="_blank" rel="noopener noreferrer">
                                                        {t("account.wallet.redeemGet")}
                                                    </a>
                                                ) : null}
                                            </p>
                                        </div>
                                        <TicketCheck />
                                    </div>
                                    <div className="workspace-wallet-redeem-row">
                                        <Input size="large" value={code} maxLength={32} placeholder={t("account.wallet.redeemPlaceholder")} onChange={(event) => setCode(event.target.value.replace(/\s/g, ""))} onPressEnter={() => void redeem()} />
                                        <Button size="large" loading={redeeming} disabled={code.trim().length !== 32} onClick={() => void redeem()}>
                                            {t("account.wallet.redeemSubmit")}
                                        </Button>
                                    </div>
                                </section>
                            </div>
                        ) : (
                            <div className="workspace-wallet-content is-history">
                                <div className="workspace-wallet-history-toolbar">
                                    <div>
                                        <h3>{t(activeTab === "income" ? "account.wallet.tabIncome" : "account.wallet.tabHistory")}</h3>
                                        <p>{t(activeTab === "income" ? "account.wallet.incomeDescription" : "account.wallet.historyDescription")}</p>
                                    </div>
                                    <Button type="text" icon={<RefreshCw />} loading={walletLoading} onClick={() => void reloadWallet(page)}>
                                        {t("common.refresh")}
                                    </Button>
                                </div>
                                <div className="workspace-wallet-history-scroll">
                                    {walletError ? (
                                        <div className="workspace-wallet-inline-state is-error">
                                            <CircleAlert />
                                            <div>
                                                <strong>{t("account.wallet.historyLoadFailed")}</strong>
                                                <span>{walletError}</span>
                                            </div>
                                            <Button onClick={() => void reloadWallet(page)}>{t("common.retry")}</Button>
                                        </div>
                                    ) : walletLoading && !historyWallet ? (
                                        <Skeleton active paragraph={{ rows: 6 }} />
                                    ) : historyWallet?.entries.length ? (
                                        <div className="workspace-wallet-ledger">
                                            {historyWallet.entries.map((entry) => (
                                                <WalletHistoryRow key={`${entry.type}:${entry.id}`} entry={entry} />
                                            ))}
                                        </div>
                                    ) : (
                                        <div className="workspace-wallet-empty">
                                            <History />
                                            <strong>{t(activeTab === "income" ? "account.wallet.incomeEmpty" : "account.wallet.historyEmpty")}</strong>
                                            <span>{t(activeTab === "income" ? "account.wallet.incomeEmptyHint" : "account.wallet.historyEmptyHint")}</span>
                                        </div>
                                    )}
                                </div>
                                <div className="workspace-wallet-pagination">
                                    <span>{t("account.wallet.pageOf", { page, total: totalPages })}</span>
                                    <button
                                        type="button"
                                        disabled={page <= 1 || walletLoading}
                                        aria-label={t("account.layout.pagination.prev")}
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
                                        aria-label={t("account.layout.pagination.next")}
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
                    </div>
                </div>
            </AppModal>

            {payment.dialog}
        </>
    );
}
