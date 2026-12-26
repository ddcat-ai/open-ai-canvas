import { afterEach, describe, expect, spyOn, test } from "bun:test";
import axios from "axios";

import { requestAudioGeneration } from "../src/services/api/audio";
import { createModelChannel, defaultConfig, encodeChannelModel } from "../src/stores/use-config-store";

function audioConfig(interfaceType: string) {
    const channel = createModelChannel({ id: `audio-${interfaceType}`, name: "Audio", baseUrl: "https://example.com", apiKey: "test-key", interfaceType: interfaceType as never, models: ["audio-test"] });
    const model = encodeChannelModel(channel.id, "audio-test");
    return { ...defaultConfig, channels: [channel], model, audioModel: model };
}

function canceledError() {
    const error = new Error("canceled") as Error & { code?: string };
    error.code = "ERR_CANCELED";
    return error;
}

describe("audit M100 audio abort semantics", () => {
    afterEach(() => {
        axios.request.mockRestore();
    });

    test("已取消的 OpenAI 音频请求保留 AbortError 语义", async () => {
        const controller = new AbortController();
        controller.abort();
        const request = spyOn(axios, "request").mockImplementation(async (config) => {
            if (config.signal?.aborted) throw canceledError();
            throw new Error("意外请求");
        });
        const error = await requestAudioGeneration(audioConfig("openai-audio"), "测试音频", { signal: controller.signal }).catch((reason) => reason);
        expect(error).toBeInstanceOf(DOMException);
        expect((error as DOMException).name).toBe("AbortError");
        expect(request).toHaveBeenCalledTimes(1);
    });

    test("已取消的 MiniMax 音频请求保留 AbortError 语义", async () => {
        const controller = new AbortController();
        controller.abort();
        spyOn(axios, "request").mockImplementation(async (config) => {
            if (config.signal?.aborted) throw canceledError();
            throw new Error("意外请求");
        });
        const error = await requestAudioGeneration(audioConfig("minimax-speech"), "测试音频", { signal: controller.signal }).catch((reason) => reason);
        expect(error).toBeInstanceOf(DOMException);
        expect((error as DOMException).name).toBe("AbortError");
    });
});
