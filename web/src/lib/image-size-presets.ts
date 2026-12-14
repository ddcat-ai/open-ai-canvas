import { buildImageResolutionOptions, IMAGE_8K_MAX_EDGE, IMAGE_8K_MAX_PIXELS, type ImageResolutionOption, type ImageResolutionTier } from "./image-resolution-tiers";
import type { ImageCapabilityConfig } from "./model-capabilities";

export const IMAGE_RESOLUTIONS: ImageResolutionTier[] = ["1k", "2k", "4k"];

function activeImagePresets(profile: ImageCapabilityConfig) {
    if (profile.parameters && !profile.resolution.supported && (profile.parameters.some((field) => field.name === "imageResolution") || profile.size.parameter !== "size")) {
        const tier = imageSingleSizeTier(profile);
        return (profile.size.presets || []).filter((preset) => preset.tier === (tier ?? ""));
    }
    return profile.size.presets;
}

export function imageSupports8k(profile: ImageCapabilityConfig): boolean {
    if (profile.resolution.supported && profile.resolution.values.some((value) => value.trim().toLowerCase() === "8k")) return true;
    return profile.size.parameter !== "none" && Boolean(activeImagePresets(profile)?.some((preset) => preset.tier.trim().toLowerCase() === "8k"));
}

export function imageAllows8kSize(profile: ImageCapabilityConfig, size: string, resolution?: string): boolean {
    if (!imageSupports8k(profile)) return false;
    if (profile.resolution.supported) {
        const requested = resolution?.trim().toLowerCase();
        return (requested && requested !== "auto" ? requested : profile.resolution.default.trim().toLowerCase()) === "8k";
    }
    return Boolean(profile.size.presets?.some((p) => p.tier.trim().toLowerCase() === "8k" && p.size === size));
}

