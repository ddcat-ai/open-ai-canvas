import { NODE_DEFAULT_SIZE } from "@/constant/canvas";
import { commitCanvasGenerationResult } from "@/lib/canvas/canvas-generation-result";
import { batchOutputResultPending } from "@/lib/canvas/canvas-batch-references";
import { findCanvasNodeAsset } from "@/lib/canvas/canvas-node-asset";
import { findAvailableGenerationGroupPosition, imageGenerationChildPosition } from "@/lib/canvas/canvas-generation-layout";
import { fitImageNodeSize, fitNodeSize, imageNodeSizeFromRatio, preserveImageNodeSize, VIDEO_NODE_MAX_SIZE } from "@/lib/canvas/canvas-node-size";
import { compositeEmotionImage } from "@/lib/canvas/canvas-emotion";
import { storeGeneratedAudio } from "@/services/api/audio";
import { storeGeneratedVideo } from "@/services/api/video";
import { parseBackendGenerationResult } from "@/services/api/generation-task";
import type { GenerationTask, GenerationTaskOutput } from "@/services/api/task-center";
import { resolveMediaUrl, type UploadedFile } from "@/services/file-storage";
import { resolveImageUrl, uploadImage, type UploadedImage } from "@/services/image-storage";
import { resourceFileUrl, resourceIdFromStorageKey } from "@/services/api/resources";
import { CanvasGenerationDurableAckError } from "@/services/canvas-generation-consumer";
import { runGenerationConsumer } from "@/services/generation-consumer-lifecycle";
import { useCanvasStore } from "@/stores/canvas/use-canvas-store";
import { useAssetStore } from "@/stores/use-asset-store";
import { applyGenerationConsumerEffect, generationEffectApplied } from "@/services/generation-consumer-dedupe";
import { commitProducedModel } from "@/lib/canvas/produced-model";
import { experimentalLayerSignature, hasUsableLayerTransparency, imageLayerCompositeSignature, validateImageLayerOutput } from "@/lib/canvas/canvas-image-layers";
import { composeCanvasImageLayerGroup, decodeAndComposeImageLayers, inspectImageLayer, normalizeImageLayerCanvas } from "@/services/canvas-image-layer-compositor";
import { patchImageLayerBackground } from "@/services/canvas-image-layer-source";
import { imageLayerTargetName } from "@/lib/canvas/canvas-image-layer-plan";
import { resetGenerationTaskMetadata } from "@/lib/canvas/canvas-task-state";
import { formatVideoResolutionLabel } from "@/lib/video-generation-options";
import { CanvasNodeType, type CanvasGenerationMode, type CanvasNodeData, type CanvasNodeMetadata } from "@/types/canvas";
import { isCommerceNode, applyCommerceOutput } from "./commerce-workflow";

export function generationTaskInput(task: GenerationTask) {
    if (!task.inputJson) return null;
    try {
        return JSON.parse(task.inputJson) as {
            mode?: CanvasGenerationMode;
            operation?: string;
            layering?: { layerCount?: number; layerDescriptions?: string[] };
            metadata?: {
                nodeId?: string;
                sourceNodeId?: string;
                domainProjectId?: string;
                clientOperationId?: string;
                layerDecomposition?: boolean;
                layeredGeneration?: { enabled?: boolean; layerCount?: number; layerDescriptions?: string[] };
                edit?: string;
            };
            prompt?: string;
        };
    } catch {
        return null;
    }
}

/** Persisted text tasks carry the operation identity in input metadata. */
export function generationTaskOperationId(task: GenerationTask) {
    const operation = task.clientOperationId || generationTaskInput(task)?.metadata?.clientOperationId;
    return typeof operation === "string" ? operation : "";
}

export function generationTaskNodeId(task: GenerationTask) {
    return task.clientContext?.nodeId || generationTaskInput(task)?.metadata?.nodeId || "";
}

export function generationTaskMode(task: GenerationTask, fallback?: CanvasGenerationMode): CanvasGenerationMode {
    const inputMode = generationTaskInput(task)?.mode;
    if (inputMode === "text" || inputMode === "image" || inputMode === "video" || inputMode === "audio") return inputMode;
    if (task.type === "canvas_text") return "text";
    if (task.type === "canvas_video") return "video";
    if (task.type === "canvas_audio") return "audio";
    if (task.type === "canvas_image") return "image";
    return fallback || "image";
}

export function generationTaskCanReloadResource(task: GenerationTask) {
    const mode = generationTaskMode(task);
    return task.status === "succeeded" && (mode === "image" || mode === "video" || mode === "audio") && (Boolean(task.resultJson) || Boolean(task.outputs?.length));
}

export function imageMetadata(image: UploadedImage): CanvasNodeMetadata {
    return {
        content: image.url,
        storageKey: image.storageKey,
        status: "success",
        naturalWidth: image.width,
        naturalHeight: image.height,
        bytes: image.bytes,
        mimeType: image.mimeType,
        errorDetails: undefined,
        generationErrorCode: undefined,
        resourceReloadAvailable: undefined,
        failedPromptFingerprint: undefined,
    };
}

