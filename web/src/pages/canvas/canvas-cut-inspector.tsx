import { useRef } from "react";
import { Button, InputNumber } from "antd";
import { ArrowLeft, ArrowRight, SlidersHorizontal } from "lucide-react";
import { CutAudioTools } from "@/components/cut/cut-audio-tools";
import { CutCueTools } from "@/components/cut/cut-cue-tools";
import { CutOverlayTools, CutPictureTools } from "@/components/cut/cut-picture-tools";
import { MIN_CUT_MS, type CutCue, type CutEdit, type CutFraming, type EpisodeCut } from "@/lib/drama/episode-cut";
import type { CutDestination } from "@/lib/canvas/canvas-cut";

const panels = [
    ["clip", "精剪"],
    ["picture", "画面"],
    ["overlay", "叠加"],
    ["captions", "字幕"],
    ["audio", "音频"],
] as const;
export type CutPanel = (typeof panels)[number][0];
type InspectorProps = {
    cut: EpisodeCut;
    index: number;
    panel: CutPanel;
    onPanel: (panel: CutPanel) => void;
    sourceMs: number;
    position: number;
    duration: number;
    disabled: boolean;
    framing: CutFraming;
    cues: CutCue[];
    target: { id?: string; startMs: number; serial: number };
    title: string;
    rendered: boolean;
    onChange: (edit: CutEdit) => void;
    onPreview: (framing: CutFraming) => void;
    onSelect: (start: number, id?: string) => void;
    onImport: (file: File, target: CutDestination) => void;
    onMix: () => void;
};

