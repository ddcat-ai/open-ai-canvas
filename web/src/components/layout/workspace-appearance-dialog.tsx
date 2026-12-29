import { useRef, useState } from "react";
import { Button } from "antd";
import { ImagePlus, Moon, RotateCcw, Sun } from "lucide-react";
import { useTranslation } from "react-i18next";
import { AppModal } from "@/components/ui/product/app-modal";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { Switch } from "@/components/ui/base/switch";
import { PersonalAssistantControl } from "@/components/settings/personal-assistant-control";
import { useWorkspaceAppearance } from "@/hooks/use-workspace-appearance";
import { uploadWorkspaceBackground, type WorkspaceAppearancePatch } from "@/services/api/workspace-appearance";
import { useThemeStore, type ThemeName } from "@/stores/use-theme-store";
import { useUserStore } from "@/stores/use-user-store";
import { BackgroundMedia, backgroundFor, backgroundPresets } from "./workspace-background";

const colors = { light: ["#f7f5f0", "#f1f2f3"], dark: ["#111111"] };

export default function WorkspaceAppearanceDialog({ userId, onClose }: { userId: string; onClose: () => void }) {
    const { t } = useTranslation();
    const [mode, setMode] = useState<ThemeName>(() => useThemeStore.getState().theme);
    const { query, save } = useWorkspaceAppearance(userId);
    const uploadLimit = useUserStore((state) => state.runtimeLimits.resourceUploadMB);
    const [uploading, setUploading] = useState(false);
    const [error, setError] = useState("");
    const input = useRef<HTMLInputElement>(null);
    const busy = uploading || save.isPending;
    const disabled = !query.data || busy;
    const dark = mode === "dark";
    const preview = backgroundFor(query.data, mode);

    async function change(patch: WorkspaceAppearancePatch) {
        setError("");
        try {
            await save.mutateAsync(patch);
        } catch (cause) {
            setError(cause instanceof Error ? cause.message : t("workspaceAppearance.saveFailed"));
        }
    }
    async function upload(file: File) {
        if (uploadLimit <= 100 && file.size >= uploadLimit * 1024 * 1024) {
            setError(t("workspaceAppearance.siteLimit", { limit: uploadLimit }));
            return;
        }
        setUploading(true);
        setError("");
        try {
            const id = await uploadWorkspaceBackground(file, userId);
            await change(dark ? { darkBackgroundResourceId: id } : { backgroundResourceId: id });
        } catch (cause) {
            setError(cause instanceof Error ? cause.message : t("workspaceAppearance.saveFailed"));
        } finally {
            setUploading(false);
        }
    }

    return (
        <AppModal open centered width={480} title={t("workspaceAppearance.title")} onCancel={onClose} footer={null}>
            <div className="flex max-h-[72dvh] flex-col gap-4 overflow-y-auto px-1 pb-1 [&>*]:shrink-0">
                <p className="text-sm text-muted-foreground">{t("workspaceAppearance.intro")}</p>
                <SegmentedControl<ThemeName>
                    ariaLabel={t("workspaceAppearance.title")}
                    disabled={busy}
                    value={mode}
                    onChange={setMode}
                    options={[
                        { value: "light", label: t("workspaceAppearance.day"), icon: <Sun size={15} /> },
                        { value: "dark", label: t("workspaceAppearance.night"), icon: <Moon size={15} /> },
                    ]}
                />
                <div className="relative isolate aspect-video overflow-hidden rounded-lg border border-border bg-surface-tertiary">
                    <BackgroundMedia value={preview} />
                    <span className="absolute bottom-2 left-2 rounded bg-background/90 px-2 py-1 text-xs text-foreground">
                        {preview?.preset ? t("workspaceAppearance.preset", { id: preview.preset.id }) : preview?.color ? t("workspaceAppearance.solid") : preview ? t("workspaceAppearance.uploaded") : t("personalAppearance.site")}
                    </span>
                </div>
                <div className="flex flex-wrap gap-2">
                    <Button disabled={disabled} loading={uploading} icon={<ImagePlus size={15} />} onClick={() => input.current?.click()}>
                        {t("workspaceAppearance.upload")}
                    </Button>
                    <Button disabled={disabled || !preview} icon={<RotateCcw size={15} />} onClick={() => void change(dark ? { darkBackgroundResourceId: "" } : { backgroundResourceId: "" })}>
                        {t("workspaceAppearance.reset")}
                    </Button>
                    <input
                        ref={input}
                        type="file"
                        hidden
                        accept="image/png,image/jpeg,image/webp,image/gif,video/mp4"
                        onChange={(event) => {
                            const file = event.currentTarget.files?.[0];
                            event.currentTarget.value = "";
                            if (file) void upload(file);
                        }}
                    />
                </div>
                <fieldset disabled={disabled}>
                    <legend className="mb-2 font-medium">{t("workspaceAppearance.presets")}</legend>
                    <div className="grid grid-cols-4 gap-2">
                        {backgroundPresets.map((item) => (
                            <button
                                type="button"
                                key={item.id}
                                aria-pressed={preview?.preset?.id === item.id}
                                className="overflow-hidden rounded-md p-0.5 text-xs aria-pressed:ring-2 aria-pressed:ring-foreground"
                                onClick={() => void change(dark ? { darkBackgroundPresetId: item.id } : { backgroundPresetId: item.id })}
                            >
                                <img src={item.poster} className="mb-1 aspect-video w-full rounded object-cover" loading="lazy" alt="" />
                                {t("workspaceAppearance.preset", { id: item.id })}
                            </button>
                        ))}
                    </div>
                </fieldset>
                <fieldset disabled={disabled}>
                    <legend className="mb-2 font-medium">{t("workspaceAppearance.solid")}</legend>
                    <div className="flex gap-2">
                        {colors[mode].map((color) => (
                            <button
                                key={color}
                                type="button"
                                aria-label={`${t("workspaceAppearance.solid")} ${color}`}
                                title={color}
                                aria-pressed={preview?.color === color}
                                style={{ backgroundColor: color }}
                                className="size-8 rounded-full border border-border aria-pressed:ring-2 aria-pressed:ring-foreground aria-pressed:ring-offset-2"
                                onClick={() => void change(dark ? { darkBackgroundColor: color } : { backgroundColor: color })}
                            />
                        ))}
                    </div>
                </fieldset>
                {dark ? (
                    <div className="flex items-center justify-between gap-2">
                        <span>{t("workspaceAppearance.dim")}</span>
                        <Switch disabled={disabled} checked={!!query.data?.nightBackgroundDimmed} aria-label={t("workspaceAppearance.dim")} onChange={(checked) => void change({ nightBackgroundDimmed: checked })} />
                    </div>
                ) : null}
                <p className="text-xs text-muted-foreground">
                    {t("workspaceAppearance.formats")} {uploadLimit <= 100 ? t("workspaceAppearance.siteLimit", { limit: uploadLimit }) : null}
                </p>
                {query.isPending ? <p role="status">{t("nav.sidebar.loading")}</p> : null}
                {query.isError ? (
                    <div role="alert">
                        {query.error.message}{" "}
                        <Button size="small" onClick={() => void query.refetch()}>
                            {t("common.retry")}
                        </Button>
                    </div>
                ) : null}
                {error ? <div role="alert">{error}</div> : null}
                <div className="grid gap-2 border-t border-border pt-3">
                    <strong>{t("personalAppearance.avatar")}</strong>
                    <PersonalAssistantControl userId={userId} />
                </div>
            </div>
        </AppModal>
    );
}
