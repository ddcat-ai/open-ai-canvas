import { App, Button } from "antd";
import { Plus, X } from "lucide-react";
import { lazy, Suspense, useCallback, useEffect, useEffectEvent, useMemo, useRef, useState, type ClipboardEvent } from "react";
import { useLocation, useNavigate, useSearchParams } from "react-router";
import type { DirectorTransfer } from "../director/director-draft";
import type { WorkbenchDraft } from "./workbench-route";
import { DirectorImport, directorIssue } from "./director-import";

import { CanvasResourceMentionTextarea, type CanvasResourceMentionTextareaActions } from "@/components/canvas/canvas-resource-mention-textarea";
import { ImageSizePicker } from "@/components/image-size-picker";
import { WorkspacePage } from "@/components/layout/workspace-page";
import { ModelPicker } from "@/components/model-picker";
import { SegmentedControl } from "@/components/ui/base/segmented-control/segmented-control";
import { AntTooltip as Tooltip } from "@/components/ui/base/tooltip/ant-tooltip";
import { AppModal } from "@/components/ui/product/app-modal/app-modal";
import { normalizeCanvasNodeMentionTokens, type CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import { audioUploadTitleFromFileName } from "@/lib/audio-upload-title";
import { createClientUUID } from "@/lib/client-id";
import { imageQualityLabel } from "@/lib/image-quality";
import { loadRasterImage } from "@/lib/image-raster";
import { imageQualityForTier, imageResolutionTiers, imageResolutionUsesQuality, imageSizePresets } from "@/lib/image-size-presets";
import { modelCapabilityConfigFor } from "@/lib/model-capabilities";
import { preserveImageSettings as normalizeImageValue, preserveVideoSettings as normalizeVideoValue, mediaSettingIssues } from "@/lib/media-settings";
import { MediaSettingsNotice } from "@/components/media-settings-notice";
import { modelQuoteRequest, requestCreditCost } from "@/lib/model-pricing";
import { modelCompatibilityError } from "@/lib/model-selection";
import { assertCurrentUserSession, captureUserSession } from "@/lib/user-scope";
import { creationVideoConfig } from "@/pages/create/creation-generation-config";
import { resolveBrowserMediaDownloadHref, startBrowserDownload } from "@/services/browser-download";
import { prepareBackendGenerationTask } from "@/services/api/generation-task";
import { quoteModel } from "@/services/api/logical-models";
import { resourceFileUrl, resourceStorageKey, uploadResourceFile, type RemoteResource } from "@/services/api/resources";
import { cancelGenerationTask, createGenerationTask, queryGenerationTask, retryGenerationTask, type GenerationTask } from "@/services/api/task-center";
import {
    capabilitySupportedModes,
    createWorkbenchTask,
    deleteWorkbenchHistory,
    listWorkbenchTasks,
    listWorkbenchTools,
    resolveWorkbenchResourceURL,
    type WorkbenchKind,
    type WorkbenchPromptPreset,
    type WorkbenchReferenceSlot,
    type WorkbenchTool,
} from "@/services/api/workbench";
import { localSavedRemotePendingMessage, saveRemoteAssetsNow } from "@/services/user-data-sync";
import { flushAssetStorePersistence, useAssetStore, type NewAsset } from "@/stores/use-asset-store";
import { useCreationPreferencesStore } from "@/stores/use-creation-preferences-store";
import { logicalModelIDForConfig, modelDisplayName, modelOptionName, resolveModelChannel, resolveModelRequestConfig, selectableModelsByCapability, useConfigStore, useEffectiveConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

import { ExpandedPromptModal, SavedPromptsModal, WorkbenchAiAssistModal } from "./workbench-ai-assist";
import {
    aspectRatioOf,
    groupWorkbenchTasks,
    isActiveWorkbenchTask,
    planWorkbenchBatch,
    workbenchBatchLimit,
    workbenchDownloadName,
    workbenchParameterSummary,
    workbenchTaskOutputs,
    workbenchTaskSnapshot,
    type WorkbenchOutput,
    type WorkbenchTaskGroup,
} from "./workbench-batches";
import { ChoiceChips, ComposerCard, ComposerFooter, ComposerParamBar, CountStepper, SwitchRow, VideoDurationSlider, videoRatioOptions, referenceSources, type WorkbenchReference } from "./workbench-composer";
import { type GalleryActions, type GalleryBatch, type GalleryFilter, type GalleryTile } from "./workbench-gallery";
import { missingWorkbenchInput, reindexWorkbenchPrompt, workbenchFramePair, workbenchMentionIssue, workbenchReferenceLabels, workbenchPromptRequired, workbenchVideoOperation, workbenchVideoTool } from "./workbench-input";
import { isCommerceWorkbenchTool, isModelIdLike, workbenchRatioUsage } from "./workbench-presets";
import { WorkbenchQueue } from "./workbench-queue";
import { SceneLibraryModal } from "./workbench-scene-library";
import { WorkbenchStage, type WorkbenchStageTab } from "./workbench-stage";
import { deleteWorkbenchPrompt, isStarterSlotKey, loadFavoriteBatchKeys, loadQueueCollapsed, loadSavedPrompts, removeFavoriteBatchKey, saveQueueCollapsed, saveWorkbenchPrompt, toggleFavoriteBatchKey, type WorkbenchSavedPrompt } from "./workbench-storage";
import { WorkbenchViewer } from "./workbench-viewer";
import "./workbench.css";
import "./workbench-composer.css";
import "./workbench-stage.css";

export { filterWorkbenchTools } from "./workbench-presets";
export { workbenchTaskSnapshot } from "./workbench-batches";
export type { WorkbenchReference } from "./workbench-composer";

const WorkbenchAssetPicker = lazy(() => import("./workbench-asset-picker").then((module) => ({ default: module.WorkbenchAssetPicker })));

const DirectorStudio = lazy(() => import("../director").then((module) => ({ default: module.DirectorStudio })));
const BATCH_DOWNLOAD_INTERVAL_MS = 400;
const DETAIL_CONCURRENCY = 3;

type MediaKind = WorkbenchReference["kind"];

/** 提交那一刻冻结的请求；“继续提交剩余”使用同一份参数，不受之后编辑影响。 */
type BatchRequest = {
    kind: WorkbenchKind;
    route: "workbench" | "tasks";
    prompt: string;
    model: string;
    logicalModelId?: string;
    channelId?: string;
    toolId?: string;
    presetId?: string;
    parameters: Record<string, unknown>;
    references: Array<WorkbenchReference & { role: "reference" | "first_frame" | "last_frame" }>;
    generationConfig: ReturnType<typeof useEffectiveConfig>;
    videoOperation?: ReturnType<typeof workbenchVideoOperation>;
};

type LocalBatch = {
    id: string;
    createdAt: string;
    prompt: string;
    toolName?: string;
    modelLabel: string;
    parameters: Record<string, unknown>;
    ratio?: number;
    plan: number[];
    states: Array<"pending" | "submitting" | "created" | "failed">;
    receipts: Record<number, GenerationTask>;
    submitting: boolean;
    error?: string;
    request: BatchRequest;
};

function revokeReferencePreview(reference: WorkbenchReference) {
    if (reference.previewUrl.startsWith("blob:")) URL.revokeObjectURL(reference.previewUrl);
}

function errorMessage(error: unknown, fallback: string) {
    return error instanceof Error && error.message ? error.message : fallback;
}

function mediaKindOfFile(file: File): MediaKind | null {
    if (file.type.startsWith("image/")) return "image";
    if (file.type.startsWith("video/")) return "video";
    if (file.type.startsWith("audio/")) return "audio";
    return null;
}

function workbenchUploadAsset(resource: RemoteResource, kind: MediaKind, title: string, fileName: string): NewAsset {
    const url = resourceFileUrl(resource.id);
    const base = { title, tags: [], category: "other", status: "confirmed", source: "工具箱上传", metadata: { source: "workbench-upload", fileName } } satisfies Omit<NewAsset, "kind" | "coverUrl" | "data">;
    const media = { storageKey: resourceStorageKey(resource.id), bytes: resource.size, mimeType: resource.mimeType };
    const { width = 0, height = 0, durationMs } = resource;
    if (kind === "image") return { ...base, kind, coverUrl: url, data: { ...media, dataUrl: url, width, height } };
    if (kind === "video") return { ...base, kind, coverUrl: "", data: { ...media, url, width, height, durationMs } };
    return { ...base, kind, coverUrl: "", data: { ...media, url, durationMs } };
}

function mediaLabel(kind: MediaKind) {
    return kind === "image" ? "图片" : kind === "video" ? "视频" : "音频";
}

function receiptTask(raw: Partial<GenerationTask> & { id: string }, request: BatchRequest, batch: { id: string; index: number; count: number }): GenerationTask {
    const now = new Date().toISOString();
    return {
        type: request.kind === "image" ? "canvas_image" : "canvas_video",
        prompt: request.prompt,
        attempts: 0,
        createdAt: now,
        updatedAt: now,
        ...raw,
        status: raw.status || "queued",
        clientContext: { ...(raw.clientContext || {}), batchId: batch.id, batchIndex: batch.index, batchCount: batch.count },
    } as GenerationTask;
}

function mergeTaskUpdate(previous: GenerationTask | undefined, next: GenerationTask): GenerationTask {
    return previous ? { ...previous, ...next, clientContext: next.clientContext || previous.clientContext } : next;
}

export function WorkbenchPage({ kind, initialDraft, onDraftChange }: { kind: WorkbenchKind; initialDraft?: WorkbenchDraft; onDraftChange?: (draft: WorkbenchDraft) => void }) {
    const { message, modal } = App.useApp();
    const navigate = useNavigate();
    const config = useEffectiveConfig();
    const updateConfig = useConfigStore((state) => state.updateConfig);
    const isAiConfigReady = useConfigStore((state) => state.isAiConfigReady);
    const features = useUserStore((state) => state.features);
    const userId = useUserStore((state) => state.user?.id);
    const creditsEnabled = features.creditsEnabled;
    const activeTaskLimit = useUserStore((state) => state.runtimeLimits.activeTaskLimit);
    const [searchParams, setSearchParams] = useSearchParams();
    const location = useLocation();
    const transfer = (location.state as { director?: DirectorTransfer } | null)?.director;
    const director = kind === "video" && userId && transfer?.userId === userId ? transfer : null;
    const directorOpen = kind === "video" && searchParams.get("director") === "1";
    const [specOpen, setSpecOpen] = useState(false);
    const reviewTransfer = Boolean(director && directorOpen);
    const initialImage = initialDraft?.kind === "image" ? initialDraft : undefined;
    const initialVideo = initialDraft?.kind === "video" ? initialDraft : undefined;
    const [sourceDraft, setSourceDraft] = useState<WorkbenchDraft>();
    const [videoSettingsTouched, setVideoSettingsTouched] = useState(Boolean(initialDraft));
    const showDirector = (review = false) => {
        const params = new URLSearchParams(searchParams);
        params.set("director", "1");
        setSearchParams(params, { replace: true, state: review && director ? { director } : null });
    };
    const closeDirector = (next?: DirectorTransfer, switched = false) => {
        const params = new URLSearchParams(searchParams);
        params.delete("director");
        if (switched || !reviewTransfer) setSourceDraft(next && !switched ? draftState : undefined);
        setMobileTab("compose");
        const pendingDraft = next || director;
        setSearchParams(params, { replace: true, state: pendingDraft ? { director: pendingDraft } : null });
    };
    const dismissDirector = () => {
        setSourceDraft(undefined);
        navigate(location.pathname + location.search, { replace: true, state: null });
    };

    const [tools, setTools] = useState<WorkbenchTool[]>([]);
    const [freeCreation, setFreeCreation] = useState<WorkbenchTool>();
    const [directoryLoading, setDirectoryLoading] = useState(true);
    const [directoryError, setDirectoryError] = useState("");
    const [libraryOpen, setLibraryOpen] = useState(false);
    const [tool, setTool] = useState<WorkbenchTool | null>(null);
    const [preset, setPreset] = useState<WorkbenchPromptPreset | null>(null);
    const [presetPending, setPresetPending] = useState<WorkbenchPromptPreset | null>(null);
    const [prompt, setPrompt] = useState(initialDraft?.prompt || "");
    const [references, setReferencesState] = useState<WorkbenchReference[]>(initialDraft?.references || []);
    const referencesRef = useRef<WorkbenchReference[]>(references);
    const setReferences = useCallback((update: WorkbenchReference[] | ((current: WorkbenchReference[]) => WorkbenchReference[])) => {
        const next = typeof update === "function" ? update(referencesRef.current) : update;
        referencesRef.current = next;
        setReferencesState(next);
    }, []);
    useEffect(() => () => referencesRef.current.forEach(revokeReferencePreview), []);
    const mentionActionsRef = useRef<CanvasResourceMentionTextareaActions | null>(null);
    const [assetPicker, setAssetPicker] = useState<{ slotKey?: string; acceptOverride?: MediaKind[] } | null>(null);

    const preferencesHydrated = useCreationPreferencesStore((state) => state.hydrated);
    const rememberImageSettings = useCreationPreferencesStore((state) => state.rememberImageSettings);
    const updateVideoPreferences = useCreationPreferencesStore((state) => state.rememberVideoSettings);
    const rememberVideoSettings = (settings: Parameters<typeof updateVideoPreferences>[0]) => {
        setVideoSettingsTouched(true);
        updateVideoPreferences(settings);
    };
    const [settingsReady, setSettingsReady] = useState(false);
    const [ratio, setRatio] = useState(initialDraft?.ratio || (kind === "image" ? "1:1" : "16:9"));
    const [quality, setQuality] = useState(initialImage?.quality || "auto");
    const [imageResolution, setImageResolution] = useState(initialImage?.imageResolution || "auto");
    const [count, setCount] = useState(initialImage?.count || 1);
    const [seconds, setSeconds] = useState(initialVideo?.seconds || "6");
    const [videoQuality, setVideoQuality] = useState(initialVideo?.videoQuality || "720");
    const [settingsModel, setSettingsModel] = useState("");
    const draftState = useMemo<WorkbenchDraft>(
        () => (kind === "image" ? { kind, prompt, references, ratio, quality, imageResolution, count } : { kind, prompt, references, seconds, ratio, videoQuality }),
        [kind, prompt, references, seconds, ratio, videoQuality, quality, imageResolution, count],
    );
    const editorVersion = useRef(draftState);
    const draftSnapshot = useRef(draftState);
    useEffect(() => {
        editorVersion.current = draftState;
        if (!onDraftChange || !settingsReady || tool || director || searchParams.has("ref") || searchParams.has("tool")) return;
        const previous = draftSnapshot.current;
        if (previous === draftState) return;
        draftSnapshot.current = draftState;
        if (!previous.prompt && !previous.references.length && !prompt && !references.length) return;
        onDraftChange(draftState);
    }, [onDraftChange, settingsReady, tool, director, searchParams, draftState, prompt, references]);

    const [tasks, setTasks] = useState<GenerationTask[]>([]);
    const [tasksLoading, setTasksLoading] = useState(true);
    const [localBatches, setLocalBatchesState] = useState<LocalBatch[]>([]);
    const localBatchesRef = useRef<LocalBatch[]>([]);
    const setLocalBatches = useCallback((update: (current: LocalBatch[]) => LocalBatch[]) => {
        localBatchesRef.current = update(localBatchesRef.current);
        setLocalBatchesState(localBatchesRef.current);
    }, []);
    const updateLocalBatch = useCallback((id: string, update: (batch: LocalBatch) => LocalBatch) => setLocalBatches((current) => current.map((batch) => (batch.id === id ? update(batch) : batch))), [setLocalBatches]);
    const [details, setDetails] = useState<Record<string, GenerationTask>>({});
    const [detailErrors, setDetailErrors] = useState<ReadonlySet<string>>(() => new Set());
    const detailQueueRef = useRef<Array<{ id: string; version: string }>>([]);
    const detailInflightRef = useRef(new Set<string>());
    const detailFailedRef = useRef(new Map<string, string>());
    const detailActiveRef = useRef(0);
    const [visibleBatchKeys, setVisibleBatchKeys] = useState<ReadonlySet<string>>(() => new Set());
    const [measuredRatios, setMeasuredRatios] = useState<Record<string, number>>({});
    const [busy, setBusy] = useState(false);
    const [busyTaskIds, setBusyTaskIds] = useState<ReadonlySet<string>>(() => new Set());
    const [viewer, setViewer] = useState<{ batchKey: string; outputKey: string } | null>(null);
    const [filter, setFilter] = useState<GalleryFilter>("all");
    const [query, setQuery] = useState("");
    const [mobileTab, setMobileTab] = useState<"compose" | "stage" | "queue">("compose");
    const [stageTab, setStageTab] = useState<WorkbenchStageTab>("preview");
    const [selectedBatchKey, setSelectedBatchKey] = useState<string | null>(null);
    const [selectedOutputKey, setSelectedOutputKey] = useState<string | null>(null);
    const [narrowDesktop, setNarrowDesktop] = useState(false);
    useEffect(() => {
        if (typeof window.matchMedia !== "function") return;
        const media = window.matchMedia("(min-width: 1024px) and (max-width: 1139px)");
        const update = () => setNarrowDesktop(media.matches);
        update();
        media.addEventListener("change", update);
        return () => media.removeEventListener("change", update);
    }, []);
    const [queuePreference, setQueuePreference] = useState(() => loadQueueCollapsed(userId));
    const [favoriteKeys, setFavoriteKeys] = useState<string[]>(() => loadFavoriteBatchKeys(userId, kind));
    const [savedPrompts, setSavedPrompts] = useState<WorkbenchSavedPrompt[]>(() => loadSavedPrompts(userId, kind));
    const [aiAssistOpen, setAiAssistOpen] = useState(false);
    const [savedPromptsOpen, setSavedPromptsOpen] = useState(false);
    const [expandedEditorOpen, setExpandedEditorOpen] = useState(false);
    const [estimateState, setEstimateState] = useState<{ key?: string; credits: number | null; estimated: boolean; tone: "quote" | "local" | "usage" | "loading" | "unavailable" }>({ credits: null, estimated: false, tone: "unavailable" });

    useEffect(() => {
        setFavoriteKeys(loadFavoriteBatchKeys(userId, kind));
        setSavedPrompts(loadSavedPrompts(userId, kind));
        setQueuePreference(loadQueueCollapsed(userId));
        setSelectedBatchKey(null);
        setSelectedOutputKey(null);
        setStageTab("preview");
    }, [kind, userId]);

    const capability = kind;
    const configuredModel = kind === "image" ? config.imageModel || config.model : config.videoModel || config.model;
    // 与创作页同一份可选目录。系统渠道模型通常没有 logicalModelId，不能据此滤成空列表。
    const models = useMemo(() => selectableModelsByCapability(config, capability), [capability, config]);
    const selectedModel = models.includes(configuredModel) ? configuredModel : models[0] || "";
    const profile = useMemo(() => modelCapabilityConfigFor(config, selectedModel), [config, selectedModel]);
    const imageProfile = profile.image;
    const videoProfile = profile.video;
    const videoOperation = kind === "video" ? workbenchVideoOperation(references) : undefined;
    const commerceEntry = kind === "video" && searchParams.get("context") === "commerce";
    const commerce = tool ? isCommerceWorkbenchTool(tool) : commerceEntry;
    const hasReferenceImage = references.some((reference) => reference.kind === "image");
    const maxOutputsPerTask = kind === "image" ? Math.max(1, imageProfile?.maxOutputs || 1) : 1;
    const batchLimit = workbenchBatchLimit(kind, maxOutputsPerTask, activeTaskLimit);
    const requestedCount = Math.min(batchLimit, Math.max(1, Math.floor(count) || 1));
    const plan = useMemo(() => planWorkbenchBatch(kind, requestedCount, maxOutputsPerTask), [kind, maxOutputsPerTask, requestedCount]);
    const promptMaxChars = kind === "image" ? imageProfile?.references.promptMaxChars || 32000 : videoProfile?.references.promptMaxChars || 8000;
    const unslottedLimit = kind === "image" ? imageProfile?.references.maxImages || 0 : (videoProfile?.references.maxImages || 0) + (videoProfile?.references.maxVideos || 0) + (videoProfile?.references.maxAudios || 0);
    const promptRequired = workbenchPromptRequired(tool);
    const missingInput = missingWorkbenchInput(tool, references);
    const kindLabel = kind === "image" ? "图片" : "视频";

    const referenceLabels = useMemo(() => workbenchReferenceLabels(references), [references]);
    const mentionIssue = workbenchMentionIssue(prompt, referenceLabels, kind === "image" ? "描述" : "脚本");
    const labeledReferences = useMemo(() => references.map((item, index) => ({ ...item, name: referenceLabels[index] })), [references, referenceLabels]);
    const promptReferences = useMemo<CanvasResourceReference[]>(
        () =>
            references.map((reference, index) => ({
                id: reference.id,
                nodeId: reference.id,
                kind: reference.kind,
                label: referenceLabels[index],
                title: /^(图片|视频|音频)\d+$/.test(reference.name) ? referenceLabels[index] : reference.name,
                previewUrl: reference.previewUrl,
                ...(reference.resourceId ? { storageKey: resourceStorageKey(reference.resourceId) } : {}),
                active: true,
            })),
        [references, referenceLabels],
    );
    const composerConfig = useMemo(
        () =>
            kind === "video" && selectedModel
                ? creationVideoConfig(config, selectedModel, { ratio, seconds, videoQuality })
                : { ...config, model: selectedModel, imageModel: selectedModel, size: ratio, quality, imageResolution, count: String(plan[0] || 1) },
        [config, imageResolution, kind, plan, quality, ratio, seconds, selectedModel, videoQuality],
    );

    const loadDirectory = useCallback(
        (signal?: AbortSignal) => {
            setDirectoryLoading(true);
            setDirectoryError("");
            listWorkbenchTools(kind, signal, false)
                .then((directory) => {
                    if (signal?.aborted) return;
                    setFreeCreation(directory.freeCreation);
                    setTools(
                        directory.tools
                            .filter((item) => item.kind === kind && item.enabled !== false && (!capabilitySupportedModes(item).length || capabilitySupportedModes(item).includes(kind)))
                            .map(workbenchVideoTool)
                            .sort((a, b) => a.sortOrder - b.sortOrder),
                    );
                })
                .catch((error) => {
                    if (!signal?.aborted) setDirectoryError(errorMessage(error, "场景目录加载失败"));
                })
                .finally(() => {
                    if (!signal?.aborted) setDirectoryLoading(false);
                });
        },
        [kind],
    );
    useEffect(() => {
        const controller = new AbortController();
        loadDirectory(controller.signal);
        return () => controller.abort();
    }, [loadDirectory]);

    // ---------- 设置恢复：保留兼容值，按所选模型自动适配 ----------
    useEffect(() => {
        if (!preferencesHydrated || settingsReady || !imageProfile || !videoProfile) return;
        const saved = useCreationPreferencesStore.getState().preferences;
        if (kind === "image") {
            const normalized = normalizeImageValue(
                imageProfile,
                {
                    size: initialImage?.ratio || saved.image?.ratio || imageProfile.size.default,
                    quality: initialImage?.quality || saved.image?.quality || imageProfile.quality.default,
                    imageResolution: initialImage?.imageResolution || saved.image?.imageResolution,
                    count: "1",
                },
                resolveModelRequestConfig(config, selectedModel).interfaceType,
            );
            setSettingsModel(selectedModel);
            setRatio(normalized.size);
            setQuality(normalized.quality);
            setImageResolution(normalized.imageResolution || imageProfile.resolution.default || "auto");
        } else {
            const normalized = normalizeVideoValue(
                videoProfile,
                {
                    seconds: initialVideo?.seconds || saved.video?.seconds || String(videoProfile.duration.default),
                    ratio: initialVideo?.ratio || saved.video?.ratio || videoProfile.defaultRatio,
                    resolution: initialVideo?.videoQuality || saved.video?.videoQuality || videoProfile.defaultResolution,
                },
                resolveModelRequestConfig(config, selectedModel).interfaceType,
            );
            setSettingsModel(selectedModel);
            setSeconds(normalized.seconds);
            setRatio(normalized.ratio);
            const resolution = normalized.resolution.replace(/p$/i, "");
            setVideoQuality(resolution);
            if (initialVideo && (initialVideo.seconds !== normalized.seconds || initialVideo.ratio !== normalized.ratio || initialVideo.videoQuality !== resolution)) {
                message.info("当前模型不支持上次的全部设置，已调整可用参数，请核对后再生成。");
            }
        }
        setSettingsReady(true);
    }, [config, imageProfile, initialImage, initialVideo, kind, message, preferencesHydrated, selectedModel, settingsReady, videoProfile]);

    useEffect(() => {
        if (!settingsReady || kind !== "image" || !imageProfile || settingsModel === selectedModel) return;
        setSettingsModel(selectedModel);
        const normalized = normalizeImageValue(
            imageProfile,
            {
                size: ratio,
                quality,
                imageResolution,
                count: "1",
            },
            resolveModelRequestConfig(config, selectedModel).interfaceType,
        );
        setRatio(normalized.size);
        setQuality(normalized.quality);
        setImageResolution(normalized.imageResolution || imageProfile.resolution.default || "auto");
    }, [config, imageProfile, imageResolution, kind, quality, ratio, selectedModel, settingsModel, settingsReady]);

    useEffect(() => {
        if (!settingsReady || kind !== "video" || !videoProfile || settingsModel === selectedModel) return;
        setSettingsModel(selectedModel);
        const saved = useCreationPreferencesStore.getState().preferences.video;
        const normalized = normalizeVideoValue(
            videoProfile,
            {
                seconds: saved?.seconds || String(videoProfile.duration.default),
                ratio: saved?.ratio || videoProfile.defaultRatio,
                resolution: saved?.videoQuality || videoProfile.defaultResolution,
            },
            resolveModelRequestConfig(config, selectedModel).interfaceType,
        );
        setSeconds(normalized.seconds);
        setRatio(normalized.ratio);
        setVideoQuality(normalized.resolution.replace(/p$/i, ""));
    }, [config, kind, settingsModel, selectedModel, settingsReady, videoProfile]);

    // ---------- 报价：按拆分后的每个任务分别报价再求和 ----------
    const quoteRequirementsFor = useCallback(
        (outputs: number) => ({
            capability,
            input: {
                textCount: prompt.trim() ? 1 : 0,
                imageCount: references.filter((reference) => reference.kind === "image").length,
                videoCount: references.filter((reference) => reference.kind === "video").length,
                audioCount: references.filter((reference) => reference.kind === "audio").length,
                characterCount: 0,
            },
            ...(kind === "image"
                ? { imageSize: ratio, options: { size: ratio, quality, ...(imageProfile?.resolution.supported ? { imageResolution } : {}), count: outputs } }
                : { requiredVideoOperation: videoOperation, ...(videoProfile?.durationSupported !== false ? { videoSeconds: seconds } : {}), options: { size: ratio, videoSeconds: Number(seconds), vquality: videoQuality } }),
        }),
        [capability, imageProfile, imageResolution, kind, prompt, quality, ratio, references, seconds, videoOperation, videoProfile?.durationSupported, videoQuality],
    );
    const sameSource = sourceDraft?.prompt === prompt && sourceDraft.references.length === references.length && sourceDraft.references.every((item, i) => item.id === references[i].id && item.resourceId === references[i].resourceId);
    // 编导仅编辑图片，保留同一份视频草稿里已选的音视频。拆解用的参考片不参与生成。
    const retainedMedia = useMemo(() => (!tool && (director ? sameSource : directorOpen) ? references.filter((item) => item.kind !== "image") : []), [director, directorOpen, sameSource, references, tool]);
    const pickerRequirements = useMemo(() => {
        const current = quoteRequirementsFor(plan[0] || 1);
        if (!director) return current;
        const images = director.images.length;
        return {
            ...current,
            input: { ...current.input, textCount: 1, imageCount: images, videoCount: retainedMedia.filter((item) => item.kind === "video").length, audioCount: retainedMedia.filter((item) => item.kind === "audio").length },
            requiredVideoOperation: workbenchVideoOperation(retainedMedia, images),
            videoSeconds: String(director.seconds),
            options: { size: director.ratio, videoSeconds: director.seconds },
        };
    }, [director, plan, quoteRequirementsFor, retainedMedia]);
    const modelError = kind === "video" ? (selectedModel ? modelCompatibilityError(config, selectedModel, pickerRequirements) : "") : references.length > unslottedLimit ? `当前模型最多支持 ${unslottedLimit} 张参考图，请移除多余图片或切换模型` : "";
    const pendingModelIssue = director && selectedModel ? modelError : "";
    const replacement = useMemo(() => {
        if (!director || !selectedModel || !(pendingModelIssue || directorIssue(director, videoProfile, retainedMedia))) return;
        return models.find((model) => isAiConfigReady(config, model) && !modelCompatibilityError(config, model, pickerRequirements) && !directorIssue(director, modelCapabilityConfigFor(config, model).video, retainedMedia));
    }, [config, director, isAiConfigReady, models, pendingModelIssue, pickerRequirements, retainedMedia, selectedModel, videoProfile]);
    const estimateKey = JSON.stringify([composerConfig.model, pickerRequirements, plan, composerConfig.videoGenerateAudio, composerConfig.videoWatermark, composerConfig.imageParameters, config.channels]);
    const estimate = estimateState.key === estimateKey ? estimateState : { credits: null, estimated: false, tone: "loading" as const };

    useEffect(() => {
        const setEstimate = (value: Omit<typeof estimateState, "key">) => setEstimateState({ ...value, key: estimateKey });
        if (director || !creditsEnabled || !selectedModel || modelError || mediaSettingIssues(composerConfig, kind, selectedModel).length) {
            setEstimate({ credits: null, estimated: false, tone: "unavailable" });
            return;
        }
        const priceChannel = resolveModelChannel(config, selectedModel);
        const distinct = [...new Set(plan)];
        const localFor = (outputs: number) =>
            requestCreditCost({
                channelMode: priceChannel.scope === "system" ? "remote" : "local",
                modelCosts: priceChannel.modelCosts,
                model: modelOptionName(selectedModel),
                count: kind === "image" ? outputs : 1,
                seconds: kind === "video" ? Number(seconds) || 1 : 1,
                capability,
                config: composerConfig,
                requirements: quoteRequirementsFor(outputs),
            });
        const localAmounts = new Map(distinct.map((outputs) => [outputs, localFor(outputs)]));
        const localTotal = plan.every((outputs) => localAmounts.get(outputs) !== null) ? plan.reduce((sum, outputs) => sum + (localAmounts.get(outputs) || 0), 0) : null;
        const requests = distinct.map((outputs) => ({ outputs, request: modelQuoteRequest(kind === "image" ? { ...composerConfig, count: String(outputs) } : composerConfig, selectedModel, capability, quoteRequirementsFor(outputs)) }));
        if (requests.some((item) => !item.request)) {
            setEstimate({ credits: localTotal, estimated: false, tone: localTotal === null ? "usage" : "local" });
            return;
        }
        const controller = new AbortController();
        setEstimate(localTotal === null ? { credits: null, estimated: false, tone: "loading" } : { credits: localTotal, estimated: false, tone: "local" });
        Promise.all(requests.map(async (item) => ({ outputs: item.outputs, quote: (await quoteModel(item.request!, controller.signal)).quote })))
            .then((quotes) => {
                if (controller.signal.aborted) return;
                const byOutputs = new Map(quotes.map((item) => [item.outputs, item.quote]));
                const total = plan.reduce((sum, outputs) => sum + (byOutputs.get(outputs)?.amountMicrocredits || 0), 0) / 1_000_000;
                setEstimate({ credits: total, estimated: quotes.some((item) => item.quote.estimated === true), tone: "quote" });
            })
            .catch(() => {
                if (controller.signal.aborted) return;
                setEstimate({ credits: localTotal, estimated: false, tone: localTotal === null ? "unavailable" : "local" });
            });
        return () => controller.abort();
    }, [capability, composerConfig, config, creditsEnabled, director, kind, plan, quoteRequirementsFor, seconds, selectedModel, estimateKey, modelError]);

    // ---------- 任务列表轮询 ----------
    const loadFailedRef = useRef(false);
    const taskListVersionRef = useRef(0);
    const loadTasks = useCallback(async () => {
        const version = ++taskListVersionRef.current;
        try {
            const result = await listWorkbenchTasks(kind, 100);
            if (version !== taskListVersionRef.current) return null;
            loadFailedRef.current = false;
            setTasks(result);
            return result;
        } catch (error) {
            if (version !== taskListVersionRef.current) return null;
            if (!loadFailedRef.current) message.error(errorMessage(error, "作品列表加载失败"));
            loadFailedRef.current = true;
            return null;
        } finally {
            if (version === taskListVersionRef.current) setTasksLoading(false);
        }
    }, [kind, message]);
    const taskIds = useMemo(() => new Set(tasks.map((task) => task.id)), [tasks]);
    const hasActiveWork = tasks.some(isActiveWorkbenchTask) || localBatches.some((batch) => batch.submitting || Object.values(batch.receipts).some((receipt) => !taskIds.has(receipt.id) && isActiveWorkbenchTask(receipt)));
    const hasActiveWorkRef = useRef(hasActiveWork);
    hasActiveWorkRef.current = hasActiveWork;
    const pollKickRef = useRef<() => void>(() => undefined);
    useEffect(() => {
        let stopped = false;
        let timer = 0;
        const schedule = (delay: number) => {
            window.clearTimeout(timer);
            timer = window.setTimeout(() => void poll(), delay);
        };
        const poll = async () => {
            await loadTasks();
            if (!stopped) schedule(hasActiveWorkRef.current ? 4000 : 30000);
        };
        pollKickRef.current = () => {
            if (!stopped) schedule(600);
        };
        void poll();
        const onVisible = () => {
            if (!document.hidden && !stopped) schedule(0);
        };
        document.addEventListener("visibilitychange", onVisible);
        return () => {
            stopped = true;
            window.clearTimeout(timer);
            document.removeEventListener("visibilitychange", onVisible);
        };
    }, [loadTasks]);
    useEffect(() => {
        if (hasActiveWork) pollKickRef.current();
    }, [hasActiveWork]);

    // ---------- 任务详情：列表只有首张预览，可见批次再按需取详情 ----------
    const pumpDetails = useCallback(() => {
        while (detailActiveRef.current < DETAIL_CONCURRENCY && detailQueueRef.current.length) {
            const { id, version } = detailQueueRef.current.shift()!;
            detailActiveRef.current += 1;
            detailInflightRef.current.add(id);
            queryGenerationTask(id)
                .then((task) => {
                    detailFailedRef.current.delete(id);
                    setDetails((current) => ({ ...current, [id]: task }));
                    setDetailErrors((current) => {
                        if (!current.has(id)) return current;
                        const next = new Set(current);
                        next.delete(id);
                        return next;
                    });
                })
                // 失败时记下当时的任务版本：同一版本不再重复请求，任务更新后再取；画廊不再为它保留加载占位。
                .catch(() => {
                    detailFailedRef.current.set(id, version);
                    setDetailErrors((current) => (current.has(id) ? current : new Set(current).add(id)));
                })
                .finally(() => {
                    detailActiveRef.current -= 1;
                    detailInflightRef.current.delete(id);
                    pumpDetails();
                });
        }
    }, []);
    const requestDetails = useCallback(
        (entries: Array<{ id: string; version?: string }>) => {
            for (const { id, version = "" } of entries) {
                if (!id || detailInflightRef.current.has(id) || detailQueueRef.current.some((entry) => entry.id === id)) continue;
                if (detailFailedRef.current.has(id) && detailFailedRef.current.get(id) === version) continue;
                detailQueueRef.current.push({ id, version });
            }
            pumpDetails();
        },
        [pumpDetails],
    );
    useEffect(
        () => () => {
            // 离开页面后不再继续排队读取详情。
            detailQueueRef.current = [];
        },
        [],
    );

    const receiptTasks = useMemo(() => localBatches.flatMap((batch) => Object.values(batch.receipts)).filter((receipt) => !taskIds.has(receipt.id)), [localBatches, taskIds]);
    const groups = useMemo(() => groupWorkbenchTasks([...tasks, ...receiptTasks]), [receiptTasks, tasks]);

    useEffect(() => {
        const wanted: Array<{ id: string; version: string }> = [];
        for (const group of groups) {
            if (!visibleBatchKeys.has(group.key)) continue;
            group.tasks.forEach((task, index) => {
                const detail = details[task.id];
                // 首个任务的详情提供场景与参数摘要；图片任务各自的张数不同（如 4 + 1），每个都要读一次；
                // 已完成任务的详情才有全部产物，运行中取到的旧详情完成后要刷新。
                const needsSummary = (index === 0 || kind === "image") && !detail;
                const needsOutputs = task.status === "succeeded" && (!detail || detail.status !== "succeeded");
                if (needsSummary || needsOutputs) wanted.push({ id: task.id, version: task.updatedAt });
            });
        }
        if (wanted.length) requestDetails(wanted);
    }, [details, groups, kind, requestDetails, visibleBatchKeys]);

    const taskModelLabel = useCallback(
        (task?: GenerationTask) => {
            const rawModel = task?.model?.trim() || "";
            if (!rawModel) return "";
            const configured = models.find((item) => item === rawModel || modelOptionName(item) === rawModel);
            const display = configured ? modelDisplayName(config, configured) : rawModel;
            return isModelIdLike(display) ? "" : display;
        },
        [config, models],
    );

    // ---------- 组装画廊批次 ----------
    const galleryBatches = useMemo<GalleryBatch[]>(() => {
        const localById = new Map(localBatches.map((batch) => [batch.id, batch]));
        const used = new Set<string>();
        const toolNames = new Map(tools.map((item) => [item.id, item.name]));
        const build = (group: WorkbenchTaskGroup | null, local: LocalBatch | undefined): GalleryBatch => {
            const groupTasks = group?.tasks || [];
            const first = groupTasks[0];
            const snapshot = first ? workbenchTaskSnapshot(details[first.id] || first) : null;
            const parameters = local?.parameters || snapshot?.parameters || {};
            const key = group?.key || `batch:${local!.id}`;
            const ratioValue = local?.ratio ?? aspectRatioOf(kind === "image" ? parameters.size : parameters.ratio) ?? measuredRatios[key];
            const tiles: GalleryTile[] = [];
            const outputs: WorkbenchOutput[] = [];
            const counts = { done: 0, active: 0, failed: 0, pending: 0, total: 0 };
            const expectedFor = (task: GenerationTask, index: number) => {
                if (local) return local.plan[index] || 1;
                if (kind !== "image") return 1;
                const taskSnapshot = details[task.id] ? workbenchTaskSnapshot(details[task.id]) : task === first ? snapshot : null;
                return Math.max(1, Math.floor(Number(taskSnapshot?.parameters.count)) || 1);
            };
            const addTask = (task: GenerationTask, expected: number) => {
                counts.total += expected;
                if (task.status === "succeeded") {
                    const detail = details[task.id];
                    const taskOutputs = workbenchTaskOutputs(task, kind, detail);
                    for (const output of taskOutputs) {
                        tiles.push({ type: "output", key: output.key, output, task });
                        outputs.push(output);
                    }
                    counts.done += taskOutputs.length;
                    const detailLoaded = Boolean(detail?.resultJson);
                    const missing = detailLoaded || detailErrors.has(task.id) ? 0 : Math.max(0, expected - taskOutputs.length);
                    for (let slot = 0; slot < missing; slot += 1) tiles.push({ type: "loading", key: `${task.id}:loading:${slot}`, task });
                    if (detailLoaded && !taskOutputs.length) tiles.push({ type: "failed", key: `${task.id}:missing`, task: { ...task, status: "failed", error: "作品已生成，但暂时无法载入预览" } });
                    if (detailLoaded) counts.total += taskOutputs.length - expected;
                    return;
                }
                if (isActiveWorkbenchTask(task)) {
                    counts.active += expected;
                    for (let slot = 0; slot < expected; slot += 1) tiles.push({ type: "active", key: `${task.id}:active:${slot}`, task, slot });
                    return;
                }
                counts.failed += expected;
                tiles.push({ type: "failed", key: `${task.id}:failed`, task });
            };
            let resumable = 0;
            if (local) {
                local.plan.forEach((outputsForTask, index) => {
                    const task = groupTasks.find((item) => (item.clientContext?.batchIndex ?? 0) === index) || local.receipts[index];
                    if (task) {
                        addTask(task, outputsForTask);
                        return;
                    }
                    const state = local.states[index];
                    const submitting = state === "submitting" || (state === "pending" && local.submitting);
                    if (!submitting) resumable += 1;
                    counts.total += outputsForTask;
                    if (submitting) counts.active += outputsForTask;
                    else counts.pending += outputsForTask;
                    for (let slot = 0; slot < outputsForTask; slot += 1) tiles.push({ type: "pending", key: `${local.id}:${index}:${slot}`, state: submitting ? "submitting" : "unsubmitted" });
                });
            } else {
                groupTasks.forEach((task, index) => addTask(task, expectedFor(task, index)));
            }
            const toolName = local?.toolName || snapshot?.toolName || (snapshot?.toolId ? toolNames.get(snapshot.toolId) : undefined);
            return {
                key,
                createdAt: local?.createdAt || group?.createdAt || new Date().toISOString(),
                prompt: local?.prompt || first?.prompt || "",
                ...(toolName ? { toolName } : {}),
                modelLabel: local?.modelLabel || taskModelLabel(first),
                chips: workbenchParameterSummary(kind, parameters, counts.total),
                ...(ratioValue ? { ratio: ratioValue } : {}),
                tiles,
                tasks: groupTasks,
                outputs,
                counts,
                resumable,
                ...(local?.error ? { resumeError: local.error } : {}),
                submitting: Boolean(local?.submitting),
                localOnly: Boolean(local) && !groupTasks.length,
            };
        };
        const result: GalleryBatch[] = [];
        for (const group of groups) {
            const local = group.batchId ? localById.get(group.batchId) : undefined;
            if (local) used.add(local.id);
            result.push(build(group, local));
        }
        for (const local of localBatches) if (!used.has(local.id)) result.push(build(null, local));
        return result.sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt));
    }, [detailErrors, details, groups, kind, localBatches, measuredRatios, taskModelLabel, tools]);

    // ---------- 场景与提示词 ----------
    // 提示词为空，或仍是当前预设原文（用户没改过），切换时可以直接替换；改过的内容先确认再动。
    const promptReplaceable = () => !prompt.trim() || (preset !== null && prompt.trim() === preset.promptTemplate.trim());

    // 切换场景后提示词必须跟着新场景走：未改动的模板直接换成新场景的预设（新场景没有预设则清空），
    // 用户改过的内容弹出“替换 / 追加 / 返回”确认，不能静默保留上一个场景的模板。
    const switchToolPrompt = (next: WorkbenchTool | null, preferredPresetId?: string | null) => {
        const replaceable = promptReplaceable();
        const nextPreset = next?.presets.find((item) => item.id === preferredPresetId) || next?.presets[0] || null;
        setPresetPending(null);
        if (!nextPreset) {
            setPreset(null);
            if (replaceable) setPrompt("");
            return;
        }
        if (replaceable) {
            setPrompt(nextPreset.promptTemplate);
            setPreset(nextPreset);
            return;
        }
        setPreset(null);
        setPresetPending(nextPreset);
    };

    const referenceLimitFor = useCallback(
        (mediaKind: MediaKind) => {
            if (kind === "image") return mediaKind === "image" ? imageProfile?.references.maxImages || 0 : 0;
            if (mediaKind === "image") return videoProfile?.references.maxImages || 0;
            if (mediaKind === "video") return videoProfile?.references.maxVideos || 0;
            return videoProfile?.references.maxAudios || 0;
        },
        [imageProfile, kind, videoProfile],
    );

    /** 换场景时尽量保留已上传素材：按媒体类型放进新场景的槽位，放不下的才移除。 */
    const reassignReferences = (next: WorkbenchTool | null) => {
        const slots = next?.inputContract?.slots || [];
        const used = new Map<string, number>();
        const kept: WorkbenchReference[] = [];
        const dropped: WorkbenchReference[] = [];
        for (const reference of referencesRef.current) {
            if (!slots.length) {
                const sameKind = kept.filter((item) => item.kind === reference.kind).length;
                if (sameKind < referenceLimitFor(reference.kind)) kept.push({ ...reference, slotKey: undefined });
                else dropped.push(reference);
                continue;
            }
            const fits = (slot: WorkbenchReferenceSlot) => slot.mediaTypes.includes(reference.kind) && (used.get(slot.key) || 0) < slot.maxCount;
            const slot = slots.find((item) => item.key === reference.slotKey && fits(item)) || slots.find(fits);
            if (!slot) {
                dropped.push(reference);
                continue;
            }
            used.set(slot.key, (used.get(slot.key) || 0) + 1);
            kept.push({ ...reference, slotKey: slot.key });
        }
        if (dropped.length) setPrompt((current) => reindexWorkbenchPrompt(current, references, kept));
        dropped.forEach(revokeReferencePreview);
        setReferences(kept);
        if (dropped.length) message.info(`${dropped.length} 个素材不适用于${next ? `“${next.name}”` : "自由创作"}，已移除`);
    };

    const chooseTool = (next: WorkbenchTool | null) => {
        reassignReferences(next);
        setTool(next);
        setLibraryOpen(false);
        const params = new URLSearchParams(searchParams);
        if (next) params.set("tool", next.id);
        else params.delete("tool");
        params.delete("preset");
        params.delete("context");
        setSearchParams(params, { replace: true });
        switchToolPrompt(next);
        setSelectedBatchKey(null);
        setStageTab("preview");
        setMobileTab("compose");
    };

    useEffect(() => {
        const toolId = searchParams.get("tool");
        if (!toolId || !tools.length) return;
        const next = tools.find((item) => item.id === toolId);
        // 页内选择和任务恢复会先更新 tool 再改地址，这里只处理从外部链接切换过来的场景。
        if (!next || next.id === tool?.id) return;
        reassignReferences(next);
        setTool(next);
        switchToolPrompt(next, searchParams.get("preset"));
        // 只随地址和目录变化触发；tool 变化不能触发，否则任务恢复在改地址前会被旧地址拉回。
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [searchParams, tools]);

    const choosePreset = (next: WorkbenchPromptPreset) => {
        if (promptReplaceable()) {
            setPrompt(next.promptTemplate);
            setPreset(next);
            return;
        }
        setPresetPending(next);
    };

    const applyPreset = (mode: "replace" | "append") => {
        if (!presetPending) return;
        setPrompt((current) => (mode === "append" ? `${current.trimEnd()}\n${presetPending.promptTemplate}` : presetPending.promptTemplate));
        setPreset(presetPending);
        setPresetPending(null);
    };

    // ---------- 参考素材 ----------
    const slotFor = (mediaKind: MediaKind, preferredKey: string | undefined, pending: WorkbenchReference[]) => {
        const slots = tool?.inputContract?.slots || [];
        const occupancy = (key: string) => [...referencesRef.current, ...pending].filter((item) => item.slotKey === key).length;
        const fits = (slot: WorkbenchReferenceSlot) => slot.mediaTypes.includes(mediaKind) && occupancy(slot.key) < slot.maxCount;
        const preferred = slots.find((slot) => slot.key === preferredKey);
        if (preferred) return fits(preferred) ? preferred : null;
        return slots.find(fits) || null;
    };

    const availableMedia = (["image", "video", "audio"] as const).filter((media) => references.filter((ref) => ref.kind === media).length < referenceLimitFor(media));
    const guideSlot = missingInput || tool?.inputContract?.slots.find((slot) => slot.mediaTypes.some((media) => availableMedia.includes(media)) && references.filter((ref) => ref.slotKey === slot.key).length < slot.maxCount);

    const appendReferences = (items: Array<{ kind: MediaKind; name: string; previewUrl: string; resourceId?: string; file?: File }>, preferredSlotKey?: string) => {
        const slots = tool?.inputContract?.slots || [];
        const accepted: Array<{ reference: WorkbenchReference; file?: File }> = [];
        const rejected = new Set<string>();
        for (const item of items) {
            const pending = accepted.map((entry) => entry.reference);
            let slotKey: string | undefined;
            if (slots.length) {
                const target = slotFor(item.kind, preferredSlotKey, pending);
                if (!target) {
                    rejected.add(
                        preferredSlotKey
                            ? `“${slots.find((entry) => entry.key === preferredSlotKey)?.name || "该槽位"}”只接受${(slots.find((entry) => entry.key === preferredSlotKey)?.mediaTypes || []).map(mediaLabel).join("、")}或已满`
                            : `没有可以放${mediaLabel(item.kind)}的素材位置`,
                    );
                    if (item.previewUrl.startsWith("blob:")) URL.revokeObjectURL(item.previewUrl);
                    continue;
                }
                slotKey = target.key;
            } else {
                const sameKind = [...referencesRef.current, ...pending].filter((entry) => entry.kind === item.kind).length;
                const limit = referenceLimitFor(item.kind);
                if (sameKind >= limit) {
                    rejected.add(limit ? `${mediaLabel(item.kind)}最多 ${limit} 个` : `当前模型不支持参考${mediaLabel(item.kind)}`);
                    if (item.previewUrl.startsWith("blob:")) URL.revokeObjectURL(item.previewUrl);
                    continue;
                }
                if (isStarterSlotKey(preferredSlotKey)) slotKey = preferredSlotKey;
            }
            accepted.push({
                file: item.file,
                reference: {
                    id: createClientUUID(),
                    name: item.name,
                    kind: item.kind,
                    previewUrl: item.previewUrl,
                    ...(item.resourceId ? { resourceId: item.resourceId } : {}),
                    progress: item.file ? 0 : 100,
                    uploading: Boolean(item.file),
                    ...(slotKey ? { slotKey } : {}),
                },
            });
        }
        if (rejected.size) message.warning([...rejected].join("；"));
        if (accepted.length) {
            setReferences((current) => [...current, ...accepted.map((entry) => entry.reference)]);
            setSelectedBatchKey(null);
        }
        return accepted;
    };

    const addFiles = async (files: FileList | File[], preferredSlotKey?: string) => {
        const list = Array.from(files);
        const allowed = kind === "image" ? ["image"] : ["image", "video", "audio"];
        const typed = list.flatMap((file) => {
            const mediaKind = mediaKindOfFile(file);
            return mediaKind && allowed.includes(mediaKind) ? [{ file, mediaKind }] : [];
        });
        if (typed.length < list.length) message.warning(kind === "image" ? "只能上传图片" : "只能上传图片、视频或音频");
        if (!typed.length) return;
        let session: ReturnType<typeof captureUserSession>;
        try {
            session = captureUserSession();
            if (!userId || session.userId !== userId) throw new Error("请登录当前账号后上传素材");
        } catch (error) {
            message.warning(errorMessage(error, "当前账号暂时无法上传素材"));
            return;
        }
        const accepted = appendReferences(
            typed.map(({ file, mediaKind }) => ({ kind: mediaKind, name: mediaKind === "audio" ? audioUploadTitleFromFileName(file.name) : file.name, previewUrl: URL.createObjectURL(file), file })),
            preferredSlotKey,
        );
        const uploadedAssetIds = await Promise.all(
            accepted.map(async ({ reference, file }) => {
                if (!file) return;
                try {
                    const meta = { fileName: file.name, idempotencyKey: `workbench-upload:${reference.id}`, expectedUserId: session.scope, signal: session.signal };
                    const image = reference.kind === "image" ? await loadRasterImage(reference.previewUrl, session.signal) : undefined;
                    const size = image && { width: image.naturalWidth, height: image.naturalHeight };
                    const resource = await uploadResourceFile(file, reference.kind, { ...meta, ...size }, (uploaded, total) => {
                        setReferences((current) => current.map((item) => (item.id === reference.id ? { ...item, progress: total ? (uploaded / total) * 100 : 0 } : item)));
                    });
                    assertCurrentUserSession(session);
                    if (resource.kind !== reference.kind) throw new Error("文件内容与所选素材类型不匹配");
                    const assetId = useAssetStore.getState().addAsset(workbenchUploadAsset({ ...resource, ...size }, reference.kind, reference.name, file.name));
                    setReferences((current) => current.map((item) => (item.id === reference.id ? { ...item, resourceId: resource.id, uploading: false, progress: 100 } : item)));
                    return assetId;
                } catch (error) {
                    if (session.signal.aborted) return;
                    setReferences((current) => current.map((item) => (item.id === reference.id ? { ...item, uploading: false, error: errorMessage(error, "上传失败") } : item)));
                }
            }),
        );
        const assetIds = uploadedAssetIds.filter((id): id is string => Boolean(id));
        if (!assetIds.length || session.signal.aborted) return;
        let locallySaved = false;
        try {
            await flushAssetStorePersistence();
            locallySaved = true;
        } catch (error) {
            console.warn("工具箱素材库本地保存失败", error);
        }
        try {
            assertCurrentUserSession(session);
            await saveRemoteAssetsNow(assetIds);
        } catch (error) {
            if (!session.signal.aborted) message.warning(localSavedRemotePendingMessage(locallySaved ? "素材库记录已保存在本机" : "参考素材已上传，素材库保存待确认", error));
        }
    };

    /** 已在服务端的资源直接作为参考；换不到展示地址通常是资源已删除或不属于当前账号，不放进面板。 */
    const addResourceReferences = async (items: Array<{ resourceId: string; kind: MediaKind; name: string }>, preferredSlotKey?: string) => {
        const resolved = await Promise.all(items.map(async (item) => ({ ...item, previewUrl: (await resolveWorkbenchResourceURL(item.resourceId, item.kind === "image" ? "thumbnail" : "original")) || "" })));
        const available = resolved.filter((item) => item.previewUrl);
        if (available.length < resolved.length) message.warning(`${resolved.length - available.length} 个素材已不存在或暂时无法读取，未添加`);
        return appendReferences(available, preferredSlotKey);
    };

    const removeReference = (reference: WorkbenchReference) => {
        setSelectedBatchKey(null);
        revokeReferencePreview(reference);
        const kept = referencesRef.current.filter((item) => item.id !== reference.id);
        setPrompt((current) => reindexWorkbenchPrompt(current, references, kept));
        setReferences(kept);
    };

    const clearReferences = () => {
        setSelectedBatchKey(null);
        setPrompt((current) => reindexWorkbenchPrompt(current, references, []));
        referencesRef.current.forEach(revokeReferencePreview);
        setReferences([]);
    };

    const handlePaste = (event: ClipboardEvent<HTMLElement>) => {
        const files = Array.from(event.clipboardData?.files || []).filter((file) => {
            const mediaKind = mediaKindOfFile(file);
            return mediaKind === "image" || (kind === "video" && mediaKind !== null);
        });
        if (!files.length) return;
        event.preventDefault();
        event.stopPropagation();
        void addFiles(files);
    };

    const handoffRef = useRef<{ resourceId: string } | null>(null);
    const [handoffLoading, setHandoffLoading] = useState(false);
    const incomingResourceId = kind === "video" ? searchParams.get("ref")?.trim() || "" : "";
    const applyHandoffImage = useEffectEvent((resourceId: string, previewUrl: string) => {
        const [accepted] = appendReferences([{ resourceId, kind: "image", name: commerce ? "商品图" : "参考图", previewUrl }]);
        if (accepted) message.success("已带入参考图。描述你想看到的动作即可生成。");
    });
    useEffect(() => {
        if (!incomingResourceId || incomingResourceId === handoffRef.current?.resourceId || !selectedModel) return;
        const toolId = searchParams.get("tool");
        if (toolId && (directoryLoading || (!tool && tools.some((item) => item.id === toolId)))) return;
        if (referenceLimitFor("image") === 0) return;
        const params = new URLSearchParams(searchParams);
        params.delete("ref");
        params.set("draft", "external");
        setSearchParams(params, { replace: true });
        if (!/^[A-Za-z0-9_-]{1,80}$/.test(incomingResourceId)) return;
        const request = { resourceId: incomingResourceId };
        handoffRef.current = request;
        setHandoffLoading(true);
        void resolveWorkbenchResourceURL(incomingResourceId, "thumbnail")
            .then((previewUrl) => {
                if (handoffRef.current !== request) return;
                if (!previewUrl) {
                    message.warning("带入的图片暂时无法读取，可以重新添加参考图。");
                    return;
                }
                applyHandoffImage(incomingResourceId, previewUrl);
            })
            .catch((error: unknown) => {
                if (handoffRef.current === request) message.error(errorMessage(error, "参考图加载失败"));
            })
            .finally(() => {
                if (handoffRef.current === request) {
                    handoffRef.current = null;
                    setHandoffLoading(false);
                }
            });
    }, [directoryLoading, incomingResourceId, message, referenceLimitFor, searchParams, selectedModel, setSearchParams, tool, tools]);

    useEffect(
        () => () => {
            handoffRef.current = null;
        },
        [],
    );

    // ---------- 参数 ----------
    const updateImageSettings = (size: string, nextQuality?: string, nextResolution?: string) => {
        setRatio(size);
        rememberImageSettings({ ratio: size });
        if (nextQuality) {
            setQuality(nextQuality);
            rememberImageSettings({ quality: nextQuality });
        }
        if (nextResolution) {
            setImageResolution(nextResolution);
            rememberImageSettings({ imageResolution: nextResolution });
        }
    };

    const resetComposer = () => {
        handoffRef.current = null;
        setVideoSettingsTouched(false);
        setHandoffLoading(false);
        referencesRef.current.forEach(revokeReferencePreview);
        setReferences([]);
        setTool(null);
        setPreset(null);
        setPresetPending(null);
        setPrompt("");
        setCount(1);
        setRatio(kind === "image" ? imageProfile?.size.default || "1:1" : videoProfile?.defaultRatio || "16:9");
        setQuality(imageProfile?.quality.default || "auto");
        setImageResolution(imageProfile?.resolution.default || "auto");
        setSeconds(String(videoProfile?.duration.default || 6));
        setVideoQuality((videoProfile?.defaultResolution || "720p").replace(/p$/i, ""));
        const params = new URLSearchParams(searchParams);
        params.delete("tool");
        params.delete("preset");
        params.delete("context");
        params.delete("ref");
        setSearchParams(params, { replace: true });
        setSelectedBatchKey(null);
        setSelectedOutputKey(null);
        setStageTab("preview");
        setSourceDraft(undefined);
        message.success("已新建空白创作");
    };

    // ---------- 提交 ----------
    const settingsError = mediaSettingIssues(composerConfig, kind, selectedModel)
        .map((item) => item.message)
        .join("；");
    const failedReference = references.find((reference) => reference.error);
    const disabledReason = director
        ? "编导脚本准备就绪后即可生成"
        : !selectedModel
          ? `暂无可用的${kindLabel}模型，请先配置模型`
          : !isAiConfigReady(config, selectedModel)
            ? `当前${kindLabel}模型配置不完整，请先切换模型或完成配置`
            : incomingResourceId && referenceLimitFor("image") === 0
              ? "请选择支持参考图的模型，或移除带入的图片。"
              : references.some((reference) => reference.uploading)
                ? "正在上传素材"
                : failedReference
                  ? failedReference.resourceId
                      ? "请移除失效的素材并重新添加"
                      : "请移除上传失败的素材后重试"
                  : missingInput
                    ? `请添加「${missingInput.name || "必填素材"}」`
                    : mentionIssue || settingsError || modelError || undefined;

    const buildBatchRequest = (): BatchRequest | string => {
        if (director || incomingResourceId || handoffLoading) return disabledReason || "正在读取带入的参考图";
        if (mentionIssue) return mentionIssue;
        if (settingsError) return settingsError;
        const submittedPrompt = normalizeCanvasNodeMentionTokens(prompt.trim(), promptReferences);
        if (promptRequired && !submittedPrompt) return "请填写画面描述";
        const missing = missingWorkbenchInput(tool, references);
        if (missing) return `请上传“${missing.name || "必填素材"}”`;
        if (!selectedModel || !models.includes(selectedModel)) return `请选择可用的${kindLabel}模型`;
        if (!isAiConfigReady(config, selectedModel)) return "当前模型配置不完整，请先完成模型设置";
        if (references.some((reference) => reference.uploading || reference.error || !reference.resourceId)) return "请等待素材上传完成，或移除上传失败的素材";
        if (modelError) return modelError;
        if (submittedPrompt.length > promptMaxChars) return "描述超过当前模型支持的长度";
        const logicalModelId = logicalModelIDForConfig({ ...composerConfig, model: selectedModel });
        const channel = resolveModelChannel(config, selectedModel);
        const imageRequest =
            kind === "image" && imageProfile
                ? normalizeImageValue(
                      imageProfile,
                      { size: ratio, quality, imageResolution, imageParameters: config.imageParameters, count: "1", transparentBackground: config.transparentBackground },
                      resolveModelRequestConfig(config, selectedModel).interfaceType,
                  )
                : null;
        const videoRequest = kind === "video" && videoProfile ? normalizeVideoValue(videoProfile, { seconds, ratio, resolution: videoQuality }, resolveModelRequestConfig(config, selectedModel).interfaceType) : null;
        const parameters: Record<string, unknown> = imageRequest
            ? {
                  ...(imageProfile?.size.parameter !== "none" ? { size: imageRequest.size } : {}),
                  ...(imageRequest.quality && !["auto", "any"].includes(imageRequest.quality.toLowerCase()) ? { quality: imageRequest.quality } : {}),
                  ...(imageRequest.imageResolution && !["auto", "any"].includes(imageRequest.imageResolution.toLowerCase()) ? { imageResolution: imageRequest.imageResolution } : {}),
              }
            : {
                  ...(videoProfile?.durationSupported !== false ? { seconds: Number(videoRequest?.seconds || seconds) } : {}),
                  ...(videoProfile?.ratios.length ? { ratio: videoRequest?.ratio || ratio } : {}),
                  ...(videoProfile?.resolutions.length ? { resolution: videoRequest?.resolution || videoQuality } : {}),
                  ...(videoProfile?.generateAudio.supported ? { generateAudio: composerConfig.videoGenerateAudio === "true" } : {}),
                  ...(videoProfile?.watermark.supported ? { watermark: composerConfig.videoWatermark === "true" } : {}),
              };
        const generationConfig = {
            ...composerConfig,
            model: selectedModel,
            ...(imageRequest ? { imageModel: selectedModel, size: imageRequest.size, quality: imageRequest.quality, imageResolution: imageRequest.imageResolution } : {}),
            ...(videoRequest ? { videoModel: selectedModel, size: videoRequest.ratio, videoSeconds: videoRequest.seconds, vquality: videoRequest.resolution.replace(/p$/i, "") } : {}),
        };
        const pair = kind === "video" ? workbenchFramePair(tool?.inputContract?.slots) : undefined;
        const readyReferences: BatchRequest["references"] = references.map((ref) => ({
            ...ref,
            role: pair && ref.slotKey === pair.first ? "first_frame" : pair && ref.slotKey === pair.last ? "last_frame" : "reference",
        }));
        return {
            kind,
            route: logicalModelId || channel?.scope === "system" ? "workbench" : "tasks",
            prompt: submittedPrompt,
            model: modelOptionName(selectedModel),
            ...(logicalModelId ? { logicalModelId } : channel?.id ? { channelId: channel.id } : {}),
            ...(tool ? { toolId: tool.id } : {}),
            ...(tool && preset ? { presetId: preset.id } : {}),
            parameters,
            references: readyReferences,
            generationConfig,
            ...(videoOperation ? { videoOperation } : {}),
        };
    };

    const createBatchTask = async (request: BatchRequest, batchPlan: number[], index: number, batchId: string) => {
        const batch = { id: batchId, index, count: batchPlan.length };
        const outputs = batchPlan[index] || 1;
        const parameters = request.kind === "image" ? { ...request.parameters, count: outputs } : request.parameters;
        const referenceSnapshot = request.references.map((reference) => ({
            resourceId: reference.resourceId!,
            kind: reference.kind,
            role: reference.role,
            ...(reference.slotKey && !isStarterSlotKey(reference.slotKey) ? { slotKey: reference.slotKey } : {}),
        }));
        if (request.route === "workbench") {
            const created = await createWorkbenchTask({
                kind: request.kind,
                // 显式帧角色由服务端推断模式，普通参考素材才按类型指定 operation。
                ...(request.videoOperation && referenceSnapshot.every((ref) => ref.role === "reference") ? { operation: request.videoOperation } : {}),
                ...(request.toolId ? { toolId: request.toolId } : {}),
                ...(request.presetId ? { presetId: request.presetId } : {}),
                prompt: request.prompt,
                model: request.model,
                ...(request.logicalModelId ? { logicalModelId: request.logicalModelId } : { channelId: request.channelId }),
                parameters,
                references: referenceSnapshot,
                batch,
            });
            return receiptTask(created as Partial<GenerationTask> & { id: string }, request, batch);
        }
        const firstFrame = request.references.find((ref) => ref.role === "first_frame");
        const lastFrame = request.references.find((ref) => ref.role === "last_frame");
        const mediaReference = (reference: BatchRequest["references"][number], type: string) => ({
            id: reference.id,
            name: reference.name,
            type,
            storageKey: resourceStorageKey(reference.resourceId!),
            role: reference.role,
            ...(reference.slotKey && !isStarterSlotKey(reference.slotKey) ? { slotKey: reference.slotKey } : {}),
        });
        const taskInput = await prepareBackendGenerationTask({
            mode: request.kind,
            prompt: request.prompt,
            config: request.kind === "image" ? { ...request.generationConfig, count: String(outputs) } : request.generationConfig,
            referenceImages: request.references.filter((reference) => reference.kind === "image").map((reference) => ({ ...mediaReference(reference, "image/*"), dataUrl: "" })),
            referenceVideos: request.references.filter((reference) => reference.kind === "video").map((reference) => ({ ...mediaReference(reference, "video/*"), url: "" })),
            referenceAudios: request.references.filter((reference) => reference.kind === "audio").map((reference) => ({ ...mediaReference(reference, "audio/*"), url: "" })),
            metadata: {
                source: "workbench",
                workbenchKind: request.kind,
                ...(request.videoOperation ? { videoEditOperation: request.videoOperation } : {}),
                ...(firstFrame ? { videoStartFrameNodeId: firstFrame.id } : {}),
                ...(lastFrame ? { videoEndFrameNodeId: lastFrame.id } : {}),
                ...(request.toolId ? { workbenchToolId: request.toolId, workbenchToolName: tools.find((item) => item.id === request.toolId)?.name || "" } : {}),
                ...(request.presetId ? { workbenchPresetId: request.presetId } : {}),
                workbench: { kind: request.kind, ...(request.toolId ? { toolId: request.toolId } : {}), ...(request.presetId ? { presetId: request.presetId } : {}), parameters, references: referenceSnapshot, batch },
            },
        });
        const created = await createGenerationTask({ ...taskInput, ...(request.videoOperation ? { operation: request.videoOperation } : {}) });
        return receiptTask(created, request, batch);
    };

    const runBatchSubmission = async (batchId: string, indices: number[]) => {
        setBusy(true);
        updateLocalBatch(batchId, (batch) => ({ ...batch, submitting: true, error: undefined, states: batch.states.map((state, index) => (indices.includes(index) ? "pending" : state)) }));
        let created = 0;
        let failure = "";
        try {
            for (let position = 0; position < indices.length; position += 1) {
                const index = indices[position];
                const local = localBatchesRef.current.find((batch) => batch.id === batchId);
                if (!local) return;
                updateLocalBatch(batchId, (batch) => ({ ...batch, states: batch.states.map((state, itemIndex) => (itemIndex === index ? "submitting" : state)) }));
                try {
                    const task = await createBatchTask(local.request, local.plan, index, batchId);
                    created += 1;
                    updateLocalBatch(batchId, (batch) => ({ ...batch, states: batch.states.map((state, itemIndex) => (itemIndex === index ? "created" : state)), receipts: { ...batch.receipts, [index]: task } }));
                } catch (error) {
                    // 一个任务失败（并发上限、积分不足、参数被拒）时后面的大概率同样失败：停下来，交给用户决定是否继续提交。
                    failure = errorMessage(error, "任务提交失败");
                    const remaining = new Set(indices.slice(position));
                    updateLocalBatch(batchId, (batch) => ({ ...batch, error: failure, states: batch.states.map((state, itemIndex) => (remaining.has(itemIndex) ? "failed" : state)) }));
                    break;
                }
            }
        } finally {
            updateLocalBatch(batchId, (batch) => ({ ...batch, submitting: false }));
            setBusy(false);
            pollKickRef.current();
        }
        const unit = kind === "image" ? "批" : "条";
        if (created && !failure) message.success(created > 1 ? `已提交 ${created} 个任务，正在生成` : "已提交，正在生成");
        else if (created) message.warning(`已提交 ${created} 个任务，其余未提交：${failure}`);
        else if (failure) message.error(indices.length > 1 ? `这${unit}没有提交成功：${failure}` : failure);
    };

    const submit = async () => {
        if (busy) return;
        const request = buildBatchRequest();
        if (typeof request === "string") {
            message.warning(request);
            return;
        }
        const batchPlan = planWorkbenchBatch(kind, requestedCount, maxOutputsPerTask);
        const parameters = kind === "image" ? { ...request.parameters, count: requestedCount } : request.parameters;
        const local: LocalBatch = {
            id: createClientUUID(),
            createdAt: new Date().toISOString(),
            prompt: request.prompt,
            ...(tool ? { toolName: tool.name } : {}),
            modelLabel: modelDisplayName(config, selectedModel),
            parameters,
            ...(aspectRatioOf(kind === "image" ? request.parameters.size : request.parameters.ratio) ? { ratio: aspectRatioOf(kind === "image" ? request.parameters.size : request.parameters.ratio) } : {}),
            plan: batchPlan,
            states: batchPlan.map(() => "pending"),
            receipts: {},
            submitting: true,
            request,
        };
        setLocalBatches((current) => [local, ...current]);
        setFilter("all");
        setQuery("");
        setSelectedBatchKey(`batch:${local.id}`);
        setSelectedOutputKey(null);
        setStageTab("preview");
        setMobileTab("stage");
        await runBatchSubmission(
            local.id,
            batchPlan.map((_, index) => index),
        );
    };

    // ---------- 作品操作 ----------
    const markTaskBusy = (id: string, value: boolean) =>
        setBusyTaskIds((current) => {
            const next = new Set(current);
            if (value) next.add(id);
            else next.delete(id);
            return next;
        });

    const applyTaskUpdate = (next: GenerationTask) => {
        setTasks((current) => current.map((item) => (item.id === next.id ? mergeTaskUpdate(item, next) : item)));
        setLocalBatches((current) =>
            current.map((batch) => {
                const entry = Object.entries(batch.receipts).find(([, receipt]) => receipt.id === next.id);
                return entry ? { ...batch, receipts: { ...batch.receipts, [entry[0]]: mergeTaskUpdate(entry[1], next) } } : batch;
            }),
        );
    };

    const cancelTask = async (task: GenerationTask, notify = true) => {
        markTaskBusy(task.id, true);
        try {
            applyTaskUpdate(await cancelGenerationTask(task.id));
            if (notify) message.success("任务已取消");
        } catch (error) {
            message.error(errorMessage(error, "取消任务失败"));
        } finally {
            markTaskBusy(task.id, false);
        }
    };

    const retryTask = async (task: GenerationTask, notify = true) => {
        markTaskBusy(task.id, true);
        try {
            if (kind === "video" && task.operation !== "text_to_video" && task.operation !== "audio_to_video") {
                const detail = details[task.id]?.inputJson ? details[task.id] : task.inputJson ? task : await queryGenerationTask(task.id);
                const snapshot = workbenchTaskSnapshot(detail);
                const snapshotTool = tools.find((item) => item.id === snapshot?.toolId);
                if (snapshot?.references.some((reference) => reference.role === "first_frame" || reference.role === "last_frame") && !workbenchFramePair(snapshotTool?.inputContract?.slots)) {
                    const batch = galleryBatches.find((item) => item.tasks.some(({ id }) => id === task.id));
                    if (batch) await restoreBatch(batch, detail);
                    return false;
                }
            }
            applyTaskUpdate(await retryGenerationTask(task.id));
            if (notify) message.success("已重新提交");
            pollKickRef.current();
            return true;
        } catch (error) {
            message.error(errorMessage(error, "重新生成失败"));
            return false;
        } finally {
            markTaskBusy(task.id, false);
        }
    };

    const restoreBatch = async (batch: GalleryBatch, sourceTask?: GenerationTask) => {
        const version = editorVersion.current;
        const first = sourceTask || batch.tasks[0];
        if (!first) return;
        let detail = first.inputJson ? first : details[first.id];
        if (!detail?.inputJson) {
            try {
                detail = await queryGenerationTask(first.id);
                setDetails((current) => ({ ...current, [first.id]: detail! }));
            } catch (error) {
                message.error(errorMessage(error, "参数读取失败"));
                return;
            }
        }
        const snapshot = workbenchTaskSnapshot(detail);
        if (!snapshot || snapshot.kind !== kind) {
            message.warning("这组作品没有可复用的参数");
            return;
        }
        const restoredPrompt = detail.prompt || first.prompt || "";
        const differs = prompt !== restoredPrompt || references.length !== snapshot.references.length || references.some((item, index) => item.resourceId !== snapshot.references[index]?.resourceId);
        const restore = async () => {
            const numbers = { image: 0, video: 0, audio: 0 };
            const restoredReferences = await Promise.all(
                snapshot.references.map(async (reference): Promise<WorkbenchReference> => ({
                    id: createClientUUID(),
                    name: mediaLabel(reference.kind) + ++numbers[reference.kind],
                    kind: reference.kind,
                    resourceId: reference.resourceId,
                    previewUrl: (await resolveWorkbenchResourceURL(reference.resourceId, reference.kind === "image" ? "thumbnail" : "original").catch(() => null)) || "",
                    progress: 100,
                    uploading: false,
                    ...(reference.slotKey ? { slotKey: reference.slotKey } : {}),
                })),
            );
            if (version !== editorVersion.current) {
                message.info(`${kindLabel}草稿已更新，已保留当前编辑。`);
                return;
            }
            if (restoredReferences.some((ref) => !ref.previewUrl)) {
                message.warning("部分素材暂时无法读取，当前草稿已保留，请稍后重试。");
                return;
            }
            const restoredTool = snapshot.toolId ? tools.find((item) => item.id === snapshot.toolId) || null : null;
            const restoredPreset = restoredTool && snapshot.presetId ? restoredTool.presets.find((item) => item.id === snapshot.presetId) || null : null;
            const parameters = snapshot.parameters;
            if (kind === "image") {
                const restoredRatio = typeof parameters.size === "string" ? parameters.size : ratio;
                const restoredQuality = typeof parameters.quality === "string" ? parameters.quality : quality;
                const restoredResolution = typeof parameters.imageResolution === "string" ? parameters.imageResolution : imageResolution;
                setRatio(restoredRatio);
                setQuality(restoredQuality);
                setImageResolution(restoredResolution);
                rememberImageSettings({ ratio: restoredRatio, quality: restoredQuality, imageResolution: restoredResolution });
            } else {
                const restoredSeconds = parameters.seconds != null ? String(parameters.seconds) : seconds;
                const restoredRatio = typeof parameters.ratio === "string" ? parameters.ratio : ratio;
                const restoredQuality = typeof parameters.resolution === "string" ? parameters.resolution.replace(/p$/i, "") : videoQuality;
                setSeconds(restoredSeconds);
                setRatio(restoredRatio);
                setVideoQuality(restoredQuality);
                rememberVideoSettings({ seconds: restoredSeconds, ratio: restoredRatio, videoQuality: restoredQuality });
                if (typeof parameters.generateAudio === "boolean") updateConfig("videoGenerateAudio", String(parameters.generateAudio));
                if (typeof parameters.watermark === "boolean") updateConfig("videoWatermark", String(parameters.watermark));
            }
            const total = Math.max(1, batch.counts.total || batch.tasks.length);
            setCount(Math.min(batchLimit, total));
            const restoredModel = first.model ? models.find((item) => item === first.model || modelOptionName(item) === first.model) : undefined;
            if (restoredModel) {
                updateConfig(kind === "image" ? "imageModel" : "videoModel", restoredModel);
                updateConfig("model", restoredModel);
            }
            setTool(restoredTool);
            setPreset(restoredPreset);
            setPresetPending(null);
            setPrompt(restoredPrompt);
            referencesRef.current.forEach(revokeReferencePreview);
            setReferences(restoredReferences);
            const params = new URLSearchParams(searchParams);
            if (restoredTool) params.set("tool", restoredTool.id);
            else params.delete("tool");
            params.delete("context");
            if (restoredPreset) params.set("preset", restoredPreset.id);
            else params.delete("preset");
            setSearchParams(params, { replace: true });
            setViewer(null);
            setSelectedBatchKey(null);
            setStageTab("preview");
            setMobileTab("compose");
            message.success("参数已载入创作面板，确认后点击生成");
        };
        if (differs && (prompt.trim() || references.length || tool)) {
            modal.confirm({ title: `替换当前${kindLabel}草稿？`, content: kind === "image" ? "将载入这条历史记录的参考图、描述和生成设置。" : "将载入这条历史记录的素材、脚本和生成设置。", okText: "载入历史记录", cancelText: "保留当前", onOk: restore });
            return;
        }
        await restore();
    };

    const downloadOutputs = async (items: Array<{ output: WorkbenchOutput; ordinal: number }>, baseName: string) => {
        const now = new Date();
        const resolved = await Promise.allSettled(
            items.map(({ output, ordinal }) => {
                const fileName = workbenchDownloadName(output, baseName, ordinal, now);
                return resolveBrowserMediaDownloadHref({ fileName, ...(output.resourceId ? { storageKey: resourceStorageKey(output.resourceId) } : { url: output.url }) }).then((href) => ({ href, fileName }));
            }),
        );
        let started = 0;
        const failures: string[] = [];
        for (const result of resolved) {
            if (result.status === "rejected") {
                failures.push(errorMessage(result.reason, "下载失败"));
                continue;
            }
            if (started > 0) await new Promise((resolve) => window.setTimeout(resolve, BATCH_DOWNLOAD_INTERVAL_MS));
            startBrowserDownload(result.value.href, result.value.fileName);
            started += 1;
        }
        if (!started) message.error(`下载失败：${failures[0] || "没有可下载的作品"}`);
        else if (failures.length) message.warning(`已开始下载 ${started} 个文件，${failures.length} 个失败：${failures[0]}`);
        else if (items.length > 1) message.success(`已开始下载 ${started} 个文件`);
    };

    const useAsReference = async (output: WorkbenchOutput) => {
        const { resourceId } = output;
        if (!resourceId) return;
        if (!referenceLimitFor("image")) {
            message.warning("请选择支持参考图的模型。");
            return;
        }
        const version = editorVersion.current;
        const previewUrl = await resolveWorkbenchResourceURL(resourceId, "thumbnail").catch(() => null);
        if (version !== editorVersion.current) {
            message.info("草稿已更新，请重新选择参考图。");
            return;
        }
        if (!previewUrl) {
            message.warning("这张图片暂时无法读取。");
            return;
        }
        const apply = () => {
            clearReferences();
            chooseTool(null);
            setPrompt("");
            setPreset(null);
            setPresetPending(null);
            setReferences([{ id: createClientUUID(), name: "生成结果", kind: "image", resourceId, previewUrl, uploading: false, progress: 100 }]);
            setViewer(null);
            message.success("已添加参考图，说说你想改哪里。");
        };
        if (prompt.trim() || references.length || tool) {
            modal.confirm({ title: "用这张图片开始新创作？", content: "将替换当前描述和参考图，原作品会保留在任务队列中。", okText: "用作参考图", cancelText: "保留当前", onOk: apply });
        } else apply();
    };

    const makeVideo = (output: WorkbenchOutput) => {
        if (!output.resourceId) return;
        navigate(`/toolbox/video?ref=${encodeURIComponent(output.resourceId)}`);
    };

    const copyText = async (text: string) => {
        try {
            await navigator.clipboard.writeText(text);
            message.success("提示词已复制");
        } catch {
            message.error("复制失败，请手动选择文本复制");
        }
    };

    const handlersRef = useRef<GalleryActions | null>(null);
    handlersRef.current = {
        openOutput: (batch, output) => {
            setViewer({ batchKey: batch.key, outputKey: output.key });
            requestDetails([{ id: output.taskId, version: batch.tasks.find((task) => task.id === output.taskId)?.updatedAt }]);
        },
        download: (output, batch) => void downloadOutputs([{ output, ordinal: batch.outputs.findIndex((item) => item.key === output.key) + 1 || 1 }], batch.toolName || ""),
        useAsReference: kind === "image" ? (output) => void useAsReference(output) : undefined,
        makeVideo: kind === "image" && features.videoWorkbenchEnabled ? makeVideo : undefined,
        cancelTask: (task) => void cancelTask(task),
        retryTask: (task) => void retryTask(task),
        reuse: (batch) => void restoreBatch(batch),
        copyPrompt: (batch) => void copyText(batch.prompt),
        downloadAll: (batch) =>
            void downloadOutputs(
                batch.outputs.map((output, index) => ({ output, ordinal: index + 1 })),
                batch.toolName || "",
            ),
        cancelBatch: (batch) => {
            const active = batch.tasks.filter(isActiveWorkbenchTask);
            if (!active.length) return;
            modal.confirm({
                title: `取消这组 ${active.length} 个未完成的任务？`,
                content: "已完成的作品会保留；未完成的任务停止生成，费用按任务计费规则处理。",
                okText: "取消任务",
                cancelText: "返回",
                okButtonProps: { danger: true },
                onOk: async () => {
                    for (const task of active) await cancelTask(task, false);
                    message.success("已取消未完成的任务");
                },
            });
        },
        retryFailed: async (batch) => {
            const failed = batch.tasks.filter((task) => task.status === "failed" || task.status === "cancelled");
            let retried = 0;
            for (const task of failed) {
                if (!(await retryTask(task, false))) break;
                retried += 1;
            }
            if (retried) message.success(`已重新提交 ${retried} 个任务`);
        },
        resume: (batch) => {
            const local = localBatchesRef.current.find((item) => `batch:${item.id}` === batch.key);
            if (!local || local.submitting || busy) return;
            const indices = local.states.flatMap((state, index) => (state === "failed" || state === "pending" ? [index] : []));
            if (indices.length) void runBatchSubmission(local.id, indices);
        },
        dismiss: (batch) => setLocalBatches((current) => current.filter((item) => `batch:${item.id}` !== batch.key || item.submitting)),
        visible: (batchKey) =>
            setVisibleBatchKeys((current) => {
                if (current.has(batchKey)) return current;
                const next = new Set(current);
                next.add(batchKey);
                return next;
            }),
        measure: (batchKey, value) => setMeasuredRatios((current) => (current[batchKey] ? current : { ...current, [batchKey]: value })),
    };
    const galleryActions = useMemo<GalleryActions>(
        () => ({
            openOutput: (...args) => handlersRef.current!.openOutput(...args),
            download: (...args) => handlersRef.current!.download(...args),
            useAsReference: kind === "image" ? (...args) => handlersRef.current!.useAsReference?.(...args) : undefined,
            makeVideo: kind === "image" && features.videoWorkbenchEnabled ? (...args) => handlersRef.current!.makeVideo?.(...args) : undefined,
            cancelTask: (...args) => handlersRef.current!.cancelTask(...args),
            retryTask: (...args) => handlersRef.current!.retryTask(...args),
            reuse: (...args) => handlersRef.current!.reuse(...args),
            copyPrompt: (...args) => handlersRef.current!.copyPrompt(...args),
            downloadAll: (...args) => handlersRef.current!.downloadAll(...args),
            cancelBatch: (...args) => handlersRef.current!.cancelBatch(...args),
            retryFailed: (...args) => handlersRef.current!.retryFailed(...args),
            resume: (...args) => handlersRef.current!.resume(...args),
            dismiss: (...args) => handlersRef.current!.dismiss(...args),
            visible: (...args) => handlersRef.current!.visible(...args),
            measure: (...args) => handlersRef.current!.measure(...args),
        }),
        [features.videoWorkbenchEnabled, kind],
    );

    const viewerBatch = viewer ? galleryBatches.find((batch) => batch.key === viewer.batchKey) || null : null;
    const viewerOutput = viewerBatch?.outputs.find((output) => output.key === viewer?.outputKey);
    const viewerDetail = viewerOutput ? details[viewerOutput.taskId] : undefined;
    const favoriteKeySet = useMemo(() => new Set(favoriteKeys), [favoriteKeys]);
    const selectedBatch = selectedBatchKey ? galleryBatches.find((batch) => batch.key === selectedBatchKey) || null : null;
    const effectiveSelectedOutputKey = selectedBatch && selectedBatch.outputs.length ? (selectedBatch.outputs.some((item) => item.key === selectedOutputKey) ? selectedOutputKey : selectedBatch.outputs[0].key) : null;

    useEffect(() => {
        if (selectedBatch) handlersRef.current?.visible(selectedBatch.key);
    }, [selectedBatch]);

    // ---------- 文案与汇总 ----------
    const unit = kind === "image" ? "张" : "条";
    const estimateLabel = !creditsEnabled
        ? ""
        : estimate.credits !== null
          ? `${estimate.estimated || estimate.tone !== "quote" ? "预估" : "预计"} ${estimate.credits.toLocaleString("zh-CN", { maximumFractionDigits: 6 })} 积分`
          : estimate.tone === "loading"
            ? "正在计算积分"
            : estimate.tone === "usage"
              ? "按实际用量结算"
              : "报价暂不可用";
    const countHint =
        kind === "image"
            ? plan.length > 1
                ? `模型单次最多 ${maxOutputsPerTask} 张，将拆成 ${plan.length} 个任务并行生成`
                : requestedCount > 1
                  ? `一个任务一次出 ${requestedCount} 张`
                  : `最多 ${batchLimit} 张`
            : requestedCount > 1
              ? `并行提交 ${requestedCount} 个任务，每条独立生成`
              : `最多 ${batchLimit} 条`;
    const limitHint = requestedCount >= batchLimit && batchLimit < (kind === "image" ? 12 : 8) ? `账号同时最多 ${activeTaskLimit} 个任务` : "";
    const hasSpecIssue = Boolean(settingsError);
    const queueCollapsed = mobileTab !== "queue" && (queuePreference ?? narrowDesktop);
    const promptQuestion = kind === "image" ? (hasReferenceImage ? "想改哪里？" : "你想画什么？") : hasReferenceImage ? "想让画面怎么动？" : "描述一小段会发生的事";

    const handleInsertMention = (reference: WorkbenchReference) => {
        const label = promptReferences.find((item) => item.id === reference.id)?.label || reference.name;
        const token = `@${label} `;
        setSelectedBatchKey(null);
        if (mentionActionsRef.current?.insertTextAtSelection(token)) return;
        setPrompt((current) => (current.trim() ? `${current.trimEnd()} ${token}` : token));
    };

    const handleSaveCurrentPrompt = () => {
        if (!prompt.trim()) {
            message.warning("请先填写画面描述再保存");
            return;
        }
        setSavedPrompts(saveWorkbenchPrompt(userId, kind, { title: tool?.name, prompt }));
        message.success("已保存到「我的常用提示词」");
    };

    const handleToggleQueueCollapse = () => {
        if (mobileTab === "queue") {
            setMobileTab("compose");
            return;
        }
        const next = !queueCollapsed;
        setQueuePreference(next);
        saveQueueCollapsed(userId, next);
    };

    const handleToggleFavorite = (batchKey: string) => {
        const next = toggleFavoriteBatchKey(userId, kind, batchKey);
        setFavoriteKeys(next);
        message.success(next.includes(batchKey) ? "已加入收藏" : "已取消收藏");
    };

    const confirmDeleteBatch = (batch: GalleryBatch, title: string) => {
        modal.confirm({
            title: `删除「${title}」的生成记录？`,
            content: "这条记录会从任务队列和收藏中移除。已生成的素材文件会保留。",
            okText: "删除记录",
            cancelText: "取消",
            okButtonProps: { danger: true },
            onOk: async () => {
                if (localBatchesRef.current.some((item) => `batch:${item.id}` === batch.key && item.submitting)) {
                    message.warning("请等任务提交完成后再删除");
                    return;
                }
                try {
                    if (batch.tasks.length) {
                        const { deletedTaskIds } = await deleteWorkbenchHistory(kind, batch.tasks[0].id);
                        const deleted = new Set(deletedTaskIds);
                        setTasks((current) => current.filter((task) => !deleted.has(task.id)));
                    }
                    setLocalBatches((current) => current.filter((item) => `batch:${item.id}` !== batch.key));
                    setFavoriteKeys(removeFavoriteBatchKey(userId, kind, batch.key));
                    setSelectedBatchKey((current) => (current === batch.key ? null : current));
                    if (selectedBatchKey === batch.key) setSelectedOutputKey(null);
                    setViewer((current) => (current?.batchKey === batch.key ? null : current));
                    void loadTasks();
                    message.success("已删除记录");
                } catch (error) {
                    message.error(errorMessage(error, "删除记录失败，请重试"));
                }
            },
        });
    };

    const specControls =
        kind === "image" && imageProfile ? (
            <>
                <ImageSizePicker profile={imageProfile} size={ratio} quality={quality} imageResolution={imageResolution} declaredSizeOptions ratioHint={(value) => workbenchRatioUsage("image", value)} onChange={updateImageSettings} />
                {imageProfile.quality.supported && !imageResolutionUsesQuality(imageProfile) && imageProfile.quality.values.length > 1 ? (
                    <ChoiceChips
                        label="画质"
                        value={quality}
                        options={imageProfile.quality.values.map((value) => ({ value, label: imageQualityLabel(value) }))}
                        onChange={(value) => {
                            setQuality(value);
                            rememberImageSettings({ quality: value });
                        }}
                    />
                ) : null}
            </>
        ) : videoProfile ? (
            <>
                {videoProfile.durationSupported !== false ? (
                    <VideoDurationSlider
                        key={selectedModel}
                        duration={videoProfile.duration}
                        value={seconds}
                        onChange={(value) => {
                            setSeconds(value);
                            rememberVideoSettings({ seconds: value });
                        }}
                    />
                ) : null}
                {videoProfile.ratios.length ? (
                    <ChoiceChips
                        label="画幅"
                        value={ratio}
                        options={videoRatioOptions(videoProfile.ratios)}
                        columns={videoProfile.ratios.length <= 4 ? videoProfile.ratios.length : 3}
                        onChange={(value) => {
                            setRatio(value);
                            rememberVideoSettings({ ratio: value });
                        }}
                    />
                ) : null}
                {videoProfile.resolutions.length ? (
                    <ChoiceChips
                        label="清晰度"
                        value={videoQuality}
                        options={videoProfile.resolutions.map((value) => ({ value: value.replace(/p$/i, ""), label: value }))}
                        onChange={(value) => {
                            setVideoQuality(value);
                            rememberVideoSettings({ videoQuality: value });
                        }}
                    />
                ) : null}
                <SwitchRow
                    items={[
                        ...(videoProfile.generateAudio.supported
                            ? [{ key: "audio", label: "生成音频", detail: "同步生成环境音或配乐", checked: config.videoGenerateAudio === "true", onChange: (value: boolean) => updateConfig("videoGenerateAudio", String(value)) }]
                            : []),
                        ...(videoProfile.watermark.supported ? [{ key: "watermark", label: "添加水印", checked: config.videoWatermark === "true", onChange: (value: boolean) => updateConfig("videoWatermark", String(value)) }] : []),
                    ]}
                />
            </>
        ) : null;

    const specPopoverContent = selectedModel ? (
        <div className="wb-spec-content">
            <MediaSettingsNotice
                config={composerConfig}
                capability={kind}
                onChange={(field, value) => {
                    if (field === "size") {
                        setRatio(value);
                        kind === "image" ? rememberImageSettings({ ratio: value }) : rememberVideoSettings({ ratio: value });
                    } else if (field === "quality") {
                        setQuality(value);
                        rememberImageSettings({ quality: value });
                    } else if (field === "imageResolution") {
                        setImageResolution(value);
                        rememberImageSettings({ imageResolution: value });
                    } else if (field === "videoSeconds") {
                        setSeconds(value);
                        rememberVideoSettings({ seconds: value });
                    } else if (field === "vquality") {
                        setVideoQuality(value);
                        rememberVideoSettings({ videoQuality: value });
                    } else updateConfig(field as keyof typeof config, value);
                }}
            />
            {specControls}
            <div className="wb-field">
                <div className="wb-field-head">
                    <span className="wb-field-label">生成数量</span>
                    <small>{limitHint ? `${countHint} · ${limitHint}` : countHint}</small>
                </div>
                <CountStepper kind={kind} value={requestedCount} max={batchLimit} onChange={setCount} />
            </div>
        </div>
    ) : (
        <p className="wb-muted-note">请先选择可用的{kindLabel}模型</p>
    );

    const imageSummary = useMemo(() => {
        if (kind !== "image" || !imageProfile) return "";
        // 有些模型用像素尺寸或画质表示分辨率，摘要须和尺寸面板选中的档位一致。
        const usesQuality = imageResolutionUsesQuality(imageProfile);
        const tier = imageProfile.resolution.supported
            ? imageResolution
            : usesQuality
              ? imageResolutionTiers(imageProfile).find((value) => imageQualityForTier(imageProfile, value) === quality)
              : imageProfile.size.parameter === "size"
                ? imageSizePresets(imageProfile).find((item) => item.size === ratio)?.tier
                : undefined;
        return workbenchParameterSummary(
            "image",
            {
                size: imageProfile.size.parameter !== "none" ? ratio : undefined,
                imageResolution: tier,
                quality: imageProfile.quality.supported && !usesQuality ? quality : undefined,
            },
            requestedCount,
        ).join(" · ");
    }, [imageProfile, imageResolution, kind, quality, ratio, requestedCount]);
    const videoSummary = [
        ratio === "adaptive" ? "自适应" : ratio,
        videoProfile?.resolutions.length ? (/^\d+$/.test(videoQuality) ? videoQuality + "p" : videoQuality) : "",
        videoProfile?.durationSupported !== false ? seconds + "s" : "",
        requestedCount > 1 ? requestedCount + " 条" : "",
    ]
        .filter(Boolean)
        .join(" · ");
    const specSummary = kind === "image" ? imageSummary : videoSummary;
    const changeModel = (value: string) => {
        updateConfig(kind === "image" ? "imageModel" : "videoModel", value);
        updateConfig("model", value);
    };
    const openDirector = () => {
        if (handoffLoading || incomingResourceId || references.some((item) => item.uploading || item.error || !item.resourceId)) {
            message.info("请等待素材上传完成或移除失效的素材");
            return;
        }
        showDirector(Boolean(director));
    };
    const initialImages = references.flatMap(({ kind, resourceId, name, slotKey }) => {
        if (kind !== "image" || !resourceId) return [];
        const source = referenceSources.find((item) => slotKey === "__starter_" + item.key);
        return [{ resourceId, name, ...(source?.media === "image" ? { role: source.label } : {}) }];
    });
    const incomingConflict = Boolean(director && (tool || (!sameSource && ((prompt.trim() && prompt.trim() !== director.prompt.trim()) || references.some((item, i) => item.kind !== "image" || item.resourceId !== director.images[i]?.resourceId)))));

    const modelSlot = models.length ? (
        <ModelPicker
            config={config}
            value={selectedModel}
            capability={capability}
            requirements={pickerRequirements}
            variant="creation"
            fullWidth
            className="creation-model-picker wb-model-picker"
            showSelectedPrice={false}
            showOptionPrices
            compactLabel
            onChange={changeModel}
            placeholder={`选择${kindLabel}模型`}
        />
    ) : (
        <div className="wb-inline-error">
            <span>暂无可用模型</span>
            <a href="/settings?section=models" target="_blank" rel="noreferrer">
                去设置
            </a>
        </div>
    );

    const draftSummary = tool?.name || (prompt.trim() ? prompt.replace(/\s+/g, " ").trim().slice(0, 18) : references.length ? `已加 ${references.length} 个素材` : "");

    return (
        <WorkspacePage fluid scroll={false} className="wb-page">
            <div className="wb-shell" data-kind={kind} data-mobile-tab={mobileTab} data-queue-collapsed={queueCollapsed ? "true" : "false"}>
                <div className="wb-mobile-tabs">
                    <SegmentedControl<"compose" | "stage" | "queue">
                        block
                        ariaLabel="切换创作、预览与任务队列"
                        value={mobileTab}
                        onChange={setMobileTab}
                        options={[
                            { value: "compose", label: "创作" },
                            { value: "stage", label: "预览" },
                            { value: "queue", label: "任务队列" },
                        ]}
                    />
                </div>
                <aside className="wb-composer" aria-label={`${kindLabel}创作面板`} onPasteCapture={handlePaste}>
                    <header className="wb-composer-head">
                        <div className="wb-composer-head-left">
                            <h1 className="wb-composer-title">AI {kindLabel}</h1>
                            {tool ? (
                                <span className="wb-active-scene-pill" title={tool.name}>
                                    <button type="button" className="wb-active-scene-name" onClick={() => setLibraryOpen(true)}>
                                        {tool.name}
                                    </button>
                                    <button type="button" className="wb-active-scene-clear" aria-label="取消套用当前场景" onClick={() => chooseTool(null)}>
                                        <X />
                                    </button>
                                </span>
                            ) : commerceEntry ? (
                                <button
                                    type="button"
                                    className="wb-chip"
                                    onClick={() => {
                                        const params = new URLSearchParams(searchParams);
                                        params.delete("context");
                                        setSearchParams(params, { replace: true });
                                    }}
                                >
                                    商品营销 <X aria-label="退出商品营销" />
                                </button>
                            ) : null}
                        </div>
                        <div className="wb-composer-head-actions">
                            <Button size="small" type="text" onClick={() => setLibraryOpen(true)}>
                                模板
                            </Button>
                            <Tooltip title="清空当前草稿并新建">
                                <button
                                    type="button"
                                    className="wb-new-btn"
                                    onClick={() => {
                                        if (references.length || prompt.trim() || tool) {
                                            modal.confirm({
                                                title: `新建${kindLabel}？`,
                                                content: kind === "image" ? "将清空当前图片草稿，素材库和历史作品会保留。" : "将清空当前视频草稿。素材库和编导草稿会保留。",
                                                okText: "新建",
                                                cancelText: "取消",
                                                onOk: resetComposer,
                                            });
                                        } else resetComposer();
                                    }}
                                >
                                    <Plus />
                                    <span>新建</span>
                                </button>
                            </Tooltip>
                        </div>
                    </header>

                    <div className="wb-composer-body">
                        <ComposerCard
                            kind={kind}
                            tool={tool}
                            commerce={commerce}
                            preset={preset}
                            references={references}
                            unslottedLimit={unslottedLimit}
                            availableMedia={availableMedia}
                            prompt={prompt}
                            maxChars={promptMaxChars}
                            onOpenPicker={(slotKey, acceptOverride) => setAssetPicker({ slotKey, acceptOverride })}
                            onDropFiles={(files, slotKey) => void addFiles(files, slotKey)}
                            onRemoveRef={removeReference}
                            onClearRefs={clearReferences}
                            onChoosePreset={choosePreset}
                            onInsertMention={handleInsertMention}
                            onSavePrompt={handleSaveCurrentPrompt}
                            onOpenSavedPrompts={() => setSavedPromptsOpen(true)}
                            onOpenExpanded={() => setExpandedEditorOpen(true)}
                            onOpenAiAssist={() => setAiAssistOpen(true)}
                            onOpenDirector={kind === "video" ? openDirector : undefined}
                            onUseExample={(example) => {
                                setPrompt(example.slice(0, promptMaxChars));
                                setSelectedBatchKey(null);
                            }}
                            editor={
                                <div className="wb-compose-editor">
                                    <strong className="sr-only">{promptQuestion}</strong>
                                    <CanvasResourceMentionTextarea
                                        aria-label={promptQuestion}
                                        actionsRef={mentionActionsRef}
                                        className="wb-prompt-input"
                                        containerClassName="wb-prompt-editor"
                                        value={prompt}
                                        references={promptReferences}
                                        onChange={(nextValue) => {
                                            setPrompt(nextValue);
                                            if (selectedBatchKey !== null) setSelectedBatchKey(null);
                                        }}
                                        onSubmit={() => void submit()}
                                        sendOnEnter={false}
                                        style={{ color: "var(--wb-ink)" }}
                                        placeholder={
                                            kind === "image"
                                                ? hasReferenceImage
                                                    ? "描述想修改的地方，用 @ 引用参考图。例如把 @图片1 的背景换成草地，保留人物的样子"
                                                    : "描述你想要的画面，或点击下方「帮我写」。例如画一只趴在窗台晒太阳的橘猫"
                                                : "输入视频脚本，用 @ 引用素材，或点击下方「智能编导」帮你写脚本"
                                        }
                                        maxLength={promptMaxChars}
                                    />
                                </div>
                            }
                        />
                    </div>

                    <div className="wb-composer-dock">
                        {director && !directorOpen && !handoffLoading && !incomingResourceId && (
                            <DirectorImport
                                key={location.key}
                                draft={director}
                                profile={settingsReady && selectedModel && settingsModel === selectedModel ? videoProfile : undefined}
                                occupied={incomingConflict}
                                otherMedia={retainedMedia}
                                modelIssue={pendingModelIssue}
                                onDismiss={dismissDirector}
                                onEdit={() => showDirector(true)}
                                suggestedModel={replacement ? modelDisplayName(config, replacement) : undefined}
                                onSwitchModel={replacement ? () => changeModel(replacement) : undefined}
                                onApply={(items) => {
                                    const next = items.map((item, index) => {
                                        const source = referenceSources.find((source) => source.label === director.images[index]?.role);
                                        return { ...item, id: createClientUUID(), progress: 100, uploading: false, ...(source ? { slotKey: "__starter_" + source.key } : {}) };
                                    });
                                    referencesRef.current.filter((item) => !retainedMedia.includes(item)).forEach(revokeReferencePreview);
                                    setReferences([...next, ...retainedMedia]);
                                    setSourceDraft(undefined);
                                    setPrompt(director.prompt);
                                    const duration = videoProfile?.durationSupported !== false ? String(director.seconds) : seconds;
                                    setSeconds(duration);
                                    setRatio(director.ratio);
                                    rememberVideoSettings({ seconds: duration, ratio: director.ratio });
                                    setTool(null);
                                    setPreset(null);
                                    setPresetPending(null);
                                    setCount(1);
                                    setSelectedBatchKey(null);
                                    setSelectedOutputKey(null);
                                    setMobileTab("compose");
                                    setStageTab("preview");
                                    const params = new URLSearchParams(searchParams);
                                    params.delete("tool");
                                    params.delete("preset");
                                    params.delete("context");
                                    setSearchParams(params, { replace: true, state: null });
                                    message.success(`脚本已填入 · ${items.length} 张图${videoProfile?.durationSupported === false ? "" : " · " + duration + " 秒"} · ${director.ratio}`);
                                }}
                            />
                        )}
                        {incomingResourceId ? (
                            <div className="wb-handoff-status">
                                <span role="status">{!selectedModel || referenceLimitFor("image") === 0 ? "有一张带入的图片待添加" : "正在带入图片…"}</span>
                                <Button
                                    size="small"
                                    type="text"
                                    onClick={() => {
                                        const params = new URLSearchParams(searchParams);
                                        params.delete("ref");
                                        setSearchParams(params, { replace: true });
                                    }}
                                >
                                    移除
                                </Button>
                            </div>
                        ) : null}
                        <div className="wb-settings-row">
                            <div className="wb-dock-model">
                                <span className="wb-capsule-kicker">模型</span>
                                {modelSlot}
                            </div>
                            {selectedModel && <ComposerParamBar kind={kind} open={specOpen} onOpenChange={setSpecOpen} specSummary={specSummary} hasSpecIssue={hasSpecIssue} specPopoverContent={specPopoverContent} />}
                        </div>
                        <ComposerFooter
                            kind={kind}
                            count={requestedCount}
                            taskCount={plan.length}
                            estimate={director ? "" : estimateLabel}
                            busy={busy}
                            disabled={Boolean(director || (promptRequired && !prompt.trim()))}
                            disabledReason={handoffLoading ? "正在带入图片" : disabledReason || (incomingResourceId ? "正在带入图片" : undefined)}
                            onSubmit={() => void submit()}
                        />
                    </div>
                </aside>

                <WorkbenchStage
                    kind={kind}
                    freeCreation={freeCreation?.kind === kind ? freeCreation : undefined}
                    stageTab={stageTab}
                    onStageTabChange={setStageTab}
                    guide={{
                        prompt,
                        references,
                        settings: selectedModel ? specSummary : "请先配置模型",
                        count: requestedCount,
                        issue: disabledReason,
                        onAdd: guideSlot ? () => setAssetPicker({ slotKey: guideSlot.key }) : availableMedia.length && !tool?.inputContract?.slots.length ? () => setAssetPicker({}) : undefined,
                        onEdit: () => setExpandedEditorOpen(true),
                        onSettings: () => {
                            setMobileTab("compose");
                            setSpecOpen(Boolean(selectedModel));
                        },
                        onAssist: kind === "video" ? openDirector : () => setAiAssistOpen(true),
                    }}
                    tools={tools}
                    selectedTool={tool}
                    directoryLoading={directoryLoading}
                    directoryError={directoryError}
                    onRetryDirectory={() => loadDirectory()}
                    onChooseTool={chooseTool}
                    batches={galleryBatches}
                    selectedBatch={selectedBatch}
                    selectedOutputKey={effectiveSelectedOutputKey}
                    onSelectBatch={(key) => {
                        setSelectedBatchKey(key);
                        setSelectedOutputKey(null);
                    }}
                    onSelectOutputKey={setSelectedOutputKey}
                    favoriteKeys={favoriteKeySet}
                    onToggleFavorite={handleToggleFavorite}
                    actions={galleryActions}
                    busyTaskIds={busyTaskIds}
                    onNewDraft={() => {
                        setSelectedBatchKey(null);
                        setSelectedOutputKey(null);
                        setStageTab("preview");
                        setMobileTab("compose");
                    }}
                />

                <WorkbenchQueue
                    kind={kind}
                    batches={galleryBatches}
                    loading={tasksLoading}
                    collapsed={queueCollapsed}
                    onToggleCollapse={handleToggleQueueCollapse}
                    selectedBatchKey={selectedBatchKey}
                    onSelectBatch={(key) => {
                        setSelectedBatchKey(key);
                        setSelectedOutputKey(null);
                        setStageTab("preview");
                        if (key) setMobileTab("stage");
                        else setMobileTab("compose");
                    }}
                    filter={filter}
                    onFilterChange={setFilter}
                    query={query}
                    onQueryChange={setQuery}
                    onRefresh={() => {
                        detailFailedRef.current.clear();
                        setDetailErrors(new Set());
                        void loadTasks();
                    }}
                    favoriteKeys={favoriteKeySet}
                    onToggleFavorite={handleToggleFavorite}
                    onDeleteBatch={confirmDeleteBatch}
                    onReuse={galleryActions.reuse}
                    onVisible={galleryActions.visible}
                    hasActiveToolOrDraft={Boolean(tool || prompt.trim() || references.length)}
                    draftTitle={draftSummary || "新创作引导"}
                    historyCapped={tasks.length >= 100}
                />
            </div>

            {directorOpen && userId && !handoffLoading && !incomingResourceId && (
                <Suspense
                    fallback={
                        <div className="wb-director-loading" role="status">
                            正在打开智能编导…
                        </div>
                    }
                >
                    <DirectorStudio
                        userId={userId}
                        initial={
                            reviewTransfer && director
                                ? { images: director.images, idea: director.prompt, seconds: director.seconds, ratio: director.ratio, preview: true }
                                : !prompt.trim() && !initialImages.length
                                  ? undefined
                                  : { images: initialImages, idea: prompt, seconds: videoSettingsTouched ? Number(seconds) : 15, ratio: videoSettingsTouched ? ratio : "9:16" }
                        }
                        videoProfile={selectedModel ? videoProfile : undefined}
                        otherMedia={retainedMedia}
                        onApply={closeDirector}
                        onClose={() => closeDirector()}
                    />
                </Suspense>
            )}
            <SceneLibraryModal
                open={libraryOpen}
                freeCreation={freeCreation?.kind === kind ? freeCreation : undefined}
                kind={kind}
                tools={tools}
                loading={directoryLoading}
                error={directoryError}
                selectedId={tool?.id}
                initialCategory={commerceEntry ? "ecommerce" : undefined}
                onRetry={() => loadDirectory()}
                onClose={() => setLibraryOpen(false)}
                onChoose={chooseTool}
            />

            <WorkbenchAiAssistModal
                open={aiAssistOpen}
                kind={kind}
                tool={tool}
                commerce={commerce}
                references={labeledReferences}
                currentPrompt={prompt}
                maxChars={promptMaxChars}
                config={config}
                onClose={() => setAiAssistOpen(false)}
                onApply={(nextPrompt) => {
                    setPrompt(nextPrompt);
                    setSelectedBatchKey(null);
                    setStageTab("preview");
                    message.success("已填入描述");
                }}
            />

            <SavedPromptsModal
                open={savedPromptsOpen}
                kind={kind}
                items={savedPrompts}
                onClose={() => setSavedPromptsOpen(false)}
                onApply={(nextPrompt) => {
                    setPrompt(nextPrompt);
                    setSelectedBatchKey(null);
                    message.success("已套用常用提示词");
                }}
                onDelete={(id) => {
                    setSavedPrompts(deleteWorkbenchPrompt(userId, kind, id));
                    message.success("已移除该条提示词");
                }}
            />

            <ExpandedPromptModal
                open={expandedEditorOpen}
                kind={kind}
                prompt={prompt}
                maxChars={promptMaxChars}
                references={labeledReferences}
                promptReferences={promptReferences}
                onChange={(nextValue) => {
                    setPrompt(nextValue);
                    if (selectedBatchKey !== null) setSelectedBatchKey(null);
                }}
                onCopy={() => void copyText(prompt)}
                onClose={() => setExpandedEditorOpen(false)}
            />

            <WorkbenchViewer
                kind={kind}
                batch={viewerBatch}
                outputKey={viewer?.outputKey || null}
                detail={viewerDetail}
                presetName={viewerDetail ? workbenchTaskSnapshot(viewerDetail)?.presetName : undefined}
                onNavigate={(output) => {
                    setViewer((current) => (current ? { ...current, outputKey: output.key } : current));
                    requestDetails([{ id: output.taskId, version: viewerBatch?.tasks.find((task) => task.id === output.taskId)?.updatedAt }]);
                }}
                onClose={() => setViewer(null)}
                onDownload={(output) => viewerBatch && galleryActions.download(output, viewerBatch)}
                onUseAsReference={kind === "image" ? (output) => void useAsReference(output) : undefined}
                onMakeVideo={kind === "image" && features.videoWorkbenchEnabled ? makeVideo : undefined}
                onReuse={(task) => viewerBatch && void restoreBatch(viewerBatch, task)}
                onCopyPrompt={(text) => void copyText(text)}
            />

            {assetPicker ? (
                <Suspense fallback={null}>
                    <WorkbenchAssetPicker
                        open
                        accept={(() => {
                            const slot = tool?.inputContract?.slots.find((item) => item.key === assetPicker.slotKey);
                            if (slot) return slot.mediaTypes;
                            const supported = kind === "image" ? (["image"] as const) : (["image", "video", "audio"] as const).filter((mediaKind) => referenceLimitFor(mediaKind) > 0);
                            if (assetPicker.acceptOverride?.length) {
                                const filtered = assetPicker.acceptOverride.filter((mediaKind) => (supported as readonly MediaKind[]).includes(mediaKind));
                                if (filtered.length) return filtered;
                            }
                            return supported;
                        })()}
                        maxCount={(() => {
                            const slot = tool?.inputContract?.slots.find((item) => item.key === assetPicker.slotKey);
                            if (slot) return Math.max(0, slot.maxCount - references.filter((item) => item.slotKey === slot.key).length);
                            const only = assetPicker.acceptOverride?.length === 1 ? assetPicker.acceptOverride[0] : undefined;
                            if (only) return Math.max(0, referenceLimitFor(only) - references.filter((item) => item.kind === only).length);
                            return Math.max(0, unslottedLimit - references.length);
                        })()}
                        slotName={tool?.inputContract?.slots.find((item) => item.key === assetPicker.slotKey)?.name || (assetPicker.acceptOverride?.length === 1 && assetPicker.acceptOverride[0] === "image" ? "参考图" : undefined)}
                        onClose={() => setAssetPicker(null)}
                        onPick={(items) => void addResourceReferences(items, assetPicker.slotKey)}
                        onUploadFiles={(files) => void addFiles(files, assetPicker.slotKey)}
                    />
                </Suspense>
            ) : null}

            <AppModal
                title="描述里已有内容"
                open={Boolean(presetPending)}
                onCancel={() => setPresetPending(null)}
                footer={[
                    <Button key="cancel" onClick={() => setPresetPending(null)}>
                        返回
                    </Button>,
                    <Button key="append" onClick={() => applyPreset("append")}>
                        追加到末尾
                    </Button>,
                    <Button key="replace" type="primary" onClick={() => applyPreset("replace")}>
                        替换
                    </Button>,
                ]}
            >
                {presetPending ? <p className="wb-modal-copy">将应用“{presetPending.name}”模板。可以替换当前描述，也可以追加到末尾。</p> : null}
            </AppModal>
        </WorkspacePage>
    );
}

export default function ImageWorkbenchPage() {
    return <WorkbenchPage kind="image" />;
}

export function VideoWorkbenchPage() {
    return <WorkbenchPage kind="video" />;
}
