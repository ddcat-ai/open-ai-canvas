import { inspectingPreview, previewOutput, replacementVerdict, isReplacement } from "./replication-verdict";
import { Button, Dropdown, Input } from "antd";
import { Clapperboard, CircleStop, Clock3, Columns2, Download, Film, LoaderCircle, MoreHorizontal, Pencil, Play, RefreshCw, Trash2, TriangleAlert, Upload } from "lucide-react";
import { PublishVideoDialog } from "./publish-video-dialog";
import { ReplicationOutputReview } from "./replication-output-review";
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { VideoPreviewDialog } from "@/components/video-preview-dialog";
import { VideoPlayer } from "@/components/video-player";
import { AppModal } from "@/components/ui/product/app-modal";
import { currentLocale, translate } from "@/i18n";
import { resourceFileUrl } from "@/services/api/resources";
import { downloadVideoReplicationComparison, type VideoReplicationProject } from "@/services/api/video-replication";
import { downloadBrowserMedia, resolveBrowserMediaDownloadHref } from "@/services/browser-download";

import { canCancelVideoGeneration, isActiveProject, isVideoGenerationStopped, VIDEO_SUBMITTING_STAGE, type EcommerceVideoState } from "./use-ecommerce-video";
import { VideoGeneratingCard } from "./video-generating";
import "./video-creative-review.css";
import "./video-segment-preview.css";
import type { ReplaceKind } from "./video-kinds";
import { videoResultFailure } from "./video-result-failure";

// 作品卡片上的类型名，中文与原来的「类型名 + 替换」拼接结果逐字一致。
const KIND_LABEL_KEYS: Record<ReplaceKind, string> = {
    model: "model",
    clothing: "clothing",
    face: "face",
    background: "background",
    product: "product",
    "precise-product": "preciseProduct",
    "precise-person": "precisePerson",
    combination: "combination",
};

type Filter = "all" | "running" | "done" | "failed";
type CardStatus = Exclude<Filter, "all"> | "waiting" | "stopped";

function statusOf(project: VideoReplicationProject): CardStatus {
    const output = previewOutput(project);
    const blocked = output && (output.status === "quality_failed" || replacementVerdict(project, output));
    if (isVideoGenerationStopped(project)) return isActiveProject(project) ? "running" : output && !blocked ? "done" : "stopped";
    // 后台已标记失败：直接报错，不再显示生成中等待（即使上一版成片还在，也先告诉用户这次失败了）。
    if (project.status === "failed") return "failed";
    if (project.status === "analyzed" && project.paused && project.execution && !project.execution.approved) return "waiting";
    if (isActiveProject(project)) return "running";
    if (output) return blocked ? "failed" : "done";
    if (project.error) return "failed";
    // 一键生成被暂停（自动续接下一段失败、预算不足等）：后台已经给出原因，按失败展示。
    if (project.parameters.auto && project.paused && project.pauseReason) return "failed";
    // 分析完但没有在跑的任务（旧版两步式项目等待确认、自动提交被中断）：不是生成中，允许用户直接开始生成。
    return "waiting";
}

/** 筛选归类：等待开始的作品算在「进行中」里。 */
function filterOf(project: VideoReplicationProject): Exclude<Filter, "all"> {
    const status = statusOf(project);
    if (status === "stopped") return "failed";
    return status === "waiting" ? "running" : status;
}

function kindLabel(project: VideoReplicationProject) {
    const mode = project.parameters.replaceMode;
    if (project.parameters.viralSource) return "爆款策划";
    if (!mode) return translate("ecommerceVideo.results.kind.hot");
    // 跳舞项目的标题由后端按中文生成，这里按原标题识别。
    return mode === "model" && project.title.startsWith("跳舞") ? translate("ecommerceVideo.kinds.dance.label") : translate(`ecommerceVideo.results.kind.${KIND_LABEL_KEYS[mode] || "product"}`);
}

function timeLabel(value: string) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "";
    const today = new Date();
    const time = date.toLocaleTimeString(currentLocale(), { hour: "2-digit", minute: "2-digit" });
    return date.toDateString() === today.toDateString() ? translate("ecommerceVideo.results.today", { time }) : `${date.getMonth() + 1}/${date.getDate()} ${time}`;
}

function durationLabel(seconds: number) {
    if (!Number.isFinite(seconds) || seconds <= 0) return "";
    const total = Math.round(seconds);
    return `${Math.floor(total / 60)}:${String(total % 60).padStart(2, "0")}`;
}

