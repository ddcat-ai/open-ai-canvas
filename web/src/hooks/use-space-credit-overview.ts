import { useQuery } from "@tanstack/react-query";
import { deployModuleEnabled } from "@/lib/deploy-modules";
import { teamKeys } from "@/lib/space-contract";
import { loadTeamsApi } from "@/lib/space-domain";
import { useUserStore } from "@/stores/use-user-store";

export function useSpaceCreditOverview(refreshVisibleList = false) {
    const userId = useUserStore((state) => state.user?.id || "");
    const enabled = useUserStore((state) => state.features.teamsEnabled && state.features.creditsEnabled);
    return useQuery({
        queryKey: teamKeys.credits(userId),
        queryFn: async ({ signal }) => (await loadTeamsApi()).getSpaceCreditOverview(signal),
        // 团队域没装载时不发请求：编译期档位与运行期开关串联，避免一次必然失败的查询。
        enabled: Boolean(userId) && enabled && deployModuleEnabled("teams"),
        staleTime: 15_000,
        refetchOnWindowFocus: true,
        // 成员停在明细页时，所有者也可能在另一会话给他划拨额度。
        refetchInterval: refreshVisibleList ? 60_000 : false,
        retry: false,
    });
}
