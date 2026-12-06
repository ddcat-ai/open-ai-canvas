import { Popover } from "antd";
import { CircleUserRound, MessageSquarePlus } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import { AuthLoginLink } from "@/components/auth/auth-login-link";
import { FeedbackModal } from "@/components/feedback/feedback-modal";
import { LanguageMenu } from "@/components/layout/language-menu";
import { WorkspaceAccountCard } from "./workspace-account-card";
import { UserAvatar } from "./user-avatar";
import { UserGroupAvatarRing } from "./user-group-badge";
import { useUserFeedbackEnabled } from "@/lib/plugins/builtin/user-feedback";
import { useUserStore } from "@/stores/use-user-store";
import { openWorkspaceWallet } from "@/lib/workspace-wallet";
import { openSpaceDirectory } from "./team-space-directory";

/** 顶部与侧栏复用同一账户卡片；语言与反馈收进菜单，顶栏只保留高频入口。 */
export function WorkspaceAccountMenu({ showWallet = false, showSpaceCredits = false }: { showWallet?: boolean; showSpaceCredits?: boolean }) {
    const user = useUserStore((state) => state.user);
    const hydrated = useUserStore((state) => state.hydrated);
    const feedbackEnabled = useUserFeedbackEnabled();
    const [menuOpen, setMenuOpen] = useState(false);
    const [feedbackOpen, setFeedbackOpen] = useState(false);
    const { t } = useTranslation();
    if (!hydrated) {
        return <span className="size-9 animate-pulse rounded-[var(--r-md)] bg-foreground/[.06]" aria-hidden />;
    }

    return user ? (
        <>
            <Popover
                trigger="click"
                placement="bottomRight"
                align={{ overflow: { shiftX: true, shiftY: true } }}
                arrow={false}
                rootClassName="workspace-account-popover"
                open={menuOpen}
                onOpenChange={setMenuOpen}
                content={(
                    <div className="workspace-topbar-account-menu">
                        <WorkspaceAccountCard
                            onNavigate={() => setMenuOpen(false)}
                            onWallet={showWallet ? () => { setMenuOpen(false); openWorkspaceWallet(); } : undefined}
                            onSpaceCredits={showSpaceCredits ? () => { setMenuOpen(false); openSpaceDirectory(); } : undefined}
                        />

                        <div className="workspace-topbar-account-utility">
                            <LanguageMenu variant="account" />
                            {feedbackEnabled ? (
                                <button type="button" className="workspace-topbar-account-row" onClick={() => { setMenuOpen(false); setFeedbackOpen(true); }}>
                                    <MessageSquarePlus aria-hidden="true" />
                                    <span>{t("account.feedback.button")}</span>
                                </button>
                            ) : null}
                        </div>
                    </div>
                )}
            >
                <button type="button" className="app-workspace-topbar-icon-button app-workspace-account-trigger" aria-label={t("shell.accountMenu")} title={user.displayName || user.username}>
                    <UserGroupAvatarRing><UserAvatar user={user} className="size-6" /></UserGroupAvatarRing>
                </button>
            </Popover>
            {feedbackEnabled ? <FeedbackModal open={feedbackOpen} onClose={() => setFeedbackOpen(false)} /> : null}
        </>
    ) : <AuthLoginLink className="inline-flex items-center gap-2 px-2 text-xs text-foreground/55" aria-label={t("shell.login")} title={t("shell.login")}><CircleUserRound className="size-5" /><span className="hidden sm:inline">{t("shell.guestShort")}</span></AuthLoginLink>;
}