const SEGMENT_FAILURE_REASONS: Record<string, string> = {
    review: "模型服务未通过本段内容的安全审核。上游未说明具体是哪项输入，请检查本段提示词和参考素材。",
    text_review: "本段提示词未通过安全审核，请修改涉及审核的内容。",
    image_review: "本段图片素材未通过安全审核。上游未指出具体图片，请检查参考图和上一段尾帧。",
    video_review: "本段参考视频未通过安全审核，请检查参考视频。",
    audio_review: "本段参考音频未通过安全审核，请检查参考音频。",
    output_review: "本段生成的视频未通过安全审核，请调整本段描述。",
    portrait: "模型服务因疑似真人形象拒绝生成，请检查肖像素材及使用授权。",
    tail_frame: "无法读取上一段尾帧，请重试本段。",
    credits: "可用积分不足，请检查余额后重试。",
    temporary: "模型服务暂时不可用，请稍后重试本段。",
    unknown: "模型未能完成本段生成，暂无更具体的原因。可以检查提示词后重试。",
};

function segmentBilling(failure: NonNullable<NonNullable<VideoReplicationProject["viralRecovery"]>["failure"]>) {
    if (failure.billingStatus === "refunded") return failure.refundCredits ? `本段已退回 ${failure.refundCredits.toLocaleString(currentLocale())} 积分` : "本段费用已退回";
    if (failure.billingStatus === "not_charged") return "本次提交未扣积分";
    if (failure.billingStatus === "settled") return "本段费用已结算";
    return "本段费用正在核对";
}

function ViralRetryDialog({ failure, onRetry, onClose }: { failure: NonNullable<NonNullable<VideoReplicationProject["viralRecovery"]>["failure"]>; onRetry: (prompt: string) => Promise<void>; onClose: () => void }) {
    const [prompt, setPrompt] = useState(failure.prompt);
    const [error, setError] = useState("");
    const [submitting, setSubmitting] = useState(false);
    const inFlight = useRef(false);
    const needsEdit = failure.reason === "portrait" || failure.reason === "review" || failure.reason.endsWith("_review");
    const submit = async () => {
        if (inFlight.current) return;
        inFlight.current = true;
        setSubmitting(true);
        setError("");
        try {
            await onRetry(prompt.trim());
            onClose();
        } catch {
            setError("本段暂未开始生成。请关闭窗口查看作品的最新状态后再试。");
        } finally {
            inFlight.current = false;
            setSubmitting(false);
        }
    };
    return (
        <AppModal
            open
            title={`重试第 ${failure.number} 段`}
            onCancel={onClose}
            onOk={() => void submit()}
            okText="确认重试"
            cancelText="取消"
            confirmLoading={submitting}
            closable={!submitting}
            keyboard={!submitting}
            cancelButtonProps={{ disabled: submitting }}
            okButtonProps={{ disabled: !prompt.trim() || (needsEdit && prompt.trim() === failure.prompt.trim()) }}
        >
            <div className="ecv-segment-retry">
                <p>从第 {failure.number} 段继续，后续片段按当前模型价格计费。已完成的片段会直接复用。</p>
                {failure.number > 1 && <p>使用上一段的尾帧衔接，具体方式取决于模型能力。</p>}
                {needsEdit && <p>{SEGMENT_FAILURE_REASONS[failure.reason]}</p>}
                <label>
                    <span>本段提示词</span>
                    <Input.TextArea value={prompt} autoSize={{ minRows: 4, maxRows: 9 }} disabled={submitting} onChange={(event) => setPrompt(event.target.value)} />
                </label>
                {error && <p role="alert">{error}</p>}
            </div>
        </AppModal>
    );
}

/**
 * 作品卡片预览：作品区一次会渲染几十张卡片，每张都挂完整播放器会同时拉取视频元数据并做音轨探测，
 * 卡片长时间转圈。这里先只在卡片进入可视区域后用原生 video 取首帧，点击播放时才挂完整播放器。
 */
