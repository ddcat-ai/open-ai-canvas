import { logicalModelIDForConfig, modelDisplayName, modelOptionName, resolveModelChannel, type AiConfig } from "@/stores/use-config-store";

/** 与后端模型知识库保持同一系列划分；未识别的模型只允许相同模型身份复用分析。 */
export function viralModelFamily(model: string, label = "") {
    const name = `${model} ${label}`.toLowerCase();
    const families: Array<[string, string[]]> = [
        ["seedance", ["seedance", "seendance", "即梦"]],
        ["kling", ["kling", "可灵", "keling"]],
        ["gemini-omni", ["gemini+omni", "gemini全模态"]],
        ["veo", ["veo"]],
        ["wan", ["wan3", "wan2", "wanx", "wan-3", "wan-2", "万相"]],
        ["happyhorse", ["happyhorse", "happy-horse", "happy horse", "happy_horse"]],
        ["vidu", ["vidu"]],
        ["minimax", ["minimax", "hailuo", "海螺"]],
        ["grok", ["grok"]],
        ["muse", ["muse"]],
    ];
    return families.find(([, keywords]) => keywords.some((keyword) => keyword.split("+").every((part) => name.includes(part))))?.[0] || "";
}

export type ViralModelIdentity = { modelKey?: string; model?: string; modelLabel?: string; logicalModelId?: string; channelId?: string; modelFamily?: string };

export function viralModelIdentity(config: AiConfig, model: string): ViralModelIdentity {
    return {
        modelKey: modelOptionName(model),
        modelLabel: modelDisplayName(config, model),
        logicalModelId: logicalModelIDForConfig({ ...config, model }) || undefined,
        channelId: resolveModelChannel(config, model)?.id,
    };
}

export function viralModelsCompatible(saved: ViralModelIdentity, current: ViralModelIdentity) {
    const savedFamily = saved.modelFamily?.startsWith("unknown:") ? "" : saved.modelFamily || viralModelFamily(saved.modelKey || saved.model || "", saved.modelLabel);
    const currentFamily = current.modelFamily?.startsWith("unknown:") ? "" : current.modelFamily || viralModelFamily(current.modelKey || current.model || "", current.modelLabel);
    if (savedFamily || currentFamily) return Boolean(savedFamily && savedFamily === currentFamily);
    if (saved.logicalModelId || current.logicalModelId) return Boolean(saved.logicalModelId && saved.logicalModelId === current.logicalModelId);
    return Boolean((saved.modelKey || saved.model) && (saved.modelKey || saved.model) === (current.modelKey || current.model) && saved.channelId === current.channelId);
}
