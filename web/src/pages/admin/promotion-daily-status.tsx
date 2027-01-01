import { useQuery } from "@tanstack/react-query";
import { Alert, Button } from "antd";
import { getPromotionDailyStatus } from "@/services/api/promotion-diagnostics";
import { useUserStore } from "@/stores/use-user-store";

export function PromotionDailyStatusPanel({ partnerId }: { partnerId: string }) {
    const actorId = useUserStore(s => s.user?.id);
    const query = useQuery({ queryKey: ["promotion-daily-status", actorId, partnerId], queryFn: () => getPromotionDailyStatus(partnerId), retry: false, refetchOnWindowFocus: "always" });
    const refresh = <Button loading={query.isFetching} onClick={() => void query.refetch()}>刷新汇总状态</Button>;
    if (query.isError) return <Alert type="error" title="汇总状态读取失败" description="暂时无法确认汇总结果，请重试。" action={refresh} showIcon />;
    if (!query.data) return <Alert type="info" title="正在读取汇总状态" />;
    const status = query.data;
    return <Alert showIcon type={status.status === "failed" ? "error" : "info"} title={status.status === "failed" ? "最近汇总失败" : status.status === "succeeded" ? "最近汇总已完成" : "尚无汇总诊断记录"} action={refresh} description={<div className="space-y-1">
        <div>最近完成日：{status.completedDay || "尚无完成记录"}（北京时间）</div>
        {status.attemptedAt && <div>{status.status === "failed" ? "失败尝试时间" : "尝试时间"}：{new Date(status.attemptedAt).toLocaleString("zh-CN", { timeZone: "Asia/Shanghai" })}（北京时间）</div>}
        {status.targetDay && <div>目标日：{status.targetDay}{status.failedMonth && `；失败账期：${status.failedMonth}`}</div>}
        {status.status === "failed" && <div>{status.summary}（{status.reason}）</div>}
    </div>} />;
}
