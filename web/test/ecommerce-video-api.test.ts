import { afterEach, expect, test } from "bun:test";
import { apiClient } from "../src/services/api/request";
import { createVideoReplicationProject, importVideoReplicationLinkStream } from "../src/services/api/video-replication";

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
