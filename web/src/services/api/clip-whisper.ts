import { http } from "./request";

export const clipLanguages = {
    auto: "自动识别",
    zh: "中文",
    en: "英语",
    ja: "日语",
    ko: "韩语",
    fr: "法语",
    de: "德语",
    es: "西班牙语",
    pt: "葡萄牙语",
    ru: "俄语",
    it: "意大利语",
    th: "泰语",
    vi: "越南语",
    id: "印尼语",
    ms: "马来语",
    ar: "阿拉伯语",
} as const;

export type ClipWhisperInput = { baseUrl: string; language: keyof typeof clipLanguages };
export type ClipWhisperStatus = ClipWhisperInput & { source: "environment" | "admin" | "none"; hasEnvironment: boolean };

const base = "/admin/shop-clips/whisper";

function status(data: ClipWhisperStatus) {
    if (typeof data?.baseUrl !== "string" || !Object.hasOwn(clipLanguages, data.language) || typeof data.hasEnvironment !== "boolean" || !["admin", "environment", "none"].includes(data.source)) {
        throw new Error("未能核对剪辑语音识别配置，请刷新后重试");
    }
    return data;
}

export const getClipWhisper = (signal?: AbortSignal) => http.get<ClipWhisperStatus>(base, { signal }).then(status);
export const saveClipWhisper = ({ baseUrl, language }: ClipWhisperInput) => http.put<ClipWhisperStatus>(base, { baseUrl: baseUrl.trim(), language }).then(status);
export const resetClipWhisper = () => http.delete<ClipWhisperStatus>(base).then(status);
export async function testClipWhisper({ baseUrl, language }: ClipWhisperInput) {
    const result = await http.post<{ elapsedMs: number }>(base + "/test", { baseUrl: baseUrl.trim(), language }, { timeout: 15000 });
    if (!Number.isFinite(result?.elapsedMs) || result.elapsedMs < 0) throw new Error("未收到有效的 Whisper 测试结果");
    return result.elapsedMs;
}
