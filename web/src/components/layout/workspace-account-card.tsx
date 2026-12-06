import { Button } from "antd";
import { Coins, Gift, LogOut, Settings, ShieldCheck, Users } from "lucide-react";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import { useWorkspaceLogout } from "@/hooks/use-workspace-logout";
import { useUserStore } from "@/stores/use-user-store";
import { UserAvatar } from "./user-avatar";
import { UserGroupAvatarRing, UserGroupBadge } from "./user-group-badge";
import "./workspace-account-card.css";

export function WorkspaceAccountCard({ onNavigate, onWallet, onSpaceCredits }: { onNavigate: () => void; onWallet?: () => void; onSpaceCredits?: () => void }) {
    const user = useUserStore((state) => state.user);
    const teamsEnabled = useUserStore((state) => state.features.teamsEnabled);
    const { handleLogout, loggingOut } = useWorkspaceLogout();
    const { t } = useTranslation();
    if (!user) return null;
    const name = user.displayName || user.username;
    const accountLabel = user.email || `@${user.username}`;

    return (
        <section className="workspace-account-card" aria-label={t("shell.account.region")}>
            <header className="workspace-account-card-identity">
                <UserGroupAvatarRing>
                    <UserAvatar user={user} className="workspace-account-card-avatar" />
                </UserGroupAvatarRing>
                <div className="workspace-account-card-copy">
                    <div className="workspace-account-card-name">
                        <strong title={name}>{name}</strong>
                        <UserGroupBadge />
                    </div>
                    <span className="workspace-account-card-meta" title={accountLabel}>
                        {accountLabel}
                    </span>
                </div>
            </header>
            <nav className="workspace-account-card-actions" aria-label={t("shell.account.actions")}>
                {onWallet ? (
                    <button type="button" onClick={onWallet}>
                        <Coins aria-hidden />
                        {t("shell.account.topup")}
                    </button>
                ) : null}
                {onSpaceCredits ? (
                    <button type="button" className="workspace-topbar-account-space-credits" onClick={onSpaceCredits}>
                        <Coins aria-hidden />
                        查看各空间额度
                    </button>
                ) : null}
                <Link to="/settings?section=profile" onClick={onNavigate}>
                    <Settings aria-hidden />
                    {t("shell.account.settings")}
                </Link>
                {teamsEnabled ? (
                    <Link to="/teams" onClick={onNavigate}>
                        <Users aria-hidden />
                        公司与团队
                    </Link>
                ) : null}
                <Link to="/invite" onClick={onNavigate}>
                    <Gift aria-hidden />
                    {t("shell.account.referral")}
                </Link>
                {user.role === "admin" ? (
                    <Link to="/admin" onClick={onNavigate}>
                        <ShieldCheck aria-hidden />
                        {t("shell.account.adminConsole")}
                    </Link>
                ) : null}
                <Button danger type="text" icon={<LogOut aria-hidden />} loading={loggingOut} onClick={() => void handleLogout()}>
                    {t("shell.account.logout")}
                </Button>
            </nav>
        </section>
    );
}