// 1.5K 只在模型明确配置此档位时出现，既有模型的档位保持原有顺序。
export function imageResolutionTiers(profile: ImageCapabilityConfig): ImageResolutionTier[] {
    if (profile.parameters) return profile.resolution.supported ? profile.resolution.values : [];
    const declares15k = Boolean(profile.size.presets?.some((preset) => preset.tier === "1.5k") || profile.quality.values.includes("1.5k"));
    // Seedream 5.0 最高 2K：声明了 1.5K 且没有 4K 档位时只提供 1K / 1.5K / 2K。
    const declares4k = Boolean(profile.size.presets?.some((preset) => preset.tier === "4k") || profile.quality.values.includes("4k") || profile.resolution.values.includes("4k"));
    const tiers = !declares15k ? IMAGE_RESOLUTIONS : declares4k ? ["1k", "1.5k", "2k", "4k"] : ["1k", "1.5k", "2k"];
    return imageSupports8k(profile) ? [...tiers, "8k"] : tiers;
}
export const IMAGE_RATIOS = ["1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "4:5", "5:4", "21:9"];
// Administrator's initial selection; plugin constraints still bound these choices.
export const DEFAULT_IMAGE_RATIOS = ["1:1", "4:3", "3:4", "16:9", "9:16", "21:9"];

export function imageSingleSizeTier(profile: ImageCapabilityConfig): string | undefined {
    if (profile.size.defaultTier) return profile.size.defaultTier;
    const resolution = profile.parameters?.find((p) => p.name === "imageResolution");
    if (resolution?.default !== undefined && resolution.default !== "auto") return String(resolution.default);
    const preset = profile.size.presets?.find((p) => p.size === profile.size.default);
    if (preset) return preset.tier;
    const tiers = [...new Set(profile.size.presets?.map((p) => p.tier))];
    return tiers.length === 1 ? tiers[0] : undefined;
}
const standardSizes: Record<string, string[]> = {
    "1:1": ["1024x1024", "2048x2048", "2880x2880"],
    "16:9": ["1824x1024", "2752x1536", "3840x2160"],
    "9:16": ["1024x1824", "1536x2752", "2160x3840"],
    "4:3": ["1360x1024", "2304x1728", "3264x2448"],
    "3:4": ["1024x1360", "1728x2304", "2448x3264"],
    "3:2": ["1536x1024", "2496x1664", "3504x2336"],
    "2:3": ["1024x1536", "1664x2496", "2336x3504"],
    "4:5": ["1024x1280", "1792x2240", "2560x3200"],
    "5:4": ["1280x1024", "2240x1792", "3200x2560"],
    "21:9": ["2048x878", "3136x1344", "3808x1632"],
};

const pixelTable: Record<string, number> = { "1k": 1_048_576, "1.5k": 2_359_296, "2k": 4_194_304, "4k": 8_294_400, "8k": IMAGE_8K_MAX_PIXELS };

export function doubleImage4kPreset(preset: ImageResolutionOption): ImageResolutionOption {
    const width = preset.width * 2;
    const height = preset.height * 2;
    return { tier: "8k", ratio: preset.ratio, width, height, size: `${width}x${height}` };
}

export function imagePresetForRatio(tier: ImageResolutionTier, input: string): ImageResolutionOption {
    tier = tier.trim().toLowerCase();
    const match = input.trim().match(/^(\d{1,5})\s*[:：]\s*(\d{1,5})$/);
    if (!match) throw new Error("请输入宽高比，例如 16:9");
    let w = Number(match[1]),
        h = Number(match[2]);
    if (!w || !h || Math.max(w, h) / Math.min(w, h) > 3) throw new Error("宽高比必须为正数，且不超过 3:1");
    let a = w,
        b = h;
    while (b) [a, b] = [b, a % b];
    w /= a;
    h /= a;
    const ratio =
        Object.keys(standardSizes).find((value) => {
            const [width, height] = value.split(":").map(Number);
            return width * h === height * w;
        }) || `${w}:${h}`;
    const pixels = pixelTable[tier];
    if (!Number.isFinite(pixels)) throw new Error("分辨率仅支持 1K、1.5K、2K、4K、8K");
    if (tier === "8k" && standardSizes[ratio]) return doubleImage4kPreset(imagePresetForRatio("4k", ratio));
    const standard = standardSizes[ratio]?.[IMAGE_RESOLUTIONS.indexOf(tier)];
    const maxEdge = tier === "8k" ? IMAGE_8K_MAX_EDGE : 3840;
    let width = Math.round(Math.sqrt((pixels * w) / h) / 16) * 16;
    let height = Math.round((width * h) / w / 16) * 16;
    while (width * height > pixels || Math.max(width, height) > maxEdge) {
        if (width >= height) {
            width -= 16;
            height = Math.round((width * h) / w / 16) * 16;
        } else {
            height -= 16;
            width = Math.round((height * w) / h / 16) * 16;
        }
    }
    if (standard) [width, height] = standard.split("x").map(Number);
    return { tier, ratio, width, height, size: `${width}x${height}` };
}

export function imageQualityForTier(profile: ImageCapabilityConfig, tier: ImageResolutionTier) {
    if (profile.parameters) return undefined;
    if (tier === "8k" && !imageSupports8k(profile)) return undefined;
    const aliases: Record<string, string[]> = { "1k": ["1k", "low"], "1.5k": ["1.5k"], "2k": ["2k", "medium"], "4k": ["4k", "high"], "8k": ["8k"] };
    return profile.quality.supported ? profile.quality.values.find((value) => aliases[tier]?.includes(value.toLowerCase())) : undefined;
}

export function imageResolutionUsesQuality(profile: ImageCapabilityConfig) {
    if (profile.parameters) return false;
    return (
        !profile.resolution.supported &&
        profile.size.parameter === "aspect_ratio" &&
        profile.quality.supported &&
        Boolean(profile.resolutionUsesQuality || profile.quality.values.some((value) => IMAGE_RESOLUTIONS.includes(value.toLowerCase() as ImageResolutionTier) || value.toLowerCase() === "1.5k"))
    );
}

export function imageTierAvailable(profile: ImageCapabilityConfig, tier: ImageResolutionTier) {
    // 声明值可能是大写的 1K/2K/4K，档位比较忽略大小写。
    const normalizedTier = tier.trim().toLowerCase();
    if (normalizedTier === "8k" && !imageSupports8k(profile)) return false;
    if (profile.parameters)
        return profile.resolution.supported
            ? profile.resolution.values.some((value) => value.trim().toLowerCase() === normalizedTier)
            : (profile.size.parameter === "size" && profile.size.allowCustom) || Boolean(profile.size.presets?.some((preset) => preset.tier.trim().toLowerCase() === normalizedTier));
    // 质量参数能映射档位时按上游质量裁剪；管理员尺寸预设存在时再取交集，避免默认 low/medium/high 把未启用的 1K 显示出来。
    if (profile.size.parameter !== "aspect_ratio") return profile.size.parameter !== "none";
    if (normalizedTier === "8k" && profile.resolution.supported) return profile.resolution.values.some((value) => value.trim().toLowerCase() === normalizedTier);
    const configuredTiers = new Set(profile.size.presets?.map((preset) => preset.tier));
    if (imageResolutionUsesQuality(profile)) {
        if (!imageQualityForTier(profile, tier)) return false;
        return configuredTiers.size ? configuredTiers.has(tier) : true;
    }
    if (configuredTiers.size) return configuredTiers.has(tier);
    // 无质量映射且无预设时,后端 filterImageSizePresets 会返回全部预设或空;
    // 前端不应硬编码 1k 兜底,避免产生后端不认可的幻影选项。
    return false;
}

export function imageQualityForSelection(profile: ImageCapabilityConfig, tier: ImageResolutionTier) {
    if (profile.parameters) return undefined;
    if (imageResolutionUsesQuality(profile)) return imageQualityForTier(profile, tier);
    return !profile.resolution.supported && !profile.quality.supported && imageTierAvailable(profile, tier) ? tier : undefined;
}

export function imageSizePresets(profile: ImageCapabilityConfig): ImageResolutionOption[] {
    if (profile.size.parameter === "none") return [];
    const active = activeImagePresets(profile);
    if (active) return active;
    if (profile.parameters) return [];
    const pixels = buildImageResolutionOptions(profile.size.values).filter((p) => p.tier !== "8k" || imageSupports8k(profile));
    const tiers = profile.size.parameter === "aspect_ratio" ? imageResolutionTiers(profile).filter((tier) => imageQualityForTier(profile, tier) || (tier === "8k" && imageTierAvailable(profile, tier))) : [];
    const ratios = tiers.flatMap((tier) =>
        profile.size.values.flatMap((ratio) => {
            try {
                const preset = imagePresetForRatio(tier, ratio);
                return pixels.some((pixel) => pixel.ratio === preset.ratio) ? [] : [preset];
            } catch {
                return [];
            }
        }),
    );
    return [...pixels, ...ratios];
}

/**
 * 参数声明模型的尺寸选项：模型没有 size.presets 时，按 size 比例列表 × imageResolution 档位合成。
 * 只由图片工作台显式启用，画布和创作页仍逐字段渲染。
 */
export function imageDeclaredSizePresets(profile: ImageCapabilityConfig): ImageResolutionOption[] {
    if (!profile.parameters || profile.size.presets?.length || !profile.resolution.supported || profile.size.parameter !== "aspect_ratio") return [];
    const sizeField = profile.parameters.find((field) => field.name === "size" && field.enabled !== false);
    if (!sizeField?.values?.length) return [];
    const ratios = [...new Set(sizeField.values.map((value) => String(value).trim()).filter((value) => value && value.toLowerCase() !== "auto"))];
    const tiers = [...new Set(profile.resolution.values.map((value) => value.trim().toLowerCase()))].filter((tier) => Object.hasOwn(pixelTable, tier));
    return tiers.flatMap((tier) =>
        ratios.flatMap((ratio) => {
            const preset = imageDeclaredPresetForRatio(tier, ratio);
            return preset ? [preset] : [];
        }),
    );
}

/** 保留声明的比例原值（9:21 不能约分成 3:7）；超过 3:1 的比例按档位像素估算换算参考。 */
function imageDeclaredPresetForRatio(tier: ImageResolutionTier, ratio: string): ImageResolutionOption | undefined {
    try {
        return { ...imagePresetForRatio(tier, ratio), ratio };
    } catch {
        const match = ratio.match(/^(\d{1,5})\s*[:：]\s*(\d{1,5})$/);
        const pixels = pixelTable[tier];
        const maxEdge = tier === "8k" ? IMAGE_8K_MAX_EDGE : 3840;
        if (!match || !pixels) return undefined;
        const w = Number(match[1]);
        const h = Number(match[2]);
        if (!w || !h) return undefined;
        let width = Math.max(16, Math.round(Math.sqrt((pixels * w) / h) / 16) * 16);
        let height = Math.max(16, Math.round((width * h) / w / 16) * 16);
        while ((width * height > pixels || Math.max(width, height) > maxEdge) && width > 16 && height > 16) {
            if (width >= height) {
                width -= 16;
                height = Math.max(16, Math.round((width * h) / w / 16) * 16);
            } else {
                height -= 16;
                width = Math.max(16, Math.round((height * w) / h / 16) * 16);
            }
        }
        width = Math.min(width, maxEdge);
        height = Math.min(height, maxEdge);
        return { tier, ratio, width, height, size: `${width}x${height}` };
    }
}

export function imagePresetValue(profile: ImageCapabilityConfig, preset: ImageResolutionOption) {
    if (!profile.size.presets && !profile.size.allowCustom && preset.tier === "1k" && profile.size.values.includes(preset.ratio) && !profile.size.values.includes(preset.size)) return preset.ratio;
    return profile.size.parameter === "aspect_ratio" ? preset.ratio : preset.size;
}

export function imageSizeConfigWithPresets(profile: ImageCapabilityConfig, presets: ImageResolutionOption[]): ImageCapabilityConfig["size"] {
    const values = [...new Set(presets.map((preset) => (profile.size.parameter === "aspect_ratio" ? preset.ratio : preset.size || preset.ratio)))];
    if (profile.size.values.includes("auto")) values.unshift("auto");
    if (!values.length) values.push("auto");
    return { ...profile.size, presets, values, default: values.includes(profile.size.default) ? profile.size.default : values[0] || "auto" };
}
