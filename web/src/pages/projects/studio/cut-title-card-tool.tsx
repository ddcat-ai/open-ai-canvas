import { useState } from "react";
import { Button, Input, InputNumber, Popover } from "antd";
import { Type } from "lucide-react";
import { cutTimecode, MIN_CUT_MS } from "@/lib/drama/episode-cut";

export function CutTitleCardTool({
    atMs,
    disabled,
    crossingAudio,
    crossingOverlay,
    onSeek,
    onInsert,
}: {
    atMs: number;
    disabled: boolean;
    crossingAudio: boolean;
    crossingOverlay: boolean;
    onSeek: (timeMs: number) => void;
    onInsert: (atMs: number, text: string, durationMs: number) => void;
}) {
    const [open, setOpen] = useState(false);
    const [text, setText] = useState("");
    const [seconds, setSeconds] = useState<number | null>(1.5);
    const canInsert = Boolean(text.trim()) && seconds !== null && seconds >= MIN_CUT_MS / 1000;
    return (
        <Popover
            trigger="click"
            placement="top"
            title="插入黑底字卡"
            open={open && !disabled}
            onOpenChange={(next) => {
                if (next) onSeek(atMs);
                setOpen(next);
            }}
            content={
                <form
                    className="cut-fields"
                    onSubmit={(event) => {
                        event.preventDefault();
                        if (!canInsert || seconds === null || disabled) return;
                        onInsert(atMs, text.trim(), Math.round(seconds * 1000));
                        setOpen(false);
                    }}
                >
                    <label>
                        字卡文字
                        <Input size="small" aria-label="字卡文字" value={text} maxLength={40} placeholder="次日清晨 · 城外" onChange={(event) => setText(event.target.value)} />
                    </label>
                    <label>
                        停留（秒）
                        <InputNumber size="small" aria-label="字卡时长" min={MIN_CUT_MS / 1000} precision={1} step={0.1} value={seconds} onChange={setSeconds} />
                    </label>
                    <span className="cut-time">插入位置 {cutTimecode(atMs)}</span>
                    {crossingAudio && <p>跨过切点的声音会在字卡期间继续播放。</p>}
                    {crossingOverlay && <p>当前画中画会叠在字卡上。可移动播放头到画中画边缘。</p>}
                    <Button size="small" htmlType="submit" type="primary" disabled={!canInsert}>
                        插入时间线
                    </Button>
                </form>
            }
        >
            <Button size="small" icon={<Type />} title="在播放头插入黑底字卡" disabled={disabled} aria-expanded={open}>
                黑底字卡
            </Button>
        </Popover>
    );
}
