import { ArrowRight, Check, ChevronDown, CircleAlert, Clock3, Loader2 } from "lucide-react";
import { useState } from "react";

import type { DramaWorkflowSnapshot } from "@/services/api/drama";

type Props = {
    workflow: DramaWorkflowSnapshot;
    actionLabel?: string;
    actionBusy: boolean;
    onContinue: () => void;
    onStep: (key: string) => void;
};

export function DramaRunTrace({ workflow, actionLabel, actionBusy, onContinue, onStep }: Props) {
    const [expanded, setExpanded] = useState(true);
    const current = workflow.steps.find((step) => step.state === "blocked") ?? workflow.steps.find((step) => step.state === "active");
    const processing = workflow.primaryAction.action === "wait" && workflow.runningJobs > 0;
    return (
        <section className={`drama-run-trace ${expanded ? "is-expanded" : ""}`} aria-label="制作轨迹">
            <div className="drama-run-trace-bar">
                <button type="button" className="drama-run-trace-trigger" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
                    <span className={`drama-run-trace-mark ${workflow.phase === "blocked" ? "is-blocked" : actionLabel ? "is-attention" : ""}`} aria-hidden>
                        {workflow.phase === "blocked" ? <CircleAlert /> : workflow.primaryAction.action === "complete" ? <Check /> : <Clock3 />}
                    </span>
                    <span className="drama-run-trace-copy">
                        <span className="drama-run-trace-overline">制作轨迹</span>
                        <strong>
                            {workflow.phaseLabel}
                            {current && ` · ${current.label}`}
                        </strong>
                    </span>
                    <span className="drama-run-trace-progress" aria-label={`工序完成 ${workflow.progress}%`}>
                        {workflow.progress}%
                    </span>
                    <ChevronDown className="drama-run-trace-chevron size-4" />
                </button>
                {actionLabel && (
                    <button type="button" className="drama-run-trace-primary" disabled={actionBusy} aria-busy={actionBusy} onClick={onContinue}>
                        {actionLabel}
                        {actionBusy ? <Loader2 className="size-3.5 animate-spin motion-reduce:animate-none" /> : <ArrowRight className="size-3.5" />}
                    </button>
                )}
            </div>
            {expanded && (
                <div className="drama-run-trace-panel">
                    <div className="drama-run-trace-plan" aria-label="各工序进度">
                        {workflow.steps.map((step, index) => (
                            <button key={step.key} type="button" className={`drama-run-trace-step is-${step.state}`} disabled={!workflow.totalEpisodes && step.state !== "blocked"} onClick={() => onStep(step.key)}>
                                <span className="drama-run-trace-step-index" aria-hidden>
                                    {step.state === "done" ? (
                                        <Check className="size-3" />
                                    ) : step.state === "blocked" ? (
                                        <CircleAlert className="size-3" />
                                    ) : step.state === "active" && processing ? (
                                        <Loader2 className="size-3 animate-spin motion-reduce:animate-none" />
                                    ) : (
                                        index + 1
                                    )}
                                </span>
                                <span className="drama-run-trace-step-copy">
                                    <strong>{step.label}</strong>
                                    <small>{step.detail}</small>
                                </span>
                                {step.state === "blocked" || step.state === "active" ? <span className="drama-run-trace-step-state">{step.state === "blocked" ? "待处理" : "当前"}</span> : null}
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
