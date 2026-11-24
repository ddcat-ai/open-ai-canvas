import { describe, expect, test } from "bun:test";
import {
    audioFormatOptionsForConfig,
    doubaoAudioVoiceOptions,
    isDoubaoAudioConfig,
    isMimoPresetAudioConfig,
    mimoAudioVoiceOptions,
    normalizeAudioFormatForConfig,
    normalizeAudioSpeedValue,
    normalizeAudioVoiceForConfig,
    normalizeAudioVoiceValue,
} from "../src/lib/audio-generation";

const config = (protocol: string) =>
    ({
        provider: "custom",
        model: "models/index-tts",
        audioModel: "models/index-tts",
        apiKey: "",
        baseUrl: "",
        channels: [{ models: ["index-tts"], modelCosts: [], interfaceType: protocol, baseUrl: "", apiKey: "" }],
    }) as any;

describe("audio speed normalization", () => {
    test("uses normal speed for missing or blank values", () => {
        for (const value of ["", "   ", undefined, null, "invalid"]) {
            expect(normalizeAudioSpeedValue(value as any)).toBe("1");
        }
    });

    test("preserves explicit speeds and clamps numeric limits", () => {
        expect(normalizeAudioSpeedValue("0.8")).toBe("0.8");
        expect(normalizeAudioSpeedValue("1")).toBe("1");
        expect(normalizeAudioSpeedValue("1.25")).toBe("1.25");
        expect(normalizeAudioSpeedValue("0")).toBe("0.25");
        expect(normalizeAudioSpeedValue("5")).toBe("4");
    });
});

describe("audio voice protocol handling", () => {
    test("keeps custom voice identifiers for non-OpenAI channels", () => {
        expect(normalizeAudioVoiceValue("voice_001")).toBe("voice_001");
    });

    test("uses provider-specific Doubao defaults instead of OpenAI alloy", () => {
        const doubao = { ...config("doubao-streaming-tts"), model: "seed-audio-1.0", audioModel: "seed-audio-1.0" } as any;
        expect(isDoubaoAudioConfig(doubao)).toBe(true);
        expect(normalizeAudioVoiceForConfig(doubao, "alloy")).toBe("");
    });

    test("lists every official Doubao 1.0 voice in Chinese", () => {
        const values = doubaoAudioVoiceOptions.map((item) => item.value);
        expect(doubaoAudioVoiceOptions).toHaveLength(103);
        expect(new Set(values).size).toBe(values.length);
        expect(values).toContain("zh_female_shuangkuaisisi_moon_bigtts");
        expect(values).toContain("zh_female_yueyunv_mars_bigtts");
        expect(values).toContain("zh_male_qingcang_mars_bigtts");
        expect(values).not.toContain("zh_female_vv_uranus_bigtts");
        expect(values).not.toContain("zh_female_xiaohe_uranus_bigtts");
        expect(doubaoAudioVoiceOptions.every((item) => /[\u4e00-\u9fff]/.test(item.label) && /[\u4e00-\u9fff]/.test(item.scene))).toBe(true);
    });

    test("preserves manually entered official Doubao speaker IDs", () => {
        const doubao = { ...config("doubao-streaming-tts"), model: "seed-audio-1.0", audioModel: "seed-audio-1.0" } as any;
        expect(normalizeAudioVoiceForConfig(doubao, "zh_male_custom_official_speaker")).toBe("zh_male_custom_official_speaker");
    });
});

describe("MiMo preset TTS voice handling", () => {
    const mimo = (model = "mimo-v2.5-tts") => ({ ...config("xiaomi-mimo-tts"), model, audioModel: model }) as any;

    test("only the preset mimo-v2.5-tts uses official MiMo voices", () => {
        expect(isMimoPresetAudioConfig(mimo())).toBe(true);
        expect(isMimoPresetAudioConfig(mimo("mimo-v2.5-tts-voiceclone"))).toBe(false);
        expect(isMimoPresetAudioConfig(mimo("mimo-v2.5-tts-voicedesign"))).toBe(false);
    });

    test("lists the official MiMo preset voices exactly once", () => {
        const values = mimoAudioVoiceOptions.map((item) => item.value);
        expect(values).toEqual(["mimo_default", "冰糖", "茉莉", "苏打", "白桦", "Mia", "Chloe", "Milo", "Dean"]);
        expect(new Set(values).size).toBe(values.length);
    });

    test("maps platform defaults to mimo_default and keeps official voices", () => {
        for (const value of ["", "   ", "alloy", "nova", "cedar"]) {
            expect(normalizeAudioVoiceForConfig(mimo(), value)).toBe("mimo_default");
        }
        expect(normalizeAudioVoiceForConfig(mimo(), "冰糖")).toBe("冰糖");
        expect(normalizeAudioVoiceForConfig(mimo(), "Mia")).toBe("Mia");
    });

    test("omits preset voices for clone and design", () => {
        expect(normalizeAudioVoiceForConfig(mimo("mimo-v2.5-tts-voiceclone"), "alloy")).toBe("");
        expect(normalizeAudioVoiceForConfig(mimo("mimo-v2.5-tts-voicedesign"), "冰糖")).toBe("");
    });

    test("offers playable output formats for all three models", () => {
        for (const model of ["mimo-v2.5-tts", "mimo-v2.5-tts-voiceclone", "mimo-v2.5-tts-voicedesign"]) {
            expect(audioFormatOptionsForConfig(mimo(model)).map((item) => item.value)).toEqual(["wav", "mp3"]);
            expect(normalizeAudioFormatForConfig(mimo(model), "opus")).toBe("wav");
            expect(normalizeAudioFormatForConfig(mimo(model), "mp3")).toBe("mp3");
        }
    });
});
