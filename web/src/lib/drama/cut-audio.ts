import { clipDuration, type CutAsset, type CutClip, type EpisodeCut } from "./episode-cut";

export function needsCutMixdown(cut: EpisodeCut) {
    return Boolean(cut.audioLayers?.length || cut.music?.fadeMs || cut.clips.some((clip) => clip.matchLoudness || clip.softenJoin));
}

export function cutAudioSeam(clips: CutClip[], index: number) {
    const duration = clipDuration(clips[index]);
    const ramp = Math.min(40, Math.floor(duration / 2));
    return { fadeIn: index > 0 && clips[index].softenJoin ? ramp : 0, fadeOut: clips[index + 1]?.softenJoin ? ramp : 0 };
}

export function cutAudioFades(durationMs: number, fadeIn: number, fadeOut: number) {
    const filters: string[] = [];
    if (fadeIn) filters.push(`afade=t=in:d=${fadeIn / 1000}`);
    if (fadeOut) filters.push(`afade=t=out:st=${(durationMs - fadeOut) / 1000}:d=${fadeOut / 1000}`);
    return filters;
}

export function musicFadeLength(fadeMs: number | undefined, durationMs: number) {
    return Math.min(fadeMs ?? 0, Math.max(0, durationMs / 2));
}

export function sourceAudioFilters(clip: CutClip, hasAudio: boolean) {
    const filters = [`atrim=duration=${(clip.outMs - clip.inMs) / 1000}`, "asetpts=PTS-STARTPTS", `atempo=${clip.speed ?? 1}`];
    if (hasAudio && clip.matchLoudness && clip.volume > 0) filters.push("aformat=sample_rates=48000:channel_layouts=stereo", "loudnorm=I=-18:TP=-1.5:LRA=11", "aformat=sample_rates=48000:channel_layouts=stereo");
    return [...filters, `volume=${clip.volume}`, "apad"];
}

export function cutAudioMix(cut: EpisodeCut, durationMs: number) {
    const sources: CutAsset[] = [];
    const filters: string[] = [];
    const voices: string[] = [];
    const mixed = ["[0:a]"];
    let music = "";
    const tracks = [...(cut.music ? [{ ...cut.music, role: "music" as const }] : []), ...(cut.audioLayers ?? [])];
    for (const track of tracks) {
        const length = Math.min(track.asset.durationMs, durationMs - track.startMs);
        if (length <= 0 || track.volume === 0) continue;
        const index = sources.push(track.asset);
        const effects = [`atrim=duration=${length / 1000}`, "asetpts=PTS-STARTPTS", "aformat=sample_rates=48000:channel_layouts=stereo", `volume=${track.volume}`];
        const label = `[track${index}]`;
        if (track.role === "music") {
            const fade = musicFadeLength(track.fadeMs, length);
            effects.push(...cutAudioFades(length, fade, fade));
            music = label;
        } else if (track.role === "voice") voices.push(label);
        else mixed.push(label);
        effects.push(`adelay=${track.startMs}:all=1`);
        filters.push(`[${index}:a:0]${effects.join(",")}${label}`);
    }
    if (music && cut.music?.duckVoice && voices.length) {
        const bus = voices.length > 1 ? `amix=inputs=${voices.length}:duration=longest:normalize=0,` : "";
        filters.push(`${voices.join("")}${bus}apad,atrim=duration=${durationMs / 1000},asplit[voices][key]`, `${music}[key]sidechaincompress=threshold=0.035:ratio=6:attack=25:release=300[ducked]`);
        mixed.push("[voices]", "[ducked]");
    } else {
        mixed.push(...voices);
        if (music) mixed.push(music);
    }
    if (mixed.length > 1) filters.push(`${mixed.join("")}amix=inputs=${mixed.length}:duration=first:normalize=0[out]`);
    return { sources, filters, audio: mixed.length > 1 ? "[out]" : "0:a:0" };
}