export function videoMetadata(video: UploadedFile): CanvasNodeMetadata {
    return {
        content: video.url,
        storageKey: video.storageKey,
        status: "success",
        naturalWidth: video.width,
        naturalHeight: video.height,
        bytes: video.bytes,
        mimeType: video.mimeType || "video/mp4",
        durationMs: video.durationMs,
        hasAudio: video.hasAudio,
        videoPreview: video.preview
            ? {
                  content: video.preview.url,
                  storageKey: video.preview.storageKey,
                  width: video.preview.width,
                  height: video.preview.height,
                  bytes: video.preview.bytes,
                  mimeType: video.preview.mimeType,
              }
            : undefined,
        errorDetails: undefined,
        generationErrorCode: undefined,
        resourceReloadAvailable: undefined,
        failedPromptFingerprint: undefined,
    };
}

export function audioMetadata(audio: UploadedFile): CanvasNodeMetadata {
    return {
        content: audio.url,
        storageKey: audio.storageKey,
        status: "success",
        bytes: audio.bytes,
        mimeType: audio.mimeType || "audio/mpeg",
        durationMs: audio.durationMs,
        errorDetails: undefined,
        generationErrorCode: undefined,
        resourceReloadAvailable: undefined,
        failedPromptFingerprint: undefined,
    };
}

function workflowMetadataForResultNode(): Partial<CanvasNodeMetadata> {
    return {
        workflowProvider: undefined,
        runningHubWorkflowId: undefined,
        runningHubWorkflowKind: undefined,
        workflowParameters: undefined,
    };
}

// 原地重生会换 storageKey 但继承旧 assetId，形成「旧素材 + 新资源」配对，云端校验会永久拒绝。
// 新媒体结果必须清掉旧绑定，交给入库/修复路径按新资源重绑。
export function applyGeneratedMediaResultMetadata(node: CanvasNodeData, media: CanvasNodeMetadata, extra: Partial<CanvasNodeMetadata> = {}, fallbackModel?: string): CanvasNodeMetadata {
    return commitProducedModel(
        {
            ...node.metadata,
            ...workflowMetadataForResultNode(),
            ...media,
            ...extra,
            ...(batchOutputResultPending(node.metadata) && media.status === "success" && (media.content || media.storageKey)
                ? {
                      batchResultInputSignature: node.metadata?.batchInputSignature,
                      previewContent: undefined,
                      imageRotation: undefined,
                  }
                : {}),
            errorDetails: undefined,
            assetId: undefined,
        },
        fallbackModel,
    );
}

async function uploadDerivedImageResult(input: string | Blob) {
    try {
        const uploaded = await uploadImage(input);
        if (uploaded.pendingRemoteUpload) throw new Error("加工图片仅缓存在本机，服务端保存未完成；请重试保存结果");
        return uploaded;
    } catch (error) {
        throw new CanvasGenerationDurableAckError(error);
    }
}

export async function buildSourceImageLayerNodeResult(node: CanvasNodeData, image: { dataUrl: string }, signal: AbortSignal): Promise<CanvasNodeData> {
    const extraction = node.metadata?.layerExtraction;
    if (!extraction?.strategy || extraction.strategy.method === "generate") throw new Error("本层不是原图提取结果");
    if ((extraction.index === 0) !== (extraction.strategy.method === "source")) throw new Error("原图提取方式与本层角色不一致");
    if (signal.aborted) throw new DOMException("拆层已停止", "AbortError");
    const uploaded = await uploadDerivedImageResult(image.dataUrl);
    if (signal.aborted) throw new DOMException("拆层已停止", "AbortError");
    return {
        ...node,
        metadata: applyGeneratedMediaResultMetadata({ ...node, metadata: resetGenerationTaskMetadata(node.metadata) }, imageMetadata(uploaded), {
            model: undefined,
            producedModelCandidate: undefined,
            producedModel: undefined,
            layerExtraction: { ...extraction, phase: "complete", rejectedTaskId: undefined, extractionTaskId: undefined },
        }),
    };
}