function ResultPreview({ src, title, onInlinePlay }: { src: string; title: string; onInlinePlay?: () => void }) {
    const { t } = useTranslation();
    const holder = useRef<HTMLButtonElement>(null);
    const [visible, setVisible] = useState(false);
    const [playing, setPlaying] = useState(false);
    const [duration, setDuration] = useState("");
    useEffect(() => {
        setPlaying(false);
        setDuration("");
    }, [src]);
    useEffect(() => {
        const element = holder.current;
        if (visible || !element) return;
        if (typeof IntersectionObserver === "undefined") {
            setVisible(true);
            return;
        }
        const observer = new IntersectionObserver(
            (entries) => {
                if (entries.some((entry) => entry.isIntersecting)) {
                    setVisible(true);
                    observer.disconnect();
                }
            },
            { rootMargin: "200px 0px" },
        );
        observer.observe(element);
        return () => observer.disconnect();
    }, [visible, playing]);
    if (playing && onInlinePlay) return <VideoPlayer className="ecv-result-player" src={src} title={title} autoPlay compactControls />;

    return (
        <>
            <button
                ref={holder}
                type="button"
                className="ecv-result-poster"
                aria-label={t("ecommerceVideo.results.play")}
                onClick={() => {
                    onInlinePlay?.();
                    setPlaying(true);
                }}
            >
                {visible ? <video src={`${src}#t=0.1`} preload="metadata" muted playsInline onLoadedMetadata={(event) => setDuration(durationLabel(event.currentTarget.duration))} /> : null}
                <span className="ecv-result-poster-play">
                    <Play size={22} fill="currentColor" />
                </span>
                {duration ? <span className="ecv-result-poster-time">{duration}</span> : null}
            </button>
            {!onInlinePlay && <VideoPreviewDialog open={playing} src={src} title={title} onClose={() => setPlaying(false)} />}
        </>
    );
}

