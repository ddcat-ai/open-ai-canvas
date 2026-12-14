export type ImageResolutionTier = string;

export type ImageResolutionOption = {
    size: string;
    tier: ImageResolutionTier;
    ratio: string;
    width: number;
    height: number;
};

export type ImageResolutionChoice = "auto" | ImageResolutionTier;

export const IMAGE_8K_MAX_PIXELS = 33_554_432;
export const IMAGE_8K_MAX_EDGE = 8192;
const tierOrder: ImageResolutionTier[] = ["1k", "1.5k", "2k", "4k", "8k"];
const ratioOrder = ["1:1", "3:2", "2:3", "4:3", "3:4", "4:5", "5:4", "16:9", "9:16", "2:1", "1:2", "21:9"];

export function supportsImageResolutionPresets(size: { parameter: string; values: string[]; allowCustom?: boolean }) {
    return size.parameter === "size" && size.values.some((value) => /^\d+x\d+$/i.test(value.trim()));
}

export function buildImageResolutionOptions(values: string[]) {
    return values
        .map(parseImageResolutionOption)
        .filter((item): item is ImageResolutionOption => Boolean(item))
        .sort((left, right) => {
            const tierDifference = tierOrder.indexOf(left.tier) - tierOrder.indexOf(right.tier);
            if (tierDifference) return tierDifference;
            return ratioOrder.indexOf(left.ratio) - ratioOrder.indexOf(right.ratio);
        });
}

export function imageResolutionChoices(values: string[]): ImageResolutionChoice[] {
    const choices: ImageResolutionChoice[] = values.some((value) => value.trim().toLowerCase() === "auto") ? ["auto"] : [];
    for (const option of buildImageResolutionOptions(values)) {
        if (!choices.includes(option.tier)) choices.push(option.tier);
    }
    return choices;
}

export function imageResolutionOption(options: ImageResolutionOption[], size: string) {
    return options.find((item) => item.size.toLowerCase() === size.trim().toLowerCase());
}

export function imageSizeForResolution(options: ImageResolutionOption[], tier: ImageResolutionTier, ratio: string) {
    return options.find((item) => item.tier === tier && item.ratio === ratio)?.size;
}

export function imageRatioForSize(size: string) {
    return parseImageResolutionOption(size)?.ratio || "";
}

export function formatImageResolutionSize(size: string, options: ImageResolutionOption[]) {
    if (size.trim().toLowerCase() === "auto") return "自动";
    const option = imageResolutionOption(options, size);
    return option ? `${option.ratio} · ${option.tier.toUpperCase()}` : size;
}

// Seedream 5.0 官方 1.5K 尺寸；这些尺寸在 2.36M 像素附近，会被通用阈值误判成 2K。
const seedream15kSizes = new Set(["1536x1536", "2048x1152", "1152x2048", "1792x1344", "1344x1792", "1872x1248", "1248x1872", "2352x1008"]);

export function imageTierForDimensions(width: number, height: number): ImageResolutionTier | null {
    if (!Number.isSafeInteger(width) || !Number.isSafeInteger(height) || width <= 0 || height <= 0 || Math.max(width, height) > IMAGE_8K_MAX_EDGE) return null;
    if (seedream15kSizes.has(`${width}x${height}`)) return "1.5k";
    const pixels = width * height;
    if (pixels <= 2_000_000) return "1k";
    if (pixels <= 5_000_000) return "2k";
    if (pixels <= 8_294_400) return "4k";
    return pixels <= IMAGE_8K_MAX_PIXELS ? "8k" : null;
}

function parseImageResolutionOption(value: string): ImageResolutionOption | null {
    const match = value
        .trim()
        .toLowerCase()
        .match(/^(\d+)x(\d+)$/);
    if (!match) return null;
    const width = Number(match[1]);
    const height = Number(match[2]);
    const tier = imageTierForDimensions(width, height);
    if (!tier) return null;
    let a = width,
        b = height;
    while (b) [a, b] = [b, a % b];
    const ratio = closestRatio(width / height) || `${width / a}:${height / a}`;
    return { size: `${width}x${height}`, tier, ratio, width, height };
}

function closestRatio(value: number) {
    let result = "";
    let bestDifference = Number.POSITIVE_INFINITY;
    for (const label of ratioOrder) {
        const [width, height] = label.split(":").map(Number);
        const expected = width / height;
        const difference = Math.abs(value - expected) / expected;
        if (difference < bestDifference) {
            result = label;
            bestDifference = difference;
        }
    }
    return bestDifference <= 0.025 ? result : "";
}
