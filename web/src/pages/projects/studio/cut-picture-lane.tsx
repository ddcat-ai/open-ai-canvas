import { useState, type PointerEvent } from "react";
import { Volume2, VolumeX } from "lucide-react";
import { CUT_FPS, MIN_CUT_MS, cutTimecode, type cutLayout, type CutClip, type CutEdit } from "@/lib/drama/episode-cut";
import { formatClock } from "../drama-shared";
import { CutFilmstrip } from "./cut-filmstrip";
import { snapCutTime, useCutTrackDrag, type CutDragPoint } from "./cut-track-drag";

type Layout = ReturnType<typeof cutLayout>;
type CutLaneProps = { duration: number; disabled: boolean; anchors: number[]; onChange: (edit: CutEdit) => void; onSeek: (time: number) => void };

function CutTrimHandle({ clip, edge, start, end, duration, disabled, anchors, onChange, onSeek }: CutLaneProps & { clip: CutClip; edge: "inMs" | "outMs"; start: number; end: number }) {
    const gesture = useCutTrackDrag(disabled);
    const [ghost, setGhost] = useState<{ value: number; pixels: number } | null>(null);
    const left = edge === "inMs";
    const min = left ? 0 : clip.inMs + MIN_CUT_MS;
    const max = left ? clip.outMs - MIN_CUT_MS : clip.asset.durationMs;
    const speed = clip.speed ?? 1;
    function commit(value: number) {
        if (value !== clip[edge]) onChange({ type: "trim", id: clip.id, inMs: clip.inMs, outMs: clip.outMs, [edge]: value });
    }
    function trim({ delta, width, alt }: CutDragPoint) {
        const time = left ? start : end;
        const msPerPixel = duration / width;
        const limit = snapCutTime(time + delta * msPerPixel, time + (min - clip[edge]) / speed, time + (max - clip[edge]) / speed, alt ? [] : anchors, 8 * msPerPixel);
        const value = Math.max(min, Math.min(max, Math.round(clip[edge] + (limit - time) * speed)));
        return { value, pixels: (value - clip[edge]) / (speed * msPerPixel) };
    }
    return (
        <span
            className={`cut-trim-handle ${left ? "is-left" : "is-right"}`}
            data-trimming={ghost !== null || undefined}
            style={ghost ? { transform: `translateX(${ghost.pixels}px)` } : undefined}
            role="slider"
            tabIndex={disabled ? -1 : 0}
            aria-disabled={disabled}
            aria-label={`${left ? "裁切入点" : "裁切出点"} ${clip.asset.name}`}
            aria-valuemin={min / 1000}
            aria-valuemax={max / 1000}
            aria-valuenow={(ghost?.value ?? clip[edge]) / 1000}
            title={left ? "拖动裁切开头" : "拖动裁切结尾"}
            onPointerDown={(event) => {
                if (disabled || !event.isPrimary || event.button !== 0) return;
                event.preventDefault();
                event.currentTarget.focus({ preventScroll: true });
                onSeek(start);
                gesture.begin(event, event.currentTarget.closest<HTMLElement>(".cut-picture-lane")!, {
                    preview: (point) => setGhost(trim(point)),
                    commit: (point) => commit(trim(point).value),
                    clear: () => setGhost(null),
                });
            }}
            onKeyDown={(event) => {
                if (disabled || !["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
                event.preventDefault();
                event.stopPropagation();
                onSeek(start);
                const step = ((speed * 1000) / CUT_FPS) * (event.shiftKey ? 10 : 1);
                commit(event.key === "Home" ? min : event.key === "End" ? max : Math.round(Math.max(min, Math.min(max, clip[edge] + (event.key === "ArrowRight" ? step : -step)))));
            }}
        >
            {ghost && <output>{(ghost.value / 1000).toFixed(2)} s</output>}
        </span>
    );
}

function destination(layout: Layout, from: number, time: number) {
    let first = 0;
    let last = layout.length;
    while (first < last) {
        const middle = Math.floor((first + last) / 2);
        const row = layout[middle];
        if (time < (row.start + row.end) / 2) last = middle;
        else first = middle + 1;
    }
    const to = first > from ? first - 1 : first;
    const length = layout[from].end - layout[from].start;
    return { from, to, start: to > from ? layout[to].end - length : layout[to].start };
}

export function CutPictureLane({ layout, activeId, storageKey, ...props }: CutLaneProps & { layout: Layout; activeId?: string; storageKey: string }) {
    const { duration, disabled, onSeek, onChange } = props;
    const gesture = useCutTrackDrag(disabled);
    const [slot, setSlot] = useState<ReturnType<typeof destination> | null>(null);

    function begin(event: PointerEvent<HTMLButtonElement>, index: number) {
        const { clip, start, end } = layout[index];
        const cell = event.currentTarget.parentElement!;
        const lane = cell.parentElement!;
        const bounds = cell.getBoundingClientRect();
        const grab = Math.max(0, Math.min(end - start - 1, Math.round(((event.clientX - bounds.left) / bounds.width) * (end - start))));
        let previous = -1;
        function placement({ offset, width }: CutDragPoint) {
            return destination(layout, index, (offset / width) * duration);
        }
        gesture.begin(event, lane, {
            preview(point) {
                cell.style.setProperty("--cut-drag-x", `${point.delta}px`);
                const next = placement(point);
                if (previous === -1) {
                    lane.style.setProperty("--cut-slot-width", `${bounds.width}px`);
                    onSeek(start + grab);
                }
                if (previous !== next.to) setSlot(next);
                previous = next.to;
            },
            commit(point) {
                const { to, start: newStart } = placement(point);
                if (index !== to) onChange({ type: "move", id: clip.id, to });
                onSeek(newStart + grab);
            },
            clear() {
                setSlot(null);
                cell.style.removeProperty("--cut-drag-x");
                lane.style.removeProperty("--cut-slot-width");
            },
        });
    }

    return (
        <div className="cut-lane cut-picture-lane" data-reordering={!!slot || undefined} onDragStart={(event) => event.preventDefault()}>
            {layout.map(({ clip, start, end }, index) => {
                let shift: "left" | "right" | undefined;
                if (slot && index > slot.from && index <= slot.to) shift = "left";
                if (slot && index < slot.from && index >= slot.to) shift = "right";
                const sourceRange = `${cutTimecode(clip.inMs)} – ${cutTimecode(clip.outMs)}`;
                return (
                    <div key={clip.id} className="cut-clip-cell" data-selected={activeId === clip.id} data-drag-source={slot?.from === index || undefined} data-shift={shift} style={{ flexGrow: end - start }}>
                        <button
                            type="button"
                            disabled={disabled}
                            aria-label={`选择片段 ${index + 1} ${clip.asset.name}`}
                            aria-description={`源区间 ${sourceRange}`}
                            aria-pressed={activeId === clip.id}
                            title={`第 ${index + 1} 段 · ${clip.asset.name}\n源 ${sourceRange}\n单击定位，拖动调整顺序`}
                            className="cut-block"
                            onPointerDown={(event) => begin(event, index)}
                            onClick={(event) => {
                                if (!gesture.allowClick(event.detail)) return;
                                const bounds = event.currentTarget.getBoundingClientRect();
                                const offset = event.detail ? Math.round(((event.clientX - bounds.left) / bounds.width) * (end - start)) : 0;
                                onSeek(start + Math.min(end - start - 1, Math.max(0, offset)));
                            }}
                        >
                            <CutFilmstrip clip={clip} storageKey={storageKey} />
                            <span className="cut-clip-stamp" aria-hidden>
                                {String(index + 1).padStart(2, "0")}
                                <span> · {cutTimecode(clip.inMs)}</span>
                            </span>
                            <span className="cut-block-copy">
                                <strong>{clip.asset.name}</strong>
                                <small>
                                    {clip.volume > 0 ? <Volume2 /> : <VolumeX />}
                                    {formatClock(end - start)}
                                    {clip.speed && clip.speed !== 1 ? ` · ${clip.speed}×` : ""}
                                </small>
                            </span>
                        </button>
                        {(["inMs", "outMs"] as const).map((edge) => (
                            <CutTrimHandle key={edge} clip={clip} edge={edge} start={start} end={end} {...props} />
                        ))}
                    </div>
                );
            })}
            {slot && (
                <div className="cut-insertion" data-align-end={slot.start > duration / 2 || undefined} style={{ left: `${(100 * slot.start) / duration}%` }}>
                    <output>
                        第 {slot.to + 1} 段 · {cutTimecode(slot.start)}
                    </output>
                </div>
            )}
        </div>
    );
}
