import { useEffect, useMemo, useRef, useState } from "react";
import { App, Button, Input, InputNumber } from "antd";
import { createStore, useStore } from "zustand";
import { ArrowDownToLine, ArrowLeft, ArrowRight, CheckCheck, ChevronRight, FileVideo, Film, Frame, PanelLeftClose, PanelLeftOpen, Pause, Play, Plus, Ratio, SkipBack, SkipForward, StepBack, StepForward, Upload, Wand2 } from "lucide-react";
import { WorkspaceErrorState, WorkspaceLoadingState } from "@/components/layout/workspace-state";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { canSplitClip, clipOffsetAt, CUT_FPS, cutFramingAt, cutLayout, cutTimecode, MIN_CUT_MS, ORIGINAL_FRAMING, sourceAt, wholeClip, type CutEdit, type CutFraming } from "@/lib/drama/episode-cut";
import { cutCaptionTrack, editedCueTrack } from "@/lib/drama/cut-captions";
import { needsCutMixdown } from "@/lib/drama/cut-audio";
import { assertCurrentUserSession } from "@/lib/user-scope";
import { downloadCutFile, importCutFile } from "@/services/drama-cut-media";
import type { CutRenderProgress } from "@/services/drama-cut-render";
import { saveDramaFinal, type DramaEpisodeDetail } from "@/services/api/drama";
import { uploadResourceFile } from "@/services/api/resources";
import { downloadResource, formatClock, MediaThumb, useResourceMediaUrl } from "../drama-shared";
import { JianyingDraftPanel } from "./asset-transfer";
import { CutPreview } from "@/components/cut/cut-preview";
import { CutStart } from "./cut-start";
import { CutTaskProgress } from "@/components/cut/cut-task-progress";
import { CutCueTools } from "@/components/cut/cut-cue-tools";
import { CutOverlayTools, CutPictureTools } from "@/components/cut/cut-picture-tools";
import { CutTimeline } from "@/components/cut/cut-timeline";
import { CutAudioTools } from "@/components/cut/cut-audio-tools";
import { useEpisodeCut } from "./use-episode-cut";
import "@/components/cut/episode-cut.css";

