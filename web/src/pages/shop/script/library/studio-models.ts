import { modelCapabilityConfigFor } from "@/lib/model-capabilities";
import { buildImageResolutionOptions } from "@/lib/image-resolution-tiers";
import { defaultImageParamsForModel } from "@/lib/model-selection";
import type { AiConfig } from "@/stores/use-config-store";

export function studioModelOptions(config: AiConfig, model: string) {
    const image = model ? modelCapabilityConfigFor(config, model).image : undefined;
    const defaults = image ? defaultImageParamsForModel(config, model) : undefined;
    const values = image?.size.values.filter((value) => value !== "*") ?? [];
    const resolution = defaults?.imageResolution ?? "";
    const presets = buildImageResolutionOptions(values);
    const tier = presets.find((preset) => preset.tier === resolution)?.tier ?? presets.find((preset) => preset.size === defaults?.size)?.tier ?? presets[0]?.tier;
    for (const ratio of ["16:9", "3:2", "4:3"]) {
        if (values.includes(ratio)) return { ratio, resolution };
        const preset = presets.find((item) => item.tier === tier && item.ratio === ratio);
        if (preset) return { ratio: preset.size, resolution: preset.tier };
    }
    return { ratio: defaults?.size || values[0] || "1:1", resolution };
}
