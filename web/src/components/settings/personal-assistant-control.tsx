import { App, Button, Select } from "antd";
import { lazy, Suspense, useState } from "react";
import { useTranslation } from "react-i18next";

import { useWorkspaceAppearance } from "@/hooks/use-workspace-appearance";
import { AGENT_AVATAR_PRESETS } from "@/lib/canvas/agent-appearance";
import { usePersonalAppearancePreferences, type PersonalAssistantAvatar, type PersonalAvatarChoice } from "@/stores/use-appearance-preferences-store";

export const PersonalAvatarDialog = lazy(() => import("./personal-avatar-dialog").then((module) => ({ default: module.PersonalAvatarDialog })));

export function usePersonalAssistantControl(userId?: string) {
    const preferences = usePersonalAppearancePreferences();
    const { message } = App.useApp();
    const { query, save } = useWorkspaceAppearance(userId);
    const [open, setOpen] = useState(false);
    const apply = (choice: PersonalAvatarChoice, customAvatar = preferences.customAvatar) => save.mutateAsync({ assistantAvatar: { choice, customAvatar } });
    const choose = (choice: PersonalAvatarChoice) => {
        if (choice === "custom" && !preferences.customAvatar) setOpen(true);
        else void apply(choice).catch((error: Error) => message.error(error.message));
    };
    const applyCustom = async (custom: PersonalAssistantAvatar) => {
        await apply("custom", custom);
    };
    return { preferences, open, setOpen, choose, applyCustom, disabled: !query.isSuccess || save.isPending, query };
}

export function PersonalAssistantControl({ userId }: { userId?: string }) {
    const { t } = useTranslation();
    const { preferences, open, setOpen, choose, applyCustom, disabled, query } = usePersonalAssistantControl(userId);
    return (
        <div className="flex flex-wrap items-center gap-2">
            <Select
                aria-label={t("personalAppearance.avatar")}
                className="min-w-[160px] flex-1"
                disabled={disabled}
                value={preferences.avatar}
                onChange={choose}
                options={[
                    { value: "site", label: t("personalAppearance.site") },
                    { value: "classic", label: t("personalAppearance.whale") },
                    { value: "orb", label: t("personalAppearance.orb") },
                    ...AGENT_AVATAR_PRESETS.map((preset) => ({ value: `preset:${preset.id}`, label: preset.label })),
                    ...(preferences.customAvatar ? [{ value: "custom", label: t("personalAvatar.custom") }] : []),
                ]}
            />
            <Button disabled={disabled} onClick={() => setOpen(true)}>
                {t("personalAvatar.upload")}
            </Button>
            {query.isError ? (
                <Button title={query.error.message} onClick={() => void query.refetch()}>
                    {t("personalAvatar.retry")}
                </Button>
            ) : null}
            {open && userId ? (
                <Suspense fallback={null}>
                    <PersonalAvatarDialog key={userId} userId={userId} onApply={applyCustom} onClose={() => setOpen(false)} />
                </Suspense>
            ) : null}
        </div>
    );
}
