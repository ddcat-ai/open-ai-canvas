import { useRef, useState } from "react";
import { Button } from "antd";
import { AudioLines, Captions, Copy, Diamond, Film, Magnet, Music2, PictureInPicture2, Plus, Redo2, Scissors, Trash2, Undo2, Volume2, VolumeX, ZoomIn, ZoomOut } from "lucide-react";
import { CUT_FPS, cutTimecode, MIN_CUT_MS, sourceAt, type cutLayout, type CutClip, type CutCue, type CutEdit, type CutMusic, type CutOverlay } from "@/lib/drama/episode-cut";
import { formatClock } from "../drama-shared";
import { CutFilmstrip } from "./cut-filmstrip";
import { CutTimedBlock, CutWaveform } from "./cut-track-block";

type Layout = ReturnType<typeof cutLayout>;

function CutTrimHandle({ clip, edge, duration, disabled, onSelect, onChange }: { clip: CutClip; edge: "inMs" | "outMs"; duration: number; disabled: boolean; onSelect: () => void; onChange: (edit: CutEdit) => void }) {
    const drag = useRef<{ x: number; msPerPixel: number; value: number } | null>(null);
    const [ghost, setGhost] = useState<number | null>(null);
    const left = edge === "inMs";
    const min = left ? 0 : clip.inMs + MIN_CUT_MS;
    const max = left ? clip.outMs - MIN_CUT_MS : clip.asset.durationMs;
    const limit = (value: number) => Math.round(Math.min(max, Math.max(min, value)));
    function commit(value: number) {
        onChange({ type: "trim", id: clip.id, inMs: clip.inMs, outMs: clip.outMs, [edge]: value });
    }
    return (
        <span
            className={`cut-trim-handle ${left ? "is-left" : "is-right"}`}
            style={ghost !== null && drag.current ? { transform: `translateX(${(ghost - clip[edge]) / drag.current.msPerPixel}px)` } : undefined}
            role="slider"
            tabIndex={disabled ? -1 : 0}
            aria-disabled={disabled}
            aria-label={`${left ? "裁切入点" : "裁切出点"} ${clip.asset.name}`}
            aria-valuemin={min / 1000}
            aria-valuemax={max / 1000}
            aria-valuenow={(ghost ?? clip[edge]) / 1000}
            title={left ? "拖动裁切开头" : "拖动裁切结尾"}
            onPointerDown={(event) => {
                if (disabled || event.button !== 0) return;
                const lane = event.currentTarget.closest(".cut-picture-lane");
                if (!lane) return;
                event.preventDefault();
                event.currentTarget.focus();
                event.currentTarget.setPointerCapture(event.pointerId);
                onSelect();
                drag.current = { x: event.clientX, msPerPixel: (duration / lane.getBoundingClientRect().width) * (clip.speed ?? 1), value: clip[edge] };
                setGhost(clip[edge]);
            }}
            onPointerMove={(event) => {
                const current = drag.current;
                if (!current) return;
                current.value = limit(clip[edge] + (event.clientX - current.x) * current.msPerPixel);
                setGhost(current.value);
            }}
            onPointerUp={() => {
                if (drag.current) commit(drag.current.value);
                drag.current = null;
                setGhost(null);
            }}
            onLostPointerCapture={() => {
                drag.current = null;
                setGhost(null);
            }}
            onKeyDown={(event) => {
                if (disabled || !["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
                event.preventDefault();
                event.stopPropagation();
                onSelect();
                const step = (((clip.speed ?? 1) * 1000) / CUT_FPS) * (event.shiftKey ? 10 : 1);
                commit(event.key === "Home" ? min : event.key === "End" ? max : limit(clip[edge] + (event.key === "ArrowRight" ? step : -step)));
            }}
        >
            {ghost !== null && <output>{(ghost / 1000).toFixed(2)} s</output>}
        </span>
    );
}
export function CutTimeline({
    storageKey,
    layout,
    active,
    position,
    duration,
    music,
    overlay,
    cues,
    onOverlay,
    onImport,
    onSourceAudio,
    onSetKey,
    onMoveCue,
    onSeek,
    onKeyframe,
    onChange,
    onMusic,
    onCaption,
    undo,
    redo,
    canUndo,
    canRedo,
    disabled,
}: {
    storageKey: string;
    layout: Layout;
    active?: Layout[number];
    position: number;
    duration: number;
    music: CutMusic | null;
    overlay?: CutOverlay | null;
    cues: CutCue[];
    onImport: (file: File, kind: "audio" | "overlay", time: number) => void;
    onSourceAudio: (time: number) => void;
    onSetKey: () => void;
    onMoveCue: (cue: CutCue, startMs: number) => void;
    onOverlay: () => void;
    onSeek: (ms: number) => void;
    onKeyframe: (ms: number) => void;
    onChange: (edit: CutEdit) => void;
    onMusic: () => void;
    onCaption: (start: number, id?: string) => void;
    undo: () => void;
    redo: () => void;
    canUndo: boolean;
    canRedo: boolean;
    disabled: boolean;
}) {
    const dragged = useRef("");
    const [over, setOver] = useState("");
    const [zoom, setZoom] = useState(1);
    const [snap, setSnap] = useState(true);
    const [fileOver, setFileOver] = useState("");
    const [waveRequests, setWaveRequests] = useState<string[]>([]);
    const anchors = snap ? [0, ...layout.map((row) => row.end), position] : [];
    function fileDrop(kind: "overlay" | "audio") {
        return {
            onDragOver(event: React.DragEvent<HTMLDivElement>) {
                if (!disabled && event.dataTransfer.types.includes("Files")) {
                    event.preventDefault();
                    event.dataTransfer.dropEffect = "copy";
                    setFileOver(kind);
                }
            },
            onDragLeave() {
                setFileOver("");
            },
            onDrop(event: React.DragEvent<HTMLDivElement>) {
                if (!event.dataTransfer.types.includes("Files")) return;
                event.preventDefault();
                setFileOver("");
                const file = event.dataTransfer.files[0];
                if (!disabled && file) {
                    const bounds = event.currentTarget.getBoundingClientRect();
                    onImport(file, kind, Math.max(0, Math.min(duration - 1, Math.round(((event.clientX - bounds.left) / bounds.width) * duration))));
                }
            },
        };
    }
    const point = active ? sourceAt(active.clip, position - active.start) : 0;
    const split = active && point - active.clip.inMs >= MIN_CUT_MS && active.clip.outMs - point >= MIN_CUT_MS;
    const ticks = Array.from({ length: zoom * 4 + 1 }, (_, step) => (step * duration) / (zoom * 4));
    const keyframes = layout.flatMap(({ clip, start, end }) =>
        (clip.framingKeys ?? [])
            .filter(({ sourceMs }) => sourceMs >= clip.inMs && (sourceMs < clip.outMs || (end === duration && sourceMs === clip.outMs)))
            .map(({ sourceMs }) => ({ id: `${clip.id}-${sourceMs}`, name: clip.asset.name, time: start + Math.round((sourceMs - clip.inMs) / (clip.speed ?? 1)) })),
    );
    return (
        <section className="cut-timeline" aria-label="剪辑时间线">
            <header className="cut-tools">
                <h3>时间线</h3>
                <span className="cut-time">
                    {layout.length} 段 · {formatClock(duration)}
                </span>
                <span className="cut-spacer" />
                <button className="cut-snap" type="button" aria-pressed={snap} title="拖动时吸附到镜头边界或播放头" onClick={() => setSnap((value) => !value)}>
                    <Magnet />
                    吸附
                </button>
                <Button size="small" type="text" icon={<Undo2 />} aria-label="撤销" title="撤销" disabled={!canUndo || disabled} onClick={undo} />
                <Button size="small" type="text" icon={<Redo2 />} aria-label="重做" title="重做" disabled={!canRedo || disabled} onClick={redo} />
                <Button size="small" type="text" icon={<Copy />} aria-label="复制片段" title="复制片段" disabled={!active || disabled} onClick={() => active && onChange({ type: "duplicate", id: active.clip.id, newId: crypto.randomUUID() })} />
                <Button size="small" icon={<Scissors />} disabled={!split || disabled} onClick={() => active && onChange({ type: "split", id: active.clip.id, offsetMs: position - active.start, newId: crypto.randomUUID() })}>
                    拆分
                </Button>
                <Button size="small" type="text" icon={<Trash2 />} aria-label="移除当前片段" title="移除当前片段" disabled={!active || disabled} onClick={() => active && onChange({ type: "remove", id: active.clip.id })} />
                <div className="cut-zoom">
                    <Button size="small" type="text" icon={<ZoomOut />} aria-label="缩小时间线" disabled={zoom === 1} onClick={() => setZoom(zoom / 2)} />
                    <output>{zoom}×</output>
                    <Button size="small" type="text" icon={<ZoomIn />} aria-label="放大时间线" disabled={zoom === 8} onClick={() => setZoom(zoom * 2)} />
                </div>
            </header>
            <div className="cut-track-scroll thin-scrollbar">
                <div className="cut-tracks" style={{ width: `calc(${zoom * 100}% - ${zoom - 1} * var(--cut-gutter))`, minWidth: `${zoom * (layout.length * 64) + 72}px` }}>
                    <div className="cut-lane-title">时间</div>
                    <div className="cut-ruler">
                        <div className="cut-ticks" aria-hidden>
                            {ticks.map((time) => (
                                <span key={time}>{formatClock(time)}</span>
                            ))}
                        </div>
                        <input type="range" aria-label="时间线播放头" min={0} max={duration || 1} step={1} value={position} disabled={!duration} onChange={(event) => onSeek(Number(event.target.value))} />
                    </div>
                    <div className="cut-lane-title">
                        <Film />
                        画面
                    </div>
                    <div className="cut-lane cut-picture-lane">
                        {layout.map(({ clip, start, end }, index) => (
                            <div key={clip.id} className="cut-clip-cell" data-selected={active?.clip.id === clip.id} style={{ flexGrow: end - start }}>
                                <button
                                    type="button"
                                    draggable={!disabled}
                                    disabled={disabled}
                                    aria-label={`选择片段 ${index + 1} ${clip.asset.name}`}
                                    aria-pressed={active?.clip.id === clip.id}
                                    title={`${clip.asset.name} · 拖动调整顺序`}
                                    className={`cut-block ${over === clip.id ? "is-drop" : ""}`}
                                    onClick={() => onSeek(start)}
                                    onDragStart={(event) => {
                                        dragged.current = clip.id;
                                        event.dataTransfer.effectAllowed = "move";
                                        event.dataTransfer.setData("text/plain", clip.id);
                                    }}
                                    onDragOver={(event) => {
                                        if (dragged.current) {
                                            event.preventDefault();
                                            setOver(clip.id);
                                        }
                                    }}
                                    onDrop={(event) => {
                                        event.preventDefault();
                                        const source = layout.find((row) => row.clip.id === dragged.current);
                                        if (source) {
                                            onChange({ type: "move", id: dragged.current, to: index });
                                            onSeek(source.start < start ? end - (source.end - source.start) : start);
                                        }
                                        dragged.current = "";
                                        setOver("");
                                    }}
                                    onDragEnd={() => {
                                        dragged.current = "";
                                        setOver("");
                                    }}
                                >
                                    <CutFilmstrip clip={clip} storageKey={storageKey} />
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
                                    <CutTrimHandle key={edge} clip={clip} edge={edge} duration={duration} disabled={disabled} onSelect={() => onSeek(start)} onChange={onChange} />
                                ))}
                            </div>
                        ))}
                    </div>
                    <div className="cut-lane-title">
                        <AudioLines />
                        原声
                    </div>
                    <div className="cut-lane cut-source-audio">
                        {layout.map(({ clip, start, end }) => (
                            <button
                                key={clip.id}
                                type="button"
                                aria-label={`调整原声 ${clip.asset.name}`}
                                className="cut-source-wave"
                                style={{ flexGrow: end - start }}
                                data-muted={clip.volume === 0}
                                disabled={disabled}
                                onClick={() => {
                                    onSourceAudio(start);
                                    if (clip.asset.origin === "episode" && !waveRequests.includes(clip.asset.id)) setWaveRequests((current) => [...current, clip.asset.id]);
                                }}
                            >
                                {clip.asset.origin === "file" || waveRequests.includes(clip.asset.id) ? <CutWaveform asset={clip.asset} storageKey={storageKey} from={clip.inMs} to={clip.outMs} /> : <span>读取原声波形</span>}
                            </button>
                        ))}
                    </div>
                    <div className="cut-lane-title">
                        <Diamond />
                        运镜
                    </div>
                    <div className="cut-key-lane cut-aux-lane">
                        {!keyframes.length && (
                            <button type="button" className="cut-lane-add" disabled={!active || disabled} onClick={onSetKey}>
                                <Plus />
                                在播放头添加关键帧
                            </button>
                        )}
                        {keyframes.map(({ id, name, time }) => (
                            <button
                                key={id}
                                type="button"
                                title={`${name} · ${cutTimecode(time)}`}
                                aria-label={`定位关键帧 ${cutTimecode(time)}`}
                                aria-pressed={Math.abs(position - time) <= 500 / CUT_FPS}
                                style={{ left: `clamp(8px, ${(100 * time) / duration}%, calc(100% - 8px))` }}
                                onClick={() => onKeyframe(time)}
                            >
                                <Diamond />
                            </button>
                        ))}
                    </div>
                    <div className="cut-lane-title">
                        <PictureInPicture2 />
                        叠加
                    </div>
                    <div className="cut-aux-lane" data-drop={fileOver === "overlay"} {...fileDrop("overlay")}>
                        {overlay && overlay.startMs < duration ? (
                            <CutTimedBlock
                                className="cut-overlay-block"
                                start={overlay.startMs}
                                length={overlay.durationMs}
                                duration={duration}
                                maxStart={duration - 1}
                                anchors={anchors}
                                disabled={disabled}
                                label={`调整画中画 ${overlay.asset.name}`}
                                onOpen={onOverlay}
                                onMove={(startMs) => onChange({ type: "overlay", overlay: { ...overlay, startMs } })}
                            >
                                {overlay.asset.name}
                            </CutTimedBlock>
                        ) : (
                            <button type="button" className="cut-lane-add" disabled={disabled} onClick={onOverlay}>
                                <Plus />
                                {overlay ? "调整画中画起点" : "拖入视频或添加画中画"}
                            </button>
                        )}
                    </div>
                    <div className="cut-lane-title">
                        <Captions />
                        字幕
                    </div>
                    <div className="cut-aux-lane">
                        {!cues.some((cue) => cue.startMs < duration) && (
                            <button type="button" className="cut-lane-add" disabled={disabled} onClick={() => onCaption(position)}>
                                <Plus />
                                添加字幕或导入 SRT
                            </button>
                        )}
                        {cues.map(
                            (cue, index) =>
                                cue.startMs < duration && (
                                    <CutTimedBlock
                                        key={cue.id}
                                        start={cue.startMs}
                                        length={cue.endMs - cue.startMs}
                                        duration={duration}
                                        minStart={cues[index - 1]?.endMs ?? 0}
                                        maxStart={Math.min(cues[index + 1]?.startMs ?? duration, duration) - (cue.endMs - cue.startMs)}
                                        anchors={anchors}
                                        disabled={disabled}
                                        className="cut-caption-block"
                                        label={`编辑字幕 ${cue.text}`}
                                        onOpen={() => onCaption(cue.startMs, cue.id)}
                                        onMove={(time) => onMoveCue(cue, time)}
                                    >
                                        {cue.text}
                                    </CutTimedBlock>
                                ),
                        )}
                    </div>
                    <div className="cut-lane-title">
                        <Music2 />
                        配乐
                    </div>
                    <div className="cut-aux-lane" data-drop={fileOver === "audio"} {...fileDrop("audio")}>
                        {music && music.startMs < duration ? (
                            <CutTimedBlock
                                className="cut-music-block"
                                start={music.startMs}
                                length={music.asset.durationMs}
                                duration={duration}
                                maxStart={duration - 1}
                                anchors={anchors}
                                disabled={disabled}
                                label={`调整配乐 ${music.asset.name}`}
                                onOpen={onMusic}
                                onMove={(startMs) => onChange({ type: "music", music: { ...music, startMs } })}
                            >
                                <CutWaveform asset={music.asset} storageKey={storageKey} from={0} to={Math.min(music.asset.durationMs, duration - music.startMs)} />
                                <span>{music.asset.name}</span>
                            </CutTimedBlock>
                        ) : (
                            <button type="button" className="cut-lane-add" disabled={disabled} onClick={onMusic}>
                                <Plus />
                                {music ? "调整配乐起点" : "拖入音频或添加配乐"}
                            </button>
                        )}
                    </div>
                    {duration > 0 && (
                        <div aria-hidden className="cut-cursor-track">
                            <i style={{ left: `${(100 * position) / duration}%` }} />
                        </div>
                    )}
                </div>
            </div>
        </section>
    );
}
