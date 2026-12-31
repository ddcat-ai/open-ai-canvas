import { Activity, ArrowRight, Check, ChevronDown, CircleAlert, Clock3, Loader2 } from "lucide-react";
import { useState } from "react";

import { progressFillStyle } from "@/lib/progress-fill";
import type { DramaWorkflowSnapshot } from "@/services/api/drama";

type Props = {
    workflow: DramaWorkflowSnapshot;
    actionLabel?: string;
    actionBusy: boolean;
    onContinue: () => void;
    onStep: (key: string) => void;
};

function workflowOutcomeLabel(workflow: DramaWorkflowSnapshot) {
    switch (workflow.outcome) {
        case "succeeded":
            return "已完成";
        case "success_with_warning":
            return workflow.warningItems ? `已完成，有 ${workflow.warningItems} 项提示` : "已完成，有待复核提示";
        case "partial":
            return workflow.warningItems ? `部分完成，有 ${workflow.warningItems} 项提示` : "部分完成";
        case "failed":
            return "处理失败";
        case "in_progress":
            return workflow.warningItems ? `${workflow.warningItems} 项提示` : "";
        default:
            return "";
    }
}

export function DramaRunTrace({ workflow, actionLabel, actionBusy, onContinue, onStep }: Props) {
    const [expanded, setExpanded] = useState(true);
    const current = workflow.steps.find((step) => step.state === "blocked") ?? workflow.steps.find((step) => step.state === "active");
    const { action } = workflow.primaryAction;
    const processing = action === "wait" && workflow.runningJobs > 0;
    const outcomeLabel = workflowOutcomeLabel(workflow);
    const StatusIcon = workflow.phase === "blocked" ? CircleAlert : action === "complete" ? Check : processing ? Activity : Clock3;
    return (
        <section className={`drama-run-trace ${expanded ? "is-expanded" : ""}`} data-action={action} aria-label="制作轨迹">
            <div className="drama-run-trace-bar">
                <button type="button" className="drama-run-trace-trigger" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
                    <span className="drama-run-trace-mark" aria-hidden>
                        <StatusIcon className="size-5" />
                    </span>
                    <span className="drama-run-trace-copy">
                        <span className="drama-run-trace-overline">制作轨迹{outcomeLabel ? ` · ${outcomeLabel}` : ""}</span>
                        <strong>
                            {workflow.phaseLabel}
                            {current && ` · ${current.label}`}
                        </strong>
                    </span>
                    <span className="drama-run-trace-progress" aria-hidden>
                        总进度
                        <strong>
                            {workflow.progress}
                            <small>%</small>
                        </strong>
                    </span>
                    <ChevronDown className="drama-run-trace-chevron size-4" aria-hidden />
                </button>
                {actionLabel && (
                    <button type="button" className="drama-run-trace-primary" disabled={actionBusy} aria-busy={actionBusy} onClick={onContinue}>
                        {actionLabel}
                        {actionBusy ? <Loader2 className="size-3.5 animate-spin motion-reduce:animate-none" /> : <ArrowRight className="size-3.5" />}
                    </button>
                )}
            </div>
            <div className="drama-overview-progress-track drama-run-trace-meter" role="progressbar" aria-label="制作总进度" aria-valuemin={0} aria-valuemax={100} aria-valuenow={workflow.progress}>
                <span style={progressFillStyle(workflow.progress)} />
            </div>
            {expanded && (
                <div className="drama-run-trace-panel">
                    <div className="drama-run-trace-plan" aria-label="各工序进度">
                        {workflow.steps.map((step, index) => (
                            <button
                                key={step.key}
                                type="button"
                                className={`drama-run-trace-step is-${step.state}`}
                                aria-current={step === current ? "step" : undefined}
                                title={step.detail}
                                disabled={!workflow.totalEpisodes && step.state !== "blocked"}
                                onClick={() => onStep(step.key)}
                            >
                                <span className="drama-run-trace-step-rail">
                                    <span className="drama-run-trace-step-index" aria-hidden>
                                        {step.state === "done" ? (
                                            <Check className="size-3.5" />
                                        ) : step.state === "blocked" ? (
                                            <CircleAlert className="size-3.5" />
                                        ) : step.state === "active" && processing ? (
                                            <Loader2 className="size-3.5 animate-spin motion-reduce:animate-none" />
                                        ) : (
                                            index + 1
                                        )}
                                    </span>
                                    {step.state === "blocked" || step.state === "active" ? <span className="drama-run-trace-step-state">{step.state === "blocked" ? "查看问题" : "当前"}</span> : null}
                                </span>
                                <span className="drama-run-trace-step-copy">
                                    <strong>{step.label}</strong>
                                    <small>{step.state === "blocked" ? `${step.done}/${step.total} 集` : step.detail}</small>
                                </span>
                            </button>
                        ))}
                    </div>
                    <div className="drama-run-trace-summary">
                        <div className="drama-run-trace-summary-copy">
                            <span>{actionLabel ? "下一步" : "制作状态"}</span>
                            <strong>{workflow.primaryAction.reason}</strong>
                        </div>
                        <div className="drama-run-trace-stats">
                            <span>
                                运行中 <b>{workflow.runningJobs}</b>
                            </span>
                            <span>
                                排队 <b>{workflow.queuedJobs}</b>
                            </span>
                        </div>
                    </div>
                </div>
            )}
        </section>
    );
}