export function FinalView({
    projectId,
    title,
    detail,
    aspectRatio,
    onOpenStudio,
    sampleReview,
    onOpenSegment,
    onFinalSaved,
    railCollapsed,
    onToggleRail,
}: {
    projectId: string;
    title: string;
    detail: DramaEpisodeDetail;
    aspectRatio: string;
    onOpenStudio: () => void;
    sampleReview?: { approve: () => void; pending: boolean; blocked: boolean };
    onOpenSegment: (index: number) => void;
    onFinalSaved: () => void;
    railCollapsed?: boolean;
    onToggleRail?: () => void;
}) {
    const { episode } = detail;
    const { message } = App.useApp();
    const [previewChoice, setPreviewChoice] = useState<"original" | "cut">("original");
    const [editSource, setEditSource] = useState<"cut" | "segments">("cut");
    const reviewing = Boolean(episode.finalResourceId) && previewChoice === "original";
    const [panel, setPanel] = useState<"picture" | "clip" | "audio" | "captions" | "overlay" | "assets">("picture");
    const editor = useEpisodeCut(projectId, detail, reviewing ? "original" : editSource, panel === "assets");
    const { cut } = editor;
    const [mixPreview, setMixPreview] = useState<{ cut: typeof cut; url: string } | null>(null);
    useEffect(
        () => () => {
            if (mixPreview) URL.revokeObjectURL(mixPreview.url);
        },
        [mixPreview],
    );
    const mixUrl = mixPreview?.cut === cut ? mixPreview.url : undefined;
    const layout = useMemo(() => cutLayout(cut.clips), [cut.clips]);
    const duration = layout.at(-1)?.end ?? 0;
    const [head, setHead] = useState(0);
    const [seekSerial, setSeekSerial] = useState(0);
    const [playing, setPlaying] = useState(false);
    const [safeZone, setSafeZone] = useState(false);
    const [framingPreview, setFramingPreview] = useState<CutFraming | null>(null);
    const [dock, setDock] = useState<"timeline" | "properties">("timeline");
    const [cueTarget, setCueTarget] = useState<{ id?: string; startMs: number; serial: number }>({ startMs: 0, serial: 0 });
    const cues = useMemo(() => cutCaptionTrack(cut), [cut.captions, cut.clips]);
    const [progressStore] = useState(() => createStore<CutRenderProgress | null>(() => null));
    const busy = useStore(progressStore, Boolean);
    const [error, setError] = useState("");
    const [draftOpen, setDraftOpen] = useState(false);
    const [exported, setExported] = useState<{ blob: Blob; fileName: string; revision: number; durationMs: number; uploadKey: string; resourceId?: string } | null>(null);
    const [saved, setSaved] = useState(false);
    const originalUrl = useResourceMediaUrl(reviewing ? episode.finalResourceId : undefined);
    const workspace = useRef<HTMLElement>(null);
    const videoInput = useRef<HTMLInputElement>(null);
    const audioInput = useRef<HTMLInputElement>(null);
    const overlayInput = useRef<HTMLInputElement>(null);
    const pending = useRef<AbortController | null>(null);
    useEffect(() => () => pending.current?.abort(), []);
    const position = Math.min(head, duration);
    const cue = cues.find((item) => item.startMs <= position && position < item.endMs);
    const editingCue = cues.find((item) => item.id === cueTarget.id);
    const index = position === duration ? layout.length - 1 : layout.findIndex((item) => item.end > position);
    const active = layout[index];
    const selected = active?.clip;
    const sourceMs = active ? sourceAt(active.clip, position - active.start) : 0;
    const framing = framingPreview ?? (selected ? cutFramingAt(selected, sourceMs) : ORIGINAL_FRAMING);
    const disabled = busy || !editor.ready;
    const stale = editor.sources.filter((item) => item.videoStatus === "stale").length;
    const missing = detail.segments.length - editor.sources.length;
    const hasVideo = duration > 0 || reviewing;
    const loadingCut = !hasVideo && (editor.readingDraft || (!editor.hasDraft && editor.measuring));
    const saveLabel = !busy && !reviewing && (editor.measuring && !editor.hasDraft && duration > 0 ? `正在读取镜头 ${editor.assets.length} / ${editor.sources.length}` : editor.storageStatus);
    function seek(ms: number) {
        setFramingPreview(null);
        setPreviewChoice("cut");
        setPlaying(false);
        setHead(Math.max(0, Math.min(duration, ms)));
        setSeekSerial((current) => current + 1);
    }
    function togglePlayback() {
        if (!duration || disabled) return;
        setPreviewChoice("cut");
        if (!playing && position >= duration) seek(0);
        setPlaying(!playing);
    }
    function openCaptions(time: number, id?: string) {
        seek(time);
        setCueTarget((current) => ({ id, startMs: time, serial: current.serial + 1 }));
        setPanel("captions");
        setDock("properties");
    }
    function stepFrame(delta: number) {
        seek(Math.round(((Math.round((position * CUT_FPS) / 1000) + delta) * 1000) / CUT_FPS));
    }
    function change(edit: CutEdit) {
        setMixPreview(null);
        setExported(null);
        setSaved(false);
        setFramingPreview(null);
        setPreviewChoice("cut");
        setPlaying(false);
        if (active && "id" in edit && edit.id === active.clip.id) {
            if (edit.type === "remove") setHead(active.start);
            if (edit.type === "duplicate") setHead(active.end);
            if (edit.type === "split") setHead(active.start + clipOffsetAt(active.clip, sourceAt(active.clip, edit.offsetMs)));
        }
        if (edit.type === "split" || edit.type === "splitEqual" || edit.type === "remove") workspace.current?.focus({ preventScroll: true });
        editor.change(edit);
    }
    function history(direction: "undo" | "redo") {
        setMixPreview(null);
        setExported(null);
        setSaved(false);
        setFramingPreview(null);
        setPreviewChoice("cut");
        setPlaying(false);
        editor[direction]();
    }
    function fail(reason: unknown) {
        setPlaying(false);
        setError(reason instanceof Error ? reason.message : String(reason));
    }
    async function runTask(label: string, task: (signal: AbortSignal, report: (progress: CutRenderProgress) => void) => Promise<void>) {
        if (pending.current) return;
        const controller = new AbortController();
        const signal = AbortSignal.any([controller.signal, editor.session.signal]);
        pending.current = controller;
        setPlaying(false);
        setError("");
        progressStore.setState({ kind: "indeterminate", label }, true);
        try {
            assertCurrentUserSession(editor.session);
            await task(signal, (progress) => {
                if (!signal.aborted && pending.current === controller) progressStore.setState(progress, true);
            });
        } catch (reason) {
            if (!controller.signal.aborted) fail(reason);
        } finally {
            pending.current = null;
            progressStore.setState(null, true);
        }
    }
    function exportCut(format: "mp4" | "timeline" | "storyboard") {
        void runTask("正在准备本机导出…", async (signal, report) => {
            const fileBase = `${title}-第${episode.number}集`;
            if (format === "timeline") {
                const { createTimelineStudioProject, hasPartialAudioFade } = await import("@/services/drama-timeline-studio");
                const blob = await createTimelineStudioProject(cut, editor.key, aspectRatio, signal, report);
                signal.throwIfAborted();
                assertCurrentUserSession(editor.session);
                downloadCutFile(blob, `${fileBase}-剪辑版.timeline`);
                if (needsCutMixdown(cut)) void message.info("工程已下载，混音已合并为一条音轨。可在本机剪辑稿中继续调整各条声音。", 8);
                else if (hasPartialAudioFade(cut)) void message.info("工程已下载。切在淡入淡出中间的原声，请在 Timeline Studio 核对音量。本机导出的 MP4 保留完整淡化。", 8);
                return;
            }
            setExported(null);
            setSaved(false);
            const sequence = format === "storyboard" ? await editor.storyboardCut(signal) : cut;
            const { blob, durationMs } = await (await import("@/services/drama-cut-render")).renderEpisodeCut(sequence, editor.key, aspectRatio, signal, report);
            signal.throwIfAborted();
            assertCurrentUserSession(editor.session);
            const fileName = `${fileBase}-${format === "storyboard" ? "分镜版" : "剪辑版"}.mp4`;
            downloadCutFile(blob, fileName);
            if (episode.stage === "render" || episode.stage === "done") setExported({ blob, fileName, revision: episode.revision, durationMs, uploadKey: crypto.randomUUID() });
            else void message.success(`已在本机导出 ${fileName}`);
        });
    }
    function publish() {
        if (!exported) return;
        void runTask("正在保存本集成片…", async (signal, report) => {
            let resourceId = exported.resourceId;
            if (exported.revision !== episode.revision && !(resourceId && resourceId === episode.finalResourceId)) throw new Error("本集已修改，请重新导出后保存。");
            if (!resourceId) {
                report({ kind: "indeterminate", label: "正在上传本集成片…" });
                const resource = await uploadResourceFile(exported.blob, "video", { fileName: exported.fileName, durationMs: exported.durationMs, expectedUserId: editor.session.userId, signal, idempotencyKey: exported.uploadKey }, (loaded, total) => {
                    if (loaded < total) report({ kind: "determinate", label: "正在上传本集成片…", percent: Math.floor((loaded / total) * 100) });
                    else report({ kind: "indeterminate", label: "正在等待上传确认…" });
                });
                resourceId = resource.id;
                setExported({ ...exported, resourceId });
            }
            signal.throwIfAborted();
            assertCurrentUserSession(editor.session);
            report({ kind: "indeterminate", label: "正在登记本集成片…" });
            await saveDramaFinal(projectId, episode.id, resourceId, exported.revision, signal);
            setExported(null);
            setSaved(true);
            setPreviewChoice("original");
            onFinalSaved();
        });
    }
    function importFile(file: File | undefined, kind: "video" | "audio" | "voice" | "ambience" | "overlay", dropTime?: number) {
        if (!file) return;
        void runTask(`正在导入 ${file.name}`, async (signal) => {
            const mediaType = kind === "video" || kind === "overlay" ? "video" : "audio";
            if (!file.type.startsWith(`${mediaType}/`)) throw new Error(mediaType === "audio" ? "请选择音频文件" : "请选择视频文件");
            const asset = await importCutFile(file, editor.key);
            signal.throwIfAborted();
            assertCurrentUserSession(editor.session);
            if (kind === "audio") change({ type: "music", music: { asset, startMs: dropTime ?? 0, volume: 0.5 } });
            else if (kind === "voice" || kind === "ambience") change({ type: "audioLayer", layer: { id: crypto.randomUUID(), role: kind, asset, startMs: dropTime ?? (position < duration ? position : 0), volume: kind === "voice" ? 1 : 0.35 } });
            else if (kind === "overlay") {
                const startMs = dropTime ?? (position < duration ? position : 0);
                change({ type: "overlay", overlay: { asset, startMs, durationMs: Math.min(duration - startMs, asset.durationMs), corner: "tr", scale: 0.35 } });
                seek(startMs);
            } else {
                change({ type: "append", clip: wholeClip(asset, crypto.randomUUID()) });
                seek(duration);
            }
            setPanel(mediaType === "audio" ? "audio" : kind === "overlay" ? "overlay" : "picture");
            setDock(kind === "video" ? "timeline" : "properties");
        });
    }
    return (
        <section
            ref={workspace}
            className="episode-cut"
            data-layout={hasVideo ? (reviewing ? "review" : "edit") : "start"}
            data-dock={dock}
            aria-label="本集剪辑工作区"
            tabIndex={-1}
            onPointerUp={(event) => {
                if (event.isPrimary && event.button === 0 && (event.target as Element).closest(".cut-block, .cut-tools button, .cut-transport button")) event.currentTarget.focus({ preventScroll: true });
            }}
            onKeyDown={(event) => {
                const target = event.target as HTMLElement;
                if (disabled || reviewing || event.defaultPrevented || event.nativeEvent.isComposing || event.altKey || !event.currentTarget.contains(target)) return;
                if (target.closest("input:not([data-cut-playhead]), textarea, video, select, [role=slider]:not([data-cut-playhead]), [role=combobox], [role=radio], [contenteditable=true]")) return;
                const key = event.key.toLowerCase();
                if (event.metaKey || event.ctrlKey) {
                    if (key === "b" && !event.shiftKey && active) {
                        event.preventDefault();
                        const offsetMs = position - active.start;
                        if (!event.repeat && canSplitClip(active.clip, offsetMs)) change({ type: "split", id: active.clip.id, offsetMs, newId: crypto.randomUUID() });
                    } else if (key === "z" || (key === "y" && !event.shiftKey)) {
                        event.preventDefault();
                        const redo = event.shiftKey || key === "y";
                        if (redo ? editor.canRedo : editor.canUndo) history(redo ? "redo" : "undo");
                    }
                    return;
                }
                if (active && (key === "delete" || key === "backspace") && (target === event.currentTarget || target.closest(".cut-picture-lane, .cut-ruler, .cut-tools, .cut-transport"))) {
                    event.preventDefault();
                    if (!event.repeat) change({ type: "remove", id: active.clip.id });
                } else if (event.code === "Space" && (!target.closest("button,summary") || target.closest(".cut-block"))) {
                    event.preventDefault();
                    if (!event.repeat) togglePlayback();
                } else if (duration && (event.key === "ArrowLeft" || event.key === "ArrowRight")) {
                    event.preventDefault();
                    stepFrame((event.key === "ArrowRight" ? 1 : -1) * (event.shiftKey ? 10 : 1));
                }
            }}
        >
            <header className="cut-toolbar">
                <div className="cut-heading">
                    <div className="cut-heading-title">
                        {onToggleRail ? (
                            <Button
                                size="small"
                                type="text"
                                className="cut-rail-toggle"
                                icon={railCollapsed ? <PanelLeftOpen /> : <PanelLeftClose />}
                                aria-label={railCollapsed ? "展开剧集栏" : "收起剧集栏"}
                                title={railCollapsed ? "展开剧集栏" : "收起剧集栏"}
                                aria-pressed={railCollapsed}
                                onClick={onToggleRail}
                            />
                        ) : null}
                        <h2 title={episode.title}>{episode.title}</h2>
                    </div>
                    <div className="cut-meta">
                        <span>第 {episode.number} 集</span>
                        <span>
                            <Ratio />
                            {aspectRatio}
                        </span>
                        {saveLabel && (
                            <span className="cut-save" role="status">
                                {saveLabel}
                            </span>
                        )}
                    </div>
                </div>
                {hasVideo && (
                    <div className="cut-actions">
                        {reviewing ? (
                            <>
                                <Button
                                    size="small"
                                    type="primary"
                                    disabled={busy}
                                    onClick={() => {
                                        setError("");
                                        setEditSource("cut");
                                        setPreviewChoice("cut");
                                    }}
                                >
                                    继续剪辑
                                </Button>
                                <Button size="small" icon={<ArrowDownToLine />} onClick={() => void downloadResource(episode.finalResourceId!, `${title}-第${episode.number}集.mp4`).catch(fail)}>
                                    下载成片
                                </Button>
                            </>
                        ) : (
                            <>
                                <Button
                                    size="small"
                                    icon={<Wand2 />}
                                    title="一键统一全集响度、柔化段间音频接点并裁去尾帧续接余量（支持撤销）"
                                    disabled={disabled || !cut.clips.length}
                                    onClick={() => {
                                        change({ type: "polishDrama" });
                                        void message.success("已应用一键精修：响度统一、接点柔化与智能呼吸剪点");
                                    }}
                                >
                                    <span className="cut-action-label">一键精修音画</span>
                                </Button>
                                <Button size="small" icon={<Upload />} aria-label="导入视频" title="导入视频" disabled={disabled} onClick={() => videoInput.current?.click()}>
                                    <span className="cut-action-label">导入视频</span>
                                </Button>
                                <Button size="small" disabled={disabled} icon={<FileVideo />} aria-label="下载工程" title="下载工程" onClick={() => exportCut("timeline")}>
                                    <span className="cut-action-label">下载工程</span>
                                </Button>
                                <Button size="small" type="primary" disabled={disabled} icon={<ArrowDownToLine />} onClick={() => exportCut("mp4")}>
                                    本机导出 MP4
                                </Button>
                            </>
                        )}
                    </div>
                )}
            </header>
            <CutTaskProgress store={progressStore} onCancel={() => pending.current?.abort()} />
            {exported && (
                <div className="cut-actions" role="status">
                    <span>已在本机导出 {exported.fileName}</span>
                    <Button size="small" disabled={busy} onClick={publish}>
                        上传并保存为本集成片
                    </Button>
                </div>
            )}
            {saved && (
                <span className="cut-save" role="status">
                    已保存为本集成片
                </span>
            )}
            <input
                hidden
                type="file"
                ref={videoInput}
                aria-label="本机视频文件"
                accept="video/*"
                onChange={(event) => {
                    importFile(event.target.files?.[0], "video");
                    event.target.value = "";
                }}
            />
            <input
                hidden
                type="file"
                ref={audioInput}
                aria-label="本机配乐文件"
                accept="audio/*"
                onChange={(event) => {
                    importFile(event.target.files?.[0], "audio");
                    event.target.value = "";
                }}
            />
            <input
                hidden
                type="file"
                ref={overlayInput}
                aria-label="本机画中画文件"
                accept="video/*"
                onChange={(event) => {
                    importFile(event.target.files?.[0], "overlay");
                    event.target.value = "";
                }}
            />
            {error && (
                <p className="cut-notice" role="alert">
                    {error}
                </p>
            )}
            {editor.storageError && (hasVideo || !editor.draftReadFailed) && (
                <p className="cut-notice" role="alert">
                    {editor.storageError}{" "}
                    <Button size="small" type="link" onClick={editor.draftReadFailed ? editor.retryRead : editor.retrySave}>
                        重试
                    </Button>
                </p>
            )}
            {editor.sourceErrors.length > 0 && (
                <div className="cut-notice" role="alert">
                    {editor.sourceErrors.join(" · ")}{" "}
                    <Button size="small" type="link" onClick={editor.retrySources}>
                        在本机读取源文件
                    </Button>
                </div>
            )}
            {episode.finalResourceId && !reviewing && (
                <SegmentedControl<"original" | "cut">
                    size="sm"
                    className="cut-mode"
                    ariaLabel="预览版本"
                    value={reviewing ? "original" : "cut"}
                    options={[
                        { value: "original", label: sampleReview ? "样片" : "原始成片" },
                        { value: "cut", label: "剪辑预览" },
                    ]}
                    onChange={(choice) => {
                        if (busy) return;
                        setPlaying(false);
                        setError("");
                        setPreviewChoice(choice);
                    }}
                />
            )}
            <div className="cut-workbody">
                {hasVideo ? (
                    <div className={`cut-desk ${reviewing ? "is-original" : ""}`}>
                        <section className="cut-viewer" aria-label="剪辑监看">
                            {reviewing ? (
                                <div className="cut-monitor">
                                    {originalUrl ? (
                                        <video
                                            key={originalUrl}
                                            className="cut-original-preview"
                                            aria-label={sampleReview ? "本集样片" : "本集成片"}
                                            src={originalUrl}
                                            controls
                                            playsInline
                                            preload="metadata"
                                            onError={() => fail("成片暂时无法播放，可下载视频查看。")}
                                        />
                                    ) : (
                                        <span role="status">正在读取成片…</span>
                                    )}
                                </div>
                            ) : (
                                <CutPreview
                                    active={active}
                                    nextClip={layout[index + 1]?.clip}
                                    framing={framing}
                                    caption={cue?.text ?? ""}
                                    captionStyle={cut.captionStyle}
                                    safeZone={safeZone}
                                    storageKey={editor.key}
                                    ratio={aspectRatio}
                                    position={position}
                                    seekSerial={seekSerial}
                                    playing={playing}
                                    music={cut.music}
                                    layers={cut.audioLayers}
                                    mixUrl={mixUrl}
                                    timelineDuration={duration}
                                    clips={cut.clips}
                                    index={index}
                                    overlay={cut.overlay}
                                    onTime={setHead}
                                    onEnd={() => {
                                        if (active) {
                                            setHead(active.end);
                                            if (active.end >= duration) setPlaying(false);
                                        }
                                    }}
                                    onError={fail}
                                />
                            )}
                            {!reviewing && (
                                <div className="cut-transport">
                                    <span className="cut-time cut-timecode" title={`时：分：秒：帧，每秒 ${CUT_FPS} 帧`}>
                                        {cutTimecode(position)}
                                        <span> / {cutTimecode(duration)}</span>
                                        <small>{CUT_FPS} fps</small>
                                    </span>
                                    <div>
                                        <Button size="small" type="text" aria-label="上一片段" disabled={!active || disabled} icon={<SkipBack />} onClick={() => seek(layout[Math.max(0, index - 1)].start)} />
                                        <Button size="small" type="text" aria-label="上一帧" title="上一帧（←）" disabled={!position || disabled} icon={<StepBack />} onClick={() => stepFrame(-1)} />
                                        <Button size="small" aria-label={playing ? "暂停预览" : "播放剪辑"} disabled={!duration || disabled} icon={playing ? <Pause /> : <Play />} onClick={togglePlayback} />
                                        <Button size="small" type="text" aria-label="下一帧" title="下一帧（→）" disabled={position >= duration || disabled} icon={<StepForward />} onClick={() => stepFrame(1)} />
                                        <Button size="small" type="text" aria-label="下一片段" disabled={!layout[index + 1] || disabled} icon={<SkipForward />} onClick={() => seek(layout[index + 1].start)} />
                                        {aspectRatio === "9:16" && (
                                            <Button
                                                size="small"
                                                type={safeZone ? "default" : "text"}
                                                aria-pressed={safeZone}
                                                aria-label="竖屏短剧安全区参考线"
                                                title="显示/隐藏抖音红果等竖屏短剧安全区参考线（不导出进成片）"
                                                icon={<Frame />}
                                                onClick={() => setSafeZone((v) => !v)}
                                            >
                                                安全区
                                            </Button>
                                        )}
                                    </div>
                                </div>
                            )}
                        </section>
                        {reviewing && (episode.synopsis || episode.finalStale || sampleReview) && (
                            <aside className="cut-film-notes">
                                {episode.synopsis && (
                                    <div>
                                        <h3>本集简介</h3>
                                        <p>{episode.synopsis}</p>
                                    </div>
                                )}
                                {episode.finalStale && <p className="cut-notice">这版成片尚未包含最新分镜。</p>}
                                {sampleReview && (
                                    <div className="cut-approval">
                                        <p>确认这集的画风和角色后，将继续制作后续剧集。</p>
                                        <Button icon={<CheckCheck />} disabled={sampleReview.blocked} loading={sampleReview.pending} onClick={sampleReview.approve}>
                                            确认样片，继续全剧
                                        </Button>
                                    </div>
                                )}
                            </aside>
                        )}
                        {!reviewing && (
                            <aside className="cut-inspector">
                                <div className="cut-panel-tabs" aria-label="剪辑面板">
                                    {(
                                        [
                                            ["picture", "画面"],
                                            ["clip", "精剪"],
                                            ["audio", "混音"],
                                            ["captions", "字幕"],
                                            ["overlay", "画中画"],
                                            ["assets", "素材"],
                                        ] as const
                                    ).map(([value, label]) => (
                                        <button key={value} type="button" aria-pressed={panel === value} onClick={() => (value === "captions" ? openCaptions(position, cue?.id) : setPanel(value))}>
                                            {label}
                                        </button>
                                    ))}
                                </div>
                                {panel === "picture" && selected ? (
                                    <CutPictureTools
                                        clip={selected}
                                        framing={framing}
                                        sourceMs={sourceMs}
                                        disabled={disabled}
                                        onPreview={(next) => {
                                            setPlaying(false);
                                            setFramingPreview(next);
                                        }}
                                        onChange={(edit) => {
                                            change(edit);
                                            if (edit.type === "speed") seek(active.start);
                                        }}
                                    />
                                ) : panel === "audio" ? (
                                    <CutAudioTools
                                        cut={cut}
                                        clip={selected}
                                        first={index === 0}
                                        duration={duration}
                                        disabled={disabled}
                                        rendered={!!mixUrl}
                                        onChange={change}
                                        onImport={importFile}
                                        onMix={() => {
                                            if (mixUrl) {
                                                setPlaying(false);
                                                setMixPreview(null);
                                                return;
                                            }
                                            void runTask("正在渲染混音试听…", async (signal, report) => {
                                                const { blob } = await (await import("@/services/drama-cut-render")).renderEpisodeCut(cut, editor.key, aspectRatio, signal, report, true);
                                                signal.throwIfAborted();
                                                setMixPreview({ cut, url: URL.createObjectURL(blob) });
                                                if (position >= duration) seek(0);
                                                setPlaying(true);
                                            });
                                        }}
                                    />
                                ) : panel === "overlay" ? (
                                    <CutOverlayTools overlay={cut.overlay} duration={duration} disabled={disabled} onImport={() => overlayInput.current?.click()} onChange={change} />
                                ) : panel === "captions" ? (
                                    <CutCueTools
                                        key={`${cueTarget.serial}-${editingCue?.startMs}-${editingCue?.endMs}-${editingCue?.text ?? ""}`}
                                        cues={cues}
                                        captionStyle={cut.captionStyle}
                                        target={cueTarget}
                                        duration={duration}
                                        position={position}
                                        disabled={disabled}
                                        filename={`${title}-第${episode.number}集`}
                                        onChange={(next) => change({ type: "captions", cues: next })}
                                        onStyleChange={(style) => change({ type: "captionStyle", style })}
                                        onSelect={openCaptions}
                                    />
                                ) : panel === "assets" ? (
                                    <div className="cut-asset-list">
                                        {editor.assets.map((asset) => (
                                            <div className="cut-asset" key={asset.segmentIndex ?? "final"}>
                                                <MediaThumb alt="" resourceId={asset.posterId} />
                                                <span>
                                                    {asset.name}
                                                    <small>{formatClock(asset.durationMs)}</small>
                                                </span>
                                                <Button size="small" type="text" disabled={disabled} aria-label={`追加${asset.name}`} icon={<Plus />} onClick={() => change({ type: "append", clip: wholeClip(asset, crypto.randomUUID()) })} />
                                            </div>
                                        ))}
                                        {!editor.assets.length && <p>{editor.measuring ? "正在读取本集镜头…" : "本集暂无就绪视频，可导入本机素材。"}</p>}
                                    </div>
                                ) : (
                                    <div className="cut-fields">
                                        {selected ? (
                                            <>
                                                <div className="cut-clip-title">
                                                    <Film />
                                                    <strong>{selected.asset.name}</strong>
                                                </div>
                                                <div className="cut-trim">
                                                    {(
                                                        [
                                                            ["inMs", "入点"],
                                                            ["outMs", "出点"],
                                                        ] as const
                                                    ).map(([field, label]) => (
                                                        <label key={field}>
                                                            {label}（秒）
                                                            <InputNumber
                                                                size="small"
                                                                aria-label={label}
                                                                min={field === "inMs" ? 0 : (selected.inMs + MIN_CUT_MS) / 1000}
                                                                max={field === "inMs" ? (selected.outMs - MIN_CUT_MS) / 1000 : selected.asset.durationMs / 1000}
                                                                step={0.1}
                                                                precision={3}
                                                                disabled={disabled}
                                                                value={selected[field] / 1000}
                                                                onChange={(value) => {
                                                                    if (value !== null) change({ type: "trim", id: selected.id, inMs: selected.inMs, outMs: selected.outMs, [field]: Math.round(value * 1000) });
                                                                }}
                                                            />
                                                        </label>
                                                    ))}
                                                </div>
                                                {!cut.captions && (
                                                    <label>
                                                        片段字幕
                                                        <Input.TextArea
                                                            id="episode-cut-caption"
                                                            aria-label="片段字幕"
                                                            value={selected.caption}
                                                            maxLength={160}
                                                            disabled={disabled}
                                                            onChange={(event) => change({ type: "caption", id: selected.id, text: event.target.value })}
                                                            autoSize={{ minRows: 1, maxRows: 3 }}
                                                            placeholder="输入画面字幕"
                                                        />
                                                    </label>
                                                )}
                                                <label>
                                                    原声音量 · {Math.round(selected.volume * 100)}%
                                                    <input
                                                        id="cut-source-volume"
                                                        aria-label="原声音量"
                                                        type="range"
                                                        min={0}
                                                        max={100}
                                                        value={Math.round(selected.volume * 100)}
                                                        disabled={disabled}
                                                        onChange={(event) => change({ type: "volume", id: selected.id, value: Number(event.target.value) / 100 })}
                                                    />
                                                </label>
                                                <div className="cut-actions">
                                                    <Button
                                                        size="small"
                                                        disabled={!index || disabled}
                                                        icon={<ArrowLeft />}
                                                        onClick={() => {
                                                            change({ type: "move", id: selected.id, to: index - 1 });
                                                            seek(layout[index - 1].start);
                                                        }}
                                                    >
                                                        前移
                                                    </Button>
                                                    <Button
                                                        size="small"
                                                        disabled={!layout[index + 1] || disabled}
                                                        icon={<ArrowRight />}
                                                        onClick={() => {
                                                            change({ type: "move", id: selected.id, to: index + 1 });
                                                            seek(active.start + layout[index + 1].end - layout[index + 1].start);
                                                        }}
                                                    >
                                                        后移
                                                    </Button>
                                                    {selected.asset.segmentIndex !== undefined && (
                                                        <Button size="small" type="link" onClick={() => onOpenSegment(selected.asset.segmentIndex!)}>
                                                            看分镜
                                                        </Button>
                                                    )}
                                                </div>
                                            </>
                                        ) : (
                                            <p>选中时间线片段可调整入点、出点和字幕。</p>
                                        )}
                                        {cut.music && (
                                            <div className="cut-music-fields">
                                                <strong>{cut.music.asset.name}</strong>
                                                <label>
                                                    配乐起点（秒）
                                                    <InputNumber
                                                        size="small"
                                                        id="cut-music-start"
                                                        disabled={disabled}
                                                        aria-label="配乐起点"
                                                        min={0}
                                                        max={duration / 1000}
                                                        step={0.1}
                                                        value={cut.music.startMs / 1000}
                                                        onChange={(value) => {
                                                            if (value !== null && cut.music) change({ type: "music", music: { ...cut.music, startMs: Math.round(value * 1000) } });
                                                        }}
                                                    />
                                                </label>
                                                <label>
                                                    配乐音量 · {Math.round(cut.music.volume * 100)}%
                                                    <input
                                                        type="range"
                                                        aria-label="配乐音量"
                                                        min={0}
                                                        max={100}
                                                        disabled={disabled}
                                                        value={Math.round(cut.music.volume * 100)}
                                                        onChange={(event) => cut.music && change({ type: "music", music: { ...cut.music, volume: Number(event.target.value) / 100 } })}
                                                    />
                                                </label>
                                                <Button size="small" disabled={disabled} onClick={() => change({ type: "music", music: null })}>
                                                    移除配乐
                                                </Button>
                                            </div>
                                        )}
                                    </div>
                                )}
                            </aside>
                        )}
                    </div>
                ) : editor.draftReadFailed ? (
                    <WorkspaceErrorState title="无法读取本机剪辑稿" description={editor.storageError} onRetry={editor.retryRead} />
                ) : loadingCut ? (
                    <WorkspaceLoadingState label={editor.readingDraft ? "正在打开本集剪辑稿" : "正在读取镜头"} rows={0} />
                ) : (
                    <CutStart
                        detail={detail}
                        assets={editor.assets}
                        draft={editor.hasDraft}
                        unavailable={editor.sourceErrors.length > 0}
                        disabled={disabled}
                        canUndo={editor.canUndo}
                        onUndo={() => history("undo")}
                        onImport={() => videoInput.current?.click()}
                        onDropFiles={(files) => (files.length === 1 ? importFile(files[0], "video") : fail("请一次拖入一个视频，后续片段可用「导入视频」追加。"))}
                        onAdd={(asset) => change({ type: "append", clip: wholeClip(asset, crypto.randomUUID()) })}
                        onOpenStudio={onOpenStudio}
                        onOpenSegment={onOpenSegment}
                    />
                )}
                {!reviewing && duration > 0 && (
                    <div className="cut-mobile-dock" role="group" aria-label="剪辑区视图">
                        <button type="button" aria-pressed={dock === "timeline"} onClick={() => setDock("timeline")}>
                            时间线
                        </button>
                        <button type="button" aria-pressed={dock === "properties"} onClick={() => setDock("properties")}>
                            属性
                        </button>
                    </div>
                )}
                {!reviewing && duration > 0 && (
                    <CutTimeline
                        storageKey={editor.key}
                        layout={layout}
                        active={reviewing ? undefined : active}
                        position={position}
                        duration={duration}
                        music={cut.music}
                        layers={cut.audioLayers}
                        overlay={cut.overlay}
                        cues={cues}
                        onTitleCard={(atMs, text, durationMs) => {
                            void runTask("正在本机制作黑底字卡…", async (signal) => {
                                const { createCutTitleCard } = await import("@/services/drama-cut-render");
                                const file = await createCutTitleCard(text, durationMs, aspectRatio, signal);
                                signal.throwIfAborted();
                                const asset = await importCutFile(file, editor.key);
                                signal.throwIfAborted();
                                change({ type: "insert", atMs, clip: wholeClip(asset, crypto.randomUUID()), rightId: crypto.randomUUID() });
                                seek(atMs);
                                setDock("timeline");
                            });
                        }}
                        onImport={importFile}
                        onSetKey={() => {
                            if (!selected) return;
                            change({ type: "framingKey", id: selected.id, sourceMs, framing });
                            setPanel("picture");
                            setDock("properties");
                        }}
                        onSourceAudio={(time) => {
                            seek(time);
                            setPanel("clip");
                            setDock("properties");
                            requestAnimationFrame(() => document.getElementById("cut-source-volume")?.focus());
                        }}
                        onMoveCue={(item, startMs) => {
                            try {
                                change({ type: "captions", cues: editedCueTrack(cues, [{ ...item, startMs, endMs: startMs + item.endMs - item.startMs }], duration) });
                            } catch (reason) {
                                fail(reason);
                            }
                        }}
                        onOverlay={() => {
                            setPreviewChoice("cut");
                            setPanel("overlay");
                            setDock("properties");
                            if (!cut.overlay) overlayInput.current?.click();
                            else seek(cut.overlay.startMs);
                        }}
                        onSeek={seek}
                        onKeyframe={(time) => {
                            seek(time);
                            setPanel("picture");
                            setDock("properties");
                        }}
                        onChange={change}
                        onLayer={(layer) => {
                            seek(layer.startMs);
                            setPanel("audio");
                            setDock("properties");
                            requestAnimationFrame(() => document.getElementById(`cut-layer-${layer.id}`)?.focus());
                        }}
                        onMusic={() => {
                            if (!cut.music) {
                                audioInput.current?.click();
                                return;
                            }
                            seek(cut.music.startMs);
                            setPanel("clip");
                            setDock("properties");
                            requestAnimationFrame(() => document.getElementById("cut-music-start")?.focus());
                        }}
                        onCaption={openCaptions}
                        undo={() => history("undo")}
                        redo={() => history("redo")}
                        canUndo={editor.canUndo}
                        canRedo={editor.canRedo}
                        disabled={disabled}
                    />
                )}
            </div>
            {editor.sources.length > 0 && (
                <details className="cut-original">
                    <summary>
                        <ChevronRight />
                        分镜合成与剪映导出
                    </summary>
                    <div className="cut-original-body">
                        <p>
                            使用本集分镜顺序。{missing > 0 && `跳过 ${missing} 段未就绪视频。`}
                            {stale > 0 && `${stale} 段沿用旧版视频。`}
                        </p>
                        <div className="cut-actions">
                            {reviewing && !editor.hasDraft && (
                                <Button
                                    size="small"
                                    disabled={disabled}
                                    onClick={() => {
                                        setError("");
                                        setEditSource("segments");
                                        setPreviewChoice("cut");
                                    }}
                                >
                                    从分镜开始剪辑
                                </Button>
                            )}
                            <Button size="small" disabled={busy || editor.measuring} onClick={() => exportCut("storyboard")}>
                                按分镜在本机合成 MP4
                            </Button>
                            <Button size="small" aria-expanded={draftOpen} onClick={() => setDraftOpen(!draftOpen)}>
                                导出剪映草稿
                            </Button>
                        </div>
                        {draftOpen && <JianyingDraftPanel projectId={projectId} episodeId={episode.id} episodeLabel={`第 ${episode.number} 集`} onClose={() => setDraftOpen(false)} />}
                    </div>
                </details>
            )}
        </section>
    );
}
