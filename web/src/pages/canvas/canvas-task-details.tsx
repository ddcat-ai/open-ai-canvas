import { useEffect, useId, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button } from "antd";
import { AlertCircle, CheckCircle2, ChevronDown, ClipboardList, Clock3, Copy, XCircle } from "lucide-react";

import { AppModal } from "@/components/ui/product/app-modal";
import { useTaskElapsed } from "@/hooks/use-task-elapsed";
import { producedModelLabel } from "@/lib/canvas/produced-model";
import { canvasBillingInfo, canvasLogRows, canvasTaskTime, canvasTaskTiming, supportLogText } from "@/lib/canvas/canvas-task-details";
import { generationErrorMessage } from "@/lib/generation-error";
import { canCancelGenerationTask, formatTaskKind, generationTaskPhase, generationTaskShowsProgress, generationTaskStageLabel, generationTaskStatusLabel, operationLabelByValue } from "@/lib/generation-task-display";
import { getActiveUserScope } from "@/lib/user-scope";
import { listGenerationTasks, listTaskLogs, queryGenerationTask, subscribeGenerationTasks, type GenerationTask } from "@/services/api/task-center";
import { useEffectiveConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import { canvasWorkspaceTasksKey } from "./use-canvas-workspace-tasks";
import "./canvas-task-details.css";

export function canvasTaskDetailKey(id: string) {
    return ["canvas-task-detail", getActiveUserScope(), id] as const;
}

type Props = { initialTask: GenerationTask; onCancel?: (task: GenerationTask) => void; onClose: () => void };

export function CanvasTaskDetails({ initialTask, onCancel, onClose }: Props) {
    const { message } = App.useApp();
    const config = useEffectiveConfig();
    const userId = useUserStore((s) => s.user?.id);
    const creditsEnabled = useUserStore((s) => s.features.creditsEnabled);
    const queryClient = useQueryClient();
    const id = initialTask.id;
    const detail = useQuery({ queryKey: canvasTaskDetailKey(id), queryFn: ({ signal }) => queryGenerationTask(id, { signal }), gcTime: 0, retry: false });
    const task = detail.data ?? initialTask;
    const active = task.status === "queued" || task.status === "running";
    const follow = active && !!detail.data;
    useEffect(() => {
        if (!follow) return;
        const key = canvasTaskDetailKey(id);
        return subscribeGenerationTasks([id], (next) => {
            queryClient.setQueryData<GenerationTask>(key, (prev) => (prev && Date.parse(prev.updatedAt) > Date.parse(next.updatedAt) ? prev : next));
        });
    }, [follow, id, queryClient]);

    // 有关联订单但详情未附金额时，向同一画布的任务摘要核对。缺失金额不能按零扣款展示。
    const projectId = task.projectId || "";
    const needsBilling = !!(creditsEnabled && task.billingOrderId && !task.billing && projectId && userId);
    const summary = useQuery({
        queryKey: canvasWorkspaceTasksKey(userId, projectId),
        queryFn: ({ signal }) => listGenerationTasks(30, { projectId }, undefined, signal),
        enabled: needsBilling,
        select: (tasks) => tasks.find((item) => item.id === id && item.updatedAt === task.updatedAt)?.billing,
        retry: false,
    });
    const billing = task.billing ?? (needsBilling ? summary.data : undefined);
    const billingInfo = creditsEnabled ? canvasBillingInfo(billing, detail.isPending || (needsBilling && summary.isPending), detail.isError || !!task.billingOrderId) : undefined;
    const logRegion = useId();
    const [expanded, setExpanded] = useState<boolean>();
    const open = expanded ?? task.status === "failed";
    const logs = useQuery({
        queryKey: [...canvasTaskDetailKey(id), "logs", task.status],
        queryFn: ({ signal }) => listTaskLogs(id, { signal }),
        enabled: open,
        gcTime: 0,
        retry: false,
    });

    const status = generationTaskStatusLabel(task);
    const saving = task.status === "failed" && (task.canRecoverMedia || generationTaskPhase(task) === "saving");
    const title = saving ? "作品保存未完成" : status === "失败" ? "生成失败" : status;
    const warning = saving || task.stage === "submission_unknown";
    const StatusIcon = warning ? AlertCircle : task.status === "succeeded" ? CheckCircle2 : task.status === "failed" ? XCircle : Clock3;
    const stage = generationTaskStageLabel(task);
    const progress = active && generationTaskShowsProgress(task) ? `进度 ${Math.min(100, Math.round(task.progress!))}%` : "";
    let description = active || task.stage === "submission_unknown" ? [stage !== status && stage, progress].filter(Boolean).join(" · ") : "";
    if (saving) {
        const reason = task.mediaStage === "download" ? "作品已生成，但下载失败。" : "作品已生成，但未能存入素材库。";
        description = task.canRecoverMedia ? `${reason}可在节点上选择「重新保存」，无需再次生成。` : reason;
    } else if (task.status === "failed" && task.error && !warning) description = generationErrorMessage(task.error);
    const kind = operationLabelByValue.get(task.operation || "") || formatTaskKind(task);
    const identity = [kind, producedModelLabel(config, task.model)].filter(Boolean).join(" · ");

    const copy = async (text: string, label: string) => {
        try {
            await navigator.clipboard.writeText(text);
            void message.success(`${label}已复制`);
        } catch {
            void message.error("复制失败，可选中文字手动复制");
        }
    };

    return (
        <AppModal
            open
            centered
            width="min(720px, calc(100vw - 32px))"
            footer={null}
            onCancel={onClose}
            title={
                <span className="canvas-task-details-title" data-tone={warning ? "warning" : task.status}>
                    <StatusIcon aria-hidden />
                    {title}
                    <small title={identity}>{identity}</small>
                </span>
            }
        >
            <div className="canvas-task-details" data-canvas-no-zoom data-canvas-wheel-scroll>
                {description && <p className="canvas-task-description">{description}</p>}
                {detail.isError && (
                    <div className="canvas-task-notice" role="alert">
                        任务详情同步失败，当前显示节点记录。
                        <Button type="link" size="small" onClick={() => void detail.refetch()}>
                            重试
                        </Button>
                    </div>
                )}
                <TaskFacts task={task} billing={billingInfo} />
                <div className="canvas-task-id-row">
                    <span>任务 ID</span>
                    <code>{id}</code>
                    <Button type="text" aria-label="复制任务 ID" icon={<Copy aria-hidden />} onClick={() => void copy(id, "任务 ID ")}>
                        复制
                    </Button>
                </div>
                <div className="canvas-task-log-header">
                    <button type="button" aria-expanded={open} aria-controls={logRegion} onClick={() => setExpanded(!open)}>
                        任务日志
                        <ChevronDown aria-hidden />
                    </button>
                    {open && !!logs.data?.length && (
                        <Button type="text" icon={<ClipboardList aria-hidden />} onClick={() => void copy(supportLogText(task, title, billingInfo, logs.data!), "日志和任务 ID ")}>
                            复制日志和 ID
                        </Button>
                    )}
                </div>
                <div id={logRegion} hidden={!open}>
                    {open &&
                        (logs.isError ? (
                            <div className="canvas-task-notice" role="alert">
                                日志加载失败
                                <Button type="link" size="small" onClick={() => void logs.refetch()}>
                                    重试
                                </Button>
                            </div>
                        ) : logs.data?.length ? (
                            <ol className="canvas-task-log-list" aria-label="任务日志" tabIndex={0} data-canvas-wheel-scroll>
                                {canvasLogRows(logs.data, task.createdAt).map((row) => (
                                    <li key={row.id} data-level={row.level}>
                                        <time dateTime={row.createdAt}>{row.time}</time>
                                        <span className="canvas-task-log-level">{{ info: "进度", warn: "提醒", error: "异常" }[row.level]}</span>
                                        <span>{row.message}</span>
                                    </li>
                                ))}
                            </ol>
                        ) : (
                            <div className="canvas-task-notice" role="status">
                                {logs.isPending ? "正在加载日志…" : "暂无任务日志"}
                            </div>
                        ))}
                </div>
                {onCancel && detail.data && !detail.isError && canCancelGenerationTask(task) && (
                    <div className="canvas-task-cancel">
                        <Button danger onClick={() => onCancel(task)}>
                            取消任务
                        </Button>
                    </div>
                )}
            </div>
        </AppModal>
    );
}

function TaskFacts({ task, billing }: { task: GenerationTask; billing?: ReturnType<typeof canvasBillingInfo> }) {
    const timing = canvasTaskTiming(task);
    const elapsed = useTaskElapsed(timing.from, timing.until);
    return (
        <dl className="canvas-task-facts">
            <div>
                <dt>触发时间</dt>
                <dd>{canvasTaskTime(task.createdAt)}</dd>
                <dd>{timing.started ? `开始执行 ${timing.started}` : task.status === "queued" ? "等待执行" : ""}</dd>
            </div>
            <div>
                <dt>{timing.label}</dt>
                <dd>{timing.from ? elapsed : "—"}</dd>
                <dd>{timing.ended ? `结束时间 ${timing.ended}` : ""}</dd>
            </div>
            {billing && (
                <div>
                    <dt>实际扣款</dt>
                    <dd>{billing.amount}</dd>
                    <dd>{billing.note}</dd>
                </div>
            )}
        </dl>
    );
}
