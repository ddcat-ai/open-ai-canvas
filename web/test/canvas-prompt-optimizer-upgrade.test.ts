import { describe, expect, test } from "bun:test";

import {
    bindOptimizerPrompt,
    bindOptimizerResult,
    buildOptimizerNegativePatch,
    buildOptimizerTargetSpec,
    formatOptimizerPreviewText,
    isInsideDialogueQuote,
    optimizerImageIssue,
    optimizerModelPrompt,
    optimizerReferenceContext,
    resolveOptimizerNegativeField,
} from "@/lib/canvas/prompt-optimizer-context";
import type { CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import { buildPromptOptimizerUserMessage, resolveModelAdaptationProfile } from "@/lib/plugins/builtin/prompt-optimizer";
import { defaultModelCapabilityConfig } from "@/lib/model-capabilities";
import type { AiConfig } from "@/stores/use-config-store";

function makeRef(partial: Partial<CanvasResourceReference> & Pick<CanvasResourceReference, "id" | "nodeId" | "kind" | "label" | "title">): CanvasResourceReference {
    return {
        active: true,
        previewUrl: "https://cdn.example.com/ref.png",
        ...partial,
    };
}

function makeConfig(overrides: Partial<AiConfig> = {}): AiConfig {
    return {
        model: "seedance-2.0",
        size: "16:9",
        quality: "auto",
        imageResolution: "2k",
        count: "1",
        vquality: "1080p",
        videoSeconds: "5",
        videoGenerateAudio: "true",
        audioVoice: "",
        audioFormat: "mp3",
        audioSpeed: "1",
        channels: [],
        ...overrides,
    } as AiConfig;
}

describe("prompt optimizer reference context and stable bindings", () => {
    test("orders first and last frame slots ahead of other references and labels roles", () => {
        const refNormal = makeRef({ id: "r0", nodeId: "node-bg", kind: "image", label: "图片1", title: "雨夜街道", storageKey: "resource:bg" });
        const refEnd = makeRef({ id: "r1", nodeId: "node-end", kind: "image", label: "图片2", title: "落地收刀", storageKey: "resource:end" });
        const refStart = makeRef({ id: "r2", nodeId: "node-start", kind: "image", label: "图片3", title: "起跳瞬间", storageKey: "resource:start" });
        const refChar = makeRef({ id: "r3", nodeId: "node-char", kind: "character", label: "角色1", title: "阿宁", text: "风衣侦探", assetId: "asset-aning", storageKey: "resource:char" });

        const ctx = optimizerReferenceContext([refNormal, refEnd, refStart, refChar], { startId: "node-start", endId: "node-end" });
        expect(ctx.images.map((item) => item.nodeId)).toEqual(["node-start", "node-end", "node-bg", "node-char"]);
        expect(ctx.images.map((item) => item.role)).toEqual(["首帧", "尾帧", "参考图", "角色参考"]);
        expect(ctx.imageSpec).toBe("附图1为首帧，附图2为尾帧，附图3为参考图，附图4为角色参考");
        expect(ctx.texts).toEqual([{ title: "阿宁", text: "风衣侦探" }]);
    });

    test("round-trips stable node/asset tokens via @附图N while preserving quotes, URLs, and active audio/video references", () => {
        const refStart = makeRef({ id: "r1", nodeId: "node-start", kind: "image", label: "图片1", title: "起跳", storageKey: "resource:start" });
        const refChar = makeRef({ id: "r2", nodeId: "node-char", kind: "character", label: "角色1", title: "阿宁", assetId: "asset-aning", storageKey: "resource:char" });
        const refAudio = makeRef({ id: "r3", nodeId: "node-bgm", kind: "audio", label: "音频1", title: "鼓点配乐", previewUrl: undefined });
        const active = [refStart, refChar, refAudio];
        const ctx = optimizerReferenceContext(active, { startId: "node-start" });

        const modelPrompt = optimizerModelPrompt("让 @[node:node-start] 中的人物与 @[asset:asset-aning] 对峙，参考 https://example.com/@图片1", ctx.images, active);
        expect(modelPrompt).toBe("让 @附图1 中的人物与 @附图2 对峙，参考 https://example.com/@图片1");

        const bound = bindOptimizerResult(
            {
                optimizedPrompt: "从 @附图1 平滑切入，角色 @附图2 说“附图1真好看”，随后跃起",
                negativePrompt: "模糊，穿模",
                changes: ["补齐运镜"],
                assumptions: [],
                variants: [{ label: "紧凑版", prompt: "@附图1 与 参考图2 同框对视" }],
            },
            ctx.images,
            active,
        );

        expect(bound.optimizedPrompt).toBe("从 @[node:node-start] 平滑切入，角色 @[asset:asset-aning] 说“附图1真好看”，随后跃起\n@[node:node-bgm]");
        expect(bound.variants[0]?.prompt).toBe("@[node:node-start] 与 @[asset:asset-aning] 同框对视\n@[node:node-bgm]");
        expect(bound.imageBindings).toHaveLength(2);
        expect(isInsideDialogueQuote("说“附图1”", 3)).toBe(true);
        expect(isInsideDialogueQuote("说“完”附图1", 5)).toBe(false);

        // Preview text resolves internal tokens back to readable names.
        expect(formatOptimizerPreviewText(bound.variants[0]!.prompt, active)).toContain("@图片1");
        expect(formatOptimizerPreviewText(bound.variants[0]!.prompt, active)).toContain("@阿宁");
    });

    test("blocks stale or out-of-range image references before applying", () => {
        const bindings = [
            { nodeId: "node-start", storageKey: "resource:start-v1" },
            { nodeId: "node-end", storageKey: "resource:end-v1" },
        ];
        expect(optimizerImageIssue("引用 @[node:node-start] 和 附图9", bindings, bindings)).toContain("找不到");
        expect(optimizerImageIssue("引用 @[node:node-start]", bindings, [{ nodeId: "node-start", storageKey: "resource:start-v2" }])).toContain("参考图已更换或移除");
        expect(optimizerImageIssue("引用 @[node:node-start]", bindings, bindings)).toBe("");
        expect(bindOptimizerPrompt("不含附图编号的纯文字", bindings, [])).toBe("不含附图编号的纯文字");
    });
});

describe("prompt optimizer targetSpec, negativePrompt patch, and audio mode", () => {
    test("builds target specs for video, image, and audio nodes", () => {
        expect(
            buildOptimizerTargetSpec({
                mode: "video",
                config: makeConfig(),
                videoMode: "frames",
                frameSlots: { startId: "a", endId: "b" },
                videoSupportsAudio: true,
            }),
        ).toBe("首尾帧；画幅 16:9；分辨率 1080p；时长 5 秒；有声");

        expect(
            buildOptimizerTargetSpec({
                mode: "image",
                config: makeConfig({ size: "3:4", imageResolution: "4k", quality: "high" }),
            }),
        ).toBe("画幅 3:4；分辨率 4k；质量 high");

        expect(
            buildOptimizerTargetSpec({
                mode: "audio",
                config: makeConfig({ model: "suno-v4", audioVoice: "", audioSpeed: "1", audioFormat: "mp3" }),
            }),
        ).toBe("AI 音乐生成；格式 mp3");
    });

    test("resolves negative_prompt / no image parameter and builds validated patches", () => {
        const config = makeConfig({
            model: "custom-sd",
            imageParameters: JSON.stringify({ seed: 42 }),
            channels: [
                {
                    id: "ch-1",
                    name: "SD",
                    baseUrl: "https://example.com",
                    apiKey: "",
                    interfaceType: "openai-image",
                    models: ["custom-sd"],
                    modelCosts: [
                        {
                            model: "custom-sd",
                            capability: "image",
                            capabilityConfig: {
                                ...defaultModelCapabilityConfig(),
                                image: {
                                    ...defaultModelCapabilityConfig().image!,
                                    parameters: [{ name: "negative_prompt", label: "负向提示词", type: "string", enabled: true }],
                                },
                            },
                        },
                    ],
                },
            ] as unknown as AiConfig["channels"],
        });

        const resolved = resolveOptimizerNegativeField("image", config);
        expect(resolved.field?.name).toBe("negative_prompt");
        const applied = buildOptimizerNegativePatch(config, resolved.field!, "cinematic portrait", "blurry, low quality");
        expect(JSON.parse(applied.imageParameters || "{}")).toEqual({ seed: 42, negative_prompt: "blurry, low quality" });

        // Undo / clearing removes negative_prompt while preserving other parameters.
        const cleared = buildOptimizerNegativePatch({ ...config, imageParameters: applied.imageParameters }, resolved.field!, "cinematic portrait", "");
        expect(JSON.parse(cleared.imageParameters || "{}")).toEqual({ seed: 42 });

        // Midjourney --no deduplication avoids duplicate parameter when already inline in prompt.
        const noField = { name: "no", label: "排除项", type: "string" as const, enabled: true };
        const deduped = buildOptimizerNegativePatch(config, noField, "forest --no mist", "mist");
        expect(JSON.parse(deduped.imageParameters || "{}")).toEqual({ seed: 42 });
    });

    test("supports audio adaptation profiles and injects targetSpec and labeled images into user message", () => {
        expect(resolveModelAdaptationProfile({ generationMode: "audio", targetModel: "suno-v4.5" }).id).toBe("music-audio");
        expect(resolveModelAdaptationProfile({ generationMode: "audio", targetModel: "doubao-tts" }).id).toBe("voice-audio");
        expect(resolveModelAdaptationProfile({ generationMode: "audio", targetModel: "custom-audio" }).id).toBe("generic-audio");

        const msg = buildPromptOptimizerUserMessage({
            prompt: "雨夜爵士钢琴独奏",
            mode: "model-adapt",
            generationMode: "audio",
            targetModel: "suno-v4.5",
            targetSpec: "AI 音乐生成；格式 mp3",
            context: {
                images: [{ title: "首帧 · 雨夜街景", url: "https://cdn.example.com/rain.png" }],
            },
        });
        expect(Array.isArray(msg.content)).toBe(true);
        const textPart = (msg.content as Array<{ type: string; text?: string }>)[0]?.text || "";
        expect(textPart).toContain("目标类型：音频");
        expect(textPart).toContain("当前节点规格（提示词须与之一致，不改写规格）：AI 音乐生成；格式 mp3");
        expect(textPart).toContain("@附图1：首帧 · 雨夜街景");
        expect(textPart).toContain("模型适配策略：AI 音乐模型");
    });
});
