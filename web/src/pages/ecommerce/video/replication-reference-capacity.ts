/** Route totals include the original clip, uploaded voices and continuity media. */
export function replicationReferenceTotalLimit(protocol: string | undefined, model: string) {
    return protocol === "lec-video" && model === "lec-jw-seedance-2-0-fast" ? 9 : 0;
}

/** Match the server's reference packing: keep each primary view and all factual
 * references separate; at most four supplementary views share one image. */
export function replicationReferenceCapacity(input: { images: Array<{ category: string }>; maxImages: number; totalLimit: number; editMode: boolean; generateAudio: boolean; maxAudios: number; audioMode: string; voiceCount: number }) {
    const reserved = Number(input.editMode) + (input.generateAudio && input.audioMode !== "mute" && input.maxAudios > 0 ? Math.max(1, input.voiceCount) : 0);
    const imageLimit = Math.max(0, Math.min(input.maxImages, input.totalLimit > 0 ? input.totalLimit - reserved : input.maxImages));
    const counts = new Map<string, number>();
    for (const image of input.images) counts.set(image.category, (counts.get(image.category) || 0) + 1);
    const minimumImages = [...counts].reduce((sum, [category, count]) => sum + (category === "product_image" || category === "apparel_image" ? 1 + Math.ceil((count - 1) / 4) : count), 0);
    return { imageLimit, minimumImages, reserved, imageCount: Math.min(input.images.length, imageLimit), fits: minimumImages <= imageLimit };
}
