import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { AlertCircle, Check, Film, Loader2 } from "lucide-react";
import { initialCutOutMs } from "@/lib/drama/episode-cut";

import type { DramaCast, DramaSegment } from "@/services/api/drama";

import { aspectRatioValue, CAST_KIND_LABEL, mediaBusy, MediaThumb, useResourceMediaUrl } from "../drama-shared";

// 剧情段的共用展示：状态、视频、生成依据（首帧 + 参考图）。分镜卡片与镜头弹窗共用，保证两处说法一致。

export function secondsLabel(ms: number) {
    const seconds = Math.round(ms / 100) / 10;
    return `${Number.isInteger(seconds) ? seconds : seconds.toFixed(1)}s`;
}

export function segmentCutDurationLabel(segment: DramaSegment) {
    if (!segment.videoResourceId) return "—";
    if (!segment.videoDurationMs) return segment.videoContentDurationMs ? `已标记 ${segment.videoContentDurationMs / 1000} 秒（素材实长待测）` : "素材实长待测";
    return `${initialCutOutMs(segment.videoDurationMs, segment.videoContentDurationMs) / 1000} 秒`;
}

export type SegmentTone = "idle" | "busy" | "ready" | "stale" | "failed" | "blocked";

/** 等待原因的短标签：取冒号或括号前的部分，完整原因放在提示里。 */
export function videoWaitLabel(wait: string) {
    return wait.split(/[：（]/)[0] || wait;
}

/** 剧情段当前处于哪一步，以及用户下一步该做什么。detail 是需要悬停查看的完整原因。 */
export function segmentState(segment: DramaSegment): { tone: SegmentTone; label: string; detail?: string } {
    if (segment.promptStatus === "review") return { tone: "blocked", label: "AI 新稿待采用", detail: segment.promptError };
    if (segment.promptStatus === "conflict") return { tone: "blocked", label: "提示词待核对", detail: segment.promptError };
    const writing = segment.promptStatus === "queued" || segment.promptStatus === "running";
    if (segment.promptStatus === "failed") return { tone: "failed", label: "提示词撰写失败" };
    // 视频已入库但尾帧等后处理失败：视频本身可看，重试只重新处理已有视频。
    if (segment.videoStatus === "failed") return segment.videoReprocessable ? { tone: "failed", label: "视频后处理失败" } : { tone: "failed", label: "视频生成失败" };
    // 撰写作业已排队但还没提交（同时生成数或账号上限已满）：显示真实原因，不冒充“撰写中”。
    if (writing && segment.promptJob?.status === "queued" && segment.promptJob.wait) return { tone: "blocked", label: videoWaitLabel(segment.promptJob.wait), detail: segment.promptJob.wait };
    if (writing) return { tone: "busy", label: "撰写提示词中" };
    if (segment.promptStatus === "none") return { tone: "idle", label: "待撰写提示词" };
    if (segment.promptStatus === "stale" && !segment.custom) return { tone: "stale", label: "提示词已过期" };
    // 已请求但调度还没提交：显示真实的等待原因，不冒充“生成中”。
    if (segment.videoStatus === "queued" && segment.videoWait) return { tone: "blocked", label: videoWaitLabel(segment.videoWait), detail: segment.videoWait };
    if (segment.videoStatus === "queued" && segment.videoJob?.status !== "running") return { tone: "busy", label: "排队提交中" };
    if (mediaBusy(segment.videoStatus)) {
        if (segment.request.firstFramePending) return { tone: "blocked", label: "等待上一段" };
        // 按班次出片的渠道会先候车，显示上游给出的真实阶段，而不是笼统的“生成中”。
        const stage = segment.videoJob?.status === "running" ? segment.videoJob.providerStage : undefined;
        return stage ? { tone: "busy", label: stage, detail: `上游进度：${stage}` } : { tone: "busy", label: "生成视频中" };
    }
    if (segment.videoStatus === "ready") return { tone: "ready", label: "视频已生成" };
    if (segment.videoStatus === "stale") return { tone: "stale", label: "视频需重新生成" };
    return { tone: "idle", label: "待生成视频" };
}

export function promptReady(segment: DramaSegment) {
    return Boolean(segment.videoPrompt.trim()) && (segment.promptStatus === "ready" || (segment.promptStatus === "stale" && segment.custom));
}

export function SegmentStatus({ segment }: { segment: DramaSegment }) {
    const state = segmentState(segment);
    return (
        <span className={`drama-sg-status is-${state.tone}`} title={state.detail}>
            {state.tone === "busy" ? (
                <Loader2 className="size-3 animate-spin" aria-hidden />
            ) : state.tone === "failed" ? (
                <AlertCircle className="size-3" aria-hidden />
            ) : state.tone === "ready" ? (
                <Check className="size-3" aria-hidden />
            ) : (
                <i aria-hidden />
            )}
            {state.label}
        </span>
    );
}

