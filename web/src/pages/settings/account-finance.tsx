import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { App, Button, Input, Pagination, Skeleton } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";
import { WalletHistoryRow } from "@/components/layout/workspace-wallet-history-row";
import { formatCredits } from "@/constant/credits";
import { announceSubscriptionUpdated } from "@/hooks/use-subscription-quota";
import { openWorkspaceWallet } from "@/lib/workspace-wallet";
import { listMyPaymentOrders } from "@/services/api/payments";
import { checkinCredits, getWallet, redeemCredits, type WalletHistoryType } from "@/services/api/wallet";

const center = "account.settings.accountCenter";
const pageSize = 20;
const filters = { all: `${center}.allOrders`, paid: "account.payment.status.credited", pending: "account.payment.status.pending", closed: "account.payment.status.closed", failed: "account.payment.status.create_failed" };

function useWalletUpdates(userId: string) {
    const client = useQueryClient();
    useEffect(() => {
        const refresh = () => {
            void client.invalidateQueries({ queryKey: ["account-finance", userId] });
        };
        window.addEventListener("wallet:updated", refresh);
        return () => window.removeEventListener("wallet:updated", refresh);
    }, [client, userId]);
}

function RefreshButton({ loading, onClick }: { loading: boolean; onClick: () => void }) {
    const { t } = useTranslation();
    return <Button aria-label={t("account.layout.state.reload")} title={t("account.layout.state.reload")} icon={<RefreshCw size={15} />} loading={loading} onClick={onClick} />;
}

function OrderTable({ userId, showTitle }: { userId: string; showTitle?: boolean }) {
    const { t, i18n } = useTranslation();
    const [page, setPage] = useState(1);
    const [status, setStatus] = useState("all");
    const query = useQuery({ queryKey: ["account-finance", userId, "orders", status, page], queryFn: ({ signal }) => listMyPaymentOrders({ page, pageSize, status, signal }), retry: false });
    return (
        <div className="account-billing">
            <div className="account-group-header">
                {showTitle && (
                    <div>
                        <h3>{t(`${center}.billing`)}</h3>
                        <p>{t(`${center}.billingHint`)}</p>
                    </div>
                )}
                <div className="account-actions">
                    <select
                        aria-label={t(`${center}.status`)}
                        value={status}
                        onChange={(e) => {
                            setStatus(e.target.value);
                            setPage(1);
                        }}
                    >
                        {Object.entries(filters).map(([value, key]) => (
                            <option value={value} key={value}>
                                {t(key)}
                            </option>
                        ))}
                    </select>
                    <RefreshButton loading={query.isFetching} onClick={() => void query.refetch()} />
                </div>
            </div>
            <div className="account-table-scroll">
                <table className="account-orders">
                    <thead>
                        <tr>
                            {["time", "product", "amount", "status", "invoice"].map((key) => (
                                <th key={key} scope="col">
                                    {t(`${center}.${key}`)}
                                </th>
                            ))}
                        </tr>
                    </thead>
                    <tbody>
                        {query.data?.records.map((order) => (
                            <tr key={order.id}>
                                <td>
                                    <time dateTime={order.createdAt}>{new Date(order.createdAt).toLocaleString(i18n.language, { dateStyle: "short", timeStyle: "short" })}</time>
                                </td>
                                <td>
                                    <button type="button" className="account-order-link" onClick={() => openWorkspaceWallet({ tab: "orders", paymentOrderId: order.id })}>
                                        {order.productName}
                                    </button>{" "}
                                    <small>{t(order.orderKind === "plan" ? "shell.account.plan" : order.productKind === "storage" ? "account.wallet.storage" : "account.wallet.tabTopup")}</small>
                                </td>
                                <td>{(order.amountFen / 100).toLocaleString(i18n.language, { ...(order.currency ? { style: "currency", currency: order.currency } : {}), minimumFractionDigits: 2, maximumFractionDigits: 2 })}</td>
                                <td>
                                    <small>{t(`account.payment.status.${order.status}`)}</small>
                                </td>
                                <td>—</td>
                            </tr>
                        ))}
                        {!query.data?.records.length && (
                            <tr>
                                <td colSpan={5} className="account-empty" role="status">
                                    {query.isError ? query.error.message : query.isPending ? t("account.layout.state.loading") : t("account.payment.ordersEmpty")}
                                </td>
                            </tr>
                        )}
                    </tbody>
                </table>
            </div>
            {query.isError && Boolean(query.data?.records.length) && <p role="alert">{query.error.message}</p>}
            <Pagination current={page} total={query.data?.total ?? 0} pageSize={pageSize} hideOnSinglePage showSizeChanger={false} onChange={setPage} />
        </div>
    );
}

