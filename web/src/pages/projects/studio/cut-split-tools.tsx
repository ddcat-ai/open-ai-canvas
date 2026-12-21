import { useState } from "react";
import { Button, InputNumber, Popover, Space } from "antd";
import { Columns3, Scissors } from "lucide-react";
import { canSplitClip, cutTimecode, maxEqualCutParts, type CutClip, type CutEdit } from "@/lib/drama/episode-cut";

export function CutSplitTools({ active, position, disabled, onSeek, onChange }: { active?: { clip: CutClip; start: number; end: number }; position: number; disabled: boolean; onSeek: (ms: number) => void; onChange: (edit: CutEdit) => void }) {
    const [open, setOpen] = useState(false);
    const [parts, setParts] = useState<number | null>(3);
    const max = active ? Math.min(50, maxEqualCutParts(active.clip)) : 0;
    const canConfirm = parts !== null && Number.isInteger(parts) && parts >= 2 && parts <= max;
    const offset = active ? position - active.start : 0;
    function splitEqually() {
        if (disabled || !active || !canConfirm) return;
        onChange({ type: "splitEqual", id: active.clip.id, newIds: Array.from({ length: parts - 1 }, () => crypto.randomUUID()) });
        setOpen(false);
    }
    return (
        <Space.Compact size="small" aria-label="片段拆分工具">
            <Button
                icon={<Scissors />}
                title="在播放头拆分（Ctrl / ⌘ + B）"
                aria-keyshortcuts="Control+b Meta+b"
                disabled={disabled || !active || !canSplitClip(active.clip, offset)}
                onClick={() => active && onChange({ type: "split", id: active.clip.id, offsetMs: offset, newId: crypto.randomUUID() })}
            >
                拆分
            </Button>
            <Popover
                trigger="click"
                placement="top"
                open={open && !disabled && max >= 2}
                onOpenChange={(next) => {
                    if (next) {
                        onSeek(position);
                        setParts(Math.min(3, max));
                    }
                    setOpen(next);
                }}
                title="等分当前片段"
                content={
                    <form
                        className="cut-fields"
                        onSubmit={(event) => {
                            event.preventDefault();
                            splitEqually();
                        }}
                    >
                        <label>
                            段数（2–{max}）
                            <InputNumber aria-label="等分段数" size="small" min={2} max={max} precision={0} value={parts} onChange={setParts} />
                        </label>
                        {canConfirm && active && <span className="cut-time">每段约 {cutTimecode((active.end - active.start) / parts)}</span>}
                        <Button type="primary" htmlType="submit" size="small" disabled={!canConfirm}>
                            {canConfirm ? `等分为 ${parts} 段` : "等分"}
                        </Button>
                    </form>
                }
            >
                <Button icon={<Columns3 />} title="按段数平均拆分当前片段" aria-expanded={open} disabled={disabled || max < 2}>
                    等分
                </Button>
            </Popover>
        </Space.Compact>
    );
}
