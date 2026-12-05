import { useEffect, useRef, useState } from "react";
import { App, Button, Modal, Spin } from "antd";
import { CheckCircle2, Eye, Heart, Layers, Loader2, LockKeyhole, Sparkles, X } from "lucide-react";
import { useNavigate } from "react-router";

import { ReadOnlyCanvasStage } from "@/components/canvas/read-only-canvas-stage";
import { useAuthEntry } from "@/hooks/use-auth-entry";
import { workspacePath } from "@/lib/workspace-routes";
import { cloneDiscoverCanvas, getAdminDiscoverCanvas, getDiscoverCloneStatus, getPublicDiscoverCanvas, toggleDiscoverCanvasLike, type DiscoverCanvasItem, type DiscoverCloneStatus, type PublicDiscoverCanvasDetail } from "@/services/api/discover";
import { loadAssetsForUse, refreshCanvasAfterAgent } from "@/services/user-data-sync";
import { useUserStore } from "@/stores/use-user-store";

type DiscoverPreviewModalProps = {
    item: DiscoverCanvasItem | null;
    open: boolean;
    adminMode?: boolean;
    onClose: () => void;
    onItemUpdated?: (next: DiscoverCanvasItem) => void;
};

function formatBytes(bytes: number) {
    if (!bytes || bytes <= 0) return "0 KB";
    if (bytes >= 1 << 30) return `${(bytes / (1 << 30)).toFixed(1)} GB`;
    if (bytes >= 1 << 20) return `${(bytes / (1 << 20)).toFixed(1)} MB`;
    return `${Math.max(1, Math.round(bytes / 1024))} KB`;
}

