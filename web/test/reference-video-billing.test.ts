import { describe, expect, test } from "bun:test";
import { systemChannelModelChannels } from "../src/lib/user-session";

import { modelQuoteDescription, referenceVideoQuoteBreakdown, requestCreditCost, systemModelQuoteRequest, videoReferenceInput } from "../src/lib/model-pricing";
import { splitCreationAttachments, creationAttachmentFromVideo } from "../src/pages/create/creation-assets";
import { connectionInputSummary } from "../src/lib/canvas/canvas-connection-policy";
import { createModelChannel, defaultConfig, normalizeConfigSnapshot, type AiConfig } from "../src/stores/use-config-store";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

const tier = (prices: { reference?: number } = {}) => ({
    selector: {},
    resolution: "*",
    videoSeconds: 0,
    billingMode: "per_second" as const,
    unitPriceMicrocredits: 1_000_000,
    inputTokenPriceMicrocredits: 0,
    outputTokenPriceMicrocredits: 0,
    cachedTokenPriceMicrocredits: 0,
    referenceVideoUnitPriceMicrocredits: prices.reference ?? 0,
});

describe("reference video billing labels", () => {
    test("输入免费时保留时长和估算提示", () => {
        for (const estimated of [true, false]) {
            const label = referenceVideoQuoteBreakdown({ count: 1, billed: true, inputFree: true, generatedSeconds: 5, referenceSeconds: 8, billedSeconds: 8, estimated });
            expect(label).toContain("参考视频输入免费");
            expect(label).not.toContain("另计费");
            expect(label.includes("预估")).toBe(estimated);
        }
    });
    test("describes the quote composition", () => {
        expect(referenceVideoQuoteBreakdown({ count: 1, billed: true, generatedSeconds: 5, referenceSeconds: 7.2, billedSeconds: 8, estimated: false })).toBe("生成 5 秒 + 参考视频 8 秒（参考视频另计费）");
        expect(referenceVideoQuoteBreakdown({ count: 1, billed: false, generatedSeconds: 5, referenceSeconds: 8, billedSeconds: 0, estimated: false })).toBe("生成 5 秒 + 参考视频 8 秒（参考视频不计费）");
        expect(referenceVideoQuoteBreakdown({ count: 2, billed: false, generatedSeconds: 5, referenceSeconds: 0, billedSeconds: 0, estimated: false })).toBe("生成 5 秒 + 参考视频 2 个（参考视频不计费）");
        expect(referenceVideoQuoteBreakdown({ count: 1, billed: true, generatedSeconds: 5, referenceSeconds: 15, billedSeconds: 0, estimated: true })).toContain("按 15 秒预估");
        expect(referenceVideoQuoteBreakdown(undefined)).toBe("");
        const tokens = modelQuoteDescription({
            logicalModelId: "",
            billingMode: "token",
            quantity: 356400,
            amountMicrocredits: 9_504_000,
            estimated: true,
            videoTokenEstimate: {
                formulaTokens: 324000,
                inputFormulaTokens: 216000,
                reservedTokens: 356400,
                outputWidth: 1280,
                outputHeight: 720,
                framesPerSecond: 24,
                outputSeconds: 5,
                referenceSeconds: 10,
                referenceDurationEstimated: false,
                dimensionsEstimated: false,
                reservationMarginPercent: 10,
            },
        });
        expect(tokens).toContain("参考输入 216,000，生成输出 108,000");
        expect(tokens).toContain("按估算占比分摊");
        const description = modelQuoteDescription({
            logicalModelId: "",
            billingMode: "per_second",
            quantity: 13,
            amountMicrocredits: 21_000_000,
            estimated: true,
            referenceVideo: { count: 1, billed: true, generatedSeconds: 5, referenceSeconds: 7.2, billedSeconds: 8, estimated: false },
        });
        expect(description).toContain("预计消耗 21 积分；生成 5 秒 + 参考视频 8 秒（参考视频另计费）");
        expect(description).toContain("按上游返回的实际输出结算");
        expect(description).not.toContain("总时长按");
        const inputOnly = modelQuoteDescription({
            logicalModelId: "",
            billingMode: "per_second",
            quantity: 10,
            amountMicrocredits: 10_000_000,
            estimated: true,
            referenceVideo: { count: 1, billed: true, generatedSeconds: 5, referenceSeconds: 5, billedSeconds: 5, estimated: false },
        });
        expect(inputOnly).toContain("预计消耗 10 积分");
        expect(inputOnly).toContain("参考时长以服务端实测为准");
        const fixed = modelQuoteDescription({ logicalModelId: "", billingMode: "fixed_request", quantity: 1, amountMicrocredits: 1_000_000, estimated: false });
        expect(fixed).toBe("本次消耗 1 积分");
    });
});

