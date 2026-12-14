import type { CanvasLayer } from "@/pages/shop/shop-workflow-layer";

export type ShopCanvasGeneratedCover = { kind: "image" | "video"; resourceId: string };

/** Prefer generated images; older/imported image nodes can still represent the canvas. */
export function shopCanvasGeneratedCoverCandidates(nodes: unknown): ShopCanvasGeneratedCover[] {
    if (!Array.isArray(nodes)) return [];
    const covers: ShopCanvasGeneratedCover[] = [];
    const seen = new Set<string>();
    const ordered = [...nodes].sort((a, b) => priority(a) - priority(b));
    for (const candidate of ordered) {
        if (!candidate || typeof candidate !== "object") continue;
        const node = candidate as Partial<CanvasLayer>;
        if (typeof node.resourceId !== "string" || !node.resourceId.trim() || seen.has(node.resourceId) || node.videoFailed) continue;
        const kind = node.type === "video" && (node.videoProjectId || node.videoTaskId) ? "video" : ["generation", "image", "result"].includes(node.type || "") ? "image" : null;
        if (!kind) continue;
        covers.push({ kind, resourceId: node.resourceId });
        seen.add(node.resourceId);
    }
    return covers;
}

function priority(node: Partial<CanvasLayer> | null) {
    if (node?.type === "generation" || (node?.type === "image" && node.generationKey)) return 0;
    if (node?.type === "image" || node?.type === "result") return 1;
    return 2;
}

export function selectShopCanvasGeneratedCover(nodes: unknown): ShopCanvasGeneratedCover | null {
    return shopCanvasGeneratedCoverCandidates(nodes)[0] || null;
}

export type ShopCanvasProjectCover = ShopCanvasGeneratedCover | { kind: "custom"; src: string };
