import { memo, useEffect, useState, type ReactNode } from "react";
import { CUT_FPS, cutTimecode, type CutAsset } from "@/lib/drama/episode-cut";
import { cutWaveform } from "@/services/drama-cut-media";
import { snapCutTime, useCutTrackDrag, type CutDragPoint } from "./cut-track-drag";

export const CutWaveform = memo(function CutWaveform({ asset, storageKey, from, to }: { asset: CutAsset; storageKey: string; from: number; to: number }) {
    const [path, setPath] = useState("");
    const [error, setError] = useState("");
    useEffect(() => {
        let active = true;
        void cutWaveform(asset, storageKey)
            .then((peaks) => {
                if (active) setPath(peaks.map((peak, index) => `M${index + 0.5},${10 - peak * 10}v${Math.max(0.2, peak * 20)}`).join(" "));
            })
            .catch((reason) => {
                if (active) setError(reason instanceof Error ? reason.message : String(reason));
            });
        return () => {
            active = false;
        };
    }, [asset, storageKey]);
    if (!path)
        return (
            <small className="cut-wave-status" title={error || undefined}>
                {error ? "无可读波形" : "正在读取波形…"}
            </small>
        );
    return (
        <svg className="cut-wave" aria-label={`${asset.name} 波形`} viewBox={`${(256 * from) / asset.durationMs} 0 ${Math.max(0.01, (256 * (to - from)) / asset.durationMs)} 20`} preserveAspectRatio="none">
            <path d={path} fill="none" stroke="currentColor" strokeWidth="0.8" />
        </svg>
    );
});

export function CutTimedBlock({
    start,
    length,
    duration,
    maxStart,
    minStart = 0,
    anchors,
    className,
    label,
    disabled,
    onMove,
    onOpen,
    children,
}: {
    start: number;
    length: number;
    duration: number;
    maxStart: number;
    minStart?: number;
    anchors: number[];
    className: string;
    label: string;
    disabled: boolean;
    onMove: (time: number) => void;
    onOpen: () => void;
    children: ReactNode;
}) {
    const gesture = useCutTrackDrag(disabled);
    const [preview, setPreview] = useState<number | null>(null);
    function moveTime({ delta, width, alt }: CutDragPoint) {
        const msPerPixel = duration / width;
        return snapCutTime(start + delta * msPerPixel, minStart, maxStart, alt ? [] : anchors, 8 * msPerPixel, length);
    }
    return (
        <button
            type="button"
            className={`cut-timed-block ${className}`}
            disabled={disabled}
            aria-label={label}
            title={`${label} · 拖动调整时间，方向键微调`}
            style={{ left: `${((preview ?? start) * 100) / duration}%`, width: `${(100 * Math.min(length, duration - (preview ?? start))) / duration}%` }}
            onPointerDown={(event) => {
                gesture.begin(event, event.currentTarget.parentElement!, {
                    preview: (point) => setPreview(moveTime(point)),
                    commit(point) {
                        const next = moveTime(point);
                        if (next !== start) onMove(next);
                    },
                    clear: () => setPreview(null),
                });
            }}
            onClick={(event) => {
                if (gesture.allowClick(event.detail)) onOpen();
            }}
            onKeyDown={(event) => {
                if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
                event.preventDefault();
                event.stopPropagation();
                const step = (event.shiftKey ? 10 : 1) * (event.key === "ArrowLeft" ? -1 : 1);
                const next = snapCutTime(((Math.round((start * CUT_FPS) / 1000) + step) * 1000) / CUT_FPS, minStart, maxStart, [], 0);
                if (next !== start) onMove(next);
            }}
        >
            {children}
            {preview !== null && <output>{cutTimecode(preview)}</output>}
        </button>
    );
}
