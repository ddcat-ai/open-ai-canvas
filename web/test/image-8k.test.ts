import { describe, expect, test } from "bun:test";
import { buildGeminiImageGenerationConfig } from "../src/lib/gemini-image";
import { imageParameterRequest, projectImageParameters, resolveImageParameters, updateImageParameterSchema, type ImageParameter } from "../src/lib/image-parameters";
import { imagePriceSelector, normalizeImagePriceSelector } from "../src/lib/image-pricing";
import { imageQualityLabel } from "../src/lib/image-quality";
import { imageTierForDimensions } from "../src/lib/image-resolution-tiers";
import { IMAGE_RATIOS, imageDeclaredSizePresets, imagePresetForRatio, imageResolutionTiers, imageSizeConfigWithPresets, imageSupports8k, imageTierAvailable } from "../src/lib/image-size-presets";
import { imageSettingIssues, preserveImageSettings } from "../src/lib/media-settings";
import { imageResolutionTierLabel } from "../src/lib/media-spec";
import { defaultImageCapabilityConfig } from "../src/lib/model-capabilities";
import { protocolImageSizePresets } from "../src/lib/protocol-image-presets";
import { resolveImageRequestSize, validateImageSize } from "../src/services/api/image-validation";

describe("显式启用 8K 图片分辨率", () => {
    test("十种比例按 4K 宽高翻倍，精确像素可往返并按 8K 计价", () => {
        const profile = defaultImageCapabilityConfig("openai-image");
        const presets = IMAGE_RATIOS.map((ratio) => imagePresetForRatio("8k", ratio));
        expect(presets.map((p) => p.size)).toEqual(["5760x5760", "7680x4320", "4320x7680", "6528x4896", "4896x6528", "7008x4672", "4672x7008", "5120x6400", "6400x5120", "7616x3264"]);
        profile.size = imageSizeConfigWithPresets(profile, presets);
        expect(imageResolutionTiers(profile)).toContain("8k");
        for (const preset of presets) {
            expect(imageTierForDimensions(preset.width, preset.height)).toBe("8k");
            expect(imageResolutionTierLabel(preset.width, preset.height)).toBe("8K");
            expect(resolveImageRequestSize(profile, "high", preset.size)?.value).toBe(preset.size);
            expect(imagePriceSelector("high", preset.size, profile)).toMatchObject({ quality: "high", resolution: "8k" });
        }
        expect(imageQualityLabel("8k")).toBe("8K");
        expect(normalizeImagePriceSelector({ quality: "8K" })).toEqual({ resolution: "8k" });
        expect(() => resolveImageRequestSize(profile, "8k", "8192x4096")).toThrow("3840");
    });

    test("旧模型、仅质量值、未启用的分辨率和自定义开关均不开放 8K", () => {
        const profile = defaultImageCapabilityConfig("openai-image");
        expect(protocolImageSizePresets("openai-image")).toHaveLength(30);
        profile.quality.values.push("8k");
        profile.resolution.values.push("8k");
        profile.size.allowCustom = true;
        expect(imageSupports8k(profile)).toBe(false);
        expect(imageTierAvailable(profile, "8k")).toBe(false);
        expect(imageResolutionTiers(profile)).not.toContain("8k");
        expect(() => resolveImageRequestSize(profile, "8k", "16:9")).toThrow("未启用");
        expect(() => resolveImageRequestSize(profile, "high", "7680x4320")).toThrow("3840");
        expect(() => validateImageSize(3840, 2176)).toThrow("8294400");
    });

    test("独立分辨率按选中档位校验边界，4K 无法使用 8K 尺寸", () => {
        const profile = defaultImageCapabilityConfig("openai-image");
        profile.resolution = { supported: true, values: ["4k", "8k"], default: "4k" };
        profile.size.allowCustom = true;
        expect(resolveImageRequestSize(profile, "8k", "16:9")?.value).toBe("7680x4320");
        expect(resolveImageRequestSize(profile, "8k", "8192x4096")?.value).toBe("8192x4096");
        expect(() => resolveImageRequestSize(profile, "8k", "8208x4096")).toThrow("8192");
        expect(() => resolveImageRequestSize(profile, "8k", "8192x4112")).toThrow("33554432");
        expect(() => resolveImageRequestSize(profile, "8k", "8191x4096")).toThrow("16 的倍数");
        expect(() => resolveImageRequestSize(profile, "4k", "7680x4320")).toThrow("3840");
        for (const ratio of ["3:1", "1:3", "2:1", "1:2"]) {
            const preset = imagePresetForRatio("8k", ratio);
            expect(() => validateImageSize(preset.width, preset.height, true, "8k")).not.toThrow();
        }
    });

    test("已配置的 4K 自定义尺寸生成对应 8K，重载后仍能按比例提交", () => {
        const definitions: ImageParameter[] = [
            { name: "size", type: "string", label: "尺寸", encoding: "pixels" },
            { name: "imageResolution", type: "string", label: "分辨率", pricing: true },
        ];
        const profile = defaultImageCapabilityConfig("openai-image");
        profile.size = imageSizeConfigWithPresets(profile, [{ tier: "4k", ratio: "16:9", width: 3584, height: 2016, size: "3584x2016" }]);
        const previous = projectImageParameters(profile, [
            { ...definitions[0], values: ["3584x2016"], default: "3584x2016" },
            { ...definitions[1], values: ["4k"], default: "4k" },
        ]);
        const next = updateImageParameterSchema(previous, [previous.parameters![0], { ...previous.parameters![1], values: ["4k", "8k"] }], definitions, "openai-image");
        const reopened = resolveImageParameters(JSON.parse(JSON.stringify(next)), definitions, "example", "openai-image");
        expect(reopened.size.values).toContain("7168x4032");
        const input = { size: "16:9", imageResolution: "8k" };
        expect(imageParameterRequest(reopened, input, true)).toMatchObject({ size: "7168x4032", imageResolution: "8k" });
        expect(preserveImageSettings(reopened, input)).toMatchObject({ size: "7168x4032", imageResolution: "8k" });
        expect(imageSettingIssues(reopened, input)).toEqual([]);
        expect(imageSettingIssues(reopened, { size: "7168x4032", imageResolution: "4k" }).length).toBeGreaterThan(0);
        expect(imagePriceSelector("", "7168x4032", reopened, "8k")).toMatchObject({ imageResolution: "8k" });
    });

    test("声明式比例可保留超宽画幅，Gemini 兼容请求使用 8K 协议值", () => {
        const profile = projectImageParameters(defaultImageCapabilityConfig(), [
            { name: "size", type: "string", label: "尺寸", encoding: "ratio", values: ["16:9", "4:1"] },
            { name: "imageResolution", type: "string", label: "分辨率", values: ["8k"] },
        ]);
        expect(imageDeclaredSizePresets(profile).map((p) => p.size)).toEqual(["7680x4320", "8192x2048"]);
        expect(buildGeminiImageGenerationConfig("16:9", "high", undefined, "8k").imageConfig).toEqual({ aspectRatio: "16:9", imageSize: "8K" });
    });
});
