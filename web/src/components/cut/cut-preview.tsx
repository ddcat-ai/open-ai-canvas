import { useEffect, useRef, useState } from "react";
import { Film } from "lucide-react";
import {
    clipDuration,
    clipOffsetAt,
    CUT_FPS,
    cutFadeGain,
    cutFadeWindow,
    cutFrameSize,
    cutTransform,
    overlayPosition,
    sourceAt,
    type CutAsset,
    type CutAudioLayer,
    type CutCaptionStyle,
    type CutClip,
    type CutFraming,
    type CutMusic,
    type CutOverlay,
} from "@/lib/drama/episode-cut";
import { cutAudioSeam, musicFadeLength } from "@/lib/drama/cut-audio";
import { paintCutCaption } from "@/lib/drama/cut-caption";
import { cutAssetUrl } from "@/services/drama-cut-media";

function useCutUrl(asset: CutAsset | undefined, storageKey: string) {
    const [state, setState] = useState<{ storageKey: string; origin: CutAsset["origin"]; id: string; url: string; error: string }>();
    const id = asset?.id;
    const origin = asset?.origin;
    const name = asset?.name;
    useEffect(() => {
        if (!id || !origin || name === undefined) return;
        const identity = { storageKey, origin, id };
        let live = true;
        let release: (() => void) | undefined;
        void cutAssetUrl({ id, origin, name }, storageKey)
            .then((source) => {
                if (!live) {
                    source.release();
                    return;
                }
                release = source.release;
                setState({ ...identity, url: source.url, error: "" });
            })
            .catch((reason) => {
                if (live) setState({ ...identity, url: "", error: reason instanceof Error ? reason.message : "素材读取失败" });
            });
        return () => {
            live = false;
            release?.();
        };
    }, [id, origin, name, storageKey]);
    return state && state.storageKey === storageKey && state.id === id && state.origin === origin ? state : { url: "", error: "" };
}

