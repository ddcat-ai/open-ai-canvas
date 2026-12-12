import { Button } from "antd";
import { ChevronDown, ChevronLeft, ChevronRight, ChevronUp, CircleAlert, Clapperboard, Copy, Download, ImageOff, ImagePlus, LayoutGrid, LoaderCircle, Maximize2, Moon, RefreshCw, RotateCcw, Square, SquarePen, Star, Sun } from "lucide-react";
import { useEffect, useMemo, useState } from "react";

import { SegmentedControl } from "@/components/ui/base/segmented-control/segmented-control";
import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { RelativeTime } from "@/components/ui/product/relative-time";
import { cn } from "@/lib/utils";
import type { WorkbenchKind, WorkbenchTool } from "@/services/api/workbench";

import type { WorkbenchOutput } from "./workbench-batches";
import type { GalleryActions, GalleryBatch } from "./workbench-gallery";
import { isCommerceWorkbenchTool, WORKBENCH_TEMPLATE_BATCH_SIZE, workbenchSceneTone, workbenchTemplateBatch } from "./workbench-presets";
import { sceneRequirement, WorkbenchSceneGrid } from "./workbench-scene-library";
import { WorkbenchTemplateCover } from "./workbench-template-cover";
import { WorkbenchGuide, type WorkbenchGuideProps } from "./workbench-guide";

export type WorkbenchStageTab = "preview" | "scenes" | "favorites";

