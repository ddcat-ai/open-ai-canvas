import { App, Skeleton } from "antd";
import { Check, Gem, HardDrive, X, Zap } from "lucide-react";
import { useCallback, useEffect, useMemo, useState, type CSSProperties } from "react";
import { createPortal } from "react-dom";
import { Link, useNavigate } from "react-router";

import { formatCredits } from "@/constant/credits";
import { useAccountFileStorageUsage } from "@/hooks/use-account-file-storage-usage";
import { accountStorageMeter, formatStorageCapacity } from "@/lib/account-storage-usage";
import { benefitSummaryQuotaLabels, formatPlanPrice, planBenefitItems } from "@/lib/subscription-display";
import { listTopupProducts, type TopupProduct } from "@/services/api/payments";
import { listSubscriptionPlans, type PublicSubscriptionPlan, type PublicSubscriptionPlanSpec } from "@/services/api/subscriptions";
import { checkinCredits } from "@/services/api/wallet";
import { useUserStore } from "@/stores/use-user-store";
import { useWalletBalance } from "@/hooks/use-wallet-balance";
import { CreditsCheckoutModal, type CreditsCheckoutTarget } from "./credits-checkout-modal";
import "./credits-market-page.css";

type MarketTab = "topup" | "plans" | "storage";
type BillingCycle = "month" | "year";

const TABS: Array<{ id: MarketTab; label: string; icon: typeof Zap }> = [
    { id: "topup", label: "积分充值", icon: Zap },
    { id: "plans", label: "订阅套餐", icon: Gem },
    { id: "storage", label: "存储空间", icon: HardDrive },
];

