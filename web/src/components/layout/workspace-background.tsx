import { useMediaQuery } from "@/hooks/use-media-query";
import { useWorkspaceAppearanceQuery } from "@/hooks/use-workspace-appearance";
import { workspaceAppearanceResourceUrl, type WorkspaceAppearance } from "@/services/api/workspace-appearance";
import { useThemeStore, type ThemeName } from "@/stores/use-theme-store";
import { useUserStore } from "@/stores/use-user-store";

export const backgroundPresets = Array.from({ length: 7 }, (_, index) => {
    const id = String(index + 1);
    const image = id === "4";
    return { id, poster: `/backgrounds/skin-${id}-poster.jpg`, url: `/backgrounds/skin-${id}.${image ? "webp" : "mp4"}`, mime: image ? "image/webp" : "video/mp4" };
});

const defaultDayPreset = backgroundPresets[0];

export function backgroundFor(appearance: WorkspaceAppearance | undefined, mode: ThemeName) {
    const dark = mode === "dark";
    const id = dark ? appearance?.darkBackgroundResourceId : appearance?.backgroundResourceId;
    const color = dark ? appearance?.darkBackgroundColor : appearance?.backgroundColor;
    const presetId = dark ? appearance?.darkBackgroundPresetId : appearance?.backgroundPresetId;
    const preset = !dark && !id && !color && !presetId ? defaultDayPreset : backgroundPresets.find((item) => item.id === presetId);
    if (!id && !color && !preset) return;
    return {
        color,
        preset,
        dim: dark && appearance?.nightBackgroundDimmed,
        url: preset?.url ?? (id ? workspaceAppearanceResourceUrl(id) : ""),
        mime: preset?.mime ?? (dark ? appearance?.darkBackgroundMediaType : appearance?.backgroundMediaType),
    };
}

export function BackgroundMedia({ value }: { value: ReturnType<typeof backgroundFor> }) {
    const reduced = useMediaQuery("(prefers-reduced-motion: reduce)");
    if (!value) return null;
    const { url, color, mime, preset, dim } = value;
    return (
        <div aria-hidden="true" className="workspace-background-media pointer-events-none absolute inset-0 overflow-hidden" style={{ backgroundColor: color || undefined }}>
            {url &&
                (reduced && preset ? (
                    <img className="size-full object-cover" src={preset.poster} alt="" />
                ) : mime === "video/mp4" ? (
                    <video key={url + Boolean(reduced)} src={url} poster={preset?.poster} className="size-full object-cover" autoPlay={!reduced} muted loop playsInline preload="metadata" />
                ) : (
                    !(reduced && mime === "image/gif") && <img className="size-full object-cover" src={url} alt="" />
                ))}
            {url && dim ? <div className="absolute inset-0 bg-black/50" /> : null}
        </div>
    );
}

export function WorkspaceBackground({ visible }: { visible: boolean }) {
    const userId = useUserStore((state) => state.user?.id);
    const hydrated = useUserStore((state) => state.hydrated);
    const theme = useThemeStore((state) => state.theme);
    // 直接进入画布也要恢复账号的助手形象，编辑器自身负责画布背景。
    const query = useWorkspaceAppearanceQuery(userId);
    if (!visible || !hydrated || (userId && !query.data)) return null;
    return <BackgroundMedia value={backgroundFor(query.data, theme)} />;
}
