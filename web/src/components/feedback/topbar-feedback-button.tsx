import { useState } from "react";
import { MessageSquarePlus } from "lucide-react";
import { useTranslation } from "react-i18next";

import { useUserFeedbackEnabled } from "@/lib/plugins/builtin/user-feedback";
import { FeedbackModal } from "./feedback-modal";

/** 顶栏或账户菜单里的反馈入口；两种外观共用同一个反馈弹窗。 */
export function FeedbackButton({ variant = "topbar", onOpen }: { variant?: "topbar" | "account"; onOpen?: () => void }) {
    const { t } = useTranslation();
    const enabled = useUserFeedbackEnabled();
    const [open, setOpen] = useState(false);

    if (!enabled) return null;

    return (
        <>
            <button
                type="button"
                className={variant === "account" ? "workspace-topbar-account-row" : "app-workspace-topbar-icon-button"}
                aria-label={t("account.feedback.buttonLabel")}
                title={t("account.feedback.buttonTitle")}
                onClick={() => {
                    onOpen?.();
                    setOpen(true);
                }}
            >
                <MessageSquarePlus aria-hidden="true" />
                {variant === "account" ? <span>{t("account.feedback.button")}</span> : null}
            </button>
            <FeedbackModal open={open} onClose={() => setOpen(false)} />
        </>
    );
}

export function TopbarFeedbackButton() {
    return <FeedbackButton />;
}
