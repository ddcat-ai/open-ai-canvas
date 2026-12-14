import { IMAGE_RATIOS, IMAGE_RESOLUTIONS, imagePresetForRatio } from "./image-size-presets";
import type { ImageResolutionOption } from "./image-resolution-tiers";

export function protocolImageSizePresets(protocol?: string, include8k = false): ImageResolutionOption[] {
    if (protocol === "openai-image") {
        const tiers = include8k ? [...IMAGE_RESOLUTIONS, "8k"] : IMAGE_RESOLUTIONS;
        return tiers.flatMap((tier) => IMAGE_RATIOS.map((ratio) => imagePresetForRatio(tier, ratio)));
    }
    return [];
}
