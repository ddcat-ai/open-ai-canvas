import { doubaoAudioVoiceOptions, doubaoDefaultAudioVoice } from "@/lib/doubao-audio-voices";
import { mimoTtsReferenceMimeType } from "@/lib/mimo-tts";
import { modelOptionName } from "@/stores/config-model-options";
import { resolveModelRequestConfig } from "@/stores/use-config-store";
import type { AiConfig } from "@/stores/use-config-store";

export { doubaoAudioVoiceOptions, doubaoDefaultAudioVoice };

export const openAIAudioVoiceOptions = [
    { value: "alloy", label: "Alloy" },
    { value: "ash", label: "Ash" },
    { value: "ballad", label: "Ballad" },
    { value: "coral", label: "Coral" },
    { value: "echo", label: "Echo" },
    { value: "fable", label: "Fable" },
    { value: "nova", label: "Nova" },
    { value: "onyx", label: "Onyx" },
    { value: "sage", label: "Sage" },
    { value: "shimmer", label: "Shimmer" },
    { value: "verse", label: "Verse" },
    { value: "marin", label: "Marin" },
    { value: "cedar", label: "Cedar" },
];

// MiMo 预置 TTS 只认识自己的音色；宿主默认的 alloy 等 OpenAI 音色会被插件归一为 mimo_default。
export const mimoAudioVoiceOptions = [
    { value: "mimo_default", label: "默认（冰糖 / Mia）" },
    { value: "冰糖", label: "冰糖" },
    { value: "茉莉", label: "茉莉" },
    { value: "苏打", label: "苏打" },
    { value: "白桦", label: "白桦" },
    { value: "Mia", label: "Mia" },
    { value: "Chloe", label: "Chloe" },
    { value: "Milo", label: "Milo" },
    { value: "Dean", label: "Dean" },
];

export const mimoAudioFormatOptions = [
    { value: "wav", label: "WAV" },
    { value: "mp3", label: "MP3" },
];

export const miniMaxAudioVoiceOptions = [
    { value: "male-qn-qingse", label: "青涩青年" },
    { value: "male-qn-jingying", label: "精英青年" },
    { value: "male-qn-badao", label: "霸道青年" },
    { value: "male-qn-daxuesheng", label: "青年大学生" },
    { value: "female-shaonv", label: "少女" },
    { value: "female-yujie", label: "御姐" },
    { value: "female-chengshu", label: "成熟女性" },
    { value: "female-tianmei", label: "甜美女性" },
];

export const qwenAudioVoiceOptions = [
    { value: "longanhuan_v3.1", label: "龙安欢 · 女 · 多语种" },
    { value: "xunanchuan_v3.1", label: "许南川 · 男 · 多语种" },
    { value: "anmingyuan_v3.1", label: "安明远 · 男 · 自然旁白" },
    { value: "yuxiaoyun_v3.1", label: "于小云 · 女 · 亲切自然" },
    { value: "huozhuoshi_v3.1", label: "霍拙石 · 男 · 清亮旁白" },
    { value: "longsanshu_v3.1", label: "龙三叔 · 男 · 沉稳有声书" },
];

export const qwenDefaultAudioVoice = "longanhuan_v3.1";

export const doubaoAudioLanguageOptions = [
    { value: "", label: "自动识别" },
    { value: "zh-cn", label: "中文（普通话）" },
    { value: "en", label: "英语" },
    { value: "ja", label: "日语" },
    { value: "es-mx", label: "西班牙语（墨西哥）" },
    { value: "id", label: "印尼语" },
    { value: "pt-br", label: "葡萄牙语（巴西）" },
    { value: "pt", label: "葡萄牙语" },
    { value: "ko", label: "韩语" },
    { value: "it", label: "意大利语" },
    { value: "de", label: "德语" },
    { value: "fr", label: "法语" },
    { value: "th", label: "泰语" },
    { value: "vi", label: "越南语" },
    { value: "ru", label: "俄语" },
    { value: "fil", label: "菲律宾语" },
    { value: "ms", label: "马来语" },
    { value: "ar", label: "阿拉伯语" },
    { value: "pl", label: "波兰语" },
    { value: "tr", label: "土耳其语" },
    { value: "sv", label: "瑞典语" },
    { value: "nl", label: "荷兰语" },
    { value: "no", label: "挪威语" },
    { value: "uk", label: "乌克兰语" },
    { value: "fi", label: "芬兰语" },
    { value: "da", label: "丹麦语" },
    { value: "cs", label: "捷克语" },
    { value: "hu", label: "匈牙利语" },
    { value: "el", label: "希腊语" },
    { value: "ro", label: "罗马尼亚语" },
    { value: "hi", label: "印地语" },
    { value: "es-es", label: "西班牙语（西班牙）" },
];

