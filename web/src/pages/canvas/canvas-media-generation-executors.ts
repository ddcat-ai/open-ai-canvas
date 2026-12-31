import { nanoid } from "nanoid";

import { NODE_DEFAULT_SIZE } from "@/constant/canvas";
import { canGenerateMediaInPlace, findAvailableGenerationGroupPosition, resolveGenerationGroupPlacement } from "@/lib/canvas/canvas-generation-layout";
import { buildGenerationNodeTitle, manualNodeTitle } from "@/lib/canvas/canvas-generation-title";
import { nodeSizeFromRatio } from "@/lib/canvas/canvas-node-size";
import { nextCanvasVersionLabel } from "@/lib/canvas/canvas-layout";
import { buildAudioGenerationMetadata, buildVideoGenerationMetadata, generationReferenceUrls, resetGenerationTaskMetadata, runCanvasGenerationTaskToConsumer, videoDraftFinalResolutions } from "@/lib/canvas/canvas-project-generation";
import { canvasGenerationPromptMetadata } from "@/lib/canvas/canvas-generation-submission";
import { getGenerationResourceNodes } from "@/lib/canvas/canvas-resource-references";
import { mediaVersionFieldsBeforeReplace } from "@/lib/canvas/canvas-media-versions";
import { restoreVideoDraftAfterUpgradeFailure } from "@/lib/canvas/canvas-task-state";
import { producedModelCandidateForGeneration } from "@/lib/canvas/produced-model";
import { isDoubaoAudioConfig, isEvoLinkSeedAudioConfig } from "@/lib/audio-generation";
import { formatVideoResolutionLabel } from "@/lib/video-generation-options";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

import type { CanvasGenerationExecution } from "./canvas-generation-executor-types";

const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_SUCCESS = "success" as const;