export async function buildGenerationTaskNodeResult(node: CanvasNodeData, task: GenerationTask, nodes: CanvasNodeData[] = [node], outputIndex = 0): Promise<CanvasNodeData> {
    const mode = generationTaskMode(task, node.type === CanvasNodeType.Text ? "text" : node.type === CanvasNodeType.Video ? "video" : node.type === CanvasNodeType.Audio ? "audio" : "image");
    const prompt = node.metadata?.prompt || task.prompt;
    const result = parseBackendGenerationResult(task);

    if (mode === "image") {
        const sourceResultStorageKey = result.images?.[outputIndex]?.storageKey;
        let extraction = node.metadata?.layerExtraction;
        let needsRemoval = false;
        if (node.metadata?.layerExtraction) {
            if (result.images?.length !== 1) throw new Error("逐层提取必须返回一张独立图片，不能返回拼版或多张候选图");
            const normalized = await normalizeImageLayerCanvas(result.images[0], extraction?.canvas);
            const info = normalized.info;
            result.images[0] = normalized.image;
            if (!info.nonempty) throw new Error("提取结果是完全透明的空图层");
            if (extraction?.canvas && (info.width !== extraction.canvas.width || info.height !== extraction.canvas.height)) throw new Error("图层尺寸与底图不一致，已停止后续调用");
            needsRemoval = Boolean(extraction?.index && !hasUsableLayerTransparency(info) && extraction.allowBackgroundRemoval && extraction.phase === "extract");
            if (!needsRemoval) validateImageLayerOutput(info);
            if (extraction?.index === 0 && extraction.backgroundPatch) result.images[0] = await patchImageLayerBackground(normalized.image, extraction.backgroundPatch);
            extraction = { ...extraction!, phase: needsRemoval ? "background-removal-required" : "complete", extractionTaskId: extraction?.phase === "extract" ? task.id : extraction?.extractionTaskId, rejectedTaskId: undefined };
        }
        const listed = result.images?.[outputIndex];
        if (!listed?.dataUrl && !listed?.storageKey) throw new Error("后端任务没有返回图片");
        // 已持久化的图片可以只有 storageKey（素材库回传、跨设备同步时 dataUrl 为空），展示地址按资源现取。
        const image = listed.dataUrl ? listed : { ...listed, dataUrl: await resolveImageUrl(listed.storageKey, "") };
        if (!image.dataUrl) throw new Error("图片结果资源不可用");
        let resultDataUrl = image.dataUrl;
        const emotionEdit = node.metadata?.emotionEdit;
        if (emotionEdit) {
            if (!emotionEdit.editRegion) throw new Error("情绪编辑任务缺少局部合成区域，已拒绝使用整图重绘结果");
            const sourceNode = nodes.find((item) => item.id === emotionEdit.sourceNodeId);
            if (!sourceNode?.metadata?.content) throw new Error("情绪编辑源图片已删除，无法恢复局部合成结果");
            const sourceDataUrl = await resolveImageUrl(sourceNode.metadata.storageKey, sourceNode.metadata.content);
            if (!sourceDataUrl) throw new Error("无法读取情绪编辑源图片，未使用整图重绘结果");
            resultDataUrl = await compositeEmotionImage(sourceDataUrl, image.dataUrl, emotionEdit.editRegion, emotionEdit.faceBox);
        }
        const uploaded =
            image.storageKey && !emotionEdit
                ? { url: await resolveImageUrl(image.storageKey, image.dataUrl), storageKey: image.storageKey, width: image.width || 0, height: image.height || 0, bytes: image.bytes || 0, mimeType: image.mimeType || "image/png" }
                : extraction || emotionEdit
                  ? await uploadDerivedImageResult(resultDataUrl)
                  : await uploadImage(resultDataUrl);
        const imageConfig = NODE_DEFAULT_SIZE[CanvasNodeType.Image];
        if (extraction) extraction = { ...extraction, sourceResultStorageKey: uploaded.storageKey !== sourceResultStorageKey ? sourceResultStorageKey : undefined };
        const directEdit = ["mask", "region", "annotation", "text"].includes(generationTaskInput(task)?.metadata?.edit || "");
        const requestedImageSize = directEdit ? null : imageNodeSizeFromRatio(node.metadata?.size || "auto");
        // 未报告文件像素时只用请求比例安排预览；不能把预览宽高冒充原图像素。
        const displaySize = uploaded.width > 0 && uploaded.height > 0 ? fitImageNodeSize(uploaded.width, uploaded.height) : requestedImageSize || fitImageNodeSize(node.width || imageConfig.width, node.height || imageConfig.height);
        const imageSize = preserveImageNodeSize(node, displaySize);
        return {
            ...node,
            type: CanvasNodeType.Image,
            width: imageSize.width,
            height: imageSize.height,
            position: directEdit ? node.position : { x: node.position.x + node.width / 2 - imageSize.width / 2, y: node.position.y + node.height / 2 - imageSize.height / 2 },
            metadata: applyGeneratedMediaResultMetadata(
                node,
                imageMetadata(uploaded),
                { prompt, ...completedTaskMetadata(task), generationOutputCount: 1, ...(extraction ? { layerExtraction: extraction, status: needsRemoval ? "idle" : "success" } : {}) },
                task.model,
            ),
        };
    }

    if (mode === "video") {
        if (!result.video?.storageKey && !result.video?.dataUrl) throw new Error("后端任务没有返回视频");
        const video = result.video.storageKey ? prepareGeneratedRemoteVideo({ ...result.video, storageKey: result.video.storageKey }) : await storeGeneratedVideo({ url: result.video.dataUrl, mimeType: result.video.mimeType || "video/mp4" });
        const completion = completedTaskMetadata(task);
        if (node.metadata?.videoDraftStage === "draft_generating") {
            const draftTaskId = task.providerRequestId?.trim();
            completion.videoDraftStage = "draft_ready";
            completion.videoDraftSourceTaskId = draftTaskId ? task.id : undefined;
            completion.videoDraftResolution = node.metadata.vquality;
            completion.taskStage = draftTaskId ? "样片已完成" : "样片已完成，缺少成片所需的上游任务 ID";
        } else if (node.metadata?.videoDraftStage === "final_generating") {
            completion.videoDraftStage = "final_ready";
            completion.videoDraftSourceTaskId = undefined;
            completion.videoDraftResolution = undefined;
            completion.taskStage = `${formatVideoResolutionLabel(node.metadata.vquality)} 成片已完成`;
        }
        const videoSize = fitNodeSize(video.width || node.width || VIDEO_NODE_MAX_SIZE.width, video.height || node.height || VIDEO_NODE_MAX_SIZE.height, VIDEO_NODE_MAX_SIZE.width, VIDEO_NODE_MAX_SIZE.height);
        const geometry = node.metadata?.locked
            ? {}
            : {
                  width: videoSize.width,
                  height: videoSize.height,
                  position: { x: node.position.x + node.width / 2 - videoSize.width / 2, y: node.position.y + node.height / 2 - videoSize.height / 2 },
              };
        return {
            ...node,
            type: CanvasNodeType.Video,
            ...geometry,
            metadata: applyGeneratedMediaResultMetadata(node, videoMetadata(video), { prompt, ...completion }, task.model),
        };
    }

    if (mode === "audio") {
        if (!result.audio?.dataUrl) throw new Error("后端任务没有返回音频");
        const audio = result.audio.storageKey
            ? { url: await resolveMediaUrl(result.audio.storageKey, result.audio.dataUrl), storageKey: result.audio.storageKey, durationMs: result.audio.durationMs, bytes: result.audio.bytes || 0, mimeType: result.audio.mimeType || "audio/mpeg" }
            : await storeGeneratedAudio(await (await fetch(result.audio.dataUrl)).blob(), result.audio.format || "mp3");
        return { ...node, type: CanvasNodeType.Audio, metadata: applyGeneratedMediaResultMetadata(node, audioMetadata(audio), { prompt, ...completedTaskMetadata(task) }, task.model) };
    }

    if (!result.text) throw new Error("后端任务没有返回文本");
    if (isCommerceNode(node) && node.metadata?.commerceWorkflow) {
        const data = node.metadata.commerceWorkflow;
        if (!data.pending || generationTaskOperationId(task) !== data.pending.operationId) return node;
        try {
            const commerceWorkflow = applyCommerceOutput(data, result.text);
            return { ...node, metadata: { ...node.metadata, ...completedTaskMetadata(task), status: "success", errorDetails: undefined, commerceWorkflow } };
        } catch (error) {
            return { ...node, metadata: { ...node.metadata, ...completedTaskMetadata(task), status: "error", errorDetails: error instanceof Error ? error.message : "策划解析失败", commerceWorkflow: { ...data, rawOutput: result.text } } };
        }
    }
    return {
        ...node,
        type: CanvasNodeType.Text,
        metadata: {
            ...node.metadata,
            content: result.text,
            ...(result.assetId ? { assetId: result.assetId, assetVersionId: undefined } : {}),
            richText: undefined,
            prompt,
            ...completedTaskMetadata(task),
            status: "success",
            errorDetails: undefined,
            generationErrorCode: undefined,
            resourceReloadAvailable: undefined,
            failedPromptFingerprint: undefined,
        },
    };
}

