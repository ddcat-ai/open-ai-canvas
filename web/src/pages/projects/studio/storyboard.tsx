import { memo, useCallback, useEffect, useEffectEvent, useMemo, useRef, useState, type MouseEvent, type ReactNode, type RefObject } from "react";
import { Button, Checkbox } from "antd";
import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { AlertCircle, ChevronLeft, ChevronRight, Film, Play, RotateCcw, TriangleAlert, X, PenLine } from "lucide-react";

import type { DramaCast, DramaModelChoice, DramaSegment, DramaShot, DramaVideoContinuity } from "@/services/api/drama";

import { DramaModelPicker, useDramaModelCatalog } from "../drama-model-picker";
import { dramaVideoResolutionValue } from "@/lib/drama/model-choice";
import { formatVideoResolutionLabel } from "@/lib/video-generation-options";
import { aspectRatioValue, formatClock, mediaBusy, VIDEO_CONTINUITY_LABEL } from "../drama-shared";
import { useStudioSegmentFocus } from "./segment-focus";
import { promptReady, secondsLabel, SegmentInputs, SegmentStatus, segmentState } from "./segment-parts";
import { dramaVideoOptionFor } from "./segment-quote";
import { StoryboardThumbnail, useStoryboardThumbnailVisibility, type ObserveStoryboardCard } from "./storyboard-thumbnail";
import { isTypingTarget } from "./use-studio";
import { progressFillStyle } from "@/lib/progress-fill";

type Props = {
    shots: DramaShot[];
    segments: DramaSegment[];
    aspectRatio: string;
    castById: Map<string, DramaCast>;
    defaultVideoModel: DramaModelChoice;
    videoContinuity?: DramaVideoContinuity;
    /** 作品指定的视频分辨率；批量换模型时新模型给不出就按它自己的默认档出片。 */
    videoResolution?: string;
    busy: boolean;
    videoBlockedReason?: string;
    /** 剧情段弹窗打开时暂停分镜页快捷键，避免和弹窗内的输入冲突。 */
    keyboardEnabled: boolean;
    /** 打开剧情段弹窗；shotId 有值时定位到该镜头。 */
    onOpen: (segmentIndex: number, shotId?: string, target?: "prompt") => void;
    onGenerate: (indexes: number[], model?: DramaModelChoice) => void;
    /** 沿用原任务处理失败的段视频，reprocessing 是正在提交的段序号。 */
    onReprocess: (index: number) => void;
    reprocessing?: number;
    onWritePrompts: (indexes: number[]) => void;
    /** 本集还没有镜头时的说明：正在写、排队、已暂停或失败，由页面按真实状态给出。 */
    empty: EpisodeEmpty;
};

export type EpisodeEmpty = { title: string; text: string; active: boolean; action?: ReactNode };

const SHOT_PREVIEW = 3;
const SEGMENTS_PER_PAGE = 24;

/** 可以提交视频的段：提示词已就绪且不在生成中。批量操作只提交这些段，其余跳过并说明。 */
function generatable(segment: DramaSegment) {
    return promptReady(segment) && !mediaBusy(segment.videoStatus);
}

/** 本段已有生成好的视频（含过期或后处理失败的），不论能否直接用于下一段。 */
function hasVideo(segment: DramaSegment) {
    return Boolean(segment.videoResourceId) && (segment.videoStatus === "ready" || segment.videoStatus === "stale" || segment.videoStatus === "failed");
}

function writable(segment: DramaSegment) {
    return segment.promptStatus !== "queued" && segment.promptStatus !== "running";
}

const NO_SHOTS: DramaShot[] = [];

type CardActions = {
    anchor?: number;
    handleCardClick: (event: MouseEvent, index: number) => void;
    toggle: (index: number) => void;
    selectRange: (from: number, to: number, additive: boolean) => void;
    onOpen: Props["onOpen"];
    onGenerate: (indexes: number[], model?: DramaModelChoice) => void;
    onReprocess: (index: number) => void;
};

type CardProps = {
    segment: DramaSegment;
    segmentShots: DramaShot[];
    position: number;
    total: number;
    aspectRatio: string;
    castById: Map<string, DramaCast>;
    isSelected: boolean;
    focused: boolean;
    busy: boolean;
    videoBlockedReason?: string;
    reprocessing: boolean;
    defaultModelLabel?: string;
    actions: RefObject<CardActions>;
    observeCard: ObserveStoryboardCard;
};