function ResultCard({ project, state, gallery = false }: { project: VideoReplicationProject; state: EcommerceVideoState; gallery?: boolean }) {
    const { t } = useTranslation();
    const preview = inspectingPreview(project);
    const output = preview || previewOutput(project);
    const status = statusOf(project);
    const verdict = status === "failed" && output ? replacementVerdict(project, output) : undefined;
    const finalReady = status === "done" && !!output;
    const archive = Boolean(verdict && (output?.status === "succeeded" || output?.archived));
    // A retained render may be downloaded without passing the publishing gate.
    const downloadable = !!preview || finalReady || (!!output && status === "failed" && isReplacement(project));
    const videoFile = output && {
        storageKey: `resource:${output.resourceId}`,
        fileName: `${(project.title || t("ecommerceVideo.results.untitled")).replace(/[\\/:*?"<>|]/g, "-")}.mp4`,
    };
    const [publishing, setPublishing] = useState(false);
    const [reviewOpen, setReviewOpen] = useState(false);
    const [downloadMode, setDownloadMode] = useState<"video" | "comparison" | null>(null);
    const [downloadError, setDownloadError] = useState("");
    const [cancelOpen, setCancelOpen] = useState(false);
    const [canceling, setCanceling] = useState(false);
    const [cancelError, setCancelError] = useState("");
    const [retryOpen, setRetryOpen] = useState(false);
    const [segmentSelection, setSegmentSelection] = useState<{ number: number; ready: boolean }>();
    const cancelRequest = useRef(false);
    const downloadRequest = useRef<AbortController | null>(null);
    useEffect(() => () => downloadRequest.current?.abort(), []);
    const download = async (mode: "video" | "comparison") => {
        if (!downloadable || !output || !videoFile || downloadRequest.current) return;
        const controller = new AbortController();
        downloadRequest.current = controller;
        setDownloadMode(mode);
        setDownloadError("");
        try {
            if (mode === "video") await downloadBrowserMedia(videoFile);
            else await downloadVideoReplicationComparison(project.id, output.id, controller.signal);
        } catch (error) {
            if (!controller.signal.aborted) setDownloadError(error instanceof Error ? error.message : t("ecommerceVideo.results.downloadFailed"));
        } finally {
            downloadRequest.current = null;
            setDownloadMode(null);
        }
    };
    const reference = project.assets.find((asset) => asset.category === "reference_video" && asset.isPrimary) || project.assets.find((asset) => asset.category === "reference_video");
    const downloadMenu =
        downloadable && videoFile ? (
            <Dropdown
                trigger={["click"]}
                placement="topRight"
                onOpenChange={(open) => {
                    // Resolve just the signed address. A click joins this request or uses its scoped cache.
                    if (open) void resolveBrowserMediaDownloadHref(videoFile).catch(() => undefined);
                }}
                menu={{
                    items: [
                        { key: "video", label: t("ecommerceVideo.results.download"), icon: <Download size={15} /> },
                        { key: "comparison", label: t("ecommerceVideo.results.downloadComparison"), icon: <Columns2 size={15} />, disabled: !reference?.resourceId },
                    ],
                    onClick: ({ key }) => void download(key === "comparison" ? "comparison" : "video"),
                }}
            >
                <Button size="small" type="text" aria-label={t("ecommerceVideo.results.download")} aria-haspopup="menu" title={t("ecommerceVideo.results.download")} icon={<Download size={16} />} loading={!!downloadMode} disabled={!!downloadMode}>
                    {gallery ? t("ecommerceVideo.results.download") : null}
                </Button>
            </Dropdown>
        ) : null;
    const failure = status === "failed" ? videoResultFailure(project) : undefined;
    const recovery = project.viralRecovery;
    const segmentFailure = status === "failed" ? recovery?.failure : undefined;
    const completedSegments = recovery?.completed ?? [];
    const stopped = isVideoGenerationStopped(project);
    const runningSegments = status === "running" && !stopped && project.status === "generating";
    const composing = !!recovery && status === "running" && !stopped && project.status === "composing";
    const activeNumber = runningSegments && recovery && completedSegments.length < recovery.total ? completedSegments.length + 1 : undefined;
    const segmentNumbers = recovery ? Array.from({ length: recovery.total }, (_, index) => index + 1) : [];
    useEffect(() => {
        if (output?.resourceId) setSegmentSelection(undefined);
    }, [output?.resourceId]);
    const selectedNumber = segmentSelection && (!(composing || finalReady) || segmentSelection.ready) ? segmentSelection.number : undefined;
    const previewNumber =
        selectedNumber === 0 && !(composing || finalReady) ? (activeNumber ?? completedSegments.at(-1)?.number) : (selectedNumber ?? (composing || finalReady ? 0 : (activeNumber ?? completedSegments.at(-1)?.number ?? segmentFailure?.number)));
    const segment = completedSegments.find((item) => item.number === previewNumber);
    const segmentStatus = (number: number) => {
        if (completedSegments.some((item) => item.number === number)) return "ready";
        if (number === segmentFailure?.number) return "failed";
        return number === activeNumber ? "generating" : "waiting";
    };
    const previewStatus = previewNumber === 0 && composing ? "composing" : previewNumber ? segmentStatus(previewNumber) : "waiting";
    const showSegmentStatus = !segment && (Boolean(previewNumber) || previewStatus === "composing");
    const segmentTitle = (number: number) => t("ecommerceVideo.results.segments.number", { number });
    const stitchTitle = finalReady ? "完整成片" : t("ecommerceVideo.results.segments.stitch");
    const retrySegment = segmentFailure ? (
        <Button size="small" icon={<RefreshCw size={13} />} onClick={() => setRetryOpen(true)}>
            重试第 {segmentFailure.number} 段
        </Button>
    ) : null;
    const canCancel = canCancelVideoGeneration(project, Boolean(cancelError));
    const confirmCancel = async () => {
        if (cancelRequest.current) return;
        cancelRequest.current = true;
        setCanceling(true);
        setCancelError("");
        try {
            await state.cancel(project);
            setCancelOpen(false);
        } catch (error) {
            setCancelError(error instanceof Error ? error.message : "取消未完成，请重试");
        } finally {
            cancelRequest.current = false;
            setCanceling(false);
        }
    };
    const portrait = (project.parameters.ratio || "9:16").split(":").map(Number);
    const aspect = portrait[0] && portrait[1] ? `${portrait[0]} / ${portrait[1]}` : "9 / 16";
    return (
        <article className={`ecv-result is-${status}`} data-landscape={portrait[0] / portrait[1] >= 1.5}>
            <header className="ecv-result-head">
                {gallery ? (
                    <strong className="ecv-result-title" title={project.title}>
                        {project.title || kindLabel(project)}
                    </strong>
                ) : null}
                <span className="ecv-result-kind">{kindLabel(project)}</span>
                {project.spentCredits > 0 ? <span className="ecv-result-cost">{t("ecommerceVideo.results.cost", { credits: project.spentCredits.toLocaleString(currentLocale(), { maximumFractionDigits: 3 }) })}</span> : null}
                {isReplacement(project) && project.updatedAt ? (
                    <time dateTime={project.updatedAt} title={`创建于 ${timeLabel(project.createdAt)}`}>{timeLabel(project.updatedAt)} 更新</time>
                ) : (
                    <time dateTime={project.createdAt}>{timeLabel(project.createdAt)}</time>
                )}
            </header>
            {segmentFailure ? (
                <div className="ecv-segment-failure" role="alert">
                    <TriangleAlert size={15} aria-hidden />
                    <div>
                        <strong>第 {segmentFailure.number} 段未完成</strong>
                        <p>{SEGMENT_FAILURE_REASONS[segmentFailure.reason] ?? SEGMENT_FAILURE_REASONS.unknown}</p>
                        <p>{segmentBilling(segmentFailure)}。</p>
                    </div>
                </div>
            ) : null}
            {!segmentFailure || segment || output || showSegmentStatus ? (
                <div className="ecv-result-media" style={{ aspectRatio: aspect }}>
                    {segment ? (
                        <ResultPreview key={segment.resourceId} src={resourceFileUrl(segment.resourceId)} title={segmentTitle(segment.number)} onInlinePlay={() => setSegmentSelection({ number: segment.number, ready: true })} />
                    ) : showSegmentStatus && (previewStatus === "generating" || previewStatus === "composing") ? (
                        <VideoGeneratingCard
                            project={project}
                            segment={{
                                title: previewNumber ? segmentTitle(previewNumber) : stitchTitle,
                                detail: t(`ecommerceVideo.results.segments.${previewStatus}`),
                                composing: previewStatus === "composing",
                            }}
                        />
                    ) : showSegmentStatus ? (
                        <div className="ecv-segment-stage" role="status" data-state={previewStatus} key={previewStatus}>
                            {previewStatus === "failed" ? <TriangleAlert size={24} aria-hidden /> : <Clock3 size={24} aria-hidden />}
                            <strong>{segmentTitle(previewNumber!)}</strong>
                            <span>{t(`ecommerceVideo.results.segments.${previewStatus}`)}</span>
                        </div>
                    ) : status === "running" && !preview ? (
                        // 生成中只显示生视频动画与真实阶段文案，不展示用户上传的参考素材。
                        <VideoGeneratingCard key={project.parameters.submissionId || project.id} project={project} />
                    ) : output ? (
                        // 统一播放器的紧凑控件：不出现浏览器原生的下载 / 倍速 / 画中画菜单，下载走卡片底栏。
                        <ResultPreview src={resourceFileUrl(output.resourceId)} title={project.title || t("ecommerceVideo.results.untitled")} />
                    ) : reference ? (
                        <ResultPreview src={resourceFileUrl(reference.resourceId)} title={t("ecommerceVideo.results.referenceVideo")} />
                    ) : (
                        <Clapperboard size={28} />
                    )}
                    {stopped ? (
                        <div className="ecv-result-banner" role="status">
                            <CircleStop size={14} aria-hidden />
                            <span>
                                <strong>已停止后续生成</strong>
                                {status === "running" ? " · 已提交的任务可能继续完成" : ""}
                            </span>
                        </div>
                    ) : null}
                    {failure && !segmentFailure && !verdict ? (
                        <div className="ecv-result-banner is-failed">
                            <TriangleAlert size={14} />
                            <span>
                                <strong>{t(failure.titleKey)}</strong>
                                {failure.detail ? ` · ${failure.detail}` : ""}
                            </span>
                        </div>
                    ) : null}
                    {status === "waiting" ? (
                        <div className="ecv-result-banner">
                            <span>
                                <strong>{t("ecommerceVideo.results.notStarted")}</strong>
                                {project.stage && project.stage !== VIDEO_SUBMITTING_STAGE ? ` · ${project.stage}` : ""}
                            </span>
                            <Button size="small" type="primary" icon={<Play size={12} />} onClick={() => void state.regenerate(project)}>
                                {project.paused && project.execution && !project.execution.approved ? "查看方案与费用" : t("ecommerceVideo.results.start")}
                            </Button>
                        </div>
                    ) : null}
                </div>
            ) : null}
            {preview ? <span className="ecv-preview-note" role="status">已生成 · 正在核对替换效果</span> : null}
            {segmentNumbers.length > 0 && recovery ? (
                <div className="ecv-segment-picker">
                    <span role="status">
                        {t("ecommerceVideo.generating.segmentsDone", { done: completedSegments.length, total: recovery.total })}
                        {segment && project.parameters.audioMode === "keep" ? " · 分段预览不含回填原声，请播放完整成片" : ""}
                        {composing ? ` · ${t("ecommerceVideo.results.segments.composing")}` : ""}
                    </span>
                    <div className="ecv-segment-options" role="group" aria-label={t("ecommerceVideo.generating.steps.generate")}>
                        {segmentNumbers.map((number) => {
                            const state = segmentStatus(number);
                            const Icon = state === "ready" ? Play : state === "failed" ? TriangleAlert : state === "generating" ? LoaderCircle : Clock3;
                            const title = segmentTitle(number);
                            const label = `${title} · ${t(`ecommerceVideo.results.segments.${state}`)}`;
                            return (
                                <Button
                                    key={number}
                                    size="small"
                                    type={state !== "ready" && previewNumber === number ? "default" : "text"}
                                    className="ecv-segment-step"
                                    data-complete={state === "ready"}
                                    aria-pressed={previewNumber === number}
                                    aria-label={label}
                                    title={label}
                                    icon={<Icon size={13} aria-hidden className={state === "generating" ? "ecv-segment-spin" : undefined} />}
                                    onClick={() => setSegmentSelection({ number, ready: state === "ready" })}
                                >
                                    {title}
                                </Button>
                            );
                        })}
                        <Button
                            size="small"
                            type={composing && previewNumber === 0 ? "default" : "text"}
                            className="ecv-segment-step"
                            data-complete={finalReady}
                            aria-pressed={previewNumber === 0}
                            disabled={!composing && !finalReady}
                            title={!composing && !finalReady ? t("ecommerceVideo.results.segments.stitchWaiting") : undefined}
                            icon={composing ? <LoaderCircle size={13} aria-hidden className="ecv-segment-spin" /> : <Film size={13} aria-hidden />}
                            onClick={() => setSegmentSelection({ number: 0, ready: finalReady })}
                        >
                            {stitchTitle}
                        </Button>
                    </div>
                </div>
            ) : null}
            {output?.quality?.creative && (
                <details className="ecv-creative-review" open={output.quality.creative.status !== "passed"}>
                    <summary>{output.quality.creative.status === "passed" ? "成片内容检查完成" : output.quality.creative.status === "deviated" ? "成片有待核对的片段" : "成片内容尚未核实"}</summary>
                    <p>{output.quality.creative.detail}</p>
                    {(output.quality.creative.issues || []).map((issue, index) => (
                        <div key={index}>
                            <strong>
                                {issue.start}–{issue.end} 秒 · {issue.dimension === "sound" ? "声音" : issue.dimension === "product" ? "商品" : issue.dimension === "story" ? "剧情" : "画面"}
                            </strong>
                            <p>策划：{issue.expected}</p>
                            <p>成片：{issue.observed}</p>
                            <p>建议：{issue.suggestion}</p>
                        </div>
                    ))}
                </details>
            )}
            <footer className="ecv-result-actions">
                {retrySegment}
                {gallery ? (
                    <>
                        <Button size="small" type="text" icon={<Pencil size={13} />} onClick={() => state.edit(project)}>
                            {t("ecommerceVideo.results.edit")}
                        </Button>
                        {canCancel ? (
                            <Button size="small" type="text" className="ecv-cancel-action" icon={<CircleStop size={13} />} onClick={() => setCancelOpen(true)}>
                                取消生成
                            </Button>
                        ) : null}
                        <span className="ecv-result-spacer" />
                        {downloadMenu}
                        <Dropdown
                            trigger={["click"]}
                            menu={{
                                items: [
                                    ...(!segmentFailure ? [{ key: "regenerate", label: t("ecommerceVideo.results.regenerate"), icon: <RefreshCw size={14} />, disabled: status === "running" }] : []),
                                    ...(finalReady ? [{ key: "publish", label: "上传作品", icon: <Upload size={14} /> }] : []),
                                    { key: "remove", label: t("common.delete"), icon: <Trash2 size={14} />, danger: true, disabled: status === "running" },
                                ],
                                onClick: ({ key }) => {
                                    if (key === "regenerate") void state.regenerate(project);
                                    else if (key === "publish") setPublishing(true);
                                    else if (key === "remove") state.remove(project);
                                },
                            }}
                        >
                            <Button size="small" type="text" aria-label="作品操作" icon={<MoreHorizontal size={16} />} />
                        </Dropdown>
                    </>
                ) : (
                    <>
                        {project.parameters.viralSource ? null : (
                            <Button size="small" type="text" icon={<Pencil size={13} />} onClick={() => state.edit(project)}>
                                {t("ecommerceVideo.results.edit")}
                            </Button>
                        )}
                        {!segmentFailure && (
                            <Button size="small" type="text" icon={<RefreshCw size={13} />} disabled={status === "running"} onClick={() => void state.regenerate(project)}>
                                {t("ecommerceVideo.results.regenerate")}
                            </Button>
                        )}
                        {canCancel ? (
                            <Button size="small" type="text" className="ecv-cancel-action" icon={<CircleStop size={13} />} onClick={() => setCancelOpen(true)}>
                                取消生成
                            </Button>
                        ) : null}
                        <span className="ecv-result-spacer" />
                        {finalReady ? (
                            <Button size="small" type="text" icon={<Upload size={13} />} onClick={() => setPublishing(true)}>
                                上传作品
                            </Button>
                        ) : null}
                        {downloadMenu}
                        <Button size="small" type="text" danger aria-label={t("common.delete")} icon={<Trash2 size={14} />} disabled={status === "running"} onClick={() => state.remove(project)} />
                    </>
                )}
            </footer>
            {retryOpen && segmentFailure && <ViralRetryDialog key={segmentFailure.attemptId} failure={segmentFailure} onRetry={(prompt) => state.retrySegment(project, prompt)} onClose={() => setRetryOpen(false)} />}
            {output && isReplacement(project) && (finalReady || verdict) && (
                <Button type="text" size="small" onClick={() => setReviewOpen(true)}>
                    核对替换效果
                </Button>
            )}
            {reviewOpen && output && (
                <ReplicationOutputReview
                    key={output.resourceId}
                    onSaveArchive={archive ? () => void download("video") : undefined}
                    savingArchive={!!downloadMode}
                    onEditPart={async (part) => {
                        if (await state.edit(project, part)) setReviewOpen(false);
                    }}
                    project={project}
                    output={output}
                    onClose={() => setReviewOpen(false)}
                />
            )}
            {canCancel || cancelOpen ? (
                <AppModal
                    open={cancelOpen}
                    centered
                    width="min(520px, calc(100vw - 32px))"
                    title="取消这次生成？"
                    classNames={{ header: "sr-only" }}
                    footer={null}
                    closable={!canceling}
                    keyboard={!canceling}
                    mask={{ closable: !canceling }}
                    onCancel={() => !cancelRequest.current && setCancelOpen(false)}
                    className="ecv-cancel-modal"
                >
                    <div className="ecv-cancel-dialog">
                        <div className="ecv-cancel-dialog-icon" aria-hidden="true">
                            <CircleStop size={22} />
                        </div>
                        <div className="ecv-cancel-dialog-copy">
                            <h3 aria-hidden>取消这次生成？</h3>
                            <p>停止后续片段的自动提交，并尝试取消尚未执行的任务。</p>
                            <p>已提交上游的任务可能继续完成，费用按实际执行情况结算；已生成的结果会保留。</p>
                            {cancelError ? (
                                <p role="alert">
                                    {cancelError}
                                    {stopped ? "。后续自动生成已停止，可重试取消剩余任务。" : "。请重试。"}
                                </p>
                            ) : null}
                        </div>
                        <div className="ecv-cancel-dialog-actions">
                            <Button onClick={() => setCancelOpen(false)} disabled={canceling}>
                                {stopped ? "关闭" : "继续生成"}
                            </Button>
                            <Button type="primary" loading={canceling} onClick={() => void confirmCancel()}>
                                确认取消
                            </Button>
                        </div>
                    </div>
                </AppModal>
            ) : null}
            {publishing && output && finalReady ? (
                <PublishVideoDialog
                    source={{
                        resourceId: output.resourceId,
                        title: project.title,
                        model: project.parameters.modelLabel || project.parameters.model,
                        prompt: project.prompt,
                        references: project.assets.filter((asset) => asset.category.endsWith("_image")).map((asset) => asset.resourceId),
                        referenceVideoId: reference?.resourceId,
                        referenceCategories: project.assets.filter((asset) => asset.category.endsWith("_image")).map((asset) => asset.category),
                        replaceMode: project.parameters.replaceMode,
                    }}
                    onClose={() => setPublishing(false)}
                />
            ) : null}
            {downloadMode ? (
                <p role="status" className="ecv-hint">
                    {t(downloadMode === "comparison" ? "ecommerceVideo.results.creatingComparison" : "ecommerceVideo.results.preparingDownload")}
                </p>
            ) : null}
            {downloadError ? (
                <p role="alert" className="ecv-hint">
                    {downloadError}
                </p>
            ) : null}
        </article>
    );
}