type GeneratedVideoResult = {
    dataUrl: string;
    storageKey?: string;
    width?: number;
    height?: number;
    durationMs?: number;
    bytes?: number;
    mimeType?: string;
};

/** 后端已保存的生成视频使用稳定资源地址，浏览器播放和缓存由展示层负责。 */
function prepareGeneratedRemoteVideo(result: GeneratedVideoResult & { storageKey: string }): UploadedFile {
    const resourceId = resourceIdFromStorageKey(result.storageKey);
    if (!resourceId) throw new Error("生成视频缺少已保存的资源标识");
    // 后端成功任务已持久化媒体。浏览器缓存和播放地址按需加载，不能反过来
    // 将一次浏览器下载/访问失败判作生成失败并诱导用户重复付费提交。
    const url = resourceFileUrl(resourceId);
    return {
        url,
        storageKey: result.storageKey,
        width: result.width,
        height: result.height,
        durationMs: result.durationMs,
        bytes: result.bytes || 0,
        mimeType: result.mimeType || "video/mp4",
    };
}

export async function applyGenerationTaskResultToNodes(nodes: CanvasNodeData[], task: GenerationTask, targetNodeId?: string) {
    const node = findGenerationTaskNode(nodes, task, targetNodeId);
    if (!node) return { nodes, updated: false, nodeId: "", node: null };
    const { node: updatedNode, additionalNodes } = await buildGenerationTaskNodeResults(node, task, nodes);
    return {
        nodes: commitCanvasGenerationResult(nodes, node, updatedNode, task.id, additionalNodes),
        updated: true,
        nodeId: node.id,
        node: updatedNode,
        additionalNodes,
    };
}

