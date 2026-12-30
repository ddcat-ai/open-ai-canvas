import { useRef, useState } from "react";
import { Button } from "antd";
import { Bot, Check, ChevronLeft, ChevronRight, ImagePlus, LoaderCircle, Moon, RotateCcw, Sun } from "lucide-react";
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
import "./workspace-appearance-dialog.css";

const colors = { light: ["#ffffff", "#f7f5f0", "#f1f2f3"], dark: ["#111111"] };
const presetsPerPage = 7;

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
    const preview = query.data && backgroundFor(query.data, mode);
    const [page, setPage] = useState<number>();
    const selectedIndex = backgroundPresets.findIndex((item) => item.id === preview?.preset?.id);
    const currentPage = page ?? Math.floor(Math.max(0, selectedIndex) / presetsPerPage);
    const pageCount = Math.ceil(backgroundPresets.length / presetsPerPage);
    const start = currentPage * presetsPerPage;
    const title = preview?.preset ? t("workspaceAppearance.preset", { id: preview.preset.id }) : preview?.color ? t("workspaceAppearance.solid") : preview ? t("workspaceAppearance.uploaded") : t("personalAppearance.site");
    const custom = dark ? query.data?.darkBackgroundPresetId || query.data?.darkBackgroundColor || query.data?.darkBackgroundResourceId : query.data?.backgroundPresetId || query.data?.backgroundColor || query.data?.backgroundResourceId;

    async function change(patch: WorkspaceAppearancePatch) {
        setError("");
        try {
            await save.mutateAsync(patch);
            if (!("nightBackgroundDimmed" in patch)) setPage(undefined);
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
        <AppModal flush open centered width="min(860px, calc(100vw - 24px))" title={null} aria-label={t("workspaceAppearance.title")} onCancel={onClose} footer={null}>
            <div className="workspace-appearance">
                <header className="appearance-heading">
                    <div>
                        <h2>{t("workspaceAppearance.title")}</h2>
                        <p>{t("workspaceAppearance.intro")}</p>
                    </div>
                    <SegmentedControl<ThemeName>
                        ariaLabel={t("workspaceAppearance.title")}
                        disabled={busy}
                        value={mode}
                        onChange={(next) => {
                            setMode(next);
                            setPage(undefined);
                            setError("");
                        }}
                        options={[
                            { value: "light", label: t("workspaceAppearance.day"), icon: <Sun size={15} /> },
                            { value: "dark", label: t("workspaceAppearance.night"), icon: <Moon size={15} /> },
                        ]}
                    />
                </header>
                <div className="appearance-content" aria-busy={busy || query.isPending}>
                    <div className="appearance-display">
                        <div className="appearance-preview" data-mode={mode}>
                            <BackgroundMedia value={preview} />
                            {query.isPending ? <span role="status">{t("nav.sidebar.loading")}</span> : null}
                            {query.data && (
                                <span className="appearance-preview-name">
                                    {busy && <LoaderCircle size={14} className="animate-spin" />}
                                    {title}
                                </span>
                            )}
                        </div>
                        <div className="appearance-preview-controls">
                            <button type="button" disabled={disabled || !custom} onClick={() => void change(dark ? { darkBackgroundResourceId: "" } : { backgroundResourceId: "" })}>
                                <RotateCcw size={14} /> {t("workspaceAppearance.reset")}
                            </button>
                            {dark && (
                                <label>
                                    {t("workspaceAppearance.dim")}
                                    <Switch size="sm" disabled={disabled} checked={!!query.data?.nightBackgroundDimmed} aria-label={t("workspaceAppearance.dim")} onChange={(checked) => void change({ nightBackgroundDimmed: checked })} />
                                </label>
                            )}
                        </div>
                    </div>
                    <section className="appearance-library" aria-label={t("workspaceAppearance.presets")}>
                        <div className="appearance-library-header">
                            <h3>{t("workspaceAppearance.presets")}</h3>
                            {pageCount > 1 && (
                                <nav aria-label={t("account.layout.pagination.label")}>
                                    <button type="button" aria-label={t("account.layout.pagination.prev")} disabled={currentPage === 0 || busy} onClick={() => setPage(currentPage - 1)}>
                                        <ChevronLeft size={16} />
                                    </button>
                                    <span aria-live="polite">
                                        {currentPage + 1} / {pageCount}
                                    </span>
                                    <button type="button" aria-label={t("account.layout.pagination.next")} disabled={currentPage + 1 === pageCount || busy} onClick={() => setPage(currentPage + 1)}>
                                        <ChevronRight size={16} />
                                    </button>
                                </nav>
                            )}
                        </div>
                        <div className="appearance-presets">
                            {backgroundPresets.slice(start, start + presetsPerPage).map((item) => {
                                const selected = preview?.preset?.id === item.id;
                                const label = t("workspaceAppearance.preset", { id: item.id });
                                return (
                                    <button
                                        type="button"
                                        key={item.id}
                                        className="appearance-preset"
                                        disabled={disabled}
                                        aria-pressed={selected}
                                        title={label}
                                        onClick={() => {
                                            if (!selected) void change(dark ? { darkBackgroundPresetId: item.id } : { backgroundPresetId: item.id });
                                        }}
                                    >
                                        <img src={item.poster} loading="lazy" alt="" />
                                        <span>{label}</span>
                                        {selected && <Check size={16} strokeWidth={3} aria-hidden />}
                                    </button>
                                );
                            })}
                            <button type="button" className="appearance-upload" disabled={disabled} onClick={() => input.current?.click()}>
                                {uploading ? <LoaderCircle className="animate-spin" size={18} /> : <ImagePlus size={18} />}
                                {t("workspaceAppearance.upload")}
                            </button>
                        </div>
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
                        <div className="appearance-colors">
                            <h3>{t("workspaceAppearance.solid")}</h3>
                            {colors[mode].map((color) => (
                                <button
                                    key={color}
                                    type="button"
                                    disabled={disabled}
                                    aria-label={`${t("workspaceAppearance.solid")} ${color}`}
                                    title={color}
                                    aria-pressed={preview?.color === color}
                                    style={{ backgroundColor: color }}
                                    onClick={() => void change(dark ? { darkBackgroundColor: color } : { backgroundColor: color })}
                                >
                                    {preview?.color === color && <Check size={14} strokeWidth={3} aria-hidden />}
                                </button>
                            ))}
                        </div>
                    </section>
                </div>
                <p className="appearance-formats">
                    {t("workspaceAppearance.formats")} {uploadLimit <= 100 ? t("workspaceAppearance.siteLimit", { limit: uploadLimit }) : t("workspaceAppearance.maxSize")}
                </p>
                {query.isError && (
                    <div role="alert">
                        {query.error.message}{" "}
                        <Button size="small" onClick={() => void query.refetch()}>
                            {t("common.retry")}
                        </Button>
                    </div>
                )}
                {error && <div role="alert">{error}</div>}
                <footer className="appearance-assistant">
                    <h3>
                        <Bot size={18} />
                        {t("personalAppearance.avatar")}
                    </h3>
                    <PersonalAssistantControl userId={userId} />
                </footer>
            </div>
        </AppModal>
    );
}
