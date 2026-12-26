import { describe, expect, test } from "bun:test";

import { createModelChannel, defaultConfig, encodeChannelModel, resolveModelChannel, resolveModelRequestConfig } from "../src/stores/use-config-store";

describe("audit M097 model channel resolution", () => {
    const first = createModelChannel({ id: "first", name: "第一渠道", baseUrl: "https://first.example.test", apiKey: "first-key", models: ["model-a"] });
    const second = createModelChannel({ id: "second", name: "第二渠道", baseUrl: "https://second.example.test", apiKey: "second-key", models: ["model-b"] });
    const config = { ...defaultConfig, channels: [first, second], model: encodeChannelModel("first", "model-a") };

    test("渠道已删除时不会回落到其它渠道", () => {
        const value = encodeChannelModel("deleted-channel", "model-a");
        const channel = resolveModelChannel(config, value);
        expect(channel.id).not.toBe("first");
        expect(channel.id).not.toBe("second");
        expect(channel.id).toBe("deleted-channel");
        expect(channel.apiKey).toBe("");
        const requestConfig = resolveModelRequestConfig(config, value);
        expect(requestConfig.apiKey).toBe("");
        expect(requestConfig.baseUrl).not.toBe(first.baseUrl);
    });

    test("不含 channelId 的旧值仍按模型名匹配渠道", () => {
        expect(resolveModelChannel(config, "model-b").id).toBe("second");
    });
});
