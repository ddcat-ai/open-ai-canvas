import { Input } from "antd";
import { ChevronLeft, ChevronRight, CircleAlert, ImageOff, LoaderCircle, Play, RefreshCw, Search, SquarePen, Star, Trash2 } from "lucide-react";
import { useState } from "react";

import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { RelativeTime } from "@/components/ui/product/relative-time";
import { cn } from "@/lib/utils";
import type { WorkbenchKind } from "@/services/api/workbench";

import { galleryBatchMatches, useOnceVisible, type GalleryBatch, type GalleryFilter } from "./workbench-gallery";

function QueueThumbnail({ batch, onVisible }: { batch: GalleryBatch; onVisible?: (key: string) => void }) {
    const [visible, setVisible] = useState(false);
    const [failed, setFailed] = useState(false);
    const cover = batch.outputs[0];
    const loading = !cover && batch.tiles.some((tile) => tile.type === "loading");
    const ref = useOnceVisible<HTMLSpanElement>(() => {
        setVisible(true);
        if (loading) onVisible?.(batch.key);
    });
    const imageUrl = cover?.thumbUrl || (cover?.kind === "image" ? cover.url : "");
    return (
        <span ref={ref} className="wb-queue-thumb">
            {imageUrl && !failed ? (
                <img src={imageUrl} alt="" loading="lazy" onError={() => setFailed(true)} />
            ) : cover?.kind === "video" && visible ? (
                <video src={cover.url} muted playsInline preload="metadata" />
            ) : loading || batch.submitting || batch.counts.active ? (
                <LoaderCircle className="wb-spin" />
            ) : batch.counts.failed || batch.resumable ? (
                <CircleAlert />
            ) : (
                <ImageOff />
            )}
        </span>
    );
}

function queueStatus(batch: GalleryBatch) {
    const running = batch.tasks.find((task) => task.status === "running");
    if (running) return running.progress ? `生成中 ${Math.round(running.progress)}%` : "生成中";
    if (batch.tasks.some((task) => task.status === "queued")) return "排队中";
    if (batch.submitting) return "提交中";
    if (batch.tasks.length && batch.tasks.every((task) => task.status === "cancelled")) return "已取消";
    if (batch.counts.failed || batch.resumable) return batch.outputs.length ? "部分完成" : "未完成";
    if (batch.outputs.length) return "已完成";
    return batch.tiles.some((tile) => tile.type === "loading") ? "读取中" : "预览不可用";
}

