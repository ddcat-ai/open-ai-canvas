import { Button } from "antd";
import { ArrowUpRight, Coins, Gem, Gift, LogOut, RefreshCw, Settings, ShieldCheck } from "lucide-react";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import { currentLocale } from "@/i18n";
import { useWalletBalance } from "@/hooks/use-wallet-balance";
import { useWorkspaceLogout } from "@/hooks/use-workspace-logout";
import { useSubscriptionQuota } from "@/hooks/use-subscription-quota";
import { openWorkspaceWallet } from "@/lib/workspace-wallet";
import { formatCredits } from "@/constant/credits";
import { useUserStore } from "@/stores/use-user-store";
import { UserAvatar } from "./user-avatar";
import { UserGroupAvatarRing, UserGroupBadge } from "./user-group-badge";
import "./workspace-account-card.css";

/** 同一账户卡片用于顶部和侧栏；余额与退出均复用真实服务。 */
export function WorkspaceAccountCard({ onWallet, onNavigate }: { onWallet: () => void; onNavigate: () => void }) {
    const user = useUserStore((state) => state.user);
    const creditsEnabled = useUserStore((state) => state.features.creditsEnabled);
    const subscriptionsEnabled = useUserStore((state) => state.features.subscriptionsEnabled);
    const { availableMicrocredits, refreshing, refresh } = useWalletBalance(user?.id, creditsEnabled);
    const { subscription, planCredits } = useSubscriptionQuota(user?.id, subscriptionsEnabled);
    const { handleLogout, loggingOut } = useWorkspaceLogout();
    const { t } = useTranslation();
    if (!user) return null;
    return <section className="workspace-account-card" aria-label={t("shell.account.region")}>
        <header className="workspace-account-card-identity">
            <UserGroupAvatarRing><UserAvatar user={user} className="workspace-account-card-avatar" /></UserGroupAvatarRing>
            <div><strong className="workspace-account-card-name"><span>{user.displayName || user.username}</span><UserGroupBadge /></strong><span>@{user.username}</span></div>
            <em>{user.role === "admin" ? t("shell.account.admin") : t("shell.account.creator")}</em>
        </header>
        {creditsEnabled ? <div className="workspace-account-card-wallet">
            <div className="workspace-account-card-balance"><span><Coins />{t("shell.account.availableCredits")}</span><strong>{availableMicrocredits === null ? "—" : (availableMicrocredits / 1_000_000).toLocaleString(currentLocale(), { maximumFractionDigits: 2 })}</strong></div>
            {availableMicrocredits === null ? <Button size="small" loading={refreshing} icon={<RefreshCw />} onClick={() => void refresh()}>{t("shell.account.refreshBalance")}</Button> : <button type="button" onClick={onWallet}>{t("shell.account.topup")}<ArrowUpRight /></button>}
        </div> : null}
        {subscriptionsEnabled ? <button type="button" className="workspace-account-card-plan" onClick={() => { onNavigate(); openWorkspaceWallet({ tab: "plans" }); }}>
            <Gem /><span><strong>{subscription?.planName || t("shell.account.plan")}</strong><small>{subscription ? t("shell.account.planRemaining", { credits: formatCredits(planCredits), date: new Date(subscription.expireAt).toLocaleDateString(currentLocale()) }) : t("shell.account.planView")}</small></span><ArrowUpRight />
        </button> : null}
        <nav className="workspace-account-card-actions" aria-label={t("shell.account.actions")}>
            <Link to="/settings?section=profile" onClick={onNavigate}><Settings /><span>{t("shell.account.settings")}</span><ArrowUpRight /></Link>
            <Link to="/invite" onClick={onNavigate}><Gift /><span>{t("shell.account.referral")}</span><ArrowUpRight /></Link>
            {user.role === "admin" ? <Link to="/admin" onClick={onNavigate}><ShieldCheck /><span>{t("shell.account.adminConsole")}</span><ArrowUpRight /></Link> : null}
            <Button danger type="text" icon={<LogOut />} loading={loggingOut} onClick={() => void handleLogout()}>{t("shell.account.logout")}</Button>
        </nav>
    </section>;
}