describe("reference video quote durations", () => {
    const config = (): AiConfig => {
        const channel = createModelChannel({
            id: "system-channel",
            name: "系统渠道",
            scope: "system",
            baseUrl: "/api/system-channel",
            apiKey: "system",
            apiFormat: "openai",
            models: ["video-model"],
            modelCosts: [{ model: "video-model", capability: "video", pricePolicy: "channel", billingMode: "per_second", unitPriceMicrocredits: 1_000_000, referenceVideoBilling: true, logicalPriceTiers: [tier({ reference: 2_000_000 })] }],
        });
        return normalizeConfigSnapshot({ config: { ...defaultConfig, channels: [channel], model: "system-channel::video-model", videoModel: "system-channel::video-model", vquality: "720P", videoSeconds: "5" } }).config;
    };

    test("目录按秒报价和服务端整单取整一致，含禁用参考、免费输入和小数倍率", () => {
        for (const [input, output, enabled, expected, generated] of [
            ["270000005000", "450000005000", true, 495_000_008, 225_000_003],
            ["5000", "5000", true, 8, 3],
            ["1524064320", "6858326475", true, 4_953_228, 3_429_164],
            ["1080000000000", "1800000000000", true, 1_980_000_000, 900_000_000],
            ["0", "450000005000", true, 225_000_003, 225_000_003],
            ["0", "450000005000", false, 225_000_003, 225_000_003],
        ] as const) {
            const sku = { ...tier({ reference: Math.ceil(Number(input) / 10_000) }), id: "sku", unitPriceMicrocredits: Math.ceil(Number(output) / 10_000), videoSecondRates: { input, output } };
            const model = { id: "m", modelKey: "video-model", displayName: "Video", icon: "", capability: "video", priceTiers: [sku], pricingMode: "provider", priceLabel: "", available: true, referenceVideoBilling: enabled };
            const channels = systemChannelModelChannels([{ id: "system-channel", name: "channel", displayName: "channel", models: [model] }]);
            const current = normalizeConfigSnapshot({ config: { ...config(), channels } }).config;
            const options = { channelMode: "remote", model: model.modelKey, modelCosts: current.channels[0].modelCosts, config: current, seconds: 5, capability: "video" as const };
            const requirements = { input: { textCount: 1, characterCount: 0, imageCount: 0, audioCount: 0, videoCount: 2, videoDurationsMs: [3400, 6600] } };
            expect(requestCreditCost({ ...options, requirements })).toBe(expected / 1_000_000);
            expect(requestCreditCost(options)).toBe(generated / 1_000_000);
        }
    });

    test("按秒精确价缺损或多个同价档取整前不同，等待服务端报价", () => {
        const sku = { ...tier({ reference: 1 }), unitPriceMicrocredits: 1, videoSecondRates: { input: "5000", output: "5000" } };
        const cost = { model: "video-model", pricePolicy: "channel" as const, ...sku, referenceVideoBilling: true };
        const input = { textCount: 1, characterCount: 0, imageCount: 0, audioCount: 0, videoCount: 1, videoDurationsMs: [10000] };
        const quote = (...rates: (typeof sku.videoSecondRates)[]) =>
            requestCreditCost({
                channelMode: "remote",
                model: cost.model,
                modelCosts: [{ ...cost, logicalPriceTiers: rates.map((videoSecondRates) => ({ ...sku, videoSecondRates })) }],
                config: config(),
                capability: "video",
                seconds: 5,
                requirements: { input },
            });
        expect(quote(sku.videoSecondRates, sku.videoSecondRates)).toBe(0.000008);
        for (const invalid of ["", "0", "-1", "0.5", "1e4", "10001", "9".repeat(90)]) {
            expect(quote({ input: invalid, output: "5000" })).toBeNull();
            expect(quote({ input: "5000", output: invalid })).toBeNull();
        }
        expect(quote(sku.videoSecondRates, { input: "5001", output: "5000" })).toBeNull();
        expect(quote(sku.videoSecondRates, { input: "5000", output: "4999" })).toBeNull();
    });

    test("a local fallback never quotes only the generated seconds for a split price", () => {
        const sku = { ...tier({ reference: 54_000_000 }), unitPriceMicrocredits: 90_000_000 };
        const cost = { model: "video-model", pricePolicy: "channel" as const, ...sku, referenceVideoBilling: true, logicalPriceTiers: [sku] };
        const options = { channelMode: "remote", model: cost.model, modelCosts: [cost], config: config(), seconds: 5, capability: "video" as const };
        const input = { textCount: 1, characterCount: 0, imageCount: 0, audioCount: 0, videoCount: 2, videoDurationsMs: [3400, 6600] };
        const request = { ...options, requirements: { input } };
        expect(requestCreditCost(options)).toBe(450);
        expect(requestCreditCost(request)).toBe(990);
        expect(requestCreditCost({ ...options, requirements: { input: { ...input, videoDurationsMs: [3400, 6601] } } })).toBe(1044);
        for (const durations of [undefined, [3400], [3400, 0], [0, NaN], [-1, 10000]]) {
            expect(requestCreditCost({ ...options, requirements: { input: { ...input, videoDurationsMs: durations } } })).toBeNull();
        }
        expect(requestCreditCost({ ...request, modelCosts: [{ ...cost, referenceVideoBilling: false }] })).toBe(450);
        expect(requestCreditCost({ ...request, modelCosts: [{ ...cost, referenceVideoBilling: undefined }] })).toBeNull();
        expect(requestCreditCost({ ...request, modelCosts: [{ ...cost, logicalPriceTiers: [sku, { ...sku, referenceVideoUnitPriceMicrocredits: 1 }] }] })).toBeNull();
        expect(requestCreditCost({ ...request, modelCosts: [{ ...cost, logicalPriceTiers: [{ ...sku, referenceVideoUnitPriceMicrocredits: 0 }] }] })).toBe(450);
        expect(requestCreditCost({ ...request, modelCosts: [{ ...cost, logicalPriceTiers: [{ ...sku, referenceVideoUnitPriceMicrocredits: undefined }] }] })).toBeNull();
        expect(requestCreditCost({ ...request, modelCosts: [{ ...cost, logicalPriceTiers: [{ ...sku, billingMode: "fixed_request" }] }] })).toBe(90);
        expect(requestCreditCost({ ...request, modelCosts: [{ ...cost, logicalPriceTiers: [{ ...sku, billingMode: "token" }] }] })).toBeNull();
        expect(requestCreditCost({ ...request, modelCosts: [{ ...cost, pricePolicy: "unified" }] })).toBe(450);
        expect(requestCreditCost({ ...request, modelCosts: [{ ...cost, pricePolicy: undefined }] })).toBeNull();
    });

    test("creation uploads preserve known reference durations and mark unknown video positions", () => {
        const video = (durationMs?: number) => creationAttachmentFromVideo(new File([], "test.mp4", { type: "video/mp4" }), { storageKey: "resource:v", url: "/v", mimeType: "video/mp4", bytes: 42, durationMs });
        const request = (ms?: number) => {
            const videos = splitCreationAttachments([video(2750), video(ms)]).referenceVideos;
            const input = { textCount: 1, characterCount: 0, imageCount: 0, audioCount: 0, ...videoReferenceInput(videos) };
            return systemModelQuoteRequest(config(), "system-channel::video-model", "video", { input })?.intent;
        };
        expect(request(7250)?.referenceVideoDurationsMs).toEqual([2750, 7250]);
        expect(request()?.inputs?.video).toBe(2);
        expect(request()?.referenceVideoDurationsMs).toEqual([2750, 0]);
    });

    test("canvas quotes retain known durations without treating unknown clips as free", () => {
        const nodes = [
            { id: "target", type: CanvasNodeType.Video, metadata: {} },
            { id: "v1", type: CanvasNodeType.Video, metadata: { durationMs: 3_000 } },
            { id: "v2", type: CanvasNodeType.Video, metadata: { durationMs: 4_500 } },
        ] as unknown as CanvasNodeData[];
        const connections = [
            { id: "c1", fromNodeId: "v1", toNodeId: "target" },
            { id: "c2", fromNodeId: "v2", toNodeId: "target" },
        ] as never;
        const input = connectionInputSummary("target", nodes, connections);
        expect(input.videoDurationsMs).toEqual([3_000, 4_500]);
        const request = systemModelQuoteRequest(config(), "system-channel::video-model", "video", { capability: "video", input, videoSeconds: "5" });
        expect(request?.intent.inputs?.video).toBe(2);
        expect(request?.intent.referenceVideoDurationsMs).toEqual([3_000, 4_500]);

        const unknown = systemModelQuoteRequest(config(), "system-channel::video-model", "video", { capability: "video", input: { ...input, videoDurationsMs: [3_000, 0] }, videoSeconds: "5" });
        expect(unknown?.intent.referenceVideoDurationsMs).toEqual([3000, 0]);
        const partial = systemModelQuoteRequest(config(), "system-channel::video-model", "video", { input: { ...input, videoDurationsMs: [0, 20000] } });
        expect(partial?.intent.referenceVideoDurationsMs).toEqual([0, 20000]);
        const description = referenceVideoQuoteBreakdown({ count: 2, billed: true, generatedSeconds: 5, referenceSeconds: 20, billedSeconds: 20, estimated: true });
        expect(description).toContain("按 20 秒预估");
        expect(description).not.toContain("15 秒");
    });
});
