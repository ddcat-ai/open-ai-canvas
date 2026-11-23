import { useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button } from "antd";
import { AlertCircle, ChevronDown, ChevronRight, ChevronUp, Loader2 } from "lucide-react";

import { listDramaJobs, type DramaJob, type DramaSummary } from "@/services/api/drama";

import { formatCredits } from "../drama-shared";
import { formatDramaJobActivity, formatJobElapsed, formatJobTime, JOB_KIND_LABEL, JobDetailModal, JobStatusIcon } from "./job-detail";
import { dramaKeys } from "./use-studio";

type JobFilter = "all" | "active" | "failed";

export function QueueBar({ projectId, summary, onOpenInbox, onJump }: { projectId: string; summary: DramaSummary; onOpenInbox: () => void; onJump: (job: DramaJob) => void }) {
    const [open, setOpen] = useState(false);
    const [filter, setFilter] = useState<JobFilter>("all");
    const [detailJob, setDetailJob] = useState<DramaJob>();
    const { jobCounts, production } = summary;
    const failedItems = summary.inboxFailureCount;
    const jobsQuery = useQuery({ queryKey: dramaKeys.jobs(projectId), queryFn: ({ signal }) => listDramaJobs(projectId, 120, signal), enabled: open, refetchInterval: open ? 3_000 : false });
    const jobs = useMemo(
        () => (jobsQuery.data?.jobs || []).filter((job) => filter === "all" || (filter === "failed" ? job.status === "failed" || Boolean(job.error && job.status === "queued") : job.status === "running" || job.status === "queued")),
        [filter, jobsQuery.data],
    );
    const hasRunningJob = jobs.some((job) => job.status === "running");
    const [now, setNow] = useState(() => Date.now());
    useEffect(() => {
        if (!hasRunningJob) return;
        const timer = window.setInterval(() => setNow(Date.now()), 1_000);
        return () => window.clearInterval(timer);
    }, [hasRunningJob]);
    const budget = production.budgetMicrocredits;
    const held = production.heldMicrocredits || 0;
    // 预算进度与后端预算判断同一口径：已扣费加未结算订单的冻结额。
    const committed = production.spentMicrocredits + held;
    const usage = budget ? Math.min(1, committed / budget) : 0;
    return (
        <div className="drama-queue">
            <div className="drama-queue-bar">
                <span className={`drama-queue-stat ${(jobCounts.running || 0) > 0 ? "is-run" : ""}`}>
                    {(jobCounts.running || 0) > 0 ? <Loader2 className="size-3.5 animate-spin" /> : <span className="drama-dot opacity-40" />}运行中 <b>{jobCounts.running || 0}</b>
                </span>
                <span className="drama-queue-stat">
                    排队 <b>{jobCounts.queued || 0}</b>
                </span>
                <span className="drama-queue-stat">
                    已完成 <b>{jobCounts.succeeded || 0}</b>
                </span>
                {failedItems ? (
                    <Button size="small" type="text" className="drama-queue-stat is-err" icon={<AlertCircle className="size-3.5" />} onClick={onOpenInbox}>
                        查看失败项 <b>{failedItems}</b>
                    </Button>
                ) : null}
                <span className="drama-queue-budget">
                    {budget ? (
                        <span className="drama-queue-meter">
                            <span className={usage >= 0.9 ? "is-warn" : ""} style={{ width: `${Math.max(usage * 100, committed ? 3 : 0)}%` }} />
                        </span>
                    ) : null}
                    已用 <b>{formatCredits(production.spentMicrocredits)}</b>
                    {held > 0 ? <> · 冻结 {formatCredits(held)}</> : null}
                    {budget ? <> / {formatCredits(budget)} 积分</> : " 积分 · 不限预算"}
                </span>
                <button type="button" className="drama-queue-toggle" aria-expanded={open} onClick={() => setOpen((value) => !value)}>
                    {open ? <ChevronDown className="size-3.5" /> : <ChevronUp className="size-3.5" />}
                    {open ? "收起队列" : "展开队列"}
                </button>
            </div>
            {open ? (
                <div className="drama-queue-panel">
                    <div className="drama-queue-filters" role="tablist" aria-label="队列筛选">
                        {(
                            [
                                ["all", "全部"],
                                ["active", "进行中"],
                                ["failed", "失败"],
                            ] as const
                        ).map(([key, label]) => (
                            <button key={key} type="button" role="tab" className="drama-filter" aria-pressed={filter === key} aria-selected={filter === key} onClick={() => setFilter(key)}>
                                {label}
                            </button>
                        ))}
                        <span className="ml-auto drama-queue-hint">点击任一行查看请求详情</span>
                    </div>
                    <div className="drama-queue-list thin-scrollbar" role="list">
                        {jobs.map((job) => (
                            <button key={job.id} type="button" role="listitem" className={`drama-job is-${job.status}`} onClick={() => setDetailJob(job)}>
                                <JobStatusIcon status={job.status} />
                                <span className="drama-job-kind">{JOB_KIND_LABEL[job.kind]}</span>
                                <span className="drama-job-label" title={job.providerStage ? `${job.label} · ${job.providerStage}` : job.label}>
                                    {job.label}
                                    {job.status === "running" ? <span className="drama-job-progress"> · {formatDramaJobActivity(job)}</span> : null}
                                </span>
                                {job.error && (job.status === "failed" || job.status === "queued") ? (
                                    <span className="drama-job-error" title={job.error}>
                                        {job.error}
                                    </span>
                                ) : (
                                    <span className="drama-job-error is-wait" title={job.status === "queued" ? job.wait : undefined}>
                                        {job.status === "queued" ? job.wait || "" : ""}
                                    </span>
                                )}
                                <span className="drama-job-time">{job.status === "running" ? formatJobElapsed(job.startedAt, undefined, now) : formatJobTime(job.finishedAt || job.startedAt || job.createdAt)}</span>
                                <span className="drama-job-cost">{job.costMicrocredits ? `${formatCredits(job.costMicrocredits)} 积分` : ""}</span>
                                <ChevronRight className="drama-job-chevron size-3.5" />
                            </button>
                        ))}
                        {jobsQuery.isLoading ? (
                            <div className="drama-queue-empty">正在读取队列…</div>
                        ) : !jobs.length ? (
                            <div className="drama-queue-empty">{filter === "failed" ? "没有失败的工作" : filter === "active" ? "没有进行中的工作" : "还没有调度记录"}</div>
                        ) : null}
                    </div>
                </div>
            ) : null}
            <JobDetailModal projectId={projectId} job={detailJob} onClose={() => setDetailJob(undefined)} onLocate={onJump} />
        </div>
    );
}
