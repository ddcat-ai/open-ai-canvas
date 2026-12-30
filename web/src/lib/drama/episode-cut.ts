export type CutAsset = { id: string; origin: "episode" | "file"; name: string; durationMs: number; contentDurationMs?: number; segmentIndex?: number; posterId?: string; still?: boolean };
export type CutFraming = { scale: number; panX: number; panY: number };
export type CutFramingKey = { sourceMs: number; framing: CutFraming };
export type CutClip = {
    id: string;
    asset: CutAsset;
    inMs: number;
    outMs: number;
    volume: number;
    caption: string;
    speed?: number;
    framing?: CutFraming;
    framingKeys?: CutFramingKey[];
    fadeInMs?: number;
    fadeOutMs?: number;
    fadeInAnchorMs?: number;
    fadeOutAnchorMs?: number;
    matchLoudness?: boolean;
    softenJoin?: boolean;
};
export type CutMusic = { asset: CutAsset; startMs: number; volume: number; fadeMs?: number; duckVoice?: boolean };
export type CutAudioLayer = { id: string; role: "voice" | "ambience"; asset: CutAsset; startMs: number; volume: number };
export type CutCue = { id: string; startMs: number; endMs: number; text: string };
export type CutOverlay = { asset: CutAsset; startMs: number; durationMs: number; corner: "tl" | "tr" | "bl" | "br"; scale: number };
export type CutCaptionStyle = "classic" | "drama_gold" | "cinema_bar" | "minimal_white";
export type EpisodeCut = { clips: CutClip[]; music: CutMusic | null; audioLayers?: CutAudioLayer[]; overlay?: CutOverlay | null; captions?: CutCue[]; captionStyle?: CutCaptionStyle };
export type CutEdit =
    | { type: "append"; clip: CutClip }
    | { type: "insert"; clip: CutClip; atMs: number; rightId: string }
    | { type: "remove"; id: string }
    | { type: "move"; id: string; to: number }
    | { type: "split"; id: string; offsetMs: number; newId: string }
    | { type: "splitEqual"; id: string; newIds: string[] }
    | { type: "trim"; id: string; inMs: number; outMs: number }
    | { type: "speed"; id: string; speed: number }
    | { type: "framing"; id: string; framing: CutFraming }
    | { type: "framingKey"; id: string; sourceMs: number; framing: CutFraming | null }
    | { type: "fade"; id: string; edge: "fadeInMs" | "fadeOutMs"; ms: number }
    | { type: "duplicate"; id: string; newId: string }
    | { type: "caption"; id: string; text: string }
    | { type: "captions"; cues: CutCue[] }
    | { type: "captionStyle"; style: CutCaptionStyle }
    | { type: "polishDrama" }
    | { type: "volume"; id: string; value: number }
    | { type: "music"; music: CutMusic | null }
    | { type: "sourceAudio"; id: string; field: "matchLoudness" | "softenJoin"; enabled: boolean }
    | { type: "audioLayer"; layer: CutAudioLayer }
    | { type: "removeAudioLayer"; id: string }
    | { type: "overlay"; overlay: CutOverlay | null };

export const MIN_CUT_MS = 100;
export function formatClock(ms: number) {
    const seconds = Math.max(0, Math.round(ms / 100) / 10);
    return `${Math.floor(seconds / 60)}:${(seconds % 60).toFixed(1).padStart(4, "0")}`;
}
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

export function clipOffsetAt(clip: CutClip, sourceMs: number) {
    const speed = clip.speed ?? 1;
    return Math.round(sourceMs / speed) - Math.round(clip.inMs / speed);
}

export function clipDuration(clip: CutClip) {
    return clipOffsetAt(clip, clip.outMs);
}

export function sourceAt(clip: CutClip, offsetMs: number) {
    if (offsetMs <= 0) return clip.inMs;
    if (offsetMs >= clipDuration(clip)) return clip.outMs;
    const speed = clip.speed ?? 1;
    const sourceMs = Math.round((Math.round(clip.inMs / speed) + offsetMs) * speed);
    return Math.max(clip.inMs, Math.min(clip.outMs, sourceMs));
}

export function canSplitClip(clip: CutClip, offsetMs: number) {
    const point = sourceAt(clip, offsetMs);
    return point - clip.inMs >= MIN_CUT_MS && clip.outMs - point >= MIN_CUT_MS;
}

export function maxEqualCutParts(clip: CutClip) {
    return Math.floor((clip.outMs - clip.inMs) / MIN_CUT_MS);
}