export async function applyMaterializedGenerationTaskResultToNodes(nodes: CanvasNodeData[], task: GenerationTask, output: GenerationTaskOutput, effectKey: string, targetNodeId?: string) {
    const node = findGenerationTaskNode(nodes, task, targetNodeId);
    if (!node) return { nodes, updated: false, nodeId: "", node: null };
    if (generationEffectApplied(node.metadata || {}, effectKey) && generationTaskOutputsApplied(node, task, nodes)) {
        return { nodes, updated: true, nodeId: node.id, node, additionalNodes: [] };
    }
    const asset = useAssetStore.getState().assets.find((candidate) => candidate.id === output.materializedAssetId);
    if (!asset) throw new Error("生成任务输出素材不存在");
    const result = parseBackendGenerationResult(task);
    if (asset.kind === "image") {
        const images = [...(result.images || [])];
        // materialize 已保存整个任务；画布按真实输出序号接收每张图及其素材绑定。
        for (const item of task.outputs?.length ? task.outputs : [output]) {
            const imageAsset = useAssetStore.getState().assets.find((candidate) => candidate.id === item.materializedAssetId);
            if (!imageAsset || imageAsset.kind !== "image") throw new Error("生成任务图片输出素材不存在");
            images[item.outputIndex] = {
                dataUrl: imageAsset.data.dataUrl || imageAsset.coverUrl,
                storageKey: imageAsset.data.storageKey,
                width: imageAsset.data.width,
                height: imageAsset.data.height,
                bytes: imageAsset.data.bytes,
                mimeType: imageAsset.data.mimeType,
            };
        }
        result.images = images;
    } else if (asset.kind === "video") {
        result.video = { dataUrl: asset.data.url, ...asset.data };
    } else if (asset.kind === "audio") {
        result.audio = { dataUrl: asset.data.url, ...asset.data };
    } else {
        throw new Error("生成任务输出素材类型不支持画布节点");
    }
    const { node: updatedNode, additionalNodes } = await buildGenerationTaskNodeResults(node, { ...task, resultJson: JSON.stringify(result) }, nodes);
    const stamp = (item: CanvasNodeData) => ({ ...item, metadata: applyGenerationConsumerEffect(item.metadata || {}, effectKey, (metadata) => metadata).value });
    const durableNode = stamp({
        ...updatedNode,
        metadata: {
            ...updatedNode.metadata,
            assetId: updatedNode.metadata?.assetId || (updatedNode.metadata?.storageKey === asset.data.storageKey ? asset.id : undefined),
        },
    });
    // 已交付的图层组只补绑定，不能重建合成图或复活用户删除的图层。
    const children = updatedNode.metadata?.imageLayerGroup && !additionalNodes.length ? nodes.filter((item) => item.metadata?.batchRootId === updatedNode.id) : additionalNodes;
    const durableChildren = children.map((child) => {
        if (!child.metadata?.imageLayer) return stamp(child);
        const childOutput = task.outputs?.find((item) => item.outputIndex === child.metadata?.imageLayer?.outputIndex);
        const childAsset = useAssetStore.getState().assets.find((item) => item.id === childOutput?.materializedAssetId);
        const assetId = childAsset?.kind === "image" && childAsset.data.storageKey === child.metadata.storageKey ? childAsset.id : child.metadata.assetId;
        return stamp({ ...child, metadata: { ...child.metadata, assetId } });
    });
    return {
        nodes: commitCanvasGenerationResult(nodes, node, durableNode, task.id, durableChildren),
        updated: true,
        nodeId: node.id,
        node: durableNode,
        additionalNodes: durableChildren,
    };
}

export function generationTaskOutputsApplied(node: CanvasNodeData, task: GenerationTask, nodes: CanvasNodeData[] = [node]) {
    if (generationTaskMode(task) === "text" && isCommerceNode(node) && node.metadata?.commerceWorkflow?.rawOutput && !node.metadata.commerceWorkflow.pending && node.metadata.taskId === task.id) return true;
    if (batchOutputResultPending(node.metadata)) return false;
    if (generationTaskMode(task) !== "text") {
        const assets = useAssetStore.getState().assets;
        const hasBoundAsset = (item: CanvasNodeData) => Boolean(item.metadata?.assetId && findCanvasNodeAsset(assets, item, task.projectId || "")?.id === item.metadata.assetId);
        if (!hasBoundAsset(node)) return false;
        if (
            node.metadata?.batchChildIds?.some((id) => {
                const child = nodes.find((item) => item.id === id && item.metadata?.batchRootId === node.id);
                return child ? !hasBoundAsset(child) : !node.metadata?.imageLayerGroup;
            })
        )
            return false;
    }
    if (node.metadata?.layerExtraction?.extractionTaskId === task.id && node.metadata.content) return true;
    if (node.metadata?.taskId !== task.id || node.metadata.status !== "success" || !node.metadata.content) return false;
    if (generationTaskMode(task) !== "image") return true;
    const count = parseBackendGenerationResult(task).images?.length || 1;
    return node.metadata.generationOutputCount === count || (count > 1 && (node.metadata.batchChildIds?.length || 0) >= count);
}

export function shouldRecoverCanvasImageOutputs(node: CanvasNodeData) {
    return (
        node.type === CanvasNodeType.Image &&
        node.metadata?.status === "success" &&
        Boolean(node.metadata.taskId) &&
        node.metadata.generationOutputCount === undefined &&
        !node.metadata.isBatchRoot &&
        !node.metadata.batchRootId &&
        /(?:midjourney|(?:^|::)mj-)/i.test(node.metadata.producedModel || node.metadata.model || "")
    );
}