export function CutPreview({
    active,
    nextClip,
    framing,
    caption,
    captionStyle,
    safeZone,
    storageKey,
    ratio,
    position,
    seekSerial,
    playing,
    music,
    layers,
    mixUrl,
    timelineDuration,
    clips,
    index,
    overlay,
    onTime,
    onEnd,
    onError,
}: {
    active?: { clip: CutClip; start: number; end: number };
    nextClip?: CutClip;
    framing: CutFraming;
    caption: string;
    captionStyle?: CutCaptionStyle;
    safeZone?: boolean;
    storageKey: string;
    ratio: string;
    position: number;
    seekSerial: number;
    playing: boolean;
    music: CutMusic | null;
    layers?: CutAudioLayer[];
    mixUrl?: string;
    timelineDuration: number;
    clips: CutClip[];
    index: number;
    overlay?: CutOverlay | null;
    onTime: (position: number) => void;
    onEnd: () => void;
    onError: (text: string) => void;
}) {
    const video = useRef<HTMLVideoElement>(null);
    const insetVideo = useRef<HTMLVideoElement>(null);
    const canvas = useRef<HTMLCanvasElement>(null);
    const clock = useRef(position);
    const handoff = useRef<{ clipId: string; seekSerial: number; url: string } | null>(null);
    clock.current = position;
    const videoSrc = useCutUrl(active?.clip.asset, storageKey);
    const insetSrc = useCutUrl(overlay?.asset, storageKey);
    const [loadedStill, setLoadedStill] = useState("");
    const callbacks = useRef({ onTime, onEnd, onError });
    callbacks.current = { onTime, onEnd, onError };
    const { width, height } = cutFrameSize(ratio);
    const clip = active?.clip;
    const stillReady = Boolean(clip?.asset.still && videoSrc.url && loadedStill === videoSrc.url);
    const master = stillReady ? undefined : video;
    const contiguousNextId = clip && nextClip && nextClip.asset.origin === clip.asset.origin && nextClip.asset.id === clip.asset.id && nextClip.inMs === clip.outMs ? nextClip.id : undefined;
    const start = active?.start ?? 0;
    const offset = Math.max(0, position - start);
    const duration = clip ? clipDuration(clip) : 0;
    const gain = clip ? cutFadeGain(cutFadeWindow(clip), offset) : 1;
    const seam = clip ? cutAudioSeam(clips, index) : { fadeIn: 0, fadeOut: 0 };
    const sourceGain = gain * Math.max(0, Math.min(1, seam.fadeIn ? offset / seam.fadeIn : 1, seam.fadeOut ? (duration - offset) / seam.fadeOut : 1));
    const transform = cutTransform(framing);
    const insetOffset = overlay ? position - overlay.startMs : 0;
    const insetVisible = !!overlay && insetOffset >= 0 && insetOffset < overlay.durationMs;
    const insetPosition = overlay && overlayPosition(overlay);
    useEffect(() => {
        if (canvas.current) paintCutCaption(canvas.current, caption, captionStyle);
    }, [caption, captionStyle, width, height]);
    useEffect(() => {
        if (playing && videoSrc.error) callbacks.current.onError(videoSrc.error);
    }, [playing, videoSrc.error]);
    // 静帧没有媒体时钟。解码完成后从当前播放头计时，同一时间基准驱动画中画和音轨。
    useEffect(() => {
        if (!playing || !stillReady) return;
        const origin = performance.now() - (clock.current - start);
        let frame = 0;
        let previous = -1;
        function tick(now: number) {
            const elapsed = Math.max(0, Math.round(now - origin));
            if (elapsed >= duration) return callbacks.current.onEnd();
            const current = Math.floor((elapsed * CUT_FPS) / 1000);
            if (previous !== current) callbacks.current.onTime(start + elapsed);
            previous = current;
            frame = requestAnimationFrame(tick);
        }
        frame = requestAnimationFrame(tick);
        return () => cancelAnimationFrame(frame);
    }, [playing, stillReady, clip?.id, start, duration, seekSerial]);
    useEffect(() => {
        const element = video.current;
        if (!element || !clip || !videoSrc.url) return;
        let live = true;
        const previous = handoff.current;
        handoff.current = null;
        function seekToClock() {
            if (!live || !element || !clip) return;
            const target = sourceAt(clip, clock.current - start) / 1000;
            if (Math.abs(element.currentTime - target) >= 0.0005) element.currentTime = target;
        }
        function sync() {
            if (!live || !element || !clip) return;
            element.playbackRate = clip.speed ?? 1;
            if (!playing) {
                element.pause();
                if (element.seeking) element.addEventListener("seeked", seekToClock, { once: true });
                else seekToClock();
                return;
            }
            const continuous = previous?.clipId === clip.id && previous.seekSerial === seekSerial && previous.url === videoSrc.url;
            if (!continuous || element.paused) seekToClock();
            if (element.paused)
                void element.play().catch((reason) => {
                    if (live && reason?.name !== "AbortError") callbacks.current.onError("预览播放失败，请检查源视频");
                });
        }
        if (element.readyState >= 1) sync();
        else element.addEventListener("loadedmetadata", sync, { once: true });
        return () => {
            live = false;
            element.removeEventListener("loadedmetadata", sync);
            element.removeEventListener("seeked", seekToClock);
        };
    }, [videoSrc.url, clip?.id, clip?.inMs, clip?.outMs, clip?.speed, start, seekSerial, playing]);
    useEffect(() => {
        if (video.current && clip) video.current.volume = mixUrl ? 0 : clip.volume * sourceGain;
    }, [clip?.volume, clip?.id, videoSrc.url, sourceGain, mixUrl]);
    useEffect(() => {
        const element = video.current;
        if (!element || !clip || !playing || !videoSrc.url) return;
        let frame = 0;
        let lastFrame = -1;
        function tick() {
            if (!element || !clip) return;
            if (!element.paused && !element.seeking) {
                const time = Math.round(element.currentTime * 1000);
                if (time >= clip.outMs) {
                    if (contiguousNextId) handoff.current = { clipId: contiguousNextId, seekSerial, url: videoSrc.url };
                    else element.pause();
                    callbacks.current.onEnd();
                    return;
                }
                const elapsed = Math.min(duration - 1, clipOffsetAt(clip, time));
                const currentFrame = Math.floor((elapsed * CUT_FPS) / 1000);
                if (elapsed >= 0 && currentFrame !== lastFrame) {
                    lastFrame = currentFrame;
                    callbacks.current.onTime(start + elapsed);
                }
            }
            frame = requestAnimationFrame(tick);
        }
        frame = requestAnimationFrame(tick);
        return () => cancelAnimationFrame(frame);
    }, [videoSrc.url, clip?.id, clip?.inMs, clip?.outMs, clip?.speed, start, duration, contiguousNextId, playing, seekSerial]);
    useEffect(() => {
        const element = insetVideo.current;
        if (!element || !insetSrc.url) return;
        const time = Math.max(0, insetOffset / 1000);
        function sync() {
            if (!element) return;
            if (!insetVisible) {
                element.pause();
                return;
            }
            if (!playing || element.paused || Math.abs(element.currentTime - time) > 0.16) element.currentTime = time;
            if (playing && (stillReady || (video.current && !video.current.paused && !video.current.seeking))) {
                if (element.paused)
                    void element.play().catch((reason) => {
                        if (reason?.name !== "AbortError") callbacks.current.onError("画中画播放失败");
                    });
            } else element.pause();
        }
        if (element.readyState >= 1) sync();
        else element.addEventListener("loadedmetadata", sync, { once: true });
        return () => element.removeEventListener("loadedmetadata", sync);
    }, [insetSrc.url, insetVisible, playing, insetOffset, stillReady]);
    const insetStyle =
        overlay && insetPosition
            ? { visibility: insetVisible ? ("visible" as const) : ("hidden" as const), left: `${insetPosition.x * 100}%`, top: `${insetPosition.y * 100}%`, width: `${overlay.scale * 100}%`, height: `${overlay.scale * 100}%` }
            : undefined;
    const style = { opacity: gain, transform: `translate(${transform.x}%,${transform.y}%) scale(${transform.scale})` };
    return (
        <div className="cut-monitor">
            <div className="cut-frame" style={{ aspectRatio: `${width}/${height}`, width: `min(100cqw, ${(width / height) * 100}cqh)` }}>
                {clip?.asset.still && videoSrc.url ? (
                    <img key={videoSrc.url} src={videoSrc.url} alt="剪辑预览" draggable={false} style={style} onLoad={() => setLoadedStill(videoSrc.url)} onError={() => onError("无法解码当前图片")} />
                ) : clip && videoSrc.url ? (
                    <video
                        key={videoSrc.url}
                        ref={video}
                        src={videoSrc.url}
                        playsInline
                        preload="auto"
                        aria-label="剪辑预览"
                        style={style}
                        onEnded={() => {
                            if (playing) onEnd();
                        }}
                        onError={() => onError("无法解码当前视频")}
                    />
                ) : (
                    <div className="cut-placeholder">
                        <Film aria-hidden />
                        <span role={videoSrc.error ? "alert" : "status"}>{videoSrc.error || "正在读取镜头…"}</span>
                    </div>
                )}
                {insetSrc.url && overlay?.asset.still ? (
                    <img className="cut-inset-video" src={insetSrc.url} alt="画中画预览" draggable={false} style={insetStyle} onError={() => onError("无法解码画中画图片")} />
                ) : (
                    insetSrc.url &&
                    overlay &&
                    insetPosition && <video className="cut-inset-video" ref={insetVideo} src={insetSrc.url} aria-label="画中画预览" playsInline muted preload="auto" style={insetStyle} onError={() => onError("无法解码画中画视频")} />
                )}
                {caption && <canvas ref={canvas} width={width} height={height} aria-label={caption} />}
                {safeZone && height > width && (
                    <div className="cut-safe-zone" aria-hidden>
                        <span className="cut-safe-zone-top">顶部状态栏区</span>
                        <span className="cut-safe-zone-right">互动栏</span>
                        <span className="cut-safe-zone-bottom">底部标题与进度区（字幕请避开）</span>
                    </div>
                )}
            </div>
            {mixUrl ? (
                <CutAudioMonitor url={mixUrl} duration={timelineDuration} offset={position} volume={1} playing={playing} video={master} onError={onError} />
            ) : (
                <>
                    {music && (
                        <CutAudioMonitor
                            track={music}
                            storageKey={storageKey}
                            duration={Math.min(music.asset.durationMs, timelineDuration - music.startMs)}
                            offset={position - music.startMs}
                            volume={music.volume}
                            playing={playing}
                            video={master}
                            onError={onError}
                        />
                    )}
                    {layers?.map((layer) => (
                        <CutAudioMonitor key={layer.id} track={layer} storageKey={storageKey} duration={layer.asset.durationMs} offset={position - layer.startMs} volume={layer.volume} playing={playing} video={master} onError={onError} />
                    ))}
                </>
            )}
            {insetSrc.error && <span role="alert">{insetSrc.error}</span>}
        </div>
    );
}

