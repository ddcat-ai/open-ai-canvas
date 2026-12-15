import { afterEach, expect, test } from "bun:test";
import { getClipWhisper, resetClipWhisper, saveClipWhisper, testClipWhisper } from "../src/services/api/clip-whisper";
import { apiClient } from "../src/services/api/request";

const adapter = apiClient.defaults.adapter;
afterEach(() => {
    apiClient.defaults.adapter = adapter;
});

test("剪辑语音识别配置走独立接口，草稿测试只发一次请求，保存不提交爆款复刻字段", async () => {
    const calls: unknown[] = [];
    const initial = { source: "environment", baseUrl: "", language: "auto", hasEnvironment: true };
    apiClient.defaults.adapter = async (config) => {
        const body = config.data ? JSON.parse(config.data) : null;
        calls.push([config.method, config.url, body]);
        const data = config.method === "post" ? { elapsedMs: 5 } : config.method === "put" ? { ...initial, source: "admin", ...body } : initial;
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data } };
    };
    const base = "/admin/shop-clips/whisper";
    const saved = await getClipWhisper();
    expect(saved).toEqual(initial);
    expect(await testClipWhisper(saved)).toBe(5);
    const draft = { ...saved, baseUrl: " https://speech.example.com ", language: "zh" as const };
    expect(await saveClipWhisper(draft)).toEqual({ ...draft, source: "admin", baseUrl: "https://speech.example.com" });
    expect(await resetClipWhisper()).toEqual(initial);
    expect(calls).toEqual([
        ["get", base, null],
        ["post", base + "/test", { baseUrl: "", language: "auto" }],
        ["put", base, { baseUrl: "https://speech.example.com", language: "zh" }],
        ["delete", base, null],
    ]);
});

test("异常服务响应不会显示为保存或连接成功", async () => {
    apiClient.defaults.adapter = async (config) => ({ config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { source: "other", elapsedMs: -1 } } });
    const input = { baseUrl: "", language: "zh" as const };
    await expect(saveClipWhisper(input)).rejects.toThrow("核对");
    await expect(testClipWhisper(input)).rejects.toThrow("测试结果");
});
