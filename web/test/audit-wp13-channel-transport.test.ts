import { afterAll, describe, expect, test } from "bun:test";

import { createChannelTransport } from "@/services/api/channel-transport";
import { pollGeminiVeoTask } from "@/services/api/video-provider-gemini";
import { videoResponseTools } from "@/services/api/video-response";

/** 上游（渠道 baseUrl）与结果主机分别监听不同端口，用来构造跨源与同源两种情况。 */
type RecordingServer = { port: number; received: { key: string | null; hits: number }; stop: () => void };

function serveRecordingVideo(): RecordingServer {
    const received: { key: string | null; hits: number } = { key: null, hits: 0 };
    const server = Bun.serve({
        port: 0,
        fetch(request) {
            received.key = request.headers.get("x-goog-api-key");
            received.hits += 1;
            return new Response(new Uint8Array([0, 1, 2, 3]), { headers: { "content-type": "video/mp4" } });
        },
    });
    return { port: server.port, received, stop: () => void server.stop(true) };
}

const upstream = serveRecordingVideo();
const external = serveRecordingVideo();

afterAll(() => {
    upstream.stop();
    external.stop();
});

function transportFor(baseUrl: string, apiKey = "channel-key") {
    return createChannelTransport({ baseUrl, apiKey, apiFormat: "gemini" });
}

describe("channel transport external blob download", () => {
    test("drops caller headers when the result URL is on another origin", async () => {
        external.received.key = null;
        external.received.hits = 0;
        await transportFor(`http://127.0.0.1:${upstream.port}/v1`).getExternalBlob(`http://127.0.0.1:${external.port}/video.mp4`, {
            "x-goog-api-key": "channel-key",
        });

        expect(external.received.hits).toBe(1);
        expect(external.received.key).toBeNull();
    });

    test("keeps caller headers when the result URL shares the upstream origin", async () => {
        external.received.key = null;
        external.received.hits = 0;
        await transportFor(`http://127.0.0.1:${external.port}/v1`).getExternalBlob(`http://127.0.0.1:${external.port}/video.mp4`, {
            "x-goog-api-key": "channel-key",
        });

        expect(external.received.hits).toBe(1);
        expect(external.received.key).toBe("channel-key");
    });

    test("drops caller headers for system proxy channels without a resolvable upstream origin", async () => {
        external.received.key = null;
        external.received.hits = 0;
        await transportFor("/api/ai/system/gemini").getExternalBlob(`http://127.0.0.1:${external.port}/video.mp4`, { "x-goog-api-key": "channel-key" });

        expect(external.received.hits).toBe(1);
        expect(external.received.key).toBeNull();
    });

    test("downloads without headers when the caller supplies none", async () => {
        external.received.key = null;
        external.received.hits = 0;
        await transportFor(`http://127.0.0.1:${upstream.port}/v1`).getExternalBlob(`http://127.0.0.1:${external.port}/video.mp4`);

        expect(external.received.hits).toBe(1);
        expect(external.received.key).toBeNull();
    });
});

describe("gemini veo poll", () => {
    test("hands the channel key to the transport for the external download only", async () => {
        const downloads: Array<{ url: string; headers?: Record<string, string> }> = [];
        const polls: string[] = [];
        const transport = {
            apiUrl: (path: string) => path,
            post: async () => ({}),
            postForm: async () => ({}),
            get: async (url: string) => {
                polls.push(url);
                return { done: true, response: { generateVideoResponse: { generatedSamples: [{ video: { uri: "https://cdn.example/video.mp4" } }] } } };
            },
            getBlob: async () => new Blob(),
            getExternalBlob: async (url: string, headers?: Record<string, string>) => {
                downloads.push({ url, headers });
                return new Blob([new Uint8Array([0, 1, 2, 3])], { type: "video/mp4" });
            },
        };
        const config = { baseUrl: "https://generativelanguage.googleapis.com", apiKey: "veo-key", model: "veo-3" } as never;

        const state = await pollGeminiVeoTask({ transport, response: videoResponseTools }, config, { id: "operations/op-1", provider: "gemini-veo", model: "veo-3" });

        expect(state.status).toBe("completed");
        expect(polls).toEqual(["https://generativelanguage.googleapis.com/v1beta/operations/op-1"]);
        expect(downloads).toEqual([{ url: "https://cdn.example/video.mp4", headers: { "x-goog-api-key": "veo-key" } }]);
    });
});