export const doubaoAudioDialectOptions = [
    { value: "", label: "自动" },
    { value: "beijing", label: "北京话" },
    { value: "dongbei", label: "东北话" },
    { value: "henan", label: "河南话" },
    { value: "shaanxi", label: "陕西话" },
    { value: "shanghai", label: "上海话" },
    { value: "sichuan", label: "四川话" },
    { value: "tianjin", label: "天津话" },
    { value: "yue", label: "粤语" },
];

export const openAIAudioFormatOptions = [
    { value: "mp3", label: "MP3" },
    { value: "wav", label: "WAV" },
    { value: "opus", label: "Opus" },
    { value: "aac", label: "AAC" },
    { value: "flac", label: "FLAC" },
    { value: "pcm", label: "PCM" },
];

export const doubaoAudioFormatOptions = [
    { value: "mp3", label: "MP3" },
    { value: "wav", label: "WAV" },
    { value: "ogg_opus", label: "OGG Opus" },
    { value: "pcm", label: "PCM" },
];

export const miniMaxAudioFormatOptions = [
    { value: "mp3", label: "MP3" },
    { value: "wav", label: "WAV" },
    { value: "flac", label: "FLAC" },
    { value: "pcm", label: "PCM" },
];

export const qwenAudioFormatOptions = openAIAudioFormatOptions.filter((item) => ["mp3", "wav", "opus"].includes(item.value));

export function isDoubaoAudioConfig(config: AiConfig) {
    return resolveModelRequestConfig(config, config.model || config.audioModel).interfaceType === "doubao-streaming-tts";
}

export function mimoTtsVariant(config: AiConfig, value = config.model || config.audioModel) {
    if (!value) return undefined;
    const resolved = resolveModelRequestConfig(config, value);
    if (resolved.interfaceType !== "xiaomi-mimo-tts" && resolved.audioVariant === undefined) return undefined;
    if (resolved.audioVariant) return resolved.audioVariant;
    switch (modelOptionName(value).trim().toLowerCase()) {
        case "mimo-v2.5-tts":
            return "preset";
        case "mimo-v2.5-tts-voiceclone":
            return "clone";
        case "mimo-v2.5-tts-voicedesign":
            return "design";
    }
}

export function isMimoPresetAudioConfig(config: AiConfig) {
    return mimoTtsVariant(config) === "preset";
}

export function mimoTtsInputError(config: AiConfig, audios: ReadonlyArray<{ type?: string; name?: string; bytes?: number }>) {
    const variant = mimoTtsVariant(config);
    if (variant === "design" && !config.audioInstructions?.trim()) return "请填写声音设计描述";
    if (variant !== "clone") return "";
    if (audios.length !== 1) return "声音复刻需要且仅支持一段参考音频";
    const { type = "", name = "", bytes } = audios[0];
    const mime = type.toLowerCase().split(";")[0].trim();
    if (((mime && mime !== "application/octet-stream") || /\.[a-z0-9]{2,5}$/i.test(name)) && !mimoTtsReferenceMimeType({ type, name })) return "声音复刻只支持 WAV 或 MP3 参考音频";
    if (bytes && bytes > 7_500_000) return "参考音频 Base64 编码后不能超过 10 MB，请裁剪后重试";
    return "";
}

export function isMiniMaxSpeechConfig(config: AiConfig) {
    return resolveModelRequestConfig(config, config.model || config.audioModel).interfaceType === "minimax-speech";
}

export function isEvoLinkSeedAudioConfig(config: AiConfig) {
    return resolveModelRequestConfig(config, config.model || config.audioModel).interfaceType === "evolink-seed-audio";
}

export function isEvoLinkQwenAudioConfig(config: AiConfig) {
    return resolveModelRequestConfig(config, config.model || config.audioModel).interfaceType === "evolink-qwen-audio-tts";
}

export function audioVoiceOptionsForConfig(config: AiConfig) {
    const mimo = mimoTtsVariant(config);
    if (mimo) return mimo === "preset" ? mimoAudioVoiceOptions : [];
    return isEvoLinkSeedAudioConfig(config) ? [] : isEvoLinkQwenAudioConfig(config) ? qwenAudioVoiceOptions : isDoubaoAudioConfig(config) ? doubaoAudioVoiceOptions : isMiniMaxSpeechConfig(config) ? miniMaxAudioVoiceOptions : openAIAudioVoiceOptions;
}

export function audioFormatOptionsForConfig(config: AiConfig) {
    if (mimoTtsVariant(config)) return mimoAudioFormatOptions;
    return isEvoLinkQwenAudioConfig(config) ? qwenAudioFormatOptions : isDoubaoAudioConfig(config) || isEvoLinkSeedAudioConfig(config) ? doubaoAudioFormatOptions : isMiniMaxSpeechConfig(config) ? miniMaxAudioFormatOptions : openAIAudioFormatOptions;
}

