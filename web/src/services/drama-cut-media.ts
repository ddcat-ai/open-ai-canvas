import localforage from "localforage";
import { getResourceAccess, resolveResourceAccessURL } from "@/services/api/resources";
import { getCachedResourceBlob } from "@/services/resource-blob-cache";
import { probeMediaDurationMs } from "@/lib/media-metadata";
import { captureVideoFrames } from "@/lib/canvas/canvas-video-frame";
import { computeWaveformPeaks } from "@/lib/canvas/canvas-audio-waveform";
import type { CutAsset, EpisodeCut } from "@/lib/drama/episode-cut";

const drafts = localforage.createInstance({ name: "yingce", storeName: "episode_cuts" });
const media = localforage.createInstance({ name: "yingce", storeName: "episode_cut_files" });

const pendingWrites = new Map<string, Promise<EpisodeCut>>();
export async function readCutDraft(key: string) {
    await pendingWrites.get(key);
    return drafts.getItem<EpisodeCut>(key);
}
export async function writeCutDraft(key: string, cut: EpisodeCut) {
    const write = (pendingWrites.get(key) ?? Promise.resolve()).then(
        () => drafts.setItem(key, cut),
        () => drafts.setItem(key, cut),
    );
    pendingWrites.set(key, write);
    try {
        await write;
    } finally {
        if (pendingWrites.get(key) === write) pendingWrites.delete(key);
    }
}

export async function importCutFile(file: File, key: string, signal?: AbortSignal, resourceId?: string): Promise<CutAsset> {
    const still = file.type.startsWith("image/");
    const durationMs = still ? 60_000 : await probeMediaDurationMs(file, signal);
    signal?.throwIfAborted();
    if (!durationMs) throw new Error(`无法读取「${file.name}」的时长`);
    // 同一画布重开后再次引用不可变资源，复用本机副本的位置，避免每次再存一份大文件。
    const id = resourceId ? `resource-${encodeURIComponent(resourceId)}` : crypto.randomUUID();
    await media.setItem(`${key}:${id}`, file);
    // 静帧默认占 3 秒，留出可拖长的范围，不在导入时预先编码整段视频。
    if (still) return { id, origin: "file", name: file.name, durationMs, contentDurationMs: 3000, still: true };
    return { id, origin: "file", name: file.name, durationMs };
}

export async function cutAssetBlob(asset: Pick<CutAsset, "origin" | "id" | "name">, key: string) {
    const blob = asset.origin === "file" ? await media.getItem<Blob>(`${key}:${asset.id}`) : await getCachedResourceBlob(`resource:${asset.id}`);
    if (!blob) throw new Error(`无法读取素材「${asset.name}」`);
    return blob;
}

const thumbnailJobs = new Map<string, Promise<{ timeMs: number; blob: Blob }[]>>();
const waveformJobs = new Map<string, Promise<number[]>>();
export function cutWaveform(asset: CutAsset, key: string) {
    const cacheKey = `${key}:${asset.origin}:${asset.id}:waveform`;
    const pending = waveformJobs.get(cacheKey);
    if (pending) return pending;
    const job = (async () => {
        const cached = await media.getItem<number[]>(cacheKey);
        if (cached) return cached;
        const blob = await cutAssetBlob(asset, key);
        const decoder = new OfflineAudioContext(1, 1, 12000);
        const audio = await decoder.decodeAudioData(await blob.arrayBuffer());
        const peaks = computeWaveformPeaks(audio, 256);
        await media.setItem(cacheKey, peaks);
        return peaks;
    })().finally(() => waveformJobs.delete(cacheKey));
    waveformJobs.set(cacheKey, job);
    return job;
}
export function cutLocalThumbnails(asset: CutAsset, key: string) {
    const cacheKey = `${key}:${asset.id}:thumbnails`;
    const pending = thumbnailJobs.get(cacheKey);
    if (pending) return pending;
    const job = (async () => {
        const cached = await media.getItem<{ timeMs: number; blob: Blob }[]>(cacheKey);
        if (cached) return cached;
        const source = await cutAssetBlob(asset, key);
        if (asset.still) return [{ timeMs: 0, blob: source }];
        const { frames } = await captureVideoFrames(
            source,
            [0, 0.25, 0.5, 0.75].map((part) => part * asset.durationMs),
            144,
        );
        const result = frames.map(({ timeMs, blob }) => ({ timeMs, blob }));
        await media.setItem(cacheKey, result);
        return result;
    })().finally(() => thumbnailJobs.delete(cacheKey));
    thumbnailJobs.set(cacheKey, job);
    return job;
}

export async function cutAssetUrl(asset: Pick<CutAsset, "origin" | "id" | "name">, key: string) {
    if (asset.origin === "episode") {
        const access = await getResourceAccess(`resource:${asset.id}`, "display", "original");
        return { url: resolveResourceAccessURL(access.url), release: () => {} };
    }
    const blob = await media.getItem<Blob>(`${key}:${asset.id}`);
    if (!blob) throw new Error(`本机缺少素材「${asset.name}」`);
    const url = URL.createObjectURL(blob);
    return { url, release: () => URL.revokeObjectURL(url) };
}

export function downloadCutFile(blob: Blob, name: string) {
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = name;
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 5_000);
}