export function SegmentVideo({ segment, aspectRatio, className = "", previewResourceId }: { segment: DramaSegment; aspectRatio: string; className?: string; previewResourceId?: string }) {
    const viewable = segment.videoStatus === "ready" || segment.videoStatus === "stale" || segment.videoStatus === "failed";
    const resourceId = previewResourceId || (viewable ? segment.videoResourceId : undefined);
    const url = useResourceMediaUrl(resourceId, "playback");
    const state = segmentState(segment);
    return (
        <div className={`drama-sg-video ${className}${previewResourceId ? " is-preview" : ""}`} style={{ aspectRatio: aspectRatioValue(aspectRatio) }}>
            {url ? (
                <video key={url} src={url} controls playsInline preload="metadata" />
            ) : (
                <span className={`drama-sg-video-empty ${state.tone === "busy" ? "is-busy" : ""}`}>
                    <Film className="size-5" aria-hidden />
                    <span>{state.label}</span>
                    <small>{secondsLabel(segment.durationMs)} · 对白与音效由视频模型生成</small>
                </span>
            )}
        </div>
    );
}

/**
 * 生成依据：本段续接使用的正片尾帧和随请求发送的参考图。
 * 参考图编号与提示词里的“参考图N”一致；未附图的设定说明原因。
 */
/** 参考图未随请求发送的原因；与后端 prepareDramaSegment 的判断一致。 */
export function referenceMissingReason(segment: DramaSegment, cast: DramaCast | undefined, resourceId?: string) {
    if (cast?.imageStatus === "failed") return "参考图生成失败";
    if (mediaBusy(cast?.imageStatus || "")) return "参考图生成中";
    if (cast ? !cast.imageResourceId || cast.imageStatus !== "ready" : !resourceId) return "参考图未生成";
    // 生成方式未确定：视频模型不可用或时长超限，本段暂不能生成，原因见本段提示。
    if (!segment.request.operation) return "本段暂不能生成";
    if (segment.request.operation === "text_to_video") return "模型按文生视频生成，不收参考图";
    return segment.request.referenceLimited ? "超出每段参考图上限" : "超出模型参考图上限";
}

export function SegmentInputs({ segment, castById, compact = false, frameOnly = false, onOpenCast }: { segment: DramaSegment; castById: Map<string, DramaCast>; compact?: boolean; frameOnly?: boolean; onOpenCast?: (id: string) => void }) {
    const { request } = segment;
    const frameLabel = request.tailFrameAsReference ? "开场参考" : "首帧";
    const opening = segment.index === 0 ? "开场段" : "本段独立生成";
    const frameSource = request.firstFrameResourceId ? `第 ${segment.index} 段正片尾帧` : request.firstFramePending ? `等待第 ${segment.index} 段正片尾帧` : `${opening}，按提示词与参考图生成`;
    return (
        <div className={`drama-sg-inputs ${compact ? "is-compact" : ""}`}>
            <Tooltip title={`${frameLabel}：${frameSource}`} mouseEnterDelay={0.3}>
                <div className="drama-sg-input is-frame">
                    <span className="drama-sg-thumb is-frame">
                        {request.firstFrameResourceId ? <MediaThumb resourceId={request.firstFrameResourceId} alt="上一段正片尾帧" /> : <span className="drama-sg-thumb-empty">{request.firstFramePending ? "等待" : "开场"}</span>}
                        <em>{frameLabel}</em>
                    </span>
                    {compact ? null : (
                        <span className="drama-sg-input-text">
                            <b>{frameLabel}</b>
                            <small>{frameSource}</small>
                        </span>
                    )}
                </div>
            </Tooltip>
            {(frameOnly ? [] : request.references).map((ref) => {
                const cast = castById.get(ref.castId);
                const reason = ref.sent ? "" : referenceMissingReason(segment, cast, ref.resourceId);
                const body = (
                    <>
                        <span className={`drama-sg-thumb is-wide ${ref.sent ? "" : "is-missing"}`}>
                            {ref.resourceId || cast?.imageResourceId ? <MediaThumb resourceId={ref.resourceId || cast!.imageResourceId!} alt={ref.name} /> : <span className="drama-sg-thumb-empty">{CAST_KIND_LABEL[ref.kind]}</span>}
                            <em>{request.referenceAttachmentsOnly ? ref.name : ref.label.replace("参考图", "图")}</em>
                        </span>
                        {compact ? null : (
                            <span className="drama-sg-input-text">
                                <b>{ref.name}</b>
                                <small>
                                    {CAST_KIND_LABEL[ref.kind]} · {ref.sent ? "随请求发送" : `未附图：${reason}`}
                                </small>
                            </span>
                        )}
                    </>
                );
                return (
                    <Tooltip
                        key={ref.castId || ref.resourceId}
                        title={`${request.referenceAttachmentsOnly ? "" : `${ref.label} · `}${CAST_KIND_LABEL[ref.kind]} · ${ref.name}${ref.sent ? "" : `（未附图：${reason}，按文字设定生成）`}`}
                        mouseEnterDelay={0.3}
                    >
                        {onOpenCast && ref.castId ? (
                            <button type="button" className={`drama-sg-input ${ref.sent ? "" : "is-missing"}`} onClick={() => onOpenCast(ref.castId)}>
                                {body}
                            </button>
                        ) : (
                            <span className={`drama-sg-input ${ref.sent ? "" : "is-missing"}`}>{body}</span>
                        )}
                    </Tooltip>
                );
            })}
        </div>
    );
}