export function WorkbenchQueue({
    kind,
    batches,
    loading,
    collapsed,
    onToggleCollapse,
    selectedBatchKey,
    onSelectBatch,
    filter,
    onFilterChange,
    query,
    onQueryChange,
    onRefresh,
    favoriteKeys,
    onToggleFavorite,
    onDeleteBatch,
    onReuse,
    onVisible,
    hasActiveToolOrDraft,
    draftTitle,
    historyCapped,
}: {
    kind: WorkbenchKind;
    batches: GalleryBatch[];
    loading: boolean;
    collapsed: boolean;
    onToggleCollapse: () => void;
    selectedBatchKey: string | null;
    onSelectBatch: (batchKey: string | null) => void;
    filter: GalleryFilter;
    onFilterChange: (filter: GalleryFilter) => void;
    query: string;
    onQueryChange: (query: string) => void;
    onRefresh: () => void;
    favoriteKeys: ReadonlySet<string>;
    onToggleFavorite: (batchKey: string) => void;
    onDeleteBatch: (batch: GalleryBatch, title: string) => void;
    onReuse?: (batch: GalleryBatch) => void;
    onVisible?: (batchKey: string) => void;
    hasActiveToolOrDraft: boolean;
    draftTitle: string;
    historyCapped: boolean;
}) {
    const [searchOpen, setSearchOpen] = useState(false);
    const video = kind === "video";
    const queueTitle = "任务队列";
    const searchVisible = searchOpen || Boolean(query);

    let queuedCount = 0;
    let runningCount = 0;
    for (const batch of batches) {
        if (batch.submitting && !batch.tasks.length) runningCount += 1;
        for (const task of batch.tasks) {
            if (task.status === "queued") queuedCount += 1;
            else if (task.status === "running") runningCount += 1;
        }
    }

    const visible = batches.filter((batch) => galleryBatchMatches(batch, filter, query));
    const failedBatches = batches.filter((batch) => galleryBatchMatches(batch, "failed", "")).length;
    const activeTotal = runningCount + queuedCount;

    if (collapsed) {
        return (
            <aside className="wb-queue is-collapsed" aria-label={`${queueTitle}（已收起）`}>
                <span className="sr-only">{queueTitle}</span>
                <div className="wb-queue-rail-top">
                    <Tooltip title={`展开${queueTitle}`} placement="left">
                        <button type="button" className="wb-icon-button" data-icon-only aria-label={`展开${queueTitle}`} onClick={onToggleCollapse}>
                            <ChevronLeft />
                        </button>
                    </Tooltip>
                    <Tooltip title="刷新作品记录" placement="left">
                        <button type="button" className="wb-icon-button" data-icon-only aria-label="刷新作品记录" onClick={onRefresh}>
                            <RefreshCw />
                        </button>
                    </Tooltip>
                    {activeTotal > 0 ? <span className="wb-queue-rail-count is-active">{activeTotal}</span> : null}
                    <Tooltip title="返回编辑中的内容" placement="left">
                        <button type="button" className={cn("wb-icon-button", !selectedBatchKey && "is-active")} aria-label="返回编辑中的内容" aria-pressed={!selectedBatchKey} onClick={() => onSelectBatch(null)}>
                            <SquarePen />
                        </button>
                    </Tooltip>
                </div>

                {batches.length ? (
                    <div className="wb-queue-rail-thumbs" role="list" aria-label="最近作品缩略图">
                        {batches.slice(0, 16).map((batch) => {
                            const selected = selectedBatchKey === batch.key;
                            const cover = batch.outputs[0];
                            const isActive = batch.submitting || batch.counts.active > 0;
                            const isFailed = !batch.outputs.length && !isActive && (batch.counts.failed > 0 || batch.resumable > 0);
                            const title = batch.toolName || batch.prompt.replace(/\s+/g, " ").trim().slice(0, 20) || "自由创作";
                            return (
                                <Tooltip key={batch.key} title={title} placement="left">
                                    <button
                                        type="button"
                                        role="listitem"
                                        className={cn("wb-queue-rail-thumb", selected && "is-active", isActive && "is-running", isFailed && "is-failed")}
                                        aria-label={title}
                                        aria-pressed={selected}
                                        onClick={() => onSelectBatch(batch.key)}
                                    >
                                        <QueueThumbnail key={cover?.thumbUrl || cover?.url || batch.tasks[0]?.status} batch={batch} onVisible={onVisible} />
                                        {batch.outputs.length > 1 ? (
                                            <span className="wb-queue-rail-badge">×{batch.outputs.length}</span>
                                        ) : cover?.kind === "video" ? (
                                            <span className="wb-queue-rail-play" aria-hidden>
                                                <Play />
                                            </span>
                                        ) : null}
                                    </button>
                                </Tooltip>
                            );
                        })}
                    </div>
                ) : (
                    <>
                        <button type="button" className="wb-queue-rail-label" onClick={onToggleCollapse}>
                            {queueTitle}
                        </button>
                        <span className="wb-queue-rail-count">0</span>
                    </>
                )}
            </aside>
        );
    }

    return (
        <aside className="wb-queue" aria-label={queueTitle}>
            <header className="wb-queue-head">
                <div className="wb-queue-title-wrap">
                    <h2>{queueTitle}</h2>
                </div>
                <div className="wb-queue-head-actions">
                    <Tooltip title={searchVisible ? "收起搜索" : "搜索记录"}>
                        <button
                            type="button"
                            className={cn("wb-icon-button", searchVisible && "is-active")}
                            data-icon-only
                            aria-label="切换搜索"
                            aria-expanded={searchVisible}
                            onClick={() => {
                                if (query) onQueryChange("");
                                setSearchOpen(!searchVisible);
                            }}
                        >
                            <Search />
                        </button>
                    </Tooltip>
                    <Tooltip title="刷新任务">
                        <button type="button" className="wb-icon-button" data-icon-only aria-label="刷新作品记录" onClick={onRefresh}>
                            <RefreshCw />
                        </button>
                    </Tooltip>
                    <button type="button" className="wb-queue-collapse" onClick={onToggleCollapse} aria-label={`收起${queueTitle}`}>
                        <span>收起</span>
                        <ChevronRight />
                    </button>
                </div>
            </header>

            <div className="wb-queue-counts" role="status">
                <span>
                    排队中 <strong>{queuedCount}</strong>
                </span>
                <span>
                    生成中 <strong>{runningCount}</strong>
                </span>
            </div>
            <button type="button" className="wb-queue-draft" onClick={() => onSelectBatch(null)} aria-pressed={!selectedBatchKey} aria-label="返回编辑中的内容">
                <span>
                    <SquarePen size={19} />
                </span>
                <span className="wb-queue-copy">
                    <strong>编辑中</strong>
                    <small>{hasActiveToolOrDraft ? draftTitle : video ? "新视频" : "新图片"}</small>
                </span>
            </button>

            {(batches.length > 0 || searchVisible || filter !== "all") && (
                <div className="wb-queue-controls">
                    <div className="wb-queue-filters" role="group" aria-label="筛选任务">
                        {[{ key: "all", label: "全部" }, { key: "done", label: "已完成" }, { key: "active", label: "进行中" }, ...(failedBatches || filter === "failed" ? [{ key: "failed", label: `失败 ${failedBatches}` }] : [])].map((item) => (
                            <button key={item.key} type="button" className={cn("wb-queue-filter-btn", filter === item.key && "is-active")} aria-pressed={filter === item.key} onClick={() => onFilterChange(item.key as GalleryFilter)}>
                                {item.label}
                            </button>
                        ))}
                    </div>
                    {searchVisible ? (
                        <Input size="small" allowClear className="wb-queue-search" prefix={<Search className="size-3.5" />} placeholder="搜索记录" aria-label="搜索历史任务" value={query} onChange={(event) => onQueryChange(event.target.value)} />
                    ) : null}
                </div>
            )}

            <div className="wb-queue-list">
                {loading && !batches.length ? (
                    <div className="wb-queue-empty">正在读取记录…</div>
                ) : !visible.length ? (
                    <div className="wb-queue-empty">{batches.length ? "当前筛选下暂无记录" : `生成后的${kind === "image" ? "图片" : "视频"}会出现在这里`}</div>
                ) : (
                    <div className="wb-queue-grid">
                        {visible.map((batch) => {
                            const selected = selectedBatchKey === batch.key;
                            const cover = batch.outputs[0];
                            const isActive = batch.submitting || batch.counts.active > 0;
                            const isFailed = !batch.outputs.length && !isActive && (batch.counts.failed > 0 || batch.resumable > 0);
                            const isFav = favoriteKeys.has(batch.key);
                            const title = batch.toolName || batch.prompt.replace(/\s+/g, " ").trim().slice(0, 20) || "自由创作";

                            return (
                                <div key={batch.key} className={cn("wb-queue-item", selected && "is-active", isFailed && "is-failed")}>
                                    <button type="button" className="wb-queue-select" aria-pressed={selected} onClick={() => onSelectBatch(batch.key)}>
                                        <span className="wb-queue-card-thumb">
                                            <QueueThumbnail key={cover?.thumbUrl || cover?.url || batch.tasks[0]?.status} batch={batch} onVisible={onVisible} />
                                            {batch.outputs.length > 1 ? (
                                                <span className="wb-queue-count-badge">×{batch.outputs.length}</span>
                                            ) : cover?.kind === "video" ? (
                                                <span className="wb-queue-video-badge" aria-hidden>
                                                    <Play />
                                                </span>
                                            ) : null}
                                        </span>
                                        <span className="wb-queue-copy">
                                            <strong>{title}</strong>
                                            <small className={cn("wb-queue-status", isActive && "is-running", isFailed && "is-error")}>{queueStatus(batch)}</small>
                                            <small>
                                                <RelativeTime value={batch.createdAt} />
                                            </small>
                                        </span>
                                    </button>
                                    <div className="wb-queue-card-actions">
                                        {onReuse && batch.tasks.length > 0 && (
                                            <Tooltip title={video ? "载入素材、脚本和设置" : "载入参考图、描述和设置"}>
                                                <button type="button" className="wb-icon-button wb-queue-reuse" aria-label="再次编辑" onClick={() => onReuse(batch)}>
                                                    <SquarePen />
                                                </button>
                                            </Tooltip>
                                        )}
                                        {batch.outputs.length ? (
                                            <button type="button" className={cn("wb-queue-star", isFav && "is-active")} aria-label={isFav ? "取消收藏" : "收藏"} onClick={() => onToggleFavorite(batch.key)}>
                                                <Star fill={isFav ? "currentColor" : "none"} />
                                            </button>
                                        ) : null}
                                        {!isActive ? (
                                            <Tooltip title="删除记录">
                                                <button type="button" className="wb-queue-delete" aria-label="删除记录" onClick={() => onDeleteBatch(batch, title)}>
                                                    <Trash2 />
                                                </button>
                                            </Tooltip>
                                        ) : null}
                                    </div>
                                </div>
                            );
                        })}
                    </div>
                )}
                {historyCapped ? <p className="wb-queue-end">仅展示最近 100 条记录</p> : null}
            </div>
        </aside>
    );
}
