import { Zip, ZipPassThrough } from "fflate";
import { CUT_FPS, cutFadeGain, cutFadeWindow, cutFramingAt, cutLayout, cutMotionPoints, cutTransform, overlayPosition, type CutAsset, type CutClip, type EpisodeCut } from "@/lib/drama/episode-cut";
import { cutAssetBlob } from "./drama-cut-media";
import type { CutRenderProgress } from "./drama-cut-render";
import { cutCaptionTrack } from "@/lib/drama/cut-captions";
import { needsCutMixdown } from "@/lib/drama/cut-audio";

function timelineFades(clip: CutClip) {
    const window = cutFadeWindow(clip);
    const { duration, fadeIn, fadeOut, inStart, outEnd } = window;
    if (!fadeIn && !fadeOut) return { keys: [], volume: clip.volume, fadeIn: 0, fadeOut: 0, partial: false };
    const edges = new Set([0, duration]);
    for (const edge of [inStart, inStart + fadeIn, outEnd - fadeOut, outEnd]) if (edge > 0 && edge < duration) edges.add(edge);
    const overlapStart = Math.max(0, inStart, outEnd - fadeOut);
    const overlapEnd = Math.min(duration, inStart + fadeIn, outEnd);
    for (let frame = Math.ceil((overlapStart * CUT_FPS) / 1000); (frame * 1000) / CUT_FPS < overlapEnd; frame++) edges.add((frame * 1000) / CUT_FPS);
    const keys = [...edges].sort((left, right) => left - right).map((offset) => ({ time: offset / 1000, opacity: cutFadeGain(window, offset) }));
    const peak = keys.reduce((highest, key) => Math.max(highest, key.opacity), 0);
    if (!peak) return { keys, volume: 0, fadeIn: 0, fadeOut: 0, partial: false };
    const firstPeak = keys.find((key) => key.opacity === peak)!;
    const lastPeak = keys.findLast((key) => key.opacity === peak)!;
    const entering = firstPeak.time * (1 - keys[0].opacity / peak);
    const leaving = (duration / 1000 - lastPeak.time) * (1 - keys[keys.length - 1].opacity / peak);
    const partial = keys.some(({ time, opacity }) => {
        const reproduced = peak * Math.min(1, entering ? time / entering : 1, leaving ? (duration / 1000 - time) / leaving : 1);
        return Math.abs(reproduced - opacity) > 1e-6;
    });
    return { keys, volume: clip.volume * peak, fadeIn: entering, fadeOut: leaving, partial };
}

export function hasPartialAudioFade(cut: EpisodeCut) {
    return cut.clips.some((clip) => clip.volume > 0 && timelineFades(clip).partial);
}

