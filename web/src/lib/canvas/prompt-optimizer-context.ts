import { imageParameterAccepts, parseImageParameters, type ImageParameter } from "@/lib/image-parameters";
import { modelCapabilityConfigFor } from "@/lib/model-capabilities";
import type { OptimizerImageBinding, PromptOptimizationResult } from "@/lib/plugins/plugin-types";
import type { AiConfig } from "@/stores/use-config-store";
import type { CanvasNodeMetadata, CanvasVideoReferenceMode } from "@/types/canvas";
import { canvasNodeMentionToken, canvasResourceMentionToken, normalizeCanvasNodeMentionTokens, type CanvasResourceReference } from "./canvas-resource-references";

export type VideoFrameSlotBinding = {
    startId?: string;
    endId?: string;
};

export type OptimizerVisualReference = {
    title: string;
    url: string;
    role: string;
    nodeId: string;
    assetId?: string;
    storageKey?: string;
    label: string;
};

function escapeRegExp(value: string) {
    return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function bindingToken(binding: Pick<OptimizerImageBinding, "nodeId" | "assetId">) {
    return binding.assetId ? `@[asset:${binding.assetId}]` : canvasNodeMentionToken(binding.nodeId);
}

/**
 * 判断偏移量是否处于中英文引号（台词/引用原文）内部，避免误把对白里的“附图1”改写为素材引用令牌。
 */
export function isInsideDialogueQuote(text: string, offset: number): boolean {
    let doubleStraight = false;
    let curlyDepth = 0;
    let cornerDepth = 0;
    let doubleCornerDepth = 0;
    const limit = Math.min(offset, text.length);
    for (let index = 0; index < limit; index += 1) {
        const ch = text[index];
        if (ch === '"') doubleStraight = !doubleStraight;
        else if (ch === "“") curlyDepth += 1;
        else if (ch === "”" && curlyDepth > 0) curlyDepth -= 1;
        else if (ch === "「") cornerDepth += 1;
        else if (ch === "」" && cornerDepth > 0) cornerDepth -= 1;
        else if (ch === "『") doubleCornerDepth += 1;
        else if (ch === "』" && doubleCornerDepth > 0) doubleCornerDepth -= 1;
    }
    return doubleStraight || curlyDepth > 0 || cornerDepth > 0 || doubleCornerDepth > 0;
}

/**
 * 整理给提示词优化器使用的参考上下文：
 * - 显式首尾帧槽位优先排在最前（附图1为首帧，附图2为尾帧），避免连线顺序与实际提交顺序错位；
 * - 普通参考图不会擅自推断为首帧。
 */
export function optimizerReferenceContext(references: CanvasResourceReference[], slots?: VideoFrameSlotBinding) {
    const active = references.filter((ref) => ref.active && ref.kind !== "skill" && ref.kind !== "tool" && !ref.pendingGeneration);
    const texts = active.filter((ref) => (ref.kind === "text" || ref.kind === "character") && ref.text?.trim()).map((ref) => ({ title: ref.title || ref.label, text: ref.text!.trim() }));

    const rawVisual = active.filter((ref) => (ref.kind === "image" || ref.kind === "character") && Boolean(ref.nodeId || ref.assetId));
    const visual = [...rawVisual].sort((left, right) => {
        const rank = (ref: CanvasResourceReference) => {
            if (slots?.startId && ref.nodeId === slots.startId) return 0;
            if (slots?.endId && ref.nodeId === slots.endId) return 1;
            return 2;
        };
        return rank(left) - rank(right);
    });

    const images: OptimizerVisualReference[] = visual.map((ref) => {
        const role = slots?.startId && ref.nodeId === slots.startId ? "首帧" : slots?.endId && ref.nodeId === slots.endId ? "尾帧" : ref.kind === "character" ? "角色参考" : "参考图";
        const preview = ref.previewUrl?.trim() || "";
        return {
            title: `${role} · ${ref.title || ref.label}`,
            url: /^(data:|https?:\/\/)/i.test(preview) ? preview : "",
            role,
            nodeId: ref.nodeId,
            assetId: ref.assetId,
            storageKey: ref.storageKey,
            label: ref.label,
        };
    });

    const imageSpec = images.map((item, index) => `附图${index + 1}为${item.role}`).join("，");
    return { images, texts, imageSpec, active };
}

const PROTECTED_URL_OR_EMAIL = String.raw`(?:https?:\/\/|asset:\/\/|data:|blob:)[^\s<>"'，。！？；（）]+|[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`;

function replacePromptTokens(prompt: string, tokens: ReadonlyMap<string, string>): string {
    if (!tokens.size) return prompt;
    const ordered = [...tokens.keys()].sort((a, b) => b.length - a.length);
    const stable = ordered.filter((token) => token.startsWith("@[") && token.endsWith("]")).map(escapeRegExp);
    const named = ordered
        .filter((token) => !(token.startsWith("@[") && token.endsWith("]")))
        .map((token) => {
            const escaped = escapeRegExp(token);
            const suffix = /\d$/u.test(token) ? "(?![0-9])" : "(?![A-Za-z0-9_./\\\\-])";
            return `(?<!@)${escaped}${suffix}`;
        });
    const pattern = new RegExp([PROTECTED_URL_OR_EMAIL, ...(stable.length ? [`(?:${stable.join("|")})`] : []), ...named].join("|"), "gu");
    return prompt.replace(pattern, (match) => tokens.get(match) ?? match);
}

/**
 * 仅在发送给优化模型的稿件中将稳定节点/素材引用转为 @附图1 / @附图2，
 * 画布正文、候选版本与撤销记录始终保留稳定身份，避免重排节点导致附图错位。
 */
export function optimizerModelPrompt(text: string, images: readonly OptimizerImageBinding[], active: readonly CanvasResourceReference[]): string {
    if (!images.length || !text.includes("@")) return text;
    const tokens = new Map<string, string>();
    for (const ref of active) {
        if (!ref.nodeId && !ref.assetId) continue;
        const stable = ref.assetId ? `@[asset:${ref.assetId}]` : canvasNodeMentionToken(ref.nodeId);
        tokens.set(stable, `@${ref.label}`);
    }
    images.forEach((binding, index) => {
        const alias = `@附图${index + 1}`;
        if (binding.nodeId) tokens.set(canvasNodeMentionToken(binding.nodeId), alias);
        if (binding.assetId) tokens.set(`@[asset:${binding.assetId}]`, alias);
        const ref = active.find((item) => (binding.assetId ? item.assetId === binding.assetId : item.nodeId === binding.nodeId));
        if (ref?.label && active.filter((item) => item.label === ref.label).length === 1) {
            tokens.set(`@${ref.label}`, alias);
        }
    });
    return replacePromptTokens(text, tokens);
}

const IMAGE_NUMBER_PATTERN = /(?<![@＠])(?:[@＠]?(?:附图|参考图)|[@＠]图)[ \t　]*([0-9０-９]+)(?![0-9０-９A-Za-z_])/gu;

/**
 * 把优化结果里的 @附图N / 附图N / 参考图N 绑定回稳定节点或素材令牌；
 * 若结果显式提及了至少一张附图，同时保留当前已连接的音视频参考令牌，防止收窄时静默遗漏。
 */
export function bindOptimizerPrompt(text: string, images: readonly OptimizerImageBinding[], active: readonly CanvasResourceReference[] = []): string {
    if (!images.length) return text;
    const imageTokens = images.map((binding) => bindingToken(binding));
    const bound = text.replace(IMAGE_NUMBER_PATTERN, (match, digits: string, offset: number) => {
        if (isInsideDialogueQuote(text, offset)) return match;
        const index = Number(digits.normalize("NFKC")) - 1;
        return imageTokens[index] || match;
    });
    if (!imageTokens.some((token) => bound.includes(token))) return bound;

    const retain = new Set<string>();
    for (const ref of active) {
        if (!ref.active || (ref.kind !== "audio" && ref.kind !== "video")) continue;
        retain.add(ref.assetId ? canvasResourceMentionToken(ref) : canvasNodeMentionToken(ref.nodeId));
    }
    const missing = [...retain].filter((token) => !bound.includes(token));
    return missing.length ? `${bound}\n${missing.join(" ")}` : bound;
}

export function bindOptimizerResult(result: PromptOptimizationResult, images: readonly OptimizerImageBinding[], active: readonly CanvasResourceReference[] = []): PromptOptimizationResult {
    if (!images.length) return result;
    const snapshot: OptimizerImageBinding[] = images.map(({ nodeId, assetId, storageKey, label }) => ({
        nodeId,
        ...(assetId ? { assetId } : {}),
        ...(storageKey ? { storageKey } : {}),
        ...(label ? { label } : {}),
    }));
    return {
        ...result,
        imageBindings: snapshot,
        optimizedPrompt: bindOptimizerPrompt(result.optimizedPrompt, snapshot, active),
        variants: result.variants.map((variant) => ({
            ...variant,
            prompt: bindOptimizerPrompt(variant.prompt, snapshot, active),
        })),
    };
}

/**
 * 回写前校验附图绑定完整性：
 * 1. 检测超出附图数量的孤立“附图N”占位；
 * 2. 检测本轮引用的参考图是否已被移除或替换（storageKey 变更），防止静默串图。
 */
export function optimizerImageIssue(text: string, bindings: readonly OptimizerImageBinding[] | undefined, currentImages: readonly OptimizerImageBinding[]): string {
    if (!bindings?.length) return "";
    for (const match of text.matchAll(IMAGE_NUMBER_PATTERN)) {
        if (!isInsideDialogueQuote(text, match.index ?? 0)) {
            return `找不到「${match[0]}」对应的参考图，请在预览中用 @ 重新选择`;
        }
    }
    for (const binding of bindings) {
        const token = bindingToken(binding);
        if (!text.includes(token)) continue;
        const current = currentImages.find((item) => (binding.assetId ? item.assetId === binding.assetId : item.nodeId === binding.nodeId));
        if (!current || (binding.storageKey && binding.storageKey !== current.storageKey)) {
            return "参考图已更换或移除，原稿已保留，请核对图片后再应用";
        }
    }
    return "";
}

/** 用于按钮摘要或复制到剪贴板的可读文本（把内部 @[node:...] / @[asset:...] 还原为标签名）。 */
export function formatOptimizerPreviewText(text: string, references: CanvasResourceReference[]): string {
    const normalized = normalizeCanvasNodeMentionTokens(text, references);
    return references.reduce((value, ref) => {
        if (!ref.assetId) return value;
        return value.split(`@[asset:${ref.assetId}]`).join(`@${ref.title || ref.label}`);
    }, normalized);
}

export function resolveOptimizerNegativeField(mode: "text" | "image" | "video" | "audio", config: AiConfig): { field?: ImageParameter; current?: string } {
    if (mode !== "image") return {};
    const field = modelCapabilityConfigFor(config, config.model).image?.parameters?.find((item) => item.enabled !== false && (item.name === "no" || item.name === "negative_prompt") && item.type === "string");
    return field ? { field, current: String(parseImageParameters(config.imageParameters)[field.name] ?? "") } : {};
}

export function buildOptimizerNegativePatch(config: AiConfig, negativeParamField: ImageParameter, nextPrompt: string, nextNegative: string): Partial<CanvasNodeMetadata> {
    const nextParams = { ...parseImageParameters(config.imageParameters) };
    const trimmed = nextNegative.trim();
    if (!trimmed) {
        delete nextParams[negativeParamField.name];
    } else if (!(negativeParamField.name === "no" && /(?:^|\s)--no\s/i.test(nextPrompt)) && imageParameterAccepts(negativeParamField, trimmed)) {
        nextParams[negativeParamField.name] = trimmed;
    }
    return { imageParameters: Object.keys(nextParams).length ? JSON.stringify(nextParams) : "" };
}

function videoModeSpecLabel(videoMode?: CanvasVideoReferenceMode, frameSlots?: VideoFrameSlotBinding): string {
    if (frameSlots?.startId && frameSlots?.endId) return "首尾帧";
    if (frameSlots?.startId) return "首帧图生";
    if (frameSlots?.endId) return "尾帧";
    if (videoMode === "frames") return "首尾帧";
    if (videoMode === "all") return "多模态参考生视频";
    if (videoMode === "text") return "文生视频";
    return "";
}

export function buildOptimizerTargetSpec(params: { mode: "text" | "image" | "video" | "audio"; config: AiConfig; videoMode?: CanvasVideoReferenceMode; frameSlots?: VideoFrameSlotBinding; videoSupportsAudio?: boolean }): string {
    const { mode, config, videoMode, frameSlots, videoSupportsAudio } = params;
    if (mode === "audio") {
        const modelText = `${config.model || ""}`.toLowerCase();
        const isMusic = /(?:^|[^a-z0-9])(?:suno|lyria)(?:[^a-z0-9]|$)|music|音乐|配乐|bgm/i.test(modelText);
        return [
            isMusic ? "AI 音乐生成" : "语音/音频生成",
            config.audioVoice?.trim() ? `音色 ${config.audioVoice.trim()}` : "",
            config.audioSpeed?.trim() && config.audioSpeed.trim() !== "1" ? `语速 ${config.audioSpeed.trim()}x` : "",
            config.audioFormat?.trim() ? `格式 ${config.audioFormat.trim()}` : "",
        ]
            .filter(Boolean)
            .join("；");
    }

    if (mode === "video") {
        return [
            videoModeSpecLabel(videoMode, frameSlots),
            config.size && config.size !== "auto" ? `画幅 ${config.size}` : "",
            config.vquality ? `分辨率 ${config.vquality}` : "",
            config.videoSeconds ? `时长 ${config.videoSeconds} 秒` : "",
            videoSupportsAudio ? (config.videoGenerateAudio === "false" ? "无声" : "有声") : "",
        ]
            .filter(Boolean)
            .join("；");
    }

    if (mode === "image") {
        return [
            config.size && config.size !== "auto" ? `画幅 ${config.size}` : "",
            config.imageResolution && config.imageResolution !== "auto" ? `分辨率 ${config.imageResolution}` : "",
            config.quality && config.quality !== "auto" ? `质量 ${config.quality}` : "",
        ]
            .filter(Boolean)
            .join("；");
    }

    return "";
}
