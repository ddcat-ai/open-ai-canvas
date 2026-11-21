export type CutAsset = { id: string; origin: "episode" | "file"; name: string; durationMs: number; segmentIndex?: number; posterId?: string };
export type CutFraming = { scale: number; panX: number; panY: number };
export type CutFramingKey = { sourceMs: number; framing: CutFraming };
export type CutClip = { id: string; asset: CutAsset; inMs: number; outMs: number; volume: number; caption: string; speed?: number; framing?: CutFraming; framingKeys?: CutFramingKey[]; fadeInMs?: number; fadeOutMs?: number };
export type CutMusic = { asset: CutAsset; startMs: number; volume: number };
export type CutCue = { id: string; startMs: number; endMs: number; text: string };
export type CutOverlay = { asset: CutAsset; startMs: number; durationMs: number; corner: "tl" | "tr" | "bl" | "br"; scale: number };
export type EpisodeCut = { clips: CutClip[]; music: CutMusic | null; overlay?: CutOverlay | null; captions?: CutCue[] };
export type CutEdit =
    | { type: "append"; clip: CutClip }
    | { type: "remove"; id: string }
    | { type: "move"; id: string; to: number }
    | { type: "split"; id: string; offsetMs: number; newId: string }
    | { type: "trim"; id: string; inMs: number; outMs: number }
    | { type: "speed"; id: string; speed: number }
    | { type: "framing"; id: string; framing: CutFraming }
    | { type: "framingKey"; id: string; sourceMs: number; framing: CutFraming | null }
    | { type: "fade"; id: string; edge: "fadeInMs" | "fadeOutMs"; ms: number }
    | { type: "duplicate"; id: string; newId: string }
    | { type: "caption"; id: string; text: string }
    | { type: "captions"; cues: CutCue[] }
    | { type: "volume"; id: string; value: number }
    | { type: "music"; music: CutMusic | null }
    | { type: "overlay"; overlay: CutOverlay | null };

export const MIN_CUT_MS = 100;
export const CUT_FPS = 30;
export const CUT_SPEEDS = [0.5, 0.75, 1, 1.25, 1.5, 2];
export const ORIGINAL_FRAMING: CutFraming = { scale: 1, panX: 0, panY: 0 };

export function cutTimecode(ms: number) {
    const frames = Math.round((ms * CUT_FPS) / 1000);
    const seconds = Math.floor(frames / CUT_FPS);
    return [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60, frames % CUT_FPS].map((part) => String(part).padStart(2, "0")).join(":");
}

function validFraming({ scale, panX, panY }: CutFraming) {
    return [scale, panX, panY].every(Number.isFinite) && scale >= 1 && scale <= 2 && Math.abs(panX) <= 1 && Math.abs(panY) <= 1;
}

export function cutTransform({ scale, panX, panY }: CutFraming) {
    return { scale, x: -50 * (scale - 1) * panX, y: -50 * (scale - 1) * panY };
}

export function cutFramingAt(clip: CutClip, sourceMs: number): CutFraming {
    const keys = clip.framingKeys;
    if (!keys?.length) return clip.framing ?? ORIGINAL_FRAMING;
    const next = keys.findIndex((key) => key.sourceMs >= sourceMs);
    if (next < 0) return keys[keys.length - 1].framing;
    const right = keys[next];
    if (!next || right.sourceMs === sourceMs) return right.framing;
    const left = keys[next - 1];
    const amount = (sourceMs - left.sourceMs) / (right.sourceMs - left.sourceMs);
    const lerp = (from: number, to: number) => from + (to - from) * amount;
    const from = cutTransform(left.framing);
    const to = cutTransform(right.framing);
    const scale = lerp(from.scale, to.scale);
    const pan = (start: number, end: number) => (scale === 1 ? 0 : Math.max(-1, Math.min(1, lerp(start, end) / (-50 * (scale - 1)))));
    return { scale, panX: pan(from.x, to.x), panY: pan(from.y, to.y) };
}

export function cutMotionPoints(clip: CutClip) {
    return [
        { offsetMs: 0, ...cutTransform(cutFramingAt(clip, clip.inMs)) },
        ...(clip.framingKeys ?? []).filter(({ sourceMs }) => sourceMs > clip.inMs && sourceMs < clip.outMs).map(({ sourceMs, framing }) => ({ offsetMs: (sourceMs - clip.inMs) / (clip.speed ?? 1), ...cutTransform(framing) })),
        { offsetMs: (clip.outMs - clip.inMs) / (clip.speed ?? 1), ...cutTransform(cutFramingAt(clip, clip.outMs)) },
    ];
}

export function cutFramingKeyNear(clip: CutClip, sourceMs: number) {
    const halfFrame = (500 * (clip.speed ?? 1)) / CUT_FPS;
    return clip.framingKeys?.find((key) => key.sourceMs >= clip.inMs && key.sourceMs <= clip.outMs && Math.abs(key.sourceMs - sourceMs) <= halfFrame);
}

export function clipDuration(clip: CutClip) {
    return Math.round((clip.outMs - clip.inMs) / (clip.speed ?? 1));
}

export function sourceAt(clip: CutClip, offsetMs: number) {
    return Math.max(clip.inMs, Math.min(clip.outMs, clip.inMs + Math.round(offsetMs * (clip.speed ?? 1))));
}

