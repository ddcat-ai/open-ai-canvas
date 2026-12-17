import { App } from "antd";
import { historyChanges, HISTORY_PAGE_SIZE, isGalleryProject, mergeHistory, removedHistory, SUMMARY_PAGE_SIZE } from "./replication-history";
import type { EcommerceWorkRemix } from "@/services/api/canvas-templates";
import { useBlocker } from "react-router";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { createClientUUID } from "@/lib/client-id";
import { modelCapabilityConfigFor, normalizeVideoValue } from "@/lib/model-capabilities";
import { getResource, resourceFileUrl, uploadResourceFile } from "@/services/api/resources";
import {
    addVideoReplicationAsset,
    getReplicationExecution,
    approveReplicationExecution,
    cancelVideoReplication,
    createVideoReplicationProject,
    deleteVideoReplicationAsset,
    deleteVideoReplicationProject,
    getVideoReplicationConfig,
    getVideoReplicationProject,
    importVideoReplicationLinkStream,
    listVideoReplicationGallery,
    listVideoReplicationProjects,
    pauseVideoReplication,
    startVideoReplication,
    retryViralVideoSegment,
    updateVideoReplicationProject,
    type VideoReplicationAsset,
    type VideoReplicationParameters,
    type VideoReplicationRegion,
    type VideoReplicationProject,
    type VideoReplicationPublicConfig,
    type VideoReplicationTarget,
    type VideoLinkProgress,
} from "@/services/api/video-replication";
import { ApiError } from "@/services/api/request";
import { logicalModelIDForConfig, modelDisplayName, modelOptionName, resolveModelChannel, selectableModelsByCapability, useEffectiveConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";

import { prepareVideoFaceReferences } from "./face-reference";
import { useProductIdentification } from "./use-product-identification";
import { rememberGenerationStart } from "./replication-attempt";
import { quoteReplicationTasks } from "./replication-quote";
import { replicationReferenceCapacity, replicationReferenceTotalLimit } from "./replication-reference-capacity";
import { clearReplicationSubmission, loadReplicationSubmission, saveReplicationSubmission } from "./replication-submission";
import { bindMaterialMention, compileMaterialMentions, restoreMaterialMentions, type MaterialMention } from "./replication-mentions";
import { draftImages, draftVideo, loadVideoDraft, loadWorkspaceVideoDraft, reconcileCanvasVideoLinks, saveVideoDraft, type CanvasVideoLinks, type VideoDraft } from "./video-draft";
import { durationValues, estimateSegments, referenceClipSeconds, voiceReferenceReserveSeconds, wholeReplicationPlan, replicationReferenceMode, segmentSecondOptions } from "./replication-strategy";
import { commerceImageParameters } from "../workflow";
import { CATEGORY_TARGET, DANCE_KIND, REPLACE_KINDS, replaceKindConfig, replacementMaterialError, VOICE_SLOT, type AudioChoice, type EcommerceVideoFeature, type MaterialSlot, type ReplaceKind, type ReplaceKindConfig } from "./video-kinds";

/** 爆款策划上传位只挡异常数量（与后端 videoReplicationParamSanityMax 一致），真实上限按所选模型配置。 */
const MATERIAL_SANITY_MAX = 200;

export type DraftImage = { id: string; slot: string; category: MaterialSlot["category"]; resourceId: string; name: string; previewUrl: string; progress?: number; error?: string; durationMs?: number; canvasNodeId?: string };
export type VideoTrim = { startMs: number; endMs: number };
export type VideoRegions = { frameMs: number; boxes: VideoReplicationRegion[]; trackingId?: string; resourceId?: string; kind?: "product" | "person"; startMs?: number; endMs?: number; previewResourceId?: string };
export type DraftVideo = { selectionId?: string; resourceId: string; name: string; previewUrl: string; durationMs: number; width: number; height: number; projectId?: string; uploading?: boolean; progress?: number; sourceLabel?: string; canvasNodeId?: string };
/** 链接解析失败的说明；retryable 为 true 时显示「重试」。 */
export type LinkError = { message: string; retryable: boolean };

const ACTIVE = new Set(["analyzing", "generating", "composing"]);
export const VIDEO_SUBMITTING_STAGE = "正在提交生成任务";
/** 一键生成分析完成后等待提交生成任务的宽限期：替换音频时要先分离原片伴奏，服务端最长等 20 分钟。 */
const AUTO_SUBMIT_GRACE_MS = 30 * 60 * 1000;

const IMAGE_MAX_BYTES = 30 * 1024 * 1024;

type VideoMetadata = Partial<Pick<DraftVideo, "durationMs" | "width" | "height">>;

function videoMetadata(meta: VideoMetadata) {
    const positive = (value?: number) => (typeof value === "number" && Number.isFinite(value) && value > 0 ? value : 0);
    return { durationMs: Math.round(positive(meta.durationMs)), width: positive(meta.width), height: positive(meta.height) };
}

function fillVideoMetadata(video: DraftVideo, incoming: VideoMetadata): DraftVideo {
    const current = videoMetadata(video);
    const next = videoMetadata(incoming);
    const durationMs = current.durationMs || next.durationMs;
    const width = current.width || next.width;
    const height = current.height || next.height;
    return durationMs === video.durationMs && width === video.width && height === video.height ? video : { ...video, durationMs, width, height };
}

function errorText(error: unknown, fallback: string) {
    return error instanceof Error && error.message ? error.message : fallback;
}

type ProjectProgress = Pick<VideoReplicationProject, "status" | "stage" | "parameters" | "paused" | "updatedAt" | "analysis" | "outputs"> & Partial<Pick<VideoReplicationProject, "error">>;

/**
 * 一键生成在分析完成后、本次分析的成片出来之前，项目会暂时停在 analyzed（分离伴奏、提交生成任务、等待合成），
 * 再次生成时还会暂时显示上一版成片的 completed。服务端没有后台轮询，项目进度靠读取项目时推进，
 * 这段时间必须继续轮询：否则卡片停在「尚未开始生成」或上一版成片，成片也要等刷新页面才会合成。
 * 超过宽限期仍没有新成片（自动提交被中断）时不再算进行中，卡片恢复「开始生成」按钮。
 */
export function isAutoRunPending(project: ProjectProgress) {
    const params = project.parameters;
    if (!params?.auto || params.confirmFirst || project.paused) return false;
    // 后台已经报错（自动提交失败等）：不再等待，卡片直接显示失败原因。
    if (project.error) return false;
    if (project.status !== "analyzed" && project.status !== "completed") return false;
    const updatedAt = Date.parse(project.updatedAt);
    const analyzedAt = Date.parse(project.analysis?.analyzedAt || "");
    if (!Number.isFinite(analyzedAt)) {
        // 爆款策划另建视频项目，脚本分析保留在来源项目里。
        return Boolean(params.viralSource) && project.status === "analyzed" && project.stage === VIDEO_SUBMITTING_STAGE && Date.now() - updatedAt < AUTO_SUBMIT_GRACE_MS;
    }
    // 本次分析之后已经出过成片（成功或失败）：这一轮已经结束，按项目原状态展示。
    if (project.outputs.some((output) => Date.parse(output.createdAt) >= analyzedAt)) return false;
    return Date.now() - Math.max(analyzedAt, Number.isFinite(updatedAt) ? updatedAt : 0) < AUTO_SUBMIT_GRACE_MS;
}

export function isActiveProject(project: ProjectProgress) {
    return ACTIVE.has(project.status) || isAutoRunPending(project);
}

export function isVideoGenerationStopped(project: Pick<VideoReplicationProject, "paused" | "pauseReason">) {
    return project.paused && project.pauseReason === "已暂停：进行中的镜头会继续完成，后续片段不再自动提交";
}

export function canCancelVideoGeneration(project: VideoReplicationProject, retry = false) {
    // Analysis cannot be interrupted by the task cancellation endpoint.
    return (
        project.status !== "analyzing" &&
        isActiveProject(project) &&
        (!isVideoGenerationStopped(project) || retry) &&
        (project.runs.some((run) => run.taskId && (run.status === "queued" || run.status === "running")) || project.outputs.some((output) => output.taskId && (output.status === "queued" || output.status === "running")))
    );
}

function readAudioDuration(file: File): Promise<number> {
    return new Promise((resolve) => {
        const url = URL.createObjectURL(file);
        const audio = document.createElement("audio");
        let done = false;
        const finish = (value: number) => {
            if (done) return;
            done = true;
            URL.revokeObjectURL(url);
            resolve(value);
        };
        audio.preload = "metadata";
        audio.onloadedmetadata = () => finish(Number.isFinite(audio.duration) ? Math.round(audio.duration * 1000) : 0);
        audio.onerror = () => finish(0);
        window.setTimeout(() => finish(0), 8000);
        audio.src = url;
    });
}

function readVideoMeta(file: File): Promise<{ durationMs: number; width: number; height: number }> {
    return new Promise((resolve) => {
        const url = URL.createObjectURL(file);
        const video = document.createElement("video");
        let done = false;
        const finish = (value: { durationMs: number; width: number; height: number }) => {
            if (done) return;
            done = true;
            URL.revokeObjectURL(url);
            resolve(value);
        };
        video.preload = "metadata";
        video.muted = true;
        video.onloadedmetadata = () => finish({ durationMs: Number.isFinite(video.duration) ? Math.round(video.duration * 1000) : 0, width: video.videoWidth, height: video.videoHeight });
        video.onerror = () => finish({ durationMs: 0, width: 0, height: 0 });
        window.setTimeout(() => finish({ durationMs: 0, width: 0, height: 0 }), 8000);
        video.src = url;
    });
}

/** 按参考视频的宽高比选最接近的可用比例；没有视频时用模型默认比例。 */
function nearestRatio(width: number, height: number, ratios: string[], fallback: string) {
    if (!width || !height || !ratios.length) return fallback;
    const target = width / height;
    let best = fallback;
    let bestDiff = Infinity;
    for (const ratio of ratios) {
        const [w, h] = ratio.split(":").map(Number);
        if (!w || !h) continue;
        const diff = Math.abs(Math.log(w / h / target));
        if (diff < bestDiff) {
            bestDiff = diff;
            best = ratio;
        }
    }
    return best;
}

/** 按用户缓存最近一次的作品列表（仅本次打开页面期间），切回商品视频时先展示再刷新。 */
const galleryCache = new Map<string, VideoReplicationProject[]>();

export function useEcommerceVideo(options?: { draftNamespace: string; identifyProducts?: boolean; onSubmitted?: (project: VideoReplicationProject) => void; canvasLinks?: CanvasVideoLinks; initialKind?: ReplaceKind }) {
    const workspace = options?.draftNamespace || "video";
    const { message, modal } = App.useApp();
    const config = useEffectiveConfig();
    const creditsEnabled = useUserStore((store) => store.features.creditsEnabled);

    const userId = useUserStore((store) => store.user?.id || "");
    const draftOwner = userId ? `${userId}:${workspace}` : "";
    // 刷新 / 切换页面后恢复草稿：已上传好的素材、参考视频与填写内容（只在首次挂载时读取一次）。
    const [initialDraft] = useState(() => loadWorkspaceVideoDraft(userId, workspace));
    const [nodeModel, setNodeModel] = useState(initialDraft?.model || "");
    const [feature, setFeature] = useState<EcommerceVideoFeature>(options?.canvasLinks ? "replace" : initialDraft?.feature || "replace");
    const [kind, setKind] = useState<ReplaceKind>(initialDraft?.kind || options?.initialKind || "product");
    const [images, setImages] = useState<DraftImage[]>(() => draftImages(initialDraft, createClientUUID));
    const [video, setVideo] = useState<DraftVideo | null>(() => draftVideo(initialDraft));
    const [linkText, setLinkText] = useState(initialDraft?.linkText || "");
    const [linkBusy, setLinkBusy] = useState(false);
    const [linkProgress, setLinkProgress] = useState<VideoLinkProgress | null>(null);
    const [linkError, setLinkError] = useState<LinkError | null>(null);
    const linkAbortRef = useRef<AbortController | null>(null);
    const [notes, setNotes] = useState(initialDraft?.notes || "");
    const [canvasLinkSnapshot, setCanvasLinkSnapshot] = useState<VideoDraft["canvasLinks"]>(initialDraft?.canvasLinks);
    const [mentions, setMentions] = useState<MaterialMention[]>(initialDraft?.mentions || []);
    const bindMention = useCallback(
        (label: string, resourceId: string, category: MaterialSlot["category"] | "reference_video") => {
            const binding = bindMaterialMention(mentions, label, resourceId, category);
            setMentions((current) => (current.some((item) => item.token === binding.token) ? current : [...current, binding]));
            return binding.token;
        },
        [mentions],
    );

    const [audio, setAudio] = useState<AudioChoice>(initialDraft?.audio || "keep");
    const [faceConsent, setFaceConsent] = useState(Boolean(initialDraft?.faceConsent));
    // 精准商品 / 精准人物：勾选「保留音乐和节奏」、口播开关；所有类型共用裁剪区间，精准类型可框选替换目标。
    const [keepMusic, setKeepMusic] = useState(initialDraft?.keepMusic ?? true);
    const [talking, setTalking] = useState(Boolean(initialDraft?.talking));
    const [trim, setTrim] = useState<VideoTrim | null>(initialDraft?.trim || null);
    const [trackedRegions, setRegions] = useState<VideoRegions | null>(initialDraft?.regions || null);
    const [ratio, setRatio] = useState(initialDraft?.ratio || "");
    const [resolution, setResolution] = useState(initialDraft?.resolution || "");
    const [submitting, setSubmitting] = useState(false);
    // 再次进入页面先展示上次加载的作品，后台再刷新，避免每次都等「正在加载作品」。
    const [projects, setProjects] = useState<VideoReplicationProject[]>(() => galleryCache.get(draftOwner) || []);
    const [loadingProjects, setLoadingProjects] = useState(() => !galleryCache.has(draftOwner));
    const [publicConfig, setPublicConfig] = useState<VideoReplicationPublicConfig | null>(null);
    const [publicConfigError, setPublicConfigError] = useState("");
    const [publicConfigLoading, setPublicConfigLoading] = useState(false);
    const publicConfigRequest = useRef<AbortController | null>(null);
    const [quoted, setEstimate] = useState<{ key: string; credits: number | null; label: string }>({ key: "", credits: null, label: "" });
    const submitInFlight = useRef(false);
    const regenerationInFlight = useRef(new Set<string>());
    const draftProjectRef = useRef<Promise<string> | null>(null);
    const ownerRef = useRef(draftOwner);
    ownerRef.current = draftOwner;

    const kindConfig: ReplaceKindConfig = feature === "dance" ? DANCE_KIND : replaceKindConfig(kind);
    const regions =
        feature === "replace" &&
        kindConfig.lock &&
        trackedRegions?.trackingId &&
        trackedRegions.boxes?.length &&
        trackedRegions.kind === kindConfig.lock &&
        trackedRegions.resourceId === video?.resourceId &&
        trackedRegions.startMs === (trim?.startMs || 0) &&
        trackedRegions.endMs === (trim?.endMs || video?.durationMs)
            ? trackedRegions
            : null;
    // 替换音频时多一个参考音色位（放在「声音」里），提交时与素材一起登记到项目。
    const rhythmUi = kindConfig.audio === "rhythm";
    const activeSlots = useMemo<MaterialSlot[]>(
        () =>
            feature === "viral"
                ? [
                      // 上传位只挡异常数量；真实上限按所选模型在后台的配置，超出时提交前提示「当前模型最多 N 张」。
                      { key: "viral-product", label: "商品图", category: "product_image", max: MATERIAL_SANITY_MAX, note: "" },
                      { key: "viral-reference", label: "分镜参考图", category: "viral_reference_image", max: MATERIAL_SANITY_MAX, note: "" },
                      { ...VOICE_SLOT, max: MATERIAL_SANITY_MAX },
                  ]
                : rhythmUi || audio === "replace"
                  ? [...kindConfig.slots, VOICE_SLOT]
                  : kindConfig.slots,
        [feature, audio, kindConfig.slots, rhythmUi],
    );

    // ---------- 草稿：输入变化后写入本地，刷新后恢复 ----------
    // 挂载时用户信息还没加载好：等拿到用户 ID 后先恢复草稿，再开始写入，避免空面板覆盖已有草稿。
    const [draftUser, setDraftUser] = useState(draftOwner);
    const visibleImages = useMemo(() => images.filter((image) => activeSlots.some((slot) => slot.key === image.slot && slot.category === image.category)), [images, activeSlots]);
    const hasProductImage = feature === "replace" && visibleImages.some((image) => (image.category === "product_image" || image.category === "apparel_image") && image.resourceId && !image.error);

    const activeIdentification = Boolean(userId && draftUser === draftOwner && workspace !== "script" && workspace !== "home" && feature === "replace" && options?.identifyProducts !== false);
    // Only the primary product image identifies the replacement. Details, packaging,
    // reverse views and unrelated image slots must not reset a user's correction.
    const primary = images.find((item) => !item.error && item.resourceId && (kind === "clothing" ? item.category === "apparel_image" && item.slot === "front" : item.category === "product_image" && item.slot === "product"));
    const apparel = kind === "clothing" || undefined;
    const precise = kind === "precise-product";
    const sourceRelevant = kind === "product" || kind === "clothing" || precise || (kind === "combination" && hasProductImage);
    const selected = precise ? regions : null;
    const sourceIdentification = useProductIdentification(
        draftOwner,
        video?.resourceId && !video.uploading && (!precise || selected)
            ? {
                  kind: "source",
                  resourceId: video.resourceId,
                  apparel,
                  ...(trim ? { trimStartMs: Math.round(trim.startMs), trimEndMs: Math.round(trim.endMs) } : {}),
                  ...(selected ? { regionFrameMs: Math.round(selected.frameMs), regions: selected.boxes } : {}),
              }
            : null,
        initialDraft?.subjectHint || "",
        initialDraft?.subjectHintCleared,
        activeIdentification && sourceRelevant,
    );
    const productIdentification = useProductIdentification(
        draftOwner,
        primary ? { kind: "product", resourceId: primary.resourceId, apparel } : null,
        initialDraft?.productName || "",
        initialDraft?.productNameCleared,
        activeIdentification && hasProductImage,
    );
    const { value: subjectHint, restore: setSubjectHint, cleared: subjectHintCleared } = sourceIdentification;
    const { value: productName, restore: setProductName, cleared: productNameCleared } = productIdentification;
    const identifyingProducts = sourceIdentification.pending || productIdentification.pending;

    useEffect(() => {
        if (draftUser === draftOwner) return;
        const draft = loadWorkspaceVideoDraft(userId, workspace);
        setCanvasLinkSnapshot(draft?.canvasLinks);
        linkAbortRef.current?.abort();
        linkAbortRef.current = null;
        draftProjectRef.current = null;
        setLinkBusy(false);
        setLinkProgress(null);
        setLinkError(null);
        setFeature(draft?.feature || "replace");
        setKind(draft?.kind || "product");
        setImages(draftImages(draft, createClientUUID));
        setVideo(draftVideo(draft));
        setLinkText(draft?.linkText || "");
        setNotes(draft?.notes || "");
        setMentions(draft?.mentions || []);

        setSubjectHint(draft?.subjectHint || "", draft?.subjectHintCleared);
        setProductName(draft?.productName || "", draft?.productNameCleared);
        setAudio(draft?.audio || "keep");
        setKeepMusic(draft?.keepMusic ?? true);
        setTalking(Boolean(draft?.talking));
        setFaceConsent(Boolean(draft?.faceConsent));
        setTrim(draft?.trim || null);
        setRegions(draft?.regions || null);
        setRatio(draft?.ratio || "");
        setResolution(draft?.resolution || "");
        setNodeModel(draft?.model || "");
        setDraftUser(draftOwner);
    }, [draftUser, draftOwner, userId, workspace, setSubjectHint, setProductName]);
    useEffect(() => {
        if (!options?.canvasLinks || !userId || draftUser !== draftOwner) return;
        const next = reconcileCanvasVideoLinks(options.canvasLinks, kindConfig.slots, kind, { images, video, notes, snapshot: canvasLinkSnapshot }, createClientUUID);
        if (!next) return;
        setCanvasLinkSnapshot(next.snapshot);
        setImages(next.images);
        setNotes(next.notes);
        if (next.video !== video) {
            setVideo(next.video);
            setTrim(null);
            setRegions(null);
        }
    }, [options?.canvasLinks, userId, draftOwner, draftUser, kindConfig.slots, kind, images, video, notes, canvasLinkSnapshot]);
    useEffect(() => {
        if (!userId || draftUser !== draftOwner) return;
        const persist = () => {
            saveVideoDraft(draftOwner, {
                model: nodeModel,
                canvasLinks: canvasLinkSnapshot,
                feature,
                kind,
                images: images.filter((image) => image.resourceId && !image.error).map(({ slot, category, resourceId, name, durationMs, canvasNodeId }) => ({ slot, category, resourceId, name, durationMs, canvasNodeId })),
                video: video?.resourceId ? { resourceId: video.resourceId, name: video.name, durationMs: video.durationMs, width: video.width, height: video.height, projectId: video.projectId, canvasNodeId: video.canvasNodeId } : null,
                linkText,
                notes,
                mentions,

                subjectHint,
                productName,
                subjectHintCleared,
                productNameCleared,
                audio,
                keepMusic,
                talking,
                faceConsent,
                trim,
                regions,
                ratio,
                resolution,
            });
        };
        const timer = window.setTimeout(persist, 300);
        window.addEventListener("pagehide", persist);
        return () => {
            window.clearTimeout(timer);
            window.removeEventListener("pagehide", persist);
            persist();
        };
    }, [
        audio,
        subjectHintCleared,
        productNameCleared,
        canvasLinkSnapshot,
        draftUser,
        faceConsent,
        feature,
        images,
        keepMusic,
        kind,
        linkText,
        notes,
        mentions,
        productName,
        ratio,
        regions,
        resolution,
        subjectHint,
        talking,
        trim,
        userId,
        video,
        draftOwner,
        nodeModel,
    ]);

    // 上传或提交进行中：刷新 / 关闭标签页弹出浏览器确认，站内跳转先确认，避免把上传和提交打断。
    const uploading = Boolean(video?.uploading) || images.some((image) => !image.resourceId && !image.error) || linkBusy;
    const [submittingGuard, setSubmittingGuard] = useState(false);
    const guarded = uploading || submittingGuard;
    useEffect(() => {
        if (!guarded) return;
        const beforeUnload = (event: BeforeUnloadEvent) => {
            event.preventDefault();
            event.returnValue = "";
        };
        window.addEventListener("beforeunload", beforeUnload);
        return () => window.removeEventListener("beforeunload", beforeUnload);
    }, [guarded]);
    const blocker = useBlocker(({ currentLocation, nextLocation }) => guarded && currentLocation.pathname !== nextLocation.pathname);
    useEffect(() => {
        if (blocker.state !== "blocked") return;
        modal.confirm({
            title: uploading ? "素材还在上传" : "正在提交生成",
            content: uploading ? "离开这个页面会中断正在上传的素材，已上传好的会保留在草稿里。确定离开？" : "生成请求还没提交完，离开可能导致这次生成没有开始。确定离开？",
            okText: "仍然离开",
            cancelText: "留在这里",
            onOk: () => blocker.proceed(),
            onCancel: () => blocker.reset(),
        });
    }, [blocker, modal, uploading]);

    // ---------- 模型：只用系统模型（服务端逐段提交），后台限定时只显示开放的模型 ----------
    const refreshPublicConfig = useCallback(async () => {
        publicConfigRequest.current?.abort();
        const controller = new AbortController();
        publicConfigRequest.current = controller;
        setPublicConfigLoading(true);
        try {
            const next = await getVideoReplicationConfig(controller.signal);
            if (controller.signal.aborted) return;
            setPublicConfig(next);
            setPublicConfigError("");
        } catch (error) {
            if (!controller.signal.aborted) setPublicConfigError(errorText(error, "视频参数读取失败，请重试"));
        } finally {
            if (!controller.signal.aborted) setPublicConfigLoading(false);
        }
    }, []);
    useEffect(() => {
        const refresh = () => void refreshPublicConfig();
        void refresh();
        window.addEventListener("focus", refresh);
        return () => {
            publicConfigRequest.current?.abort();
            window.removeEventListener("focus", refresh);
        };
    }, [refreshPublicConfig]);
    // 后台关闭的替换类型 / 跳舞复刻：当前选中的被关闭时切到第一个开放的类型。
    const disabledKinds = publicConfig?.disabledKinds;
    useEffect(() => {
        if (!disabledKinds?.length) return;
        if (feature === "dance" && disabledKinds.includes("dance")) setFeature("replace");
        if (feature === "viral" && disabledKinds.includes("viral")) setFeature("replace");
        if (disabledKinds.includes(kind)) {
            const next = REPLACE_KINDS.find((item) => !disabledKinds.includes(item.id));
            if (next) setKind(next.id);
        }
    }, [disabledKinds, feature, kind]);
    const adminEntryFor = useCallback(
        (model: string) => {
            if (!publicConfig?.restrictVideoModels) return null;
            const logicalModelId = logicalModelIDForConfig({ ...config, model }) || "";
            const channelId = resolveModelChannel(config, model)?.id || "";
            const key = modelOptionName(model).replace(/^models\//, "");
            return publicConfig.videoModels.find((item) => (item.logicalModelId ? item.logicalModelId === logicalModelId : !logicalModelId && item.channelId === channelId && (item.modelKey || "").replace(/^models\//, "") === key)) || undefined;
        },
        [config, publicConfig],
    );
    const systemModel = useCallback((model: string) => (Boolean(logicalModelIDForConfig({ ...config, model })) || resolveModelChannel(config, model)?.scope === "system") && adminEntryFor(model) !== undefined, [adminEntryFor, config]);
    const firstModel = useMemo(() => selectableModelsByCapability(config, "video").find(systemModel) || "", [config, systemModel]);
    const configured = nodeModel || config.videoModel || "";
    const selectedModel = configured && systemModel(configured) ? configured : firstModel;
    const adminEntry = selectedModel ? adminEntryFor(selectedModel) : null;
    const profile = useMemo(() => (selectedModel ? modelCapabilityConfigFor(config, selectedModel).video : undefined), [config, selectedModel]);
    const referenceMode = replicationReferenceMode(profile);
    const allowedSeconds = useMemo(() => durationValues(profile), [profile]);
    const ratios = useMemo(() => (profile ? (adminEntry?.ratios?.length ? profile.ratios.filter((value) => adminEntry.ratios!.includes(value)) : profile.ratios) : []), [adminEntry, profile]);
    const resolutions = useMemo(() => (profile ? (adminEntry?.resolutions?.length ? profile.resolutions.filter((value) => adminEntry.resolutions!.includes(value)) : profile.resolutions) : []), [adminEntry, profile]);
    const audioLocked = Boolean(adminEntry && !adminEntry.allowAudioToggle);
    // 替换音频需要：模型能生成声音（且后台没有锁定关闭）+ 参考图生视频时能附带参考音频。
    const canGenerateAudio = Boolean(profile?.generateAudio.supported || profile?.generateAudio.default) && !(audioLocked && adminEntry && !adminEntry.generateAudio);
    const voiceSupported = referenceMode.mode === "reference" && (profile?.references.maxAudios || 0) > 0;
    // 原片编辑：模型能接收参考视频时，每段把原视频片段发给模型，只替换目标，场景与动作沿用原片。
    const editMode = referenceMode.mode === "reference" && (profile?.references.maxVideos || 0) > 0;
    const editSeconds = editMode ? Math.max(0, Math.floor(profile?.references.maxVideoDurationSeconds || 0)) : 0;
    const maxVoiceSeconds = profile?.references.maxAudioDurationSeconds || 15;
    const maxVoiceAudios = Math.min(VOICE_SLOT.max, profile?.references.maxAudios || 0);
    const uploadedVoices = images.filter((image) => image.slot === VOICE_SLOT.key && image.category === VOICE_SLOT.category && image.resourceId).length;
    // 上传参考音色时优先使用它；商品 / 服饰台词另按实际替换目标改写，保留音乐不等于保留旧商品台词。
    const effectiveAudio: AudioChoice = !rhythmUi ? audio : uploadedVoices > 0 ? "replace" : keepMusic ? "keep" : canGenerateAudio ? "generate" : "mute";
    const setModel = useCallback((value: string) => {
        setNodeModel(value);
    }, []);

    // 比例 / 清晰度不在当前模型的开放范围时回落到默认值；「清晰度」模式下比例跟随参考视频。
    useEffect(() => {
        if (!profile) return;
        const defaultRatio = adminEntry?.defaultRatio && ratios.includes(adminEntry.defaultRatio) ? adminEntry.defaultRatio : ratios.includes(profile.defaultRatio) ? profile.defaultRatio : ratios[0] || "";
        if (feature !== "viral" && kindConfig.canvas === "resolution") {
            const next = nearestRatio(video?.width || 0, video?.height || 0, ratios, defaultRatio);
            if (next !== ratio) setRatio(next);
        } else if (!ratios.includes(ratio)) setRatio(ratios.includes("9:16") ? "9:16" : defaultRatio);
        if (!resolutions.includes(resolution)) {
            const defaultResolution = adminEntry?.defaultResolution && resolutions.includes(adminEntry.defaultResolution) ? adminEntry.defaultResolution : resolutions.includes(profile.defaultResolution) ? profile.defaultResolution : resolutions[0] || "";
            setResolution(defaultResolution);
        }
    }, [adminEntry, feature, kindConfig.canvas, profile, ratio, ratios, resolution, resolutions, video?.height, video?.width]);

    // 先取模型最高输出档，参考与输出的合计限制在确定参考速度后统一计算。
    const outputTotalSeconds = editMode ? Math.max(0, Math.floor(profile?.references.maxVideoOutputTotalSeconds || 0)) : 0;
    const segmentSeconds = Math.max(...segmentSecondOptions(allowedSeconds));

    // ---------- 素材 ----------
    const slotImages = useCallback((slot: string) => images.filter((image) => image.slot === slot), [images]);
    const addImageFiles = useCallback(
        async (slot: MaterialSlot, files: File[]) => {
            const room = slot.max - images.filter((image) => image.slot === slot.key && image.category === slot.category).length;
            const audio = slot.media === "audio";
            const accepted = files.filter((file) => file.type.startsWith(audio ? "audio/" : "image/")).slice(0, Math.max(0, room));
            let uploaded = 0;
            let usedVoiceMs = audio ? images.filter((image) => image.slot === slot.key && image.category === slot.category && !image.error).reduce((sum, image) => sum + (image.durationMs || 0), 0) : 0;
            if (files.length > accepted.length) message.warning(room <= 0 ? `${slot.label}最多 ${slot.max} ${audio ? "段" : "张"}` : audio ? "只能上传音频，超出的部分未添加" : "只能上传图片，超出的部分未添加");
            for (const file of accepted) {
                if (ownerRef.current !== draftOwner) break;
                if (file.size > (audio ? 20 * 1024 * 1024 : IMAGE_MAX_BYTES)) {
                    message.error(`${file.name} 超过 ${audio ? 20 : 30}MB`);
                    continue;
                }
                const durationMs = audio ? await readAudioDuration(file) : 0;
                if (ownerRef.current !== draftOwner) break;
                if (audio && durationMs > maxVoiceSeconds * 1000 + 500) {
                    message.error(`参考音色最长 ${maxVoiceSeconds} 秒，请剪成一段清晰的单人说话片段`);
                    continue;
                }
                // 多段参考音色一起发给模型，按合计时长限制。
                const voiceTotal = audio ? usedVoiceMs + durationMs : 0;
                if (audio && voiceTotal > maxVoiceSeconds * 1000 + 500) {
                    message.error(`参考音色多段合计最长 ${maxVoiceSeconds} 秒，加上 ${file.name} 共 ${(voiceTotal / 1000).toFixed(1)} 秒`);
                    continue;
                }
                if (audio) usedVoiceMs = voiceTotal;
                const id = createClientUUID();
                const previewUrl = audio ? "" : URL.createObjectURL(file);
                setImages((current) => [...current, { id, slot: slot.key, category: slot.category, resourceId: "", name: file.name, previewUrl, progress: 0, durationMs: durationMs || undefined }]);
                try {
                    const resource = await uploadResourceFile(file, audio ? "audio" : "image", { fileName: file.name, durationMs: durationMs || undefined }, (done, total) =>
                        setImages((current) => current.map((item) => (item.id === id ? { ...item, progress: total ? done / total : 0 } : item))),
                    );
                    setImages((current) => current.map((item) => (item.id === id ? { ...item, resourceId: resource.id, progress: undefined } : item)));
                    uploaded++;
                } catch (error) {
                    setImages((current) => current.map((item) => (item.id === id ? { ...item, error: errorText(error, "上传失败"), progress: undefined } : item)));
                }
            }
            return uploaded;
        },
        [draftOwner, images, maxVoiceSeconds, message],
    );
    const addPickedImages = useCallback((slot: MaterialSlot, picked: Array<{ resourceId: string; name: string; durationMs?: number; canvasNodeId?: string }>) => {
        setImages((current) => {
            const room = slot.max - current.filter((image) => image.slot === slot.key && image.category === slot.category).length;
            const next = picked.slice(0, Math.max(0, room)).map((item) => ({
                id: createClientUUID(),
                slot: slot.key,
                category: slot.category,
                resourceId: item.resourceId,
                name: item.name,
                previewUrl: slot.media === "audio" ? "" : resourceFileUrl(item.resourceId),
                durationMs: item.durationMs,
                canvasNodeId: item.canvasNodeId,
            }));
            return [...current, ...next];
        });
    }, []);
    const removeImage = useCallback(
        (id: string) => {
            setImages((current) => {
                const target = current.find((item) => item.id === id);
                if (target?.previewUrl.startsWith("blob:")) URL.revokeObjectURL(target.previewUrl);
                const rest = current.filter((item) => item.id !== id);
                // 依赖的位（如反面图依赖正面图）随主位一起清空。
                if (target && !rest.some((item) => item.slot === target.slot && item.category === target.category)) {
                    const dependents = kindConfig.slots.filter((slot) => slot.requires === target.slot).map((slot) => slot.key);
                    return rest.filter((item) => !(dependents.includes(item.slot) && item.category === target.category));
                }
                return rest;
            });
        },
        [kindConfig.slots],
    );

    const addVideoFile = useCallback(
        async (file: File) => {
            if (!(file.type === "video/mp4" || file.type === "video/quicktime" || /\.(mp4|mov)$/i.test(file.name))) {
                message.error("参考视频只支持 MP4、MOV");
                return;
            }
            if (file.size > (publicConfig?.maxVideoMB || 200) * 1024 * 1024) {
                message.error(`参考视频不能超过 ${publicConfig?.maxVideoMB || 200} MB`);
                return;
            }
            const meta = await readVideoMeta(file);
            if (ownerRef.current !== draftOwner) return;
            if (meta.durationMs && meta.durationMs < 3950) {
                message.error("参考视频至少 4 秒");
                return;
            }
            setTrim(null);
            setRegions(null);
            const previewUrl = URL.createObjectURL(file);
            setVideo({ resourceId: "", name: file.name, previewUrl, ...meta, uploading: true, progress: 0 });
            try {
                const resource = await uploadResourceFile(file, "video", { purpose: "replication-video", fileName: file.name, durationMs: meta.durationMs || undefined, width: meta.width || undefined, height: meta.height || undefined }, (done, total) =>
                    setVideo((current) => (current && current.previewUrl === previewUrl ? { ...current, progress: total ? done / total : 0 } : current)),
                );
                setVideo((current) => (current && current.previewUrl === previewUrl ? { ...current, resourceId: resource.id, uploading: false, progress: undefined } : current));
            } catch (error) {
                message.error(errorText(error, "参考视频上传失败"));
                setVideo((current) => (current && current.previewUrl === previewUrl ? null : current));
            }
        },
        [draftOwner, message, publicConfig?.maxVideoMB],
    );
    const pickVideo = useCallback((picked: { resourceId: string; name: string; durationMs?: number; width?: number; height?: number; canvasNodeId?: string }) => {
        const selectionId = createClientUUID();
        const meta = videoMetadata(picked);
        setVideo({ selectionId, resourceId: picked.resourceId, name: picked.name, previewUrl: resourceFileUrl(picked.resourceId), ...meta, canvasNodeId: picked.canvasNodeId });
        setTrim(null);
        setRegions(null);
        if (!meta.durationMs || !meta.width || !meta.height) {
            void getResource(picked.resourceId)
                .then((resource) => setVideo((current) => (current?.selectionId === selectionId ? fillVideoMetadata(current, resource) : current)))
                .catch(() => {
                    // 浏览器的 loadedmetadata 仍可补齐素材库缺失的数据。
                });
        }
    }, []);
    const removeVideo = useCallback(() => {
        setSubjectHint("");
        setVideo(null);
        setTrim(null);
        setRegions(null);
    }, []);
    /** 素材卡或编辑弹窗回填真实元数据；忽略已被替换视频的延迟加载事件。 */
    const videoIdentity = video?.selectionId || video?.previewUrl;
    const setVideoMeta = useCallback(
        (meta: VideoMetadata, sourceUrl?: string) => {
            setVideo((current) => (current && (current.selectionId || current.previewUrl) === videoIdentity && (!sourceUrl || current.previewUrl === sourceUrl) ? fillVideoMetadata(current, meta) : current));
        },
        [videoIdentity],
    );

    const ensureDraftProject = useCallback(() => {
        if (!draftProjectRef.current) {
            const request = createVideoReplicationProject({ title: "商品视频" })
                .then((project) => project.id)
                .catch((error) => {
                    if (draftProjectRef.current === request) draftProjectRef.current = null;
                    throw error;
                });
            draftProjectRef.current = request;
        }
        return draftProjectRef.current;
    }, []);

    // 粘贴的链接或分享文案交给后端：自动识别平台、解析、转存并登记素材库；过程中展示阶段进度，失败时就地显示原因与重试。
    // 成功后替换当前参考视频（本地上传的也会被替换），失败时保留原视频；override 供一键粘贴 / 粘贴即解析使用。
    const parseLink = useCallback(
        async (override?: string) => {
            const text = (typeof override === "string" ? override : linkText).trim();
            if (!text) {
                message.info("先粘贴视频分享链接或分享文案");
                return;
            }
            if (text !== linkText) setLinkText(text);
            linkAbortRef.current?.abort();
            const controller = new AbortController();
            linkAbortRef.current = controller;
            setLinkBusy(true);
            setLinkError(null);
            setLinkProgress({ stage: "detecting", message: "正在识别平台" });
            try {
                const projectId = await ensureDraftProject();
                if (controller.signal.aborted || ownerRef.current !== draftOwner) return;
                const result = await importVideoReplicationLinkStream(
                    projectId,
                    text,
                    (progress) => {
                        if (!controller.signal.aborted && ownerRef.current === draftOwner) setLinkProgress((current) => ({ ...progress, platformLabel: progress.platformLabel || current?.platformLabel, title: progress.title || current?.title }));
                    },
                    controller.signal,
                );
                if (controller.signal.aborted || ownerRef.current !== draftOwner) return;
                const asset = result.project.assets.find((item) => item.id === result.referenceAssetId) || result.project.assets.find((item) => item.category === "reference_video");
                if (!asset) throw new Error("没有解析到视频");
                const label = result.source.platformLabel;
                setVideo({ resourceId: asset.resourceId, name: result.source.title || asset.name, previewUrl: resourceFileUrl(asset.resourceId), durationMs: asset.durationMs, width: asset.width, height: asset.height, projectId, sourceLabel: label });
                setTrim(null);
                setRegions(null);
                setLinkText("");
                message.success(result.reused ? `已使用素材库中的${label}视频` : `${label}视频已解析并存入素材库`);
            } catch (error) {
                if (controller.signal.aborted) return;
                setLinkError({ message: errorText(error, "链接解析失败"), retryable: error instanceof ApiError ? error.retryable !== false : true });
            } finally {
                if (linkAbortRef.current === controller) {
                    linkAbortRef.current = null;
                    setLinkBusy(false);
                    setLinkProgress(null);
                }
            }
        },
        [draftOwner, ensureDraftProject, linkText, message, video],
    );
    useEffect(() => () => linkAbortRef.current?.abort(), []);
    const changeLinkText = useCallback((value: string) => {
        setLinkText(value);
        setLinkError(null);
    }, []);

    const pasteLink = useCallback(async () => {
        try {
            const text = (await navigator.clipboard.readText()).trim();
            if (!text) {
                message.info("剪贴板是空的");
                return;
            }
            // 一键粘贴后直接解析，不用再点「解析视频」。
            void parseLink(text);
        } catch {
            message.info("浏览器不允许读取剪贴板，请手动粘贴");
        }
    }, [message, parseLink]);

    // ---------- 项目列表 ----------
    const historyRequest = useRef<AbortController | null>(null);
    const latestProjects = useRef(projects);
    latestProjects.current = projects;
    const syncHistory = useCallback(async (incremental: boolean) => {
        if (!userId || (incremental && historyRequest.current)) return;
        historyRequest.current?.abort();
        const controller = new AbortController();
        historyRequest.current = controller;
        const { signal } = controller;
        const snapshot = latestProjects.current;
        const commit = (details: Array<VideoReplicationProject | null>) => {
            if (signal.aborted || ownerRef.current !== draftOwner) return;
            const incoming = details.filter((item): item is VideoReplicationProject => isGalleryProject(item, workspace));
            setProjects((current) => mergeHistory(current, snapshot, incoming, incremental, isActiveProject));
        };
        try {
            if (incremental) {
                const summaries = await listVideoReplicationProjects(signal, undefined, SUMMARY_PAGE_SIZE);
                if (signal.aborted || ownerRef.current !== draftOwner) return;
                const removed = removedHistory(summaries, snapshot, isActiveProject);
                if (removed.size) setProjects((current) => current.filter((item) => !removed.has(item)));
                const changes = historyChanges(summaries, snapshot, isActiveProject);
                // Bound concurrent detail reads. A slow result must not hold back its neighbours.
                const loadChanged = async () => {
                    while (!signal.aborted && changes.length) {
                        const summary = changes.shift()!;
                        const item = await getVideoReplicationProject(summary.id, signal).catch(() => null);
                        if (item && item.id === summary.id && !(Date.parse(item.updatedAt) < Date.parse(summary.updatedAt))) commit([item]);
                    }
                };
                await Promise.all(Array.from({ length: Math.min(3, changes.length) }, loadChanged));
                return;
            }
            let details: Array<VideoReplicationProject | null>;
            try {
                // 一次请求拿到作品区全部数据（后端已过滤草稿与策划稿）。
                details = await listVideoReplicationGallery(signal);
            } catch (error) {
                // 旧后端没有批量接口时退回「列表 + 逐个详情」。
                if (!(error instanceof ApiError && error.status === 404)) throw error;
                const summaries = await listVideoReplicationProjects(signal);
                details = await Promise.all(summaries.slice(0, HISTORY_PAGE_SIZE).map((item) => getVideoReplicationProject(item.id, signal).catch(() => null)));
            }
            // 只展示真正提交过的项目：还停在草稿、没有参考视频的解析草稿不进作品区。
            // 爆款策划的策划草稿（识别、脚本）不是作品；提交生成后另建的生成项目才进作品区。
            commit(details);
        } catch {
            // 列表刷新失败时保留现有结果，下次轮询再试。
        } finally {
            if (historyRequest.current === controller) {
                historyRequest.current = null;
                if (ownerRef.current === draftOwner) setLoadingProjects(false);
            }
        }
    }, [draftOwner, userId, workspace]);
    const refreshProjects = useCallback(() => syncHistory(false), [syncHistory]);
    useEffect(() => {
        latestProjects.current = galleryCache.get(draftOwner) || [];
        setProjects(latestProjects.current);
        setLoadingProjects(Boolean(userId) && !galleryCache.has(draftOwner));
        void refreshProjects();
        return () => {
            historyRequest.current?.abort();
            historyRequest.current = null;
        };
    }, [refreshProjects, userId, draftOwner]);
    useEffect(() => {
        if (!userId || workspace !== "video") return;
        let lastCheck = 0;
        const refresh = () => {
            if (document.hidden || Date.now() - lastCheck < 1500 || historyRequest.current) return;
            lastCheck = Date.now();
            void syncHistory(true);
        };
        const timer = window.setInterval(refresh, 30000);
        window.addEventListener("focus", refresh);
        document.addEventListener("visibilitychange", refresh);
        return () => {
            window.clearInterval(timer);
            window.removeEventListener("focus", refresh);
            document.removeEventListener("visibilitychange", refresh);
        };
    }, [userId, workspace, syncHistory]);
    useEffect(() => {
        if (userId && draftUser === draftOwner && !loadingProjects) galleryCache.set(draftOwner, projects);
    }, [draftUser, draftOwner, loadingProjects, projects, userId]);
    const polling = useRef(new Set<string>());
    useEffect(() => {
        const active = projects.filter(isActiveProject);
        if (!active.length) return;
        // Each job refreshes independently. Slow requests must not delay a ready preview or overlap.
        const poll = () => {
            for (const item of active) {
                if (polling.current.has(item.id)) continue;
                polling.current.add(item.id);
                void getVideoReplicationProject(item.id)
                    .then((next) => {
                        if (ownerRef.current === draftOwner && next.id === item.id && !(Date.parse(next.updatedAt) < Date.parse(item.updatedAt))) setProjects((current) => current.map((entry) => (entry === item ? next : entry)));
                    })
                    .catch(() => undefined)
                    .finally(() => polling.current.delete(item.id));
            }
        };
        const onFocus = () => {
            if (!document.hidden) poll();
        };
        const waitingForMedia = active.some((item) => item.status === "composing" && !item.outputs[0]?.previewReady);
        const timer = window.setInterval(poll, waitingForMedia ? 1500 : 4000);
        document.addEventListener("visibilitychange", onFocus);
        return () => {
            window.clearInterval(timer);
            document.removeEventListener("visibilitychange", onFocus);
        };
    }, [draftOwner, projects]);

    // ---------- 预估积分 ----------
    const targets = useMemo<VideoReplicationTarget[]>(() => {
        if (kindConfig.targets.length) return kindConfig.targets;
        return [...new Set(visibleImages.flatMap((image) => (image.resourceId && !image.error ? CATEGORY_TARGET[image.category] || [] : [])))];
    }, [kindConfig.targets, visibleImages]);
    const adaptProductSpeech = feature === "replace" && targets.some((target) => target === "product" || target === "apparel");
    const effectiveGenerateAudio =
        profile && !profile.generateAudio.supported
            ? profile.generateAudio.default
            : audioLocked && adminEntry
              ? adminEntry.generateAudio
              : effectiveAudio === "replace" || effectiveAudio === "generate" || (effectiveAudio === "keep" && canGenerateAudio && adaptProductSpeech);
    const voiceCount = effectiveAudio === "replace" ? visibleImages.filter((image) => image.category === "voice_audio" && image.resourceId).length : 0;
    const referenceChannel = resolveModelChannel(config, selectedModel);
    const referenceModelKey = modelOptionName(selectedModel);
    const referenceCapacity = replicationReferenceCapacity({
        images: visibleImages.filter((image) => image.resourceId && image.category !== "voice_audio"),
        maxImages: referenceMode.max,
        totalLimit: replicationReferenceTotalLimit(referenceChannel?.modelCosts?.find((entry) => entry.model === referenceModelKey)?.protocol || referenceChannel?.interfaceType, referenceModelKey),
        editMode,
        generateAudio: effectiveGenerateAudio,
        maxAudios: profile?.references.maxAudios || 0,
        audioMode: effectiveAudio,
        voiceCount,
    });
    const referenceCount = referenceCapacity.imageCount;
    const clipMs = trim ? trim.endMs - trim.startMs : video?.durationMs || 0;
    const maxReferenceSeconds = publicConfig?.maxReferenceSeconds || 120;
    const referenceDurationBudgetMode = profile?.references.durationBudgetMode || "combined";
    const outputSeconds = Math.floor(clipMs / 1000);
    const clipOverLimit = outputSeconds > maxReferenceSeconds;
    const reserve = voiceReferenceReserveSeconds(voiceCount, referenceDurationBudgetMode);
    const physicalLimit = editSeconds > 0 ? Math.max(0, editSeconds - reserve) : segmentSeconds;
    const planSeconds = useMemo(
        () => (editMode && !clipOverLimit && physicalLimit >= 4 ? wholeReplicationPlan(clipMs, segmentSeconds, allowedSeconds, outputTotalSeconds) : []),
        [editMode, clipOverLimit, physicalLimit, clipMs, segmentSeconds, allowedSeconds, outputTotalSeconds],
    );
    const referenceSeconds = planSeconds.map((seconds) => referenceClipSeconds(seconds, physicalLimit, outputTotalSeconds));
    const durationWarning =
        clipMs < 4000 || clipOverLimit || !selectedModel || planSeconds.length
            ? ""
            : !editMode
              ? "当前模型无法接收参考视频，请更换模型"
              : outputTotalSeconds > 0 && outputSeconds <= segmentSeconds && outputSeconds + 4 > outputTotalSeconds
                ? `参考视频和输出合计最多 ${outputTotalSeconds} 秒，无法同时传入原片并生成 ${outputSeconds} 秒。请更换模型。`
                : `当前模型无法按 ${outputSeconds} 秒生成并传入参考视频，请更换模型。`;
    const quoteKey = JSON.stringify([selectedModel, ratio, resolution, planSeconds, referenceCount, referenceMode.mode, editMode, voiceCount, effectiveGenerateAudio, referenceSeconds]);
    const estimate = creditsEnabled && quoted.key === quoteKey ? quoted : { credits: null, label: "" };
    useEffect(() => {
        if (!creditsEnabled || !selectedModel || !profile || !planSeconds.length) {
            return;
        }
        const controller = new AbortController();
        quoteReplicationTasks({
            config,
            model: selectedModel,
            ratio,
            resolution,
            seconds: planSeconds,
            referenceCount,
            referenceMode: referenceMode.mode,
            referenceVideo: editMode,
            referenceSeconds,
            audioCount: voiceCount,
            generateAudio: effectiveGenerateAudio,
            signal: controller.signal,
        })
            .then((quote) => {
                if (controller.signal.aborted) return;
                setEstimate({ key: quoteKey, credits: quote.credits, label: quote.usage ? "按实际用量结算" : quote.credits === null ? "暂时无法估算积分" : "" });
            })
            .catch(() => {
                if (!controller.signal.aborted) setEstimate({ key: quoteKey, credits: null, label: "暂时无法估算积分" });
            });
        return () => controller.abort();
    }, [config, creditsEnabled, editMode, planSeconds, profile, quoteKey, ratio, referenceCount, referenceMode.mode, resolution, selectedModel, voiceCount, effectiveGenerateAudio]);

    // ---------- 提交 ----------

    const missing = useMemo(() => {
        if (kindConfig.comingSoon) return "功能暂未开放，敬请期待";
        if (!video) return "请上传参考视频";
        if (video.uploading) return "参考视频上传中";
        if (!clipMs) return "正在读取参考视频时长";
        if (clipOverLimit) return `单次复刻最多处理 ${maxReferenceSeconds} 秒，请用「裁剪视频」选取片段`;
        if (clipMs < 4000) return "裁剪后的视频至少 4 秒";
        if (!selectedModel) return "暂无可用的视频模型";
        if (durationWarning) return durationWarning;
        if (visibleImages.some((image) => image.error)) return "有素材上传失败，请重新上传或移除后再生成";
        if (visibleImages.some((image) => !image.resourceId)) return "素材上传中";
        const materialError = replacementMaterialError(kindConfig, visibleImages);
        if (materialError) return materialError;
        for (const slot of kindConfig.slots) {
            if (slot.requires) continue;
            if (kindConfig.id !== "combination" && slot.note.startsWith("限") && !slotImages(slot.key).some((image) => image.category === slot.category && image.resourceId)) return `请上传${slot.label}`;
        }
        if (kindConfig.lock && !regions) return "请先完成目标识别与全片跟踪";
        if (kindConfig.lock && !editMode) return "精准替换需要支持参考视频的模型";
        if (referenceMode.mode === "none") return "所选模型不支持参考图，请换一个模型";
        if (feature === "replace" && referenceMode.mode === "first_frame") return "这个模型只能从一张首帧图生成，请换用支持参考图的视频模型";
        if (!referenceCapacity.fits) return `当前模型为图片保留 ${referenceCapacity.imageLimit} 个名额，保留主图、人物与商品资料至少需要 ${referenceCapacity.minimumImages} 个，请更换模型或调整素材`;
        try {
            compileMaterialMentions(notes, mentions, [...visibleImages.filter((item) => item.resourceId).map((item) => ({ ...item, id: item.resourceId })), { id: video.resourceId, resourceId: video.resourceId, category: "reference_video" }]);
        } catch (error) {
            return errorText(error, "素材引用失效，请重新选择");
        }
        if (effectiveAudio === "replace") {
            if (!canGenerateAudio) return "所选模型不能生成声音，请换模型或改选保留原声 / 静音";
            if (!voiceSupported) return "所选模型不支持参考音色，请换用支持参考音频的模型（如 Seedance 2.0）";
            if (!voiceCount) return "请上传至少 1 段参考音色";
            if (rhythmUi && !voiceSupported) return "所选模型不支持参考音色，请换用 Seedance 2.0 等模型，或删掉参考音色沿用原视频声音";
            if (voiceCount > maxVoiceAudios) return `所选模型最多接收 ${maxVoiceAudios} 段参考音频，请删掉多余的参考音色`;
        }
        if (kindConfig.consent && !faceConsent) return "请确认已取得肖像授权";
        if (Array.from(notes).length > kindConfig.notesLimit) return `补充说明最多 ${kindConfig.notesLimit} 字`;
        if (identifyingProducts) return "正在识别商品，稍后即可生成";
        if (creditsEnabled && estimate.credits === null && estimate.label !== "按实际用量结算") return estimate.label || "正在估算积分";
        return "";
    }, [
        identifyingProducts,
        regions,
        trim,
        editMode,
        canGenerateAudio,
        clipMs,
        clipOverLimit,
        feature,
        creditsEnabled,
        effectiveAudio,
        estimate.credits,
        estimate.label,
        faceConsent,
        kindConfig,
        maxVoiceAudios,
        notes,
        mentions,
        referenceCount,
        referenceCapacity.imageLimit,
        referenceCapacity.minimumImages,
        referenceCapacity.fits,
        referenceMode.max,
        maxReferenceSeconds,
        referenceMode.mode,
        rhythmUi,
        selectedModel,
        slotImages,
        video,
        visibleImages,
        voiceCount,
        durationWarning,
        voiceSupported,
    ]);

    const audioMode: AudioChoice = effectiveAudio;
    // 保留原声时参考音色用不上，不登记到项目。
    const submitSlots = useMemo(() => (audioMode === "replace" ? activeSlots : activeSlots.filter((slot) => slot.key !== VOICE_SLOT.key)), [activeSlots, audioMode]);

    // 元素参考图：补充要求换画面元素（梨→香蕉）时，后端给每个新元素先出一张参考图，视频模型以原片为底按图替换。
    // 只靠文字时原片编辑会把没有参考图的元素原样保留。自动选能收参考图的系统图片模型，优先用户默认图片模型。
    const keyframe = useMemo((): Partial<VideoReplicationParameters> => {
        const systemImage = (model: string) => Boolean(logicalModelIDForConfig({ ...config, model })) || resolveModelChannel(config, model)?.scope === "system";
        const models = selectableModelsByCapability(config, "image").filter(systemImage);
        const withReference = (model: string) => (modelCapabilityConfigFor(config, model).image?.references.maxImages || 0) >= 1;
        const model = config.imageModel && models.includes(config.imageModel) && withReference(config.imageModel) ? config.imageModel : models.find(withReference) || "";
        const imageProfile = model ? modelCapabilityConfigFor(config, model).image : undefined;
        if (!model || !imageProfile) return {};
        const sizes = imageProfile.size.values.length ? imageProfile.size.values : [imageProfile.size.default];
        const size = sizes.includes("1:1") ? "1:1" : imageProfile.size.default || sizes[0];
        const logicalModelId = logicalModelIDForConfig({ ...config, model }) || "";
        return {
            keyframeModel: modelOptionName(model),
            keyframeLogicalModelId: logicalModelId || undefined,
            keyframeChannelId: logicalModelId ? undefined : resolveModelChannel(config, model)?.id,
            keyframeMaxImages: imageProfile.references.maxImages,
            keyframeParameters: commerceImageParameters(imageProfile, size, imageProfile.resolution.supported ? imageProfile.resolution.default : imageProfile.quality.default || "auto"),
        };
    }, [config]);

    const buildParameters = useCallback((): VideoReplicationParameters => {
        const logicalModelId = logicalModelIDForConfig({ ...config, model: selectedModel }) || "";
        const channel = resolveModelChannel(config, selectedModel);
        const normalized = profile ? normalizeVideoValue(profile, { seconds: String(segmentSeconds), ratio, resolution }) : { ratio, resolution };
        // 保留音乐和节奏时也请求出声：换了商品后口播要按新商品改写，后端用原片伴奏 + 新人声合成；不需要改写时仍沿用原音轨。
        const generateAudio = effectiveGenerateAudio;
        return {
            workspace,
            model: modelOptionName(selectedModel),
            logicalModelId: logicalModelId || undefined,
            channelId: logicalModelId ? undefined : channel?.id,
            modelLabel: modelDisplayName(config, selectedModel),
            ratio: normalized.ratio,
            resolution: normalized.resolution,
            shotSeconds: allowedSeconds,
            referenceMode: referenceMode.mode,
            // 参考图 / 音频 / 视频数量、时长和提示词字数都按后台给所选模型配的能力，不另设上限（后端开始生成时还会按模型配置重写）。
            maxReferenceImages: referenceMode.max,
            maxReferenceAudios: Math.max(0, profile?.references.maxAudios || 0),
            maxReferenceAudioSeconds: Math.max(0, profile?.references.maxAudioDurationSeconds || 0),
            referenceDurationBudgetMode,
            maxReferenceVideos: editMode ? Math.max(0, profile?.references.maxVideos || 0) : 0,
            maxReferenceVideoSeconds: editMode ? editSeconds : 0,
            maxReferenceOutputSeconds: outputTotalSeconds,
            promptMaxChars: Math.max(0, profile?.references.promptMaxChars || 0),
            dance: feature === "dance",
            generateAudio,
            keepOriginalAudio: audioMode === "keep",
            watermark: false,
            subtitles: false,
            faceConsent: Boolean(kindConfig.consent && faceConsent),
            transition: "cut",
            rhythm: "跟随参考视频",
            rewriteVoice: adaptProductSpeech && audioMode !== "mute",
            replaceMode: feature === "dance" ? "model" : kindConfig.id,
            audioMode,
            // 商品替换或上传了商品图时都带上「商品是什么」（界面在这两种情况下都显示这个输入），后端最多收 10 字。
            originalSpeed: false,
            subjectHint: kindConfig.subjectHint || hasProductImage ? Array.from(subjectHint.trim()).slice(0, 10).join("") : "",
            productName: hasProductImage ? productName.trim() : "",
            trimStartMs: trim ? Math.round(trim.startMs) : 0,
            trimEndMs: trim ? Math.round(trim.endMs) : 0,
            regions: regions?.boxes ?? [],
            regionFrameMs: regions ? Math.round(regions.frameMs) : 0,
            targetTrackingId: regions?.trackingId,
            talking: Boolean(kindConfig.talking && talking),
            ...(editMode ? keyframe : {}),
        };
    }, [
        editMode,
        editSeconds,
        outputTotalSeconds,
        referenceDurationBudgetMode,
        workspace,
        keyframe,
        effectiveGenerateAudio,
        canGenerateAudio,
        regions,
        talking,
        trim,
        adminEntry,
        allowedSeconds,
        audioLocked,
        audioMode,
        adaptProductSpeech,
        config,
        faceConsent,
        hasProductImage,
        feature,
        kindConfig,
        profile,
        productName,
        ratio,
        referenceMode.max,
        referenceMode.mode,
        resolution,
        segmentSeconds,
        selectedModel,
        subjectHint,
    ]);

    const generate = useCallback(async (analysisCredits = publicConfig?.viralRecognizeCredits ?? 0) => {
        if (submitInFlight.current) return;
        if (missing || !video) {
            if (missing) message.warning(missing);
            return;
        }
        submitInFlight.current = true;
        setSubmitting(true);
        setSubmittingGuard(true);
        try {
            if (!draftOwner) throw new Error("请登录后再生成");
            const submit = async () => {
                const requestParameters = buildParameters();
                const receiptOwner = JSON.stringify([draftOwner, video.resourceId, requestParameters, notes, mentions, visibleImages.map((image) => [image.slot, image.resourceId])]);
                let receipt = await loadReplicationSubmission(receiptOwner);
                if (!receipt) {
                    let projectId = video.projectId || (await ensureDraftProject());
                    const prior = await getVideoReplicationProject(projectId);
                    if (prior.parameters.submissionId || prior.status !== "draft") {
                        projectId = (await createVideoReplicationProject({ title: "商品视频" })).id;
                    }
                    receipt = { projectId, submissionId: createClientUUID() };
                    await saveReplicationSubmission(receiptOwner, receipt);
                }
                const { projectId, submissionId } = receipt;
                let project = await getVideoReplicationProject(projectId);
                // 服务端已接单时只恢复结果，绝不再改素材或重新启动。
                if (project.parameters.submissionId !== submissionId) {
                    const faceReferenceIds = await prepareVideoFaceReferences(requestParameters, visibleImages);
                    if (ownerRef.current !== draftOwner) return;
                    const title = `${feature === "dance" ? "跳舞复刻" : kindConfig.label.endsWith("替换") ? kindConfig.label : `${kindConfig.label}替换`} · ${new Date().toLocaleString("zh-CN", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" })}`;
                    // 草稿与启动可能由不同版本的服务处理，分段速度随启动请求提交。
                    const { originalSpeed: runAtOriginalSpeed, ...parameters } = requestParameters;
                    project = await updateVideoReplicationProject(projectId, { title, videoType: targets.join(","), prompt: "", parameters });
                    // 项目里的素材与当前面板对齐：参考视频保留同一资源，图片按上传位顺序重新登记。
                    for (const asset of project.assets) {
                        if (asset.category === "reference_video" ? asset.resourceId !== video.resourceId : true) project = await deleteVideoReplicationAsset(projectId, asset.id);
                    }
                    if (!project.assets.some((asset) => asset.category === "reference_video")) project = await addVideoReplicationAsset(projectId, { category: "reference_video", resourceId: video.resourceId, name: video.name });
                    for (const slot of submitSlots) {
                        const items = visibleImages.filter((image) => image.slot === slot.key && image.category === slot.category && image.resourceId);
                        for (const [index, image] of items.entries()) {
                            project = await addVideoReplicationAsset(projectId, { category: slot.category, resourceId: image.resourceId, name: items.length > 1 ? `${slot.label}${index + 1}` : slot.label });
                        }
                    }
                    project = await updateVideoReplicationProject(projectId, { prompt: compileMaterialMentions(notes.trim(), mentions, project.assets) });
                    const startedAt = Date.now();
                    project = await startVideoReplication(projectId, {
                        submissionId,
                        faceReferenceIds,
                        originalSpeed: runAtOriginalSpeed,
                        segmentSeconds: segmentSeconds,
                        keepOriginalAudio: audioMode === "keep",
                        estimatedCredits: estimate.credits || 0,
                        maxAnalysisMicrocredits: Math.round(analysisCredits * 1_000_000),
                        maxVideoTasks: planSeconds.length,
                        confirmFirst: false,
                        generateAfterAnalysis: feature !== "viral",
                    });
                    if (project.parameters.submissionId === submissionId) rememberGenerationStart(project, startedAt);
                }
                if (ownerRef.current !== draftOwner) return;
                if (draftProjectRef.current) {
                    const draftId = await draftProjectRef.current.catch(() => "");
                    if (draftId === projectId) draftProjectRef.current = null;
                }
                // 已提交生成：清空参考框里的素材与参考视频（草稿随之清空），提交失败时保留以便重试；模型、比例、说明等设置保留。
                setImages((current) => {
                    for (const item of current) if (item.previewUrl.startsWith("blob:")) URL.revokeObjectURL(item.previewUrl);
                    return [];
                });
                setVideo((current) => {
                    if (current?.previewUrl.startsWith("blob:")) URL.revokeObjectURL(current.previewUrl);
                    return null;
                });
                setTrim(null);
                setRegions(null);
                setSubjectHint("");
                setProductName("");
                setLinkText("");
                setProjects((current) => [project, ...current.filter((item) => item.id !== project.id)]);
                options?.onSubmitted?.(project);
                void clearReplicationSubmission(receiptOwner).catch(() => undefined);
                window.dispatchEvent(new Event("wallet:updated"));
                message.success("已开始生成，AI 正在分析参考视频");
            };
            if (window.navigator.locks?.request) {
                await window.navigator.locks.request("video-replication:" + draftOwner, { ifAvailable: true }, (lock) => {
                    if (lock) return submit();
                    message.info("另一个页面正在提交这份草稿，请稍候");
                });
            } else await submit();
        } catch (error) {
            if (error instanceof ApiError && error.reason === "analysis_price_changed") await refreshPublicConfig();
            message.error(errorText(error, "提交失败，请稍后重试"));
        } finally {
            submitInFlight.current = false;
            setSubmitting(false);
            setSubmittingGuard(false);
        }
    }, [publicConfig, refreshPublicConfig, submitSlots, audioMode, buildParameters, draftOwner, ensureDraftProject, estimate.credits, feature, kindConfig, message, missing, notes, mentions, planSeconds, segmentSeconds, targets, video, visibleImages]);

    const retrySegment = useCallback(
        async (project: VideoReplicationProject, prompt: string) => {
            const failure = project.viralRecovery?.failure;
            if (!failure) return;
            const next = await retryViralVideoSegment(project.id, { shotId: failure.shotId, attemptId: failure.attemptId, prompt });
            if (ownerRef.current === draftOwner) setProjects((current) => current.map((item) => (item.id === next.id ? next : item)));
        },
        [draftOwner],
    );

    /** 再次生成：用项目原来的素材和参数重新分析并生成，生成新的成片版本。 */
    const regenerate = useCallback(
        async (project: VideoReplicationProject) => {
            if (regenerationInFlight.current.has(project.id)) return;
            regenerationInFlight.current.add(project.id);
            try {
                if (replaceKindConfig(project.parameters.replaceMode || "product").comingSoon) {
                    message.warning("功能暂未开放，敬请期待");
                    return;
                }
                const saved = project.parameters;
                const isReplication = Boolean(saved.replaceMode && !saved.viralSource);
                const segmentLimit = isReplication && saved.shotSeconds?.length ? Math.max(...saved.shotSeconds) : saved.segmentSeconds || segmentSeconds;
                if (project.status === "analyzed" && project.paused && !isVideoGenerationStopped(project) && project.execution && !project.execution.approved) {
                    try {
                        const review = await getReplicationExecution(project.id);
                        const lines = [
                            project.parameters.modelLabel || project.parameters.model,
                            `视频 ${review.videoTasks} 段，约 ${review.videoCredits} 积分。参考图 ${review.imageTasks} 张，约 ${review.imageCredits} 积分。`,
                            `声音：${({ model_native: "模型生成", keep_original: "保留原声", mute: "静音" } as Record<string, string>)[review.audioMode] || review.audioMode}。`,
                            `各段直接参考原片时长：${review.referenceSeconds.join("、")} 秒。`,
                            ...review.warnings,
                        ];
                        modal.confirm({
                            title: "确认复刻方案",
                            content: lines.filter(Boolean).join(" "),
                            okText: "确认并生成",
                            cancelText: "稍后决定",
                            onOk: async () => {
                                try {
                                    const next = await approveReplicationExecution(project.id, review.digest);
                                    if (ownerRef.current !== draftOwner) return;
                                    setProjects((current) => [next, ...current.filter((item) => item.id !== next.id)]);
                                } catch (error) {
                                    message.error(errorText(error, "确认失败，请重新查看方案"));
                                    throw error;
                                }
                            },
                        });
                    } catch (error) {
                        message.error(errorText(error, "读取生成方案失败"));
                    }
                    return;
                }
                const sourceMs = project.assets.find((asset) => asset.category === "reference_video" && asset.isPrimary)?.durationMs || 0;
                const trimEnd = project.parameters.trimEndMs;
                const durationMs = trimEnd ? Math.min(trimEnd, sourceMs || trimEnd) - (project.parameters.trimStartMs || 0) : sourceMs;
                const analysisCredits = project.parameters.viralSource ? 0 : (publicConfig?.viralRecognizeCredits ?? 0);
                if (segmentLimit < 4) {
                    message.warning("参考时长不足，请重新选择模型");
                    return;
                }
                const retryPlan = isReplication ? wholeReplicationPlan(durationMs, segmentLimit, saved.shotSeconds || [], saved.maxReferenceOutputSeconds || 0) : [];
                const voices = saved.audioMode === "replace" ? project.assets.filter((item) => item.category === "voice_audio").length : 0;
                if (
                    isReplication &&
                    (!retryPlan.length || saved.referenceMode !== "reference" || !saved.maxReferenceVideos || (saved.maxReferenceVideoSeconds && saved.maxReferenceVideoSeconds - voiceReferenceReserveSeconds(voices, saved.referenceDurationBudgetMode) < 4))
                ) {
                    message.warning("当前模型无法按原片整秒时长生成并传入参考视频，请点编辑更换模型");
                    return;
                }
                const maxVideoTasks = isReplication ? retryPlan.length : project.parameters.maxVideoTasks || (durationMs > 0 ? estimateSegments(durationMs, segmentLimit, saved.shotSeconds).length : 1);
                const retryEstimate = maxVideoTasks === saved.maxVideoTasks ? saved.autoEstimate || 0 : 0;
                if (!project.parameters.viralSource) {
                    const confirmed = await new Promise<boolean>((resolve) => {
                        modal.confirm({
                            title: "再次生成视频？",
                            content: `${isReplication ? `成片 ${Math.floor(durationMs / 1000)} 秒。` : ""}Agent 分析 ${analysisCredits} 积分，另最多提交 ${maxVideoTasks} 次付费视频生成。${isReplication && retryEstimate > 0 ? `视频预计 ${retryEstimate} 积分，超出报价会暂停。` : "按当前模型价格计费。"}`,
                            okText: "再次生成",
                            cancelText: "取消",
                            onOk: () => resolve(true),
                            onCancel: () => resolve(false),
                        });
                    });
                    if (!confirmed) return;
                }
                try {
                    const receiptKey = draftOwner + ":regenerate:" + project.id;
                    const receipt = (await loadReplicationSubmission(receiptKey)) || { projectId: project.id, submissionId: createClientUUID() };
                    await saveReplicationSubmission(receiptKey, receipt);
                    const faceReferenceIds = receipt.submissionId === saved.submissionId ? saved.faceReferenceIds : await prepareVideoFaceReferences(saved, project.assets);
                    if (ownerRef.current !== draftOwner) return;
                    const startedAt = Date.now();
                    const next = await startVideoReplication(project.id, {
                        submissionId: receipt.submissionId,
                        faceReferenceIds,
                        originalSpeed: isReplication ? false : saved.originalSpeed,
                        segmentSeconds: segmentLimit,
                        keepOriginalAudio: Boolean(project.parameters.keepOriginalAudio),
                        estimatedCredits: retryEstimate,
                        maxAnalysisMicrocredits: Math.round(analysisCredits * 1_000_000),
                        maxVideoTasks,
                        confirmFirst: false,
                        generateAfterAnalysis: isReplication,
                    });
                    if (ownerRef.current !== draftOwner) return;
                    if (next.parameters.submissionId === receipt.submissionId && receipt.submissionId !== saved.submissionId) rememberGenerationStart(next, startedAt);
                    setProjects((current) => [next, ...current.filter((item) => item.id !== next.id)]);
                    await clearReplicationSubmission(receiptKey).catch(() => undefined);
                    message.success("已重新开始生成");
                } catch (error) {
                    if (error instanceof ApiError && error.reason === "analysis_price_changed") await refreshPublicConfig();
                    message.error(errorText(error, "重新生成失败"));
                }
            } finally {
                regenerationInFlight.current.delete(project.id);
            }
        },
        [message, modal, segmentSeconds, draftOwner, publicConfig, refreshPublicConfig],
    );

    /** 编辑：把项目的素材与参数载入左侧面板，修改后生成为新作品，原作品保留。 */
    const edit = useCallback(
        async (project: VideoReplicationProject, part?: VideoTrim) => {
            const params = project.parameters;
            const mode = params.replaceMode || "product";
            const kindInfo = params.dance ? DANCE_KIND : replaceKindConfig(mode);
            if (kindInfo.comingSoon) {
                message.warning("功能暂未开放，敬请期待");
                return;
            }
            const originalModel = selectableModelsByCapability(config, "video")
                .filter(systemModel)
                .find((model) => (params.logicalModelId ? logicalModelIDForConfig({ ...config, model }) === params.logicalModelId : resolveModelChannel(config, model)?.id === params.channelId && modelOptionName(model) === params.model));
            if (!originalModel) {
                if (!selectedModel) {
                    message.warning("暂无可用的替代视频模型");
                    return;
                }
                const useAlternative = await new Promise<boolean>((resolve) =>
                    modal.confirm({
                        title: "原作品的模型已不可用",
                        content: `使用「${modelDisplayName(config, selectedModel)}」载入素材？生成前会按这个模型重新报价。`,
                        okText: "使用此模型",
                        cancelText: "取消",
                        onOk: () => resolve(true),
                        onCancel: () => resolve(false),
                    }),
                );
                if (!useAlternative) return;
            }
            let restored;
            try {
                restored = restoreMaterialMentions(project.prompt || "", project.assets);
            } catch (error) {
                message.error(errorText(error, "无法恢复作品引用"));
                return;
            }
            if (ownerRef.current !== draftOwner) return;
            setFeature(params.dance ? "dance" : "replace");
            setModel(originalModel || selectedModel);
            setKind(kindInfo.id);
            setMentions(restored.bindings);
            const byCategory = new Map<string, VideoReplicationAsset[]>();
            for (const asset of [...project.assets].sort((a, b) => a.sortOrder - b.sortOrder)) byCategory.set(asset.category, [...(byCategory.get(asset.category) || []), asset]);
            const nextImages: DraftImage[] = [];
            for (const slot of [...kindInfo.slots, VOICE_SLOT]) {
                const pool = byCategory.get(slot.category) || [];
                pool.splice(0, slot.max).forEach((asset) =>
                    nextImages.push({
                        id: createClientUUID(),
                        slot: slot.key,
                        category: slot.category,
                        resourceId: asset.resourceId,
                        name: asset.name,
                        previewUrl: slot.media === "audio" ? "" : resourceFileUrl(asset.resourceId),
                        durationMs: asset.durationMs || undefined,
                    }),
                );
            }
            setImages(nextImages);
            const reference = project.assets.find((asset) => asset.category === "reference_video" && asset.isPrimary) || project.assets.find((asset) => asset.category === "reference_video");
            setVideo(reference ? { resourceId: reference.resourceId, name: reference.name, previewUrl: resourceFileUrl(reference.resourceId), durationMs: reference.durationMs, width: reference.width, height: reference.height } : null);
            setNotes(restored.notes);

            setSubjectHint(params.subjectHint || "");
            setProductName(params.productName || "");
            const mode2 = params.audioMode || (params.keepOriginalAudio ? "keep" : params.generateAudio ? "replace" : "mute");
            setAudio(mode2 === "generate" ? "keep" : mode2);
            setKeepMusic(mode2 === "keep");
            setTalking(Boolean(params.talking));
            setTrim(part ?? (params.trimEndMs && params.trimEndMs > (params.trimStartMs || 0) ? { startMs: params.trimStartMs || 0, endMs: params.trimEndMs } : null));
            setRegions(
                params.regions?.length && reference && kindInfo.lock
                    ? {
                          frameMs: params.regionFrameMs || 0,
                          boxes: params.regions,
                          trackingId: params.targetTrackingId,
                          resourceId: reference.resourceId,
                          kind: kindInfo.lock,
                          startMs: params.trimStartMs || 0,
                          endMs: params.trimEndMs || reference.durationMs,
                      }
                    : null,
            );
            setFaceConsent(Boolean(params.faceConsent));
            if (params.ratio) setRatio(params.ratio);
            if (params.resolution) setResolution(params.resolution);
            message.info(part ? "已载入选中片段，确认费用后可单独生成。原作品保留。" : "已载入到左侧面板，修改后点击「开始生成」会生成新作品");
            return true;
        },
        [draftOwner, message, modal, config, selectedModel, systemModel, setModel],
    );

    const remove = useCallback(
        (project: VideoReplicationProject) => {
            modal.confirm({
                title: "删除这个视频作品？",
                content: "作品记录会被删除，上传过的素材仍保留在素材库。",
                okText: "删除",
                okButtonProps: { danger: true },
                cancelText: "取消",
                onOk: async () => {
                    try {
                        await deleteVideoReplicationProject(project.id);
                        if (ownerRef.current !== draftOwner) return;
                        historyRequest.current?.abort();
                        setProjects((current) => current.filter((item) => item.id !== project.id));
                    } catch (error) {
                        message.error(errorText(error, "删除失败"));
                        throw error;
                    }
                },
            });
        },
        [message, modal, draftOwner],
    );

    const cancel = useCallback(
        async (project: VideoReplicationProject) => {
            // Cancel synchronizes the project first; pause must persist before that can dispatch the next shot.
            let updated = isVideoGenerationStopped(project) ? project : await pauseVideoReplication(project.id, true);
            try {
                if (ownerRef.current !== draftOwner) return updated;
                updated = await cancelVideoReplication(project.id);
                return updated;
            } finally {
                // Preserve a successful pause even if cancelling individual tasks fails.
                if (ownerRef.current === draftOwner) setProjects((current) => current.map((item) => (item.id === updated.id ? updated : item)));
            }
        },
        [draftOwner],
    );

    /** 爆款策划提交生成后，把新建的生成项目放到作品区最前面。 */
    const addProject = useCallback((project: VideoReplicationProject) => {
        setProjects((current) => [project, ...current.filter((item) => item.id !== project.id)]);
    }, []);

    const reset = useCallback(() => {
        setImages([]);
        setVideo(null);
        setNotes("");
        setMentions([]);
        setSubjectHint("");
        setProductName("");
        setFaceConsent(false);
        setLinkText("");
        setTrim(null);
        setRegions(null);
        setTalking(false);
    }, []);

    const restoreViralProject = useCallback(
        (project: VideoReplicationProject) => {
            const params = project.parameters;
            const reference = project.assets.find((asset) => asset.category === "reference_video");
            const studioMedia = new Set(params.viral?.studioFlow ? params.viral.studioAssets?.flatMap((asset) => [asset.imageId, asset.audioId]) : []);
            setImages(
                project.assets.flatMap((asset): DraftImage[] => {
                    if (studioMedia.has(asset.resourceId)) return [];
                    if (asset.category !== "product_image" && asset.category !== "viral_reference_image" && asset.category !== "voice_audio") return [];
                    return [
                        {
                            id: createClientUUID(),
                            slot: asset.category === "product_image" ? "viral-product" : asset.category === "viral_reference_image" ? "viral-reference" : "voice",
                            category: asset.category,
                            resourceId: asset.resourceId,
                            name: asset.name,
                            previewUrl: asset.category === "voice_audio" ? "" : resourceFileUrl(asset.resourceId),
                            durationMs: asset.durationMs,
                        },
                    ];
                }),
            );
            setVideo(reference ? { resourceId: reference.resourceId, name: reference.name, previewUrl: resourceFileUrl(reference.resourceId), durationMs: reference.durationMs, width: reference.width, height: reference.height } : null);
            setTrim(params.trimEndMs ? { startMs: params.trimStartMs || 0, endMs: params.trimEndMs } : null);
            setLinkText("");
            setSubjectHint(params.subjectHint || "");
            setProductName(params.productName || "");
            if (params.ratio) setRatio(params.ratio);
            if (params.resolution) setResolution(params.resolution);
            const model = selectableModelsByCapability(config, "video").find(
                (value) =>
                    systemModel(value) &&
                    (params.logicalModelId ? logicalModelIDForConfig({ ...config, model: value }) === params.logicalModelId : modelOptionName(value) === params.model && (!params.channelId || resolveModelChannel(config, value)?.id === params.channelId)),
            );
            if (model) setModel(model);
        },
        [config, setModel, systemModel],
    );

    const applyWorkRemix = useCallback(
        (work: EcommerceWorkRemix) => {
            if (!userId || useUserStore.getState().user?.id !== userId) return false;
            if (!REPLACE_KINDS.some((item) => item.id === work.replaceMode)) {
                message.warning("无法识别复刻类型，请重新选择模板");
                return false;
            }
            const config = replaceKindConfig(work.replaceMode as ReplaceKind);
            if (config.comingSoon || disabledKinds?.includes(config.id)) {
                message.warning("功能暂未开放，敬请期待");
                return false;
            }
            const reference = work.materials.find((item) => item.category === "reference_video" && item.resourceId);
            if (!reference || work.materials.some((item) => !item.resourceId)) {
                message.warning("参考素材缺失，请重新选择模板");
                return false;
            }
            const previous = loadVideoDraft(draftOwner);
            if (previous) {
                try {
                    window.localStorage.setItem("ecv-draft-before-remix:" + draftOwner, JSON.stringify(previous));
                } catch {}
            }
            const pool = [...work.materials];
            const next: DraftImage[] = [];
            for (const slot of config.slots) {
                const selected = pool.filter((item) => item.category === slot.category).slice(0, slot.max);
                for (const item of selected) {
                    next.push({ id: createClientUUID(), slot: slot.key, category: slot.category, resourceId: item.resourceId, name: item.name, previewUrl: resourceFileUrl(item.resourceId) });
                    pool.splice(pool.indexOf(item), 1);
                }
            }
            if (pool.some((item) => item.category !== "reference_video")) {
                message.warning("素材与复刻类型不匹配，请重新选择模板");
                return false;
            }
            setFeature("replace");
            setKind(config.id);
            setImages(next);
            setProductName(work.productName || "");
            setAudio("keep");
            setKeepMusic(true);
            setTalking(false);
            setVideo(reference ? { resourceId: reference.resourceId, name: reference.name, previewUrl: resourceFileUrl(reference.resourceId), width: reference.width, height: reference.height, durationMs: reference.durationMs } : null);
            setNotes(work.prompt);
            setMentions([]);
            setLinkText("");
            setTrim(null);
            setRegions(null);
            setSubjectHint(work.subjectHint || "");
            setFaceConsent(false);
            setDraftUser(draftOwner);
            message.success("参考视频和图片已载入，可直接使用或替换素材");
            return true;
        },
        [userId, draftOwner, disabledKinds, message],
    );

    return {
        workspace,
        draftOwner,
        draftHydrated: Boolean(userId) && draftUser === draftOwner,
        applyWorkRemix,
        restoreViralProject,
        setSubmittingGuard,
        profile,
        publicConfig,
        publicConfigError,
        publicConfigLoading,
        refreshPublicConfig,
        buildParameters,
        feature,
        setFeature,
        kind,
        setKind,
        kindConfig,
        images: visibleImages,
        slotImages,
        addImageFiles,
        addPickedImages,
        removeImage,
        video,
        addVideoFile,
        pickVideo,
        removeVideo,
        setVideoMeta,
        trim,
        setTrim,
        regions,
        setRegions,
        keepMusic,
        setKeepMusic,
        talking,
        setTalking,
        effectiveAudio,
        adaptProductSpeech,
        uploadedVoices,
        clipMs,
        linkText,
        setLinkText: changeLinkText,
        linkBusy,
        linkProgress,
        linkError,
        parseLink,
        pasteLink,
        notes,
        bindMention,
        setNotes,
        subjectHint,
        hasProductImage,
        productName,
        productIdentification,
        sourceIdentification,
        setProductName: productIdentification.change,
        setSubjectHint: sourceIdentification.change,
        audio,
        setAudio,
        canGenerateAudio,
        voiceSupported,
        editMode,
        maxVoiceSeconds,
        maxVoiceAudios,
        faceConsent,
        setFaceConsent,
        audioLocked,
        config,
        selectedModel,
        setModel,
        systemModel,
        ratio,
        setRatio,
        ratios,
        resolution,
        setResolution,
        resolutions,
        estimate,
        creditsEnabled,
        estimatedVideoTasks: planSeconds.length,
        referenceSegmentSeconds: segmentSeconds,
        durationWarning,
        outputSeconds,
        compactReference: planSeconds.some((s, i) => s > referenceSeconds[i]),
        missing,
        submitting,
        generate,
        projects,
        addProject,
        loadingProjects,
        refreshProjects,
        regenerate,
        retrySegment,
        edit,
        remove,
        cancel,
        reset,
        maxReferenceSeconds,
        disabledKinds: publicConfig?.disabledKinds || [],
    };
}

export type EcommerceVideoState = ReturnType<typeof useEcommerceVideo>;