function money(amountFen: number, currency: string) {
    return `${currency === "USD" ? "$" : "¥"}${(amountFen / 100).toLocaleString("zh-CN", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
}

function totalCredits(product: TopupProduct) {
    return product.creditsMicrocredits + (product.bonusCreditsMicrocredits || 0);
}

function cycleSpec(plan: PublicSubscriptionPlan, cycle: BillingCycle): PublicSubscriptionPlanSpec | undefined {
    const specs = [...plan.specs].sort((left, right) => left.priceFen - right.priceFen);
    if (cycle === "year") {
        return specs.find((spec) => spec.validityDays >= 300) || specs[specs.length - 1];
    }
    return specs.find((spec) => spec.validityDays <= 31) || specs[0];
}

export function CreditsMarketPage() {
    const navigate = useNavigate();
    const { message } = App.useApp();
    const user = useUserStore((state) => state.user);
    const creditsEnabled = useUserStore((state) => state.features.creditsEnabled);
    const subscriptionsEnabled = useUserStore((state) => state.features.subscriptionsEnabled);
    const { availableMicrocredits, policy: creditPolicy, refresh: refreshWallet } = useWalletBalance(user?.id, creditsEnabled);
    const storageUsage = useAccountFileStorageUsage(Boolean(user));
    const storageMeter = useMemo(() => accountStorageMeter(storageUsage.data), [storageUsage.data]);
    const [tab, setTab] = useState<MarketTab>("topup");
    const [cycle, setCycle] = useState<BillingCycle>("month");
    const [products, setProducts] = useState<TopupProduct[]>([]);
    const [plans, setPlans] = useState<PublicSubscriptionPlan[]>([]);
    const [loading, setLoading] = useState(true);
    const [loadError, setLoadError] = useState("");
    const [checkoutTarget, setCheckoutTarget] = useState<CreditsCheckoutTarget | null>(null);
    const [claimingCheckin, setClaimingCheckin] = useState(false);
    const [selectedPlanId, setSelectedPlanId] = useState("");
    const [selectedCreditId, setSelectedCreditId] = useState("");
    const [selectedStorageId, setSelectedStorageId] = useState("");

    useEffect(() => {
        if (!creditsEnabled) return;
        let cancelled = false;
        setLoading(true);
        setLoadError("");
        Promise.all([listTopupProducts(), subscriptionsEnabled ? listSubscriptionPlans() : Promise.resolve({ plans: [] as PublicSubscriptionPlan[] })])
            .then(([productResult, planResult]) => {
                if (cancelled) return;
                setProducts(productResult.products.filter((product) => product.enabled));
                setPlans(planResult.plans);
            })
            .catch((error) => {
                if (!cancelled) setLoadError(error instanceof Error ? error.message : "读取积分超市配置失败");
            })
            .finally(() => {
                if (!cancelled) setLoading(false);
            });
        return () => {
            cancelled = true;
        };
    }, [creditsEnabled, subscriptionsEnabled]);

    const creditProducts = useMemo(() => products.filter((product) => product.kind !== "storage").sort((left, right) => left.sortOrder - right.sortOrder), [products]);
    const creditColumns = useMemo(() => Math.max(1, Math.min(5, creditProducts.length)), [creditProducts.length]);
    useEffect(() => {
        if (plans.some((plan) => plan.id === selectedPlanId)) return;
        setSelectedPlanId(plans[1]?.id || plans[0]?.id || "");
    }, [plans, selectedPlanId]);
    useEffect(() => {
        if (creditProducts.some((product) => product.id === selectedCreditId)) return;
        setSelectedCreditId(creditProducts[0]?.id || "");
    }, [creditProducts, selectedCreditId]);
    const storageProducts = useMemo(() => products.filter((product) => product.kind === "storage").sort((left, right) => left.sortOrder - right.sortOrder), [products]);
    useEffect(() => {
        if (storageProducts.some((product) => product.id === selectedStorageId)) return;
        setSelectedStorageId(storageProducts[0]?.id || "");
    }, [storageProducts, selectedStorageId]);
    const balance = availableMicrocredits === null ? "--" : formatCredits(availableMicrocredits, 2);
    const availableTabs = TABS.filter((item) => item.id !== "plans" || subscriptionsEnabled);

    const openCheckout = (target: CreditsCheckoutTarget) => setCheckoutTarget(target);
    const handleCheckoutSuccess = useCallback(() => {
        setCheckoutTarget(null);
        window.dispatchEvent(new CustomEvent("wallet:updated"));
    }, []);

    const claimCheckin = async () => {
        if (!creditPolicy || creditPolicy.checkedInToday || claimingCheckin) return;
        setClaimingCheckin(true);
        try {
            await checkinCredits();
            window.dispatchEvent(new CustomEvent("wallet:updated"));
            await refreshWallet();
            message.success("签到成功，积分已到账");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "签到失败，请稍后再试");
        } finally {
            setClaimingCheckin(false);
        }
    };

    const closeModal = useCallback(() => {
        navigate("/");
    }, [navigate]);

    useEffect(() => {
        const previousOverflow = document.body.style.overflow;
        document.body.style.overflow = "hidden";
        const handleEscape = (event: KeyboardEvent) => {
            if (event.key === "Escape") closeModal();
        };
        document.addEventListener("keydown", handleEscape);
        return () => {
            document.body.style.overflow = previousOverflow;
            document.removeEventListener("keydown", handleEscape);
        };
    }, [closeModal]);

    return createPortal(
        <div
            className="credits-market-overlay"
            onMouseDown={(event) => {
                if (event.target === event.currentTarget) closeModal();
            }}
        >
            <section className="credits-market-dialog" role="dialog" aria-modal="true" aria-label="积分超市">
                <button type="button" className="credits-market-close" aria-label="关闭积分超市" onClick={closeModal}>
                    <X aria-hidden="true" />
                </button>
                <header className="credits-market-dialog-head">
                    <h2>积分超市</h2>
                    <nav className="credits-market-tabs" aria-label="积分超市">
                        {availableTabs.map((item) => {
                            const Icon = item.icon;
                            return (
                                <button key={item.id} type="button" className={tab === item.id ? "is-active" : ""} aria-current={tab === item.id ? "page" : undefined} onClick={() => setTab(item.id)}>
                                    <Icon aria-hidden="true" />
                                    {item.label}
                                </button>
                            );
                        })}
                    </nav>
                    <span className="credits-market-balance" title="可用积分">
                        <Zap aria-hidden="true" />
                        {balance}
                    </span>
                </header>
                <main className="credits-market-page">
                    <section className="credits-market-hero" aria-labelledby="credits-market-title">
                        <div className="credits-market-skyline" aria-hidden="true" />
                        <div className="credits-market-hero-copy">
                            <span className="credits-market-eyebrow">CREDITS / 积分超市</span>
                            <h1 id="credits-market-title">
                                让灵感，
                                <br />
                                持续发生。
                            </h1>
                            <p>从一张图，到一部作品。为每一次创作补充能量。</p>
                            <div className="credits-market-hero-meta">
                                <span>影像 · 声音 · 文字</span>
                                <span>你的创作，自由展开 ✦</span>
                            </div>
                        </div>
                    </section>

                    {creditsEnabled && creditPolicy && creditPolicy.checkinBonusMicrocredits > 0 ? (
                        <div className="credits-market-checkin">
                            <div>
                                <span>每日签到</span>
                                <strong>+{formatCredits(creditPolicy.checkinBonusMicrocredits, 2)} 积分</strong>
                                <small>签到积分有效期 {creditPolicy.checkinBonusValidityHours || 24} 小时</small>
                            </div>
                            <button type="button" disabled={creditPolicy.checkedInToday || claimingCheckin} onClick={() => void claimCheckin()}>
                                {creditPolicy.checkedInToday ? "今日已签到" : claimingCheckin ? "签到中…" : "立即签到"}
                            </button>
                        </div>
                    ) : null}

                    {loadError ? <div className="credits-market-notice is-error">{loadError}</div> : null}
                    {!creditsEnabled ? <div className="credits-market-notice">当前账号未开放积分功能。</div> : null}

                    {creditsEnabled ? (
                        <div className="credits-market-content">
                            {tab === "topup" ? (
                                <section className="credits-market-section" aria-labelledby="credits-topup-title">
                                    <div className="credits-market-section-head">
                                        <div>
                                            <span className="credits-market-section-kicker">RECHARGE</span>
                                            <h2 id="credits-topup-title">选择积分</h2>
                                        </div>
                                        <span>积分长期有效 · 多充多赠</span>
                                    </div>
                                    {loading ? (
                                        <div className="credits-market-card-grid" style={{ "--credit-columns": String(creditColumns) } as CSSProperties}>
                                            <Skeleton active paragraph={{ rows: 4 }} />
                                        </div>
                                    ) : creditProducts.length ? (
                                        <div className="credits-market-card-grid" style={{ "--credit-columns": String(creditColumns) } as CSSProperties}>
                                            {creditProducts.map((product, index) => {
                                                const bonus = product.bonusCreditsMicrocredits || 0;
                                                return (
                                                    <article
                                                        key={product.id}
                                                        role="button"
                                                        tabIndex={0}
                                                        aria-pressed={selectedCreditId === product.id}
                                                        className={`credits-market-card${selectedCreditId === product.id ? " is-selected" : ""}`}
                                                        onClick={() => setSelectedCreditId(product.id)}
                                                        onKeyDown={(event) => {
                                                            if (event.key === "Enter" || event.key === " ") {
                                                                event.preventDefault();
                                                                setSelectedCreditId(product.id);
                                                            }
                                                        }}
                                                    >
                                                        {index === 0 ? <span className="credits-market-card-badge">推荐</span> : null}
                                                        <div className="credits-market-card-amount">
                                                            <Zap aria-hidden="true" />
                                                            <strong>{formatCredits(totalCredits(product), 2)}</strong>
                                                            <small>积分</small>
                                                        </div>
                                                        <p className="credits-market-card-desc">{product.description || (bonus > 0 ? "充值即享加赠积分" : "为下一次创作补充能量")}</p>
                                                        <p className="credits-market-card-bonus">{bonus > 0 ? `购买 ${formatCredits(product.creditsMicrocredits, 0)} + 赠送 ${formatCredits(bonus, 0)}` : "积分长期有效"}</p>
                                                        <div className="credits-market-card-price">{money(product.amountFen, product.currency)}</div>
                                                        <button
                                                            type="button"
                                                            className="credits-market-buy"
                                                            disabled={!product.canPurchase}
                                                            onClick={(event) => {
                                                                event.stopPropagation();
                                                                setSelectedCreditId(product.id);
                                                                openCheckout({ kind: "product", id: product.id, title: product.name, amountFen: product.amountFen });
                                                            }}
                                                        >
                                                            {product.canPurchase ? "立即购买" : "暂不可购"}
                                                        </button>
                                                        <span className="credits-market-card-valid">积分长期有效</span>
                                                    </article>
                                                );
                                            })}
                                        </div>
                                    ) : (
                                        <div className="credits-market-empty">还没有上架积分商品，管理员配置后会显示在这里。</div>
                                    )}
                                    <div className="credits-market-footnote is-disclaimer">
                                        平台基于人工智能模型提供生成服务。受算法与模型能力所限，生成内容可能存在不准确、不完整或与您预期不符的情形，生成内容仅供参考，您应自行判断并审慎使用。积分属于虚拟商品，一经消耗不支持退款
                                    </div>
                                </section>
                            ) : null}

                            {tab === "plans" ? (
                                <section className="credits-market-section" aria-labelledby="credits-plans-title">
                                    <div className="credits-market-plans-head">
                                        <div>
                                            <span className="credits-market-section-kicker">MEMBERSHIP</span>
                                            <h2 id="credits-plans-title">升级您的方案</h2>
                                        </div>
                                        <div className="credits-market-cycle" role="group" aria-label="套餐周期">
                                            <button type="button" className={cycle === "month" ? "is-active" : ""} onClick={() => setCycle("month")}>
                                                每月
                                            </button>
                                            <button type="button" className={cycle === "year" ? "is-active" : ""} onClick={() => setCycle("year")}>
                                                每年
                                            </button>
                                        </div>
                                    </div>
                                    {loading ? (
                                        <div className="credits-market-plan-grid">
                                            <Skeleton active paragraph={{ rows: 6 }} />
                                        </div>
                                    ) : plans.length ? (
                                        <div className="credits-market-plan-grid">
                                            {plans.map((plan) => {
                                                const spec = cycleSpec(plan, cycle);
                                                const benefits = planBenefitItems(plan).slice(0, 3);
                                                const quotas = benefitSummaryQuotaLabels(plan.quota);
                                                return (
                                                    <article
                                                        key={plan.id}
                                                        role="button"
                                                        tabIndex={0}
                                                        aria-pressed={selectedPlanId === plan.id}
                                                        className={`credits-market-plan${selectedPlanId === plan.id ? " is-selected" : ""}`}
                                                        onClick={() => setSelectedPlanId(plan.id)}
                                                        onKeyDown={(event) => {
                                                            if (event.key === "Enter" || event.key === " ") {
                                                                event.preventDefault();
                                                                setSelectedPlanId(plan.id);
                                                            }
                                                        }}
                                                    >
                                                        <div className="credits-market-plan-head">
                                                            <span>{plan.name}</span>
                                                            {plan.tags?.[0]?.text ? <em>{plan.tags[0].text}</em> : null}
                                                        </div>
                                                        <div className="credits-market-plan-price">
                                                            {spec ? formatPlanPrice(spec.priceFen) : "待配置"}
                                                            <small>{spec ? (spec.validityDays >= 300 ? "/ 年" : spec.validityDays <= 31 ? "/ 月" : ` / ${spec.validityDays} 天`) : ""}</small>
                                                        </div>
                                                        <p className="credits-market-plan-validity">{spec ? `有效期 ${spec.validityDays} 天` : "套餐规格准备中"}</p>
                                                        <button
                                                            type="button"
                                                            className="credits-market-buy"
                                                            disabled={!spec}
                                                            onClick={(event) => {
                                                                event.stopPropagation();
                                                                setSelectedPlanId(plan.id);
                                                                openCheckout({ kind: "plan", id: spec?.id || "", title: `${plan.name}${spec ? ` · ${spec.name}` : ""}`, amountFen: spec?.priceFen || 0 });
                                                            }}
                                                        >
                                                            立即订阅
                                                        </button>
                                                        <div className="credits-market-plan-quota">{quotas[0] || "额度以套餐配置为准"}</div>
                                                        <ul>
                                                            {benefits.map((benefit) => (
                                                                <li key={benefit.key}>
                                                                    <Check aria-hidden="true" />
                                                                    {benefit.label}
                                                                    {benefit.value ? `：${benefit.value}` : ""}
                                                                </li>
                                                            ))}
                                                            {benefits.length === 0 ? (
                                                                <li>
                                                                    <Check aria-hidden="true" />
                                                                    全部模型通用
                                                                </li>
                                                            ) : null}
                                                        </ul>
                                                    </article>
                                                );
                                            })}
                                        </div>
                                    ) : (
                                        <div className="credits-market-empty">当前没有可购买的订阅套餐。</div>
                                    )}
                                    <div className="credits-market-footnote">套餐权益与价格以支付确认页为准 · 可随时升级。</div>
                                </section>
                            ) : null}

                            {tab === "storage" ? (
                                <section className="credits-market-section" aria-labelledby="credits-storage-title">
                                    <div className="credits-market-section-head">
                                        <div>
                                            <span className="credits-market-section-kicker">STORAGE</span>
                                            <h2 id="credits-storage-title">存储空间</h2>
                                        </div>
                                        <span>素材文件 · Agent 会话附件</span>
                                    </div>
                                    <div className="credits-market-usage">
                                        <div>
                                            <span>当前已用</span>
                                            <strong>
                                                {storageMeter.usedLabel} <small>/ {storageMeter.totalLabel}</small>
                                            </strong>
                                        </div>
                                        <div className="credits-market-usage-bar">
                                            <span style={{ width: `${Math.min(100, storageMeter.percent)}%` }} />
                                        </div>
                                        <div className="credits-market-usage-meta">
                                            <span>已用 {Math.round(storageMeter.percent)}%</span>
                                            <span>含素材与生成文件</span>
                                        </div>
                                    </div>
                                    {loading ? (
                                        <Skeleton active paragraph={{ rows: 4 }} />
                                    ) : storageProducts.length ? (
                                        <div className="credits-market-card-grid" style={{ "--credit-columns": "4" } as CSSProperties}>
                                            {storageProducts.map((product) => (
                                                <article
                                                    key={product.id}
                                                    role="button"
                                                    tabIndex={0}
                                                    aria-pressed={selectedStorageId === product.id}
                                                    className={`credits-market-card${selectedStorageId === product.id ? " is-selected" : ""}`}
                                                    onClick={() => setSelectedStorageId(product.id)}
                                                    onKeyDown={(event) => {
                                                        if (event.key === "Enter" || event.key === " ") {
                                                            event.preventDefault();
                                                            setSelectedStorageId(product.id);
                                                        }
                                                    }}
                                                >
                                                    <div className="credits-market-card-amount">
                                                        <HardDrive aria-hidden="true" />
                                                        <strong>+{formatStorageCapacity(product.storageBytes)}</strong>
                                                    </div>
                                                    <p className="credits-market-card-desc">{product.description || "扩容账号文件存储空间"}</p>
                                                    <p className="credits-market-card-bonus">{product.storageDurationDays > 0 ? `${product.storageDurationDays} 天有效` : "永久扩容"}</p>
                                                    <div className="credits-market-card-price">{money(product.amountFen, product.currency)}</div>
                                                    <button
                                                        type="button"
                                                        className="credits-market-buy"
                                                        disabled={!product.canPurchase}
                                                        onClick={(event) => {
                                                            event.stopPropagation();
                                                            setSelectedStorageId(product.id);
                                                            openCheckout({ kind: "product", id: product.id, title: product.name, amountFen: product.amountFen });
                                                        }}
                                                    >
                                                        {product.canPurchase ? "立即扩容" : "暂不可购"}
                                                    </button>
                                                    <span className="credits-market-card-valid">扩容后立即生效</span>
                                                </article>
                                            ))}
                                        </div>
                                    ) : (
                                        <div className="credits-market-empty">还没有上架存储空间商品。</div>
                                    )}
                                    <div className="credits-market-footnote">扩容后立即生效 · 到期前可续费 · 具体以支付确认页为准。</div>
                                </section>
                            ) : null}
                        </div>
                    ) : null}
                    <div className="credits-market-agreement">
                        购买、兑换与消费前请阅读{" "}
                        <Link to="/agreement/credits" target="_blank" rel="noopener noreferrer">
                            《积分协议》
                        </Link>
                    </div>
                    <CreditsCheckoutModal key={checkoutTarget ? `${checkoutTarget.kind}:${checkoutTarget.id}` : "closed"} target={checkoutTarget} onClose={() => setCheckoutTarget(null)} onSuccess={handleCheckoutSuccess} />
                </main>
            </section>
        </div>,
        document.body,
    );
}
