import { memo, useEffect, useState } from "react";
import type { CutClip } from "@/lib/drama/episode-cut";
import { cutLocalThumbnails } from "@/services/drama-cut-media";
import { MediaThumb } from "@/components/media-thumb";

export const CutFilmstrip = memo(function CutFilmstrip({ clip, storageKey }: { clip: CutClip; storageKey: string }) {
    const [images, setImages] = useState<{ timeMs: number; url: string }[]>([]);
    const [error, setError] = useState("");
    const { asset } = clip;
    useEffect(() => {
        if (asset.origin !== "file") return;
        let active = true;
        let urls: string[] = [];
        void cutLocalThumbnails(asset, storageKey)
            .then((frames) => {
                if (!active) return;
                const samples = frames.map(({ timeMs, blob }) => ({ timeMs, url: URL.createObjectURL(blob) }));
                urls = samples.map((frame) => frame.url);
                setImages(samples);
            })
            .catch((reason) => {
                if (active) setError(reason instanceof Error ? reason.message : "缩略图读取失败");
            });
        return () => {
            active = false;
            urls.forEach((url) => URL.revokeObjectURL(url));
        };
    }, [storageKey, asset]);
    if (asset.origin === "episode")
        return asset.posterId ? (
            <span className="cut-filmstrip">
                <MediaThumb resourceId={asset.posterId} alt="" />
            </span>
        ) : null;
    const from = Math.max(
        0,
        images.findLastIndex((frame) => frame.timeMs <= clip.inMs),
    );
    return (
        <span className="cut-filmstrip">
            {error ? (
                <small title={error}>缩略图不可用</small>
            ) : (
                images
                    .slice(from)
                    .filter((frame) => frame.timeMs < clip.outMs)
                    .map((frame) => <span key={frame.url} aria-hidden="true" style={{ backgroundImage: `url("${frame.url}")` }} />)
            )}
        </span>
    );
});