export function cutFadeWindow(clip: CutClip) {
    const duration = clipDuration(clip);
    const max = Math.floor(duration / 2);
    return {
        duration,
        inStart: clipOffsetAt(clip, clip.fadeInAnchorMs ?? clip.inMs),
        outEnd: clipOffsetAt(clip, clip.fadeOutAnchorMs ?? clip.outMs),
        fadeIn: clip.fadeInAnchorMs === undefined ? Math.min(clip.fadeInMs ?? 0, max) : (clip.fadeInMs ?? 0),
        fadeOut: clip.fadeOutAnchorMs === undefined ? Math.min(clip.fadeOutMs ?? 0, max) : (clip.fadeOutMs ?? 0),
    };
}

export function cutFadeGain(window: ReturnType<typeof cutFadeWindow>, offset: number) {
    const { inStart, outEnd, fadeIn, fadeOut } = window;
    const rising = fadeIn ? Math.max(0, Math.min(1, (offset - inStart) / fadeIn)) : 1;
    const falling = fadeOut ? Math.max(0, Math.min(1, (outEnd - offset) / fadeOut)) : 1;
    return rising * falling;
}

export function cutFades(clip: CutClip) {
    const { duration, inStart, outEnd, fadeIn, fadeOut } = cutFadeWindow(clip);
    return {
        fadeIn: Math.max(0, Math.min(duration, inStart + fadeIn) - Math.max(0, inStart)),
        fadeOut: Math.max(0, Math.min(duration, outEnd) - Math.max(0, outEnd - fadeOut)),
    };
}

export function overlayPosition(overlay: CutOverlay) {
    const right = overlay.corner.endsWith("r");
    const bottom = overlay.corner.startsWith("b");
    return { x: right ? 0.96 - overlay.scale : 0.04, y: bottom ? 0.96 - overlay.scale : 0.04 };
}

export function initialCutOutMs(durationMs: number, contentDurationMs = 0) {
    return contentDurationMs > 0 ? Math.min(durationMs, contentDurationMs) : durationMs;
}

export function wholeClip(asset: CutAsset, id: string): CutClip {
    return { id, asset, inMs: 0, outMs: initialCutOutMs(asset.durationMs, asset.contentDurationMs), volume: asset.still ? 0 : 1, caption: "" };
}

export function cutLayout(clips: CutClip[]) {
    let cursor = 0;
    return clips.map((clip) => {
        const start = cursor;
        cursor += clipDuration(clip);
        return { clip, start, end: cursor };
    });
}

export function cutInsertionTime(row: ReturnType<typeof cutLayout>[number], position: number) {
    const offset = position - row.start;
    if (canSplitClip(row.clip, offset)) return row.start + clipOffsetAt(row.clip, sourceAt(row.clip, offset));
    return position - row.start < row.end - position ? row.start : row.end;
}

function insertCutClip(project: EpisodeCut, edit: Extract<CutEdit, { type: "insert" }>): EpisodeCut {
    const { clip, atMs, rightId } = edit;
    const duration = clipDuration(clip);
    const layout = cutLayout(project.clips);
    if (!Number.isSafeInteger(atMs) || atMs < 0 || atMs > (layout.at(-1)?.end ?? 0) || duration <= 0) return project;
    let clips = project.clips;
    let index = layout.findIndex(({ end }) => end > atMs);
    if (index === -1) index = clips.length;
    const row = layout[index];
    if (row && atMs > row.start) {
        const divided = applyCutEdit(project, { type: "split", id: row.clip.id, offsetMs: atMs - row.start, newId: rightId });
        if (divided === project) return project;
        clips = divided.clips;
        index++;
    }
    const shiftStart = <T extends { startMs: number }>(item: T): T => (item.startMs < atMs ? item : { ...item, startMs: item.startMs + duration });
    const captions = project.captions?.flatMap((cue) => {
        if (cue.endMs <= atMs) return [cue];
        if (cue.startMs >= atMs) return [{ ...cue, startMs: cue.startMs + duration, endMs: cue.endMs + duration }];
        return [
            { ...cue, endMs: atMs },
            { ...cue, id: `${cue.id}-${clip.id}`, startMs: atMs + duration, endMs: cue.endMs + duration },
        ].filter(({ startMs, endMs }) => Math.ceil((startMs * CUT_FPS) / 1000) < Math.ceil((endMs * CUT_FPS) / 1000));
    });
    return {
        ...project,
        clips: [...clips.slice(0, index), clip, ...clips.slice(index)],
        captions,
        music: project.music && shiftStart(project.music),
        audioLayers: project.audioLayers?.map(shiftStart),
        overlay: project.overlay && shiftStart(project.overlay),
    };
}