/**
 * 单个剧情段卡片。轮询刷新时 React Query 保留未变化段的对象引用，memo 让这些卡片跳过渲染，
 * 低配电脑上打开弹窗或轮询时不再整页重绘全部卡片。回调经 actions 引用读取，props 保持稳定。
 */
const SegmentCard = memo(function SegmentCard({ segment, segmentShots, position, total, aspectRatio, castById, isSelected, focused, busy, videoBlockedReason, reprocessing, defaultModelLabel, actions, observeCard }: CardProps) {
    const [thumbnailsVisible, setThumbnailsVisible] = useState(() => typeof IntersectionObserver === "undefined");
    const attachCard = useCallback((card: HTMLElement | null) => (card ? observeCard(card, setThumbnailsVisible) : undefined), [observeCard]);
    const state = segmentState(segment);
    const videoDurationMs = segment.videoDurationMs ?? 0;
    const error = segment.promptStatus === "failed" ? segment.promptError : segment.videoStatus === "failed" ? segment.videoError : "";
    const coverResourceId = segment.tailFrameResourceId || segment.request.firstFrameResourceId;
    const act = () => actions.current;
    return (
        <article
            ref={attachCard}
            data-segment={segment.index}
            role="option"
            aria-selected={isSelected}
            aria-current={focused}
            aria-posinset={position}
            aria-setsize={total}
            aria-label={`第 ${segment.index + 1} 段 ${segment.title}，${state.label}`}
            className={`drama-sg is-${state.tone} ${isSelected ? "is-selected" : ""} ${focused ? "is-focused" : ""}`}
            onClick={(event) => act().handleCardClick(event, segment.index)}
            onDoubleClick={(event) => {
                if (!(event.target as HTMLElement).closest("button, .ant-select")) act().onOpen(segment.index);
            }}
        >
            <header className="drama-sg-head">
                <Checkbox
                    checked={isSelected}
                    onChange={() => act().toggle(segment.index)}
                    onClick={(event) => {
                        const anchor = act().anchor;
                        if (event.shiftKey && anchor !== undefined) {
                            event.preventDefault();
                            act().selectRange(anchor, segment.index, true);
                        }
                    }}
                    aria-label={`选择第 ${segment.index + 1} 段`}
                />
                <span className="drama-seg-num">{segment.index + 1}</span>
                <button type="button" className="drama-sg-title" title={segment.title} onClick={() => act().onOpen(segment.index)}>
                    {segment.title}
                </button>
                {error ? (
                    <span className="flex-none text-[var(--drama-err)]" title={error} role="img" aria-label={`失败原因：${error}`}>
                        <AlertCircle className="size-3.5" aria-hidden />
                    </span>
                ) : segment.request.warning ? (
                    <span className="flex-none text-[var(--drama-warn)]" title={segment.request.warning} role="img" aria-label={segment.request.warning}>
                        <TriangleAlert className="size-3.5" aria-hidden />
                    </span>
                ) : null}
            </header>
            <div className="drama-sg-body">
                <button type="button" className="drama-sg-cover" style={{ aspectRatio: aspectRatioValue(aspectRatio) }} onClick={() => act().onOpen(segment.index)} aria-label={`打开第 ${segment.index + 1} 段`}>
                    {coverResourceId ? (
                        <StoryboardThumbnail resourceId={coverResourceId} alt="" visible={thumbnailsVisible} />
                    ) : (
                        <span className="drama-sg-cover-empty">
                            <Film className="size-4" aria-hidden />
                        </span>
                    )}
                    {segment.videoResourceId ? (
                        <>
                            {videoDurationMs > 0 ? <span className="drama-sg-cover-dur">实长 {secondsLabel(videoDurationMs)}</span> : null}
                            <span className="drama-sg-cover-play">
                                <Play className="size-3" aria-hidden />
                            </span>
                        </>
                    ) : null}
                </button>
                <div className="drama-sg-main">
                    <div className="drama-sg-meta">
                        <SegmentStatus segment={segment} />
                        <span>
                            {segmentShots.length} 镜 · 分镜合计 {secondsLabel(segment.durationMs)}
                        </span>
                        {segment.request.seconds > 0 ? <span title="按当前分镜时长和视频模型支持的档位计算">请求时长 {segment.request.seconds}s</span> : null}
                        {segment.request.maxVideoSeconds > 0 ? <span>模型上限 {segment.request.maxVideoSeconds}s</span> : null}
                    </div>
                    <SegmentInputs segment={segment} castById={castById} thumbnailsVisible={thumbnailsVisible} />
                    {segmentShots.length === 1 ? (
                        <button type="button" className="drama-sg-single" onClick={() => act().onOpen(segment.index, segmentShots[0].id)}>
                            <span className="drama-sg-single-action">{segmentShots[0].action || segmentShots[0].imagePrompt || "未描述画面"}</span>
                            {segmentShots[0].dialogue ? (
                                <span className="drama-sg-single-line">
                                    <em>{segmentShots[0].speaker || "旁白"}</em>
                                    {segmentShots[0].dialogue}
                                </span>
                            ) : null}
                        </button>
                    ) : (
                        <ol className="drama-sg-shots">
                            {segmentShots.slice(0, SHOT_PREVIEW).map((shot) => (
                                <li key={shot.id}>
                                    <button type="button" onClick={() => act().onOpen(segment.index, shot.id)} title={shot.dialogue ? `${shot.speaker || "旁白"}：${shot.dialogue}` : shot.action}>
                                        <b>{shot.position + 1}</b>
                                        <span>
                                            {shot.dialogue ? (
                                                <>
                                                    <em>{shot.speaker || "旁白"}</em>
                                                    {shot.dialogue}
                                                </>
                                            ) : (
                                                shot.action || shot.imagePrompt || "未描述画面"
                                            )}
                                        </span>
                                    </button>
                                </li>
                            ))}
                            {segmentShots.length > SHOT_PREVIEW ? <li className="drama-sg-more">还有 {segmentShots.length - SHOT_PREVIEW} 镜</li> : null}
                        </ol>
                    )}
                </div>
            </div>
            <footer className="drama-sg-foot">
                <span className="drama-sg-model" title={segment.videoModel?.label}>
                    {segment.videoModel?.label || defaultModelLabel || "默认视频模型"}
                </span>
                <span className="drama-sg-actions">
                    <Button size="small" icon={<PenLine className="size-3.5" />} onClick={() => act().onOpen(segment.index, undefined, "prompt")}>
                        编辑提示词
                    </Button>
                    {segment.videoReprocessable ? (
                        <Button size="small" type="primary" icon={<RotateCcw className="size-3" />} disabled={busy} loading={reprocessing} title="沿用原任务查询或保存视频" onClick={() => act().onReprocess(segment.index)}>
                            {segment.videoJob?.videoRecoveryStage ? "重试同步" : "重新处理"}
                        </Button>
                    ) : null}
                    <Button
                        size="small"
                        type={!videoBlockedReason && generatable(segment) && !hasVideo(segment) && !segment.videoReprocessable ? "primary" : "default"}
                        icon={<Play className="size-3" />}
                        disabled={busy || Boolean(videoBlockedReason) || !generatable(segment)}
                        title={videoBlockedReason ?? (!promptReady(segment) ? "先撰写或确认本段视频提示词" : segment.videoReprocessable || hasVideo(segment) ? "重新调用视频模型生成本段，会产生新的费用" : undefined)}
                        onClick={() => act().onGenerate([segment.index])}
                    >
                        {mediaBusy(segment.videoStatus)
                            ? segment.videoJob?.videoRecoveryStage
                                ? "找回中"
                                : segment.videoStatus === "queued" && segment.videoWait
                                  ? "等待中"
                                  : segment.request.firstFramePending
                                    ? "等上一段"
                                    : "生成中"
                            : segment.videoReprocessable || hasVideo(segment)
                              ? "重新生成"
                              : "生成"}
                    </Button>
                </span>
            </footer>
        </article>
    );
});

