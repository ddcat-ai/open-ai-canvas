import { useQuery } from "@tanstack/react-query";
import { appQueryClient } from "@/lib/query-client";
import { teamKeys } from "@/lib/space-contract";
import { workspaceTeamId } from "@/lib/workspace-routes";
import { loadTeamsApi } from "@/lib/space-domain";
import { useUserStore } from "@/stores/use-user-store";

/** 前端只控制可发现入口；服务端在每次操作及提交事务内校验真实管理权限。 */
export function useCanvasTransferAccess() {
    const userId = useUserStore((state) => state.user?.id || "");
    const team = useQuery(
        { queryKey: [...teamKeys.space(userId, workspaceTeamId || ""), "detail"], queryFn: async ({ signal }) => (await loadTeamsApi()).getTeam(workspaceTeamId!, signal), enabled: !!workspaceTeamId && !!userId, staleTime: 15_000 },
        appQueryClient,
    );
    const allowed = !workspaceTeamId || (!team.isError && team.data?.role === "owner");
    let reason = "";
    if (!allowed) {
        if (team.isPending) reason = "正在确认团队管理权限…";
        else if (team.isError) reason = "无法确认团队权限，请刷新后重试";
        else reason = "仅团队拥有者可导入或导出团队画布";
    }
    return { allowed, reason, teamName: team.data?.name, isTeam: !!workspaceTeamId };
}
