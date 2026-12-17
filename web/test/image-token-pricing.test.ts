import { describe, expect, test } from "bun:test";
import { emptyImageTokenPricingForm, imageTokenPricingPayload, imageTokenPricingToForm, openAIGptImage26OfficialPricing, validImageTokenPricingForm } from "../src/lib/image-token-pricing";
import { modelProtocolSupportsTokenBilling } from "../src/lib/model-protocols";
import { modelQuoteDescription, modelQuoteRequest, priceTierSummaryLabel } from "../src/lib/model-pricing";
import { defaultPriceTier, priceTierAmountsComplete, priceTierPayloadFromForm, priceTierToForm } from "../src/pages/admin/components/channel-model-price-tier-form";
import { validateChannelModelPrices } from "../src/pages/admin/components/channel-model-editor-form";
import { previewModelRepricing } from "../src/pages/admin/components/channel-model-pricing";
import { pricingSnapshot } from "../src/pages/admin/components/saved-pricing-templates";
import { buildPricingTemplate, pricingTemplateReason } from "../src/pages/admin/components/channel-model-templates";
import { defaultImageCapabilityConfig } from "../src/lib/model-capabilities";
import { createModelChannel, type AiConfig } from "../src/stores/use-config-store";
import type { ChannelModel, ChannelModelPriceTier } from "../src/services/api/wallet";

const completeSale = { ...openAIGptImage26OfficialPricing(), textOutputPrice: 10 };
const completeCost = { textInputPrice: 2.5, imageInputPrice: 4, textOutputPrice: 5, imageOutputPrice: 15, cachedTextInputPrice: 0.625, cachedImageInputPrice: 1 };