/**
 * 分镜页：剧情段卡片网格。一段一次调用视频模型，卡片只放判断所需的信息：状态、预览、生成依据缩略图和前几个镜头；
 * 完整内容在剧情段弹窗里。
 * 选择：单击聚焦，⌘/Ctrl 单击切换选择，Shift 单击连选；快捷键见底部提示。
 */
export function Storyboard({
    shots,
    segments,
    aspectRatio,
    castById,
    defaultVideoModel,
    videoContinuity = "tail_frame",
    videoResolution,
    busy,
    videoBlockedReason,
    keyboardEnabled,
    onOpen,
    onGenerate,
    onReprocess,
    reprocessing,
    onWritePrompts,
    empty,
}: Props) {
    const { focused, setFocused } = useStudioSegmentFocus();
    const [selected, setSelected] = useState(() => new Set<number>());
    const [anchor, setAnchor] = useState<number>();
    const [batchModel, setBatchModel] = useState<DramaModelChoice>();
    const catalog = useDramaModelCatalog().data;
    const batchOption = dramaVideoOptionFor(catalog?.options.video, batchModel || defaultVideoModel);
    const batchFallback = Boolean(videoResolution && batchOption && !dramaVideoResolutionValue(batchOption, videoResolution));
    const toolbarRef = useRef<HTMLDivElement>(null);
    const gridRef = useRef<HTMLDivElement>(null);
    const { attachGrid, observeCard } = useStoryboardThumbnailVisibility(gridRef);
    const shotsBySegment = useMemo(() => {
        const map = new Map<number, DramaShot[]>();
        for (const shot of shots) {
            const segmentShots = map.get(shot.segmentIndex);
            if (segmentShots) segmentShots.push(shot);
            else map.set(shot.segmentIndex, [shot]);
        }
        return map;
    }, [shots]);
    const order = useMemo(() => segments.map((segment) => segment.index), [segments]);
    const focusedPosition = focused === undefined ? -1 : order.indexOf(focused);
    const page = Math.floor(Math.max(0, focusedPosition) / SEGMENTS_PER_PAGE);
    const pageStart = page * SEGMENTS_PER_PAGE;
    const pageCount = Math.ceil(segments.length / SEGMENTS_PER_PAGE);
    const visibleSegments = segments.slice(pageStart, pageStart + SEGMENTS_PER_PAGE);
    const totals = useMemo(
        () => ({
            durationMs: segments.reduce((sum, segment) => sum + segment.durationMs, 0),
            prompts: segments.filter(promptReady).length,
            videos: segments.filter((segment) => segment.videoStatus === "ready").length,
        }),
        [segments],
    );
    const { toGenerate, toWrite } = useMemo(() => {
        const toGenerate: number[] = [];
        const toWrite: number[] = [];
        if (selected.size) {
            for (const segment of segments) {
                if (!selected.has(segment.index)) continue;
                if (generatable(segment)) toGenerate.push(segment.index);
                if (writable(segment)) toWrite.push(segment.index);
            }
        }
        return { toGenerate, toWrite };
    }, [segments, selected]);

    const selectRange = (from: number, to: number, additive: boolean) => {
        const fromPosition = order.indexOf(from);
        const toPosition = order.indexOf(to);
        const start = Math.min(fromPosition, toPosition);
        const end = Math.max(fromPosition, toPosition);
        setSelected((current) => new Set([...(additive ? current : []), ...order.slice(start, end + 1)]));
    };
    const toggle = (index: number) => {
        setSelected((current) => {
            const next = new Set(current);
            if (next.has(index)) next.delete(index);
            else next.add(index);
            return next;
        });
        setAnchor(index);
        setFocused(index);
    };
    const handleCardClick = (event: MouseEvent, index: number) => {
        if ((event.target as HTMLElement).closest("button, a, input, .ant-select, .ant-checkbox-wrapper")) return;
        if (event.shiftKey && anchor !== undefined) {
            selectRange(anchor, index, event.metaKey || event.ctrlKey);
            setFocused(index);
            return;
        }
        if (event.metaKey || event.ctrlKey) {
            toggle(index);
            return;
        }
        setFocused(index);
        setAnchor(index);
    };
    // 卡片 memo 后通过引用读取最新回调与连选锚点，避免每次渲染传入新函数让 memo 失效。
    const actions = useRef<CardActions>({ anchor, handleCardClick, toggle, selectRange, onOpen, onGenerate, onReprocess });
    actions.current = { anchor, handleCardClick, toggle, selectRange, onOpen, onGenerate, onReprocess };

    // 分镜页快捷键：⌘/Ctrl+A 全选，Esc 清空，J/K 或方向键切换聚焦，Shift+方向键连选，X 或空格切换选择，Enter 打开。
    const onKey = useEffectEvent((event: KeyboardEvent) => {
        const target = event.target instanceof Element ? event.target : null;
        if (event.defaultPrevented || isTypingTarget(target) || event.altKey || !order.length) return;
        const key = event.key.toLowerCase();
        if ((key === "enter" || key === " ") && target?.closest("button, a[href], [role='button']")) return;
        const columns = () => {
            const grid = gridRef.current;
            if (!grid) return 1;
            return Math.max(1, getComputedStyle(grid).gridTemplateColumns.split(" ").filter(Boolean).length);
        };
        if ((event.metaKey || event.ctrlKey) && key === "a") {
            event.preventDefault();
            setSelected(new Set(order));
            return;
        }
        if (event.metaKey || event.ctrlKey) return;
        const move = (position: number) => {
            event.preventDefault();
            const next = order[Math.min(order.length - 1, Math.max(0, position))];
            if (event.shiftKey) {
                const from = anchor ?? focused ?? next;
                setAnchor(from);
                selectRange(from, next, false);
            } else {
                setAnchor(next);
            }
            setFocused(next);
        };
        if (key === "j" || event.key === "ArrowRight") move(focusedPosition + 1);
        else if (key === "k" || event.key === "ArrowLeft") move(focusedPosition - 1);
        else if (event.key === "ArrowDown") move(focusedPosition < 0 ? 0 : focusedPosition + columns());
        else if (event.key === "ArrowUp") move(focusedPosition - columns());
        else if (event.key === "Home") move(0);
        else if (event.key === "End") move(order.length - 1);
        else if (event.key === "Escape") {
            setSelected(new Set());
        } else if ((key === "x" || event.key === " ") && focused !== undefined) {
            event.preventDefault();
            toggle(focused);
        } else if (event.key === "Enter" && focused !== undefined) {
            event.preventDefault();
            onOpen(focused);
        }
    });
    useEffect(() => {
        if (!keyboardEnabled) return;
        window.addEventListener("keydown", onKey);
        return () => window.removeEventListener("keydown", onKey);
    }, [keyboardEnabled]);

    useEffect(() => {
        if (focused === undefined) return;
        const card = gridRef.current?.querySelector<HTMLElement>(`[data-segment="${focused}"]`);
        const toolbar = toolbarRef.current;
        if (!card || !toolbar) return;
        card.style.scrollMarginBlockStart = `${toolbar.offsetHeight}px`;
        card.scrollIntoView({ block: "nearest" });
    }, [focused, pageStart]);

    if (!shots.length) {
        return (
            <div className="drama-genesis">
                <div className="drama-genesis-card">
                    <div className={`drama-genesis-orb ${empty.active ? "" : "is-idle"}`} aria-hidden />
                    <h2>{empty.title}</h2>
                    <p>{empty.text}</p>
                    {empty.action ? <div className="drama-genesis-action">{empty.action}</div> : null}
                </div>
            </div>
        );
    }

    return (
        <div className="pb-4">
            <div ref={toolbarRef} className={`drama-board-toolbar ${selected.size ? "is-selecting" : ""}`}>
                {selected.size ? (
                    <>
                        <b className="text-[var(--fs-label)]">已选 {selected.size} 段</b>
                        <div className="drama-board-model">
                            <DramaModelPicker capability="video" size="sm" value={batchModel || defaultVideoModel} onChange={setBatchModel} placeholder="视频模型" aspectRatio={aspectRatio} />
                        </div>
                        {batchFallback ? (
                            <span className="drama-sdx-hint w-full">
                                所选模型不支持 {videoResolution ? formatVideoResolutionLabel(videoResolution) : ""}，将按模型默认{batchOption?.defaultVideoResolution ? ` ${formatVideoResolutionLabel(batchOption.defaultVideoResolution)}` : ""}出片。
                            </span>
                        ) : null}
                        <Tooltip title={videoBlockedReason ?? (toGenerate.length < selected.size ? `${selected.size - toGenerate.length} 段提示词未就绪或正在生成，会跳过` : undefined)}>
                            <Button
                                size="small"
                                type={videoBlockedReason ? "default" : "primary"}
                                icon={<Play className="size-3.5" />}
                                disabled={busy || Boolean(videoBlockedReason) || !toGenerate.length}
                                onClick={() => {
                                    onGenerate(toGenerate, batchModel);
                                    setSelected(new Set());
                                }}
                            >
                                生成视频 · {toGenerate.length} 段
                            </Button>
                        </Tooltip>
                        <Button
                            size="small"
                            icon={<PenLine className="size-3.5" />}
                            disabled={busy || !toWrite.length}
                            onClick={() => {
                                onWritePrompts(toWrite);
                                setSelected(new Set());
                            }}
                        >
                            重新撰写提示词 · {toWrite.length} 段
                        </Button>
                        <Button size="small" type="text" onClick={() => setSelected(new Set(order))}>
                            全选
                        </Button>
                        <Button size="small" type="text" icon={<X className="size-3.5" />} className="!ml-auto" onClick={() => setSelected(new Set())}>
                            取消选择
                        </Button>
                    </>
                ) : (
                    <>
                        <span className="drama-board-stat">
                            <b>{segments.length}</b>段
                        </span>
                        <span className="drama-board-stat">
                            <b>{shots.length}</b>镜
                        </span>
                        <span className="drama-board-stat">
                            <b>{formatClock(totals.durationMs)}</b>分镜合计
                        </span>
                        <span className="drama-board-meter" aria-label={`提示词 ${totals.prompts}/${segments.length}`}>
                            提示词
                            <i>
                                <em style={progressFillStyle((totals.prompts / Math.max(segments.length, 1)) * 100)} />
                            </i>
                            <b>
                                {totals.prompts}/{segments.length}
                            </b>
                        </span>
                        <span className="drama-board-meter is-video" aria-label={`视频 ${totals.videos}/${segments.length}`}>
                            视频
                            <i>
                                <em style={progressFillStyle((totals.videos / Math.max(segments.length, 1)) * 100)} />
                            </i>
                            <b>
                                {totals.videos}/{segments.length}
                            </b>
                        </span>
                        <span className="ml-auto drama-board-hint" title={VIDEO_CONTINUITY_LABEL[videoContinuity].detail}>
                            段落衔接 · {VIDEO_CONTINUITY_LABEL[videoContinuity].title}
                        </span>
                    </>
                )}
                {pageCount > 1 ? (
                    <nav className="drama-board-pages" aria-label="分镜分页">
                        <Button type="text" size="small" icon={<ChevronLeft className="size-3.5" />} aria-label="上一页分镜" disabled={page === 0} onClick={() => setFocused(order[pageStart - SEGMENTS_PER_PAGE])} />
                        <span aria-live="polite">
                            {page + 1} / {pageCount}
                        </span>
                        <Button type="text" size="small" icon={<ChevronRight className="size-3.5" />} aria-label="下一页分镜" disabled={page + 1 === pageCount} onClick={() => setFocused(order[pageStart + SEGMENTS_PER_PAGE])} />
                    </nav>
                ) : null}
            </div>
            <div ref={attachGrid} className={`drama-sg-grid ${aspectRatio === "16:9" || aspectRatio === "4:3" ? "is-landscape" : ""}`} role="listbox" aria-multiselectable aria-label="剧情段">
                {visibleSegments.map((segment, offset) => (
                    <SegmentCard
                        key={segment.id || segment.index}
                        segment={segment}
                        segmentShots={shotsBySegment.get(segment.index) || NO_SHOTS}
                        position={pageStart + offset + 1}
                        total={segments.length}
                        aspectRatio={aspectRatio}
                        castById={castById}
                        isSelected={selected.has(segment.index)}
                        focused={focused === segment.index}
                        busy={busy}
                        videoBlockedReason={videoBlockedReason}
                        reprocessing={reprocessing === segment.index}
                        defaultModelLabel={defaultVideoModel?.label}
                        actions={actions}
                        observeCard={observeCard}
                    />
                ))}
            </div>
            <div className="drama-kbd-hint" aria-label="键盘快捷键">
                <span>
                    <kbd>⌘</kbd>
                    <kbd>A</kbd>全选
                </span>
                <span>
                    <kbd>⌘</kbd>单击 多选
                </span>
                <span>
                    <kbd>⇧</kbd>单击 / <kbd>⇧</kbd>
                    <kbd>←</kbd>
                    <kbd>→</kbd> 连选
                </span>
                <span>
                    <kbd>X</kbd>/<kbd>空格</kbd>选中当前
                </span>
                <span>
                    <kbd>J</kbd>
                    <kbd>K</kbd>/方向键 切换
                </span>
                <span>
                    <kbd>Enter</kbd>打开
                </span>
                <span>
                    <kbd>Esc</kbd>取消选择
                </span>
            </div>
        </div>
    );
}