export async function executeVideoGeneration({
    nodeId,
    sourceNode,
    canvasNodes,
    prompt,
    effectivePrompt,
    generationConfig,
    generationContext,
    controller,
    projectId,
    canvasConnections,
    setNodes,
    setConnections,
    startGenerationRequest,
    finishGenerationRequest,
    bindGenerationTask,
    applyGenerationTaskResult,
    registerPendingNodeIds,
    styleMetadata,
    skillMetadata,
    taskContext,
    retryContext,
}: CanvasGenerationExecution) {
    const draftMode = generationConfig.videoDraftMode === true;
    const spec = nodeSizeFromRatio(generationConfig.size, NODE_DEFAULT_SIZE[CanvasNodeType.Video].width, NODE_DEFAULT_SIZE[CanvasNodeType.Video].height) || NODE_DEFAULT_SIZE[CanvasNodeType.Video];
    const sourceHasVideo = sourceNode?.type === CanvasNodeType.Video && Boolean(sourceNode.metadata?.content || sourceNode.metadata?.storageKey);
    const createDraftSibling = draftMode && sourceHasVideo;
    const reuseSourceNode = !createDraftSibling && canGenerateMediaInPlace(sourceNode, CanvasNodeType.Video);
    const isExistingVideoNode = sourceHasVideo && !reuseSourceNode;
    const videoId = reuseSourceNode ? nodeId : nanoid();
    const versionRootId = isExistingVideoNode && sourceNode ? sourceNode.metadata?.versionOfNodeId || sourceNode.id : undefined;
    const parent = sourceNode?.position || { x: 0, y: 0 };
    // 与图片生成同一套摆放规则：来源右侧 + 120px、纵向对齐中心，放不下就近右移/下移。
    const placement = reuseSourceNode || !sourceNode
        ? parent
        : resolveGenerationGroupPlacement(
            canvasNodes,
            { x: parent.x + (sourceNode.width || spec.width) + 120, y: parent.y + (sourceNode.height || spec.height) / 2 - spec.height / 2 },
            spec,
            spec,
            0).position;
    const videoGenerationMetadata = buildVideoGenerationMetadata(sourceNode, generationContext, generationConfig);
    // 原位重新生成沿用用户起的名称（命名标记随旧 metadata 一起保留）；新建的结果节点仍按提示词命名。
    const keptVideoTitle = reuseSourceNode ? manualNodeTitle(canvasNodes.find((node) => node.id === nodeId)) : undefined;
    const videoNode: CanvasNodeData = {
        id: videoId,
        type: CanvasNodeType.Video,
        title: effectivePrompt.slice(0, 32) || "Generated Video",
        position: reuseSourceNode ? sourceNode!.position : placement,
        width: reuseSourceNode ? sourceNode!.width : spec.width,
        height: reuseSourceNode ? sourceNode!.height : spec.height,
        metadata: {
            // 就地重生成不能继承旧任务的计时字段；媒体内容与提示词不在清理范围内。
            ...resetGenerationTaskMetadata(reuseSourceNode ? sourceNode?.metadata : undefined, NODE_STATUS_LOADING),
            manualTitle: Boolean(keptVideoTitle),
            ...(reuseSourceNode ? mediaVersionFieldsBeforeReplace(sourceNode) : {}),
            taskCreatedAt: new Date().toISOString(),
            ...canvasGenerationPromptMetadata(prompt, effectivePrompt),
            status: NODE_STATUS_LOADING,
            errorDetails: undefined,
            generationErrorCode: undefined,
            resourceReloadAvailable: undefined,
            failedPromptFingerprint: undefined,
            model: generationConfig.model,
            producedModelCandidate: producedModelCandidateForGeneration(generationConfig),
            size: generationConfig.size,
            seconds: generationConfig.videoSeconds,
            vquality: generationConfig.vquality,
            generateAudio: generationConfig.videoGenerateAudio,
            watermark: generationConfig.videoWatermark,
            references: generationReferenceUrls(generationContext),
            ...videoGenerationMetadata,
            videoDraftStage: draftMode ? "draft_generating" : undefined,
            videoDraftSourceTaskId: undefined,
            videoDraftResolution: undefined,
            videoDraftError: undefined,
            videoReferenceMode:
                sourceNode?.metadata?.videoReferenceMode ??
                (sourceNode?.type === CanvasNodeType.Video && videoGenerationMetadata.videoEditOperation === "reference_to_video" && !videoGenerationMetadata.videoStartFrameNodeId && !videoGenerationMetadata.videoEndFrameNodeId ? "all" : undefined),
            ...styleMetadata,
            ...skillMetadata,
        },
    };
    registerPendingNodeIds([videoId]);
    // 待生成版本先加入版本族，但只有成功结果才能替换当前主版本。
    setNodes((current) => {
        if (reuseSourceNode) return current.map((node) => (node.id === nodeId ? { ...node, ...videoNode } : node));
        if (createDraftSibling) return [...current, { ...videoNode, position: findAvailableGenerationGroupPosition(current, videoNode.position, videoNode) }];
        if (!isExistingVideoNode || !sourceNode) return [...current.map((node) => (node.id === nodeId ? { ...node, metadata: { ...node.metadata, status: NODE_STATUS_SUCCESS } } : node)), videoNode];
        const rootId = versionRootId!;
        const nextLabel = nextCanvasVersionLabel(rootId, current);
        const hasPrimaryVersion = current.some((node) => (node.metadata?.versionOfNodeId || node.id) === rootId && node.metadata?.versionPrimary);
        return [
            ...current.map((node) => {
                if ((node.metadata?.versionOfNodeId || node.id) !== rootId) return node;
                return {
                    ...node,
                    metadata: {
                        ...node.metadata,
                        versionOfNodeId: rootId,
                        versionLabel: node.metadata?.versionLabel || "A",
                        versionPrimary: node.metadata?.versionPrimary || (!hasPrimaryVersion && node.id === sourceNode.id),
                        status: node.id === nodeId ? NODE_STATUS_SUCCESS : node.metadata?.status,
                    },
                };
            }),
            { ...videoNode, metadata: { ...videoNode.metadata, versionOfNodeId: rootId, versionLabel: nextLabel, versionPrimary: false } },
        ];
    });
    // 重新生成已有视频时，新节点继承源视频的上游连接，与源视频保持并行关系，而不是作为其下游子节点。
    if (!reuseSourceNode) {
        setConnections((current) => {
            if (!isExistingVideoNode) return [...current, { id: nanoid(), fromNodeId: nodeId, toNodeId: videoId }];
            return [...current, ...canvasConnections.filter((connection) => connection.toNodeId === nodeId).map((connection) => ({ ...connection, id: nanoid(), toNodeId: videoId }))];
        });
    }

    startGenerationRequest(videoId, nodeId, nodeId, controller);
    try {
        await runCanvasGenerationTaskToConsumer(
            {
                projectId,
                nodeId: videoId,
                ...retryContext,
                mode: "video",
                prompt: effectivePrompt,
                config: generationConfig,
                referenceImages: generationContext.referenceImages,
                referenceVideos: generationContext.referenceVideos,
                referenceAudios: generationContext.referenceAudios,
                signal: controller.signal,
                metadata: {
                    assetTitle: videoNode.title,
                    sourceNodeId: nodeId,
                    ...taskContext,
                    resolvedCharacterVersions: generationContext.resolvedCharacterVersions,
                    resolvedCharacterVoices: generationContext.resolvedCharacterVoices,
                    promptTemplateOperation: sourceNode?.metadata?.promptTemplateOperation,
                    promptTemplateVariables: sourceNode?.metadata?.promptTemplateVariables,
                    ...videoGenerationMetadata,
                    ...styleMetadata,
                    ...skillMetadata,
                },
            },
            {
                bindTask: (task) => bindGenerationTask(videoId, task),
                consumeTask: (task) => applyGenerationTaskResult(videoId, task),
            },
        );
    } finally {
        finishGenerationRequest(videoId, controller);
    }
}

