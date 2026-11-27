import { useEffect, useMemo, useRef } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { listDramaCast, type DramaCast, type DramaSummary } from "@/services/api/drama";
import { dramaKeys } from "./drama-query-keys";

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
        queryFn: ({ signal }) => listDramaCast(projectId, signal),
        enabled: Boolean(projectId),
        refetchOnMount: "always",
        refetchInterval: active ? 4_000 : false,
    });
    const previous = useRef<{ projectId: string; active: boolean; cast?: DramaCast[] } | null>(null);
    const data = query.data;
    const casts = data?.cast;
    useEffect(() => {
        const prior = previous.current;
        previous.current = { projectId, active, cast: casts };
        if (!projectId || prior?.projectId !== projectId) return;
        const settled = prior.active && !active;
        if (settled) void client.invalidateQueries({ queryKey: dramaKeys.cast(projectId), exact: true });
        // React Query 对相同的数据保留数组引用。引用数也可能随分镜写入而变化。
        if (prior.cast === casts && !settled) return;
        void client.invalidateQueries({ queryKey: dramaKeys.episodes(projectId) });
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
