import { ChevronRight, Coins, Ellipsis, Gem, PanelLeftClose, PanelLeftOpen } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router";
import { useTranslation } from "react-i18next";
import { currentLocale } from "@/i18n";

import { WorkspaceModeMenu } from "@/components/mode/workspace-mode-menu";
import { TopbarFeedbackButton } from "@/components/feedback/topbar-feedback-button";
import { SystemAnnouncementCenter } from "@/components/layout/system-announcement-center";
import { WorkspaceAccountMenu } from "@/components/layout/workspace-account-menu";
import { useThemePack } from "@/themes/use-theme-pack";
import { WorkspaceTopBarExtensionSlot } from "@/components/layout/workspace-top-bar-extension";
import { AnimatedThemeToggler } from "@/components/ui/animated-theme-toggler";
import { LanguageMenu } from "@/components/layout/language-menu";
import { useBillingCopy } from "@/hooks/use-billing-copy";
import { useThemeStore } from "@/stores/use-theme-store";
import { useUserStore } from "@/stores/use-user-store";
import { useAppearanceStore } from "@/stores/use-appearance-store";
import { useWalletBalance } from "@/hooks/use-wallet-balance";
import { useMediaQuery } from "@/hooks/use-media-query";
import { useSpaceCreditOverview } from "@/hooks/use-space-credit-overview";
import { openWorkspaceWallet } from "@/lib/workspace-wallet";
import { workspacePageTitleKey } from "@/lib/workspace-page-title";
import { isShopWorkspacePath } from "@/lib/workspace-routes";
import { teamCredits, teamIdFromPath } from "@/lib/team-query-keys";
import { TeamInvitationTrigger } from "./team-invitation-center";
import { openSpaceDirectory } from "./team-space-directory";