function VideoResultsGrid({ projects, state, gallery }: { projects: VideoReplicationProject[]; state: EcommerceVideoState; gallery?: boolean }) {
    const grid = useRef<HTMLDivElement>(null);
    useLayoutEffect(() => {
        const element = grid.current;
        if (!element) return;
        const cards = Array.from(element.querySelectorAll<HTMLElement>(".ecv-result"));
        let frame = 0;
        const measure = () => {
            const styles = getComputedStyle(element);
            const row = parseFloat(styles.gridAutoRows);
            const gap = parseFloat(styles.rowGap);
            const sizes = cards.map((card) => Math.ceil((card.getBoundingClientRect().height + gap) / (row + gap)));
            cards.forEach((card, index) => {
                const cell = card.parentElement!;
                const span = `span ${sizes[index]}`;
                if (cell.style.gridRowEnd !== span) cell.style.gridRowEnd = span;
            });
        };
        const observer = new ResizeObserver(() => {
            cancelAnimationFrame(frame);
            frame = requestAnimationFrame(measure);
        });
        cards.forEach((card) => observer.observe(card));
        measure();
        return () => {
            observer.disconnect();
            cancelAnimationFrame(frame);
        };
    }, [projects]);
    return (
        <div className="ecv-results-grid" ref={grid}>
            {projects.map((project) => (
                <div className="ecv-result-cell" key={project.id}>
                    <ResultCard key={project.parameters.submissionId || project.id} project={project} state={state} gallery={gallery} />
                </div>
            ))}
        </div>
    );
}