export async function createTimelineStudioProject(cut: EpisodeCut, key: string, ratioId: string, signal: AbortSignal, progress: (state: CutRenderProgress) => void) {
    const mixed = needsCutMixdown(cut) ? (await (await import("./drama-cut-render")).renderEpisodeCut(cut, key, ratioId, signal, progress, true)).blob : null;
    const chunks: Blob[] = [];
    const zip = new Zip((error, bytes) => {
        if (error) throw error;
        chunks.push(new Blob([bytes as BlobPart]));
    });
    async function pack(asset: Pick<CutAsset, "name" | "origin" | "id">, folder: string, index: number, rendered?: Blob) {
        progress({ kind: "indeterminate", label: `正在打包「${asset.name}」` });
        const blob = rendered ?? (await cutAssetBlob(asset, key));
        const extension = blob.type.split("/")[1]?.split(";")[0] || "bin";
        const path = `media/${folder}/${index}.${extension.replace(/[^a-z0-9]/gi, "")}`;
        const entry = new ZipPassThrough(path);
        zip.add(entry);
        for (let offset = 0; offset < blob.size; offset += 1024 * 1024) {
            signal.throwIfAborted();
            entry.push(new Uint8Array(await blob.slice(offset, offset + 1024 * 1024).arrayBuffer()));
        }
        entry.push(new Uint8Array(), true);
        return { id: `${folder}-${index}`, path, name: asset.name, type: blob.type, size: blob.size };
    }
    try {
        const assets = new Map(cut.clips.map(({ asset }) => [`${asset.origin}:${asset.id}`, asset]));
        const layout = cutLayout(cut.clips);
        const length = (layout.at(-1)?.end ?? 0) / 1000;
        const overlay = cut.overlay && cut.overlay.startMs < length * 1000 ? cut.overlay : null;
        if (overlay) assets.set(`${overlay.asset.origin}:${overlay.asset.id}`, overlay.asset);
        const visuals = [];
        const ids = new Map<string, string>();
        for (const [assetKey, asset] of assets) {
            const media = await pack(asset, "visuals", visuals.length + 1);
            visuals.push(media);
            ids.set(assetKey, media.id);
        }
        const visualSegments = layout.map(({ clip, start, end }) => {
            const duration = (end - start) / 1000;
            const fades = timelineFades(clip);
            const base = cutTransform(cutFramingAt(clip, clip.inMs));
            const keys = new Map<number, { time: number; scale?: number; x?: number; y?: number; opacity?: number }>();
            for (const { offsetMs, ...transform } of clip.framingKeys?.length ? cutMotionPoints(clip) : []) {
                const time = Math.min(duration, Math.round(offsetMs) / 1000);
                keys.set(time, { time, ...transform });
            }
            for (const { time, opacity } of fades.keys) keys.set(time, { ...keys.get(time), time, opacity });
            return {
                id: clip.id,
                assetId: ids.get(`${clip.asset.origin}:${clip.asset.id}`),
                name: clip.asset.name,
                type: clip.asset.still ? "image" : "video",
                duration,
                sourceStart: clip.inMs / 1000,
                sourceDuration: (clip.outMs - clip.inMs) / 1000,
                originalDuration: clip.asset.durationMs / 1000,
                volume: mixed ? 0 : fades.volume,
                playbackRate: clip.speed ?? 1,
                baseTransform: { ...base, rotation: 0, opacity: fades.keys[0]?.opacity ?? 1 },
                fadeIn: fades.fadeIn,
                fadeOut: fades.fadeOut,
                keyframes: [...keys.values()].sort((left, right) => left.time - right.time),
                audioSeparated: false,
            };
        });
        const captionSegments = cutCaptionTrack(cut)
            .filter((cue) => cue.startMs < length * 1000)
            .map(({ id, text, startMs, endMs }) => ({ id, text, start: startMs / 1000, end: Math.min(length, endMs / 1000) }));
        const music = mixed ? await pack({ id: "mix", origin: "file", name: "成片混音.m4a" }, "music", 1, mixed) : cut.music && (await pack(cut.music.asset, "music", 1));
        const inset = overlay && overlayPosition(overlay);
        const overlayDuration = overlay ? Math.min(overlay.durationMs / 1000, length - overlay.startMs / 1000) : 0;
        const musicStart = mixed ? 0 : (cut.music?.startMs ?? 0) / 1000;
        const musicDuration = mixed ? length : Math.min((cut.music?.asset.durationMs ?? 0) / 1000, Math.max(0, length - musicStart));
        const musicVolume = mixed ? 1 : (cut.music?.volume ?? 1);
        const project = {
            script: "",
            ratioId,
            fitMode: "contain",
            visualSegments,
            visualOverlaySegments:
                overlay && inset
                    ? [
                          {
                              id: "overlay-1",
                              assetId: ids.get(`${overlay.asset.origin}:${overlay.asset.id}`),
                              type: overlay.asset.still ? "image" : "video",
                              name: overlay.asset.name,
                              start: overlay.startMs / 1000,
                              duration: overlayDuration,
                              sourceStart: 0,
                              sourceDuration: overlayDuration,
                              originalDuration: overlay.asset.durationMs / 1000,
                              volume: 0,
                              muted: true,
                              lane: 0,
                              layer: 1,
                              playbackRate: 1,
                              baseTransform: { x: (inset.x + overlay.scale / 2 - 0.5) * 100, y: (inset.y + overlay.scale / 2 - 0.5) * 100, scale: overlay.scale, rotation: 0, opacity: 1 },
                          },
                      ]
                    : [],
            captionSegments,
            audioSegments: [],
            musicSegments: music && musicDuration ? [{ id: music.id, start: musicStart, duration: musicDuration, sourceStart: 0, sourceDuration: musicDuration, volume: musicVolume }] : [],
            musicStart,
            musicDuration,
            musicVolume,
            volume: 1,
            speed: 1,
        };
        const metadata = new ZipPassThrough("project.json");
        zip.add(metadata);
        signal.throwIfAborted();
        metadata.push(new TextEncoder().encode(JSON.stringify({ format: "timeline-studio-archive", version: 3, exportedAt: new Date().toISOString(), project, media: { visuals, music, audioSegments: [], sourceAudio: null, audio: null } })), true);
        zip.end();
        return new Blob(chunks, { type: "application/zip" });
    } finally {
        zip.terminate();
    }
}