export function AccountBillingPane({ userId }: { userId: string }) {
    useWalletUpdates(userId);
    return <OrderTable userId={userId} showTitle />;
}

const historyTabs = { all: "allHistory", expenses: "expenses", purchases: "purchases" } as const;
type HistoryTab = keyof typeof historyTabs;

type HistoryFilters = { from: string; to: string; model: string; type: WalletHistoryType; pageSize: number };
const defaultHistoryFilters: HistoryFilters = { from: "", to: "", model: "", type: "all", pageSize: 30 };

function localDateBoundary(date: string, nextDay = false) {
    if (!date) return undefined;
    const boundary = new Date(`${date}T00:00:00`);
    if (nextDay) boundary.setDate(boundary.getDate() + 1);
    return boundary.toISOString();
}

function HistoryFilterForm({ tab, filters, onApply }: { tab: HistoryTab; filters: HistoryFilters; onApply: (next: HistoryFilters) => void }) {
    const { t } = useTranslation();
    const [draft, setDraft] = useState(filters);
    const types: WalletHistoryType[] = tab === "expenses" ? ["expenses", "consume", "refund"] : ["all", "income", "expenses", "consume", "refund"];
    return (
        <form
            className="account-history-filters"
            onSubmit={(event) => {
                event.preventDefault();
                onApply({ ...draft, model: draft.model.trim() });
            }}
        >
            <label>
                {t(`${center}.from`)}
                <input type="date" value={draft.from} max={draft.to || undefined} onChange={(event) => setDraft({ ...draft, from: event.target.value })} />
            </label>
            <label>
                {t(`${center}.to`)}
                <input type="date" value={draft.to} min={draft.from || undefined} onChange={(event) => setDraft({ ...draft, to: event.target.value })} />
            </label>
            <label>
                {t(`${center}.model`)}
                <input value={draft.model} onChange={(event) => setDraft({ ...draft, model: event.target.value })} />
            </label>
            <label>
                {t(`${center}.type`)}
                <select value={draft.type} onChange={(event) => setDraft({ ...draft, type: event.target.value as WalletHistoryType })}>
                    {types.map((type) => (
                        <option key={type} value={type}>
                            {t(`${center}.${type === "all" ? "allHistory" : type}`)}
                        </option>
                    ))}
                </select>
            </label>
            <label>
                {t(`${center}.pageSize`)}
                <select value={draft.pageSize} onChange={(event) => setDraft({ ...draft, pageSize: Number(event.target.value) })}>
                    {[10, 30, 50].map((size) => (
                        <option key={size} value={size}>
                            {size}
                        </option>
                    ))}
                </select>
            </label>
            <Button htmlType="submit">{t(`${center}.apply`)}</Button>
        </form>
    );
}

