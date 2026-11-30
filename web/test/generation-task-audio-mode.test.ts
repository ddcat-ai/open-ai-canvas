import { describe, expect, test } from "bun:test";
import { prepareBackendGenerationTask, runBackendGenerationTask, type GenerationTaskDependencies } from "../src/services/api/generation-task";
import { createModelChannel, defaultConfig, encodeChannelModel } from "../src/stores/use-config-store";
import type { CreateTaskInput } from "../src/services/api/task-center";
import { buildGenerationConfig, buildAudioGenerationMetadata } from "../src/lib/canvas/canvas-project-generation";
import { CanvasNodeType } from "../src/types/canvas";
import { audioReferenceCapacity, resolveCompatibleModel } from "../src/lib/model-selection";
import { canvasAudioTaskInput } from "../src/pages/canvas/canvas-media-generation-executors";

describe("MiMo model-native task parameters", () => {
    const sample = { id: "sample", name: "sample.mp3", type: "audio/mpeg", storageKey: "resource:sample" };
    const channel = createModelChannel({
        id: "mimo",
        name: "MiMo",
        baseUrl: "https://example.com",
        apiKey: "test-key",
        interfaceType: "xiaomi-mimo-tts",
        models: ["tts", "clone", "design"],
        modelCosts: (["preset", "clone", "design"] as const).map((variant) => ({
            model: variant === "preset" ? "tts" : variant,
            displayName: "MiMo V2.5",
            capability: "audio",
            audioVariant: variant,
            billingMode: "fixed_request",
            unitPriceMicrocredits: 0,
        })),
    });
    const request = (key: string, audioInstructions = "") => ({
        mode: "audio" as const,
        prompt: "你好",
        config: { ...defaultConfig, channels: [channel], model: encodeChannelModel(channel.id, key), audioMode: "tts", audioVoice: "冰糖", audioFormat: "pcm", audioSinging: true, audioInstructions },
    });

    test("preserves an explicit preset model with existing references and sends singing only to the preset", async () => {
        const options = request("tts");
        const input = { textCount: 0, imageCount: 0, videoCount: 0, audioCount: 1, characterCount: 0 };
        expect(resolveCompatibleModel(options.config, options.config.model, { capability: "audio", input })).toBe(options.config.model);
        expect((await prepareBackendGenerationTask({ ...options, referenceAudios: [sample] })).input).toMatchObject({ prompt: "你好", config: { audioMode: "tts", audioVoice: "冰糖", audioFormat: "wav", audioSinging: true }, referenceAudios: [] });
    });

    test("requires exactly one supported clone sample even with a stale tts mode", async () => {
        const options = request("clone");
        expect(audioReferenceCapacity(options.config, options.config.model)).toBe(1);
        await expect(prepareBackendGenerationTask(options)).rejects.toThrow("声音复刻需要且仅支持一段参考音频");
        await expect(prepareBackendGenerationTask({ ...options, referenceAudios: [{ ...sample, type: "audio/ogg" }] })).rejects.toThrow("只支持 WAV 或 MP3");
        await expect(prepareBackendGenerationTask({ ...options, referenceAudios: [{ ...sample, bytes: 8_000_000 }] })).rejects.toThrow("Base64 编码后不能超过 10 MB");
        expect((await prepareBackendGenerationTask({ ...options, referenceAudios: [sample] })).input).toMatchObject({
            config: { audioMode: "unified_edit", audioVoice: undefined, audioSinging: undefined },
            referenceAudios: [{ storageKey: "resource:sample" }],
        });
    });

    test("requires a voice description and omits preset and clone-only inputs", async () => {
        await expect(prepareBackendGenerationTask(request("design"))).rejects.toThrow("请填写声音设计描述");
        expect((await prepareBackendGenerationTask({ ...request("design", "明亮自然"), referenceAudios: [sample] })).input).toMatchObject({ config: { audioInstructions: "明亮自然", audioVoice: undefined, audioSinging: undefined }, referenceAudios: [] });
    });
});

describe("audio mode reference delivery", () => {
    test("canvas execution honors node tts override and persists it on the output", async () => {
        const channel = createModelChannel({ id: "audio-test", name: "Audio", baseUrl: "https://example.com", apiKey: "test-key", interfaceType: "doubao-streaming-tts", models: ["jimeng-audio-seedaudio-1.0"] });
        const model = encodeChannelModel(channel.id, "jimeng-audio-seedaudio-1.0");
        const config = buildGenerationConfig(
            { ...defaultConfig, channels: [channel], model, audioModel: model, audioMode: "auto" },
            { id: "target", type: CanvasNodeType.Audio, title: "Audio", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { model, audioMode: "tts" } },
            "audio",
        );
        expect(config.audioMode).toBe("tts");
        expect(buildAudioGenerationMetadata(config).audioMode).toBe("tts");
        const task = await prepareBackendGenerationTask({ mode: "audio", prompt: "朗读验收", config, referenceAudios: [{ id: "sample", name: "sample.mp3", type: "audio/mpeg", storageKey: "resource:sample" }] });
        expect((task.input as { referenceAudios: unknown[] }).referenceAudios).toHaveLength(0);
    });
    for (const audioMode of ["auto", "unified_edit", "tts"]) {
        test(`${audioMode} delivers the same references through preparation and execution`, async () => {
            const channel = createModelChannel({ id: "audio-test", name: "Audio", baseUrl: "https://example.com", apiKey: "test-key", interfaceType: "doubao-streaming-tts", models: ["jimeng-audio-seedaudio-1.0"] });
            const options = {
                mode: "audio" as const,
                prompt: "参考声音朗读台词",
                config: { ...defaultConfig, channels: [channel], model: encodeChannelModel(channel.id, "jimeng-audio-seedaudio-1.0"), audioMode },
                referenceAudios: [{ id: "sample", name: "sample.mp3", type: "audio/mpeg", storageKey: "resource:sample" }],
            };
            const expectedCount = audioMode === "tts" ? 0 : 1;
            const audioInput = canvasAudioTaskInput(options.config, options.prompt, { referenceImages: [], referenceAudios: options.referenceAudios });
            const prepared = await prepareBackendGenerationTask({ ...options, ...audioInput });
            expect(prepared.prompt).toBe(audioMode === "tts" ? options.prompt : `@Audio1 ${options.prompt}`);
            expect((prepared.input as { referenceAudios: unknown[] }).referenceAudios).toHaveLength(expectedCount);
            let submitted: CreateTaskInput | undefined;
            const dependencies = {
                createTask: async (input: CreateTaskInput) => {
                    submitted = input;
                    throw new Error("captured submission");
                },
            } as unknown as GenerationTaskDependencies;
            await expect(runBackendGenerationTask(options, dependencies)).rejects.toThrow("captured submission");
            expect((submitted!.input as { referenceAudios: unknown[] }).referenceAudios).toHaveLength(expectedCount);
        });
    }
    test("explicit unified_edit without an audio reference is rejected before submission", async () => {
        const channel = createModelChannel({ id: "audio-test", name: "Audio", baseUrl: "https://example.com", apiKey: "test-key", interfaceType: "doubao-streaming-tts", models: ["jimeng-audio-seedaudio-1.0"] });
        await expect(
            prepareBackendGenerationTask({
                mode: "audio",
                prompt: "台词",
                config: { ...defaultConfig, channels: [channel], model: encodeChannelModel(channel.id, "jimeng-audio-seedaudio-1.0"), audioMode: "unified_edit" },
            }),
        ).rejects.toThrow("全能配音需要连接参考音频");
    });
});