export function DiscoverPreviewModal({ item, open, adminMode = false, onClose, onItemUpdated }: DiscoverPreviewModalProps) {
    const { message } = App.useApp();
    const navigate = useNavigate();
    const { openAuth } = useAuthEntry();

    const [detail, setDetail] = useState<PublicDiscoverCanvasDetail | null>(null);
    const [loading, setLoading] = useState(false);
    const [loadError, setLoadError] = useState("");
    const [liking, setLiking] = useState(false);
    const [cloneJob, setCloneJob] = useState<DiscoverCloneStatus | null>(null);
    const [cloning, setCloning] = useState(false);
    const pollTimerRef = useRef<number | null>(null);
    const activeRef = useRef(true);

    const stopPolling = () => {
        if (pollTimerRef.current !== null) {
            window.clearInterval(pollTimerRef.current);
            pollTimerRef.current = null;
        }
    };

    useEffect(() => {
        activeRef.current = true;
        return () => {
            activeRef.current = false;
            stopPolling();
        };
    }, []);

    useEffect(() => {
        stopPolling();
        setCloneJob(null);
        setCloning(false);
        if (!open || !item) {
            setDetail(null);
            setLoadError("");
            return;
        }
        const controller = new AbortController();
        setLoading(true);
        setLoadError("");
        const fetchDetail = adminMode ? getAdminDiscoverCanvas(item.id, controller.signal) : getPublicDiscoverCanvas(item.id, controller.signal);
        fetchDetail
            .then((result) => {
                if (!activeRef.current) return;
                setDetail(result);
                onItemUpdated?.(result.item);
            })
            .catch((error) => {
                if (controller.signal.aborted || !activeRef.current) return;
                setLoadError(error instanceof Error ? error.message : "读取画布预览失败");
            })
            .finally(() => {
                if (!controller.signal.aborted && activeRef.current) {
                    setLoading(false);
                }
            });
        return () => {
            controller.abort();
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [open, item?.id, adminMode]);

    const currentItem = detail?.item || item;

    const handleLike = async () => {
        if (!currentItem || liking || adminMode) return;
        if (!useUserStore.getState().user) {
            openAuth({ preferDialog: true });
            return;
        }
        setLiking(true);
        try {
            const result = await toggleDiscoverCanvasLike(currentItem.id);
            const nextItem: DiscoverCanvasItem = { ...currentItem, liked: result.liked, likeCount: result.likeCount };
            setDetail((prev) => (prev ? { ...prev, item: nextItem } : prev));
            onItemUpdated?.(nextItem);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "点赞失败");
        } finally {
            setLiking(false);
        }
    };

    const finishCloneSuccess = async (job: DiscoverCloneStatus) => {
        stopPolling();
        if (!activeRef.current || !job.newCanvasId) return;
        const canvasId = job.newCanvasId;
        try {
            await refreshCanvasAfterAgent(canvasId, "sync");
            if (job.copiedAssetIds?.length) {
                await loadAssetsForUse(job.copiedAssetIds, { refresh: true });
            }
        } catch {
            // 画布已创建成功，前端缓存同步失败时由目标画布页打开时补拉
        }
        if (!activeRef.current) return;
        if (currentItem) {
            const nextItem: DiscoverCanvasItem = { ...currentItem, cloneCount: currentItem.cloneCount + 1 };
            setDetail((prev) => (prev ? { ...prev, item: nextItem } : prev));
            onItemUpdated?.(nextItem);
        }
        setCloning(false);
        setCloneJob(null);
        message.success(job.copiedAssetCount > 0 ? `已复刻画布与 ${job.copiedAssetCount} 份素材到你的账号` : "已复刻画布到你的账号");
        onClose();
        navigate(workspacePath(`/canvas/${encodeURIComponent(canvasId)}`));
    };

    const handleClone = async () => {
        if (!currentItem || cloning) return;
        if (!useUserStore.getState().user) {
            openAuth({ preferDialog: true });
            return;
        }
        setCloning(true);
        try {
            const { clone } = await cloneDiscoverCanvas(currentItem.id);
            if (!activeRef.current) return;
            setCloneJob(clone);
            if (clone.status === "succeeded") {
                await finishCloneSuccess(clone);
                return;
            }
            if (clone.status === "failed") {
                setCloning(false);
                message.error(clone.error || "复刻画布失败");
                return;
            }
            stopPolling();
            pollTimerRef.current = window.setInterval(() => {
                void getDiscoverCloneStatus(clone.cloneId)
                    .then(async ({ clone: latest }) => {
                        if (!activeRef.current) return;
                        setCloneJob(latest);
                        if (latest.status === "succeeded") {
                            await finishCloneSuccess(latest);
                        } else if (latest.status === "failed") {
                            stopPolling();
                            setCloning(false);
                            message.error(latest.error || "复刻画布失败");
                        }
                    })
                    .catch((error) => {
                        stopPolling();
                        if (!activeRef.current) return;
                        setCloning(false);
                        message.error(error instanceof Error ? error.message : "查询复刻进度失败");
                    });
            }, 800);
        } catch (error) {
            if (!activeRef.current) return;
            setCloning(false);
            setCloneJob(null);
            message.error(error instanceof Error ? error.message : "创建同款画布失败");
        }
    };

    return (
        <Modal
            open={open}
            onCancel={() => {
                if (cloning) {
                    stopPolling();
                    setCloning(false);
                }
                onClose();
            }}
            footer={null}
            closable={false}
            centered
            width="min(1260px, 94vw)"
            destroyOnHidden
            styles={{ body: { padding: 0, overflow: "hidden", borderRadius: 16 } }}
        >
            <div className="discover-preview-modal">
                <header className="discover-preview-header">
                    <div className="discover-preview-title-group">
                        {currentItem?.category ? <span className="discover-preview-category">{currentItem.category}</span> : null}
                        <h3 title={currentItem?.title}>{currentItem?.title || "画布预览"}</h3>
                        <span className="discover-preview-readonly-pill">
                            <LockKeyhole className="size-3" aria-hidden="true" />
                            只读预览
                        </span>
                    </div>
                    <div className="discover-preview-actions">
                        {currentItem ? (
                            <span className="discover-preview-stat" title="节点与素材统计">
                                <Layers className="size-3.5" aria-hidden="true" />
                                {currentItem.nodeCount} 节点 · {currentItem.assetCount} 素材 ({formatBytes(currentItem.totalBytes)})
                            </span>
                        ) : null}
                        {currentItem ? (
                            <span className="discover-preview-stat" title="浏览次数">
                                <Eye className="size-3.5" aria-hidden="true" />
                                {currentItem.viewCount}
                            </span>
                        ) : null}
                        {!adminMode && currentItem ? (
                            <Button size="small" loading={liking} icon={<Heart className={`size-3.5 ${currentItem.liked ? "fill-current text-rose-500" : ""}`} />} onClick={() => void handleLike()}>
                                {currentItem.likeCount}
                            </Button>
                        ) : null}
                        {currentItem && currentItem.status === "published" ? (
                            <Button type="primary" icon={<Sparkles className="size-4" />} loading={cloning} onClick={() => void handleClone()}>
                                {cloning ? "正在准备画布…" : "一键同款"}
                            </Button>
                        ) : null}
                        <Button type="text" icon={<X className="size-4" />} aria-label="关闭画布预览" onClick={onClose} />
                    </div>
                </header>

                {currentItem?.description ? <p className="discover-preview-desc">{currentItem.description}</p> : null}

                <div className="discover-preview-stage">
                    {loading ? (
                        <div className="discover-preview-center">
                            <Spin size="large" />
                            <span>正在打开画布预览…</span>
                        </div>
                    ) : loadError ? (
                        <div className="discover-preview-center">
                            <p className="text-sm text-rose-500">{loadError}</p>
                        </div>
                    ) : detail?.project ? (
                        <ReadOnlyCanvasStage project={detail.project} autoFit allowTempNodes={false} readOnlyMessage="预览画布不可直接编辑，点击右上角「一键同款」可深拷贝到你的账号。" footerHint={<span>可拖拽画布或点击节点查看提示词与脚本内容</span>} />
                    ) : null}

                    {cloning && cloneJob
                        ? (() => {
                              const isDone = cloneJob.status === "succeeded";
                              const percent = isDone ? 100 : Math.min(99, Math.max(5, Math.round(cloneJob.progress || 10)));
                              const stageText = cloneJob.stage || (cloneJob.copiedAssetCount > 0 ? `正在深拷贝画布与 ${cloneJob.copiedAssetCount} 份素材到你的空间…` : "正在深拷贝画布与素材到你的空间…");
                              return (
                                  <div className="discover-clone-overlay" role="status" aria-live="polite">
                                      <div className="discover-clone-card">
                                          <div className="discover-clone-card-head">
                                              <span className={`discover-clone-icon ${isDone ? "is-done" : ""}`} aria-hidden="true">
                                                  {isDone ? <CheckCircle2 className="size-4" /> : <Loader2 className="size-4 animate-spin" />}
                                              </span>
                                              <strong className="discover-clone-title">{isDone ? "复刻完成，正在进入画布…" : "正在复刻同款画布"}</strong>
                                              <span className="discover-clone-percent">{percent}%</span>
                                          </div>
                                          <div className="discover-clone-progress-track" aria-hidden="true">
                                              <div className={`discover-clone-progress-bar ${isDone ? "is-done" : ""}`} style={{ width: `${percent}%` }} />
                                          </div>
                                          <p className="discover-clone-stage">
                                              {stageText}
                                              {!isDone && cloneJob.copiedAssetCount > 0 ? `（已处理 ${cloneJob.copiedAssetCount} 份素材）` : ""}
                                          </p>
                                          {!isDone ? (
                                              <div className="discover-clone-footer">
                                                  <Button
                                                      size="small"
                                                      onClick={() => {
                                                          stopPolling();
                                                          setCloning(false);
                                                          onClose();
                                                      }}
                                                  >
                                                      后台继续
                                                  </Button>
                                              </div>
                                          ) : null}
                                      </div>
                                  </div>
                              );
                          })()
                        : null}
                </div>
            </div>
        </Modal>
    );
}
