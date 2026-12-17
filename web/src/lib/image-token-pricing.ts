import type { ImageTokenPricing } from "@/services/api/wallet";

export type ImageTokenPricingForm = {
    textInputPrice: number | null;
    imageInputPrice: number | null;
    textOutputPrice: number | null;
    imageOutputPrice: number | null;
    cachedTextInputPrice: number | null;
    cachedImageInputPrice: number | null;
};

const isValidPrice = (value: unknown): value is number => typeof value === "number" && Number.isFinite(value) && value >= 0 && value <= 1_000_000;
const isValidOptionalPrice = (value: unknown): boolean => value === undefined || value === null || isValidPrice(value);

export function emptyImageTokenPricingForm(): ImageTokenPricingForm {
    return {
        textInputPrice: null,
        imageInputPrice: null,
        textOutputPrice: null,
        imageOutputPrice: null,
        cachedTextInputPrice: 0,
        cachedImageInputPrice: 0,
    };
}

export function imageTokenPricingToForm(pricing?: ImageTokenPricing | null): ImageTokenPricingForm | undefined {
    if (!pricing) return undefined;
    return {
        textInputPrice: pricing.textInputPriceMicrocredits / 1_000_000,
        imageInputPrice: pricing.imageInputPriceMicrocredits / 1_000_000,
        textOutputPrice: pricing.textOutputPriceMicrocredits / 1_000_000,
        imageOutputPrice: pricing.imageOutputPriceMicrocredits / 1_000_000,
        cachedTextInputPrice: (pricing.cachedTextInputPriceMicrocredits ?? 0) / 1_000_000,
        cachedImageInputPrice: (pricing.cachedImageInputPriceMicrocredits ?? 0) / 1_000_000,
    };
}

export function validImageTokenPricingForm(value?: ImageTokenPricingForm): boolean {
    if (!value) return false;
    return (
        isValidPrice(value.textInputPrice) &&
        isValidPrice(value.imageInputPrice) &&
        isValidPrice(value.textOutputPrice) &&
        isValidPrice(value.imageOutputPrice) &&
        isValidOptionalPrice(value.cachedTextInputPrice) &&
        isValidOptionalPrice(value.cachedImageInputPrice)
    );
}

export function imageTokenPricingPayload(value?: ImageTokenPricingForm): ImageTokenPricing {
    if (!validImageTokenPricingForm(value)) {
        throw new Error("请填写完整的文本输入、图片输入、文本输出和图片输出 Token 单价");
    }
    return {
        textInputPriceMicrocredits: Math.round(value!.textInputPrice! * 1_000_000),
        imageInputPriceMicrocredits: Math.round(value!.imageInputPrice! * 1_000_000),
        textOutputPriceMicrocredits: Math.round(value!.textOutputPrice! * 1_000_000),
        imageOutputPriceMicrocredits: Math.round(value!.imageOutputPrice! * 1_000_000),
        cachedTextInputPriceMicrocredits: Math.round((value!.cachedTextInputPrice ?? 0) * 1_000_000),
        cachedImageInputPriceMicrocredits: Math.round((value!.cachedImageInputPrice ?? 0) * 1_000_000),
    };
}

/**
 * Official OpenAI GPT Image 2.6 (Sunburst / Flare) standard USD rates per 1M tokens.
 * Text output rate is intentionally left null for explicit operator confirmation because
 * OpenAI's published 2.6 summary does not list a standalone text output figure
 * (legacy gpt-image-1.5 was $10.00 / 1M; enter 0 if unbilled).
 */
export function openAIGptImage26OfficialPricing(): ImageTokenPricingForm {
    return {
        textInputPrice: 5,
        imageInputPrice: 8,
        textOutputPrice: null,
        imageOutputPrice: 30,
        cachedTextInputPrice: 1.25,
        cachedImageInputPrice: 2,
    };
}
