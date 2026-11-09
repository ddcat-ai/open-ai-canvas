import { Gem, PanelLeftClose, PanelLeftOpen, Zap } from "lucide-react";
import { Link, useLocation, useNavigate } from "react-router";
import { useTranslation } from "react-i18next";
import { currentLocale } from "@/i18n";

import { SystemAnnouncementCenter } from "@/components/layout/system-announcement-center";
import { WorkspaceAccountMenu } from "@/components/layout/workspace-account-menu";
import { WorkspaceTopBarExtensionSlot } from "@/components/layout/workspace-top-bar-extension";
import { AnimatedThemeToggler } from "@/components/ui/animated-theme-toggler";
import { LanguageMenu } from "@/components/layout/language-menu";
import { useBillingCopy } from "@/hooks/use-billing-copy";
import { useThemeStore } from "@/stores/use-theme-store";
import { useUserStore } from "@/stores/use-user-store";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { useWalletBalance } from "@/hooks/use-wallet-balance";
import { openWorkspaceWallet } from "@/lib/workspace-wallet";
import { workspacePageTitleKey } from "@/lib/workspace-page-title";

export function WorkspaceTopBar({ sidebarOpen, onToggleSidebar }: { sidebarOpen: boolean; onToggleSidebar: () => void }) {
    const brandName = useAppearanceStore((state) => state.appearance.brandName);
    const { t } = useTranslation();
    const theme = useThemeStore((state) => state.theme);
    const setTheme = useThemeStore((state) => state.setTheme);
    const user = useUserStore((state) => state.user);
    const creditsEnabled = useUserStore((state) => state.features.creditsEnabled);
    const { availableMicrocredits } = useWalletBalance(user?.id, creditsEnabled);
    const { data: billingCopy } = useBillingCopy();
    const { pathname } = useLocation();
    const navigate = useNavigate();
    const sectionKey = workspacePageTitleKey(pathname);
    const pageTitle = sectionKey ? t(sectionKey) : brandName;
    const balance = availableMicrocredits === null ? "--" : (availableMicrocredits / 1_000_000).toLocaleString(currentLocale(), { maximumFractionDigits: 2 });
    const instantThemeSwitch = !pathname.startsWith("/canvas");
    const showCredits = Boolean(user && creditsEnabled);

    return (
        <header className="app-workspace-topbar">
            <button type="button" className="app-workspace-mobile-menu app-workspace-topbar-icon-button" aria-label={sidebarOpen ? t("shell.collapseSidebar") : t("shell.expandSidebar")} onClick={onToggleSidebar}>
                {sidebarOpen ? <PanelLeftClose className="size-4" /> : <PanelLeftOpen className="size-4" />}
            </button>
            <nav className="app-workspace-topbar-breadcrumb" aria-label={t("shell.breadcrumb")}>
                <Link to="/" className="font-medium text-foreground/65 transition-colors hover:text-foreground">
                    {brandName}
                </Link>
                <span aria-hidden="true">/</span>
                <span className="truncate font-medium text-foreground">{pageTitle}</span>
            </nav>
            <WorkspaceTopBarExtensionSlot />
            <div className="app-workspace-topbar-actions">
                {user ? <SystemAnnouncementCenter userId={user.id} className="app-workspace-topbar-icon-button" autoOpen /> : null}
                {!user ? <LanguageMenu /> : null}
                <AnimatedThemeToggler className="app-workspace-topbar-icon-button" theme={theme} onThemeChange={setTheme} instant={instantThemeSwitch} aria-label={t("shell.toggleTheme")} />
                {showCredits ? (
                    <button type="button" className="app-workspace-topbar-market-pill" aria-label={t("shell.openCreditsMarket")} title={t("shell.openCreditsMarket")} onClick={() => navigate("/credits-market")}>
                        <Gem aria-hidden="true" className="app-workspace-topbar-market-icon" />
                        <span>{t("shell.creditsMarket")}</span>
                        {billingCopy?.creditsMarketBadgeEnabled ? <em>{t("shell.creditsMarketBadge")}</em> : null}
                    </button>
                ) : null}
                {showCredits ? (
                    <button type="button" className="app-workspace-topbar-balance" aria-label={t("shell.openCreditsHistory", { balance })} title={t("shell.openCreditsHistory", { balance })} onClick={() => openWorkspaceWallet({ tab: "history", balance: true })}>
                        <Zap aria-hidden="true" />
                        <strong>{balance}</strong>
                    </button>
                ) : null}
                <WorkspaceAccountMenu />
            </div>
        </header>
    );
}
