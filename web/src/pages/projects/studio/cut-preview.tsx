import { useEffect, useRef, useState } from "react";
import { Film } from "lucide-react";
import { clipDuration, CUT_FPS, cutFades, cutFrameSize, cutTransform, overlayPosition, sourceAt, type CutAsset, type CutClip, type CutFraming, type CutMusic, type CutOverlay } from "@/lib/drama/episode-cut";
import { paintCutCaption } from "@/lib/drama/cut-caption";
import { cutAssetUrl } from "@/services/drama-cut-media";

function useCutUrl(asset: CutAsset | undefined, storageKey: string) {
    const [state, setState] = useState({ id: "", url: "", error: "" });
    useEffect(() => {
        if (!asset) return;
        let live = true;
        let release: (() => void) | undefined;
        void cutAssetUrl(asset, storageKey)
            .then((source) => {
                if (!live) {
                    source.release();
                    return;
                }
                release = source.release;
                setState({ id: asset.id, url: source.url, error: "" });
            })
            .catch((reason) => {
                if (live) setState({ id: asset.id, url: "", error: reason instanceof Error ? reason.message : "素材读取失败" });
            });
        return () => {
            live = false;
            release?.();
        };
    }, [asset, storageKey]);
    return state.id === asset?.id ? state : { url: "", error: "" };
}

