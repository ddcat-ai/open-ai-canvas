import { useEffect, useMemo, useRef } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { loadDramaApi, type DramaCast, type DramaSummary } from "@/lib/canvas/canvas-short-drama-api";
import { dramaKeys } from "@/lib/canvas/canvas-short-drama-contract";

// 短剧设定列表的查询：制作台与精修画布共用同一份缓存，数据只从短剧域的客户端取。

const EMPTY_CAST: DramaCast[] = [];

export function dramaIsWorking(summary?: DramaSummary) {
    if (!summary) return false;
    const activeJobs = (summary.jobCounts.running || 0) + (summary.jobCounts.queued || 0);
    return (summary.jobCounts.running || 0) > 0 || (summary.production.status === "running" && (activeJobs > 0 || summary.production.nextAction?.action !== "edit_final"));
}

export function useDramaCast(projectId: string, summary?: DramaSummary) {
    const client = useQueryClient();
    const active = dramaIsWorking(summary);
    const query = useQuery({
        queryKey: dramaKeys.cast(projectId),
        queryFn: async ({ signal }) => (await loadDramaApi()).listDramaCast(projectId, signal),
        enabled: Boolean(projectId),
        refetchInterval: active ? 12_000 : false,
    });
    const previous = useRef<{ projectId: string; active: boolean; cast?: DramaCast[] } | null>(null);
    const data = query.data;
    const casts = data?.cast;
    useEffect(() => {
        const prior = previous.current;
        previous.current = { projectId, active, cast: casts };
        if (!projectId || prior?.projectId !== projectId) return;
        if (prior.active && !active) void client.invalidateQueries({ queryKey: dramaKeys.cast(projectId), exact: true }, { cancelRefetch: false });
        if (!prior.cast || prior.cast === casts) return;
        void client.invalidateQueries({ queryKey: dramaKeys.episodes(projectId) }, { cancelRefetch: false });
        void client.invalidateQueries({ queryKey: ["drama", projectId, "cast-impact"] });
        void client.invalidateQueries({ queryKey: ["drama", projectId, "takes", "cast"] });
        void client.invalidateQueries({ queryKey: ["project-asset-picker", projectId] });
    }, [active, casts, client, projectId]);
    const cast = casts ?? EMPTY_CAST;
    const byId = useMemo(() => new Map(cast.map((item) => [item.id, item] as const)), [cast]);
    return {
        data,
        cast,
        byId,
        get isLoading() {
            return query.isLoading;
        },
        get isPending() {
            return query.isPending;
        },
        get isFetching() {
            return query.isFetching;
        },
        get isError() {
            return query.isError;
        },
        refetch: query.refetch,
    };
}
