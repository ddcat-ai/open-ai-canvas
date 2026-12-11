import { Button, Progress, Slider } from "antd";
import { Check, LoaderCircle, MousePointer2, Pause, Play, RotateCcw, Scan, X } from "lucide-react";
import { useCallback, useEffect, useRef, useState, type PointerEvent } from "react";
import { AppModal } from "@/components/ui/product/app-modal";
import { getTargetTracking, startTargetTracking, targetFrameAt, type TargetPrompt, type TargetTracking } from "@/services/api/video-target-tracking";
import { ApiError, http } from "@/services/api/request";
import type { VideoReplicationRegion } from "@/services/api/video-replication";
import type { VideoRegions, VideoTrim } from "./use-ecommerce-video";
import type { LockKind } from "./video-kinds";
import "./video-target-modal.css";

const clock = (ms: number) => `${String(Math.floor(ms / 60000)).padStart(2, "0")}:${(Math.max(0, ms % 60000) / 1000).toFixed(2).padStart(5, "0")}`;
type Meta = { width: number; height: number; durationMs: number; fps: number; available: boolean };

export function VideoTargetModal({
    open,
    kind,
    src,
    resourceId,
    trim,
    value,
    onMeta,
    onCancel,
    onApply,
}: {
    open: boolean;
    kind: LockKind;
    src: string;
    resourceId?: string;
    trim: VideoTrim | null;
    value: VideoRegions | null;
    onMeta?: (meta: { width: number; height: number; durationMs: number }) => void;
    onCancel: () => void;
    onApply: (value: VideoRegions | null) => void;
}) {
    const video = useRef<HTMLVideoElement>(null);
    const [meta, setMeta] = useState<Meta | null>(null);
    const [track, setTrack] = useState<TargetTracking | null>(null);
    const [time, setTime] = useState(0);
    const [playing, setPlaying] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [draft, setDraft] = useState<VideoReplicationRegion | null>(null);
    const [pulse, setPulse] = useState<{ x: number; y: number } | null>(null);
    const [lastPrompt, setLastPrompt] = useState<TargetPrompt | null>(null);
    const [pollInterrupted, setPollInterrupted] = useState(false);
    const origin = useRef<{ x: number; y: number } | null>(null);
    const request = useRef<AbortController | null>(null);
    const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
    const label = kind === "product" ? "商品" : "人物";
    const start = trim?.startMs || 0;
    const end = trim?.endMs || meta?.durationMs || 0;
    const frame = targetFrameAt(track, time);
    const stopRequest = useCallback(() => {
        request.current?.abort();
        if (timer.current) clearTimeout(timer.current);
    }, []);
    useEffect(() => {
        if (!open || !resourceId) return;
        const controller = new AbortController();
        setTrack(null);
        setMeta(null);
        setError("");
        setBusy(false);
        setDraft(null);
        setPulse(null);
        setLastPrompt(null);
        setPollInterrupted(false);
        setPlaying(false);
        setTime(start);
        void http
            .get<Meta>(`/video-replication/target-tracking/source/${encodeURIComponent(resourceId)}`, { signal: controller.signal })
            .then((result) => {
                if (controller.signal.aborted) return;
                setMeta(result);
                if (!result.available) setError("目标识别服务尚未启用，暂时无法完成全片跟踪。");
            })
            .catch((err) => {
                if (!controller.signal.aborted) setError(err instanceof Error ? err.message : "无法读取视频信息");
            });
        if (value?.trackingId && value.resourceId === resourceId && value.kind === kind && value.startMs === start && value.endMs === (trim?.endMs || value.endMs)) {
            void getTargetTracking(value.trackingId, controller.signal)
                .then((result) => {
                    if (!controller.signal.aborted) setTrack(result);
                })
                .catch((err) => {
                    if (!controller.signal.aborted) setError(err instanceof Error ? err.message : "无法恢复选区，请重新选择");
                });
        }
        return () => {
            controller.abort();
            stopRequest();
            video.current?.pause();
        };
    }, [open, resourceId, kind, start, trim?.endMs, value, stopRequest]);
    useEffect(() => {
        if (!open || !playing) return;
        let id = 0;
        const tick = () => {
            const element = video.current;
            if (element) {
                setTime(element.currentTime * 1000);
                if (element.currentTime * 1000 >= end) {
                    element.pause();
                    element.currentTime = start / 1000;
                    setTime(start);
                    return;
                }
            }
            id = requestAnimationFrame(tick);
        };
        id = requestAnimationFrame(tick);
        return () => cancelAnimationFrame(id);
    }, [open, playing, start, end]);
    const seek = (ms: number) => {
        if (!video.current) return;
        const next = Math.max(start, Math.min(Math.max(start, end - 1000 / (meta?.fps || 30)), ms));
        video.current.pause();
        video.current.currentTime = next / 1000;
        setTime(next);
    };
    const play = () => {
        if (!video.current) return;
        if (video.current.paused) void video.current.play().catch(() => setError("视频暂时无法播放，请重新打开"));
        else video.current.pause();
    };
    const run = async (prompt: TargetPrompt) => {
        if (!resourceId || !meta?.available) return;
        stopRequest();
        const controller = new AbortController();
        request.current = controller;
        const prompts = [...(track?.prompts || []).filter((item) => Math.abs(item.frameMs - prompt.frameMs) > 1000 / meta.fps), prompt].slice(-8);
        setLastPrompt(prompt);
        setPollInterrupted(false);
        setBusy(true);
        setError("");
        setTrack(null);
        const poll = async (id: string) => {
            try {
                const result = await getTargetTracking(id, controller.signal);
                if (controller.signal.aborted) return;
                setTrack(result);
                if (result.frames?.some((item) => item.box)) setPulse(null);
                setPollInterrupted(false);
                if (result.status === "running") timer.current = setTimeout(() => void poll(id), 1500);
                else {
                    setBusy(false);
                    setPulse(null);
                    if (result.status === "failed") setError(result.error || "目标跟踪未完成，请换一帧重新选择");
                }
            } catch (err) {
                if (!controller.signal.aborted) {
                    // A dropped status request does not mean the worker stopped.
                    if (err instanceof ApiError && err.status && err.status >= 400 && err.status < 500 && err.status !== 429) {
                        setBusy(false);
                        setError(err.message);
                        return;
                    }
                    setPollInterrupted(true);
                    timer.current = setTimeout(() => void poll(id), 3000);
                }
            }
        };
        try {
            const result = await startTargetTracking({ resourceId, kind, startMs: start, endMs: end, prompts }, controller.signal);
            if (controller.signal.aborted) return;
            setTrack(result);
            void poll(result.id);
        } catch (err) {
            if (!controller.signal.aborted) {
                setBusy(false);
                setPulse(null);
                setError(err instanceof Error ? err.message : "目标识别未完成，请重试");
            }
        }
    };
    const point = (event: PointerEvent<HTMLDivElement>) => {
        const rect = event.currentTarget.getBoundingClientRect();
        return { x: Math.max(0, Math.min(1, (event.clientX - rect.left) / rect.width)), y: Math.max(0, Math.min(1, (event.clientY - rect.top) / rect.height)) };
    };
    const finish = () => {
        if (track?.status !== "succeeded") return;
        const anchor = track.frames?.find((item) => item.box);
        if (!anchor?.box) return;
        onApply({ frameMs: anchor.frameMs, boxes: [anchor.box], trackingId: track.id, resourceId, kind, startMs: start, endMs: end, previewResourceId: track.previewResourceId });
    };
    const aspect = meta ? meta.width / meta.height : 9 / 16;
    const progress = Math.max(0, Math.min(100, track?.progress || 0));
    const missingFrames = track?.frames?.filter((item) => !item.box) || [];
    const phase =
        ({ preparing: "正在准备视频", extracting: "正在读取视频画面", loading: "正在准备识别", segmenting: `正在识别${label}轮廓`, tracking: `正在逐帧跟踪${label}`, saving: "正在保存全片选区" } as Record<string, string>)[track?.phase || ""] ||
        `正在识别并跟踪${label}`;
    return (
        <AppModal open={open} onCancel={onCancel} centered flush footer={null} title={null} closable={false} width="calc(100vw - 32px)" className="vt-modal" destroyOnHidden>
            <div
                className="vt-editor"
                onKeyDown={(event) => {
                    if ((event.target as HTMLElement).closest("input, textarea, select, [role=slider]")) return;
                    if (event.code === "Space" && !(event.target as HTMLElement).closest("button")) {
                        event.preventDefault();
                        play();
                    }
                    if ((event.key === "ArrowLeft" || event.key === "ArrowRight") && meta?.fps) {
                        event.preventDefault();
                        seek(time + (event.key === "ArrowLeft" ? -1 : 1) * (event.shiftKey ? 1000 : 1000 / meta.fps));
                    }
                }}
            >
                <header className="vt-header">
                    <strong>选定要替换的{label}</strong>
                    <Button type="text" aria-label="关闭框选" icon={<X size={18} />} onClick={onCancel} />
                </header>
                <div className="vt-body">
                    <section className="vt-preview">
                        <div className="vt-stage-wrap">
                            <div
                                className="vt-stage"
                                role="group"
                                aria-label={`点击或框选${label}`}
                                tabIndex={0}
                                style={{ aspectRatio: aspect, width: `min(100%, calc((100dvh - 220px) * ${aspect}))` }}
                                onPointerDown={(event) => {
                                    if (busy || !meta?.available || event.button !== 0) return;
                                    event.preventDefault();
                                    video.current?.pause();
                                    origin.current = point(event);
                                    event.currentTarget.setPointerCapture(event.pointerId);
                                }}
                                onPointerMove={(event) => {
                                    if (!origin.current) return;
                                    const p = point(event),
                                        o = origin.current;
                                    setDraft({ x: Math.min(p.x, o.x), y: Math.min(p.y, o.y), w: Math.abs(p.x - o.x), h: Math.abs(p.y - o.y) });
                                }}
                                onPointerCancel={() => {
                                    origin.current = null;
                                    setDraft(null);
                                }}
                                onPointerUp={(event) => {
                                    const o = origin.current;
                                    origin.current = null;
                                    if (!o) return;
                                    event.currentTarget.releasePointerCapture(event.pointerId);
                                    const p = point(event);
                                    const selection = {
                                        x: Math.min(p.x, o.x),
                                        y: Math.min(p.y, o.y),
                                        w: Math.abs(p.x - o.x),
                                        h: Math.abs(p.y - o.y),
                                    };
                                    const at = Math.round((video.current?.currentTime || 0) * 1000);
                                    setPulse(o);
                                    if (selection.w >= 0.02 && selection.h >= 0.02) void run({ frameMs: at, box: selection });
                                    else void run({ frameMs: at, point: o });
                                    setDraft(null);
                                }}
                            >
                                <video
                                    ref={video}
                                    src={src}
                                    muted
                                    playsInline
                                    preload="auto"
                                    onLoadedMetadata={(event) => {
                                        const el = event.currentTarget;
                                        el.currentTime = start / 1000;
                                        onMeta?.({ width: el.videoWidth, height: el.videoHeight, durationMs: Math.round(el.duration * 1000) });
                                    }}
                                    onSeeked={(event) => setTime(event.currentTarget.currentTime * 1000)}
                                    onPlay={() => setPlaying(true)}
                                    onPause={() => setPlaying(false)}
                                />
                                <svg className="vt-mask" viewBox="0 0 1000 1000" preserveAspectRatio="none" aria-hidden="true">
                                    {frame?.polygons.map((polygon, i) => (
                                        <polygon key={i} points={polygon.map(([x, y]) => `${x * 1000},${y * 1000}`).join(" ")} />
                                    ))}
                                    {frame?.box ? <rect className="vt-target-box" x={frame.box.x * 1000} y={frame.box.y * 1000} width={frame.box.w * 1000} height={frame.box.h * 1000} /> : null}
                                    {draft ? <rect className="vt-box" x={draft.x * 1000} y={draft.y * 1000} width={draft.w * 1000} height={draft.h * 1000} /> : null}
                                </svg>
                                {!track && !busy && !error ? (
                                    <span className="vt-hint">
                                        <i />
                                        点一下{label}
                                        <small>也可以直接拖动框选</small>
                                    </span>
                                ) : null}
                                {pulse ? <span className="vt-pulse" style={{ left: `${pulse.x * 100}%`, top: `${pulse.y * 100}%` }} /> : null}
                                {track ? <span className="vt-frame-status">{frame?.box ? `绿色范围：已识别${label}` : frame ? `此帧未识别到${label}，可暂停补选` : busy ? "此画面尚未处理" : "此画面没有跟踪结果"}</span> : null}
                            </div>
                        </div>
                        <div className="vt-timeline">
                            <Button type="text" aria-label={playing ? "暂停视频" : "播放视频"} icon={playing ? <Pause size={18} /> : <Play size={18} />} onClick={play} disabled={!meta} />
                            <Slider
                                ariaLabelForHandle="视频进度"
                                min={start}
                                max={Math.max(start + 1, end - 1)}
                                step={meta?.fps ? 1000 / meta.fps : 1}
                                value={time}
                                onChange={seek}
                                disabled={!meta}
                                tooltip={{ formatter: (value) => clock((value || start) - start) }}
                            />
                            <span>
                                {clock(time - start)} / {clock(end - start)}
                            </span>
                            <small>
                                <kbd>空格</kbd> 播放 <kbd>←</kbd>
                                <kbd>→</kbd> 逐帧 <kbd>Shift</kbd> 跳 1 秒
                            </small>
                        </div>
                    </section>
                    <aside className="vt-sidebar">
                        <ol className="vt-steps">
                            <li data-complete>
                                <Check size={16} />
                                <span>参考视频已上传</span>
                            </li>
                            <li data-active={!track || busy}>
                                <MousePointer2 size={16} />
                                <span>点选{label}，识别完整轮廓</span>
                            </li>
                            <li data-active={track?.status === "succeeded"}>
                                <Scan size={16} />
                                <span>检查全片，完成框选</span>
                            </li>
                        </ol>
                        <p>点选不准确时，直接框住完整{label}；也可换一帧补选同一个目标。</p>
                        {busy ? (
                            <div role="status" className="vt-status">
                                <LoaderCircle size={20} className="commerce-planning-spin" />
                                <strong>{phase}</strong>
                                <Progress percent={progress} size="small" strokeColor="var(--status-success)" />
                                <span>{track?.totalFrames ? `已处理 ${track.processedFrames || 0} / ${track.totalFrames} 帧` : "正在准备全片跟踪…"}</span>
                                <span>{pollInterrupted ? "进度连接中断，正在自动重新连接…" : "可播放或拖动检查已处理画面，绿色范围随目标移动。"}</span>
                            </div>
                        ) : null}
                        {error ? (
                            <div role="alert" className="vt-error">
                                <strong>未完成{label}跟踪</strong>
                                <p>{error}</p>
                                {lastPrompt ? (
                                    <Button onClick={() => void run(lastPrompt)} icon={<RotateCcw size={14} />}>
                                        重试跟踪
                                    </Button>
                                ) : null}
                            </div>
                        ) : null}
                        {track?.status === "succeeded" ? (
                            <div role="status" className="vt-status">
                                <Check size={20} />
                                <strong>全片跟踪已完成</strong>
                                <span>
                                    已检查 {track.frames?.length || 0} 帧 · {missingFrames.length} 帧未识别到{label}
                                </span>
                                {missingFrames.length ? <Button onClick={() => seek((missingFrames.find((item) => item.frameMs > time + 1000 / (meta?.fps || 24)) || missingFrames[0]).frameMs)}>检查未识别画面</Button> : null}
                                <span>{frame?.polygons.length ? `当前画面已识别${label}` : "当前画面没有识别到目标"}</span>
                                <span>播放检查绿色范围；目标出现却没有绿框时，暂停并框住完整{label}补选。</span>
                                <Button
                                    icon={<Play size={14} />}
                                    onClick={() => {
                                        seek(start);
                                        void video.current?.play();
                                    }}
                                >
                                    从头检查全片
                                </Button>
                                <Button
                                    icon={<RotateCcw size={14} />}
                                    onClick={() => {
                                        setTrack(null);
                                        setError("");
                                        setPulse(null);
                                    }}
                                >
                                    重新选择
                                </Button>
                            </div>
                        ) : null}
                        <footer>
                            <span className="vt-footer-hint">{track?.status === "succeeded" ? "检查目标每次出场后，确认选区" : busy ? "完成全片跟踪后可确认" : `先在画面中框住完整${label}`}</span>
                            <Button type="primary" block disabled={busy || track?.status !== "succeeded" || !track.frames?.some((item) => item.box)} onClick={finish}>
                                {busy ? "正在跟踪…" : `确认${label}选区`}
                            </Button>
                        </footer>
                    </aside>
                </div>
            </div>
        </AppModal>
    );
}
