import { http } from "./request";
import type { VideoReplicationRegion } from "./video-replication";

export type TargetPrompt = { frameMs: number; point?: { x: number; y: number }; box?: VideoReplicationRegion };
export type TargetFrame = { frameMs: number; polygons: number[][][]; box?: VideoReplicationRegion };
export type TargetTracking = {
    id: string;
    resourceId: string;
    kind: "product" | "person";
    status: "running" | "succeeded" | "failed";
    progress: number;
    phase?: string;
    processedFrames?: number;
    totalFrames?: number;
    error?: string;
    previewResourceId?: string;
    fps: number;
    startMs: number;
    endMs: number;
    prompts: TargetPrompt[];
    frames?: TargetFrame[];
};

export const startTargetTracking = (input: { resourceId: string; kind: "product" | "person"; startMs: number; endMs: number; prompts: TargetPrompt[] }, signal?: AbortSignal) =>
    http.post<TargetTracking>("/video-replication/target-tracking", input, { signal });
export const getTargetTracking = (id: string, signal?: AbortSignal) => http.get<TargetTracking>(`/video-replication/target-tracking/${encodeURIComponent(id)}`, { signal });

/** Only display a mask from the actual decoded frame; never stretch it across a tracking gap. */
export function targetFrameAt(track: TargetTracking | null, timeMs: number): TargetFrame | undefined {
    if (!track || track.status === "failed" || !track.frames?.length || !track.fps || timeMs < track.startMs || timeMs >= track.endMs) return undefined;
    let low = 0,
        high = track.frames.length - 1;
    while (low <= high) {
        const mid = (low + high) >>> 1;
        if (track.frames[mid].frameMs <= timeMs) low = mid + 1;
        else high = mid - 1;
    }
    const frame = track.frames[high];
    return frame && timeMs - frame.frameMs < 1000 / track.fps + 1 ? frame : undefined;
}
