import { useEffect, useMemo, useRef, useState } from "react";
import type { ComponentProps } from "react";
import { isVideoProvider, MediaPlayer, MediaProvider, type MediaPlayerInstance, type VideoMimeType } from "@vidstack/react";
import { DefaultVideoLayout, defaultLayoutIcons, type DefaultLayoutTranslations } from "@vidstack/react/player/layouts/default";
import { detectVideoAudioTrack, detectVideoAudioTrackFromUrl } from "@/lib/video-poster";
import "@vidstack/react/player/styles/base.css";
import "@vidstack/react/player/styles/default/theme.css";
import "@vidstack/react/player/styles/default/layouts/video.css";
import "./video-player.css";

type MediaPlayerProps = ComponentProps<typeof MediaPlayer>;

type VideoPlayerProps = {
    src: string;
    mimeType?: string;
    title?: string;
    className?: string;
    brandColor?: string;
    preload?: MediaPlayerProps["preload"];
    autoPlay?: boolean;
    dataCanvasNoZoom?: boolean;
    compactControls?: boolean;
    /** Explicitly marks videos known to have an audio track (or not). */
    hasAudio?: boolean;
    onCanPlay?: MediaPlayerProps["onCanPlay"];
    onPlay?: MediaPlayerProps["onPlay"];
    onError?: MediaPlayerProps["onError"];
};

const zhCNTranslations = {
    Accessibility: "辅助功能",
    AirPlay: "隔空播放",
    Audio: "音频",
    Auto: "自动",
    Boost: "音量增强",
    Captions: "字幕",
    "Caption Styles": "字幕样式",
    Chapters: "章节",
    "Closed-Captions Off": "关闭字幕",
    "Closed-Captions On": "开启字幕",
    Connected: "已连接",
    Connecting: "连接中",
    Default: "默认",
    Disabled: "已禁用",
    Disconnected: "已断开",
    Download: "下载",
    "Enter Fullscreen": "进入全屏",
    "Enter PiP": "进入画中画",
    "Exit Fullscreen": "退出全屏",
    "Exit PiP": "退出画中画",
    Fullscreen: "全屏",
    Loop: "循环播放",
    Mute: "静音",
    Normal: "正常",
    Off: "关闭",
    Pause: "暂停",
    Play: "播放",
    Playback: "播放",
    PiP: "画中画",
    Quality: "画质",
    Replay: "播放",
    Reset: "重置",
    Seek: "跳转",
    "Seek Backward": "快退",
    "Seek Forward": "快进",
    Settings: "设置",
    Speed: "倍速",
    Unmute: "取消静音",
    Volume: "音量",
} satisfies Partial<DefaultLayoutTranslations>;

const supportedVideoMimeTypes = new Set<VideoMimeType>(["video/mp4", "video/webm", "video/3gp", "video/ogg", "video/avi", "video/mpeg", "video/object"]);

/**
 * 统一视频播放表面，保留原生媒体 URL 契约，同时提供可访问的完整控件布局。
 * 画布节点需要隔离播放器手势，避免拖动进度条时被误判为拖动画布。
 */
