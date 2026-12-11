import { Button } from "antd";
import { ChevronLeft, ChevronRight, Clapperboard, Copy, Download, ImageOff, ImagePlus, LoaderCircle, SquarePen, X } from "lucide-react";
import { lazy, Suspense, useEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from "react";

import { RelativeTime } from "@/components/ui/product/relative-time";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import { taskBillingLabel } from "@/lib/generation-task-billing";
import type { GenerationTask } from "@/services/api/task-center";
import type { WorkbenchKind } from "@/services/api/workbench";

import type { WorkbenchOutput } from "./workbench-batches";
import type { GalleryBatch } from "./workbench-gallery";
import "./workbench-video-player.css";

const WorkbenchVideoPlayer = lazy(() => import("./workbench-video-player").then((module) => ({ default: module.WorkbenchVideoPlayer })));

function elapsedLabel(task: GenerationTask) {
    const start = Date.parse(task.startedAt || task.createdAt);
    const end = task.completedAt ? Date.parse(task.completedAt) : Number.NaN;
    if (!Number.isFinite(start) || !Number.isFinite(end)) return "";
    const seconds = Math.max(0, Math.round((end - start) / 1000));
    return seconds < 60 ? `${seconds} 秒` : `${Math.floor(seconds / 60)} 分 ${seconds % 60} 秒`;
}

function isEditableTarget(target: EventTarget | null) {
    return target instanceof HTMLElement && (target.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName));
}