/** pending：电商模式在提交 / 识别 / 写脚本期间放在最前面的等待卡（项目还没建出来）。 */
export function EcommerceVideoResults({ state, pending, emptyDescription, gallery, replicationHistory }: { state: EcommerceVideoState; pending?: ReactNode; emptyDescription?: string; gallery?: boolean; replicationHistory?: boolean }) {
    const { t } = useTranslation();
    const [filter, setFilter] = useState<Filter>("all");
    const counts = useMemo(() => {
        const result = { all: state.projects.length, running: 0, done: 0, failed: 0 };
        for (const project of state.projects) result[filterOf(project)] += 1;
        return result;
    }, [state.projects]);
    const title = replicationHistory ? "复刻记录" : t("ecommerceVideo.results.title");
    const visible = filter === "all" ? state.projects : state.projects.filter((project) => filterOf(project) === filter);
    const tabs: Array<{ value: Filter; label: string }> = [
        { value: "all", label: t("ecommerceVideo.results.filters.all") },
        { value: "running", label: t("ecommerceVideo.results.filters.running") },
        { value: "done", label: counts.done ? t("ecommerceVideo.results.filters.doneCount", { count: counts.done }) : t("ecommerceVideo.results.filters.done") },
        { value: "failed", label: state.projects.some((project) => isVideoGenerationStopped(project) || isReplacement(project)) ? "未完成" : t("ecommerceVideo.results.filters.failed") },
    ];
    return (
        <section className="commerce-output-gallery ecv-results" aria-label={title}>
            <header className="ecv-results-head">
                <h2>
                    {title}
                    {replicationHistory ? (
                        counts.all > 0 && !state.loadingProjects ? <small>共 {counts.all} 条</small> : null
                    ) : (
                        <small>{t("ecommerceVideo.results.completedCount", { count: counts.done })}</small>
                    )}
                </h2>
                <nav className="ecv-filter" aria-label={t("ecommerceVideo.results.filterLabel")}>
                    {tabs.map((tab) => (
                        <button key={tab.value} type="button" aria-pressed={filter === tab.value} onClick={() => setFilter(tab.value)}>
                            {tab.label}
                        </button>
                    ))}
                </nav>
            </header>
            <div className="ecv-results-scroll" data-canvas-wheel-scroll>
                {pending && filter !== "done" && filter !== "failed" ? <div className="ecv-results-pending">{pending}</div> : null}
                {state.loadingProjects ? (
                    pending ? null : (
                        <p className="ecv-empty">{t("ecommerceVideo.results.loading")}</p>
                    )
                ) : visible.length ? (
                    <VideoResultsGrid projects={visible} state={state} gallery={gallery} />
                ) : pending ? null : (
                    <div className="ecv-empty">
                        <Clapperboard size={28} />
                        <strong>{filter === "all" ? t("ecommerceVideo.results.empty") : t("ecommerceVideo.results.noMatch")}</strong>
                        <span>{emptyDescription || t("ecommerceVideo.results.emptyHint")}</span>
                    </div>
                )}
                {visible.length ? <p className="ecv-end">{t("ecommerceVideo.results.end")}</p> : null}
            </div>
        </section>
    );
}
