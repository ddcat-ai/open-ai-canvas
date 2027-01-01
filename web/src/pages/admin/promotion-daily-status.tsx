import { useQuery } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";
import { getPromotionDailyStatus } from "@/services/api/promotion-diagnostics";
import { useUserStore } from "@/stores/use-user-store";

export function PromotionDailyStatusPanel({ partnerId }: { partnerId: string }) {
    const actorId = useUserStore((s) => s.user?.id);
    const query = useQuery({
        queryKey: ["promotion-daily-status", actorId, partnerId],
        queryFn: () => getPromotionDailyStatus(partnerId),
        retry: false,
        refetchOnWindowFocus: "always",
    });

    const refreshButton = (
        <button
            type="button"
            className="promo-ghost-pill !h-7 !px-2.5 !text-xs"
            onClick={() => void query.refetch()}
        >
            <RefreshCw className={`size-3 ${query.isFetching ? "animate-spin" : ""}`} />
            <span>刷新汇总</span>
        </button>
    );

    if (query.isError) {
        return (
            <div className="promo-sync-bar is-error">
                <div className="flex items-center gap-2">
                    <span className="promo-dot is-error" aria-hidden />
                    <span>汇总状态读取失败，请重试</span>
                </div>
                {refreshButton}
            </div>
        );
    }

    if (!query.data) {
        return (
            <div className="promo-sync-bar">
                <span>正在读取每日汇总状态…</span>
            </div>
        );
    }

    const status = query.data;
    const isFailed = status.status === "failed";
    const isSuccess = status.status === "succeeded";
    const attemptedText = status.attemptedAt
        ? new Date(status.attemptedAt).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai", hour12: false })
        : "";

    return (
        <div className={`promo-sync-bar ${isFailed ? "is-error" : ""}`}>
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                <span className="inline-flex items-center gap-2 font-medium text-foreground">
                    <span className={`promo-dot ${isFailed ? "is-error" : isSuccess ? "is-active" : ""}`} aria-hidden />
                    {isFailed ? "最近汇总失败" : isSuccess ? "每日汇总正常" : "尚无汇总记录"}
                </span>
                <span>最近完成日：{status.completedDay || "—"}</span>
                {attemptedText ? <span>更新于 {attemptedText}</span> : null}
                {isFailed && status.summary ? (
                    <span className="font-medium">
                        {status.summary}（{status.reason}）
                    </span>
                ) : null}
            </div>
            {refreshButton}
        </div>
    );
}
