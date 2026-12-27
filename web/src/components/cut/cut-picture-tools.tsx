import { Button, InputNumber, Select, Slider } from "antd";
import { DiamondMinus, DiamondPlus, Frame, Gauge, PictureInPicture2, RotateCcw, Sun, Upload } from "lucide-react";
import { clipDuration, CUT_SPEEDS, cutFades, cutFramingKeyNear, ORIGINAL_FRAMING, type CutClip, type CutEdit, type CutFraming, type CutOverlay } from "@/lib/drama/episode-cut";

const FRAMING_PRESETS: Array<{ label: string; scale: number }> = [
    { label: "适应 100%", scale: 1 },
    { label: "裁剪 135%", scale: 1.35 },
    { label: "铺满 178%", scale: 1.78 },
];

export function CutPictureTools({ clip, framing, sourceMs, disabled, onChange, onPreview }: { clip: CutClip; framing: CutFraming; sourceMs: number; disabled: boolean; onChange: (edit: CutEdit) => void; onPreview: (framing: CutFraming) => void }) {
    const keyHere = cutFramingKeyNear(clip, sourceMs);
    const fades = cutFades(clip);
    function setFraming(next: CutFraming) {
        onChange(clip.framingKeys?.length ? { type: "framingKey", id: clip.id, sourceMs, framing: next } : { type: "framing", id: clip.id, framing: next });
    }
    return (
        <div className="cut-fields cut-picture-tools thin-scrollbar">
            <div className="cut-control-heading">
                <Gauge />
                <h3>播放速度</h3>
                <span>{(clipDuration(clip) / 1000).toFixed(2)} 秒</span>
            </div>
            <div className="cut-choices" role="group" aria-label="播放速度">
                {CUT_SPEEDS.map((speed) => (
                    <button key={speed} type="button" aria-label={`${speed} 倍速`} aria-pressed={(clip.speed ?? 1) === speed} disabled={disabled} onClick={() => onChange({ type: "speed", id: clip.id, speed })}>
                        {speed}×
                    </button>
                ))}
            </div>
            <div className="cut-control-heading">
                <Frame />
                <h3>构图</h3>
                <div className="cut-key-tools">
                    <Button
                        size="small"
                        type="text"
                        icon={keyHere ? <DiamondMinus /> : <DiamondPlus />}
                        aria-label={keyHere ? "移除构图关键帧" : "添加构图关键帧"}
                        title="移动播放头后调整构图，即可添加下一个关键帧"
                        disabled={disabled}
                        onClick={() => onChange({ type: "framingKey", id: clip.id, sourceMs, framing: keyHere ? null : framing })}
                    >
                        关键帧
                    </Button>
                    <Button size="small" type="text" icon={<RotateCcw />} aria-label="重置构图" title="重置当前构图" disabled={disabled || (framing.scale === 1 && !framing.panX && !framing.panY)} onClick={() => setFraming(ORIGINAL_FRAMING)} />
                </div>
            </div>
            <div className="cut-choices" role="group" aria-label="快捷构图比例">
                {FRAMING_PRESETS.map((preset) => (
                    <button key={preset.scale} type="button" aria-pressed={Math.abs(framing.scale - preset.scale) < 0.03} disabled={disabled} onClick={() => setFraming(preset.scale === 1 ? ORIGINAL_FRAMING : { ...framing, scale: preset.scale })}>
                        {preset.label}
                    </button>
                ))}
            </div>
            {(
                [
                    ["scale", "画面缩放", 100, 200],
                    ["panX", "水平取景", -100, 100],
                    ["panY", "垂直取景", -100, 100],
                ] as const
            ).map(([field, label, min, max]) => (
                <div className="cut-adjust" key={field}>
                    <span>{label}</span>
                    <Slider
                        tooltip={{ open: false }}
                        aria-label={label}
                        ariaLabelForHandle={label}
                        min={min}
                        max={max}
                        disabled={disabled || (field !== "scale" && framing.scale === 1)}
                        value={Math.round(framing[field] * 100)}
                        onChange={(value) => onPreview({ ...framing, [field]: value / 100 })}
                        onChangeComplete={(value) => setFraming({ ...framing, [field]: value / 100 })}
                    />
                    <output>{Math.round(framing[field] * 100)}%</output>
                </div>
            ))}
            <div className="cut-control-heading">
                <Sun />
                <h3>画面与原声淡化</h3>
            </div>
            <div className="cut-trim">
                {(
                    [
                        ["fadeInMs", "淡入", fades.fadeIn],
                        ["fadeOutMs", "淡出", fades.fadeOut],
                    ] as const
                ).map(([edge, label, value]) => (
                    <label key={edge}>
                        {label}（秒）
                        <InputNumber
                            size="small"
                            aria-label={label}
                            min={0}
                            max={Math.max(value, Math.floor(clipDuration(clip) / 2)) / 1000}
                            step={0.1}
                            disabled={disabled}
                            value={value / 1000}
                            onChange={(next) => {
                                if (next !== null) onChange({ type: "fade", id: clip.id, edge, ms: Math.round(next * 1000) });
                            }}
                        />
                    </label>
                ))}
            </div>
        </div>
    );
}

