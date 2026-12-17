import { afterEach, expect, test } from "bun:test";
import { apiClient } from "../src/services/api/request";
import { analyzeVideoReplication, createVideoReplicationProject, identifyReplicationProduct, importVideoReplicationLinkStream, startVideoReplication } from "../src/services/api/video-replication";

const adapter = apiClient.defaults.adapter;
const originalFetch = globalThis.fetch;
afterEach(() => {
    apiClient.defaults.adapter = adapter;
    globalThis.fetch = originalFetch;
});

test("商品视频项目 API 使用当前业务信封并传播业务失败", async () => {
    apiClient.defaults.adapter = async (config) => {
        expect(config.url).toBe("/video-replication/projects");
        expect(config.withCredentials).toBe(true);
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, msg: "ok", data: { id: "project-1" } } };
    };
    expect(await createVideoReplicationProject({ title: "商品视频" })).toEqual({ id: "project-1" });
    apiClient.defaults.adapter = async (config) => ({ config, headers: {}, status: 200, statusText: "OK", data: { code: 403, msg: "disabled", reason: "feature_disabled" } });
    await expect(createVideoReplicationProject()).rejects.toMatchObject({ code: 403, reason: "feature_disabled" });
});

for (const status of [503, 504]) {
    test(`商品识别 ${status} 保留局部错误和重试信息，不触发全站维护`, async () => {
        const previous = Object.getOwnPropertyDescriptor(globalThis, "window");
        const browser = new EventTarget();
        let events = 0;
        browser.addEventListener("yingce:maintenance", () => events++);
        Object.defineProperty(globalThis, "window", { configurable: true, value: browser });
        try {
            apiClient.defaults.adapter = async (config) => {
                expect(config.url).toBe("/video-replication/product-identification");
                const response = { config, status, statusText: "Unavailable", headers: { "retry-after": "3" }, data: { code: status, msg: "识别暂不可用", reason: "identification_unavailable" } };
                if (status === 503) throw { isAxiosError: true, response };
                return response;
            };
            const call = identifyReplicationProduct({ kind: "product", resourceId: "item" }, new AbortController().signal);
            await expect(call).rejects.toMatchObject({ status, code: status, message: "识别暂不可用", reason: "identification_unavailable", retryable: true, retryAfterMs: 3000 });
            expect(events).toBe(0);
        } finally {
            if (previous) Object.defineProperty(globalThis, "window", previous);
            else Reflect.deleteProperty(globalThis, "window");
        }
    });
}

test("复刻与单独分析都传递已确认的分析费上限，涨价时保留重新确认原因", async () => {
    const calls: Array<[string | undefined, unknown]> = [];
    apiClient.defaults.adapter = async (config) => {
        calls.push([config.url, JSON.parse(config.data)]);
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 409, msg: "请重新确认", reason: "analysis_price_changed" } };
    };
    const input = { segmentSeconds: 5, keepOriginalAudio: false, estimatedCredits: 10, maxAnalysisMicrocredits: 500000 };
    await expect(startVideoReplication("p/1", input)).rejects.toMatchObject({ code: 409, reason: "analysis_price_changed" });
    await expect(analyzeVideoReplication("p/1", 0)).rejects.toMatchObject({ code: 409, reason: "analysis_price_changed" });
    expect(calls).toEqual([
        ["/video-replication/projects/p%2F1/start", input],
        ["/video-replication/projects/p%2F1/analyze", { maxAnalysisMicrocredits: 0 }],
    ]);
});

test("商品视频链接 SSE 可读取跨字节分块的阶段与最终结果", async () => {
    const controller = new AbortController();
    globalThis.fetch = (async (url, init) => {
        expect(String(url)).toBe("/api/video-replication/projects/p%2F1/link/stream");
        expect(init?.credentials).toBe("include");
        expect(init?.signal).toBe(controller.signal);
        expect(JSON.parse(String(init?.body))).toEqual({ url: "https://example.com/video" });
        const bytes = new TextEncoder().encode('event: stage\ndata: {"stage":"parsing","message":"正在解析"}\n\nevent: result\ndata: {"result":{"resourceId":"resource-1"}}\n\n');
        return new Response(
            new ReadableStream({
                start(stream) {
                    for (let i = 0; i < bytes.length; i += 7) stream.enqueue(bytes.slice(i, i + 7));
                    stream.close();
                },
            }),
            { headers: { "Content-Type": "text/event-stream" } },
        );
    }) as typeof fetch;
    const stages: string[] = [];
    const result = await importVideoReplicationLinkStream("p/1", "https://example.com/video", (progress) => stages.push(progress.message || ""), controller.signal);
    expect(stages).toEqual(["正在解析"]);
    expect(result.resourceId).toBe("resource-1");
});

test("商品视频链接 SSE 保留错误码与重试标志", async () => {
    globalThis.fetch = (async () => new Response('event: error\ndata: {"error":{"code":"parser_busy","message":"稍后重试","retryable":true,"status":503}}\n\n', { headers: { "Content-Type": "text/event-stream" } })) as typeof fetch;
    await expect(importVideoReplicationLinkStream("p", "url", () => {})).rejects.toMatchObject({ reason: "parser_busy", retryable: true, status: 503 });
});
