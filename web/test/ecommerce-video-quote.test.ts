import { afterEach, expect, test } from "bun:test";
import { defaultModelCapabilityConfig } from "../src/lib/model-capabilities";
import { quoteReplicationTasks } from "../src/pages/ecommerce/video/replication-quote";
import { apiClient } from "../src/services/api/request";
import { createModelChannel, defaultConfig } from "../src/stores/use-config-store";

const adapter = apiClient.defaults.adapter;
afterEach(() => {
    apiClient.defaults.adapter = adapter;
});

function fixture() {
    const capabilityConfig = defaultModelCapabilityConfig();
    const video = capabilityConfig.video!;
    video.operations = ["reference_to_video"];
    video.duration = { selection: "enum", values: [5, 10], default: 5 };
    video.references.maxImages = 3;
    video.references.maxVideos = 1;
    video.references.maxAudios = 1;
    video.generateAudio = { supported: true, default: true };
    video.watermark = { supported: true, default: true };
    const channel = createModelChannel({ id: "system-video", scope: "system", models: ["video"], modelCosts: [{ model: "video", capability: "video", capabilityConfig, billingMode: "per_second", unitPriceMicrocredits: 1_000_000 }] });
    return { ...defaultConfig, channels: [channel], videoModel: "system-video::video", videoGenerateAudio: "true", videoWatermark: "true" };
}

test("商品视频按不同分段报价后求和，提交声音与水印覆盖其他入口配置", async () => {
    const requests: any[] = [];
    apiClient.defaults.adapter = async (config) => {
        const body = JSON.parse(config.data);
        requests.push(body);
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, msg: "ok", data: { quote: { amountMicrocredits: Number(body.intent.options.videoSeconds) * 1_000_000, estimated: true } } } };
    };
    const result = await quoteReplicationTasks({ config: fixture(), model: "system-video::video", seconds: [5, 10, 5], referenceCount: 2, referenceMode: "reference", referenceVideo: true, audioCount: 1, generateAudio: false });
    expect(result).toEqual({ credits: 20, estimated: true, usage: false });
    expect(requests).toHaveLength(2);
    for (const request of requests) {
        expect(request).toMatchObject({ channelId: "system-video", modelKey: "video", intent: { inputs: { image: 2, video: 1, audio: 1 }, options: { videoGenerateAudio: false, videoWatermark: false } } });
        expect(request.intent.referenceVideoDurationsMs).toEqual([Number(request.intent.options.videoSeconds) * 1000]);
    }
});

test("商品视频报价保留业务错误，不把失败当作零积分", async () => {
    apiClient.defaults.adapter = async (config) => ({ config, headers: {}, status: 200, statusText: "OK", data: { code: 403, msg: "unavailable", reason: "model_unavailable" } });
    await expect(quoteReplicationTasks({ config: fixture(), model: "system-video::video", seconds: [5], referenceCount: 1, referenceMode: "reference", generateAudio: true })).rejects.toMatchObject({ code: 403, reason: "model_unavailable" });
});
