import { afterEach, expect, test } from "bun:test";
import { getClipASR, resetClipASR, saveClipASR } from "../src/services/api/clip-asr";
import { apiClient } from "../src/services/api/request";

const adapter = apiClient.defaults.adapter;
afterEach(() => {
    apiClient.defaults.adapter = adapter;
});

test("剪辑独立选择系统 ASR 模型，仅保存渠道模型 ID 和语言", async () => {
    const calls: unknown[] = [];
    const initial = { source: "none", channelModelId: "", language: "auto", models: [{ id: "existing-model", label: "系统渠道 / 转写模型" }] };
    apiClient.defaults.adapter = async (config) => {
        const body = config.data ? JSON.parse(config.data) : null;
        calls.push([config.method, config.url, body]);
        const data = config.method === "put" ? { ...initial, source: "admin", ...body } : initial;
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data } };
    };
    const base = "/admin/shop-clips/asr";
    const saved = await getClipASR();
    expect(saved).toEqual(initial);
    const draft = { ...saved, channelModelId: "existing-model", language: "zh" as const };
    expect(await saveClipASR(draft)).toEqual({ ...draft, source: "admin" });
    expect(await resetClipASR()).toEqual(initial);
    expect(calls).toEqual([
        ["get", base, null],
        ["put", base, { channelModelId: "existing-model", language: "zh" }],
        ["delete", base, null],
    ]);
});

test("缺失模型目录的响应不能视作成功", async () => {
    apiClient.defaults.adapter = async (config) => ({ config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { source: "admin", language: "zh", channelModelId: "existing-model" } } });
    const input = { channelModelId: "existing-model", language: "zh" as const };
    await expect(saveClipASR(input)).rejects.toThrow("核对");
});
