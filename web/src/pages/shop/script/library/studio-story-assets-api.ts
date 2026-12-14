import { http } from "@/services/api/request";
import { prepareBackendGenerationTask } from "@/services/api/generation-task";
import { type CreateTaskInput, type GenerationTask } from "@/services/api/task-center";
import { resolveModelRequestConfig, type AiConfig } from "@/stores/use-config-store";
import { storyVoiceRequest, type StoryVoice, type StoryVoiceGender } from "./studio-story-voice";

export type StoryAssetItem = { id: string; kind: "character" | "scene"; name: string; description: string; prompt: string; voiceText?: string; voicePrompt?: string; voiceGender?: StoryVoiceGender };
export type StoryAssetSettings = { model: string; ratio: string; resolution: string; view: "front" | "turnaround"; voice: boolean };
export type StoryAssetMode = "image" | "audio";
export type StoryAssetQuote = { request: CreateTaskInput; amountMicrocredits: number; expiresAt: string };

export async function quoteStoryAsset(options: {
    kind: StoryAssetMode;
    item: StoryAssetItem;
    text: string;
    voice: StoryVoice;
    settings: StoryAssetSettings;
    config: AiConfig;
    audioModel: string;
    conversationId: string;
    messageId: string;
    previousId?: string;
    signal: AbortSignal;
    imageRatio?: string;
}): Promise<StoryAssetQuote> {
    const { kind, item, text, voice, settings, config, audioModel, conversationId, messageId, previousId, signal } = options;
    const ratio = options.imageRatio || (item.kind === "scene" ? "16:9" : settings.ratio);
    const view = settings.view === "turnaround" ? "严格按角色三视图排版，忽略与此冲突的背景、构图及动作要求。纯白无缝背景，同一个角色从左到右依次为正面、左侧面、背面，全身从头到脚完整可见，等高等比例、脚底对齐、自然站姿、互不遮挡。保持面貌、发型、服饰和配色一致。仅这三个视角，无文字、水印、分隔线、额外人物和布景。" : "单张正面角色设定图，面貌、服饰与关键细节清楚。";
    const audioEndpoint = kind === "audio" ? resolveModelRequestConfig(config, audioModel) : undefined;
    const speech = audioEndpoint ? storyVoiceRequest(audioEndpoint.interfaceType, audioEndpoint.model, text, voice, config.audioVoice) : undefined;
    // Older stories may embed a four-panel portrait layout in the image prompt.
    const turnaround = item.kind === "character" && settings.view === "turnaround";
    const prompt = speech?.prompt ?? (turnaround
        ? [view, "三人像各占一列，头身比例自然，四周留白，禁止独立头像特写或横向挤压。", "角色外观：" + (item.description.trim() || text.trim()).replace(/[^。\n]*(?:四视图|四宫格|头部正面特写|灰色背景)[^。\n]*。?/gu, "")].join("\n")
        : [text.trim(), item.kind === "character" ? view : "环境参考，固定空间结构、时代背景与色温，画面不包含文字与新商品。"].join("\n"));
    const runConfig = speech
        ? { ...config, model: audioModel, audioModel, audioMode: "tts" as const, audioVoice: speech.audioVoice, audioInstructions: speech.audioInstructions }
        : { ...config, model: settings.model, size: ratio, imageResolution: settings.resolution, count: "1" };
    const request = await prepareBackendGenerationTask({
        mode: kind,
        prompt,
        config: runConfig,
        signal,
        metadata: { source: "studio-asset", conversationId, messageId, assetTitle: item.name, studioResourceId: item.id },
    });
    const identity = JSON.stringify([conversationId, messageId, previousId || ""]);
    const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(identity));
    request.clientSubmissionId = "studio-" + Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
    const estimate = await http.post<{ amountMicrocredits: number; expiresAt: string }>("/studio/" + kind + "/quote", request, { signal });
    if (!Number.isSafeInteger(estimate.amountMicrocredits) || estimate.amountMicrocredits < 0 || !(Date.parse(estimate.expiresAt) > Date.now())) throw new Error("报价已失效，请重新核对费用");
    return { request, ...estimate };
}

export function submitStoryAsset(kind: StoryAssetMode, quote: StoryAssetQuote) {
    return http.post<GenerationTask>("/studio/" + kind + "/submit", { ...quote.request, maxChargeMicrocredits: quote.amountMicrocredits });
}
