import { useRef } from "react";
import { Button, Checkbox, InputNumber } from "antd";
import { type CutClip, type CutEdit, type EpisodeCut } from "@/lib/drama/episode-cut";

export function CutAudioTools({
    cut,
    clip,
    first,
    duration,
    disabled,
    rendered,
    onChange,
    onImport,
    onMix,
}: {
    cut: EpisodeCut;
    clip?: CutClip;
    first: boolean;
    duration: number;
    disabled: boolean;
    rendered: boolean;
    onChange: (edit: CutEdit) => void;
    onImport: (file: File, kind: "voice" | "ambience" | "audio") => void;
    onMix: () => void;
}) {
    const input = useRef<HTMLInputElement>(null);
    const kind = useRef<"voice" | "ambience" | "audio">("voice");
    const music = cut.music;
    const voices = cut.audioLayers?.some((layer) => layer.role === "voice" && layer.volume > 0 && layer.startMs < duration);
    const imports = [
        ["voice", "导入独立配音"],
        ["ambience", "导入环境声"],
        ["audio", music ? "替换配乐" : "导入配乐"],
    ] as const;
    return (
        <div className="cut-fields">
            <div className="cut-actions">
                {imports.map(([role, label]) => (
                    <Button
                        key={role}
                        size="small"
                        disabled={disabled}
                        onClick={() => {
                            kind.current = role;
                            input.current?.click();
                        }}
                    >
                        {label}
                    </Button>
                ))}
            </div>
            <input
                ref={input}
                type="file"
                accept="audio/*"
                hidden
                onChange={(event) => {
                    const file = event.target.files?.[0];
                    event.target.value = "";
                    if (file) onImport(file, kind.current);
                }}
            />
            {clip && (
                <>
                    <strong>{clip.asset.name} · 片段原声</strong>
                    <p>素材内的对白、环境和音乐共用原声增益。替换对白时可在「精剪」降低原声音量。</p>
                    <Checkbox disabled={disabled} checked={!!clip.matchLoudness} onChange={(event) => onChange({ type: "sourceAudio", id: clip.id, field: "matchLoudness", enabled: event.target.checked })}>
                        此段响度匹配（目标 −18 LUFS）
                    </Checkbox>
                    <Checkbox disabled={disabled || first} checked={!first && !!clip.softenJoin} onChange={(event) => onChange({ type: "sourceAudio", id: clip.id, field: "softenJoin", enabled: event.target.checked })}>
                        柔化与前段的原声接缝（各 40 毫秒）
                    </Checkbox>
                </>
            )}
            {(cut.audioLayers ?? []).map((layer) => (
                <div key={layer.id} className="cut-music-fields">
                    <strong>
                        {layer.role === "voice" ? "独立配音" : "环境声"} · {layer.asset.name}
                    </strong>
                    <label>
                        入点（秒）
                        <InputNumber
                            size="small"
                            min={0}
                            max={duration / 1000}
                            step={0.1}
                            id={`cut-layer-${layer.id}`}
                            value={layer.startMs / 1000}
                            disabled={disabled}
                            onChange={(value) => value !== null && onChange({ type: "audioLayer", layer: { ...layer, startMs: Math.round(value * 1000) } })}
                        />
                    </label>
                    <label>
                        音量 · {Math.round(layer.volume * 100)}%
                        <input type="range" min={0} max={100} value={Math.round(layer.volume * 100)} disabled={disabled} onChange={(event) => onChange({ type: "audioLayer", layer: { ...layer, volume: Number(event.target.value) / 100 } })} />
                    </label>
                    <Button size="small" disabled={disabled} onClick={() => onChange({ type: "removeAudioLayer", id: layer.id })}>
                        移除{layer.role === "voice" ? "配音" : "环境声"}
                    </Button>
                </div>
            ))}
            {music && (
                <div className="cut-music-fields">
                    <strong>配乐 · {music.asset.name}</strong>
                    <label>
                        配乐首尾淡化（秒）
                        <InputNumber
                            size="small"
                            min={0}
                            max={Math.min(music.asset.durationMs, Math.max(0, duration - music.startMs)) / 2000}
                            step={0.1}
                            value={(music.fadeMs ?? 0) / 1000}
                            disabled={disabled}
                            onChange={(value) => value !== null && onChange({ type: "music", music: { ...music, fadeMs: Math.round(value * 1000) } })}
                        />
                    </label>
                    <Checkbox checked={!!music.duckVoice && !!voices} disabled={disabled || !voices} onChange={(event) => onChange({ type: "music", music: { ...music, duckVoice: event.target.checked } })}>
                        独立配音发声时压低配乐
                    </Checkbox>
                    {!voices && <p>导入独立配音后可按人声闪避。</p>}
                </div>
            )}
            <Button size="small" disabled={disabled} onClick={onMix}>
                {rendered ? "切回实时预览" : "试听成片混音"}
            </Button>
            <p>{rendered ? "播放画面时同步试听已渲染的成片混音。" : "实时预览可对齐声轨。响度匹配与人声闪避请用「试听成片混音」回听。"}</p>
        </div>
    );
}
