import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { App, Button, Dropdown, Input, InputNumber, Popover, Select } from "antd";
import { CachedResourceImage } from "@/components/cached-resource-image";
import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { AlertTriangle, Box, Brush, Check, ChevronDown, ChevronLeft, ChevronRight, Copy, Film, Info, Loader2, MessageCircle, Pencil, Play, Plus, RotateCcw, Trash2, X, PenLine } from "lucide-react";

import { AppModal } from "@/components/ui/product/app-modal";
import { TRANSITION_LABEL } from "@/lib/drama/storyboard";
import type { DramaCast, DramaEpisodeDetail, DramaModelChoice, DramaSegment, DramaSegmentReferencePatch, DramaShot, DramaShotPatch, DramaTake, DramaTransition } from "@/services/api/drama";
import { ReferenceBoard } from "./segment-references";
import { SegmentPromptRewrite } from "./segment-prompt-rewrite";
import { dramaChoiceKey, dramaVideoResolutionValue } from "@/lib/drama/model-choice";
import { formatVideoResolutionLabel } from "@/lib/video-generation-options";

import { DramaModelPicker, useDramaModelCatalog } from "../drama-model-picker";
import { useEffectiveConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import { dramaSegmentQuoteMissing, dramaSegmentVideoRequirements, dramaVideoOptionFor, SEGMENT_NO_QUOTE_HINT } from "./segment-quote";

import { CAST_KIND_LABEL, formatCredits, mediaBusy, MediaThumb } from "../drama-shared";
import { promptReady, secondsLabel, segmentCutDurationLabel, segmentVideoFailureLabel, SegmentStatus, SegmentVideo, videoWaitLabel } from "./segment-parts";
import { DramaTakeList, shortModelName } from "./take-list";
import { CanvasResourceMentionTextarea } from "@/components/canvas/canvas-resource-mention-textarea";
import { buildDramaPromptReferences, DRAMA_ASSET_KIND_LABEL, DRAMA_IMAGE_REFERENCE_TOKEN } from "@/lib/drama/asset-references";
import "./asset-kind.css";

const SHOT_SIZES = ["特写", "近景", "中景", "全景", "远景"];
const CAMERAS = ["固定", "推", "拉", "摇", "横移", "跟", "环绕", "升降", "手持"];

const PROMPT_NOTICE: Record<DramaSegment["promptStatus"], string> = {
    none: "还没有撰写本段视频提示词",
    queued: "排队撰写中…",
    running: "正在撰写本段视频提示词…",
    ready: "",
    stale: "本段内容已变化，请核对并保存提示词，也可选择 AI 重新撰写",
    conflict: "分镜与提示词需要核对",
    review: "AI 新稿待采用",
    failed: "撰写失败",
    skipped: "已撤出撰写队列，可重新提交",
};

const OPERATION_LABEL: Record<DramaSegment["request"]["operation"], string> = {
    image_to_video: "图生视频（上一段尾帧作首帧）",
    reference_to_video: "参考图生视频",
    text_to_video: "文生视频",
    "": "未确定",
};

type Props = {
    detail?: DramaEpisodeDetail;
    segmentIndex?: number;
    focusPrompt?: boolean;
    shotId?: string;
    castById: Map<string, DramaCast>;
    aspectRatio: string;
    busy: boolean;
    videoBlockedReason?: string;
    writing: boolean;
    onClose: () => void;
    onNavigate: (segmentIndex: number, shotId?: string) => void;
    onPatchShot: (shot: DramaShot, patch: DramaShotPatch) => void;
    /** 在镜头前后插入空镜头；不传时不显示插入入口。 */
    onInsertShot?: (shot: DramaShot, position: "before" | "after") => void;
    /** 删除镜头，撤销由片场页面统一处理。 */
    onDeleteShot?: (shot: DramaShot) => void;
    onDiscussShot?: (shot: DramaShot) => void;
    onSavePrompt: (segment: DramaSegment, override: string) => Promise<unknown>;
    /** 指定本段参考图；null 恢复按镜头自动取。 */
    onSaveReferences: (segment: DramaSegment, patch: DramaSegmentReferencePatch) => Promise<unknown>;
    onWritePrompt: (segment: DramaSegment) => void;
    onGenerate: (segment: DramaSegment, model?: DramaModelChoice) => void;
    reprocessing: boolean;
    onReprocess: (segment: DramaSegment) => void;
    defaultVideoModel: DramaModelChoice;
    promptModel?: DramaModelChoice;
    /** 作品指定的视频分辨率；换模型时给不出的置灰。 */
    videoResolution?: string;
    onOpenCast: (castId: string) => void;
    onOpenAssets: () => void;
    /** 把本段投送到精修画布（已投送则定位），在画布上换首尾帧、延长或重新生成后采用回来。 */
    onOpenCanvas: (segment: DramaSegment, target?: "canvas" | "previs" | "timeline") => void;
    canvasOpening: boolean;
};

/**
 * 剧情段弹窗（生成节点）：上方是本段的生成控制（视频模型、时长、画幅与操作），
 * 接着是本段使用的参考资产（可逐个勾选）、生成依据回执与按时间排开的镜头脚本，最后是提交时发送的完整提示词；
 * 右侧固定本段视频、处理状态与版本记录。
 */
export function SegmentDialog({
    detail,
    segmentIndex,
    focusPrompt,
    shotId,
    castById,
    aspectRatio,
    busy,
    videoBlockedReason,
    writing,
    reprocessing,
    defaultVideoModel,
    promptModel,
    videoResolution,
    onClose,
    onNavigate,
    onPatchShot,
    onInsertShot,
    onDeleteShot,
    onDiscussShot,
    onSavePrompt,
    onSaveReferences,
    onWritePrompt,
    onGenerate,
    onReprocess,
    onOpenCast,
    onOpenAssets,
    onOpenCanvas,
    canvasOpening,
}: Props) {
    const segments = detail?.segments || [];
    const position = segments.findIndex((item) => item.index === segmentIndex);
    const segment = position >= 0 ? segments[position] : undefined;
    const shots = segment ? (detail?.shots || []).filter((shot) => shot.segmentIndex === segment.index) : [];
    const [previewTake, setPreviewTake] = useState<DramaTake>();
    const contentRef = useRef<HTMLElement>(null);
    useEffect(() => {
        setPreviewTake(undefined);
    }, [segment?.id]);
    const previewResourceId = previewTake && !previewTake.current ? previewTake.resourceId : undefined;
    return (
        <AppModal
            open={Boolean(segment)}
            afterOpenChange={(open) => {
                if (!open || !focusPrompt) return;
                const target = contentRef.current?.querySelector<HTMLElement>('.drama-sdx-editor [role="textbox"], .drama-sdx-editor textarea') ?? contentRef.current?.querySelector<HTMLElement>(".drama-sdx-prompt");
                target?.scrollIntoView({ block: "center" });
                target?.focus({ preventScroll: true });
            }}
            onCancel={onClose}
            footer={null}
            title={null}
            closable={false}
            flush
            centered
            width="min(1360px, calc(100vw - 48px))"
            rootClassName="drama-root drama-sd-root"
            aria-label={segment ? `第 ${segment.index + 1} 段` : "剧情段"}
        >
            {segment && detail ? (
                // 整棵内容树用本段 id 做 key：左右切换时一次卸掉旧段。不要给同级子组件复用同一个 segment.id，React 会把旧卡片留在树上。
                <div className="drama-sd" key={segment.id}>
                    <header className="drama-sd-head">
                        <div className="min-w-0">
                            <div className="drama-eyebrow">
                                第 {detail.episode.number} 集 · 第 {segment.index + 1} / {segments.length} 段 · 镜头 {shots.length ? `${shots[0].position + 1}–${shots[shots.length - 1].position + 1}` : "—"}
                            </div>
                            <div className="drama-sd-title">
                                <h2>{segment.title}</h2>
                                <span className="drama-sdx-total">总时长 {secondsLabel(segment.durationMs)}</span>
                                <SegmentStatus segment={segment} />
                            </div>
                        </div>
                        <div className="drama-sd-nav">
                            <Dropdown
                                trigger={["click"]}
                                menu={{
                                    items: [
                                        { key: "previs", label: "3D 导演台", icon: <Box className="size-4" />, onClick: () => onOpenCanvas(segment, "previs") },
                                        { key: "timeline", label: "动画时间轴", icon: <Film className="size-4" />, onClick: () => onOpenCanvas(segment, "timeline") },
                                        { key: "canvas", label: "自由画布", icon: <Brush className="size-4" />, onClick: () => onOpenCanvas(segment, "canvas") },
                                    ],
                                }}
                            >
                                <Button icon={<Brush className="size-4" />} loading={canvasOpening}>
                                    精修镜头 <ChevronDown className="size-3.5" />
                                </Button>
                            </Dropdown>
                            <Tooltip title="上一段">
                                <Button icon={<ChevronLeft className="size-4" />} aria-label="上一段" disabled={position <= 0} onClick={() => onNavigate(segments[position - 1].index)} />
                            </Tooltip>
                            <Tooltip title="下一段">
                                <Button icon={<ChevronRight className="size-4" />} aria-label="下一段" disabled={position >= segments.length - 1} onClick={() => onNavigate(segments[position + 1].index)} />
                            </Tooltip>
                            <Button type="text" icon={<X className="size-4" />} aria-label="关闭" onClick={onClose} />
                        </div>
                    </header>
                    <div className="drama-sdx-body">
                        <main className="drama-sdx-main thin-scrollbar" ref={contentRef}>
                            <SegmentToolbar
                                segment={segment}
                                aspectRatio={aspectRatio}
                                busy={busy}
                                videoBlockedReason={videoBlockedReason}
                                writing={writing}
                                defaultVideoModel={defaultVideoModel}
                                videoResolution={videoResolution}
                                onGenerate={(model) => onGenerate(segment, model)}
                                onWritePrompt={() => onWritePrompt(segment)}
                                onViewEpisode={onClose}
                            />
                            <ReferenceBoard projectId={detail.episode.projectId} segment={segment} shots={shots} castById={castById} busy={busy} onSave={(patch) => onSaveReferences(segment, patch)} onOpenCast={onOpenCast} onOpenAssets={onOpenAssets} />
                            <SegmentPrompt
                                segment={segment}
                                projectId={detail.episode.projectId}
                                episodeId={detail.episode.id}
                                promptModel={promptModel}
                                castById={castById}
                                disabled={busy}
                                writing={writing}
                                onSave={(override) => onSavePrompt(segment, override)}
                                onWrite={() => onWritePrompt(segment)}
                            />
                            <SegmentReceipt segment={segment} />
                            <section className="drama-sdx-section" aria-label="本段镜头">
                                <div className="drama-sdx-section-head">
                                    <strong>本段镜头</strong>
                                    <small>对白小改自动同步；有冲突时保留提示词并提示核对</small>
                                </div>
                                <ol className="drama-sdx-shots">
                                    {shots.map((item, index) => (
                                        <ShotCard
                                            key={item.id}
                                            shot={item}
                                            number={index + 1}
                                            startMs={shots.slice(0, index).reduce((sum, previous) => sum + previous.durationMs, 0)}
                                            castById={castById}
                                            editing={item.id === shotId}
                                            busy={busy}
                                            onEdit={() => onNavigate(segment.index, item.id === shotId ? undefined : item.id)}
                                            onPatch={(patch) => onPatchShot(item, patch)}
                                            onInsert={onInsertShot ? (where) => onInsertShot(item, where) : undefined}
                                            onDelete={onDeleteShot ? () => onDeleteShot(item) : undefined}
                                            onDiscuss={onDiscussShot ? () => onDiscussShot(item) : undefined}
                                        />
                                    ))}
                                </ol>
                            </section>
                        </main>
                        <aside className="drama-sdx-side thin-scrollbar" aria-label="本段视频">
                            <div className="drama-sdx-side-head">
                                <strong>第 {segment.index + 1} 段视频</strong>
                                <SegmentStatus segment={segment} />
                            </div>
                            <SegmentVideo segment={segment} aspectRatio={aspectRatio} previewResourceId={previewResourceId} />
                            {previewResourceId && previewTake ? (
                                <div className="drama-sdx-preview-banner" role="status">
                                    <span>
                                        正在预览 V{previewTake.version}
                                        {previewTake.contentDurationMs ? ` · 正片标记 ${previewTake.contentDurationMs / 1000} 秒` : " · 全段素材"}
                                        {previewTake.model ? ` · ${shortModelName(previewTake.model)}` : ""}
                                        ，当前版本未改
                                    </span>
                                    <Button size="small" onClick={() => setPreviewTake(undefined)}>
                                        回到当前版本
                                    </Button>
                                </div>
                            ) : null}
                            {segment.videoStatus === "failed" && (segment.videoError || segment.videoReprocessable) ? (
                                <div className="drama-sd-error">
                                    <strong>{segmentVideoFailureLabel(segment)}</strong>
                                    <span>{segment.videoError}</span>
                                    {segment.videoReprocessable ? (
                                        <>
                                            <span>系统会沿用原任务查询或保存视频。</span>
                                            <div className="drama-sd-error-actions">
                                                <Button size="small" icon={<RotateCcw className="size-3.5" />} loading={reprocessing} disabled={busy} onClick={() => onReprocess(segment)}>
                                                    {segment.videoJob?.videoRecoveryStage ? "重试同步" : "重新处理视频"}
                                                </Button>
                                            </div>
                                        </>
                                    ) : null}
                                </div>
                            ) : null}
                            {segment.videoStatus === "queued" && segment.videoWait ? (
                                <div className="drama-sd-error is-wait" role="status">
                                    <strong>视频尚未提交</strong>
                                    <span>{segment.videoWait}</span>
                                </div>
                            ) : null}
                            <dl className="drama-sdx-facts">
                                <div>
                                    <dt>当前版默认入片</dt>
                                    <dd>{segmentCutDurationLabel(segment)}</dd>
                                </div>
                                <div>
                                    <dt>上次花费</dt>
                                    <dd>{segment.videoJob ? `${formatCredits(segment.videoJob.costMicrocredits)} 积分` : "—"}</dd>
                                </div>
                            </dl>
                            <DramaTakeList
                                projectId={detail.episode.projectId}
                                ownerId={segment.id}
                                kind="video"
                                previewTakeId={previewTake?.id}
                                onPreview={setPreviewTake}
                                switchCurrent={{ episodeId: detail.episode.id, segmentIndex: segment.index, expectedRevision: segment.revision }}
                            />
                        </aside>
                    </div>
                </div>
            ) : null}
        </AppModal>
    );
}

/** 生成控制条：本段视频模型（只对本段生效）、时长与画幅，以及撰写提示词、复制全文与生成视频。 */
export function SegmentToolbar({
    segment,
    aspectRatio,
    busy,
    videoBlockedReason,
    writing,
    defaultVideoModel,
    videoResolution,
    onGenerate,
    onWritePrompt,
    onViewEpisode,
    compact = false,
}: {
    segment: DramaSegment;
    aspectRatio: string;
    busy: boolean;
    videoBlockedReason?: string;
    writing: boolean;
    defaultVideoModel: DramaModelChoice;
    videoResolution?: string;
    onGenerate: (model?: DramaModelChoice) => void;
    onWritePrompt: () => void;
    onViewEpisode: () => void;
    compact?: boolean;
}) {
    const { message } = App.useApp();
    const baseline = segment.videoModel?.logicalModelId || segment.videoModel?.modelKey ? segment.videoModel : defaultVideoModel;
    const [choice, setChoice] = useState<DramaModelChoice>(baseline);
    const changed = dramaChoiceKey(choice) !== dramaChoiceKey(baseline);
    const config = useEffectiveConfig();
    const creditsEnabled = useUserStore((state) => state.features.creditsEnabled);
    const catalogQuery = useDramaModelCatalog();
    const chosenOption = dramaVideoOptionFor(catalogQuery.data?.options.video, choice);
    const chosenAudioLimit = changed ? chosenOption?.maxAudios : segment.request.modelMaxAudios;
    // 本段实际出片分辨率：没换模型用服务端预演结果；换了模型且新模型给不出作品分辨率时，按模型默认。
    const supportedResolution = dramaVideoResolutionValue(chosenOption, videoResolution);
    const effectiveResolution = changed ? supportedResolution || chosenOption?.defaultVideoResolution || "" : segment.request.resolution || supportedResolution || chosenOption?.defaultVideoResolution || "";
    const resolutionFallback = Boolean(changed && videoResolution && chosenOption && !supportedResolution);
    const requirements = dramaSegmentVideoRequirements(segment.request, chosenOption, changed, videoResolution);
    const quoteMissing = creditsEnabled && dramaSegmentQuoteMissing(config, choice, requirements);
    const running = mediaBusy(segment.videoStatus);
    const writingNow = segment.promptStatus === "queued" || segment.promptStatus === "running";
    const sent = [segment.request.header, segment.videoPrompt.trim()].filter(Boolean).join("\n\n");
    const unsupportedNumbers = segment.request.referenceAttachmentsOnly && referenceUsage(segment.videoPrompt, 0).unknown.length > 0;
    const generateLabel =
        running && segment.videoJob?.videoRecoveryStage
            ? "找回视频中"
            : running
              ? segment.videoStatus === "queued" && segment.videoWait
                  ? videoWaitLabel(segment.videoWait)
                  : segment.request.firstFramePending
                    ? `排队中 · 等第 ${segment.index} 段`
                    : "视频生成中"
              : segment.videoReprocessable || (segment.videoResourceId && segment.videoStatus !== "")
                ? "重新生成视频"
                : "生成本段视频";
    const generateDisabled = busy || Boolean(videoBlockedReason) || !promptReady(segment) || running || Boolean(segment.request.unknownReferences?.length) || (!changed && unsupportedNumbers) || quoteMissing;
    if (compact) {
        if (!promptReady(segment) && !running)
            return (
                <button type="button" className="drama-sheet-command" disabled={busy || writingNow || writing} onClick={onWritePrompt}>
                    <PenLine size={13} />
                    写提示词
                </button>
            );
        return (
            <button type="button" className="drama-sheet-command" disabled={generateDisabled} title={videoBlockedReason || (quoteMissing ? SEGMENT_NO_QUOTE_HINT : generateLabel)} onClick={() => onGenerate()}>
                <Play size={13} />
                {running ? (segment.videoStatus === "running" ? "生成中" : "排队中") : segment.videoStatus === "failed" ? "重试" : segment.videoResourceId ? "再生成" : "生成"}
            </button>
        );
    }
    return (
        <section className="drama-sdx-toolbar" aria-label="生成设置">
            <div className="drama-sdx-toolbar-row">
                <DramaModelPicker capability="video" size="sm" value={choice} onChange={setChoice} placeholder="视频模型" className="drama-sdx-model" aspectRatio={aspectRatio} requirements={requirements} />
                <Tooltip title={segment.request.maxVideoSeconds ? `按本段镜头时长生成；模型单次最长 ${segment.request.maxVideoSeconds} 秒` : "按本段镜头时长生成"}>
                    <span className="drama-sdx-chip">{segment.request.seconds ? `${segment.request.seconds}s` : secondsLabel(segment.durationMs)}</span>
                </Tooltip>
                <Tooltip title="画幅随作品设置，开工后不能修改">
                    <span className="drama-sdx-chip">{aspectRatio}</span>
                </Tooltip>
                <Tooltip title="本段实际出片分辨率">
                    <span className="drama-sdx-chip">{effectiveResolution ? formatVideoResolutionLabel(effectiveResolution) : "模型默认"}</span>
                </Tooltip>
                {changed ? <span className="drama-sdx-chip is-accent">本段换模型</span> : null}
            </div>
            <div className="drama-sdx-toolbar-row">
                <Button size="small" icon={<PenLine className="size-3.5" />} loading={writing} disabled={busy || writingNow} onClick={onWritePrompt}>
                    {segment.promptStatus === "none" ? "AI 撰写提示词" : "AI 重新撰写（可选）"}
                </Button>
                <Button
                    size="small"
                    icon={<Copy className="size-3.5" />}
                    disabled={!segment.videoPrompt}
                    onClick={() =>
                        void navigator.clipboard.writeText(sent).then(
                            () => message.success("已复制提示词"),
                            () => message.error("复制失败"),
                        )
                    }
                >
                    复制提示词
                </Button>
                <span className="drama-sdx-spacer" />
                <Button
                    type={videoBlockedReason ? "default" : "primary"}
                    size="small"
                    icon={running ? <Loader2 className="size-3.5 animate-spin motion-reduce:animate-none" /> : <Play className="size-3.5" />}
                    disabled={generateDisabled}
                    onClick={() => onGenerate(changed ? choice : undefined)}
                >
                    {generateLabel}
                </Button>
            </div>
            {videoBlockedReason ? (
                <p className="drama-sdx-hint flex items-center gap-2">
                    {videoBlockedReason}
                    <button type="button" className="drama-text-action" onClick={onViewEpisode}>
                        查看本集处理进度
                    </button>
                </p>
            ) : !promptReady(segment) && !running ? (
                <p className="drama-sdx-hint">提示词就绪后才能生成视频</p>
            ) : null}
            {changed && chosenAudioLimit !== undefined ? <p className="drama-sdx-hint">所选模型{chosenAudioLimit ? `最多支持 ${chosenAudioLimit} 个参考音色` : "不支持参考音色"}；参考面板的发送状态在模型应用后更新。</p> : null}
            {resolutionFallback ? (
                <p className="drama-sdx-hint">
                    新模型不支持 {videoResolution ? formatVideoResolutionLabel(videoResolution) : ""}，本段按模型默认{chosenOption?.defaultVideoResolution ? ` ${formatVideoResolutionLabel(chosenOption.defaultVideoResolution)}` : ""}出片。
                </p>
            ) : null}
            {quoteMissing && !running ? <p className="drama-sdx-hint is-error">{SEGMENT_NO_QUOTE_HINT}</p> : null}
            {!segment.request.referenceAttachmentsOnly && segment.request.unknownReferences?.length ? <p className="drama-sdx-hint is-error">提示词里的 {segment.request.unknownReferences.join("、")} 不是本段的参考图，改正编号后才能生成视频</p> : null}
        </section>
    );
}

type ReceiptRow = { tone: "ok" | "warn" | "info"; label: string; value: ReactNode };

/** 生成依据回执：本段实际会发送什么、按什么方式生成；与提交时同一函数计算。 */
function SegmentReceipt({ segment }: { segment: DramaSegment }) {
    const { request } = segment;
    const references = request.references.length;
    const sent = request.references.filter((ref) => ref.sent).length;
    const independent = !request.firstFrameResourceId && !request.firstFramePending;
    const promptText =
        segment.promptStatus === "conflict" || segment.promptStatus === "review"
            ? "需要核对"
            : segment.custom
              ? "已手动改写"
              : { none: "未撰写", queued: "排队撰写", running: "撰写中", ready: "已就绪", stale: "需要核对", failed: "撰写失败", skipped: "已撤出撰写队列" }[segment.promptStatus];
    // 读到视频模型能力时才有画面与声音参数（aspectRatio 与它们一起填写）。
    const outputRows: ReceiptRow[] = request.aspectRatio
        ? [
              {
                  tone: request.size || request.resolution ? "ok" : "warn",
                  label: "画面",
                  value: request.resolution ? `${request.aspectRatio}（按 ${request.resolution} 出片）` : request.size ? request.aspectRatio : `${request.aspectRatio}（所选模型给不出这个画幅）`,
              },
              { tone: request.generateAudio ? "ok" : "warn", label: "声音", value: request.generateAudio ? "模型同步生成对白与音效" : "所选模型不出声，本段视频没有对白与音效" },
          ]
        : [];
    const rows: ReceiptRow[] = [
        { tone: sent === references ? "ok" : "warn", label: "参考图实发", value: `${sent}/${references} 张${references > sent ? "（未附图的按文字设定生成）" : ""}` },
        {
            tone: request.firstFramePending ? "warn" : "ok",
            label: request.tailFrameAsReference ? "开场参考" : "首帧",
            value: independent ? (segment.index === 0 ? "开场段，无首帧" : "本段独立生成，无首帧") : request.firstFrameResourceId ? `第 ${segment.index} 段正片尾帧` : `等待第 ${segment.index} 段正片尾帧`,
        },
        { tone: "info", label: "生成方式", value: OPERATION_LABEL[request.operation] },
        { tone: "info", label: "时长", value: `${request.seconds || Math.round(segment.durationMs / 1000)} 秒${request.maxVideoSeconds ? `（模型单次最长 ${request.maxVideoSeconds} 秒）` : ""}` },
        ...outputRows,
        { tone: "info", label: "视频模型", value: segment.videoModel?.label || "作品默认" },
        { tone: promptReady(segment) ? "ok" : "warn", label: "提示词", value: promptText },
    ];
    return (
        <section className="drama-sdx-receipt" aria-label="生成依据回执">
            <strong>生成依据回执</strong>
            <ul>
                {rows.map((row) => (
                    <li key={row.label} className={`is-${row.tone}`}>
                        {row.tone === "ok" ? <Check className="size-3.5" aria-hidden /> : row.tone === "warn" ? <AlertTriangle className="size-3.5" aria-hidden /> : <Info className="size-3.5" aria-hidden />}
                        <span>{row.label}：</span>
                        <b>{row.value}</b>
                    </li>
                ))}
                {request.reviewNotes?.map((note) => (
                    <li key={note} className="is-info">
                        <Info className="size-3.5" aria-hidden />
                        <span>审片提示</span>
                        <b>{note}</b>
                    </li>
                ))}
                {request.warning ? (
                    <li className="is-warn">
                        <AlertTriangle className="size-3.5" aria-hidden />
                        <b>{request.warning}</b>
                    </li>
                ) : null}
            </ul>
        </section>
    );
}

/** 文本里出现的设定名高亮显示，方便核对镜头里的人物、道具与场景。 */
function HighlightCast({ text, names }: { text: string; names: string[] }) {
    if (!text || !names.length) return <>{text}</>;
    const pattern = new RegExp(`(${names.map((name) => name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|")})`, "g");
    return (
        <>
            {text.split(pattern).map((part, index) =>
                names.includes(part) ? (
                    <mark key={index} className="drama-sdx-mention">
                        {part}
                    </mark>
                ) : (
                    part
                ),
            )}
        </>
    );
}

/** 一个镜头：类型、时间段与操作，下面直接列出景别、运镜、画面、动作与台词；编辑时展开表单。 */
function ShotCard({
    shot,
    number,
    startMs,
    castById,
    editing,
    busy,
    onEdit,
    onPatch,
    onInsert,
    onDelete,
    onDiscuss,
}: {
    shot: DramaShot;
    number: number;
    startMs: number;
    castById: Map<string, DramaCast>;
    editing: boolean;
    busy: boolean;
    onEdit: () => void;
    onPatch: (patch: DramaShotPatch) => void;
    onInsert?: (where: "before" | "after") => void;
    onDelete?: () => void;
    onDiscuss?: () => void;
}) {
    const names = useMemo(
        () =>
            [...castById.values()]
                .map((cast) => cast.name)
                .filter((name) => name.length >= 2)
                .sort((left, right) => right.length - left.length),
        [castById],
    );
    const rows: Array<[string, string]> = [
        ["景别", [shot.shotSize, shot.camera ? `运镜 ${shot.camera}` : "", shot.transition && shot.transition !== "cut" && shot.position > 0 ? `转场 ${TRANSITION_LABEL[shot.transition]}` : ""].filter(Boolean).join(" · ")],
        ["场景", shot.scene],
        ["画面", shot.imagePrompt],
        ["动作", shot.action],
        ["运动", shot.videoPrompt],
        ["对白", shot.dialogue ? `${shot.speaker || "旁白"}：${shot.dialogue}` : "无"],
    ];
    return (
        <li className={`drama-sdx-shot ${editing ? "is-editing" : ""}`}>
            <div className="drama-sdx-shot-head">
                <b className="drama-sdx-shot-index">{number}</b>
                <span className="drama-sdx-chip">{shot.dialogue ? "对话镜头" : "动作镜头"}</span>
                <span className="drama-sdx-shot-time">
                    {secondsLabel(startMs)}–{secondsLabel(startMs + shot.durationMs)}
                </span>
                <span className="drama-sdx-shot-duration">{secondsLabel(shot.durationMs)}</span>
                <span className="drama-sdx-spacer" />
                {onDiscuss ? (
                    <Button size="small" type="text" icon={<MessageCircle className="size-3.5" />} disabled={busy} onClick={onDiscuss}>
                        与小影讨论
                    </Button>
                ) : null}
                {onInsert ? (
                    <Tooltip title="在后面插入空镜头">
                        <Button size="small" icon={<Plus className="size-3.5" />} disabled={busy} onClick={() => onInsert("after")}>
                            镜
                        </Button>
                    </Tooltip>
                ) : null}
                {onDelete ? (
                    <Tooltip title="删除镜头">
                        <Button size="small" icon={<Trash2 className="size-3.5" />} aria-label="删除镜头" disabled={busy} onClick={onDelete} />
                    </Tooltip>
                ) : null}
                <Button size="small" type={editing ? "primary" : "default"} icon={<Pencil className="size-3.5" />} aria-pressed={editing} onClick={onEdit}>
                    {editing ? "完成" : "编辑"}
                </Button>
            </div>
            {editing ? (
                <ShotEditor key={shot.id} shot={shot} onPatch={onPatch} />
            ) : (
                <dl className="drama-sdx-shot-body">
                    {rows
                        .filter(([, value]) => value)
                        .map(([label, value]) => (
                            <div key={label}>
                                <dt>{label}</dt>
                                <dd>
                                    <HighlightCast text={value} names={names} />
                                </dd>
                            </div>
                        ))}
                </dl>
            )}
        </li>
    );
}

/** 正文里引用到的参考图编号，以及不属于本段的编号（超出参考图数量）。 */
function referenceUsage(text: string, count: number) {
    const used = new Set<number>();
    const unknown: string[] = [];
    for (const match of text.matchAll(DRAMA_IMAGE_REFERENCE_TOKEN)) {
        const number = Number(match[1]);
        if (number >= 1 && number <= count) used.add(number);
        else if (!unknown.includes(`参考图${match[1]}`)) unknown.push(`参考图${match[1]}`);
    }
    return { used, unknown };
}

const PROMPT_EDITOR_MIN = 260;
const PROMPT_EDITOR_MAX = 560;

/**
 * 完整视频提示词：与画布视频节点的提示词面板一致，正文里的“参考图N”显示为带缩略图的引用，输入 @ 可插入本段参考图。
 * 提交时按所选模型的实际图片顺序编译引用编号；编辑内容保留本段的资产编号。
 */
export function SegmentPrompt({
    segment,
    projectId,
    episodeId,
    promptModel,
    castById,
    disabled,
    writing,
    onSave,
    onWrite,
    inline = false,
    onDraftChange,
    onOpenModal,
    onRegenerate,
    highlightLabels = true,
}: {
    segment: DramaSegment;
    projectId: string;
    episodeId: string;
    promptModel?: DramaModelChoice;
    castById: Map<string, DramaCast>;
    disabled: boolean;
    writing: boolean;
    onSave: (override: string) => Promise<unknown>;
    onWrite: () => void;
    inline?: boolean;
    onDraftChange?: (text: string) => void;
    onOpenModal?: () => void;
    onRegenerate?: () => void;
    highlightLabels?: boolean;
}) {
    const [draft, setDraft] = useState(segment.videoPrompt);
    const [editorHeight, setEditorHeight] = useState(PROMPT_EDITOR_MIN);
    const [showHeader, setShowHeader] = useState(false);
    const [saving, setSaving] = useState(false);
    const [saveError, setSaveError] = useState("");
    const [saveVersion, setSaveVersion] = useState(0);
    // 服务端会规范化参考图写法；等值保存也要重新采用服务端正文。
    useEffect(() => setDraft(segment.videoPrompt), [segment.videoPrompt, saveVersion]);
    const busy = segment.promptStatus === "queued" || segment.promptStatus === "running";
    const editingDisabled = disabled || busy || writing || saving;
    const notice = segment.custom && segment.promptStatus === "stale" ? "" : PROMPT_NOTICE[segment.promptStatus];
    const dirty = draft.trim() !== segment.videoPrompt.trim();
    const { request } = segment;
    const attachmentsOnly = request.referenceAttachmentsOnly;
    const references = useMemo(() => (attachmentsOnly && !inline ? [] : buildDramaPromptReferences(request.references, castById, inline ? { attachmentsOnly: !!attachmentsOnly } : undefined)), [inline, attachmentsOnly, castById, request.references]);
    const usage = useMemo(() => referenceUsage(draft, attachmentsOnly ? 0 : request.references.length), [attachmentsOnly, draft, request.references.length]);
    // 与服务端一致按字符（码点）计入请求头、分隔空行和正文。
    const sentChars = Array.from([request.header, draft.trim()].filter(Boolean).join("\n\n")).length;
    const overLimit = Boolean(request.promptMaxChars && sentChars > request.promptMaxChars);
    const unmentioned = request.references.filter((_, index) => !usage.used.has(index + 1));
    const saveOverride = async (override: string) => {
        setSaving(true);
        setSaveError("");
        try {
            await onSave(override);
            setSaveVersion((version) => version + 1);
        } finally {
            setSaving(false);
        }
    };
    const savePrompt = (next: string) => saveOverride(next === segment.generated.trim() ? "" : next);
    const reportSaveError = (reason: unknown) => setSaveError(reason instanceof Error ? reason.message : "保存失败，请重试");
    const commit = () => {
        const next = draft.trim();
        if (!dirty || editingDisabled) return;
        if (!next) {
            setDraft(segment.videoPrompt);
            onDraftChange?.(segment.videoPrompt);
            return;
        }
        void savePrompt(next).catch(reportSaveError);
    };
    const editor = (
        <CanvasResourceMentionTextarea
            value={draft}
            references={references}
            readOnly={editingDisabled}
            onChange={(next) => {
                setDraft(next);
                onDraftChange?.(next);
            }}
            onSubmit={commit}
            sendOnEnter={false}
            highlightLabels={highlightLabels}
            onContentSizeChange={inline ? undefined : setEditorHeight}
            mentionMenuLabels={{ connected: "本段参考图" }}
            className={`${inline ? "drama-sheet-editor-input" : "drama-sdx-editor-input"} thin-scrollbar`}
            style={{ color: "var(--text-primary)" }}
            aria-label="完整视频提示词"
            placeholder={inline ? "写提示词，@ 引用资产" : attachmentsOnly ? "在这里写本段视频提示词，用资产名称或造型描述画面。失焦自动保存。" : "写下本段视频提示词，输入 @ 引用参考图。失焦自动保存。"}
            onBlur={commit}
            onKeyDown={(event) => {
                if (event.key === "Escape" && dirty && !editingDisabled) {
                    event.stopPropagation();
                    setDraft(segment.videoPrompt);
                    onDraftChange?.(segment.videoPrompt);
                }
            }}
        />
    );
    if (inline)
        return (
            <section className="drama-sheet-prompt" aria-label="视频提示词">
                <div className="drama-sheet-editor">{editor}</div>
                <div className="drama-sheet-prompt-foot">
                    {promptModel && (
                        <SegmentPromptRewrite projectId={projectId} episodeId={episodeId} segment={segment} prompt={draft} model={promptModel} disabled={editingDisabled} onApply={savePrompt} inlineReferences={references} onRegenerate={onRegenerate} />
                    )}
                    {onOpenModal && (
                        <button type="button" className="drama-sheet-link" onMouseDown={(e) => e.preventDefault()} onClick={onOpenModal}>
                            <Pencil size={11} />
                            弹窗编辑
                        </button>
                    )}
                    {(saving || dirty) && <small role="status">{saving ? "保存中…" : "编辑中 · 移开保存"}</small>}
                    {notice && !promptReady(segment) && <small title={segment.promptError}>{notice}</small>}
                </div>
                {(saveError || overLimit || usage.unknown.length > 0) && (
                    <small className="drama-sheet-error" role="alert">
                        {saveError || (overLimit ? `超过提示词上限 ${request.promptMaxChars} 字` : `请核对 ${usage.unknown.join("、")}`)}
                    </small>
                )}
            </section>
        );
    return (
        <section className="drama-sdx-section drama-sdx-prompt" aria-label="完整视频提示词" tabIndex={-1}>
            <div className="drama-sdx-section-head">
                <strong>完整视频提示词</strong>
                {segment.custom ? <span className="drama-sdx-chip is-accent">已手动改写</span> : null}
                <small>{attachmentsOnly ? "用人物、造型或道具名称描述画面，所选图片随段发送。" : "输入 @ 按名称引用资产，双击引用查看原图；资产名称对应当前参考图编号"}</small>
                {segment.custom && segment.generated ? (
                    <Button size="small" type="text" icon={<RotateCcw className="size-3.5" />} disabled={editingDisabled} onClick={() => void saveOverride("").catch(reportSaveError)}>
                        {segment.promptStatus === "review" ? "采用 AI 版本" : "恢复模型版本"}
                    </Button>
                ) : null}
            </div>
            <div className="drama-asset-legend" aria-label="资产类型颜色">
                {Object.entries(DRAMA_ASSET_KIND_LABEL).map(([kind, label]) => (
                    <span key={kind} className="drama-asset-kind" data-asset-kind={kind}>
                        {label}
                    </span>
                ))}
                <small>正文可直接修改</small>
            </div>
            {promptModel ? <SegmentPromptRewrite projectId={projectId} episodeId={episodeId} segment={segment} prompt={draft} model={promptModel} disabled={editingDisabled} onApply={savePrompt} /> : null}
            {notice && segment.videoPrompt ? <PromptNotice segment={segment} text={notice} /> : null}
            {segment.promptStatus === "review" ? (
                <details className="drama-sdx-prefix">
                    <summary>查看 AI 新稿</summary>
                    <pre>{segment.generated}</pre>
                </details>
            ) : null}
            {segment.promptStatus === "conflict" || segment.promptStatus === "review" || (segment.promptStatus === "stale" && !segment.custom) ? (
                <Button size="small" disabled={!draft.trim() || overLimit || usage.unknown.length > 0 || editingDisabled} onClick={() => void saveOverride(draft.trim()).catch(reportSaveError)}>
                    确认使用当前提示词
                </Button>
            ) : null}
            {request.header ? (
                <div className="drama-sdx-prefix" aria-label="提交时附上的作品设定、声音和素材说明">
                    <div className="drama-sdx-prefix-head">
                        <span>{attachmentsOnly ? "提交时附上作品设定、声音策略及图片说明" : "提交时附上作品设定、声音策略与参考编号"}</span>
                        <button type="button" className="drama-sdx-link" aria-expanded={showHeader} onClick={() => setShowHeader((value) => !value)}>
                            {showHeader ? "收起原文" : "查看原文"}
                        </button>
                    </div>
                    <div className="drama-sdx-prefix-refs">
                        {request.firstFramePending || request.firstFrameResourceId ? <span className="drama-sdx-prefix-ref is-frame">{request.tailFrameAsReference ? "开场参考" : "首帧"} · 上一段正片尾帧</span> : null}
                        {request.references.map((ref, index) => {
                            const resourceId = ref.resourceId || castById.get(ref.castId)?.imageResourceId;
                            const caption = `${attachmentsOnly ? ref.name : `${ref.label}：${ref.name}`} · ${ref.sent ? "随请求发送" : "未附图，按文字设定生成"}`;
                            const chip = (
                                <span
                                    key={ref.castId || ref.resourceId}
                                    className={`drama-sdx-prefix-ref drama-asset-reference ${ref.sent ? "" : "is-missing"} ${attachmentsOnly || usage.used.has(index + 1) ? "" : "is-unused"}`}
                                    data-asset-kind={ref.kind}
                                    title={resourceId ? undefined : caption}
                                    tabIndex={resourceId ? 0 : undefined}
                                    aria-label={caption}
                                >
                                    <span className="drama-sdx-prefix-thumb">{resourceId ? <MediaThumb resourceId={resourceId} alt="" /> : null}</span>
                                    <b>{DRAMA_ASSET_KIND_LABEL[ref.kind]}</b>
                                    {attachmentsOnly ? ref.name : references[index].displayLabel}
                                    <small>{attachmentsOnly ? (ref.sent ? "随请求发送" : "未附图") : ref.label}</small>
                                </span>
                            );
                            if (!resourceId) return chip;
                            return (
                                <Popover
                                    key={ref.castId || ref.resourceId}
                                    trigger={["hover", "focus"]}
                                    mouseEnterDelay={0.2}
                                    placement="bottom"
                                    content={
                                        <figure className="drama-sdx-prefix-preview">
                                            <CachedResourceImage storageKey={`resource:${resourceId}`} alt={caption} eager draggable={false} />
                                            <figcaption>{caption}</figcaption>
                                        </figure>
                                    }
                                >
                                    {chip}
                                </Popover>
                            );
                        })}
                    </div>
                    {showHeader ? <pre>{request.header}</pre> : null}
                </div>
            ) : null}
            {!segment.videoPrompt && !draft && !busy ? (
                <div className="drama-sd-write">
                    <span>
                        {notice}
                        {segment.promptStatus === "failed" && segment.promptError ? `：${segment.promptError}` : ""}
                    </span>
                    <Button size="small" type="primary" icon={<PenLine className="size-3.5" />} loading={writing} onClick={onWrite}>
                        {segment.promptStatus === "none" ? "让模型撰写" : "重新撰写"}
                    </Button>
                </div>
            ) : null}
            {segment.videoPrompt || draft || !busy ? (
                <div className="drama-sdx-editor" style={{ height: Math.min(PROMPT_EDITOR_MAX, Math.max(PROMPT_EDITOR_MIN, editorHeight + 4)) }}>
                    {editor}
                </div>
            ) : (
                <div className="drama-sd-empty">
                    <Loader2 className="size-5 animate-spin" aria-hidden />
                    <span>{notice}</span>
                    <small>写好后自动显示</small>
                </div>
            )}
            {usage.unknown.length ? (
                <p className="drama-sg-note is-error" role="alert">
                    {attachmentsOnly
                        ? `当前协议按附件发送图片，请将正文里的 ${usage.unknown.join("、")} 改为对应的人物、造型或素材名称。`
                        : `正文里的 ${usage.unknown.join("、")} 不是本段的参考图（本段共 ${request.references.length} 张），生成视频前请改成正确的编号或用 @ 重新插入。`}
                </p>
            ) : !attachmentsOnly && draft && unmentioned.length ? (
                <p className="drama-sg-note">正文还没有引用 {unmentioned.map((ref) => `${ref.label}（${ref.name}）`).join("、")}；参考图仍会随请求发送，在正文里写明谁是谁，视频模型才不会认错。</p>
            ) : null}
            {overLimit ? (
                <p className="drama-sg-note is-error" role="alert">
                    加上作品设定、声音和素材说明共 {sentChars} 个字符，超过视频模型上限 {request.promptMaxChars} 个字符。
                    {segment.custom ? "手动改写的版本需要精简后才能生成视频。" : "生成视频时会按上限自动重新撰写，不会截断。"}
                </p>
            ) : null}
            {saveError ? (
                <p className="drama-sg-note is-error" role="alert">
                    {saveError}
                </p>
            ) : null}
            <div className="drama-sd-pane-foot">
                {saving ? <span role="status">正在保存提示词…</span> : dirty ? <span className="is-dirty">未保存 · 失焦或 ⌘↵ 保存，Esc 放弃</span> : <span>直接修改正文，失焦自动保存</span>}
                <span className={overLimit ? "is-over" : undefined} title="包含正文及实际提交的作品设定、声音和素材说明">
                    提示词 {sentChars}
                    {request.promptMaxChars ? ` / ${request.promptMaxChars}` : ""} 字
                </span>
            </div>
        </section>
    );
}

function PromptNotice({ segment, text }: { segment: DramaSegment; text: ReactNode }) {
    const busy = segment.promptStatus === "queued" || segment.promptStatus === "running";
    return (
        <div className={`drama-sd-notice is-${segment.promptStatus === "conflict" || segment.promptStatus === "review" ? "stale" : segment.promptStatus}`}>
            {busy ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : null}
            <span>
                {text}
                {(segment.promptStatus === "failed" || segment.promptStatus === "conflict" || segment.promptStatus === "review") && segment.promptError ? `：${segment.promptError}` : ""}
            </span>
        </div>
    );
}

/** 单个镜头的剧本内容；镜头是撰写段提示词的素材，不再单独生成媒体。 */
export function ShotEditor({ shot, onPatch }: { shot: DramaShot; onPatch: (patch: DramaShotPatch) => void }) {
    return (
        <div className="drama-sd-form">
            <FieldText label="台词" value={shot.dialogue} placeholder="无台词" onSave={(value) => onPatch({ dialogue: value })} />
            <div className="drama-sd-row">
                <label className="drama-sd-field">
                    <span className="drama-sd-label">
                        <span>说话人</span>
                    </span>
                    <Input
                        defaultValue={shot.speaker}
                        key={`${shot.id}-speaker-${shot.speaker}`}
                        placeholder="旁白"
                        aria-label="说话人"
                        onBlur={(event) => {
                            if (event.target.value.trim() !== shot.speaker) onPatch({ speaker: event.target.value });
                        }}
                    />
                </label>
                <label className="drama-sd-field">
                    <span className="drama-sd-label">
                        <span>时长</span>
                    </span>
                    <InputNumber
                        key={`${shot.id}-${shot.durationMs}`}
                        className="!w-full"
                        min={1}
                        max={60}
                        step={0.5}
                        precision={1}
                        defaultValue={shot.durationMs / 1000}
                        suffix="秒"
                        aria-label="镜头时长"
                        onBlur={(event) => {
                            const seconds = Number(event.target.value);
                            if (Number.isFinite(seconds) && Math.abs(seconds * 1000 - shot.durationMs) >= 50) onPatch({ durationSeconds: seconds });
                        }}
                        onPressEnter={(event) => (event.target as HTMLInputElement).blur()}
                    />
                </label>
            </div>
            <div className="drama-sd-row is-three">
                <label className="drama-sd-field">
                    <span className="drama-sd-label">
                        <span>景别</span>
                    </span>
                    <Select className="w-full" value={shot.shotSize || undefined} placeholder="自动" aria-label="景别" options={SHOT_SIZES.map((value) => ({ value, label: value }))} onChange={(value) => onPatch({ shotSize: value })} />
                </label>
                <label className="drama-sd-field">
                    <span className="drama-sd-label">
                        <span>运镜</span>
                    </span>
                    <Select className="w-full" value={shot.camera || undefined} placeholder="自动" aria-label="运镜" options={CAMERAS.map((value) => ({ value, label: value }))} onChange={(value) => onPatch({ camera: value })} />
                </label>
                <label className="drama-sd-field">
                    <span className="drama-sd-label">
                        <span>转场</span>
                    </span>
                    <Select
                        className="w-full"
                        value={(shot.transition || "cut") as DramaTransition}
                        aria-label="转场"
                        options={(Object.keys(TRANSITION_LABEL) as DramaTransition[]).map((value) => ({ value, label: TRANSITION_LABEL[value] }))}
                        disabled={shot.position === 0}
                        onChange={(value) => onPatch({ transition: value })}
                    />
                </label>
            </div>
            <FieldText label="动作" value={shot.action} rows={2} onSave={(value) => onPatch({ action: value })} />
            <FieldText label="运动" value={shot.videoPrompt} rows={2} placeholder="镜头内的运动与运镜描述，可留空" onSave={(value) => onPatch({ videoPrompt: value })} />
            <FieldText label="起幅画面" value={shot.imagePrompt} rows={2} onSave={(value) => onPatch({ imagePrompt: value })} />
            {shot.sourceQuote ? (
                <div className="drama-sd-quote">
                    <span className="drama-sd-label">
                        <span>原文</span>
                    </span>
                    <p>「{shot.sourceQuote}」</p>
                </div>
            ) : null}
        </div>
    );
}

export function FieldText({ label, value, placeholder, rows = 1, onSave }: { label: string; value: string; placeholder?: string; rows?: number; onSave: (value: string) => void }) {
    const [draft, setDraft] = useState(value);
    useEffect(() => setDraft(value), [value]);
    return (
        <label className="drama-sd-field">
            <span className="drama-sd-label">
                <span>{label}</span>
                {draft !== value ? <small className="is-dirty">未保存</small> : null}
            </span>
            <Input.TextArea
                value={draft}
                placeholder={placeholder}
                autoSize={{ minRows: rows, maxRows: 5 }}
                onChange={(event) => setDraft(event.target.value)}
                onBlur={() => {
                    if (draft.trim() !== value.trim()) onSave(draft);
                }}
            />
        </label>
    );
}