export function CanvasCutInspector({ cut, index, panel, onPanel, sourceMs, position, duration, disabled, framing, cues, target, title, rendered, onChange, onPreview, onSelect, onImport, onMix }: InspectorProps) {
    const inset = useRef<HTMLInputElement>(null);
    const clip = cut.clips[index];
    const music = cut.music;
    const cue = cues.find((item) => item.id === target.id);
    return (
        <aside className="cut-inspector" aria-label="剪辑属性">
            <header>
                <SlidersHorizontal />
                <h3>{clip?.asset.name || "片段属性"}</h3>
                {clip && (
                    <span>
                        {index + 1} / {cut.clips.length}
                    </span>
                )}
            </header>
            <div className="cut-panel-tabs" role="group" aria-label="剪辑工具">
                {panels.map(([id, name]) => (
                    <button type="button" key={id} aria-pressed={id === panel} onClick={() => onPanel(id)}>
                        {name}
                    </button>
                ))}
            </div>
            {!clip ? (
                <div className="canvas-cut-empty-tools">
                    <SlidersHorizontal />
                    <p>添加画面后，在这里调整片段、字幕和声音</p>
                </div>
            ) : (
                <>
                    {panel === "clip" && (
                        <div className="cut-fields thin-scrollbar">
                            {clip.asset.still ? (
                                <label>
                                    静帧时长（秒）
                                    <InputNumber
                                        aria-label="静帧时长"
                                        min={MIN_CUT_MS / 1000}
                                        max={(clip.asset.durationMs - clip.inMs) / 1000}
                                        step={0.1}
                                        precision={3}
                                        disabled={disabled}
                                        value={(clip.outMs - clip.inMs) / 1000}
                                        onChange={(value) => value !== null && onChange({ type: "trim", id: clip.id, inMs: clip.inMs, outMs: clip.inMs + Math.round(value * 1000) })}
                                    />
                                </label>
                            ) : (
                                <>
                                    <div className="cut-trim">
                                        {(["inMs", "outMs"] as const).map((field) => (
                                            <label key={field}>
                                                {field === "inMs" ? "入点（秒）" : "出点（秒）"}
                                                <InputNumber
                                                    min={field === "inMs" ? 0 : (clip.inMs + MIN_CUT_MS) / 1000}
                                                    max={(field === "inMs" ? clip.outMs - MIN_CUT_MS : clip.asset.durationMs) / 1000}
                                                    step={0.1}
                                                    precision={3}
                                                    disabled={disabled}
                                                    value={clip[field] / 1000}
                                                    onChange={(value) => value !== null && onChange({ type: "trim", id: clip.id, inMs: clip.inMs, outMs: clip.outMs, [field]: Math.round(value * 1000) })}
                                                />
                                            </label>
                                        ))}
                                    </div>
                                    <label>
                                        原声音量 · {Math.round(clip.volume * 100)}%
                                        <input
                                            aria-label="原声音量"
                                            type="range"
                                            min={0}
                                            max={100}
                                            value={Math.round(clip.volume * 100)}
                                            disabled={disabled}
                                            onChange={(event) => onChange({ type: "volume", id: clip.id, value: Number(event.target.value) / 100 })}
                                        />
                                    </label>
                                </>
                            )}
                            <div className="cut-actions">
                                <Button size="small" icon={<ArrowLeft />} disabled={!index || disabled} onClick={() => onChange({ type: "move", id: clip.id, to: index - 1 })}>
                                    前移
                                </Button>
                                <Button size="small" icon={<ArrowRight />} disabled={!cut.clips[index + 1] || disabled} onClick={() => onChange({ type: "move", id: clip.id, to: index + 1 })}>
                                    后移
                                </Button>
                            </div>
                            <Button disabled={disabled} onClick={() => onSelect(position, cues.find((item) => item.startMs <= position && item.endMs > position)?.id)}>
                                编辑当前位置字幕
                            </Button>
                        </div>
                    )}
                    {panel === "picture" && <CutPictureTools clip={clip} framing={framing} sourceMs={sourceMs} disabled={disabled} onChange={onChange} onPreview={onPreview} />}
                    {panel === "overlay" && (
                        <>
                            <input
                                type="file"
                                accept="image/*,video/*"
                                hidden
                                ref={inset}
                                onChange={(event) => {
                                    const file = event.target.files?.[0];
                                    event.target.value = "";
                                    if (file) onImport(file, "overlay");
                                }}
                            />
                            <CutOverlayTools overlay={cut.overlay} duration={duration} disabled={disabled} onImport={() => inset.current?.click()} onChange={onChange} mediaLabel="图片或视频" />
                        </>
                    )}
                    {panel === "captions" && (
                        <CutCueTools
                            key={`${target.serial}:${cue?.id}:${cue?.startMs}:${cue?.endMs}:${cue?.text}`}
                            cues={cues}
                            captionStyle={cut.captionStyle}
                            target={target}
                            duration={duration}
                            position={position}
                            disabled={disabled}
                            filename={title}
                            onChange={(next) => onChange({ type: "captions", cues: next })}
                            onStyleChange={(style) => onChange({ type: "captionStyle", style })}
                            onSelect={onSelect}
                        />
                    )}
                    {panel === "audio" && (
                        <div className="canvas-cut-audio thin-scrollbar">
                            {music && (
                                <div className="cut-fields">
                                    <label>
                                        配乐起点（秒）
                                        <InputNumber
                                            min={0}
                                            max={duration / 1000}
                                            step={0.1}
                                            disabled={disabled}
                                            value={music.startMs / 1000}
                                            onChange={(value) => value !== null && onChange({ type: "music", music: { ...music, startMs: Math.round(value * 1000) } })}
                                        />
                                    </label>
                                    <label>
                                        配乐音量 · {Math.round(music.volume * 100)}%
                                        <input type="range" min={0} max={100} disabled={disabled} value={Math.round(music.volume * 100)} onChange={(event) => onChange({ type: "music", music: { ...music, volume: Number(event.target.value) / 100 } })} />
                                    </label>
                                    <Button size="small" disabled={disabled} onClick={() => onChange({ type: "music", music: null })}>
                                        移除配乐
                                    </Button>
                                </div>
                            )}
                            <CutAudioTools cut={cut} clip={clip.asset.still ? undefined : clip} first={!index} duration={duration} disabled={disabled} rendered={rendered} onChange={onChange} onImport={onImport} onMix={onMix} />
                        </div>
                    )}
                </>
            )}
        </aside>
    );
}