export function WorkspaceTopBar({ sidebarOpen, onToggleSidebar, floating = false }: { sidebarOpen: boolean; onToggleSidebar: () => void; floating?: boolean }) {
    const brandName = useAppearanceStore((state) => state.appearance.brandName);
    const { t } = useTranslation();
    const theme = useThemeStore((state) => state.theme);
    const setTheme = useThemeStore((state) => state.setTheme);
    const user = useUserStore((state) => state.user);
    const ecommerceEnabled = useUserStore((state) => state.features.ecommerceEnabled);
    const creditsEnabled = useUserStore((state) => state.features.creditsEnabled);
    const teamsEnabled = useUserStore((state) => state.features.teamsEnabled);
    const BalanceMark = useThemePack()?.creditMark ?? Coins;
    const { data: billingCopy } = useBillingCopy();
    const { pathname } = useLocation();
    const ecommerceMode = isShopWorkspacePath(pathname);
    const navigate = useNavigate();
    const teamId = teamIdFromPath(pathname);
    const { availableMicrocredits } = useWalletBalance(user?.id, creditsEnabled && !teamsEnabled);
    const overview = useSpaceCreditOverview();
    const data = overview.isError ? undefined : overview.data;
    const scopedCredit = data?.spaces.find((space) => space.teamId === teamId);
    const spaceCredit = teamId ? scopedCredit : data?.personal;
    const spaceBalance = spaceCredit ? teamCredits(spaceCredit.availableMicrocredits, 2) : "—";
    const spaceTitle = teamId ? "本空间积分" : "个人积分";
    const teamTotal =
        !teamId && data?.spaces.length
            ? `团队 ${teamCredits(
                  data.spaces.reduce((sum, space) => sum + space.availableMicrocredits, 0),
                  2,
              )}`
            : "";
    const spaceLabel = [spaceTitle, spaceBalance, teamTotal].filter(Boolean).join(" ") + "，查看各空间额度";
    const sectionKey = workspacePageTitleKey(pathname);
    const pageTitle = teamId ? scopedCredit?.name || "团队空间" : pathname === "/teams" ? "公司与团队" : sectionKey ? t(sectionKey) : brandName;
    const balance = availableMicrocredits === null ? "--" : (availableMicrocredits / 1_000_000).toLocaleString(currentLocale(), { maximumFractionDigits: 2 });
    const instantThemeSwitch = !pathname.startsWith("/canvas");
    const showCredits = Boolean(user && creditsEnabled);
    const compact = useMediaQuery("(max-width: 640px)");
    const [utilitiesOpen, setUtilitiesOpen] = useState(false);
    const utilityRef = useRef<HTMLDivElement>(null);
    useEffect(() => {
        setUtilitiesOpen(false);
    }, [pathname, compact]);
    useEffect(() => {
        if (!utilitiesOpen) return;
        const closeOutside = (event: PointerEvent) => {
            if (!utilityRef.current?.contains(event.target as Node)) setUtilitiesOpen(false);
        };
        const closeOnEscape = (event: KeyboardEvent) => {
            if (event.key !== "Escape" || event.defaultPrevented) return;
            setUtilitiesOpen(false);
            utilityRef.current?.querySelector<HTMLButtonElement>("[aria-expanded]")?.focus();
        };
        document.addEventListener("pointerdown", closeOutside);
        document.addEventListener("keydown", closeOnEscape);
        return () => {
            document.removeEventListener("pointerdown", closeOutside);
            document.removeEventListener("keydown", closeOnEscape);
        };
    }, [utilitiesOpen]);
    const utilities = (
        <div id="workspace-topbar-utilities" hidden={compact && !utilitiesOpen} className={compact ? "workspace-mobile-utilities" : "app-workspace-topbar-utilities"}>
            {!user ? <LanguageMenu /> : null}
            {user ? <TopbarFeedbackButton /> : null}
            {user && teamsEnabled ? <TeamInvitationTrigger userId={user.id} /> : null}
            {user ? <SystemAnnouncementCenter userId={user.id} className="app-workspace-topbar-icon-button" autoOpen /> : null}
            <AnimatedThemeToggler className="app-workspace-topbar-icon-button" theme={theme} onThemeChange={setTheme} instant={instantThemeSwitch} aria-label={t("shell.toggleTheme")} />
        </div>
    );

    return (
        <header className={floating ? "app-workspace-topbar sp-canvas-accountbar" : "app-workspace-topbar"} data-canvas-no-zoom={floating || undefined}>
            {!floating && (
                <>
                    <button type="button" className="app-workspace-mobile-menu app-workspace-topbar-icon-button" aria-expanded={sidebarOpen} aria-label={sidebarOpen ? t("shell.collapseSidebar") : t("shell.expandSidebar")} onClick={onToggleSidebar}>
                        {sidebarOpen ? <PanelLeftClose className="size-4" /> : <PanelLeftOpen className="size-4" />}
                    </button>
                    <nav className="app-workspace-topbar-breadcrumb" aria-label={t("shell.breadcrumb")}>
                        <Link to="/" className="font-medium text-foreground/65 transition-colors hover:text-foreground">
                            {brandName}
                        </Link>
                        <ChevronRight aria-hidden />
                        <span className="truncate" aria-current="page">
                            {pageTitle}
                        </span>
                    </nav>
                    <WorkspaceTopBarExtensionSlot />
                </>
            )}
            <div className="app-workspace-topbar-actions">
                {user && ecommerceEnabled && (pathname === "/" || pathname === "/create" || ecommerceMode) ? <WorkspaceModeMenu ecommerce={ecommerceMode} /> : null}
                {showCredits && !compact ? (
                    <div className="app-workspace-topbar-wallet">
                        {teamsEnabled ? (
                            <button type="button" className="app-workspace-topbar-credit-pill space-credit-pill" aria-haspopup="dialog" aria-label={spaceLabel} title={spaceLabel} onClick={openSpaceDirectory}>
                                <BalanceMark aria-hidden="true" />
                                <span>{spaceTitle}</span>
                                <strong>{spaceBalance}</strong>
                                {teamTotal ? <small>{teamTotal}</small> : null}
                            </button>
                        ) : (
                            <button
                                type="button"
                                className="app-workspace-topbar-balance"
                                aria-label={t("shell.openCreditsHistory", { balance })}
                                title={t("shell.openCreditsHistory", { balance })}
                                onClick={() => openWorkspaceWallet({ tab: "history", balance: true })}
                            >
                                <BalanceMark aria-hidden="true" />
                                <strong>{balance}</strong>
                            </button>
                        )}
                        {teamsEnabled && teamId ? (
                            <Link className="app-workspace-topbar-topup" to={`/teams/${encodeURIComponent(teamId)}/wallet`}>
                                查看额度
                            </Link>
                        ) : (
                            <button type="button" className="app-workspace-topbar-topup" onClick={() => openWorkspaceWallet({ tab: "topup", category: "credits" })}>
                                {t("account.wallet.tabTopup")}
                            </button>
                        )}
                    </div>
                ) : null}
                {showCredits ? (
                    <button type="button" className="app-workspace-topbar-market-pill" aria-label={t("shell.openCreditsMarket")} title={t("shell.openCreditsMarket")} onClick={() => navigate("/credits-market")}>
                        <Gem aria-hidden="true" className="app-workspace-topbar-market-icon" />
                        <span>{t("shell.creditsMarket")}</span>
                        {billingCopy?.creditsMarketBadgeEnabled ? <em>{t("shell.creditsMarketBadge")}</em> : null}
                    </button>
                ) : null}
                <div className="workspace-topbar-secondary-actions">
                    <div ref={utilityRef} className="workspace-topbar-utility-container">
                        {compact ? (
                            <button
                                type="button"
                                className="app-workspace-topbar-icon-button"
                                aria-label={t("shell.account.actions")}
                                aria-expanded={utilitiesOpen}
                                aria-controls="workspace-topbar-utilities"
                                onClick={() => setUtilitiesOpen((open) => !open)}
                            >
                                <Ellipsis aria-hidden />
                            </button>
                        ) : null}
                        {utilities}
                    </div>
                    <WorkspaceAccountMenu showWallet={compact && showCredits} showSpaceCredits={compact && creditsEnabled && teamsEnabled} />
                </div>
            </div>
        </header>
    );
}