export function AccountCreditsPane({ userId }: { userId: string }) {
    const { t, i18n } = useTranslation();
    const { message } = App.useApp();
    const [tab, setTab] = useState<HistoryTab>("all");
    const [page, setPage] = useState(1);
    const [code, setCode] = useState("");
    useWalletUpdates(userId);
    const [filters, setFilters] = useState(defaultHistoryFilters);
    const query = useQuery({
        queryKey: ["account-finance", userId, "wallet", filters, page],
        queryFn: ({ signal }) => getWallet(page, filters.pageSize, filters.type, { from: localDateBoundary(filters.from), to: localDateBoundary(filters.to, true), model: filters.model || undefined, signal }),
        retry: false,
    });
    const { account, policy } = query.data ?? {};
    const updated = () => {
        setPage(1);
        window.dispatchEvent(new CustomEvent("wallet:updated"));
    };
    const claim = useMutation({
        mutationFn: checkinCredits,
        onSuccess: (result) => {
            updated();
            message.success(t(result.granted ? "account.layout.checkin.success" : `${center}.checkedIn`));
        },
        onError: (error) => message.error(error.message),
    });
    const redeem = useMutation({
        mutationFn: redeemCredits,
        onSuccess: (result) => {
            setCode("");
            updated();
            if (result.subscription) announceSubscriptionUpdated();
            message.success(result.subscription ? t(`${center}.redeemPlan`, { plan: result.planName }) : t("account.wallet.redeemSuccess"));
        },
        onError: (error) => message.error(error.message),
    });
    return (
        <div className="account-credits">
            <div className="account-credit-grid">
                <section>
                    <div className="account-group-header">
                        <h3>{t(`${center}.available`)}</h3>
                        <RefreshButton loading={query.isFetching} onClick={() => void query.refetch()} />
                    </div>
                    <div className="account-balance">
                        {account ? formatCredits(account.availableMicrocredits, 6) : "—"} <small>{t("shell.credits")}</small>
                    </div>
                    <p>
                        {t(`${center}.reserved`)} <strong>{account ? formatCredits(account.reservedMicrocredits, 6) : "—"}</strong>
                    </p>
                    {account && <p>{t(`${center}.updated`, { time: new Date(account.updatedAt).toLocaleString(i18n.language) })}</p>}
                    {policy && policy.checkinBonusMicrocredits > 0 && (
                        <Button loading={claim.isPending} disabled={policy.checkedInToday || claim.isPending} onClick={() => claim.mutate()}>
                            {policy.checkedInToday ? t(`${center}.checkedIn`) : t(`${center}.checkin`, { amount: formatCredits(policy.checkinBonusMicrocredits, 6) })}
                        </Button>
                    )}
                </section>
                <form
                    onSubmit={(event) => {
                        event.preventDefault();
                        if (code.trim().length === 32 && !redeem.isPending) redeem.mutate(code.trim().toLowerCase());
                    }}
                >
                    <h3>{t(`${center}.redeem`)}</h3>
                    <p>{t(`${center}.redeemHint`)}</p>
                    <label htmlFor="account-redeem-code">{t("account.wallet.redeemTitle")}</label>
                    <Input id="account-redeem-code" autoComplete="off" maxLength={32} showCount placeholder={t("account.wallet.redeemPlaceholder")} value={code} onChange={(event) => setCode(event.target.value.trim())} />
                    <Button htmlType="submit" disabled={code.trim().length !== 32 || redeem.isPending} loading={redeem.isPending}>
                        {t(`${center}.redeem`)}
                    </Button>
                </form>
            </div>
            <section className="account-history">
                <div className="account-group-header">
                    <h3>{t(`${center}.changes`)}</h3>
                    <Button className="account-recharge" onClick={() => openWorkspaceWallet({ tab: "topup", category: "credits", market: true })}>
                        {t(`${center}.recharge`)}
                    </Button>
                </div>
                <div className="account-history-card">
                    <div className="account-history-tabs" role="group" aria-label={t(`${center}.changes`)}>
                        {(Object.keys(historyTabs) as HistoryTab[]).map((key) => (
                            <button
                                key={key}
                                type="button"
                                aria-pressed={tab === key}
                                onClick={() => {
                                    if (tab === key) return;
                                    setTab(key);
                                    setFilters({ ...defaultHistoryFilters, type: key === "expenses" ? "expenses" : "all" });
                                    setPage(1);
                                }}
                            >
                                {t(`${center}.${historyTabs[key]}`)}
                            </button>
                        ))}
                    </div>
                    {tab !== "purchases" && (
                        <HistoryFilterForm
                            key={tab}
                            tab={tab}
                            filters={filters}
                            onApply={(next) => {
                                setFilters(next);
                                setPage(1);
                            }}
                        />
                    )}
                    {tab === "purchases" ? (
                        <OrderTable userId={userId} />
                    ) : query.isPending ? (
                        <Skeleton active paragraph={{ rows: 3 }} />
                    ) : query.isError ? (
                        <p role="alert">{query.error.message}</p>
                    ) : (
                        <>
                            {query.data.entries.length ? query.data.entries.map((entry) => <WalletHistoryRow key={entry.id} entry={entry} />) : <p className="account-empty">{t("account.wallet.historyEmpty")}</p>}
                            <Pagination current={page} total={query.data.total} pageSize={filters.pageSize} hideOnSinglePage showSizeChanger={false} onChange={setPage} />
                        </>
                    )}
                </div>
            </section>
        </div>
    );
}
