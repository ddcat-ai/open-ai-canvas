import type { WorkbenchVideoNodeDraft } from "@/pages/workbench/workbench-video-node";

export type CanvasLayer = {
    id: string;
    type: "text" | "image" | "video" | "audio" | "result" | "generation" | "draft";
    x: number;
    y: number;
    width?: number;
    height?: number;
    text?: string;
    resourceId?: string;
    /** Public example artwork, never submitted as a user's generation reference. */
    sampleUrl?: string;
    generationKey?: string;
    imagePending?: { taskId?: string };
    draftKind?: string;
    fontFamily?: string;
    fontSize?: number;
    color?: string;
    inputs?: string[];
    managedInputIds?: string[];
    generatedReference?: true;
    groupId?: string;
    flipX?: boolean;
    flipY?: boolean;
    annotation?: boolean;
    fontWeight?: number;
    italic?: boolean;
    textAlign?: "left" | "center" | "right";
    letterSpacing?: number;
    lineHeight?: number;
    config?: unknown;
    prompt?: string;
    videoKind?: "model" | "face" | "combination" | "clothing" | "product" | "background";
    materialCategory?: string;
    videoProjectId?: string;
    videoTaskId?: string;
    videoResultUnavailable?: boolean;
    videoStage?: string;
    videoFailed?: boolean;
    normalVideoDraft?: WorkbenchVideoNodeDraft;
    normalVideoLinks?: string;
};

export function isGeneratedImageLayer(layer: Partial<CanvasLayer>) {
    return layer.type === "generation" || (layer.type === "image" && Boolean(layer.generationKey));
}
