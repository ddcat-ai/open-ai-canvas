import { useRef, useState } from "react";
import { Button, Input, InputNumber, Select } from "antd";
import { Download, Plus, Trash2, Upload } from "lucide-react";
import { cutSrt, editedCueTrack, importCutSrt } from "@/lib/drama/cut-captions";
import { CUT_CAPTION_STYLE_OPTIONS } from "@/lib/drama/cut-caption";
import { cutTimecode, type CutCaptionStyle, type CutCue } from "@/lib/drama/episode-cut";
import { downloadCutFile } from "@/services/drama-cut-media";

export function CutCueTools({
    cues,
    captionStyle,
    target,
    duration,
    position,
    disabled,
    filename,
    onChange,
    onStyleChange,
    onSelect,
}: {
    cues: CutCue[];
    captionStyle?: CutCaptionStyle;
    target: { id?: string; startMs: number };
    duration: number;
    position: number;
    disabled: boolean;
    filename: string;
    onChange: (cues: CutCue[]) => void;
    onStyleChange: (style: CutCaptionStyle) => void;
    onSelect: (time: number, id?: string) => void;
}) {
    const input = useRef<HTMLInputElement>(null);
    const [error, setError] = useState("");
    const [importing, setImporting] = useState(false);
    const selected = cues.find((cue) => cue.id === target.id);
    const [startMs, setStartMs] = useState(selected?.startMs ?? target.startMs);
    const [endMs, setEndMs] = useState(selected?.endMs ?? Math.min(target.startMs + 2000, duration, cues.find((cue) => cue.startMs > target.startMs)?.startMs ?? duration));
    const [text, setText] = useState(selected?.text ?? "");
    const busy = disabled || importing;
    function save() {
        try {
            const cue = { id: selected?.id ?? crypto.randomUUID(), startMs, endMs, text: text.trim() };
            const next = editedCueTrack(cues, [cue], duration);
            onChange(next);
            onSelect(startMs, cue.id);
        } catch (reason) {
            setError(reason instanceof Error ? reason.message : String(reason));
        }
    }
    async function read(file: File) {
        setImporting(true);
        setError("");
        try {
            const next = importCutSrt(await file.text(), cues, duration);
            const imported = next.find((cue) => !cues.some((current) => current.id === cue.id))!;
            onChange(next);
            onSelect(imported.startMs, imported.id);
        } catch (reason) {
            setError(reason instanceof Error ? reason.message : String(reason));
        } finally {
            setImporting(false);
        }
    }
    return (
        <div className="cut-fields cut-cue-tools thin-scrollbar">
            <label>
                字幕风格预设
                <Select size="small" aria-label="字幕风格预设" value={captionStyle ?? "classic"} disabled={busy} options={CUT_CAPTION_STYLE_OPTIONS} onChange={onStyleChange} />
            </label>
            <div className="cut-actions">
                <Button size="small" icon={<Upload />} loading={importing} disabled={busy} onClick={() => input.current?.click()}>
                    导入 SRT
                </Button>
                <Button size="small" icon={<Download />} disabled={busy || !cues.some((cue) => cue.startMs < duration)} onClick={() => downloadCutFile(new Blob([cutSrt(cues, duration)], { type: "application/x-subrip;charset=utf-8" }), `${filename}.srt`)}>
                    导出 SRT
                </Button>
                <input
                    ref={input}
                    hidden
                    type="file"
                    accept=".srt,application/x-subrip"
                    aria-label="本机 SRT 字幕"
                    onChange={(event) => {
                        const file = event.target.files?.[0];
                        if (file) void read(file);
                        event.target.value = "";
                    }}
                />
            </div>
            <div className="cut-cue-picker">
                {cues.length ? (
                    <Select
                        size="small"
                        aria-label="选择字幕"
                        placeholder="新增字幕"
                        value={selected?.id}
                        disabled={busy}
                        onChange={(id) => {
                            const cue = cues.find((item) => item.id === id)!;
                            onSelect(cue.startMs, id);
                        }}
                        options={cues.map((cue) => ({ value: cue.id, label: `${cutTimecode(cue.startMs)}　${cue.text}` }))}
                    />
                ) : (
                    <strong>新字幕</strong>
                )}
                <Button size="small" type="text" icon={<Plus />} aria-label="在播放头新增字幕" title="在播放头新增字幕" disabled={busy} onClick={() => onSelect(position)} />
            </div>
            <div className="cut-trim">
                <label>
                    开始（秒）
                    <InputNumber size="small" aria-label="字幕开始" value={startMs / 1000} min={0} max={duration / 1000} step={0.1} precision={3} disabled={busy} onChange={(value) => value !== null && setStartMs(Math.round(value * 1000))} />
                </label>
                <label>
                    结束（秒）
                    <InputNumber size="small" aria-label="字幕结束" value={endMs / 1000} min={0} max={duration / 1000} step={0.1} precision={3} disabled={busy} onChange={(value) => value !== null && setEndMs(Math.round(value * 1000))} />
                </label>
            </div>
            <label>
                字幕文字
                <Input.TextArea aria-label="字幕文字" value={text} disabled={busy} onChange={(event) => setText(event.target.value)} autoSize={{ minRows: 2, maxRows: 4 }} />
            </label>
            {error && (
                <p className="cut-notice" role="alert">
                    {error}
                </p>
            )}
            <div className="cut-actions">
                <Button size="small" type="primary" disabled={busy || !text.trim()} onClick={save}>
                    {selected ? "保存字幕" : "添加到字幕轨"}
                </Button>
                {selected && (
                    <Button
                        size="small"
                        type="text"
                        icon={<Trash2 />}
                        disabled={busy}
                        onClick={() => {
                            onChange(cues.filter((cue) => cue.id !== selected.id));
                            onSelect(Math.min(selected.startMs, duration));
                        }}
                    >
                        删除字幕
                    </Button>
                )}
            </div>
        </div>
    );
}