export async function executeVideoDraftUpgrade(
    {
        nodeId,
        generationConfig,
        sourceNode,
        controller,
        projectId,
        taskContext,
        setNodes,
        bindGenerationTask,
        applyGenerationTaskResult,
        showError,
    }: Pick<CanvasGenerationExecution, "nodeId" | "generationConfig" | "sourceNode" | "controller" | "projectId" | "taskContext" | "setNodes" | "bindGenerationTask" | "applyGenerationTaskResult" | "showError">,
    draftSourceTaskId: string,
    resolution: string,
) {
    const label = formatVideoResolutionLabel(resolution);
    if (!videoDraftFinalResolutions(generationConfig, generationConfig.model).includes(resolution)) throw new Error(`当前渠道未开放 ${label} 成片`);
    const upgradeConfig = { ...generationConfig, vquality: resolution, videoDraftMode: false };
    let submitted = false;
    try {
        await runCanvasGenerationTaskToConsumer(
            {
                projectId,
                nodeId,
                mode: "video",
                prompt: `生成 ${label} 成片`,
                config: upgradeConfig,
                referenceImages: [],
                referenceVideos: [],
                referenceAudios: [],
                signal: controller.signal,
                metadata: {
                    assetTitle: sourceNode?.title || "Generated Video",
                    sourceNodeId: nodeId,
                    source: "canvas_video",
                    ...taskContext,
                    videoDraftSourceTaskId: draftSourceTaskId,
                },
            },
            {
                bindTask: (task) => {
                    if (!submitted) {
                        submitted = true;
                        setNodes((current) => current.map((node) => (node.id === nodeId ? { ...node, metadata: { ...node.metadata, videoDraftStage: "final_generating", videoDraftError: undefined, vquality: resolution } } : node)));
                    }
                    bindGenerationTask(nodeId, task);
                },
                consumeTask: (task) => applyGenerationTaskResult(nodeId, task),
            },
        );
    } catch (error) {
        const canceled = controller.signal.aborted || (error instanceof Error && error.name === "AbortError");
        const details = error instanceof Error ? error.message : `${label} 成片生成失败`;
        if (!canceled) showError(details);
        setNodes((current) =>
            current.map((node) => {
                if (node.id !== nodeId || !node.metadata) return node;
                const { videoDraftStage, taskStatus } = node.metadata;
                const failedUpgrade = videoDraftStage === "final_generating" && (taskStatus === "failed" || taskStatus === "cancelled");
                return failedUpgrade || (videoDraftStage === "draft_ready" && !canceled) ? { ...node, metadata: restoreVideoDraftAfterUpgradeFailure(node.metadata, details) } : node;
            }),
        );
    }
}

