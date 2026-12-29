import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { getWorkspaceAppearance, updateWorkspaceAppearance, type WorkspaceAppearance, type WorkspaceAppearancePatch } from "@/services/api/workspace-appearance";
import { useAppearancePreferencesStore } from "@/stores/use-appearance-preferences-store";

const appearanceKey = (userId?: string) => ["workspace-appearance", userId] as const;

function restoreAssistant(userId: string, appearance: WorkspaceAppearance) {
    // 首次同步前保留旧版本在本设备保存的形象；只有明确的云端选择才能覆盖它。
    const assistant = appearance.assistantAvatar;
    if (assistant) useAppearancePreferencesStore.getState().update(userId, { avatar: assistant.choice, customAvatar: assistant.customAvatar });
}

export function useWorkspaceAppearanceQuery(userId?: string) {
    return useQuery({
        queryKey: appearanceKey(userId),
        enabled: Boolean(userId),
        staleTime: 60_000,
        queryFn: async ({ signal }) => {
            const appearance = await getWorkspaceAppearance(userId!, signal);
            signal.throwIfAborted();
            restoreAssistant(userId!, appearance);
            return appearance;
        },
    });
}

export function useWorkspaceAppearance(userId?: string) {
    const client = useQueryClient();
    const query = useWorkspaceAppearanceQuery(userId);
    const save = useMutation({
        scope: { id: `workspace-appearance:${userId}` },
        mutationFn: async (patch: WorkspaceAppearancePatch) => {
            if (!userId) throw new Error("请先登录");
            await client.cancelQueries({ queryKey: appearanceKey(userId) });
            const appearance = await updateWorkspaceAppearance(userId, patch);
            restoreAssistant(userId, appearance);
            client.setQueryData(appearanceKey(userId), appearance);
            return appearance;
        },
    });
    return { query, save };
}
