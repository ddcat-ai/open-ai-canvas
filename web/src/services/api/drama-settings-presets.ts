import type { DramaSettings } from "@/services/api/drama";
import { http } from "@/services/api/request";

export type DramaSettingsSnapshot = { settings: DramaSettings; budgetMicrocredits: number };
export type DramaSettingsPreset = DramaSettingsSnapshot & { id: string; name: string; createdAt: string; updatedAt: string };
export type DramaRecommendedSettingsPreset = {
    id: string;
    name: string;
    description: string;
    settings: Required<Pick<DramaSettings, "episodeSeconds" | "novelDialogueMode" | "episodeMode" | "chaptersPerEpisode" | "reviewMode" | "mediaMode" | "videoContinuity" | "soundMode" | "storyboard">> &
        Pick<DramaSettings, "bibleSkill" | "scriptSkill" | "promptSkill">;
};

const base = "/dramas/settings-presets";

export function getRecommendedDramaSettingsPreset(signal?: AbortSignal) {
    return http.get<DramaRecommendedSettingsPreset>(`${base}/recommended`, { signal });
}

export async function listDramaSettingsPresets(signal?: AbortSignal) {
    const { presets } = await http.get<{ presets: DramaSettingsPreset[] }>(base, { signal });
    return presets;
}

export function createDramaSettingsPreset({ name, settings, budgetMicrocredits }: DramaSettingsSnapshot & { name: string }) {
    return http.post<DramaSettingsPreset>(base, { name, settings, budgetMicrocredits });
}

export function renameDramaSettingsPreset(id: string, name: string) {
    return http.patch<DramaSettingsPreset>(`${base}/${encodeURIComponent(id)}`, { name });
}

export function deleteDramaSettingsPreset(id: string) {
    return http.delete<{ deleted: boolean }>(`${base}/${encodeURIComponent(id)}`);
}
