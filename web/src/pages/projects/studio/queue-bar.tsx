import { useMemo, useState, useSyncExternalStore } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button } from "antd";
import { AlertCircle, ChevronDown, ChevronRight, ChevronUp, Loader2 } from "lucide-react";

import { dramaKeys } from "@/lib/canvas/canvas-short-drama-contract";
import { subscribeTaskTicker, taskTickerSnapshot } from "@/lib/canvas/task-ticker";
import { cancelDramaJob, listDramaJobs, type DramaJob, type DramaSummary } from "@/services/api/drama";

import { formatCredits } from "../drama-shared";
import { formatDramaJobActivity, formatJobElapsed, formatJobTime, JOB_KIND_LABEL, JobDetailModal, JobStatusIcon } from "./job-detail";

type JobFilter = "all" | "active" | "failed";

export function QueueBar({ projectId, summary, onOpenInbox, onJump }: { projectId: string; summary: DramaSummary; onOpenInbox: () => void; onJump: (job: DramaJob) => void }) {
    const { message, modal } = App.useApp();
    const queryClient = useQueryClient();
    const [open, setOpen] = useState(false);
    const [filter, setFilter] = useState<JobFilter>("all");
    const [detailJob, setDetailJob] = useState<DramaJob>();
    const { jobCounts, production } = summary;
    const failedItems = summary.inboxFailureCount;
    const jobsKey = dramaKeys.jobs(projectId);
    const jobsQuery = useQuery({
        queryKey: jobsKey,
        queryFn: ({ signal }) => listDramaJobs(projectId, 120, signal),
        enabled: open,
        refetchInterval: ({ state: { data } }) => {
            if (!open) return false;
            if (jobCounts.running || data?.jobs.some((job) => job.status === "running") || (jobCounts.queued && production.status === "running")) return 3_000;
            return jobCounts.queued || data?.jobs.some((job) => job.status === "queued") ? 12_000 : false;
        },
    });
    const jobs = useMemo(
        () => (jobsQuery.data?.jobs || []).filter((job) => filter === "all" || (filter === "failed" ? job.status === "failed" || Boolean(job.error && job.status === "queued") : job.status === "running" || job.status === "queued")),
        [filter, jobsQuery.data],
    );
    const cancel = useMutation({
        mutationFn: (job: DramaJob) => cancelDramaJob(projectId, job.id),
        onSuccess: (updated) => {
            queryClient.setQueryData<{ jobs: DramaJob[] }>(jobsKey, (data) => data && { jobs: data.jobs.map((job) => (job.id === updated.id ? updated : job)) });
            if (updated.taskId) window.dispatchEvent(new CustomEvent("wallet:updated"));
            message.success("已撤出队列");
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "撤出队列失败"),
        onSettled: (_, __, job) => {
            void queryClient.invalidateQueries({ queryKey: jobsKey });
            void queryClient.invalidateQueries({ queryKey: dramaKeys.summary(projectId) });
            void queryClient.invalidateQueries({ queryKey: ["drama", projectId, "job", job.id] });
            if (job.episodeId) void queryClient.invalidateQueries({ queryKey: dramaKeys.episode(projectId, job.episodeId) });
            if (job.kind === "cast_image") void queryClient.invalidateQueries({ queryKey: dramaKeys.cast(projectId) });
        },
    });
    const confirmCancel = (job: DramaJob) =>
        modal.confirm({
            title: "撤出这项任务？",
            content: job.label,
            okText: "撤出队列",
            cancelText: "返回",
            okButtonProps: { danger: true },
            centered: true,
            onOk: () => cancel.mutateAsync(job),
        });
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
                        {jobs.map((job) => {
                            const status = job.cancelable ? "queued" : job.status;
                            const wait = status === "queued" ? job.wait || job.taskStage : undefined;
                            return (
                                <div key={job.id} role="listitem" className="drama-job-row">
                                    <button type="button" className={`drama-job is-${status}`} onClick={() => setDetailJob(job)}>
                                        <JobStatusIcon status={status} />
                                        <span className="drama-job-kind">{JOB_KIND_LABEL[job.kind]}</span>
                                        <span className="drama-job-label" title={job.providerStage ? `${job.label} · ${job.providerStage}` : job.label}>
                                            {job.label}
                                            {!!job.autoRetry && (
                                                <span className="drama-job-progress">
                                                    {" "}
                                                    · 自动重试 {job.autoRetry}/{job.retryLimit}
                                                    {job.status === "failed" ? " · 待处理" : job.nextRetryAt && status === "queued" ? ` · ${new Date(job.nextRetryAt).toLocaleTimeString()} 后可提交` : ""}
                                                </span>
                                            )}
                                            {status === "running" ? <span className="drama-job-progress"> · {formatDramaJobActivity(job)}</span> : null}
                                        </span>
                                        {job.error && (status === "failed" || status === "queued") ? (
                                            <span className="drama-job-error" title={job.error}>
                                                {job.error}
                                            </span>
                                        ) : (
                                            <span className="drama-job-error is-wait" title={wait}>
                                                {wait}
                                            </span>
                                        )}
                                        {status === "running" && job.startedAt ? <RunningJobTime startedAt={job.startedAt} /> : <span className="drama-job-time">{formatJobTime(job.finishedAt || job.createdAt)}</span>}
                                        <span className="drama-job-cost">{job.costMicrocredits ? `${formatCredits(job.costMicrocredits)} 积分` : ""}</span>
                                        <ChevronRight className="drama-job-chevron size-3.5" />
                                    </button>
                                    {job.cancelable ? (
                                        <Button size="small" type="text" className="drama-job-cancel" onClick={() => confirmCancel(job)}>
                                            撤出队列
                                        </Button>
                                    ) : null}
                                </div>
                            );
                        })}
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

function RunningJobTime({ startedAt }: { startedAt: string }) {
    const now = useSyncExternalStore(subscribeTaskTicker, taskTickerSnapshot, taskTickerSnapshot);
    return <span className="drama-job-time">{formatJobElapsed(startedAt, undefined, now)}</span>;
}