async function buildGenerationTaskNodeResults(node: CanvasNodeData, task: GenerationTask, nodes: CanvasNodeData[]) {
    const taskInput = generationTaskInput(task);
    const images = generationTaskMode(task) === "image" ? parseBackendGenerationResult(task).images || [] : [];
    // 任务入参是首选口径；节点兜底只接受真实多图结果，旧任务或重试丢参时不会把单图误当图层组。
    const layered = Boolean(taskInput?.operation === "layered_generation" || taskInput?.layering?.layerCount || taskInput?.metadata?.layeredGeneration?.enabled || (node.metadata?.layeredGeneration?.enabled && images.length > 1));
    if (taskInput?.metadata?.layerDecomposition || layered) return buildImageLayerTaskResult(node, task, nodes);
    const resultNode = await buildGenerationTaskNodeResult(node, task, nodes);
    if (images.length <= 1) return { node: resultNode, additionalNodes: [] as CanvasNodeData[] };
    const children: CanvasNodeData[] = [];
    for (let index = 0; index < images.length; index += 1) {
        const id = `${node.id}:task:${task.id}:image:${index}`;
        const existing = nodes.find((item) => item.id === id);
        const child = await buildGenerationTaskNodeResult(
            existing ? { ...node, ...existing, id, title: existing.title, position: existing.position, width: existing.width, height: existing.height } : { ...node, id, title: `${node.title} · ${index + 1}`, parentId: undefined },
            task,
            nodes,
            index,
        );
        children.push({
            ...child,
            ...(existing ? { title: existing.title, position: existing.position, ...preserveImageNodeSize(existing, child) } : { position: imageGenerationChildPosition(resultNode.position, resultNode.width, child, index) }),
            metadata: {
                ...child.metadata,
                assetId: task.outputs?.find((output) => output.outputIndex === index)?.materializedAssetId,
                isBatchRoot: undefined,
                batchChildIds: undefined,
                primaryImageId: undefined,
                imageBatchExpanded: undefined,
                batchRootId: node.id,
                versionOfNodeId: undefined,
                versionLabel: undefined,
                versionPrimary: undefined,
                mediaVersions: undefined,
                currentMediaVersionId: undefined,
                agentGenerationContinuation: undefined,
            },
        });
    }
    const primary = children.find((child) => child.id === node.metadata?.primaryImageId) || children[0];
    return {
        node: {
            ...resultNode,
            metadata: {
                ...resultNode.metadata,
                ...imageMetadata({
                    url: primary.metadata!.content!,
                    storageKey: primary.metadata!.storageKey!,
                    width: primary.metadata!.naturalWidth!,
                    height: primary.metadata!.naturalHeight!,
                    bytes: primary.metadata!.bytes || 0,
                    mimeType: primary.metadata!.mimeType || "image/png",
                }),
                assetId: primary.metadata?.assetId,
                isBatchRoot: true,
                batchChildIds: children.map((child) => child.id),
                primaryImageId: primary.id,
                imageBatchExpanded: node.metadata?.imageBatchExpanded ?? false,
                generationOutputCount: images.length,
            },
        },
        additionalNodes: children,
    };
}

export async function buildImageLayerTaskResult(node: CanvasNodeData, task: GenerationTask, nodes: CanvasNodeData[]) {
    const images = parseBackendGenerationResult(task).images || [];
    const taskInput = generationTaskInput(task);
    const layerDescriptions = taskInput?.layering?.layerDescriptions || taskInput?.metadata?.layeredGeneration?.layerDescriptions || node.metadata?.layeredGeneration?.layerDescriptions || [];
    if (node.metadata?.taskId === task.id && node.metadata.content && node.metadata.imageLayerGroup && node.metadata.generationOutputCount === images.length)
        return {
            node: node.metadata.status === "success" ? node : { ...node, metadata: { ...node.metadata, ...completedTaskMetadata(task), status: "success" as const } },
            additionalNodes: [] as CanvasNodeData[],
        };
    const layerImages = [];
    for (const image of images) layerImages.push((await normalizeImageLayerCanvas(image, node.metadata?.layerDecomposition?.canvas)).image);
    const decoded = await decodeAndComposeImageLayers(layerImages);
    const size = fitImageNodeSize(decoded.width, decoded.height);
    const firstPosition = imageGenerationChildPosition(node.position, size.width, size, 0);
    const lastPosition = imageGenerationChildPosition(node.position, size.width, size, images.length - 1);
    const secondPosition = imageGenerationChildPosition(node.position, size.width, size, 1);
    const layoutPosition = findAvailableGenerationGroupPosition(nodes, firstPosition, {
        width: secondPosition.x - firstPosition.x + size.width,
        height: lastPosition.y - firstPosition.y + size.height,
    });
    const children: CanvasNodeData[] = [];
    for (let index = 0; index < images.length; index += 1) {
        const id = `${node.id}:task:${task.id}:layer:${index}`;
        const image = layerImages[index];
        const stored: UploadedImage = image.storageKey
            ? {
                  url: await resolveImageUrl(image.storageKey, image.dataUrl),
                  storageKey: image.storageKey,
                  width: decoded.width,
                  height: decoded.height,
                  bytes: image.bytes || decoded.layers[index].blob.size,
                  mimeType: decoded.layers[index].blob.type || "image/png",
              }
            : await uploadDerivedImageResult(decoded.layers[index].blob);
        const existing = nodes.find((item) => item.id === id);
        const metadata = commitProducedModel(
            {
                ...(existing?.metadata || {}),
                ...imageMetadata(stored),
                assetId: image.storageKey && image.storageKey === images[index].storageKey ? task.outputs?.find((output) => output.outputIndex === index)?.materializedAssetId : undefined,
                batchRootId: node.id,
                imageLayer: { groupId: node.id, outputIndex: index, kind: decoded.layers[index].transparent ? "transparent" : "base" },
                model: node.metadata?.model || task.model,
                producedModel: task.model,
            },
            task.model,
        );
        if (existing) {
            children.push({
                ...existing,
                type: CanvasNodeType.Image,
                ...preserveImageNodeSize(existing, size),
                position: existing.position,
                metadata,
            });
            continue;
        }
        children.push({
            id,
            type: CanvasNodeType.Image,
            title: layerDescriptions[index]?.trim() || (decoded.layers[index].transparent ? `图层 ${index + 1}` : "底图"),
            ...size,
            position: (() => {
                const position = imageGenerationChildPosition(node.position, size.width, size, index);
                return { x: position.x + layoutPosition.x - firstPosition.x, y: position.y + layoutPosition.y - firstPosition.y };
            })(),
            metadata,
        });
    }
    const composite = await uploadDerivedImageResult(decoded.composite);
    const group: NonNullable<CanvasNodeMetadata["imageLayerGroup"]> = {
        width: decoded.width,
        height: decoded.height,
        compositeStatus: "ready",
        layers: decoded.order.map((index) => ({ nodeId: children[index].id, x: 0, y: 0, visible: true })),
    };
    group.compositeSignature = imageLayerCompositeSignature(group, children);
    return {
        node: {
            ...node,
            ...size,
            metadata: applyGeneratedMediaResultMetadata(
                node,
                imageMetadata(composite),
                {
                    ...completedTaskMetadata(task),
                    imageLayerGroup: group,
                    isBatchRoot: true,
                    batchChildIds: group.layers.map((layer) => layer.nodeId),
                    primaryImageId: undefined,
                    imageBatchExpanded: node.metadata?.imageBatchExpanded ?? false,
                    generationOutputCount: images.length,
                },
                task.model,
            ),
        },
        additionalNodes: children,
    };
}

