import { useQuery } from "@tanstack/react-query";
import { previewDramaSettingsPreset } from "@/lib/drama/settings-presets";
import { useSkillLibraryAccess } from "@/lib/skill-access";
import { getRecommendedDramaSettingsPreset, type DramaRecommendedSettingsPreset, type DramaSettingsSnapshot } from "@/services/api/drama-settings-presets";
import { useUserStore } from "@/stores/use-user-store";

export function useRecommendedDramaSettingsPreset(enabled = true) {
    const userId = useUserStore((state) => state.user?.id);
    const canUseSkills = useSkillLibraryAccess();
    return useQuery({
        queryKey: ["drama-recommended-settings-preset", userId],
        queryFn: ({ signal }) => getRecommendedDramaSettingsPreset(signal),
        enabled: enabled && Boolean(userId),
        staleTime: 60_000,
        select: canUseSkills ? undefined : (preset) => ({ ...preset, settings: { ...preset.settings, bibleSkill: undefined, scriptSkill: undefined, promptSkill: undefined } }),
    });
}

export function previewRecommendedDramaSettingsPreset(current: DramaSettingsSnapshot, preset: DramaRecommendedSettingsPreset, options: { canEditGrouping: boolean }) {
    const { episodeSeconds, novelDialogueMode, episodeMode, chaptersPerEpisode, reviewMode, mediaMode, videoContinuity, soundMode, storyboard, bibleSkill, scriptSkill, promptSkill } = preset.settings;
    const settings = { ...current.settings, episodeSeconds, novelDialogueMode, episodeMode, chaptersPerEpisode, reviewMode, mediaMode, videoContinuity, soundMode, storyboard, planSkill: undefined, bibleSkill, scriptSkill, promptSkill };
    return previewDramaSettingsPreset(current, { settings, budgetMicrocredits: current.budgetMicrocredits }, options);
}
