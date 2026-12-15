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

export type ClipASRInput = { channelModelId: string; language: keyof typeof clipLanguages };
export type ClipASRStatus = ClipASRInput & {
    source: "admin" | "inherited" | "none" | "unavailable";
    models: Array<{ id: string; label: string }>;
};

const base = "/admin/shop-clips/asr";

function status(data: ClipASRStatus) {
    if (
        typeof data?.channelModelId !== "string" ||
        !Object.hasOwn(clipLanguages, data.language) ||
        !["admin", "inherited", "none", "unavailable"].includes(data.source) ||
        !Array.isArray(data.models) ||
        !data.models.every((item) => typeof item?.id === "string" && typeof item.label === "string")
    ) {
        throw new Error("未能核对剪辑语音识别配置，请刷新后重试");
    }
    return data;
}

export const getClipASR = (signal?: AbortSignal) => http.get<ClipASRStatus>(base, { signal }).then(status);
export const saveClipASR = ({ channelModelId, language }: ClipASRInput) => http.put<ClipASRStatus>(base, { channelModelId, language }).then(status);
export const resetClipASR = () => http.delete<ClipASRStatus>(base).then(status);