/** 仅合成已验收的层，保留失败项身份；重试新增结果不会覆盖已有排序与可见性。 */
export async function buildExperimentalImageLayerResult(root: CanvasNodeData, nodes: CanvasNodeData[]) {
    const plan = root.metadata?.experimentalLayerPlan;
    if (!plan || !plan.requests.length || plan.requests.length > 8) throw new Error("实验拆层计划无效");
    const candidates = plan.requests.flatMap((request, index) => {
        const node = nodes.find((node) => node.id === request.nodeId);
        return node?.metadata?.content && node.metadata.status === "success" && (!node.metadata.layerExtraction?.phase || node.metadata.layerExtraction.phase === "complete") ? [{ node, index: node.metadata.layerExtraction?.index ?? index }] : [];
    });
    const ready: typeof candidates = [];
    const rejected: CanvasNodeData[] = [];
    for (const item of candidates) {
        try {
            validateImageLayerOutput(await inspectImageLayer({ dataUrl: item.node.metadata!.content!, storageKey: item.node.metadata?.storageKey }));
            ready.push(item);
        } catch (error) {
            rejected.push({
                ...item.node,
                metadata: {
                    ...item.node.metadata,
                    status: "error",
                    errorDetails: error instanceof Error ? error.message : "图层资源验收失败",
                    ...(item.node.metadata?.layerExtraction ? { layerExtraction: { ...item.node.metadata.layerExtraction, rejectedTaskId: item.node.metadata.taskId } } : {}),
                },
            });
        }
    }
    if (!ready.length) throw new Error("没有已验收的图层可生成合成图");
    const previous = root.metadata?.imageLayerGroup;
    const order = previous?.layers.flatMap((layer) => ready.filter((item) => item.node.id === layer.nodeId)) || [];
    for (const item of ready) {
        if (order.some((existing) => existing.node.id === item.node.id)) continue;
        const before = order.findIndex((existing) => existing.index > item.index);
        order.splice(before < 0 ? order.length : before, 0, item);
    }
    const sources = order.map((item) => item.node);
    const decoded = await decodeAndComposeImageLayers(
        sources.map((node) => ({ dataUrl: node.metadata!.content!, storageKey: node.metadata?.storageKey })),
        order.map((item) => item.index),
    );
    const updatedChildren = sources.map((node, index) => ({
        ...node,
        title: node.metadata?.imageLayer ? node.title : imageLayerTargetName(plan.requests.find((request) => request.nodeId === node.id)!.target),
        metadata: { ...node.metadata, batchRootId: root.id, imageLayer: { groupId: root.id, outputIndex: order[index].index, kind: order[index].index === 0 ? ("base" as const) : ("transparent" as const) } },
    }));
    const completed = sources.length;
    const group: NonNullable<CanvasNodeMetadata["imageLayerGroup"]> = {
        width: decoded.width,
        height: decoded.height,
        compositeStatus: "ready",
        layers: decoded.order.map(
            (index) =>
                previous?.layers.find((layer) => layer.nodeId === sources[index].id) || {
                    nodeId: sources[index].id,
                    x: 0,
                    y: 0,
                    visible: !order.some((item) => item.index === 0) || order[index].index === 0 || plan.requests.find((request) => request.nodeId === sources[index].id)?.removeFromBackground !== false,
                },
        ),
        ...(completed < plan.requests.length ? { incomplete: { completed, total: plan.requests.length, failed: plan.requests.length - completed, missingBackground: !order.some((item) => item.index === 0) } } : {}),
    };
    const composite = await uploadDerivedImageResult(previous || group.layers.some((layer) => !layer.visible) ? await composeCanvasImageLayerGroup(group, updatedChildren) : decoded.composite);
    group.compositeSignature = imageLayerCompositeSignature(group, updatedChildren);
    return {
        node: {
            ...root,
            ...preserveImageNodeSize(root, fitImageNodeSize(decoded.width, decoded.height)),
            metadata: applyGeneratedMediaResultMetadata(root, imageMetadata(composite), {
                imageLayerGroup: group,
                isBatchRoot: true,
                batchChildIds: plan.requests.map((request) => request.nodeId),
                imageBatchExpanded: root.metadata?.imageBatchExpanded ?? false,
                primaryImageId: undefined,
                experimentalLayerPlan: {
                    ...plan,
                    composedSignature: experimentalLayerSignature(
                        root,
                        nodes.map((node) => rejected.find((item) => item.id === node.id) || node),
                    ),
                    errorSignature: undefined,
                },
                status: "success",
                errorDetails: undefined,
                batchFailedCount: plan.requests.length - completed,
                generationOutputCount: sources.length,
            }),
        },
        additionalNodes: [...updatedChildren, ...rejected],
    };
}