export function WorkbenchViewer({
    kind,
    batch,
    outputKey,
    detail,
    presetName,
    onNavigate,
    onClose,
    onDownload,
    onUseAsReference,
    onMakeVideo,
    onReuse,
    onCopyPrompt,
}: {
    kind: WorkbenchKind;
    batch: GalleryBatch | null;
    outputKey: string | null;
    detail?: GenerationTask;
    presetName?: string;
    onNavigate: (output: WorkbenchOutput) => void;
    onClose: () => void;
    onDownload: (output: WorkbenchOutput) => void;
    onUseAsReference?: (output: WorkbenchOutput) => void;
    onMakeVideo?: (output: WorkbenchOutput) => void;
    onReuse: (task: GenerationTask) => void;
    onCopyPrompt: (prompt: string) => void;
}) {
    const outputs = batch?.outputs || [];
    const index = Math.max(
        0,
        outputs.findIndex((item) => item.key === outputKey),
    );
    const output = outputs[index];
    const task = output ? batch?.tasks.find((item) => item.id === output.taskId) : undefined;
    const [size, setSize] = useState<{ key: string; width: number; height: number } | null>(null);
    const [failedKey, setFailedKey] = useState("");
    const [videoFullscreen, setVideoFullscreen] = useState(false);
    const open = Boolean(batch && output);
    const stageRef = useRef<HTMLDivElement>(null);
    const promptHidden = detail?.promptHidden || task?.promptHidden || batch?.promptHidden;
    const prompt = promptHidden ? "" : detail?.prompt || task?.prompt || batch?.prompt || "";
    const handlePlaybackKey = (event: ReactKeyboardEvent) => {
        const fullscreenElement = document.fullscreenElement;
        if (event.key === "Escape" && event.type === "keydown" && (videoFullscreen || (fullscreenElement && stageRef.current?.contains(fullscreenElement)))) {
            event.preventDefault();
            event.stopPropagation();
            if (fullscreenElement) void document.exitFullscreen().catch(() => undefined);
            return;
        }
        if (event.code !== "Space" || event.altKey || event.ctrlKey || event.metaKey || isEditableTarget(event.target)) return;
        const target = event.target instanceof Element ? event.target : null;
        const video = stageRef.current?.querySelector("video");
        if (!video || target?.closest("button, input, [role=slider], [role=button]")) return;
        // 同时拦截原生媒体 keyup 和播放器 keydown，空格只由这一处切换一次。
        event.preventDefault();
        event.stopPropagation();
        if (event.type === "keyup" || event.repeat) return;
        if (video.paused) void video.play().catch(() => undefined);
        else video.pause();
    };

    useEffect(() => {
        if (!open) return;
        const syncFullscreen = () => setVideoFullscreen(Boolean(document.fullscreenElement && stageRef.current?.contains(document.fullscreenElement)));
        syncFullscreen();
        document.addEventListener("fullscreenchange", syncFullscreen);
        return () => document.removeEventListener("fullscreenchange", syncFullscreen);
    }, [open]);

    useEffect(() => {
        if (!open) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || isEditableTarget(event.target)) return;
            const target = event.target instanceof Element ? event.target : null;
            // 原生媒体控件的键盘事件会重定向到 video，左右键留给播放器快进。
            if (target?.closest("video, button, [role=slider], [role=button], [data-media-player]")) return;
            if (outputs.length < 2) return;
            if (event.key === "ArrowLeft") onNavigate(outputs[(index - 1 + outputs.length) % outputs.length]);
            if (event.key === "ArrowRight") onNavigate(outputs[(index + 1) % outputs.length]);
        };
        window.addEventListener("keydown", onKeyDown);
        return () => window.removeEventListener("keydown", onKeyDown);
    }, [index, onNavigate, open, outputs]);

    const billing = detail?.billing || task?.billing;
    const elapsed = task ? elapsedLabel(detail || task) : "";
    const dimensions = output && size?.key === output.key ? `${size.width} × ${size.height}` : output?.width && output.height ? `${output.width} × ${output.height}` : "";

    return (
        <AppModal
            open={open}
            flush
            footer={null}
            closable={false}
            centered
            width="min(1240px, calc(100vw - 32px))"
            onCancel={onClose}
            keyboard={!videoFullscreen}
            className={`wb-viewer-modal${kind === "video" ? " wb-video-viewer-modal" : ""}`}
            title={null}
            afterOpenChange={(visible) => {
                if (visible && kind === "video") stageRef.current?.focus();
            }}
        >
            {batch && output ? (
                <div className={`wb-viewer${kind === "video" ? " wb-video-viewer" : ""}`} onKeyDownCapture={handlePlaybackKey} onKeyUpCapture={handlePlaybackKey}>
                    <div className="wb-viewer-stage" ref={stageRef} tabIndex={kind === "video" ? -1 : undefined}>
                        {kind === "video" ? (
                            <div className="wb-video-stage-head">
                                <span>
                                    <Clapperboard aria-hidden />
                                    视频预览
                                </span>
                                <span>{dimensions ? `${dimensions} px` : "原始比例"}</span>
                            </div>
                        ) : null}
                        <div className="wb-viewer-canvas">
                            {failedKey === output.key ? (
                                <span className="wb-viewer-empty">
                                    <ImageOff />
                                    <span>预览不可用，作品可能已被删除</span>
                                </span>
                            ) : output.kind === "video" ? (
                                <Suspense
                                    fallback={
                                        <span className="wb-viewer-empty" role="status">
                                            <LoaderCircle className="wb-spin" />
                                            正在打开视频
                                        </span>
                                    }
                                >
                                    <WorkbenchVideoPlayer
                                        key={output.key}
                                        src={output.url}
                                        poster={output.posterUrl}
                                        mimeType={output.mimeType}
                                        title={batch.toolName || "视频作品"}
                                        onMetadata={(width, height) => setSize({ key: output.key, width, height })}
                                        onError={() => setFailedKey(output.key)}
                                    />
                                </Suspense>
                            ) : (
                                <img
                                    key={output.key}
                                    src={output.url}
                                    alt={prompt.slice(0, 60) || "生成结果"}
                                    style={output.thumbUrl ? { backgroundImage: `url("${output.thumbUrl}")` } : undefined}
                                    onLoad={(event) => setSize({ key: output.key, width: event.currentTarget.naturalWidth, height: event.currentTarget.naturalHeight })}
                                    onError={() => setFailedKey(output.key)}
                                />
                            )}
                            {outputs.length > 1 ? (
                                <>
                                    <span className="wb-viewer-counter">
                                        {index + 1} / {outputs.length}
                                    </span>
                                    <button type="button" className="wb-viewer-nav is-prev" data-icon-only aria-label="上一个" onClick={() => onNavigate(outputs[(index - 1 + outputs.length) % outputs.length])}>
                                        <ChevronLeft />
                                    </button>
                                    <button type="button" className="wb-viewer-nav is-next" data-icon-only aria-label="下一个" onClick={() => onNavigate(outputs[(index + 1) % outputs.length])}>
                                        <ChevronRight />
                                    </button>
                                </>
                            ) : null}
                        </div>
                        {outputs.length > 1 ? (
                            <div className="wb-viewer-strip" role="listbox" aria-label="同批作品">
                                {outputs.map((item, itemIndex) => (
                                    <button key={item.key} type="button" role="option" aria-selected={item.key === output.key} aria-label={`第 ${itemIndex + 1} 个`} className={item.key === output.key ? "is-active" : ""} onClick={() => onNavigate(item)}>
                                        {item.thumbUrl ? <img src={item.thumbUrl} alt="" loading="lazy" /> : <span className="wb-viewer-strip-video" />}
                                    </button>
                                ))}
                            </div>
                        ) : null}
                        {kind === "video" ? (
                            <div className="wb-video-stage-foot">
                                <span>
                                    空格<span className="wb-video-shortcut-label">播放 / 暂停</span>
                                </span>
                                <span>
                                    Esc<span className="wb-video-shortcut-label">关闭</span>
                                </span>
                            </div>
                        ) : null}
                    </div>
                    <aside className="wb-viewer-info">
                        <header>
                            <div>
                                <span className="wb-viewer-kicker">{kind === "image" ? "图片" : "视频"}作品</span>
                                <h2>{batch.toolName || "自由创作"}</h2>
                            </div>
                            <button type="button" className="wb-icon-button" data-icon-only aria-label="关闭预览" onClick={onClose}>
                                <X />
                            </button>
                        </header>
                        <div className="wb-viewer-scroll">
                            {!promptHidden ? (
                                <section className="wb-viewer-block">
                                    <div className="wb-viewer-block-head">
                                        <span>提示词</span>
                                        <button type="button" className="wb-text-link" disabled={!prompt} onClick={() => onCopyPrompt(prompt)}>
                                            <Copy />
                                            复制
                                        </button>
                                    </div>
                                    <p className="wb-viewer-prompt">{prompt || "（无提示词）"}</p>
                                </section>
                            ) : null}
                            {batch.chips.length ? (
                                <div className="wb-viewer-tags">
                                    {batch.chips.map((chip) => (
                                        <span key={chip} className="wb-tag">
                                            {chip}
                                        </span>
                                    ))}
                                </div>
                            ) : null}
                            <dl className="wb-viewer-meta">
                                {batch.modelLabel ? (
                                    <div>
                                        <dt>模型</dt>
                                        <dd>{batch.modelLabel}</dd>
                                    </div>
                                ) : null}
                                {(detail || task)?.actualExecutionModelId ? (
                                    <div>
                                        <dt>实际执行模型</dt>
                                        <dd>
                                            {(detail || task)?.actualExecutionModelId}
                                            {(detail || task)?.compatibleModelFallback ? "（兼容模型降级）" : ""}
                                        </dd>
                                    </div>
                                ) : null}
                                {presetName ? (
                                    <div>
                                        <dt>模板</dt>
                                        <dd>{presetName}</dd>
                                    </div>
                                ) : null}
                                {dimensions ? (
                                    <div>
                                        <dt>尺寸</dt>
                                        <dd>{dimensions} px</dd>
                                    </div>
                                ) : null}
                                <div>
                                    <dt>创建</dt>
                                    <dd>
                                        <RelativeTime value={task?.createdAt || batch.createdAt} />
                                    </dd>
                                </div>
                                {elapsed ? (
                                    <div>
                                        <dt>耗时</dt>
                                        <dd>{elapsed}</dd>
                                    </div>
                                ) : null}
                                {billing ? (
                                    <div>
                                        <dt>积分</dt>
                                        <dd>{taskBillingLabel(billing)}</dd>
                                    </div>
                                ) : null}
                            </dl>
                        </div>
                        <footer className="wb-viewer-actions">
                            <Button type="primary" icon={<Download />} onClick={() => onDownload(output)}>
                                下载{output.kind === "video" ? "视频" : "原图"}
                            </Button>
                            <div className="wb-viewer-secondary">
                                {onUseAsReference && output.kind === "image" && output.resourceId ? (
                                    <Button icon={<ImagePlus />} onClick={() => onUseAsReference(output)}>
                                        用作参考图
                                    </Button>
                                ) : null}
                                {onMakeVideo && output.kind === "image" && output.resourceId ? (
                                    <Button icon={<Clapperboard />} onClick={() => onMakeVideo(output)}>
                                        做成视频
                                    </Button>
                                ) : null}
                                {task && !promptHidden ? (
                                    <Button icon={<SquarePen />} onClick={() => onReuse(task)}>
                                        复用参数
                                    </Button>
                                ) : null}
                            </div>
                        </footer>
                    </aside>
                </div>
            ) : null}
        </AppModal>
    );
}