export async function executeAudioGeneration({
    nodeId,
    sourceNode,
    canvasNodes,
    canvasConnections,
    prompt,
    effectivePrompt,
    generationConfig,
    generationContext,
    controller,
    projectId,
    setNodes,
    setConnections,
    startGenerationRequest,
    finishGenerationRequest,
    bindGenerationTask,
    applyGenerationTaskResult,
    registerPendingNodeIds,
    taskContext,
    skillMetadata,
    retryContext,
}: CanvasGenerationExecution) {
    const spec = NODE_DEFAULT_SIZE[CanvasNodeType.Audio];
    // 空音频节点与已有生成结果都原位产出；旧音频进入版本历史，生成期间仍可试听。
    const reuseSourceNode = canGenerateMediaInPlace(sourceNode, CanvasNodeType.Audio);
    const isExistingAudioNode = sourceNode?.type === CanvasNodeType.Audio && Boolean(sourceNode.metadata?.content);
    const audioId = reuseSourceNode ? nodeId : nanoid();
    const parent = sourceNode?.position || { x: 0, y: 0 };
    const keptAudioTitle = reuseSourceNode ? manualNodeTitle(canvasNodes.find((node) => node.id === nodeId)) : undefined;
    const audioNode: CanvasNodeData = {
        id: audioId,
        type: CanvasNodeType.Audio,
        title: keptAudioTitle ?? buildGenerationNodeTitle(effectivePrompt, "Generated Audio"),
        position: reuseSourceNode ? sourceNode!.position : { x: parent.x + (sourceNode?.width || spec.width) + 96, y: parent.y + ((sourceNode?.height || spec.height) - spec.height) / 2 },
        width: reuseSourceNode ? sourceNode!.width : spec.width,
        height: reuseSourceNode ? sourceNode!.height : spec.height,
        metadata: {
            ...(reuseSourceNode ? resetGenerationTaskMetadata(sourceNode?.metadata, NODE_STATUS_LOADING) : {}),
            ...(reuseSourceNode && isExistingAudioNode ? mediaVersionFieldsBeforeReplace(sourceNode) : {}),
            audioVoiceBindings: sourceNode?.metadata?.audioVoiceBindings,
            manualTitle: Boolean(keptAudioTitle),
            ...canvasGenerationPromptMetadata(prompt, effectivePrompt),
            status: NODE_STATUS_LOADING,
            ...buildAudioGenerationMetadata(generationConfig),
            ...skillMetadata,
        },
    };
    registerPendingNodeIds([audioId]);
    setNodes((current) =>
        reuseSourceNode ? current.map((node) => (node.id === nodeId ? { ...node, ...audioNode } : node)) : [...current.map((node) => (node.id === nodeId ? { ...node, metadata: { ...node.metadata, status: NODE_STATUS_SUCCESS } } : node)), audioNode],
    );
    if (!reuseSourceNode) {
        const inputIds = new Set(getGenerationResourceNodes(nodeId, canvasNodes, canvasConnections).map((node) => node.id));
        if (!isExistingAudioNode || generationContext.referenceAudios.some((audio) => audio.id === nodeId)) inputIds.add(nodeId);
        const links = Array.from(inputIds, (fromNodeId) => ({ id: nanoid(), fromNodeId, toNodeId: audioId }));
        setConnections((current) => [...current, ...links]);
    }

    startGenerationRequest(audioId, nodeId, nodeId, controller);
    try {
        await runCanvasGenerationTaskToConsumer(
            {
                projectId,
                nodeId: audioId,
                ...retryContext,
                mode: "audio",
                ...canvasAudioTaskInput(generationConfig, effectivePrompt, generationContext),
                config: generationConfig,
                signal: controller.signal,
                metadata: {
                    assetTitle: audioNode.title,
                    sourceNodeId: nodeId,
                    ...taskContext,
                    ...(sourceNode?.metadata?.audioVoiceBindings?.length ? { audioVoiceBindings: sourceNode.metadata.audioVoiceBindings } : {}),
                    resolvedCharacterVersions: generationContext.resolvedCharacterVersions,
                    resolvedCharacterVoiceKey: generationContext.resolvedCharacterVoices[0]?.voiceKey,
                    ...skillMetadata,
                },
            },
            {
                bindTask: (task) => bindGenerationTask(audioId, task),
                consumeTask: (task) => applyGenerationTaskResult(audioId, task),
            },
        );
    } finally {
        finishGenerationRequest(audioId, controller);
    }
}

export function canvasAudioTaskInput(config: CanvasGenerationExecution["generationConfig"], prompt: string, { referenceAudios, referenceImages }: Pick<CanvasGenerationExecution["generationContext"], "referenceAudios" | "referenceImages">) {
    return { referenceImages, referenceAudios, prompt: doubaoAudioPrompt(config, prompt, referenceAudios.length, referenceImages.length) };
}

function doubaoAudioPrompt(config: CanvasGenerationExecution["generationConfig"], prompt: string, audioCount: number, imageCount: number) {
    if (isEvoLinkSeedAudioConfig(config)) {
        if (audioCount <= 0) return prompt;
        const next = prompt.replace(/@(音频|Audio|audio)(\d+)/g, "@audio$2");
        const missing = Array.from({ length: audioCount }, (_, index) => `@audio${index + 1}`).filter((marker) => !next.includes(marker));
        return missing.length ? `${missing.join(" ")} ${next}` : next;
    }
    if (config.audioMode === "tts") return prompt;
    if (!isDoubaoAudioConfig(config)) return prompt;
    // 参考图片模式的 text_prompt 只保留要合成的文本，图片走 references。
    if (imageCount > 0)
        return prompt
            .replace(/@(图片|音频|视频|绘图|角色|文本)\d+/g, " ")
            .replace(/[ \t]{2,}/g, " ")
            .trim();
    if (audioCount <= 0) return prompt;
    // 官方参考音频用 @Audio1、@Audio2，和 references 的顺序一致。画布里的 @音频N 只是编辑器槽位。
    const next = prompt.replace(/@音频(\d+)/g, "@Audio$1");
    const missing = Array.from({ length: audioCount }, (_, index) => `@Audio${index + 1}`).filter((marker) => !next.includes(marker));
    return missing.length ? `${missing.join(" ")} ${next}` : next;
}