export function normalizeAudioVoiceForConfig(config: AiConfig, value: string) {
    if (isEvoLinkSeedAudioConfig(config)) return "";
    const normalized = String(value || "").trim();
    const mimo = mimoTtsVariant(config);
    if (mimo === "preset") return mimoAudioVoiceOptions.some((item) => item.value === normalized) ? normalized : "mimo_default";
    if (mimo) return "";
    const options = audioVoiceOptionsForConfig(config);
    if (isDoubaoAudioConfig(config)) {
        if (!normalized || normalized === "alloy") return "";
        return normalized;
    }
    if (isMiniMaxSpeechConfig(config)) return normalized && normalized !== "alloy" ? normalized : "male-qn-qingse";
    if (isEvoLinkQwenAudioConfig(config)) {
        if (!normalized || openAIAudioVoiceOptions.some((item) => item.value === normalized) || miniMaxAudioVoiceOptions.some((item) => item.value === normalized) || doubaoAudioVoiceOptions.some((item) => item.value === normalized))
            return qwenDefaultAudioVoice;
        return normalized;
    }
    if (options.some((item) => item.value === normalized)) return normalized;
    return normalized || "alloy";
}

export function normalizeAudioFormatForConfig(config: AiConfig, value: string) {
    const options = audioFormatOptionsForConfig(config);
    return options.some((item) => item.value === value) ? value : mimoTtsVariant(config) ? "wav" : "mp3";
}

export function audioVoiceLabelForConfig(config: AiConfig, value: string) {
    if (isEvoLinkSeedAudioConfig(config)) return "参考音频 / 提示词";
    const normalized = normalizeAudioVoiceForConfig(config, value);
    const options = audioVoiceOptionsForConfig(config);
    return options.find((item) => item.value === normalized)?.label || normalized;
}

export function canvasAudioSource(config: AiConfig, referenceLabels: string[]) {
    const mimo = mimoTtsVariant(config);
    if (mimo === "clone") return { mode: "unified_edit", label: referenceLabels[0] ? `参考音色：${referenceLabels[0]}` : "声音复刻" };
    if (mimo === "design") return { mode: "tts", label: "声音设计" };
    if (mimo === "preset") return { mode: "tts", label: `${audioVoiceLabelForConfig(config, config.audioVoice)}${config.audioSinging ? " · 唱歌" : ""}` };
    const mode = config.audioMode === "tts" || config.audioMode === "unified_edit" ? config.audioMode : referenceLabels.length ? "unified_edit" : "tts";
    if (mode === "unified_edit" && referenceLabels.length) {
        return { mode, label: referenceLabels.length === 1 ? `参考音色：${referenceLabels[0]}` : `参考音色：${referenceLabels.length} 段` };
    }
    const voice = audioVoiceLabelForConfig(config, config.audioVoice);
    return { mode, label: voice ? `音色：${voice}` : mode === "tts" ? "文本朗读" : "配音待选音色" };
}

export function audioFormatLabelForConfig(config: AiConfig, value: string) {
    const normalized = normalizeAudioFormatForConfig(config, value);
    const options = audioFormatOptionsForConfig(config);
    return options.find((item) => item.value === normalized)?.label || normalized;
}

export function normalizeAudioVoiceValue(value: string) {
    const normalized = String(value || "").trim();
    return normalized || "alloy";
}

export function normalizeAudioFormatValue(value: string) {
    return openAIAudioFormatOptions.some((item) => item.value === value) ? value : "mp3";
}

export function normalizeAudioSpeedValue(value: string) {
    if (!String(value ?? "").trim()) return "1";
    const speed = Number(value);
    if (!Number.isFinite(speed)) return "1";
    return String(Math.max(0.25, Math.min(4, Number(speed.toFixed(2)))));
}

export function audioVoiceLabel(value: string) {
    const voice = normalizeAudioVoiceValue(value);
    return openAIAudioVoiceOptions.find((item) => item.value === voice)?.label || voice;
}

export function audioFormatLabel(value: string) {
    const format = normalizeAudioFormatValue(value);
    return openAIAudioFormatOptions.find((item) => item.value === format)?.label || format;
}

export function audioSpeedLabel(value: string) {
    return `${normalizeAudioSpeedValue(value)}x`;
}

export function audioMimeType(format: string) {
    if (format === "wav") return "audio/wav";
    if (format === "opus") return "audio/opus";
    if (format === "aac") return "audio/aac";
    if (format === "flac") return "audio/flac";
    if (format === "pcm") return "audio/pcm";
    return "audio/mpeg";
}
