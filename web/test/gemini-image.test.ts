import { describe, expect, spyOn, test } from "bun:test";
import axios from "axios";

import { buildGeminiImageGenerationConfig, parseGeminiImageDataUrl } from "../src/lib/gemini-image";
import { defaultModelCapabilityConfig } from "../src/lib/model-capabilities";
import { testChannelModelConnection } from "../src/lib/model-connection-test";
import { parseGeminiInteractionImages } from "../src/services/api/image-response";
import { createModelChannel } from "../src/stores/use-config-store";

describe("Gemini Images request helpers", () => {
    test("自定义渠道连接测试按能力选择 Interactions 并原样发送别名", async () => {
        const model = "gateway/art-v2";
        const capabilityConfig = defaultModelCapabilityConfig("gemini-image", model);
        capabilityConfig.image!.interactions = { supported: true };
        const channel = createModelChannel({
            id: "test",
            baseUrl: "https://example.com/gateway/v1beta",
            apiKey: "test",
            models: [model],
            modelCosts: [{ model, capability: "image", protocol: "gemini-image", capabilityConfig, billingMode: "fixed_request", unitPriceMicrocredits: 0 }],
        });
        const send = spyOn(axios, "request").mockResolvedValue({ data: { status: "completed", steps: [{ type: "model_output", content: [{ type: "image", data: "QUJD" }] }] } });
        try {
            expect(await testChannelModelConnection(channel, model, "image", "gemini-image")).toBe("图片生成正常");
            expect(send).toHaveBeenCalledTimes(1);
            const request = send.mock.calls[0][0];
            expect(request.url).toEndWith("/ai/custom");
            expect(request.headers?.["x-canvas-upstream-url"]).toBe("https://example.com/gateway/v1beta/interactions");
            expect(request.headers?.["x-canvas-upstream-format"]).toBe("gemini");
            expect(request.data).toMatchObject({ model, response_format: { type: "image" } });
        } finally {
            send.mockRestore();
        }
    });

    test("关闭 Interactions 时自定义渠道连接测试继续使用 generateContent", async () => {
        const model = "gemini-2.5-flash-image";
        const capabilityConfig = defaultModelCapabilityConfig("gemini-image", model);
        capabilityConfig.image!.interactions = { supported: false };
        const channel = createModelChannel({
            id: "test-std",
            baseUrl: "https://example.com/gateway/v1beta",
            apiKey: "test",
            models: [model],
            modelCosts: [{ model, capability: "image", protocol: "gemini-image", capabilityConfig, billingMode: "fixed_request", unitPriceMicrocredits: 0 }],
        });
        const send = spyOn(axios, "request").mockResolvedValue({ data: { candidates: [{ content: { parts: [{ inlineData: { mimeType: "image/png", data: "QUJD" } }] } }] } });
        try {
            expect(await testChannelModelConnection(channel, model, "image", "gemini-image")).toBe("图片生成正常");
            const request = send.mock.calls[0][0];
            expect(request.headers?.["x-canvas-upstream-url"]).toBe(`https://example.com/gateway/v1beta/models/${model}:generateContent`);
            expect(request.headers?.["x-canvas-upstream-format"]).toBe("gemini");
        } finally {
            send.mockRestore();
        }
    });

    test("Interactions 只提取模型输出并保留上游错误与后端业务信封错误", () => {
        const images = parseGeminiInteractionImages({
            steps: [
                { type: "user_input", content: [{ type: "image", data: "QUJD" }] },
                { type: "model_output", content: [{ type: "image", data: "REVG", mime_type: "image/png" }] },
                { type: "model_output", content: [{ type: "image", data: "R0hJ", mime_type: "image/png" }] },
            ],
        });
        expect(images.map((image) => image.dataUrl)).toEqual(["data:image/png;base64,REVG", "data:image/png;base64,R0hJ"]);
        expect(() => parseGeminiInteractionImages({ status: "failed", error: { message: "upstream error" } })).toThrow("upstream error");
        expect(() => parseGeminiInteractionImages({ status: "in_progress", steps: [] })).toThrow("Gemini 图片生成未完成（in_progress）");
        expect(() => parseGeminiInteractionImages({ code: 40301, msg: "自定义渠道请求被拒绝" } as never)).toThrow("自定义渠道请求被拒绝");
    });

    test("拆分参考图 data URL 时使用真实 MIME 和裸 base64", () => {
        expect(parseGeminiImageDataUrl("data:image/jpeg;base64,aGVsbG8=")).toEqual({ mimeType: "image/jpeg", data: "aGVsbG8=" });
    });

    test("拒绝空图和非图片 data URL，避免把错误参考图发给 Gemini", () => {
        expect(() => parseGeminiImageDataUrl("")).toThrow("未得到有效的 image data URL");
        expect(() => parseGeminiImageDataUrl("data:text/plain;base64,aGVsbG8=")).toThrow("MIME 类型无效");
    });

    test("分辨率优先于质量且与思考等级独立，auto 保留旧质量映射", () => {
        expect(buildGeminiImageGenerationConfig("16:9", "high", "low", "1K")).toEqual({
            responseModalities: ["TEXT", "IMAGE"],
            imageConfig: { aspectRatio: "16:9", imageSize: "1K" },
            thinkingConfig: { thinkingLevel: "LOW" },
        });
        expect(buildGeminiImageGenerationConfig("auto", "medium", "HIGH", "auto")).toEqual({
            responseModalities: ["TEXT", "IMAGE"],
            imageConfig: { imageSize: "2K" },
            thinkingConfig: { thinkingLevel: "HIGH" },
        });
        expect(buildGeminiImageGenerationConfig("auto", "auto", "auto", "auto")).toEqual({ responseModalities: ["TEXT", "IMAGE"] });
    });

    test("把统一图片选项映射到 Gemini imageConfig", () => {
        expect(buildGeminiImageGenerationConfig("16:9", "high")).toEqual({
            responseModalities: ["TEXT", "IMAGE"],
            imageConfig: { aspectRatio: "16:9", imageSize: "4K" },
        });
        expect(buildGeminiImageGenerationConfig("auto", "auto")).toEqual({ responseModalities: ["TEXT", "IMAGE"] });
    });
});
