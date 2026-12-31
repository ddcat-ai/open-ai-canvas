import { translate } from "@/i18n";
import { isCanvasNodeGenerating } from "@/lib/canvas/canvas-node-task-state";
import { useCallback, useRef, type Dispatch, type SetStateAction } from "react";
import { App } from "antd";

import { buildNodeGenerationContext, hydrateNodeGenerationContext } from "@/components/canvas/canvas-node-generation";
import type { CanvasNodeGenerationMode } from "@/components/canvas/canvas-node-prompt-panel";
import { buildGenerationConfig, buildVideoDraftUpgradeConfig, isGenerationCanceled } from "@/lib/canvas/canvas-project-generation";
import { canvasReferenceImageDimensions } from "@/lib/canvas/canvas-reference-image-size";
import { canvasGenerationPromptMetadata, canvasGenerationRequestFingerprint, runCanvasGenerationSubmissionOnce } from "@/lib/canvas/canvas-generation-submission";
import { canvasVideoOperation } from "@/lib/canvas/canvas-video-reference-mode";
import { isGenerationTaskCapacityError } from "@/lib/canvas/canvas-generation-batch";
import { canvasGenerationInputPrompt } from "@/lib/canvas/canvas-generation-input-prompt";
import { resolveCanvasBatchInputContext } from "@/lib/canvas/canvas-batch-input-snapshot";
import { buildTextRewritePrompt } from "@/lib/prompts";
import { clearTextBatchMarkers } from "@/lib/canvas/canvas-text-generation";
import { resolveCanvasStyleExecution } from "@/lib/canvas/canvas-style-execution";
import { generationErrorMessage, generationFailureMetadata } from "@/lib/generation-error";
import { modelCapabilityConfigFor } from "@/lib/model-capabilities";
import { modelCompatibilityError, modelGroupReferenceLimits, modelPromptLengthError, modelRequestOptions, type ModelRequirements } from "@/lib/model-selection";
import { navigateToSettings } from "@/lib/settings-navigation";
import { resetGenerationTaskMetadata } from "@/lib/canvas/canvas-task-state";
import type { Skill } from "@/services/api/skills";
import { skillRuntime } from "@/services/skill-runtime";
import { loadPromptMentionedAssets } from "@/services/user-data-sync";
import type { GenerationTask } from "@/services/api/task-center";
import { useConfigStore, useEffectiveConfig } from "@/stores/use-config-store";
import type { Asset } from "@/stores/use-asset-store";
import { CanvasNodeType, type CanvasBatchInputSnapshot, type CanvasConnection, type CanvasNodeData, type CanvasNodeMetadata } from "@/types/canvas";
import { workspaceTeamId } from "@/lib/workspace-routes";

import { executeImageGeneration } from "./canvas-image-generation-executor";
import { executeAudioGeneration, executeVideoDraftUpgrade, executeVideoGeneration } from "./canvas-media-generation-executors";
import { executeTextGeneration } from "./canvas-text-generation-executor";

type UseCanvasGenerationExecutorOptions = {
    projectId: string;
    domainProjectId?: string;
    addedSkills: Skill[];
    assets: Asset[];
    nodesRef: { current: CanvasNodeData[] };
    connectionsRef: { current: CanvasConnection[] };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setConnections: Dispatch<SetStateAction<CanvasConnection[]>>;
    setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>;
    setSelectedConnectionId: Dispatch<SetStateAction<string | null>>;
    setDialogNodeId: Dispatch<SetStateAction<string | null>>;
    setRunningNodeId: Dispatch<SetStateAction<string | null>>;
    startGenerationRequest: (targetNodeId: string, originNodeId: string, runningId?: string, controller?: AbortController) => AbortController;
    finishGenerationRequest: (targetNodeId: string, controller: AbortController) => void;
    bindGenerationTask: (targetNodeId: string, task: GenerationTask) => void;
    applyGenerationTaskResult: (targetNodeId: string, task: GenerationTask) => Promise<void>;
};

