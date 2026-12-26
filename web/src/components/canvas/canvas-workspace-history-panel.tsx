import { History, RefreshCw } from "lucide-react";
import { App, Button } from "antd";
import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { WorkspaceState } from "@/components/layout/workspace-state";
import { currentLocale } from "@/i18n";
import { recoveredVideoPayload, unlinkedCanvasVideos } from "@/lib/canvas/canvas-video-recovery";
import { resourceFileUrl } from "@/services/api/resources";
import { getGenerationOutputAsset, type GenerationTask } from "@/services/api/task-center";
import type { CanvasNodeData } from "@/types/canvas";
import type { InsertAssetPayload } from "./asset-picker-modal";
import { TaskListItem } from "./canvas-workspace-task-list-item";

type Props = {
    projectId: string;
    nodes: CanvasNodeData[];
    tasks: GenerationTask[];
    recoveryVideos?: ReadonlyMap<string, string>;
    onToggleVideos: () => void;
    hasMore: boolean;
    onLoadMore: () => void;
    refreshFailed: boolean;
    refreshing?: boolean;
    onRefresh?: () => void;
    onCancelTask?: (task: GenerationTask) => void;
    onInsertAssets: (payloads: InsertAssetPayload[]) => Promise<CanvasNodeData[]>;
    onFocus: (id: string) => void;
};

export function CanvasWorkspaceHistoryPanel({ projectId, nodes, tasks, recoveryVideos, onToggleVideos, hasMore, onLoadMore, refreshFailed, refreshing, onRefresh, onCancelTask, onInsertAssets, onFocus }: Props) {
    const { t } = useTranslation();
    const { message } = App.useApp();
    const [restoring, setRestoring] = useState("");
    const request = useRef<AbortController | null>(null);
    const videosOnly = recoveryVideos !== undefined;
    const videos = useMemo(() => recoveryVideos ?? unlinkedCanvasVideos(projectId, nodes, tasks), [projectId, nodes, tasks, recoveryVideos]);
    const latest = useRef(videos);
    latest.current = videos;
    const visible = videosOnly ? tasks.filter((task) => videos.has(task.id)) : tasks;
    useEffect(() => () => request.current?.abort(), []);

    const restore = async (task: GenerationTask, resourceId: string) => {
        if (request.current) return;
        const controller = new AbortController();
        request.current = controller;
        setRestoring(task.id);
        try {
            const asset = await getGenerationOutputAsset(task.id, resourceId, controller.signal);
            if (controller.signal.aborted || latest.current.get(task.id) !== resourceId) return;
            const payload = recoveredVideoPayload(asset, resourceId);
            if (!payload) throw new Error(t("canvasPage.taskRecovery.noOutput"));
            const [created] = await onInsertAssets([payload]);
            // 避让已有节点后，新视频可能落在视口外。按插入后的 ID 定位到实际位置。
            if (created && !controller.signal.aborted) onFocus(created.id);
        } catch (error) {
            if (!controller.signal.aborted) message.error(error instanceof Error ? error.message : t("canvasPage.taskRecovery.recoveryUnavailable"));
        } finally {
            request.current = null;
            if (!controller.signal.aborted) setRestoring("");
        }
    };
    return (
        <>
            <header className="flex h-12 shrink-0 items-center gap-2 border-b border-border px-2">
                <History className="size-3.5 shrink-0" />
                <span className="truncate text-xs font-semibold">{t("canvasC.workspaceHistory.title")}</span>
                <span className="tabular-nums text-foreground/50">{visible.length.toLocaleString(currentLocale())}</span>
                <span className="ml-auto">
                    <button type="button" className="icon-btn tip-down" data-tip={t("common.refresh")} aria-label={t("common.refresh")} onClick={onRefresh}>
                        <RefreshCw className={`size-3.5 ${refreshing ? "animate-spin" : ""}`} />
                    </button>
                </span>
            </header>

            <div className="flex shrink-0 items-center gap-2 px-2 pt-2">
                <Button size="small" aria-pressed={videosOnly} type={videosOnly ? "primary" : "default"} onClick={onToggleVideos}>
                    {t("canvasC.workspaceHistory.unlinkedVideos")}
                    {videosOnly ? ` · ${videos.size}` : ""}
                </Button>
            </div>
            <div className="thin-scrollbar min-h-0 flex-1 overflow-y-auto overscroll-contain py-1">
                {visible.length ? (
                    <div className="space-y-0.5">
                        {visible.map((task) => {
                            const id = videos.get(task.id);
                            return (
                                <div key={task.id}>
                                    <TaskListItem task={task} onCancelTask={onCancelTask} videoUrl={id ? resourceFileUrl(id) : undefined} />
                                    {id ? (
                                        <div className="flex items-center justify-between gap-1 px-2 pb-2">
                                            <time className="text-xs text-muted-foreground" dateTime={task.createdAt}>
                                                {new Date(task.createdAt).toLocaleString(currentLocale(), { dateStyle: "short", timeStyle: "short" })}
                                            </time>
                                            <Button size="small" loading={restoring === task.id} disabled={Boolean(restoring)} onClick={() => void restore(task, id)}>
                                                {t("canvasC.workspaceHistory.restoreVideo")}
                                            </Button>
                                        </div>
                                    ) : null}
                                </div>
                            );
                        })}
                    </div>
                ) : (
                    <WorkspaceState icon="canvas" compact title={t(videosOnly ? "canvasC.workspaceHistory.noUnlinked" : "canvasC.workspaceHistory.emptyTitle")} />
                )}
                {refreshFailed ? (
                    <p role="alert" className="px-2 text-xs text-status-error">
                        {t("library.tasks.page.loadFailed")}
                    </p>
                ) : null}
                {hasMore ? (
                    <div className="flex justify-center p-2">
                        <Button size="small" loading={refreshing} onClick={onLoadMore}>
                            {t("canvasC.workspaceHistory.older")}
                        </Button>
                    </div>
                ) : null}
            </div>
        </>
    );
}