function CutAudioMonitor({
    track,
    url,
    storageKey,
    duration,
    offset,
    volume,
    playing,
    video,
    onError,
}: {
    track?: CutMusic;
    url?: string;
    storageKey?: string;
    duration: number;
    offset: number;
    volume: number;
    playing: boolean;
    video?: React.RefObject<HTMLVideoElement | null>;
    onError: (text: string) => void;
}) {
    const source = useCutUrl(track?.asset, storageKey ?? "");
    const src = url ?? source.url;
    const audio = useRef<HTMLAudioElement>(null);
    const fade = musicFadeLength(track?.fadeMs, duration);
    const gain = fade ? Math.max(0, Math.min(1, offset / fade, (duration - offset) / fade)) : 1;
    useEffect(() => {
        const element = audio.current;
        if (!element || !src) return;
        element.volume = volume * gain;
        if (!playing || offset < 0 || offset >= duration || (video && (!video.current || video.current.paused || video.current.seeking))) {
            if (!element.paused) element.pause();
            return;
        }
        if (Math.abs(element.currentTime - offset / 1000) > 0.16 || element.paused) element.currentTime = offset / 1000;
        if (element.paused)
            void element.play().catch((error) => {
                if (error?.name !== "AbortError") onError("音轨播放失败");
            });
    }, [src, offset, duration, volume, gain, playing, video, onError]);
    if (source.error) return <span role="alert">{source.error}</span>;
    return src ? <audio ref={audio} src={src} preload="auto" onError={() => onError(`无法解码${track?.asset.name || "混音试听"}`)} /> : null;
}