export function applyCutEdit(project: EpisodeCut, edit: CutEdit): EpisodeCut {
    if (edit.type === "insert") return insertCutClip(project, edit);
    if (edit.type === "captions") return { ...project, captions: edit.cues };
    if (edit.type === "captionStyle") return project.captionStyle === edit.style ? project : { ...project, captionStyle: edit.style };
    if (edit.type === "polishDrama") {
        // 一键短剧成片精修：统一各段响度 + 柔化段间音频接点 + 自动裁掉尾帧续接余量消除停顿感。
        const polished = project.clips.map((clip, idx) => {
            const targetOut = initialCutOutMs(clip.asset.durationMs, clip.asset.contentDurationMs);
            const nextOut = targetOut - clip.inMs >= MIN_CUT_MS && clip.outMs > targetOut ? targetOut : clip.outMs;
            return {
                ...clip,
                outMs: nextOut,
                matchLoudness: clip.volume > 0 ? true : clip.matchLoudness,
                softenJoin: idx > 0 ? true : clip.softenJoin,
            };
        });
        return { ...project, clips: polished };
    }
    if (edit.type === "music") return { ...project, music: edit.music };
    if (edit.type === "audioLayer") {
        const layer = edit.layer;
        if (!Number.isSafeInteger(layer.startMs) || layer.startMs < 0 || !Number.isFinite(layer.volume) || layer.volume < 0 || layer.volume > 1) return project;
        const layers = project.audioLayers ?? [];
        return { ...project, audioLayers: layers.some(({ id }) => id === layer.id) ? layers.map((item) => (item.id === layer.id ? layer : item)) : [...layers, layer] };
    }
    if (edit.type === "removeAudioLayer") return { ...project, audioLayers: project.audioLayers?.filter(({ id }) => id !== edit.id) };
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
        case "split":
        case "splitEqual": {
            const newIds = edit.type === "split" ? [edit.newId] : edit.newIds;
            const count = newIds.length + 1;
            if (count < 2 || count > maxEqualCutParts(clip) || (edit.type === "split" && !canSplitClip(clip, edit.offsetMs))) return project;
            const ids = new Set([...clips.map((item) => item.id), ...newIds]);
            if (ids.size !== clips.length + newIds.length || newIds.includes("")) return project;
            const points = edit.type === "split" ? [sourceAt(clip, edit.offsetMs)] : newIds.map((_, part) => clip.inMs + Math.round(((part + 1) * (clip.outMs - clip.inMs)) / count));
            const edges = [clip.inMs, ...points, clip.outMs];
            const { inStart, outEnd, fadeIn, fadeOut } = cutFadeWindow(clip);
            const parts = [clip.id, ...newIds].map((id, part) => {
                const inMs = edges[part];
                const outMs = edges[part + 1];
                const keepIn = fadeIn > 0 && clipOffsetAt(clip, inMs) < inStart + fadeIn;
                const keepOut = fadeOut > 0 && clipOffsetAt(clip, outMs) > outEnd - fadeOut;
                return {
                    ...clip,
                    id,
                    inMs,
                    outMs,
                    softenJoin: part === 0 && clip.softenJoin,
                    fadeInMs: keepIn ? fadeIn : 0,
                    fadeInAnchorMs: keepIn ? (clip.fadeInAnchorMs ?? clip.inMs) : undefined,
                    fadeOutMs: keepOut ? fadeOut : 0,
                    fadeOutAnchorMs: keepOut ? (clip.fadeOutAnchorMs ?? clip.outMs) : undefined,
                };
            });
            return { ...project, clips: [...clips.slice(0, index), ...parts, ...clips.slice(index + 1)] };
        }
        case "speed":
            if (!CUT_SPEEDS.includes(edit.speed) || (clip.speed ?? 1) === edit.speed) return project;
            clips[index] = { ...clip, speed: edit.speed };
            break;
        case "sourceAudio":
            clips[index] = { ...clip, [edit.field]: edit.enabled };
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
        case "fade": {
            const entering = edit.edge === "fadeInMs";
            const existing = cutFades(clip);
            if (!Number.isFinite(edit.ms) || edit.ms < 0 || edit.ms > Math.max(clipDuration(clip) / 2, entering ? existing.fadeIn : existing.fadeOut)) return project;
            clips[index] = { ...clip, [edit.edge]: edit.ms, [entering ? "fadeInAnchorMs" : "fadeOutAnchorMs"]: edit.ms > clipDuration(clip) / 2 ? (entering ? clip.inMs : clip.outMs) : undefined };
            break;
        }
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