export async function syncGenerationTaskToCanvasStore(task: GenerationTask) {
    if (task.status !== "succeeded" || !task.projectId) return false;
    // 短剧任务使用业务项目 ID，不能拿它请求同名的画布项目。
    const domainProjectId = task.clientContext?.domainProjectId || generationTaskInput(task)?.metadata?.domainProjectId;
    if (domainProjectId === task.projectId || !generationTaskNodeId(task)) return false;
    return runGenerationConsumer(undefined, async (signal) => {
        const { loadCanvasProjectForEditing } = await import("@/services/user-data-sync");
        const project = await loadCanvasProjectForEditing(task.projectId!);
        if (signal.aborted) throw new DOMException("The operation was aborted", "AbortError");
        if (!project) return false;
        const node = findGenerationTaskNode(project.nodes, task);
        if (!node) return false;
        if (generationTaskOutputsApplied(node, task, project.nodes)) return false;
        if (generationTaskMode(task) !== "text") {
            const { consumeGenerationTaskNode } = await import("@/services/project-asset-sync");
            const { applyCanvasGenerationTaskNodeEffect } = await import("@/services/canvas-generation-consumer");
            const { attachNodeEffectKey } = await import("@/services/generation-task-materializer");
            const nodesRef = {
                get current() {
                    return useCanvasStore.getState().projects.find((item) => item.id === project.id)?.nodes || [];
                },
            };
            const apply = async ({ task: materialized, output, effectKey, signal }: { task: GenerationTask; output: GenerationTaskOutput; effectKey: string; signal?: AbortSignal }) => {
                await applyCanvasGenerationTaskNodeEffect({
                    projectId: project.id,
                    nodeId: node.id,
                    task: materialized,
                    output,
                    effectKey,
                    signal,
                    nodesRef,
                    setNodes: (update) => useCanvasStore.getState().updateProject(project.id, { nodes: typeof update === "function" ? update(nodesRef.current) : update }),
                });
            };
            const materialized = await consumeGenerationTaskNode(task, node.id, 0, apply, { signal, managed: true });
            const current = nodesRef.current.find((item) => item.id === node.id);
            if (current && !generationTaskOutputsApplied(current, materialized, nodesRef.current)) {
                const output = materialized.outputs?.find((item) => item.outputIndex === 0);
                if (!output) throw new Error("生成任务没有可恢复的输出");
                await apply({ task: materialized, output, effectKey: attachNodeEffectKey(task.id, node.id, 0), signal });
            }
            return true;
        }
        const { node: updatedNode, additionalNodes } = await buildGenerationTaskNodeResults(node, task, project.nodes);
        if (signal.aborted) throw new DOMException("The operation was aborted", "AbortError");
        const latest = useCanvasStore.getState().projects.find((item) => item.id === project.id);
        if (!latest?.nodes.some((item) => item.id === node.id)) return false;
        useCanvasStore.getState().updateProject(project.id, { nodes: commitCanvasGenerationResult(latest.nodes, node, updatedNode, task.id, additionalNodes) });
        return true;
    });
}

function findGenerationTaskNode(nodes: CanvasNodeData[], task: GenerationTask, targetNodeId?: string) {
    const nodeId = targetNodeId || generationTaskNodeId(task);
    return nodeId ? nodes.find((node) => node.id === nodeId) : nodes.find((node) => node.metadata?.taskId === task.id);
}

function completedTaskMetadata(task: GenerationTask): CanvasNodeMetadata {
    return {
        taskId: task.id,
        taskStatus: task.status,
        taskProgress: typeof task.progress === "number" && Number.isFinite(task.progress) ? Math.max(0, Math.min(100, Math.round(task.progress))) : 100,
        taskStage: task.stage,
        taskMediaStage: task.mediaStage,
        taskCanRecoverMedia: task.canRecoverMedia,
        taskStartedAt: task.startedAt,
        taskCompletedAt: task.completedAt,
        taskDurationMs: task.startedAt && task.completedAt ? Math.max(0, Date.parse(task.completedAt) - Date.parse(task.startedAt)) : undefined,
        taskCreatedAt: task.createdAt || task.created_at,
        taskUpdatedAt: task.updatedAt || task.updated_at,
        errorDetails: undefined,
        resourceReloadAvailable: undefined,
        generationErrorCode: undefined,
        failedPromptFingerprint: undefined,
    };
}