describe("image token pricing", () => {
    test("allows token billing only for openai-image among image protocols", () => {
        expect(modelProtocolSupportsTokenBilling("image", "openai-image")).toBe(true);
        expect(modelProtocolSupportsTokenBilling("image", "gemini-image")).toBe(false);
        expect(modelProtocolSupportsTokenBilling("image", "volcengine-ark-image")).toBe(false);
        expect(modelProtocolSupportsTokenBilling("image", "grok-image")).toBe(false);
        expect(modelProtocolSupportsTokenBilling("image", undefined)).toBe(false);
    });

    test("official GPT Image 2.6 preset leaves text output null for explicit confirmation", () => {
        const preset = openAIGptImage26OfficialPricing();
        expect(preset).toEqual({
            textInputPrice: 5,
            imageInputPrice: 8,
            textOutputPrice: null,
            imageOutputPrice: 30,
            cachedTextInputPrice: 1.25,
            cachedImageInputPrice: 2,
        });
        expect(validImageTokenPricingForm(preset)).toBe(false);
        expect(validImageTokenPricingForm({ ...preset, textOutputPrice: 0 })).toBe(true);
    });

    test("round trips payload and defaults omitted cached fields to zero", () => {
        const payload = imageTokenPricingPayload({
            textInputPrice: 5,
            imageInputPrice: 8,
            textOutputPrice: 10,
            imageOutputPrice: 30,
            cachedTextInputPrice: null,
            cachedImageInputPrice: null,
        });
        expect(payload).toEqual({
            textInputPriceMicrocredits: 5_000_000,
            imageInputPriceMicrocredits: 8_000_000,
            textOutputPriceMicrocredits: 10_000_000,
            imageOutputPriceMicrocredits: 30_000_000,
            cachedTextInputPriceMicrocredits: 0,
            cachedImageInputPriceMicrocredits: 0,
        });
        expect(imageTokenPricingToForm(payload)).toEqual({
            textInputPrice: 5,
            imageInputPrice: 8,
            textOutputPrice: 10,
            imageOutputPrice: 30,
            cachedTextInputPrice: 0,
            cachedImageInputPrice: 0,
        });
    });

    test("tier form preserves independent sale and cost image token pricing and zeroes scalar fields", () => {
        const tier = {
            ...defaultPriceTier(),
            billingMode: "token" as const,
            inputTokenPrice: 99,
            outputTokenPrice: 88,
            imageTokenPricing: completeSale,
            costConfigured: true,
            costImageTokenPricing: completeCost,
        };
        expect(priceTierAmountsComplete("image", tier)).toBe(true);
        const payload = priceTierPayloadFromForm("image", tier, "gpt-image-2.6-sunburst");
        expect(payload.inputTokenPriceMicrocredits).toBe(0);
        expect(payload.outputTokenPriceMicrocredits).toBe(0);
        expect(payload.cachedTokenPriceMicrocredits).toBe(0);
        expect(payload.cacheWriteTokenPriceMicrocredits).toBe(0);
        expect(payload.imageTokenPricing?.imageOutputPriceMicrocredits).toBe(30_000_000);
        expect(payload.costPricing.imageTokenPricing?.imageOutputPriceMicrocredits).toBe(15_000_000);

        const restored = priceTierToForm(payload as ChannelModelPriceTier);
        expect(restored.imageTokenPricing).toEqual(completeSale);
        expect(restored.costImageTokenPricing).toEqual(completeCost);
    });

    test("validates protocol restriction and rejects incomplete sale or cost fields", () => {
        const base = {
            capability: "image" as const,
            protocol: "openai-image",
            priceTiers: [{ ...defaultPriceTier(), billingMode: "token" as const, imageTokenPricing: completeSale }],
        };
        expect(() => validateChannelModelPrices(base)).not.toThrow();
        expect(() => validateChannelModelPrices({ ...base, protocol: "gemini-image" })).toThrow();
        expect(() => validateChannelModelPrices({ ...base, priceTiers: [{ ...defaultPriceTier(), billingMode: "token", imageTokenPricing: emptyImageTokenPricingForm() }] })).toThrow();
        expect(() =>
            validateChannelModelPrices({
                ...base,
                priceTiers: [{ ...defaultPriceTier(), billingMode: "token", imageTokenPricing: completeSale, costConfigured: true, costImageTokenPricing: emptyImageTokenPricingForm() }],
            }),
        ).toThrow();
    });

    test("pricing templates support openai-image tokens and deep-clone snapshots", () => {
        const capabilityConfig = { image: defaultImageCapabilityConfig("openai-image", "gpt-image-2.6-sunburst") };
        expect(pricingTemplateReason("tokens", { capability: "image", protocol: "openai-image", capabilityConfig })).toBe("");
        expect(pricingTemplateReason("tokens", { capability: "image", protocol: "gemini-image", capabilityConfig })).not.toBe("");
        const built = buildPricingTemplate("tokens", [], { capability: "image", protocol: "openai-image", capabilityConfig });
        expect(built[0].billingMode).toBe("token");
        expect(built[0].imageTokenPricing).toEqual(emptyImageTokenPricingForm());

        const snapshot = pricingSnapshot(
            {
                priceCurrency: "USD",
                referenceVideoBilling: false,
                priceTiers: [{ ...defaultPriceTier(), billingMode: "token", imageTokenPricing: structuredClone(completeSale), costConfigured: true, costImageTokenPricing: structuredClone(completeCost) }],
            },
            "image",
        );
        expect(snapshot.priceTiers[0].imageTokenPricing).toEqual(completeSale);
        expect(snapshot.priceTiers[0].costImageTokenPricing).toEqual(completeCost);
    });

    test("scalar repricing rejects image token tiers", () => {
        const model = {
            id: "cm-1",
            modelKey: "gpt-image-2.6-sunburst",
            displayName: "GPT Image 2.6",
            capability: "image",
            priceVersion: 1,
            priceTiers: [{ id: "t-1", selectorKey: "{}", billingMode: "token", enabled: true, priceConfigured: true, imageTokenPricing: imageTokenPricingPayload(completeSale) }],
        } as unknown as ChannelModel;
        expect(() => previewModelRepricing([model], 20, 2)).toThrow("图片 Token");
    });

    test("formats summary label, quote description, and requests server quote for direct system image token model", () => {
        const tierPricing = imageTokenPricingPayload(completeSale);
        expect(
            priceTierSummaryLabel(
                [{ selector: {}, resolution: "*", videoSeconds: 0, billingMode: "token", unitPriceMicrocredits: 0, inputTokenPriceMicrocredits: 0, outputTokenPriceMicrocredits: 0, cachedTokenPriceMicrocredits: 0, imageTokenPricing: tierPricing }],
                "image",
                true,
            ),
        ).toBe("图输出 30 /M Token");

        const description = modelQuoteDescription({
            logicalModelId: "",
            billingMode: "token",
            quantity: 5472,
            amountMicrocredits: 135_680,
            estimated: true,
            imageTokenEstimate: { inputImages: 1, outputImages: 1, textInputTokens: 32, imageInputTokens: 1024, textOutputTokens: 256, imageOutputTokens: 4160, totalTokens: 5472 },
        });
        expect(description).toContain("预计消耗");
        expect(description).toContain("图片输入 1,024（1 张参考图）");
        expect(description).toContain("图片输出 4,160 Token");

        const channel = createModelChannel({
            id: "sys-oai",
            name: "OpenAI",
            scope: "system",
            models: ["gpt-image-2.6-sunburst"],
            apiFormat: "openai",
            interfaceType: "openai-image",
            apiKey: "system",
            baseUrl: "/api/ai/system/sys-oai",
            modelCosts: [
                {
                    model: "gpt-image-2.6-sunburst",
                    capability: "image",
                    protocol: "openai-image",
                    pricePolicy: "channel",
                    billingMode: "token",
                    unitPriceMicrocredits: 0,
                    capabilityConfig: { image: defaultImageCapabilityConfig("openai-image", "gpt-image-2.6-sunburst") },
                    logicalPriceTiers: [
                        { selector: {}, resolution: "*", videoSeconds: 0, billingMode: "token", unitPriceMicrocredits: 0, inputTokenPriceMicrocredits: 0, outputTokenPriceMicrocredits: 0, cachedTokenPriceMicrocredits: 0, imageTokenPricing: tierPricing },
                    ],
                },
            ],
        });
        const config = { channelMode: "remote", channels: [channel], model: "sys-oai::gpt-image-2.6-sunburst", imageModel: "sys-oai::gpt-image-2.6-sunburst", size: "1024x1024", quality: "high" } as unknown as AiConfig;
        const quoteReq = modelQuoteRequest(config, "sys-oai::gpt-image-2.6-sunburst", "image");
        expect(quoteReq).toBeDefined();
    });
});
