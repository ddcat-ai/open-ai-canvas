import { useEffect } from "react";
import { useReducedMotion } from "motion/react";
import { useGlobalAgentStore, type AgentPageActivity } from "@/stores/use-global-agent-store";
import "./agent-page-activity.css";

const activityLabels: Record<AgentPageActivity["kind"], string> = {
    navigation: "正在打开页面",
    reading: "正在读取页面",
    control: "正在处理页面",
};

export function AgentPageActivity() {
    const activity = useGlobalAgentStore((state) => state.pageActivity);
    const clear = useGlobalAgentStore((state) => state.clearPageActivity);
    const reducedMotion = useReducedMotion();

    useEffect(() => {
        if (!activity || activity.status === "running") return;
        const timer = window.setTimeout(() => clear(activity.id), reducedMotion ? 0 : activity.status === "failed" ? 900 : 420);
        return () => window.clearTimeout(timer);
    }, [activity, clear, reducedMotion]);

    if (!activity) return null;
    const label = activity.status === "running" ? activityLabels[activity.kind] : activity.status === "success" ? "页面处理完成" : "页面处理失败";
    return (
        <div className="agent-page-activity" data-kind={activity.kind} data-status={activity.status} role="status" aria-live="polite" aria-label={label}>
            <span className="agent-page-activity-edge agent-page-activity-edge-top" aria-hidden="true" />
            <span className="agent-page-activity-edge agent-page-activity-edge-right" aria-hidden="true" />
            <span className="agent-page-activity-edge agent-page-activity-edge-bottom" aria-hidden="true" />
            <span className="agent-page-activity-edge agent-page-activity-edge-left" aria-hidden="true" />
            <span className="agent-page-activity-label">{label}</span>
        </div>
    );
}