export function cutFades(clip: CutClip) {
    const max = Math.floor(clipDuration(clip) / 2);
    return { fadeIn: Math.min(clip.fadeInMs ?? 0, max), fadeOut: Math.min(clip.fadeOutMs ?? 0, max) };
}

export function overlayPosition(overlay: CutOverlay) {
    const right = overlay.corner.endsWith("r");
    const bottom = overlay.corner.startsWith("b");
    return { x: right ? 0.96 - overlay.scale : 0.04, y: bottom ? 0.96 - overlay.scale : 0.04 };
}

export function wholeClip(asset: CutAsset, id: string): CutClip {
    return { id, asset, inMs: 0, outMs: asset.durationMs, volume: 1, caption: "" };
}

export function cutLayout(clips: CutClip[]) {
    let cursor = 0;
    return clips.map((clip) => {
        const start = cursor;
        cursor += clipDuration(clip);
        return { clip, start, end: cursor };
    });
}

export function applyCutEdit(project: EpisodeCut, edit: CutEdit): EpisodeCut {
    if (edit.type === "captions") return { ...project, captions: edit.cues };
    if (edit.type === "music") return { ...project, music: edit.music };
    if (edit.type === "overlay") {
        const overlay = edit.overlay;
        if (overlay && (!Number.isFinite(overlay.startMs) || overlay.startMs < 0 || !Number.isFinite(overlay.durationMs) || overlay.durationMs <= 0 || overlay.durationMs > overlay.asset.durationMs || ![0.25, 0.35, 0.5].includes(overlay.scale)))
            return project;
        return { ...project, overlay };
    }
    if (edit.type === "append") return { ...project, clips: [...project.clips, edit.clip] };
    const clips = [...project.clips];
    const index = clips.findIndex((item) => item.id === edit.id);
    if (index < 0) return project;
    const clip = clips[index];
    switch (edit.type) {
        case "remove":
            clips.splice(index, 1);
            break;
        case "move":
            if (edit.to < 0 || edit.to >= clips.length || edit.to === index) return project;
            clips.splice(index, 1);
            clips.splice(edit.to, 0, clip);
            break;
        case "split": {
            const point = sourceAt(clip, edit.offsetMs);
            if (point - clip.inMs < MIN_CUT_MS || clip.outMs - point < MIN_CUT_MS) return project;
            clips.splice(index, 1, { ...clip, outMs: point, fadeOutMs: 0 }, { ...clip, id: edit.newId, inMs: point, fadeInMs: 0 });
            break;
        }
        case "speed":
            if (!CUT_SPEEDS.includes(edit.speed) || (clip.speed ?? 1) === edit.speed) return project;
            clips[index] = { ...clip, speed: edit.speed };
            break;
        case "framing": {
            if (!validFraming(edit.framing)) return project;
            clips[index] = { ...clip, framing: edit.framing };
            break;
        }
        case "framingKey": {
            if (!Number.isInteger(edit.sourceMs) || edit.sourceMs < clip.inMs || edit.sourceMs > clip.outMs || (edit.framing && !validFraming(edit.framing))) return project;
            const match = cutFramingKeyNear(clip, edit.sourceMs);
            if (!edit.framing && !match) return project;
            const keys = (clip.framingKeys ?? []).filter((key) => key !== match);
            if (edit.framing) {
                keys.push({ sourceMs: match?.sourceMs ?? edit.sourceMs, framing: edit.framing });
                keys.sort((left, right) => left.sourceMs - right.sourceMs);
            }
            clips[index] = { ...clip, framingKeys: keys, framing: keys.length ? clip.framing : match?.framing };
            break;
        }
        case "duplicate":
            clips.splice(index + 1, 0, { ...clip, id: edit.newId });
            break;
        case "fade":
            if (!Number.isFinite(edit.ms) || edit.ms < 0 || edit.ms > clipDuration(clip) / 2) return project;
            clips[index] = { ...clip, [edit.edge]: edit.ms };
            break;
        case "trim":
            if (!Number.isFinite(edit.inMs) || !Number.isFinite(edit.outMs) || edit.inMs < 0 || edit.outMs > clip.asset.durationMs || edit.outMs - edit.inMs < MIN_CUT_MS || (edit.inMs === clip.inMs && edit.outMs === clip.outMs)) return project;
            clips[index] = { ...clip, inMs: edit.inMs, outMs: edit.outMs };
            break;
        case "volume":
            if (!Number.isFinite(edit.value) || edit.value < 0 || edit.value > 1 || edit.value === clip.volume) return project;
            clips[index] = { ...clip, volume: edit.value };
            break;
        case "caption":
            if (edit.text === clip.caption) return project;
            clips[index] = { ...clip, caption: edit.text };
            break;
    }
    return { ...project, clips };
}

export function cutFrameSize(ratio: string) {
    const [wide, tall] = ratio.split(":").map(Number);
    if (!(wide > 0 && tall > 0)) throw new Error("无法识别本集画幅");
    return { width: 2 * Math.round((540 * wide) / Math.min(wide, tall)), height: 2 * Math.round((540 * tall) / Math.min(wide, tall)) };
}
