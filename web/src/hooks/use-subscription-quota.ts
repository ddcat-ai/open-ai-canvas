import { useEffect } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { nextQuotaRefetchDelay } from "@/lib/subscription-display";
import { getMySubscription, type MySubscriptionSummary } from "@/services/api/subscriptions";

// 订阅额度 Hook：queryKey 携带 userId 双保险（用户切换时 appQueryClient.clear 之外再隔离），
// 监听 subscription:updated 事件在购买 / 兑换 / 迁移后刷新。

const SUBSCRIPTION_STALE_TIME_MS = 30_000;
export const SUBSCRIPTION_UPDATED_EVENT = "subscription:updated";

export function subscriptionQuotaQueryKey(userId: string) {
    return ["subscription-quota", userId] as const;
}

export function announceSubscriptionUpdated() {
    window.dispatchEvent(new CustomEvent(SUBSCRIPTION_UPDATED_EVENT));
}

export function useSubscriptionQuota(userId?: string, enabled = true) {
    const activeUserId = enabled ? userId || "" : "";
    const queryClient = useQueryClient();
    const query = useQuery({
        queryKey: subscriptionQuotaQueryKey(activeUserId),
        enabled: Boolean(activeUserId),
        queryFn: async ({ signal }): Promise<MySubscriptionSummary | null> => {
            const summary = await getMySubscription(signal);
            return summary;
        },
        staleTime: SUBSCRIPTION_STALE_TIME_MS,
        refetchInterval: (current) => nextQuotaRefetchDelay(current.state.data?.quota),
        refetchIntervalInBackground: true,
    });
    useEffect(() => {
        if (!activeUserId) return;
        const handleUpdated = () => {
            void queryClient.invalidateQueries({ queryKey: subscriptionQuotaQueryKey(activeUserId) });
        };
        window.addEventListener(SUBSCRIPTION_UPDATED_EVENT, handleUpdated);
        window.addEventListener("wallet:updated", handleUpdated);
        return () => {
            window.removeEventListener(SUBSCRIPTION_UPDATED_EVENT, handleUpdated);
            window.removeEventListener("wallet:updated", handleUpdated);
        };
    }, [activeUserId, queryClient]);
    return {
        summary: query.data ?? null,
        subscription: query.data?.subscription ?? null,
        quota: query.data?.quota ?? [],
        benefits: query.data?.benefits ?? null,
        planCredits: query.data?.planCredits ?? 0,
        refreshing: query.isFetching,
        error: query.error,
        refresh: query.refetch,
    };
}
