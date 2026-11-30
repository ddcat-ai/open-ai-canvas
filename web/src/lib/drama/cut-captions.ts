import { parseSrt, serializeSrtEntries } from "@/lib/timeline/srt-parser";
import { CUT_FPS, cutLayout, type CutCue, type EpisodeCut } from "./episode-cut";

export function cutCaptionTrack(cut: EpisodeCut) {
    return (
        cut.captions ??
        cutLayout(cut.clips)
            .filter(({ clip }) => clip.caption.trim())
            .map(({ clip, start, end }) => ({ id: `caption-${clip.id}`, text: clip.caption, startMs: start, endMs: end }))
    );
}

export function editedCueTrack(current: CutCue[], changed: CutCue[], duration: number) {
    const ids = new Set(changed.map((cue) => cue.id));
    for (const cue of changed) {
        if (!cue.text.trim()) throw new Error("请输入字幕文字");
        if (!Number.isInteger(cue.startMs) || !Number.isInteger(cue.endMs) || cue.startMs < 0 || cue.endMs <= cue.startMs || cue.endMs > duration) throw new Error(`「${cue.text.slice(0, 18)}」的起止时间须在本集范围内，结束须晚于开始`);
        if (Math.ceil((cue.startMs * CUT_FPS) / 1000) >= Math.ceil((cue.endMs * CUT_FPS) / 1000)) throw new Error("字幕时段至少需要覆盖一个工程帧");
    }
    const track = [...current.filter((cue) => !ids.has(cue.id)), ...changed].sort((left, right) => left.startMs - right.startMs);
    for (let index = 1; index < track.length; index++) {
        if (track[index].startMs < track[index - 1].endMs) throw new Error(`「${track[index - 1].text.slice(0, 12)}」与「${track[index].text.slice(0, 12)}」时间重叠，请调整起止时间`);
    }
    return track;
}

export function importCutSrt(source: string, current: CutCue[], duration: number) {
    const text = source.trim();
    const entries = parseSrt(text);
    if (!entries.length || entries.length !== text.split(/\r?\n\s*\r?\n/).length) throw new Error("无法读取完整 SRT，请检查序号、时间码与字幕文本");
    return editedCueTrack(
        current,
        entries.map(({ startMs, endMs, text }) => ({ id: crypto.randomUUID(), startMs, endMs, text })),
        duration,
    );
}

export function cutSrt(cues: CutCue[], duration: number) {
    return serializeSrtEntries(cues.filter((cue) => cue.startMs < duration).map((cue, index) => ({ ...cue, index: index + 1, endMs: Math.min(cue.endMs, duration) })));
}

export function cutCaptionFrames(cues: CutCue[], duration: number) {
    const spans: { text: string; frames: number }[] = [];
    const last = Math.ceil((duration * CUT_FPS) / 1000);
    let cursor = 0;
    for (const cue of cues) {
        const start = Math.ceil((cue.startMs * CUT_FPS) / 1000);
        if (start >= last) break;
        const end = Math.min(last, Math.ceil((cue.endMs * CUT_FPS) / 1000));
        if (end <= start) continue;
        if (start > cursor) spans.push({ text: "", frames: start - cursor });
        spans.push({ text: cue.text, frames: end - start });
        cursor = end;
    }
    if (cursor < last) spans.push({ text: "", frames: last - cursor });
    return spans;
}