export function WorkbenchStage({
    kind,
    freeCreation,
    stageTab,
    onStageTabChange,
    tools,
    selectedTool,
    directoryLoading,
    directoryError,
    onRetryDirectory,
    onChooseTool,
    batches,
    selectedBatch,
    selectedOutputKey,
    onSelectBatch,
    onSelectOutputKey,
    favoriteKeys,
    onToggleFavorite,
    actions,
    busyTaskIds,
    onNewDraft,
    guide,
}: {
    kind: WorkbenchKind;
    freeCreation?: WorkbenchTool;
    stageTab: WorkbenchStageTab;
    onStageTabChange: (tab: WorkbenchStageTab) => void;
    tools: WorkbenchTool[];
    selectedTool: WorkbenchTool | null;
    directoryLoading: boolean;
    directoryError: string;
    onRetryDirectory: () => void;
    onChooseTool: (tool: WorkbenchTool | null) => void;
    batches: GalleryBatch[];
    selectedBatch: GalleryBatch | null;
    selectedOutputKey: string | null;
    onSelectBatch: (batchKey: string | null) => void;
    onSelectOutputKey: (key: string | null) => void;
    favoriteKeys: ReadonlySet<string>;
    onToggleFavorite: (batchKey: string) => void;
    actions: GalleryActions;
    busyTaskIds: ReadonlySet<string>;
    onNewDraft: () => void;
    guide: WorkbenchGuideProps;
}) {
    const [promptOpen, setPromptOpen] = useState(false);
    const [viewMode, setViewMode] = useState<"grid" | "single">("grid");
    const [backdrop, setBackdrop] = useState<"matte" | "darkroom">(kind === "image" ? "matte" : "darkroom");
    const [failedOutputKeys, setFailedOutputKeys] = useState<ReadonlySet<string>>(() => new Set());
    const [quickTemplates, setQuickTemplates] = useState<WorkbenchTool[]>([]);
    const templatePool = useMemo(() => tools.filter((tool) => tool.kind === kind && !isCommerceWorkbenchTool(tool)), [kind, tools]);

    useEffect(() => {
        setQuickTemplates(workbenchTemplateBatch(templatePool));
    }, [templatePool]);

    useEffect(() => {
        setPromptOpen(false);
        setViewMode("grid");
    }, [selectedBatch?.key]);

    useEffect(() => {
        setBackdrop(kind === "image" ? "matte" : "darkroom");
    }, [kind]);

    const favoriteBatches = batches.filter((batch) => favoriteKeys.has(batch.key));
    const outputs = selectedBatch?.outputs || [];
    const currentIndex = Math.max(
        0,
        outputs.findIndex((item) => item.key === selectedOutputKey),
    );
    const currentOutput: WorkbenchOutput | undefined = outputs[currentIndex];
    const currentTask = currentOutput ? selectedBatch?.tasks.find((task) => task.id === currentOutput.taskId) : undefined;
    const isFav = selectedBatch ? favoriteKeys.has(selectedBatch.key) : false;

    const renderSelectedBatch = (batch: GalleryBatch) => {
        const firstActiveTile = batch.tiles.find((tile) => tile.type === "active");
        const firstFailedTile = batch.tiles.find((tile) => tile.type === "failed");
        const isActive = batch.submitting || batch.counts.active > 0 || batch.tiles.some((tile) => tile.type === "loading");
        const isFailedOnly = !batch.outputs.length && !isActive && (batch.counts.failed > 0 || batch.resumable > 0);
        const activeProgress = firstActiveTile?.type === "active" && firstActiveTile.task.status !== "queued" ? Math.round(firstActiveTile.task.progress || 0) : 0;
        const activeLabel = firstActiveTile?.type === "active" ? (firstActiveTile.task.status === "queued" ? "排队中" : firstActiveTile.task.stage || "生成中") : batch.submitting ? "正在提交" : "正在读取作品";

        const isMultiImage = kind === "image" && batch.outputs.length > 1;
        const showGrid = isMultiImage && viewMode === "grid";

        return (
            <div className="wb-stage-detail">
                <header className="wb-stage-meta">
                    <div className="wb-stage-meta-info">
                        <strong>{batch.toolName || "自由创作"}</strong>
                        {batch.modelLabel ? <span>{batch.modelLabel}</span> : null}
                        <RelativeTime value={batch.createdAt} />
                        {batch.chips.map((chip) => (
                            <span key={chip} className="wb-tag">
                                {chip}
                            </span>
                        ))}
                    </div>
                    <div className="wb-stage-meta-actions">
                        {isMultiImage ? (
                            <div className="wb-stage-view-toggle" role="group" aria-label="切换浏览模式">
                                <button type="button" className={cn("wb-stage-toggle-btn", viewMode === "grid" && "is-active")} aria-pressed={viewMode === "grid"} onClick={() => setViewMode("grid")}>
                                    <LayoutGrid />
                                    <span>网格</span>
                                </button>
                                <button type="button" className={cn("wb-stage-toggle-btn", viewMode === "single" && "is-active")} aria-pressed={viewMode === "single"} onClick={() => setViewMode("single")}>
                                    <Square />
                                    <span>单图</span>
                                </button>
                            </div>
                        ) : null}
                        {kind === "image" && batch.outputs.length ? (
                            <Tooltip title={backdrop === "matte" ? "切换暗房深底预览" : "切换雾面画室浅底"}>
                                <button type="button" className="wb-icon-button" data-icon-only aria-label="切换画布底色" onClick={() => setBackdrop((value) => (value === "matte" ? "darkroom" : "matte"))}>
                                    {backdrop === "matte" ? <Moon /> : <Sun />}
                                </button>
                            </Tooltip>
                        ) : null}
                        {batch.prompt ? (
                            <button type="button" className="wb-stage-link" onClick={() => setPromptOpen((value) => !value)}>
                                <span>{promptOpen ? "收起提示词" : "查看提示词"}</span>
                                {promptOpen ? <ChevronUp /> : <ChevronDown />}
                            </button>
                        ) : null}
                        {currentOutput && !showGrid ? (
                            <Tooltip title={kind === "video" ? "全屏查看视频与详细参数" : "全屏查看大图与详细参数"}>
                                <button type="button" className="wb-icon-button" data-icon-only aria-label="全屏预览" onClick={() => actions.openOutput(batch, currentOutput)}>
                                    <Maximize2 />
                                </button>
                            </Tooltip>
                        ) : null}
                    </div>
                </header>

                {promptOpen && batch.prompt ? (
                    <div className="wb-stage-prompt-box">
                        <p>{batch.prompt}</p>
                        <Button size="small" type="text" icon={<Copy className="size-3.5" />} onClick={() => actions.copyPrompt(batch)}>
                            复制
                        </Button>
                    </div>
                ) : null}

                {batch.outputs.length && currentOutput ? (
                    showGrid ? (
                        <>
                            <div className="wb-stage-grid-wrap" data-backdrop={backdrop}>
                                <div className="wb-stage-grid" data-count={Math.min(outputs.length, 4)}>
                                    {outputs.map((item, idx) => (
                                        <div
                                            key={item.key}
                                            className={cn("wb-stage-grid-item", item.key === currentOutput.key && "is-selected")}
                                            role="button"
                                            tabIndex={0}
                                            aria-label={`查看第 ${idx + 1} 张结果`}
                                            onClick={() => {
                                                onSelectOutputKey(item.key);
                                                setViewMode("single");
                                            }}
                                            onKeyDown={(event) => {
                                                if (event.target !== event.currentTarget) return;
                                                if (event.key === "Enter" || event.key === " ") {
                                                    event.preventDefault();
                                                    onSelectOutputKey(item.key);
                                                    setViewMode("single");
                                                }
                                            }}
                                        >
                                            {failedOutputKeys.has(item.key) ? (
                                                <div className="wb-stage-state">
                                                    <ImageOff />
                                                    <small>预览不可用</small>
                                                </div>
                                            ) : (
                                                <img src={item.thumbUrl || item.url} alt={batch.prompt.slice(0, 40) || `生成结果 ${idx + 1}`} loading="lazy" onError={() => setFailedOutputKeys((current) => new Set(current).add(item.key))} />
                                            )}
                                            <span className="wb-stage-grid-index">#{idx + 1}</span>
                                            <span className="wb-stage-grid-scrim" aria-hidden />
                                            <div className="wb-stage-grid-actions" onClick={(event) => event.stopPropagation()}>
                                                <Tooltip title="下载原图">
                                                    <button type="button" className="wb-stage-grid-action" data-icon-only aria-label="下载原图" onClick={() => actions.download(item, batch)}>
                                                        <Download />
                                                    </button>
                                                </Tooltip>
                                                {actions.useAsReference && item.resourceId ? (
                                                    <Tooltip title="继续改图">
                                                        <button type="button" className="wb-stage-grid-action" data-icon-only aria-label="继续改图" onClick={() => actions.useAsReference?.(item)}>
                                                            <ImagePlus />
                                                        </button>
                                                    </Tooltip>
                                                ) : null}
                                                {actions.makeVideo && item.resourceId ? (
                                                    <Tooltip title="做成视频">
                                                        <button type="button" className="wb-stage-grid-action" data-icon-only aria-label="做成视频" onClick={() => actions.makeVideo?.(item)}>
                                                            <Clapperboard />
                                                        </button>
                                                    </Tooltip>
                                                ) : null}
                                                <Tooltip title="全屏预览">
                                                    <button type="button" className="wb-stage-grid-action is-primary" data-icon-only aria-label="全屏预览" onClick={() => actions.openOutput(batch, item)}>
                                                        <Maximize2 />
                                                    </button>
                                                </Tooltip>
                                            </div>
                                        </div>
                                    ))}
                                </div>
                                {batch.counts.active > 0 ? (
                                    <span className="wb-stage-live-badge">
                                        <LoaderCircle className="wb-spin" />
                                        还有 {batch.counts.active} 张生成中
                                    </span>
                                ) : null}
                            </div>

                            <footer className="wb-stage-dock">
                                <div className="wb-stage-dock-left">
                                    <Button type="primary" icon={<Download className="size-3.5" />} onClick={() => actions.downloadAll(batch)}>
                                        全部下载 ({outputs.length})
                                    </Button>
                                    {currentTask || batch.tasks.length ? (
                                        <Button icon={<SquarePen className="size-3.5" />} onClick={() => actions.reuse(batch)}>
                                            调整后再生成
                                        </Button>
                                    ) : null}
                                </div>
                                <Button className={cn("wb-fav-btn", isFav && "is-active")} icon={<Star className="size-3.5" fill={isFav ? "currentColor" : "none"} />} onClick={() => onToggleFavorite(batch.key)}>
                                    {isFav ? "已收藏" : "收藏"}
                                </Button>
                            </footer>
                        </>
                    ) : (
                        <>
                            <div className="wb-stage-canvas" data-backdrop={kind === "video" ? "darkroom" : backdrop}>
                                {failedOutputKeys.has(currentOutput.key) ? (
                                    <div className="wb-stage-state">
                                        <ImageOff />
                                        <strong>预览暂时不可用</strong>
                                        <small>文件可能仍在同步或已被清理，可尝试刷新或重新生成。</small>
                                    </div>
                                ) : currentOutput.kind === "video" ? (
                                    <video key={currentOutput.key} src={currentOutput.url} poster={currentOutput.posterUrl} controls playsInline onError={() => setFailedOutputKeys((current) => new Set(current).add(currentOutput.key))} />
                                ) : (
                                    <img
                                        key={currentOutput.key}
                                        src={currentOutput.url}
                                        alt={batch.prompt.slice(0, 60) || "生成结果"}
                                        onClick={() => actions.openOutput(batch, currentOutput)}
                                        onError={() => setFailedOutputKeys((current) => new Set(current).add(currentOutput.key))}
                                    />
                                )}

                                {outputs.length > 1 ? (
                                    <>
                                        <span className="wb-viewer-counter">
                                            {currentIndex + 1} / {outputs.length}
                                        </span>
                                        <button type="button" className="wb-viewer-nav is-prev" data-icon-only aria-label="上一个" onClick={() => onSelectOutputKey(outputs[(currentIndex - 1 + outputs.length) % outputs.length].key)}>
                                            <ChevronLeft />
                                        </button>
                                        <button type="button" className="wb-viewer-nav is-next" data-icon-only aria-label="下一个" onClick={() => onSelectOutputKey(outputs[(currentIndex + 1) % outputs.length].key)}>
                                            <ChevronRight />
                                        </button>
                                    </>
                                ) : null}

                                {batch.counts.active > 0 ? (
                                    <span className="wb-stage-live-badge">
                                        <LoaderCircle className="wb-spin" />
                                        还有 {batch.counts.active} {kind === "image" ? "张" : "条"}生成中
                                    </span>
                                ) : null}
                            </div>

                            {outputs.length > 1 ? (
                                <div className="wb-stage-strip" role="listbox" aria-label="同批生成作品">
                                    {outputs.map((item, idx) => (
                                        <button
                                            key={item.key}
                                            type="button"
                                            role="option"
                                            aria-selected={item.key === currentOutput.key}
                                            className={cn("wb-stage-thumb", item.key === currentOutput.key && "is-active")}
                                            onClick={() => onSelectOutputKey(item.key)}
                                        >
                                            {item.thumbUrl ? <img src={item.thumbUrl} alt={`第 ${idx + 1} 个`} loading="lazy" /> : <span>#{idx + 1}</span>}
                                        </button>
                                    ))}
                                </div>
                            ) : null}

                            <footer className="wb-stage-dock">
                                <div className="wb-stage-dock-left">
                                    <Button type="primary" icon={<Download className="size-3.5" />} onClick={() => actions.download(currentOutput, batch)}>
                                        下载{currentOutput.kind === "video" ? "视频" : "原图"}
                                    </Button>
                                    {outputs.length > 1 ? <Button onClick={() => actions.downloadAll(batch)}>全部下载 ({outputs.length})</Button> : null}
                                    {kind === "image" && actions.useAsReference && currentOutput.resourceId ? (
                                        <Button icon={<ImagePlus className="size-3.5" />} onClick={() => actions.useAsReference?.(currentOutput)}>
                                            继续改图
                                        </Button>
                                    ) : null}
                                    {kind === "image" && actions.makeVideo && currentOutput.resourceId ? (
                                        <Button icon={<Clapperboard className="size-3.5" />} onClick={() => actions.makeVideo?.(currentOutput)}>
                                            做成视频
                                        </Button>
                                    ) : null}
                                    {currentTask || batch.tasks.length ? (
                                        <Button icon={<SquarePen className="size-3.5" />} onClick={() => actions.reuse(batch)}>
                                            再次编辑
                                        </Button>
                                    ) : null}
                                </div>
                                <Button className={cn("wb-fav-btn", isFav && "is-active")} icon={<Star className="size-3.5" fill={isFav ? "currentColor" : "none"} />} onClick={() => onToggleFavorite(batch.key)}>
                                    {isFav ? "已收藏" : "收藏"}
                                </Button>
                            </footer>
                        </>
                    )
                ) : isActive ? (
                    <div className="wb-stage-state-wrap">
                        <div className="wb-stage-progress-card">
                            <LoaderCircle className="wb-spin" />
                            <strong>{activeLabel}</strong>
                            <small>
                                {batch.counts.done} / {batch.counts.total} 已完成{activeProgress > 0 ? ` · 进度 ${activeProgress}%` : ""}
                            </small>
                            {activeProgress > 0 ? (
                                <div className="wb-stage-progress-bar">
                                    <span style={{ width: `${activeProgress}%` }} />
                                </div>
                            ) : null}
                            {firstActiveTile ? <small>可以继续创作，稍后在任务队列中查看结果。</small> : null}
                            <div className="wb-stage-state-actions">
                                {firstActiveTile?.type === "active" ? (
                                    <Button size="small" disabled={busyTaskIds.has(firstActiveTile.task.id)} onClick={() => actions.cancelTask(firstActiveTile.task)}>
                                        取消任务
                                    </Button>
                                ) : null}
                                <Button size="small" type="primary" onClick={onNewDraft}>
                                    返回创作
                                </Button>
                            </div>
                        </div>
                    </div>
                ) : isFailedOnly ? (
                    <div className="wb-stage-state-wrap">
                        <div className="wb-stage-error-card">
                            <CircleAlert />
                            <strong>{firstFailedTile?.type === "failed" && firstFailedTile.task.status === "cancelled" ? "任务已取消" : "本次生成未完成"}</strong>
                            <p>{batch.resumeError || (firstFailedTile?.type === "failed" ? firstFailedTile.task.error : "") || (kind === "video" ? "可以重新生成，也可以调整脚本或素材后重试。" : "可以重新生成，也可以调整描述或参考图后重试。")}</p>
                            <div className="wb-stage-state-actions">
                                {batch.resumable > 0 ? (
                                    <Button type="primary" onClick={() => actions.resume(batch)}>
                                        继续提交剩余 {batch.resumable} 个
                                    </Button>
                                ) : firstFailedTile?.type === "failed" ? (
                                    <Button type="primary" icon={<RotateCcw className="size-3.5" />} disabled={busyTaskIds.has(firstFailedTile.task.id)} onClick={() => actions.retryTask(firstFailedTile.task)}>
                                        重新生成
                                    </Button>
                                ) : null}
                                {batch.tasks.length ? (
                                    <Button icon={<SquarePen className="size-3.5" />} onClick={() => actions.reuse(batch)}>
                                        再次编辑
                                    </Button>
                                ) : null}
                            </div>
                        </div>
                    </div>
                ) : (
                    <div className="wb-stage-state-wrap">
                        <div className="wb-stage-error-card">
                            <ImageOff />
                            <strong>暂无可展示的产物</strong>
                            <Button onClick={onNewDraft}>返回新创作</Button>
                        </div>
                    </div>
                )}
            </div>
        );
    };

    const renderFavorites = () => {
        if (!favoriteBatches.length) {
            return (
                <div className="wb-stage-state-wrap">
                    <div className="wb-stage-empty-fav">
                        <Star />
                        <strong>还没有收藏的{kind === "image" ? "图片" : "视频"}作品</strong>
                        <p>在预览结果底部或任务队列中点亮星标，满意的作品会集中保存在这里，方便随时复用。</p>
                    </div>
                </div>
            );
        }
        return (
            <div className="wb-fav-grid-wrap">
                <header className="wb-fav-head">
                    <h3>已收藏的作品</h3>
                    <span>共 {favoriteBatches.length} 组</span>
                </header>
                <div className="wb-fav-grid">
                    {favoriteBatches.map((batch) => {
                        const cover = batch.outputs[0];
                        return (
                            <div
                                key={batch.key}
                                className="wb-fav-card"
                                role="button"
                                tabIndex={0}
                                onClick={() => {
                                    onSelectBatch(batch.key);
                                    onStageTabChange("preview");
                                }}
                                onKeyDown={(event) => {
                                    if (event.key === "Enter" || event.key === " ") {
                                        event.preventDefault();
                                        onSelectBatch(batch.key);
                                        onStageTabChange("preview");
                                    }
                                }}
                            >
                                <div className="wb-fav-thumb">
                                    {cover?.thumbUrl ? (
                                        <img src={cover.thumbUrl} alt={batch.toolName || "收藏作品"} loading="lazy" />
                                    ) : cover?.kind === "video" ? (
                                        <video src={cover.url} muted playsInline preload="metadata" />
                                    ) : (
                                        <span className="wb-fav-placeholder">
                                            <ImageOff />
                                        </span>
                                    )}
                                    <button
                                        type="button"
                                        className="wb-fav-star is-active"
                                        aria-label="取消收藏"
                                        onClick={(event) => {
                                            event.stopPropagation();
                                            onToggleFavorite(batch.key);
                                        }}
                                    >
                                        <Star fill="currentColor" />
                                    </button>
                                </div>
                                <div className="wb-fav-meta">
                                    <strong>{batch.toolName || batch.prompt.slice(0, 18) || "自由创作"}</strong>
                                    <small>
                                        <RelativeTime value={batch.createdAt} />
                                        {batch.outputs.length > 1 ? ` · ${batch.outputs.length} 个` : ""}
                                    </small>
                                </div>
                            </div>
                        );
                    })}
                </div>
            </div>
        );
    };

    return (
        <section className="wb-stage" aria-label="创作结果与模板">
            <header className="wb-stage-head">
                <SegmentedControl<WorkbenchStageTab>
                    ariaLabel="切换工作台中心视图"
                    value={stageTab}
                    onChange={onStageTabChange}
                    options={[
                        { value: "preview", label: "预览" },
                        { value: "scenes", label: "模板" },
                        { value: "favorites", label: favoriteBatches.length ? `收藏 ${favoriteBatches.length}` : "收藏" },
                    ]}
                />
            </header>

            <div className="wb-stage-body">
                {stageTab === "scenes" ? (
                    <WorkbenchSceneGrid
                        freeCreation={freeCreation}
                        embedded
                        kind={kind}
                        tools={tools}
                        loading={directoryLoading}
                        error={directoryError}
                        selectedId={selectedTool?.id}
                        onRetry={onRetryDirectory}
                        onChoose={(next) => {
                            onChooseTool(next);
                            onStageTabChange("preview");
                        }}
                    />
                ) : stageTab === "favorites" ? (
                    renderFavorites()
                ) : selectedBatch ? (
                    renderSelectedBatch(selectedBatch)
                ) : (
                    <WorkbenchGuide {...guide} kind={kind} tool={selectedTool} onReturn={onNewDraft}>
                        {!selectedTool && !guide.prompt.trim() && quickTemplates.length > 0 ? (
                            <details
                                className="wb-inspiration"
                                onToggle={({ currentTarget }) => {
                                    if (currentTarget.open) currentTarget.scrollIntoView({ block: "nearest" });
                                }}
                            >
                                <summary>{kind === "image" ? "试试图片模板" : "试试视频模板"}</summary>
                                <div className="wb-quick-templates">
                                    <div className="wb-quick-templates-head">
                                        <strong>试试模板</strong>
                                        <div className="wb-quick-templates-actions">
                                            {templatePool.length > WORKBENCH_TEMPLATE_BATCH_SIZE ? (
                                                <Button size="small" type="text" icon={<RefreshCw className="size-3.5" />} onClick={() => setQuickTemplates(workbenchTemplateBatch(templatePool, quickTemplates))}>
                                                    换一批
                                                </Button>
                                            ) : null}
                                            <Button size="small" type="text" onClick={() => onStageTabChange("scenes")}>
                                                全部模板
                                            </Button>
                                        </div>
                                    </div>
                                    <div className="wb-quick-templates-list" aria-live="polite">
                                        {quickTemplates.map((item) => {
                                            return (
                                                <button key={item.id} type="button" className="wb-quick-template" onClick={() => onChooseTool(item)}>
                                                    <div className="wb-template-cover" data-tone={workbenchSceneTone(item, kind)} aria-hidden>
                                                        <WorkbenchTemplateCover tool={item} kind={kind} />
                                                    </div>
                                                    <span className="wb-template-copy">
                                                        <strong>{item.name}</strong>
                                                        <small>{sceneRequirement(item)}</small>
                                                    </span>
                                                </button>
                                            );
                                        })}
                                    </div>
                                </div>
                            </details>
                        ) : null}
                    </WorkbenchGuide>
                )}
            </div>
        </section>
    );
}