export function VideoPlayer({ src, mimeType, title = "视频", className, brandColor = "#f5f5f5", preload = "metadata", autoPlay = false, dataCanvasNoZoom = false, compactControls = false, hasAudio, onCanPlay, onPlay, onError }: VideoPlayerProps) {
    const [detectedHasAudio, setDetectedHasAudio] = useState<boolean | undefined>(undefined);
    const autoPlayAttemptedRef = useRef(false);
    const audioProbeGenerationRef = useRef(0);
    const mediaPlayerRef = useRef<MediaPlayerInstance>(null);
    const endedRef = useRef(false);
    const endedSeekDragRef = useRef<{
        pointerId: number;
        slider: HTMLElement;
        target: number;
        released: boolean;
        playSettled: boolean;
        finishTimer: number | undefined;
        syncTimer: number | undefined;
        cleanup: () => void;
        settle: () => void;
    } | null>(null);
    // Match LibTV's conservative rule: only explicit/container-confirmed
    // silence mutes the player. Runtime probes are used to confirm audio and
    // correct stale persisted `false`, but a negative/unknown probe never
    // forces an otherwise-unknown video into the muted state.
    // A conclusive container probe wins over stale persisted metadata in
    // either direction. Browser runtime probes remain conservative when they
    // cannot expose an audio-track list.
    const effectiveHasAudio = detectedHasAudio === false ? false : hasAudio === true || detectedHasAudio === true ? true : undefined;
    const noAudio = effectiveHasAudio === false;
    const layoutIcons = useMemo(() => {
        // 不出现重播：播到末尾就是暂停态，播放按钮保持播放图标。
        const baseIcons = { ...defaultLayoutIcons, PlayButton: { ...defaultLayoutIcons.PlayButton, Replay: defaultLayoutIcons.PlayButton.Play } };
        if (!noAudio) return baseIcons;
        // Vidstack chooses the volume icon from its internal media state. That
        // state can briefly lag behind an explicit `hasAudio: false` prop, so
        // keep all volume variants visually muted for known silent videos.
        return {
            ...baseIcons,
            MuteButton: {
                ...defaultLayoutIcons.MuteButton,
                VolumeLow: defaultLayoutIcons.MuteButton.Mute,
                VolumeHigh: defaultLayoutIcons.MuteButton.Mute,
            },
        };
    }, [noAudio]);

    useEffect(() => {
        setDetectedHasAudio(undefined);
        autoPlayAttemptedRef.current = false;
        audioProbeGenerationRef.current += 1;
        endedRef.current = false;
        endedSeekDragRef.current?.cleanup();
        endedSeekDragRef.current = null;
    }, [src]);

    useEffect(
        () => () => {
            endedSeekDragRef.current?.cleanup();
            endedSeekDragRef.current = null;
        },
        [],
    );

    useEffect(() => {
        const player = mediaPlayerRef.current?.el;
        if (!player) return;
        // Vidstack exposes these controls as custom elements. Setting their
        // disabled state after layout creation keeps both pointer and keyboard
        // access consistent when an audio-track probe resolves asynchronously.
        const muteButton = player.querySelector<HTMLButtonElement>(".vds-mute-button");
        if (muteButton) {
            muteButton.disabled = noAudio;
            muteButton.setAttribute("aria-disabled", String(noAudio));
        }
        const volumeSlider = player.querySelector<HTMLElement>(".vds-volume-slider");
        if (volumeSlider) {
            volumeSlider.setAttribute("aria-disabled", String(noAudio));
        }
    }, [noAudio]);

    const probeRemoteAudioTrack = () => {
        const generation = audioProbeGenerationRef.current;
        void detectVideoAudioTrackFromUrl(src).then((detected) => {
            if (generation === audioProbeGenerationRef.current && detected !== undefined) setDetectedHasAudio(detected);
        });
    };

    const isEnded = (player: MediaPlayerInstance) => endedRef.current || Boolean(player.el?.hasAttribute("data-ended")) || Boolean(player.el?.querySelector("video")?.ended);

    // 播到结尾后点/拖进度条：滑块立即跟随指针，松手停在目标位置保持暂停。
    // Vidstack 在 ended 时 currentTime 恒为 duration，单纯 seek 不清 ended，
    // 滑块会弹回结尾；必须 play() 清掉 ended。但不能拦截 pointerdown——
    // 那会阻断 Vidstack 自身的拖拽，滑块就不跟手。这里只旁路启动 play，
    // 让滑块照常拖拽，play 落定后暂停，松手再把位置定格到目标。
    const seekFromEnded = (event: React.PointerEvent) => {
        if (event.button !== 0) return;
        const slider = event.target instanceof Element ? event.target.closest<HTMLElement>(".vds-time-slider") : null;
        const player = mediaPlayerRef.current;
        if (!slider || !player || !isEnded(player) || !Number.isFinite(player.duration) || player.duration <= 0) return;
        const targetAt = (clientX: number) => {
            const rect = slider.getBoundingClientRect();
            if (!rect.width) return undefined;
            return Math.min(1, Math.max(0, (clientX - rect.left) / rect.width)) * player.duration;
        };
        const initialTarget = targetAt(event.clientX);
        if (initialTarget === undefined) return;

        endedSeekDragRef.current?.cleanup();
        const session: NonNullable<typeof endedSeekDragRef.current> = {
            pointerId: event.pointerId,
            slider,
            target: initialTarget,
            released: false,
            playSettled: false,
            finishTimer: undefined,
            syncTimer: undefined,
            cleanup: () => undefined,
            settle: () => undefined,
        };
        // Vidstack 的 seeking 状态节流会吞掉目标时间的 seeked 同步，
        // 时间显示停在 0:00；定格时偏移 1ms 强制触发一次 seeked。
        const seekTarget = () => {
            player.currentTime = session.target < player.duration - 0.01 ? session.target + 0.001 : session.target;
        };
        const finish = () => {
            if (endedSeekDragRef.current !== session || !session.released || !session.playSettled) return;
            endedSeekDragRef.current = null;
            seekTarget();
            player.pause();
        };
        const onPointerMove = (moveEvent: PointerEvent) => {
            if (moveEvent.pointerId !== session.pointerId) return;
            const target = targetAt(moveEvent.clientX);
            if (target === undefined) return;
            session.target = target;
            // 拖动中同步画面与时间显示，不等松手才跳。
            if (session.playSettled && Math.abs(player.currentTime - target) > 0.03) player.currentTime = target;
        };
        const onPointerEnd = (endEvent: PointerEvent) => {
            if (endEvent.pointerId !== session.pointerId) return;
            if (endEvent.type === "pointerup") {
                const target = targetAt(endEvent.clientX);
                if (target !== undefined) session.target = target;
            }
            session.released = true;
            window.removeEventListener("pointermove", onPointerMove, true);
            window.removeEventListener("pointerup", onPointerEnd, true);
            window.removeEventListener("pointercancel", onPointerEnd, true);
            // 等 Vidstack 的 drag-end seek 与 seeking 节流先落，再定格，
            // 避免 seeked 被吞、时间显示停在 0:00。
            session.finishTimer = window.setTimeout(finish, 250);
        };
        session.cleanup = () => {
            window.removeEventListener("pointermove", onPointerMove, true);
            window.removeEventListener("pointerup", onPointerEnd, true);
            window.removeEventListener("pointercancel", onPointerEnd, true);
            if (session.finishTimer !== undefined) window.clearTimeout(session.finishTimer);
            if (session.syncTimer !== undefined) window.clearTimeout(session.syncTimer);
        };
        endedSeekDragRef.current = session;
        window.addEventListener("pointermove", onPointerMove, true);
        window.addEventListener("pointerup", onPointerEnd, true);
        window.addEventListener("pointercancel", onPointerEnd, true);

        const onPlaySettled = () => {
            if (endedSeekDragRef.current !== session || session.playSettled) return;
            session.playSettled = true;
            endedRef.current = false;
            if (session.released) finish();
            else {
                player.currentTime = session.target;
                player.pause();
                session.syncTimer = window.setTimeout(() => {
                    if (endedSeekDragRef.current === session && !session.released) seekTarget();
                }, 200);
            }
        };
        session.settle = onPlaySettled;
        // play 事件即代表 ended 已清除；play() 的 Promise 在快速点击+seek
        // 时可能长期不落定，不能只等它。
        void player.play().then(onPlaySettled).catch(onPlaySettled);
    };
    const stopCanvasControlInteraction = (event: { target: EventTarget | null; nativeEvent?: Event; stopPropagation: () => void; preventDefault?: () => void }) => {
        if (!isPlayerControlEvent(event)) return;
        if (noAudio && isVolumeControlEvent(event)) {
            event.preventDefault?.();
            event.stopPropagation();
            return;
        }
        if (dataCanvasNoZoom) event.stopPropagation();
    };
    const stopCanvasControlClick = (event: React.MouseEvent) => {
        if (!isPlayerControlEvent(event)) return;
        if (noAudio && isVolumeControlEvent(event)) {
            event.preventDefault();
            event.stopPropagation();
            return;
        }
        if (dataCanvasNoZoom) event.stopPropagation();
    };
    const type = mimeType && supportedVideoMimeTypes.has(mimeType as VideoMimeType) ? (mimeType as VideoMimeType) : "video/mp4";
    const mediaSource = useMemo(() => ({ src, type }), [src, type]);
    const handleCanPlay = (detail: Parameters<NonNullable<MediaPlayerProps["onCanPlay"]>>[0], event: Parameters<NonNullable<MediaPlayerProps["onCanPlay"]>>[1]) => {
        const provider = event.target.provider;
        const media = isVideoProvider(provider) ? provider.media : undefined;
        const detected = media ? detectVideoAudioTrack(media) : undefined;
        if (detected !== undefined) setDetectedHasAudio(detected);
        else probeRemoteAudioTrack();
        // `canplay` may fire again after buffering or seeking. Only the first
        // event may satisfy the activation autoplay intent; later events must
        // not override a user pause.
        if (autoPlay && !autoPlayAttemptedRef.current) {
            autoPlayAttemptedRef.current = true;
            void event.target.play().catch(() => undefined);
        }
        onCanPlay?.(detail, event);
    };

    return (
        <MediaPlayer
            className={`canvas-video-player ${compactControls ? "canvas-video-player-compact" : ""} ${className || ""}`}
            data-player-variant={compactControls ? "compact" : "dialog"}
            ref={mediaPlayerRef}
            src={mediaSource}
            title={title}
            viewType="video"
            streamType="on-demand"
            playsInline
            autoPlay={autoPlay}
            muted={noAudio ? true : undefined}
            load="eager"
            preload={preload}
            data-canvas-no-zoom={dataCanvasNoZoom ? "true" : undefined}
            data-no-audio={noAudio ? "true" : undefined}
            style={{ "--video-brand": brandColor }}
            onCanPlay={handleCanPlay}
            onPlay={(event) => {
                endedRef.current = false;
                const session = endedSeekDragRef.current;
                if (session?.released && session.playSettled) {
                    // 松手后用户主动播放，取消待定格的暂停。
                    session.cleanup();
                    endedSeekDragRef.current = null;
                } else session?.settle();
                onPlay?.(event);
            }}
            onEnded={() => {
                endedRef.current = true;
            }}
            onSeeked={(detail) => {
                const player = mediaPlayerRef.current;
                if (!player?.el?.hasAttribute("data-ended")) return;
                if (!Number.isFinite(detail) || detail >= player.duration - 0.5) return;
                // seek 后保持暂停；ended 标记在下次 play 时清除。
                player.pause();
            }}
            onError={onError}
            onLoadedMetadata={(event) => {
                const provider = event.target.provider;
                const media = isVideoProvider(provider) ? provider.media : undefined;
                const detected = media ? detectVideoAudioTrack(media) : undefined;
                if (detected !== undefined) setDetectedHasAudio(detected);
                else probeRemoteAudioTrack();
            }}
            onLoadedData={(event) => {
                const provider = event.target.provider;
                const media = isVideoProvider(provider) ? provider.media : undefined;
                const detected = media ? detectVideoAudioTrack(media) : undefined;
                if (detected !== undefined) setDetectedHasAudio(detected);
                else probeRemoteAudioTrack();
            }}
            onPointerDownCapture={seekFromEnded}
            onPointerDown={stopCanvasControlInteraction}
            onMouseDown={stopCanvasControlInteraction}
            onClick={stopCanvasControlClick}
            onKeyDown={(event) => {
                // 末尾暂停态按空格从头播放（不走重播按钮）。
                const player = mediaPlayerRef.current;
                if (player && isEnded(player) && (event.code === "Space" || event.key === " ")) {
                    event.preventDefault();
                    event.stopPropagation();
                    if (player) {
                        player.currentTime = 0;
                        void player.play().catch(() => undefined);
                    }
                    return;
                }
                stopCanvasControlInteraction(event);
            }}
        >
            <MediaProvider />
            <DefaultVideoLayout
                icons={layoutIcons}
                translations={zhCNTranslations}
                // Canvas controls use one stable DOM arrangement regardless
                // of the node's aspect ratio. Without this override Vidstack
                // swaps between its small and large layouts as the node is
                // resized, moving the same icons to different groups.
                smallLayoutWhen={compactControls ? true : undefined}
                // The canvas selects and mounts a player from the node's
                // pointer event. Vidstack's default pointerup gesture can
                // otherwise toggle the freshly mounted player a second time,
                // causing the intermittent play-then-pause-at-zero bug.
                noGestures={dataCanvasNoZoom}
                slots={{
                    // 节点外部已经显示标题，播放器内不再重复渲染章节标题和设置菜单。
                    chapterTitle: null,
                    settingsMenu: null,
                }}
            />
        </MediaPlayer>
    );
}

function isPlayerControlEvent(event: { target: EventTarget | null; nativeEvent?: Event }) {
    if (event.target instanceof Element && event.target.closest(".vds-controls,.vds-menu-items")) return true;
    return event.nativeEvent?.composedPath?.().some((item) => item instanceof Element && Boolean(item.closest(".vds-controls,.vds-menu-items"))) || false;
}

function isVolumeControlEvent(event: { target: EventTarget | null; nativeEvent?: Event }) {
    if (event.target instanceof Element && event.target.closest(".vds-volume,.vds-mute-button,.vds-volume-slider")) return true;
    return event.nativeEvent?.composedPath?.().some((item) => item instanceof Element && Boolean(item.closest(".vds-volume,.vds-mute-button,.vds-volume-slider"))) || false;
}
