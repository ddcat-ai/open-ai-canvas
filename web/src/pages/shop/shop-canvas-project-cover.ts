import { currentMediaVersion, inferMediaVersionSource } from "@/lib/canvas/canvas-media-versions";
import { resourceIdFromStorageKey } from "@/services/api/resources";
import type { CanvasNodeData } from "@/types/canvas";
import { isGeneratedImageLayer, type CanvasLayer } from "./shop-workflow-layer";

export type ShopCanvasGeneratedCover = { kind: "image" | "video"; resourceId: string };

type CoverCandidate = { kind: "generation" | "image" | "video"; resourceId: string };
const priority = { generation: 0, image: 1, video: 2 };

function orderedCovers(candidates: CoverCandidate[]): ShopCanvasGeneratedCover[] {
    const covers: ShopCanvasGeneratedCover[] = [];
    const seen = new Set<string>();
    candidates.sort((a, b) => priority[a.kind] - priority[b.kind]);
    for (const { kind, resourceId } of candidates) {
        if (seen.has(resourceId)) continue;
        seen.add(resourceId);
        covers.push({ kind: kind === "video" ? "video" : "image", resourceId });
    }
    return covers;
}

export function shopCanvasGeneratedCoverCandidates(nodes: unknown): ShopCanvasGeneratedCover[] {
    if (!Array.isArray(nodes)) return [];
    const candidates: CoverCandidate[] = [];
    for (const value of nodes) {
        if (!value || typeof value !== "object") continue;
        const layer = value as Partial<CanvasLayer>;
        if (typeof layer.resourceId !== "string" || layer.videoFailed) continue;
        const resourceId = layer.resourceId.trim();
        if (!resourceId) continue;
        if (isGeneratedImageLayer(layer)) candidates.push({ kind: "generation", resourceId });
        else if (layer.type === "image" || layer.type === "result") candidates.push({ kind: "image", resourceId });
        else if (layer.type === "video" && (layer.videoProjectId || layer.videoTaskId)) candidates.push({ kind: "video", resourceId });
    }
    return orderedCovers(candidates);
}

export function unifiedCanvasCoverCandidates(nodes: CanvasNodeData[]): ShopCanvasGeneratedCover[] {
    const candidates: CoverCandidate[] = [];
    for (const node of nodes) {
        if (node.type !== "image" && node.type !== "video") continue;
        const { metadata } = node;
        const resourceId = resourceIdFromStorageKey(metadata?.storageKey);
        if (!resourceId || metadata?.status === "error" || metadata?.status === "loading") continue;
        if (metadata?.taskStatus && metadata.taskStatus !== "succeeded") continue;
        if (node.type === "video") {
            if (metadata?.status === "success") candidates.push({ kind: "video", resourceId });
            continue;
        }
        const source = currentMediaVersion(node)?.source ?? inferMediaVersionSource(metadata);
        candidates.push({ kind: source === "generate" ? "generation" : "image", resourceId });
    }
    return orderedCovers(candidates);
}

export function selectShopCanvasGeneratedCover(nodes: unknown): ShopCanvasGeneratedCover | null {
    return shopCanvasGeneratedCoverCandidates(nodes)[0] || null;
}

export type ShopCanvasProjectCover = ShopCanvasGeneratedCover | { kind: "custom"; src: string };
