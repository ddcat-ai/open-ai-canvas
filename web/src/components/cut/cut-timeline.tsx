import { Fragment, useEffect, useRef, useState } from "react";
import { Button } from "antd";
import { AudioLines, Captions, Copy, Diamond, Film, Magnet, Music2, PictureInPicture2, Plus, Redo2, Trash2, Undo2, ZoomIn, ZoomOut } from "lucide-react";
import { CUT_FPS, clipOffsetAt, cutInsertionTime, cutTimecode, formatClock, type cutLayout, type CutAudioLayer, type CutCue, type CutEdit, type CutMusic, type CutOverlay } from "@/lib/drama/episode-cut";
import { CutPictureLane } from "./cut-picture-lane";
import { CutSplitTools } from "./cut-split-tools";
import { CutTitleCardTool } from "./cut-title-card-tool";
import { CutTimedBlock, CutWaveform } from "./cut-track-block";

type Layout = ReturnType<typeof cutLayout>;

export function CutTimeline({
    storageKey,
    layout,
    active,
    position,
    duration,
    music,
    layers,
    overlay,
    cues,
    onOverlay,
    onImport,
    onSourceAudio,
    onSetKey,
    onMoveCue,
    onTitleCard,
    onSeek,
    onKeyframe,
    onChange,
    onMusic,
    onLayer,
    onCaption,
    undo,
    redo,
    canUndo,
    canRedo,
    disabled,
    emptyPicture,
}: {
    storageKey: string;
    layout: Layout;
    active?: Layout[number];
    position: number;
    duration: number;
    music: CutMusic | null;
    layers?: CutAudioLayer[];
    overlay?: CutOverlay | null;
    cues: CutCue[];
    onImport: (file: File, kind: "audio" | "overlay", time: number) => void;
    onSourceAudio: (time: number) => void;
    onSetKey: () => void;
    onMoveCue: (cue: CutCue, startMs: number) => void;
    onTitleCard: (atMs: number, text: string, durationMs: number) => void;
    onOverlay: () => void;
    onSeek: (ms: number) => void;
    onKeyframe: (ms: number) => void;
    onChange: (edit: CutEdit) => void;
    onMusic: () => void;
    onLayer: (layer: CutAudioLayer) => void;
    onCaption: (start: number, id?: string) => void;
    undo: () => void;
    redo: () => void;
    canUndo: boolean;
    canRedo: boolean;
    disabled: boolean;
    emptyPicture?: React.ReactNode;
}) {
    const [zoom, setZoom] = useState(1);
    const [snap, setSnap] = useState(true);
    const [fileOver, setFileOver] = useState("");
    const [waveRequests, setWaveRequests] = useState<string[]>([]);
    const scroller = useRef<HTMLDivElement>(null);
    useEffect(() => {
        const view = scroller.current;
        if (!view || !duration || view.scrollWidth <= view.clientWidth) return;
        const ruler = view.querySelector<HTMLElement>(".cut-ruler");
        if (!ruler) return;
        const x = ruler.offsetLeft + ruler.clientWidth * (position / duration);
        if (x < view.scrollLeft + ruler.offsetLeft || x > view.scrollLeft + view.clientWidth - 4) view.scrollLeft = x - Math.max(ruler.offsetLeft, view.clientWidth / 3);
    }, [position, duration, zoom]);
    const anchors = snap ? [0, ...layout.map((row) => row.end), position] : [];
    const insertionTime = active ? cutInsertionTime(active, position) : position;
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
    const ticks = duration ? Array.from({ length: zoom * 4 + 1 }, (_, step) => (step * duration) / (zoom * 4)) : [0];
    const keyframes = layout.flatMap(({ clip, start, end }) =>
        (clip.framingKeys ?? [])
            .filter(({ sourceMs }) => sourceMs >= clip.inMs && (sourceMs < clip.outMs || (end === duration && sourceMs === clip.outMs)))
            .map(({ sourceMs }) => ({ id: `${clip.id}-${sourceMs}`, name: clip.asset.name, time: start + clipOffsetAt(clip, sourceMs) })),
    );
    return (
        <section className="cut-timeline" aria-label="剪辑时间线">
            <header className="cut-tools">
                <h3>时间线</h3>
                <span className="cut-time">
                    {layout.length} 段 · {formatClock(duration)}
                </span>
                <span className="cut-spacer" />
                <button className="cut-snap" type="button" aria-pressed={snap} title="裁切和副轨拖动时吸附到镜头边界或播放头，按住 Alt 暂停吸附" onClick={() => setSnap((value) => !value)}>
                    <Magnet />
                    吸附
                </button>
                <Button size="small" type="text" icon={<Undo2 />} aria-label="撤销" title="撤销（Ctrl / ⌘ + Z）" aria-keyshortcuts="Control+z Meta+z" disabled={!canUndo || disabled} onClick={undo} />
                <Button size="small" type="text" icon={<Redo2 />} aria-label="重做" title="重做（Ctrl / ⌘ + Shift + Z）" aria-keyshortcuts="Control+Shift+z Meta+Shift+z Control+y" disabled={!canRedo || disabled} onClick={redo} />
                <Button size="small" type="text" icon={<Copy />} aria-label="复制片段" title="复制片段" disabled={!active || disabled} onClick={() => active && onChange({ type: "duplicate", id: active.clip.id, newId: crypto.randomUUID() })} />
                <CutSplitTools active={active} position={position} disabled={disabled} onSeek={onSeek} onChange={onChange} />
                <CutTitleCardTool
                    atMs={insertionTime}
                    disabled={disabled || (!active && !emptyPicture)}
                    crossingAudio={[...(layers ?? []), ...(music ? [music] : [])].some((layer) => layer.volume > 0 && layer.startMs < insertionTime && insertionTime < layer.startMs + layer.asset.durationMs)}
                    crossingOverlay={Boolean(overlay && overlay.startMs < insertionTime && insertionTime < overlay.startMs + overlay.durationMs)}
                    onSeek={onSeek}
                    onInsert={onTitleCard}
                />
                <Button
                    size="small"
                    type="text"
                    icon={<Trash2 />}
                    aria-label="移除当前片段"
                    title="移除当前片段（Delete / Backspace）"
                    aria-keyshortcuts="Delete Backspace"
                    disabled={!active || disabled}
                    onClick={() => active && onChange({ type: "remove", id: active.clip.id })}
                />
                <div className="cut-zoom">
                    <Button size="small" type="text" icon={<ZoomOut />} aria-label="缩小时间线" disabled={zoom === 1} onClick={() => setZoom(zoom / 2)} />
                    <output>{zoom}×</output>
                    <Button size="small" type="text" icon={<ZoomIn />} aria-label="放大时间线" disabled={zoom === 8} onClick={() => setZoom(zoom * 2)} />
                </div>
            </header>
            <div className="cut-track-scroll thin-scrollbar" ref={scroller}>
                <div className="cut-tracks" style={{ width: `calc(${zoom * 100}% - ${zoom - 1} * var(--cut-gutter))`, minWidth: `${zoom * (layout.length * 64) + 72}px` }}>
                    <div className="cut-lane-title">时间</div>
                    <div className="cut-ruler">
                        <div className="cut-ticks" aria-hidden>
                            {ticks.map((time, step) => (
                                <span key={step}>{formatClock(time)}</span>
                            ))}
                        </div>
                        <input data-cut-playhead type="range" aria-label="时间线播放头" min={0} max={duration || 1} step={1} value={position} disabled={!duration || disabled} onChange={(event) => onSeek(Number(event.target.value))} />
                    </div>
                    <div className="cut-lane-title">
                        <Film />
                        画面
                    </div>
                    {duration || !emptyPicture ? (
                        <CutPictureLane layout={layout} activeId={active?.clip.id} storageKey={storageKey} duration={duration} disabled={disabled} anchors={anchors} onSeek={onSeek} onChange={onChange} />
                    ) : (
                        <div className="cut-lane cut-picture-lane">{emptyPicture}</div>
                    )}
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
                                disabled={disabled || clip.asset.still}
                                onClick={() => {
                                    onSourceAudio(start);
                                    if (clip.asset.origin === "episode" && !waveRequests.includes(clip.asset.id)) setWaveRequests((current) => [...current, clip.asset.id]);
                                }}
                            >
                                {clip.asset.still ? (
                                    <span>静帧</span>
                                ) : clip.asset.origin === "file" || waveRequests.includes(clip.asset.id) ? (
                                    <CutWaveform asset={clip.asset} storageKey={storageKey} from={clip.inMs} to={clip.outMs} />
                                ) : (
                                    <span>读取原声波形</span>
                                )}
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
                    <div className="cut-aux-lane" data-cut-lane="overlay" data-drop={fileOver === "overlay"} {...fileDrop("overlay")}>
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
                            <button type="button" className="cut-lane-add" disabled={disabled || !duration} onClick={onOverlay}>
                                <Plus />
                                {overlay ? "调整画中画起点" : emptyPicture ? "拖入图片或视频，添加画中画" : "拖入视频或添加画中画"}
                            </button>
                        )}
                    </div>
                    <div className="cut-lane-title">
                        <Captions />
                        字幕
                    </div>
                    <div className="cut-aux-lane" data-cut-lane="captions">
                        {!cues.some((cue) => cue.startMs < duration) && (
                            <button type="button" className="cut-lane-add" disabled={disabled || !duration} onClick={() => onCaption(position)}>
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
                    <div className="cut-aux-lane" data-cut-lane="audio" data-drop={fileOver === "audio"} {...fileDrop("audio")}>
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
                            <button type="button" className="cut-lane-add" disabled={disabled || !duration} onClick={onMusic}>
                                <Plus />
                                {music ? "调整配乐起点" : "拖入音频或添加配乐"}
                            </button>
                        )}
                    </div>
                    {layers?.map((layer) => (
                        <Fragment key={layer.id}>
                            <div className="cut-lane-title">
                                <AudioLines />
                                {layer.role === "voice" ? "配音" : "环境"}
                            </div>
                            <div className="cut-aux-lane" data-cut-lane={layer.role}>
                                {layer.startMs < duration ? (
                                    <CutTimedBlock
                                        className="cut-music-block"
                                        start={layer.startMs}
                                        length={layer.asset.durationMs}
                                        duration={duration}
                                        maxStart={duration - 1}
                                        anchors={anchors}
                                        disabled={disabled}
                                        label={`调整${layer.role === "voice" ? "配音" : "环境声"} ${layer.asset.name}`}
                                        onOpen={() => onLayer(layer)}
                                        onMove={(startMs) => onChange({ type: "audioLayer", layer: { ...layer, startMs } })}
                                    >
                                        <CutWaveform asset={layer.asset} storageKey={storageKey} from={0} to={Math.min(layer.asset.durationMs, duration - layer.startMs)} />
                                        <span>{layer.asset.name}</span>
                                    </CutTimedBlock>
                                ) : (
                                    <button type="button" className="cut-lane-add" disabled={disabled} onClick={() => onLayer(layer)}>
                                        调整{layer.asset.name}起点
                                    </button>
                                )}
                            </div>
                        </Fragment>
                    ))}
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