export function CutOverlayTools({ overlay, duration, disabled, onImport, onChange, mediaLabel = "视频" }: { overlay?: CutOverlay | null; duration: number; disabled: boolean; onImport: () => void; onChange: (edit: CutEdit) => void; mediaLabel?: string }) {
    const update = (patch: Partial<CutOverlay>) => {
        if (overlay) onChange({ type: "overlay", overlay: { ...overlay, ...patch } });
    };
    return (
        <div className="cut-fields cut-picture-tools thin-scrollbar">
            <div className="cut-control-heading">
                <PictureInPicture2 />
                <h3>{overlay?.asset.name ?? "画中画"}</h3>
            </div>
            {overlay ? (
                <>
                    <div className="cut-trim">
                        <label>
                            开始（秒）
                            <InputNumber
                                size="small"
                                aria-label="画中画开始"
                                disabled={disabled}
                                min={0}
                                max={Math.max(0, duration - 1) / 1000}
                                step={0.1}
                                value={overlay.startMs / 1000}
                                onChange={(value) => {
                                    if (value !== null) update({ startMs: Math.round(value * 1000) });
                                }}
                            />
                        </label>
                        <label>
                            时长（秒）
                            <InputNumber
                                size="small"
                                aria-label="画中画时长"
                                disabled={disabled}
                                min={0.001}
                                max={overlay.asset.durationMs / 1000}
                                step={0.1}
                                value={overlay.durationMs / 1000}
                                onChange={(value) => {
                                    if (value !== null) update({ durationMs: Math.round(value * 1000) });
                                }}
                            />
                        </label>
                    </div>
                    <label>
                        位置
                        <Select
                            size="small"
                            aria-label="画中画位置"
                            value={overlay.corner}
                            disabled={disabled}
                            onChange={(corner) => update({ corner })}
                            options={[
                                { value: "tl", label: "左上" },
                                { value: "tr", label: "右上" },
                                { value: "bl", label: "左下" },
                                { value: "br", label: "右下" },
                            ]}
                        />
                    </label>
                    <div className="cut-choices" role="group" aria-label="画中画大小">
                        {[0.25, 0.35, 0.5].map((scale) => (
                            <button key={scale} type="button" disabled={disabled} aria-pressed={scale === overlay.scale} onClick={() => update({ scale })}>
                                {Math.round(scale * 100)}%
                            </button>
                        ))}
                    </div>
                    <p>{!overlay.asset.still && "叠加视频使用静音。"}超出主轨的部分会裁去。</p>
                    <div className="cut-actions">
                        <Button size="small" disabled={disabled} onClick={onImport}>
                            替换画中画
                        </Button>
                        <Button type="text" size="small" disabled={disabled} onClick={() => onChange({ type: "overlay", overlay: null })}>
                            移除画中画
                        </Button>
                    </div>
                </>
            ) : (
                <>
                    <p>在播放头位置叠加{mediaLabel}。</p>
                    <Button icon={<Upload />} disabled={disabled} onClick={onImport}>
                        导入画中画{mediaLabel}
                    </Button>
                </>
            )}
        </div>
    );
}
