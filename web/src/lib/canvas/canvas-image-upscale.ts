import { generationTaskInput } from "@/lib/canvas/canvas-generation-task-sync";
import { nodeReferenceImage } from "@/lib/canvas/canvas-project-generation";
import { IMAGE_UPSCALE_MODEL_PARAMETER, IMAGE_UPSCALE_OPERATION } from "@/lib/image-parameters";
import { resourceStorageKey } from "@/services/api/resources";
import type { GenerationTask } from "@/services/api/task-center";
import { modelOptionName, modelOptionsFromChannels, resolveModelChannel, type AiConfig } from "@/stores/use-config-store";
import type { CanvasNodeData } from "@/types/canvas";
import type { ReferenceImage } from "@/types/image";

export type ImageUpscaleParams = {
    model: string;
    upscaleModel?: string;
    selection?: { name: string; value: string | number };
};

export type ImageUpscaleRecord = ImageUpscaleParams & { sourceNodeId: string; sourceResourceId?: string };

export function imageUpscaleTaskSourceResourceId(task: GenerationTask) {
    return generationTaskInput(task)?.sourceResourceId;
}

export function imageUpscaleSource(record: ImageUpscaleRecord, sourceNode?: CanvasNodeData, task?: GenerationTask): ReferenceImage | null {
    const resourceId = record.sourceResourceId || (task && imageUpscaleTaskSourceResourceId(task));
    if (resourceId) return { id: record.sourceNodeId, name: `reference-${record.sourceNodeId}.png`, type: "image/png", dataUrl: "", storageKey: resourceStorageKey(resourceId) };
    // 旧节点可从已受理任务恢复源图。只有未提交的节点才从画布读取当前素材。
    return !task && sourceNode ? nodeReferenceImage(sourceNode) : null;
}

export function listImageUpscaleModels(config: AiConfig) {
    const channels = config.channels.filter((channel) => channel.scope === "system" && channel.enabled !== false);
    return modelOptionsFromChannels(channels).filter((model) => {
        const channel = resolveModelChannel(config, model);
        const cost = channel.modelCosts?.find((item) => item.model === modelOptionName(model));
        return cost?.available !== false && cost?.capabilityConfig?.image?.processing === IMAGE_UPSCALE_OPERATION;
    });
}

function imageUpscaleValues(params: ImageUpscaleParams) {
    const values: Record<string, string | number> = params.selection ? { [params.selection.name]: params.selection.value } : {};
    if (params.upscaleModel) values[IMAGE_UPSCALE_MODEL_PARAMETER] = params.upscaleModel;
    return values;
}

export function imageUpscaleTaskInput(options: { config: AiConfig; params: ImageUpscaleParams; source: ReferenceImage; projectId: string; nodeId: string; signal?: AbortSignal }) {
    const { config, params, source, projectId, nodeId, signal } = options;
    if (!listImageUpscaleModels(config).includes(params.model)) throw new Error("当前高清模型已不可用，请重新选择");
    return {
        projectId,
        nodeId,
        mode: "image" as const,
        prompt: "图片高清",
        config: {
            ...config,
            model: params.model,
            imageModel: params.model,
            count: "1",
            size: "",
            quality: "",
            imageResolution: "",
            transparentBackground: "",
            systemPrompt: "",
            imageParameters: JSON.stringify(imageUpscaleValues(params)),
            taskWorkflowProvider: "model" as const,
        },
        referenceImages: [source],
        metadata: { sourceNodeId: source.id },
        signal,
    };
}

export function imageUpscaleQuoteRequest(config: AiConfig, params: ImageUpscaleParams) {
    return {
        channelId: resolveModelChannel(config, params.model).id,
        modelKey: modelOptionName(params.model),
        intent: { capability: "image" as const, operation: IMAGE_UPSCALE_OPERATION, inputs: { image: 1 }, options: imageUpscaleValues(params) },
    };
}