const NODE_STATUS_IDLE = "idle" as const;
const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_ERROR = "error" as const;

export type CanvasNodeGenerationOptions = {
    controller?: AbortController;
    waitForTaskCapacity?: boolean;
    context?: { conversationId?: string; messageId?: string };
    retryContext?: { retryOf: string; attemptGroupId: string; clientOperationId: string };
    onTaskUpdate?: (task: GenerationTask) => void;
    skipDuplicateConfirmation?: boolean;
    videoDraftFinalResolution?: string;
    inputSnapshot?: CanvasBatchInputSnapshot;
};

export function useCanvasGenerationExecutor({
    projectId,
    domainProjectId,
    addedSkills,
    assets,
    nodesRef,
    connectionsRef,
    setNodes,
    setConnections,
    setSelectedNodeIds,
    setSelectedConnectionId,
    setDialogNodeId,
    setRunningNodeId,
    startGenerationRequest,
    finishGenerationRequest,
    bindGenerationTask,
    applyGenerationTaskResult,
}: UseCanvasGenerationExecutorOptions) {
    const { message, modal } = App.useApp();
    const effectiveConfig = useEffectiveConfig();
    const isAiConfigReady = useConfigStore((state) => state.isAiConfigReady);
    const submissionLocksRef = useRef(new Map<string, Promise<unknown>>());
    const confirmDuplicateSubmission = useCallback(
        () =>
            new Promise<boolean>((resolve) => {
                modal.confirm({
                    title: translate("canvasPage.generation.duplicateTitle"),
                    content: translate("canvasPage.generation.duplicateContent"),
                    okText: translate("canvasPage.generation.duplicateOk"),
                    cancelText: translate("common.cancel"),
                    centered: true,
                    onOk: () => resolve(true),
                    onCancel: () => resolve(false),
                });
            }),
        [modal],
    );

    return useCallback(
        (nodeId: string, mode: CanvasNodeGenerationMode, prompt: string, options?: CanvasNodeGenerationOptions) =>
            runCanvasGenerationSubmissionOnce(
                submissionLocksRef.current,
                nodeId,
                async () => {
                    if (workspaceTeamId && mode !== "text") {
                        message.info("团队空间当前仅支持文本生成，图片和视频模型暂不可用");
                        return;
                    }
                    const sourceNode = nodesRef.current.find((node) => node.id === nodeId);
                    if (isCanvasNodeGenerating(sourceNode)) {
                        message.info(translate("canvasPage.generation.stillRunning"));
                        return;
                    }
                    if (sourceNode?.type === CanvasNodeType.Video && sourceNode.metadata?.videoEditOperation === "concat") {
                        message.info(translate("canvasPage.generation.mergedNodeNoRegenerate"));
                        return;
                    }
                    // 与提示词面板同一来源：第一张上游参考图决定未选尺寸时的默认比例。
                    const referenceImageSize = mode === "image" ? canvasReferenceImageDimensions(nodeId, nodesRef.current, connectionsRef.current) : undefined;
                    let generationConfig = mode === "video" && options?.videoDraftFinalResolution ? buildVideoDraftUpgradeConfig(effectiveConfig, sourceNode) : buildGenerationConfig(effectiveConfig, sourceNode, mode, undefined, false, referenceImageSize);
                    const hasLiveBatchChildren =
                        sourceNode?.type === CanvasNodeType.Image && (sourceNode.metadata?.batchChildIds || []).some((childId) => nodesRef.current.some((node) => node.id === childId && node.metadata?.batchRootId === sourceNode.id));
                    const hasStaleImageBatchState =
                        mode === "image" && sourceNode?.type === CanvasNodeType.Image && !sourceNode.metadata?.content && Boolean(sourceNode.metadata?.isBatchRoot || sourceNode.metadata?.batchChildIds?.length) && !hasLiveBatchChildren;
                    if (hasStaleImageBatchState) {
                        setNodes((current) =>
                            current.map((node) => {
                                if (node.id !== sourceNode.id) return node;
                                const metadata = { ...node.metadata };
                                delete metadata.isBatchRoot;
                                delete metadata.batchChildIds;
                                delete metadata.primaryImageId;
                                delete metadata.imageBatchExpanded;
                                delete metadata.batchUsesReferenceImages;
                                return { ...node, metadata };
                            }),
                        );
                    }
                    if (!isAiConfigReady(generationConfig, generationConfig.model)) {
                        navigateToSettings({ continueCreation: true });
                        return;
                    }
                    if (mode === "video" && options?.videoDraftFinalResolution) {
                        const draftTaskId = sourceNode?.metadata?.videoDraftSourceTaskId?.trim();
                        if (sourceNode?.metadata?.videoDraftStage !== "draft_ready" || !draftTaskId || sourceNode.metadata.locked) {
                            message.warning("当前样片无法生成成片");
                            return;
                        }
                        const controller = startGenerationRequest(nodeId, nodeId, nodeId, options?.controller);
                        setRunningNodeId(nodeId);
                        try {
                            await executeVideoDraftUpgrade(
                                { nodeId, generationConfig, sourceNode, controller, projectId, taskContext: options?.context, setNodes, bindGenerationTask, applyGenerationTaskResult, showError: (content) => message.error(content) },
                                draftTaskId,
                                options.videoDraftFinalResolution,
                            );
                        } catch (error) {
                            if (!isGenerationCanceled(error)) message.error(generationErrorMessage(error));
                        } finally {
                            finishGenerationRequest(nodeId, controller);
                            setRunningNodeId(null);
                        }
                        return;
                    }

                    const sourceTextContent = sourceNode?.type === CanvasNodeType.Text ? sourceNode.metadata?.content?.trim() || "" : "";
                    const editingTextNode = mode === "text" && Boolean(sourceTextContent);
                    const markSourceStatus = !sourceNode?.metadata?.content && !editingTextNode;
                    const generationPrompt = options?.inputSnapshot?.context.prompt ?? canvasGenerationInputPrompt(sourceNode, mode, prompt);
                    const isPreparingEmptyImage = mode === "image" && sourceNode?.type === CanvasNodeType.Image && !sourceNode.metadata?.content;
                    const preparationController = startGenerationRequest(nodeId, nodeId, nodeId, options?.controller);
                    setRunningNodeId(nodeId);

                    const resetUnsubmittedNode = (status: CanvasNodeMetadata["status"] = NODE_STATUS_IDLE, patch?: Partial<CanvasNodeMetadata>, nodeIds = [nodeId]) => {
                        setNodes((current) =>
                            current.map((node) => {
                                if (!nodeIds.includes(node.id) || node.metadata?.status !== NODE_STATUS_LOADING || node.metadata?.taskId) return node;
                                return { ...node, metadata: { ...resetGenerationTaskMetadata(node.metadata, status), ...patch } };
                            }),
                        );
                    };

                    let rawGenerationContext: Awaited<ReturnType<typeof hydrateNodeGenerationContext>>;
                    // AutoDL/其他声明式视频协议需要结构化参考素材；只有普通
                    // 模型视频接口才把提示词视为纯文本输入。
                    const usesWorkflowProvider = Boolean(mode !== "text" && generationConfig.taskWorkflowProvider && generationConfig.taskWorkflowProvider !== "model");
                    // 普通视频协议只保留输入框文本（显式 @文本 引用仍会展开为真实内容）；声明式工作流还要保留连接媒体。
                    const promptOnly = mode === "video" && !usesWorkflowProvider;
                    try {
                        const contextPrompt = editingTextNode ? buildTextRewritePrompt(sourceTextContent, prompt) : generationPrompt;
                        // 批量快照已在入队时解析过引用；其余路径先补齐提示词引用的素材，再用最新列表解析。
                        const contextAssets = options?.inputSnapshot ? assets : await loadPromptMentionedAssets(contextPrompt);
                        const baseContext = resolveCanvasBatchInputContext(options?.inputSnapshot, () => buildNodeGenerationContext(nodeId, nodesRef.current, connectionsRef.current, contextPrompt, contextAssets, promptOnly));
                        const requirements = generationModelRequirements(mode, baseContext, sourceNode, generationConfig, true);
                        generationConfig = buildGenerationConfig(effectiveConfig, sourceNode, mode, requirements, false, referenceImageSize);
                        const compatibilityError = usesWorkflowProvider ? "" : modelCompatibilityError(generationConfig, generationConfig.model, requirements);
                        if (compatibilityError) throw new Error(translate("canvasPage.generation.modelIncompatible", { error: compatibilityError }));
                        const referenceLimits = usesWorkflowProvider ? undefined : modelGroupReferenceLimits(effectiveConfig, generationConfig.model, mode, requirements);
                        rawGenerationContext = await hydrateNodeGenerationContext(baseContext, projectId, domainProjectId, mode, mode === "video" && Boolean(referenceLimits?.maxAudios), !promptOnly, referenceLimits, false);
                        const hydratedRequirements = generationModelRequirements(mode, rawGenerationContext, sourceNode, generationConfig);
                        generationConfig = buildGenerationConfig(effectiveConfig, sourceNode, mode, hydratedRequirements, false, referenceImageSize);
                        const hydratedCompatibilityError = usesWorkflowProvider ? "" : modelCompatibilityError(generationConfig, generationConfig.model, hydratedRequirements);
                        if (hydratedCompatibilityError) throw new Error(translate("canvasPage.generation.modelIncompatible", { error: hydratedCompatibilityError }));
                    } catch (error) {
                        const errorDetails = generationErrorMessage(error);
                        message.error(errorDetails);
                        resetUnsubmittedNode(NODE_STATUS_ERROR, generationFailureMetadata(error, prompt));
                        finishGenerationRequest(nodeId, preparationController);
                        setRunningNodeId(null);
                        return;
                    }

                    let skillExecution: Awaited<ReturnType<typeof skillRuntime.prepare<"canvas">>>;
                    try {
                        skillExecution = await skillRuntime.prepare({ profile: "canvas", prompt: rawGenerationContext.prompt, skills: addedSkills });
                    } catch (error) {
                        message.error(error instanceof Error ? error.message : translate("canvasPage.generation.skillContextFailed"));
                        resetUnsubmittedNode(NODE_STATUS_ERROR, generationFailureMetadata(error, prompt));
                        finishGenerationRequest(nodeId, preparationController);
                        setRunningNodeId(null);
                        return;
                    }
                    let effectivePrompt = skillExecution.prompt.trim();
                    let styleMetadata = {};
                    if (mode === "image") {
                        try {
                            const styleRuntime = resolveCanvasStyleExecution(nodesRef.current, sourceNode, effectivePrompt, generationConfig, mode);
                            if (styleRuntime) {
                                effectivePrompt = styleRuntime.prompt;
                                styleMetadata = { styleProfileJson: styleRuntime.profileJson, styleExecutionPlan: styleRuntime.plan };
                            }
                        } catch (error) {
                            const errorDetails = generationErrorMessage(error);
                            message.error(errorDetails);
                            resetUnsubmittedNode(NODE_STATUS_ERROR, generationFailureMetadata(error, prompt));
                            finishGenerationRequest(nodeId, preparationController);
                            setRunningNodeId(null);
                            return;
                        }
                    }
                    const promptLengthError = mode === "video" ? modelPromptLengthError(generationConfig, generationConfig.model, mode, effectivePrompt) : "";
                    if (promptLengthError) {
                        message.error(promptLengthError);
                        resetUnsubmittedNode(NODE_STATUS_ERROR, generationFailureMetadata(new Error(promptLengthError), prompt));
                        finishGenerationRequest(nodeId, preparationController);
                        setRunningNodeId(null);
                        return;
                    }
                    const generationContext = { ...rawGenerationContext, prompt: effectivePrompt };
                    // 图生视频模型（references.minImages > 0）没有连线参考图时提前拦截：
                    // 否则任务进入队列后才被上游拒绝，积分冻结再退回，用户只看到笼统报错。
                    if (mode === "video") {
                        const minReferenceImages = modelCapabilityConfigFor(generationConfig, generationConfig.model).video?.references.minImages ?? 0;
                        const referenceImageCount = generationContext.referenceImages?.length ?? 0;
                        if (referenceImageCount < minReferenceImages) {
                            message.error(translate("canvasPage.generation.videoRequiresReferenceImages", { count: minReferenceImages }));
                            resetUnsubmittedNode(NODE_STATUS_ERROR, generationFailureMetadata(new Error("缺少视频参考图片"), prompt));
                            finishGenerationRequest(nodeId, preparationController);
                            setRunningNodeId(null);
                            return;
                        }
                    }
                    if (mode === "audio" && generationContext.characterReferences.length) {
                        if (generationContext.characterReferences.length !== 1) {
                            message.error(translate("canvasPage.generation.voiceOneCharacter"));
                            resetUnsubmittedNode(NODE_STATUS_ERROR, generationFailureMetadata(new Error("音频生成需要一个角色参考"), prompt));
                            finishGenerationRequest(nodeId, preparationController);
                            setRunningNodeId(null);
                            return;
                        }
                        const voice = generationContext.resolvedCharacterVoices[0];
                        if (!voice) {
                            message.error(translate("canvasPage.generation.voiceNotBound"));
                            resetUnsubmittedNode(NODE_STATUS_ERROR, generationFailureMetadata(new Error("角色未绑定音色"), prompt));
                            finishGenerationRequest(nodeId, preparationController);
                            setRunningNodeId(null);
                            return;
                        }
                        generationConfig = { ...generationConfig, audioVoice: voice.voiceKey, audioInstructions: [voice.instructions, generationConfig.audioInstructions].filter(Boolean).join("；") };
                    }
                    if (!effectivePrompt && (mode === "text" || mode === "audio")) {
                        resetUnsubmittedNode();
                        finishGenerationRequest(nodeId, preparationController);
                        setRunningNodeId(null);
                        return;
                    }

                    const requestFingerprint = canvasGenerationRequestFingerprint({
                        nodeId,
                        mode,
                        prompt: effectivePrompt,
                        model: generationConfig.model,
                        options: { ...modelRequestOptions(generationConfig, mode), ...(generationConfig.videoDraftMode ? { draft: true } : {}) },
                        workflow:
                            generationConfig.taskWorkflowProvider && generationConfig.taskWorkflowProvider !== "model"
                                ? {
                                      provider: generationConfig.taskWorkflowProvider,
                                      workflowId: generationConfig.runningHub.workflowId,
                                      workflowKind: generationConfig.runningHub.selectedKind,
                                      parameters: sourceNode?.metadata?.workflowParameters,
                                  }
                                : undefined,
                        operation: mode === "video" ? canvasVideoOperation(sourceNode, { ...generationContext, characterCount: generationContext.characterReferences.length }) : undefined,
                        videoStartFrameNodeId: mode === "video" ? sourceNode?.metadata?.videoStartFrameNodeId : undefined,
                        videoEndFrameNodeId: mode === "video" ? sourceNode?.metadata?.videoEndFrameNodeId : undefined,
                        audioInstructions: generationConfig.audioInstructions,
                        audioEmotionControlMethod: generationConfig.audioEmotionControlMethod,
                        audioEmotionRandom: generationConfig.audioEmotionRandom,
                        audioEmotionHappy: generationConfig.audioEmotionHappy,
                        audioEmotionAngry: generationConfig.audioEmotionAngry,
                        audioEmotionSad: generationConfig.audioEmotionSad,
                        audioEmotionAfraid: generationConfig.audioEmotionAfraid,
                        audioEmotionDisgusted: generationConfig.audioEmotionDisgusted,
                        audioEmotionMelancholic: generationConfig.audioEmotionMelancholic,
                        audioEmotionSurprised: generationConfig.audioEmotionSurprised,
                        audioEmotionCalm: generationConfig.audioEmotionCalm,
                        promptTemplateOperation: sourceNode?.metadata?.promptTemplateOperation,
                        promptTemplateVariables: sourceNode?.metadata?.promptTemplateVariables,
                        context: generationContext,
                    });
                    const duplicateConfirmationRequired = !generationConfig.videoDraftMode && !options?.skipDuplicateConfirmation && !options?.retryContext && sourceNode?.metadata?.lastGenerationRequestFingerprint === requestFingerprint;
                    if (duplicateConfirmationRequired && !(await confirmDuplicateSubmission())) {
                        resetUnsubmittedNode();
                        finishGenerationRequest(nodeId, preparationController);
                        setRunningNodeId(null);
                        return;
                    }

                    const controller = preparationController;
                    if (controller.signal.aborted) {
                        resetUnsubmittedNode();
                        finishGenerationRequest(nodeId, controller);
                        setRunningNodeId(null);
                        return;
                    }
                    if (isPreparingEmptyImage) {
                        setNodes((current) =>
                            current.map((node) =>
                                node.id === nodeId
                                    ? {
                                          ...node,
                                          metadata: {
                                              ...node.metadata,
                                              prompt,
                                              composerContent: prompt,
                                              status: NODE_STATUS_LOADING,
                                              taskStage: "正在准备生成任务",
                                              taskProgress: 0,
                                              taskCreatedAt: new Date().toISOString(),
                                              errorDetails: undefined,
                                              generationErrorCode: undefined,
                                              resourceReloadAvailable: undefined,
                                              failedPromptFingerprint: undefined,
                                          },
                                      }
                                    : node,
                            ),
                        );
                    }

                    // 已有内容节点只是本次生成的来源；任务状态归新目标所有，不能覆盖已成功结果。
                    const statusPrompt = sourceNode?.type === CanvasNodeType.Config ? effectivePrompt : prompt;
                    if (markSourceStatus)
                        setNodes((current) =>
                            current.map((node) =>
                                node.id === nodeId
                                    ? {
                                          ...node,
                                          metadata: {
                                              ...node.metadata,
                                              ...canvasGenerationPromptMetadata(prompt, statusPrompt),
                                              status: NODE_STATUS_LOADING,
                                              errorDetails: undefined,
                                              generationErrorCode: undefined,
                                              resourceReloadAvailable: undefined,
                                              failedPromptFingerprint: undefined,
                                          },
                                      }
                                    : node,
                            ),
                        );

                    let pendingNodeIds: string[] = [];
                    const execution = {
                        projectId,
                        nodeId,
                        sourceNode,
                        canvasNodes: nodesRef.current,
                        canvasConnections: connectionsRef.current,
                        prompt,
                        effectivePrompt,
                        generationConfig,
                        generationContext,
                        controller,
                        editingTextNode,
                        styleMetadata,
                        skillMetadata: skillExecution.metadata,
                        taskContext: options?.context,
                        retryContext: options?.retryContext,
                        setNodes,
                        setConnections,
                        setSelectedNodeIds,
                        setSelectedConnectionId,
                        setDialogNodeId,
                        startGenerationRequest,
                        finishGenerationRequest,
                        bindGenerationTask: (targetNodeId: string, task: GenerationTask) => {
                            bindGenerationTask(targetNodeId, task);
                            setNodes((current) => {
                                const source = current.find((node) => node.id === nodeId);
                                if (!source || source.metadata?.lastGenerationRequestFingerprint === requestFingerprint) return current;
                                return current.map((node) => (node.id === nodeId ? { ...node, metadata: { ...node.metadata, lastGenerationRequestFingerprint: requestFingerprint } } : node));
                            });
                            options?.onTaskUpdate?.(task);
                        },
                        applyGenerationTaskResult,
                        showError: (content: string) => message.error(content),
                        registerPendingNodeIds: (nodeIds: string[]) => {
                            pendingNodeIds = nodeIds;
                        },
                    };

                    try {
                        if (mode === "image") await executeImageGeneration(execution);
                        else if (mode === "video") await executeVideoGeneration(execution);
                        else if (mode === "audio") await executeAudioGeneration(execution);
                        else await executeTextGeneration(execution);
                        resetUnsubmittedNode();
                    } catch (error) {
                        if (isGenerationCanceled(error)) {
                            resetUnsubmittedNode(NODE_STATUS_IDLE, undefined, [nodeId, ...pendingNodeIds]);
                            return;
                        }
                        const failure = generationFailureMetadata(error, prompt);
                        if (options?.waitForTaskCapacity && isGenerationTaskCapacityError(error)) {
                            setNodes((current) =>
                                clearTextBatchMarkers(current.map((node) => {
                                    if (node.id !== nodeId && !pendingNodeIds.includes(node.id)) return node;
                                    const metadata = { ...(node.metadata || {}), status: NODE_STATUS_IDLE, errorDetails: undefined };
                                    delete metadata.taskId;
                                    delete metadata.taskStatus;
                                    delete metadata.taskProgress;
                                    delete metadata.taskStage;
                                    delete metadata.taskCreatedAt;
                                    delete metadata.taskUpdatedAt;
                                    delete metadata.taskStartedAt;
                                    delete metadata.taskCompletedAt;
                                    delete metadata.taskDurationMs;
                                    return { ...node, metadata };
                                }), nodeId),
                            );
                            return;
                        }
                        message.error(failure.errorDetails);
                        setNodes((current) =>
                            clearTextBatchMarkers(current.map((node) => (node.id === nodeId || pendingNodeIds.includes(node.id) ? (node.id === nodeId && !markSourceStatus ? node : { ...node, metadata: { ...node.metadata, status: NODE_STATUS_ERROR, ...failure } }) : node)), nodeId),
                        );
                    } finally {
                        finishGenerationRequest(nodeId, controller);
                        setRunningNodeId(null);
                    }
                },
                () => message.info({ key: `canvas-generation-submission-${nodeId}`, content: translate("canvasPage.generation.submissionInProgress") }),
            ),
        [
            addedSkills,
            applyGenerationTaskResult,
            bindGenerationTask,
            confirmDuplicateSubmission,
            domainProjectId,
            effectiveConfig,
            finishGenerationRequest,
            isAiConfigReady,
            message,
            nodesRef,
            connectionsRef,
            projectId,
            setConnections,
            setDialogNodeId,
            setNodes,
            setRunningNodeId,
            setSelectedConnectionId,
            setSelectedNodeIds,
            startGenerationRequest,
        ],
    );
}

function generationModelRequirements(
    mode: CanvasNodeGenerationMode,
    input: Pick<Awaited<ReturnType<typeof hydrateNodeGenerationContext>>, "textCount" | "imageCount" | "videoCount" | "audioCount" | "characterReferences">,
    sourceNode: CanvasNodeData | undefined,
    config: ReturnType<typeof useEffectiveConfig>,
    includeCharacterMinimum = false,
): ModelRequirements {
    const summary = { textCount: input.textCount, imageCount: input.imageCount, videoCount: input.videoCount, audioCount: input.audioCount, characterCount: includeCharacterMinimum ? input.characterReferences.length : 0 };
    return {
        capability: mode,
        input: summary,
        videoOperation: mode === "video" ? canvasVideoOperation(sourceNode, summary) : undefined,
        videoSeconds: config.videoSeconds,
        options: config.taskWorkflowProvider === "model" ? modelRequestOptions(config, mode) : undefined,
    };
}