export function CutPreview({
    active,
    framing,
    caption,
    storageKey,
    ratio,
    position,
    seekSerial,
    playing,
    music,
    overlay,
    onTime,
    onEnd,
    onError,
}: {
    active?: { clip: CutClip; start: number; end: number };
    framing: CutFraming;
    caption: string;
    storageKey: string;
    ratio: string;
    position: number;
    seekSerial: number;
    playing: boolean;
    music: CutMusic | null;
    overlay?: CutOverlay | null;
    onTime: (position: number) => void;
    onEnd: () => void;
    onError: (text: string) => void;
}) {
    const video = useRef<HTMLVideoElement>(null);
    const audio = useRef<HTMLAudioElement>(null);
    const insetVideo = useRef<HTMLVideoElement>(null);
    const canvas = useRef<HTMLCanvasElement>(null);
    const clock = useRef(position);
    clock.current = position;
    const videoSrc = useCutUrl(active?.clip.asset, storageKey);
    const musicSrc = useCutUrl(music?.asset, storageKey);
    const insetSrc = useCutUrl(overlay?.asset, storageKey);
    const callbacks = useRef({ onTime, onEnd, onError });
    callbacks.current = { onTime, onEnd, onError };
    const { width, height } = cutFrameSize(ratio);
    const clip = active?.clip;
    const start = active?.start ?? 0;
    const offset = Math.max(0, position - start);
    const duration = clip ? clipDuration(clip) : 0;
    const { fadeIn, fadeOut } = clip ? cutFades(clip) : { fadeIn: 0, fadeOut: 0 };
    const gain = Math.max(0, Math.min(1, fadeIn ? offset / fadeIn : 1, fadeOut ? (duration - offset) / fadeOut : 1));
    const transform = cutTransform(framing);
    const insetOffset = overlay ? position - overlay.startMs : 0;
    const insetVisible = !!overlay && insetOffset >= 0 && insetOffset < overlay.durationMs;
    const insetPosition = overlay && overlayPosition(overlay);
    useEffect(() => {
        if (canvas.current) paintCutCaption(canvas.current, caption);
    }, [caption, width, height]);
    useEffect(() => {
        const element = video.current;
        if (!element || !clip || !videoSrc.url) return;
        let live = true;
        function sync() {
            if (!live || !element || !clip) return;
            element.playbackRate = clip.speed ?? 1;
            element.currentTime = sourceAt(clip, clock.current - start) / 1000;
            if (playing)
                void element.play().catch((reason) => {
                    if (live && reason?.name !== "AbortError") callbacks.current.onError("预览播放失败，请检查源视频");
                });
            else element.pause();
        }
        if (element.readyState >= 1) sync();
        else element.addEventListener("loadedmetadata", sync, { once: true });
        return () => {
            live = false;
            element.removeEventListener("loadedmetadata", sync);
        };
    }, [videoSrc.url, clip?.id, clip?.inMs, clip?.outMs, clip?.speed, start, seekSerial, playing]);
    useEffect(() => {
        if (video.current && clip) video.current.volume = clip.volume * gain;
    }, [clip?.volume, clip?.id, videoSrc.url, gain]);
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
                    element.pause();
                    callbacks.current.onEnd();
                    return;
                }
                const elapsed = (time - clip.inMs) / (clip.speed ?? 1);
                const currentFrame = Math.floor((elapsed * CUT_FPS) / 1000);
                if (elapsed >= 0 && currentFrame !== lastFrame) {
                    lastFrame = currentFrame;
                    callbacks.current.onTime(start + Math.round(elapsed));
                }
            }
            frame = requestAnimationFrame(tick);
        }
        frame = requestAnimationFrame(tick);
        return () => cancelAnimationFrame(frame);
    }, [videoSrc.url, clip?.id, clip?.inMs, clip?.outMs, clip?.speed, start, playing, seekSerial]);
    useEffect(() => {
        const element = audio.current;
        if (!element || !music || !musicSrc.url) return;
        const offset = (position - music.startMs) / 1000;
        const audible = offset >= 0 && offset < music.asset.durationMs / 1000 && playing && video.current && !video.current.paused && !video.current.seeking;
        element.volume = music.volume;
        if (!audible) {
            if (!element.paused) element.pause();
            return;
        }
        if (Math.abs(element.currentTime - offset) > 0.16 || element.paused) element.currentTime = offset;
        if (element.paused)
            void element.play().catch((reason) => {
                if (reason?.name !== "AbortError") callbacks.current.onError("配乐播放失败");
            });
    }, [music, musicSrc.url, position, playing]);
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
            if (playing && video.current && !video.current.paused && !video.current.seeking) {
                if (element.paused)
                    void element.play().catch((reason) => {
                        if (reason?.name !== "AbortError") callbacks.current.onError("画中画播放失败");
                    });
            } else element.pause();
        }
        if (element.readyState >= 1) sync();
        else element.addEventListener("loadedmetadata", sync, { once: true });
        return () => element.removeEventListener("loadedmetadata", sync);
    }, [insetSrc.url, insetVisible, playing, insetOffset]);
    return (
        <div className="cut-monitor">
            <div className="cut-frame" style={{ aspectRatio: `${width}/${height}`, width: `min(100cqw, ${(width / height) * 100}cqh)` }}>
                {clip && videoSrc.url ? (
                    <video
                        key={clip.id}
                        ref={video}
                        src={videoSrc.url}
                        playsInline
                        preload="auto"
                        aria-label="剪辑预览"
                        style={{ opacity: gain, transform: `translate(${transform.x}%,${transform.y}%) scale(${transform.scale})` }}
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
                {insetSrc.url && overlay && insetPosition && (
                    <video
                        className="cut-inset-video"
                        ref={insetVideo}
                        src={insetSrc.url}
                        aria-label="画中画预览"
                        playsInline
                        muted
                        preload="auto"
                        style={{ visibility: insetVisible ? "visible" : "hidden", left: `${insetPosition.x * 100}%`, top: `${insetPosition.y * 100}%`, width: `${overlay.scale * 100}%`, height: `${overlay.scale * 100}%` }}
                        onError={() => onError("无法解码画中画视频")}
                    />
                )}
                {caption && <canvas ref={canvas} width={width} height={height} aria-label={caption} />}
            </div>
            {musicSrc.url && <audio ref={audio} src={musicSrc.url} preload="auto" />}
            {musicSrc.error && <span role="alert">{musicSrc.error}</span>}
            {insetSrc.error && <span role="alert">{insetSrc.error}</span>}
        </div>
    );
}
