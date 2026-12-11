import { expect, test } from "bun:test";
import { defaultModelCapabilityConfig } from "../src/lib/model-capabilities";
import { modelQuoteRequest, systemModelQuoteRequest } from "../src/lib/model-pricing";
import { applyCommerceModelOverrides, matchCommerceAdminModel } from "../src/pages/ecommerce/admin-models";
import { createModelChannel, defaultConfig, selectableModelsByCapability, type AiConfig } from "../src/stores/use-config-store";

// 系统模型已全部是直连渠道模型（没有 logicalModelId）。
function directConfig(): AiConfig {
    const capabilityConfig = defaultModelCapabilityConfig();
    capabilityConfig.text!.references.maxImages = 4;
    const channel = createModelChannel({
        id: "system-zhipu",
        name: "",
        scope: "system",
        baseUrl: "/api/system-zhipu",
        apiKey: "system",
        models: ["glm-5.3-flash", "deepseek-v4-pro"],
        modelCosts: [
            { model: "glm-5.3-flash", capability: "text", billingMode: "fixed_request", unitPriceMicrocredits: 1000, channelModelId: "MODEL_000191", channelId: "system-zhipu", modelKey: "glm-5.3-flash", capabilityConfig },
            { model: "deepseek-v4-pro", capability: "text", billingMode: "fixed_request", unitPriceMicrocredits: 1000, channelModelId: "MODEL_000192", channelId: "system-zhipu", modelKey: "deepseek-v4-pro" },
        ],
    });
    return { ...defaultConfig, channels: [channel] };
}

test("matches the administrator's direct channel model without relying on a quote route", () => {
    const config = directConfig();
    const textModels = selectableModelsByCapability(config, "text");
    expect(matchCommerceAdminModel(config, textModels, { channelModelId: "MODEL_000191", channelId: "system-zhipu", modelKey: "glm-5.3-flash" })).toBe("system-zhipu::glm-5.3-flash");
    // 只有行 ID 也能匹配；渠道 + 模型键也能匹配。
    expect(matchCommerceAdminModel(config, textModels, { channelModelId: "MODEL_000191" })).toBe("system-zhipu::glm-5.3-flash");
    expect(matchCommerceAdminModel(config, textModels, { channelModelId: "renamed-row", channelId: "system-zhipu", modelKey: "deepseek-v4-pro" })).toBe("system-zhipu::deepseek-v4-pro");
    expect(matchCommerceAdminModel(config, textModels, { channelModelId: "MODEL_404", channelId: "other", modelKey: "glm-5.3-flash" })).toBe("");
    expect(matchCommerceAdminModel(config, textModels, { logicalModelId: "logical-1" })).toBe("");
});

test("ecommerce quotes direct text models on the server while generic pickers keep local prices", () => {
    const config = directConfig();
    const requirements = { capability: "text" as const, input: { textCount: 1, imageCount: 2, videoCount: 0, audioCount: 0, characterCount: 0 } };
    expect(modelQuoteRequest(config, "system-zhipu::glm-5.3-flash", "text", requirements)).toBeUndefined();
    expect(systemModelQuoteRequest(config, "system-zhipu::glm-5.3-flash", "text", requirements)).toMatchObject({ channelId: "system-zhipu", modelKey: "glm-5.3-flash", intent: { capability: "text", inputs: { image: 2 } } });
});

test("ecommerce model overrides rename, disable, and reorder only the ecommerce config copy", () => {
    const config = directConfig();
    const ecommerce = applyCommerceModelOverrides(config, {
        "channelModel:MODEL_000191": { displayName: "电商识图模型", enabled: false, sortOrder: 9 },
        "channelModel:MODEL_000192": { displayName: "电商文案模型", sortOrder: 0 },
    });

    expect(ecommerce).not.toBe(config);
    expect(ecommerce.channels[0]).not.toBe(config.channels[0]);
    expect(ecommerce.channels[0].models).toEqual(["deepseek-v4-pro"]);
    expect(ecommerce.channels[0].modelCosts?.map((item) => item.displayName)).toEqual(["电商识图模型", "电商文案模型"]);
    expect(config.channels[0].models).toEqual(["glm-5.3-flash", "deepseek-v4-pro"]);
    expect(config.channels[0].modelCosts?.map((item) => item.displayName)).toEqual([undefined, undefined]);
});

test("an explicit ecommerce order cannot grant a missing model or alter the global picker", () => {
    const config = directConfig();
    const local = applyCommerceModelOverrides(config, {
        "channelModel:MODEL_000191": { sortOrder: 8 },
        "channelModel:MODEL_000192": { sortOrder: 0 },
        "channelModel:missing": { enabled: true, sortOrder: -1 },
    });
    expect(selectableModelsByCapability(local, "text")).toEqual(["system-zhipu::deepseek-v4-pro", "system-zhipu::glm-5.3-flash"]);
    expect(selectableModelsByCapability(config, "text")).toEqual(["system-zhipu::glm-5.3-flash", "system-zhipu::deepseek-v4-pro"]);
    expect(applyCommerceModelOverrides(config, {})).toBe(config);
});
