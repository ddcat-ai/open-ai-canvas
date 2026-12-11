import { memo, useLayoutEffect, useRef, useState } from "react";

import { VideoPlayer } from "@/components/video-player";

/** 作品详情使用全站播放器；封面先展示，播放状态与进度更新留在播放器内部。 */
export const WorkbenchVideoPlayer = memo(function WorkbenchVideoPlayer({
    src,
    mimeType,
    poster,
    title,
    onMetadata,
    onError,
}: {
    src: string;
    mimeType?: string;
    poster?: string;
    title: string;
    onMetadata: (width: number, height: number) => void;
    onError: () => void;
}) {
    const surface = useRef<HTMLDivElement>(null);
    const mediaRef = useRef<HTMLVideoElement | null>(null);
    const reportedSize = useRef("");
    const [ready, setReady] = useState(false);

    useLayoutEffect(() => {
        const container = surface.current;
        // 弹窗关闭和作品切换时，先暂停，再让播放器随 DOM 卸载。
        return () => (mediaRef.current || container?.querySelector("video"))?.pause();
    }, []);

    return (
        <div ref={surface} className="wb-video-player">
            {!ready && poster ? <img className="wb-video-poster" src={poster} alt="" /> : null}
            <VideoPlayer
                src={src}
                mimeType={mimeType}
                title={title}
                className="wb-video-media"
                brandColor="var(--wb-video-accent)"
                autoPlay
                onCanPlay={() => {
                    const media = surface.current?.querySelector("video");
                    if (!media) return;
                    mediaRef.current = media;
                    setReady(true);
                    const size = `${media.videoWidth}x${media.videoHeight}`;
                    if (media.videoWidth && media.videoHeight && reportedSize.current !== size) {
                        reportedSize.current = size;
                        onMetadata(media.videoWidth, media.videoHeight);
                    }
                }}
                onError={onError}
            />
        </div>
    );
});
