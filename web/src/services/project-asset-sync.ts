import { readVideoSize } from "@/lib/video-size";
import { canvasNodeToAsset, declaredCanvasNodeAssetCategory, findCanvasNodeAsset, requiresMaterializedCanvasAsset, type CanvasAssetSource } from "@/lib/canvas/canvas-node-asset";
import { canvasVideoAssetPreviewUrl } from "@/lib/canvas/canvas-media-preview";
import { readImageMeta } from "@/lib/image-utils";
import { parseAssetStorageDocumentRecovering } from "@/lib/asset-storage-revision";
import { parseBackendGenerationResult, type BackendGenerationResult } from "@/services/api/generation-task";
import { ApiError } from "@/services/api/request";
import { linkProjectAsset, moveProjectAsset, updateProjectAssetCategory } from "@/services/api/projects";
import { resourceIdFromStorageKey, resolveResourceUrl } from "@/services/api/resources";
import type { GenerationTask, GenerationTaskOutput } from "@/services/api/task-center";
import { deleteStoredMedia, getMediaBlob, resolveMediaUrl, setMediaBlob, uploadMediaFile } from "@/services/file-storage";
import { createGenerationTaskMaterializer, createIdempotentMaterializeOutput, materializeEffectKey, type MaterializeGenerationTaskOutput } from "@/services/generation-task-materializer";
import { withGenerationArtifactCommitLock } from "@/services/generation-asset-repository";
import { uploadGeneratedAssetToConfiguredSources } from "@/services/external-asset-sources";
import { getImageBlob, resolveImageUrl, setImageBlob } from "@/services/image-storage";
import { generationArtifactStorageKey, loadOrStoreGenerationArtifact } from "@/services/generation-artifact-sink";
import { createProviderNeutralGenerationTaskEffectStore } from "@/services/provider-neutral-generation-effects";
import { getCachedResourceBlob } from "@/services/resource-blob-cache";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { CanvasSyncPendingError } from "@/lib/canvas/sync-recovery";
import { createCanvasProjectAssetLinkQueue, type PendingCanvasProjectAssetLink } from "@/lib/canvas/project-asset-link-queue";
import { appQueryClient } from "@/lib/query-client";
import { hasRemoteUserDataSyncSession, loadAssetsForUse, saveRemoteUserDataNow, subscribeRemoteUserDataReady } from "@/services/user-data-sync";
import { getActiveUserScope } from "@/lib/user-scope";
import { normalizeAssetCategory } from "@/lib/asset-category";
import { generationAssetTitle } from "@/lib/generation-asset-title";
import { runGenerationConsumer } from "@/services/generation-consumer-lifecycle";
import { ASSET_STORE_KEY, flushAssetStorePersistence, generationAssetId, useAssetStore, type AssetCategory, type AssetStatus, type NewAsset } from "@/stores/use-asset-store";
import type { CanvasNodeData } from "@/types/canvas";

function throwIfAborted(signal?: AbortSignal) {
    if (signal?.aborted) throw new DOMException("The operation was aborted", "AbortError");
}

type EnsureCanvasNodeAssetOptions = {
    canvasId: string;
    domainProjectId?: string;
    node: CanvasNodeData;
    source: CanvasAssetSource;
    taskId?: string;
    category?: AssetCategory;
    folderId?: string;
    signal?: AbortSignal;
};

export type CanvasNodeAssetResult = {
    assetId: string;
    created: boolean;
    linkedToProject: boolean;
    syncPending: boolean;
};

const pendingAssetSyncs = new Map<string, Promise<CanvasNodeAssetResult>>();
const projectAssetLinkQueueKey = "yingce:pending-canvas-project-asset-links";
const projectAssetLinkRetryDelays = [2_000, 4_000, 8_000, 16_000, 30_000] as const;
const projectAssetLinkQueues = new Map<string, ReturnType<typeof createCanvasProjectAssetLinkQueue>>();
const projectAssetLinkFlights = new Map<string, Promise<{ linked: boolean; pending: boolean }>>();
const projectAssetLinkTimers = new Map<string, ReturnType<typeof setTimeout>>();
const projectAssetLinkFailureListeners = new Set<(failure: { domainProjectId: string; message: string }) => void>();
const DEFAULT_RATE_LIMIT_RETRY_MS = 60_000;
const MAX_RATE_LIMIT_RETRY_MS = 5 * 60_000;
const BLOCKED_PROJECT_ASSET_LINK_RETRY_AT = Number.MAX_SAFE_INTEGER;

type CanvasAssetSyncRetryOptions = {
    signal?: AbortSignal;
    maxRetries?: number;
    wait?: (delayMs: number, signal?: AbortSignal) => Promise<void>;
};

function waitForCanvasAssetSyncRetry(delayMs: number, signal?: AbortSignal) {
    return new Promise<void>((resolve, reject) => {
        if (signal?.aborted) {
            reject(new DOMException("The operation was aborted", "AbortError"));
            return;
        }
        const timer = globalThis.setTimeout(() => {
            signal?.removeEventListener("abort", onAbort);
            resolve();
        }, delayMs);
        const onAbort = () => {
            globalThis.clearTimeout(timer);
            reject(new DOMException("The operation was aborted", "AbortError"));
        };
        signal?.addEventListener("abort", onAbort, { once: true });
    });
}

export async function retryCanvasAssetSyncAfterRateLimit<T>(operation: () => Promise<T>, options: CanvasAssetSyncRetryOptions = {}): Promise<T> {
    const maxRetries = Math.max(0, options.maxRetries ?? 2);
    const wait = options.wait ?? waitForCanvasAssetSyncRetry;
    for (let attempt = 0; ; attempt += 1) {
        throwIfAborted(options.signal);
        try {
            return await operation();
        } catch (error) {
            if (!(error instanceof ApiError) || error.status !== 429 || attempt >= maxRetries) throw error;
            const delayMs = Math.min(MAX_RATE_LIMIT_RETRY_MS, Math.max(0, error.retryAfterMs ?? DEFAULT_RATE_LIMIT_RETRY_MS));
            await wait(delayMs, options.signal);
        }
    }
}

export function ensureCanvasNodeAsset(options: EnsureCanvasNodeAssetOptions) {
    const scope = getActiveUserScope();
    const taskIdentity = options.taskId || options.node.metadata?.taskId || options.node.metadata?.storageKey || options.node.id;
    const identity = options.node.metadata?.imageLayerGroup || options.node.metadata?.layerExtraction || options.node.metadata?.emotionEdit?.editRegion ? `${taskIdentity}:${options.node.metadata.storageKey || ""}` : taskIdentity;
    const key = [scope, options.domainProjectId || "personal", options.canvasId, options.node.id, identity].join(":");
    const pending = pendingAssetSyncs.get(key);
    if (pending) return pending;
    const request = runGenerationConsumer(options.signal, (signal) => persistCanvasNodeAsset({ ...options, signal })).finally(() => pendingAssetSyncs.delete(key));
    pendingAssetSyncs.set(key, request);
    return request;
}

export function subscribeCanvasProjectAssetLinkFailures(listener: (failure: { domainProjectId: string; message: string }) => void) {
    projectAssetLinkFailureListeners.add(listener);
    return () => {
        projectAssetLinkFailureListeners.delete(listener);
    };
}

async function persistCanvasNodeAsset(options: EnsureCanvasNodeAssetOptions): Promise<CanvasNodeAssetResult> {
    throwIfAborted(options.signal);
    const store = useAssetStore.getState();
    let asset = findCanvasNodeAsset(store.assets, options.node, options.canvasId, options.taskId);
    if (!asset && options.node.metadata?.assetId) {
        await loadAssetsForUse([options.node.metadata.assetId]);
        throwIfAborted(options.signal);
        asset = findCanvasNodeAsset(useAssetStore.getState().assets, options.node, options.canvasId, options.taskId);
    }
    const declaredCategory = options.category || declaredCanvasNodeAssetCategory(options.node);
    let created = false;
    if (!asset) {
        // 受管生成结果必须采用已登记的身份，不能以随机 ID 再建一份。
        if (requiresMaterializedCanvasAsset(options.node, options.taskId)) throw new Error("生成素材尚未加载，请重新读取生成结果");
        const input = canvasNodeToAsset(options.node, { canvasId: options.canvasId, source: options.source, taskId: options.taskId });
        if (!input) throw new Error("当前节点没有可保存的素材内容");
        const assetId = store.addAsset(options.category ? { ...input, category: options.category } : input);
        asset = useAssetStore.getState().assets.find((item) => item.id === assetId);
        created = true;
    }
    if (!asset) throw new Error("素材写入本地失败");
    if (declaredCategory && asset.category !== declaredCategory) {
        store.updateAsset(asset.id, { category: declaredCategory });
        asset = useAssetStore.getState().assets.find((item) => item.id === asset?.id) || asset;
    }
    // 生成结果先以本地资产完成闭环；未建立云端同步会话时，后续登录同步会
    // 继续上传素材和画布，不能把一个可恢复的本地成功报告成失败。
    if (!options.domainProjectId && !hasRemoteUserDataSyncSession()) return { assetId: asset.id, created, linkedToProject: false, syncPending: false };
    if (options.domainProjectId) {
        const sync = await syncAssetToProject(asset.id, options.domainProjectId, declaredCategory, options.folderId, options.signal);
        return { assetId: asset.id, created, linkedToProject: sync.linked, syncPending: sync.pending };
    }
    try {
        await saveRemoteUserDataNow([]);
        throwIfAborted(options.signal);
        return { assetId: asset.id, created, linkedToProject: false, syncPending: false };
    } catch (error) {
        if (!isRetryableCanvasAssetSyncError(error)) throw error;
        return { assetId: asset.id, created, linkedToProject: false, syncPending: true };
    }
}

function projectAssetLinkQueueForScope(scope: string) {
    let queue = projectAssetLinkQueues.get(scope);
    if (!queue) {
        queue = createCanvasProjectAssetLinkQueue(localForageStorageForScope(scope), projectAssetLinkQueueKey);
        projectAssetLinkQueues.set(scope, queue);
    }
    return queue;
}

function projectAssetLinkFlightKey(scope: string, job: PendingCanvasProjectAssetLink) {
    return `${scope}\0${job.domainProjectId}\0${job.assetId}`;
}

function isRetryableCanvasAssetSyncError(error: unknown) {
    if (error instanceof DOMException && error.name === "AbortError") return false;
    if (error instanceof CanvasSyncPendingError) return true;
    if (error instanceof ApiError) return error.retryable || error.status === undefined;
    if (typeof error === "object" && error !== null && "permanent" in error) return (error as { permanent?: unknown }).permanent !== true;
    return true;
}

function isOnline() {
    return typeof navigator === "undefined" || navigator.onLine !== false;
}

function projectAssetLinkRetryDelay(job: PendingCanvasProjectAssetLink, error: unknown) {
    const index = Math.min(job.attempts, projectAssetLinkRetryDelays.length - 1);
    const delay = projectAssetLinkRetryDelays[index];
    const retryAfterMs = error instanceof ApiError ? error.retryAfterMs || 0 : 0;
    return Math.max(delay, retryAfterMs);
}

function scheduleCanvasProjectAssetLinkRetry(scope: string, delayMs = 0) {
    const current = projectAssetLinkTimers.get(scope);
    if (current) clearTimeout(current);
    const timer = setTimeout(
        () => {
            projectAssetLinkTimers.delete(scope);
            void retryPendingCanvasProjectAssetLinks(scope).catch((error) => console.warn("云端项目资产关联重试失败", error));
        },
        Math.max(0, delayMs),
    );
    projectAssetLinkTimers.set(scope, timer);
}

async function scheduleNextCanvasProjectAssetLinkRetry(scope: string) {
    if (scope !== getActiveUserScope() || !hasRemoteUserDataSyncSession() || !isOnline()) return;
    const entries = await projectAssetLinkQueueForScope(scope).list();
    const nextAttemptAt = entries.reduce((next, entry) => Math.min(next, entry.nextAttemptAt), BLOCKED_PROJECT_ASSET_LINK_RETRY_AT);
    if (nextAttemptAt === BLOCKED_PROJECT_ASSET_LINK_RETRY_AT) {
        const timer = projectAssetLinkTimers.get(scope);
        if (timer) clearTimeout(timer);
        projectAssetLinkTimers.delete(scope);
        return;
    }
    scheduleCanvasProjectAssetLinkRetry(scope, Math.max(0, nextAttemptAt - Date.now()));
}

async function attemptCanvasProjectAssetLink(job: PendingCanvasProjectAssetLink, scope: string, signal?: AbortSignal) {
    const key = projectAssetLinkFlightKey(scope, job);
    const existing = projectAssetLinkFlights.get(key);
    if (existing) return existing;
    const queue = projectAssetLinkQueueForScope(scope);
    const operation = (async () => {
        if (signal?.aborted) throw new DOMException("The operation was aborted", "AbortError");
        if (scope !== getActiveUserScope()) throw new DOMException("The operation was aborted", "AbortError");
        if (!hasRemoteUserDataSyncSession() || !isOnline()) return { linked: false, pending: true };
        try {
            await performCanvasProjectAssetLink(job, scope, signal);
            const removed = await queue.remove(job);
            if (!removed) {
                scheduleCanvasProjectAssetLinkRetry(scope);
                return { linked: false, pending: true };
            }
            void appQueryClient.invalidateQueries({ queryKey: ["project", job.domainProjectId] });
            void scheduleNextCanvasProjectAssetLinkRetry(scope).catch((error) => console.warn("读取项目资产重试队列失败", error));
            return { linked: true, pending: false };
        } catch (error) {
            if ((error instanceof DOMException && error.name === "AbortError") || scope !== getActiveUserScope()) throw error;
            if (isRetryableCanvasAssetSyncError(error)) {
                await queue.update(job, {
                    attempts: job.attempts + 1,
                    nextAttemptAt: Date.now() + projectAssetLinkRetryDelay(job, error),
                });
                await scheduleNextCanvasProjectAssetLinkRetry(scope);
                return { linked: false, pending: true };
            }
            await queue.update(job, { attempts: job.attempts, nextAttemptAt: BLOCKED_PROJECT_ASSET_LINK_RETRY_AT });
            await scheduleNextCanvasProjectAssetLinkRetry(scope);
            throw error;
        }
    })();
    projectAssetLinkFlights.set(key, operation);
    try {
        return await operation;
    } finally {
        if (projectAssetLinkFlights.get(key) === operation) projectAssetLinkFlights.delete(key);
    }
}

async function performCanvasProjectAssetLink(job: PendingCanvasProjectAssetLink, scope: string, signal?: AbortSignal) {
    const ensureCurrentScope = () => {
        throwIfAborted(signal);
        if (scope !== getActiveUserScope()) throw new DOMException("The operation was aborted", "AbortError");
    };
    ensureCurrentScope();
    let asset = useAssetStore.getState().assets.find((candidate) => candidate.id === job.assetId);
    if (!asset) {
        await loadAssetsForUse([job.assetId]);
        ensureCurrentScope();
        asset = useAssetStore.getState().assets.find((candidate) => candidate.id === job.assetId);
    }
    if (!asset) throw new Error("素材写入本地失败");
    const category = job.category as AssetCategory | undefined;
    const linkedProjectIds = Array.isArray(asset.metadata?.projectIds) ? asset.metadata.projectIds.filter((id): id is string => typeof id === "string") : [];
    if (linkedProjectIds.includes(job.domainProjectId)) {
        if (job.folderId !== undefined) await moveProjectAsset(job.domainProjectId, asset.id, job.folderId, signal);
        ensureCurrentScope();
        return;
    }

    // 项目关联依赖后端 assets 记录，先强制完成素材同步，不能依赖延迟自动同步的时序。
    await saveRemoteUserDataNow([]);
    ensureCurrentScope();
    const { asset: linkedAsset } = await linkProjectAsset(
        job.domainProjectId,
        {
            assetId: asset.id,
            category: normalizeAssetCategory(category || asset.category),
            folderId: job.folderId,
        },
        signal,
    );
    ensureCurrentScope();
    let linked = category && linkedAsset.category !== category ? (await updateProjectAssetCategory(job.domainProjectId, asset.id, category, signal)).asset : linkedAsset;
    if (job.folderId !== undefined && (linked.folderId || "") !== job.folderId) linked = (await moveProjectAsset(job.domainProjectId, asset.id, job.folderId, signal)).asset;
    ensureCurrentScope();
    useAssetStore.getState().updateAsset(asset.id, {
        category: normalizeAssetCategory(linked.category),
        status: linked.status as AssetStatus,
        primaryVersionId: linked.primaryVersionId,
        metadata: { ...asset.metadata, projectIds: [...new Set([...linkedProjectIds, job.domainProjectId])] },
    });
    await saveRemoteUserDataNow([]);
    ensureCurrentScope();
}

async function retryPendingCanvasProjectAssetLinks(scope = getActiveUserScope()) {
    if (scope !== getActiveUserScope() || !hasRemoteUserDataSyncSession() || !isOnline()) return;
    const queue = projectAssetLinkQueueForScope(scope);
    const entries = await queue.list();
    for (const entry of entries) {
        if (scope !== getActiveUserScope()) return;
        if (entry.nextAttemptAt > Date.now()) continue;
        try {
            await attemptCanvasProjectAssetLink(entry, scope);
        } catch (error) {
            console.warn("云端项目资产关联需要处理", error);
            if (!isRetryableCanvasAssetSyncError(error)) {
                for (const listener of projectAssetLinkFailureListeners) {
                    listener({ domainProjectId: entry.domainProjectId, message: error instanceof Error ? error.message : "未知错误" });
                }
            }
        }
    }
    await scheduleNextCanvasProjectAssetLinkRetry(scope);
}

async function resumePendingCanvasProjectAssetLinks(scope = getActiveUserScope()) {
    if (scope !== getActiveUserScope() || !hasRemoteUserDataSyncSession()) return;
    const queue = projectAssetLinkQueueForScope(scope);
    for (const entry of await queue.list()) {
        if (entry.nextAttemptAt !== BLOCKED_PROJECT_ASSET_LINK_RETRY_AT) continue;
        await queue.update(entry, { attempts: 0, nextAttemptAt: Date.now() });
    }
    await retryPendingCanvasProjectAssetLinks(scope);
}

subscribeRemoteUserDataReady(() => resumePendingCanvasProjectAssetLinks());
if (typeof window !== "undefined") {
    window.addEventListener("online", () => retryPendingCanvasProjectAssetLinks());
}

async function syncAssetToProject(assetId: string, domainProjectId: string, category?: AssetCategory, folderId?: string, signal?: AbortSignal) {
    throwIfAborted(signal);
    const scope = getActiveUserScope();
    const job = await projectAssetLinkQueueForScope(scope).upsert({ assetId, domainProjectId, category, folderId });
    if (job.nextAttemptAt > Date.now() && job.nextAttemptAt !== BLOCKED_PROJECT_ASSET_LINK_RETRY_AT) return { linked: false, pending: true };
    return attemptCanvasProjectAssetLink(job, scope, signal);
}

function generationTaskResult(task: GenerationTask): BackendGenerationResult {
    if (task.resultJson) return parseBackendGenerationResult(task);
    if (!task.previewUrl) return {};
    return task.previewKind === "video" ? { mode: "video", video: { dataUrl: task.previewUrl } } : { mode: "image", images: [{ dataUrl: task.previewUrl }] };
}

export function projectGenerationTaskResult(task: GenerationTask, result?: BackendGenerationResult): GenerationTask {
    const projectedResult = result ?? generationTaskResult(task);
    const outputs: GenerationTaskOutput[] = projectedResult.images?.length
        ? projectedResult.images.map((image, outputIndex) => ({
              outputIndex,
              mediaType: "image" as const,
              ...(image.storageKey ? { providerArtifactRef: image.storageKey } : {}),
          }))
        : projectedResult.video
          ? [
                {
                    outputIndex: 0,
                    mediaType: "video" as const,
                    ...(projectedResult.video.storageKey ? { providerArtifactRef: projectedResult.video.storageKey } : {}),
                },
            ]
          : projectedResult.audio
            ? [
                  {
                      outputIndex: 0,
                      mediaType: "audio" as const,
                      ...(projectedResult.audio.storageKey ? { providerArtifactRef: projectedResult.audio.storageKey } : {}),
                  },
              ]
            : (task.outputs?.map((output) => ({ ...output })) ?? []);

    return {
        ...task,
        ...(result ? { resultJson: JSON.stringify(result) } : {}),
        outputs,
        ...(task.status === "succeeded" && outputs.length && !outputs.every((output) => output.materializedAssetId) ? { resultState: "PENDING_MATERIALIZATION" as const } : {}),
    };
}

async function storedGenerationImage(result: NonNullable<BackendGenerationResult["images"]>[number], effectKey: string, scope: string, signal?: AbortSignal) {
    throwIfAborted(signal);
    if (result.storageKey) {
        const url = await resolveImageUrl(result.storageKey, result.dataUrl);
        if (!url) throw new Error("图片结果资源不可用");
        const meta = result.width && result.height ? undefined : await readImageMeta(url, signal);
        throwIfAborted(signal);
        return {
            url,
            storageKey: result.storageKey,
            width: result.width || meta?.width || 1024,
            height: result.height || meta?.height || 1024,
            bytes: result.bytes || 0,
            mimeType: result.mimeType || "image/png",
        };
    }
    const storageKey = generationArtifactStorageKey(effectKey, "image", scope);
    const blob = await loadOrStoreGenerationArtifact({
        effectKey: storageKey,
        read: (key) => getImageBlob(key),
        materialize: async () => (await fetch(result.dataUrl, { signal })).blob(),
        write: async (key, artifact) => {
            await setImageBlob(key, artifact);
        },
    });
    throwIfAborted(signal);
    // 与视频/音频一致：生成结果不能只停留在 IndexedDB——对话恢复时 Object URL 已失效，
    // 本地键也无法跨设备解析（这是画布生成图片跨端加载异常的根因）。先保留本地副本，
    // 再用同一 effect key 幂等上传资源库，节点引用随上传结果改写为资源库存储键。
    const uploaded = await uploadMediaFile(blob, "generation-image", undefined, {
        idempotencyKey: storageKey,
        fileName: "generated.png",
    });
    throwIfAborted(signal);
    if (uploaded.storageKey !== storageKey) await deleteStoredMedia([storageKey]);
    const url = await resolveMediaUrl(uploaded.storageKey, uploaded.url);
    throwIfAborted(signal);
    if (!url) throw new Error("图片结果资源不可用");
    const meta = result.width && result.height ? undefined : await readImageMeta(url, signal);
    throwIfAborted(signal);
    return {
        url,
        storageKey: uploaded.storageKey,
        width: result.width || meta?.width || uploaded.width || 1024,
        height: result.height || meta?.height || uploaded.height || 1024,
        bytes: uploaded.bytes || blob.size,
        mimeType: uploaded.mimeType || result.mimeType || blob.type || "image/png",
    };
}

async function storedGenerationMedia(dataUrl: string, effectKey: string, mediaType: "video" | "audio", metadata: { width?: number; height?: number; durationMs?: number; bytes?: number; mimeType: string }, scope: string, signal?: AbortSignal) {
    throwIfAborted(signal);
    const storageKey = generationArtifactStorageKey(effectKey, mediaType, scope);
    const blob = await loadOrStoreGenerationArtifact({
        effectKey: storageKey,
        read: (key) => getMediaBlob(key),
        materialize: async () => (await fetch(dataUrl, { signal })).blob(),
        write: async (key, artifact) => {
            await setMediaBlob(key, artifact);
        },
    });
    throwIfAborted(signal);
    // 生成结果不能只停留在 IndexedDB：对话恢复时 Object URL 已失效，而 data URL 对较大
    // 视频也会让播放器无法稳定起播。先保留本地副本，再用同一 effect key 幂等上传资源库。
    const uploaded = await uploadMediaFile(blob, `generation-${mediaType}`, undefined, {
        idempotencyKey: storageKey,
        fileName: `generated.${mediaType === "video" ? "mp4" : "mp3"}`,
    });
    throwIfAborted(signal);
    if (uploaded.storageKey !== storageKey) await deleteStoredMedia([storageKey]);
    const url = await resolveMediaUrl(uploaded.storageKey, uploaded.url);
    throwIfAborted(signal);
    if (!url) throw new Error(`${mediaType === "video" ? "视频" : "音频"}结果资源不可用`);
    return {
        url,
        storageKey: uploaded.storageKey,
        coverUrl: uploaded.preview?.url,
        width: uploaded.width || metadata.width,
        height: uploaded.height || metadata.height,
        durationMs: uploaded.durationMs || metadata.durationMs,
        bytes: uploaded.bytes || metadata.bytes || blob.size,
        mimeType: uploaded.mimeType || metadata.mimeType || blob.type,
    };
}

async function cachedRemoteGenerationVideo(video: NonNullable<BackendGenerationResult["video"]>, signal?: AbortSignal) {
    if (!video.storageKey) throw new Error("生成视频缺少云端资源标识");
    throwIfAborted(signal);
    // 后端任务成功即代表视频已作为资源持久化；登记素材只需要可用的展示地址。
    // 整段下载到浏览器只是本地缓存加速层：大视频超时或跨域下载失败不能让已落库的作品在页面上“消失”，
    // 所以缓存放到后台预热，不阻塞素材登记或画布节点回写。
    void getCachedResourceBlob(video.storageKey).catch(() => undefined);
    const url = await resolveMediaUrl(video.storageKey, video.dataUrl);
    throwIfAborted(signal);
    if (!url) throw new Error("生成视频资源地址为空，未标记为成功");
    return {
        url,
        storageKey: video.storageKey,
        coverUrl: undefined,
        width: video.width || 0,
        height: video.height || 0,
        durationMs: video.durationMs,
        bytes: video.bytes || 0,
        mimeType: video.mimeType || "video/mp4",
    };
}

async function generationOutputAsset(input: Parameters<MaterializeGenerationTaskOutput>[0], scope: string): Promise<NewAsset> {
    throwIfAborted(input.signal);
    const result = generationTaskResult(input.task);
    const title = generationAssetTitle(input.task, input.output.mediaType, input.output.outputIndex, input.task.outputs?.length || result.images?.length || 1);
    const metadata = {
        source: "generation-task",
        generationEffectKey: input.effectKey,
        taskId: input.task.id,
        outputIndex: input.output.outputIndex,
        conversationId: input.task.clientContext?.conversationId,
        messageId: input.task.clientContext?.messageId,
        batchIndex: input.task.clientContext?.batchIndex,
    };

    if (input.output.mediaType === "image") {
        const image = result.images?.[input.output.outputIndex];
        if (!image) throw new Error("生成任务缺少图片输出");
        const stored = await storedGenerationImage(image, input.effectKey, scope, input.signal);
        return {
            kind: "image",
            title,
            category: "material",
            coverUrl: stored.url,
            tags: ["生成"],
            status: "confirmed",
            source: "生成任务",
            metadata,
            data: {
                dataUrl: stored.url,
                storageKey: stored.storageKey,
                width: stored.width,
                height: stored.height,
                bytes: stored.bytes,
                mimeType: stored.mimeType,
            },
        };
    }

    if (input.output.mediaType === "video") {
        const video = result.video;
        if (!video) throw new Error("生成任务缺少视频输出");
        const stored = video.storageKey
            ? await cachedRemoteGenerationVideo(video, input.signal)
            : video.dataUrl
              ? await storedGenerationMedia(
                  video.dataUrl,
                  input.effectKey,
                  "video",
                  {
                      width: video.width,
                      height: video.height,
                      durationMs: video.durationMs,
                      bytes: video.bytes,
                      mimeType: video.mimeType || "video/mp4",
                  },
                  scope,
                  input.signal,
              )
              : await cachedRemoteGenerationVideo(video, input.signal);
        if (!stored.url) throw new Error("视频结果资源不可用");
        const measuredSize = stored.width && stored.height ? undefined : await readVideoSize(stored.url, input.signal);
        throwIfAborted(input.signal);
        return {
            kind: "video",
            title,
            category: "material",
            coverUrl: canvasVideoAssetPreviewUrl(stored.url, stored.coverUrl),
            tags: ["生成"],
            status: "confirmed",
            source: "生成任务",
            metadata,
            data: {
                url: stored.url,
                storageKey: stored.storageKey,
                width: measuredSize?.width ?? stored.width!,
                height: measuredSize?.height ?? stored.height!,
                durationMs: stored.durationMs,
                bytes: stored.bytes,
                mimeType: stored.mimeType || "video/mp4",
            },
        };
    }

    const audio = result.audio;
    if (!audio) throw new Error("生成任务缺少音频输出");
    const stored = audio.storageKey && resourceIdFromStorageKey(audio.storageKey)
        ? {
              url: await resolveMediaUrl(audio.storageKey, audio.dataUrl),
              storageKey: audio.storageKey,
              durationMs: audio.durationMs,
              bytes: audio.bytes || 0,
              mimeType: audio.mimeType || "audio/mpeg",
          }
        : audio.dataUrl
          ? await storedGenerationMedia(
              audio.dataUrl,
              input.effectKey,
              "audio",
              {
                  durationMs: audio.durationMs,
                  bytes: audio.bytes,
                  mimeType: audio.mimeType || "audio/mpeg",
              },
              scope,
              input.signal,
          )
          : {
                url: await resolveMediaUrl(audio.storageKey, audio.dataUrl),
                storageKey: audio.storageKey || "",
                durationMs: audio.durationMs,
                bytes: audio.bytes || 0,
                mimeType: audio.mimeType || "audio/mpeg",
            };
    if (!stored.url) throw new Error("音频结果资源不可用");
    return {
        kind: "audio",
        title,
        category: "material",
        coverUrl: "",
        tags: ["生成"],
        status: "confirmed",
        source: "生成任务",
        metadata,
        data: {
            url: stored.url,
            storageKey: stored.storageKey,
            durationMs: stored.durationMs,
            bytes: stored.bytes,
            mimeType: stored.mimeType || "audio/mpeg",
        },
    };
}

const materializeGenerationOutput: MaterializeGenerationTaskOutput = createIdempotentMaterializeOutput({
    async insertOrReturnAsset(input) {
        const scope = getActiveUserScope();
        const assetId = await withGenerationArtifactCommitLock(
            scope,
            async () => {
                throwIfAborted(input.signal);
                const asset = await generationOutputAsset(input, scope);
                throwIfAborted(input.signal);
                const createdAssetId = await useAssetStore.getState().addGenerationAsset(input.effectKey, asset, input.signal);
                throwIfAborted(input.signal);
                return createdAssetId;
            },
        );
        const storedAsset = useAssetStore.getState().assets.find((candidate) => candidate.id === assetId);
        if (storedAsset) {
            const syncResult = await uploadGeneratedAssetToConfiguredSources(storedAsset, input.signal);
            throwIfAborted(input.signal);
            if (syncResult.records.length) {
                const currentAsset = useAssetStore.getState().assets.find((candidate) => candidate.id === assetId) || storedAsset;
                useAssetStore.getState().updateAsset(assetId, {
                    metadata: { ...currentAsset.metadata, externalSync: syncResult.records },
                });
            }
        }
        return assetId;
    },
});

function remoteGenerationTaskMaterializer() {
    return createGenerationTaskMaterializer({
        // 每个页面实例持有自己的租约；共享浏览器 storage + Web Lock 提供跨标签原子权威。
        effects: createProviderNeutralGenerationTaskEffectStore({ requireCrossRealmLock: true }),
        materializeOutput: materializeGenerationOutput,
    });
}

function generationTaskMaterializer(task: GenerationTask) {
    return remoteGenerationTaskMaterializer();
}

/** 生成结果对应的素材已被用户从素材库删除：这是终态，重新获取不会恢复，也不能复活素材。 */
export class GenerationOutputAssetDeletedError extends Error {
    constructor() {
        super("生成任务输出素材已被用户删除");
        this.name = "GenerationOutputAssetDeletedError";
    }
}

export function isGenerationOutputAssetDeletedError(error: unknown): boolean {
    for (let current = error, depth = 0; current && depth < 5; current = (current as { cause?: unknown }).cause, depth += 1) {
        if (current instanceof GenerationOutputAssetDeletedError) return true;
        if (current instanceof Error && (current.message === "生成任务输出素材已被用户删除" || current.message === "生成素材已被用户删除")) return true;
    }
    return false;
}

export async function materializeGenerationTaskAssets(task: GenerationTask, signal?: AbortSignal): Promise<GenerationTask> {
    const scope = getActiveUserScope();
    const ensureCurrentScope = () => {
        throwIfAborted(signal);
        if (scope !== getActiveUserScope()) throw new DOMException("账号已切换，无法恢复生成素材", "AbortError");
    };
    const projected = projectGenerationTaskResult(task);
    const materialized = await generationTaskMaterializer(task).materialize(projected, signal);
    ensureCurrentScope();
    const assetIds = [...new Set((materialized.outputs || []).map((output) => output.materializedAssetId).filter((id): id is string => Boolean(id)))];
    if (!assetIds.length) return materialized;
    const readTombstones = async () => {
        await flushAssetStorePersistence();
        ensureCurrentScope();
        const document = parseAssetStorageDocumentRecovering(await localForageStorageForScope(scope).getItem(ASSET_STORE_KEY)).document;
        ensureCurrentScope();
        return document.tombstones.assets;
    };

    const initialTombstones = await readTombstones();
    if (assetIds.some((id) => Boolean(initialTombstones[id]))) throw new GenerationOutputAssetDeletedError();

    const loadedIds = new Set(useAssetStore.getState().assets.map((asset) => asset.id));
    const missingIds = assetIds.filter((id) => !loadedIds.has(id));
    if (missingIds.length) {
        try {
            await loadAssetsForUse(missingIds);
        } catch (error) {
            // 本机与云端都找不到时不立即报错：物化记录可能早于素材落盘，或素材从未同步成功。
            // 下面按任务结果重新登记同一 ID 的素材；用户删除的素材有墓碑，不会被复活。
            if (error instanceof Error && error.name === "AbortError") throw error;
        }
    }
    ensureCurrentScope();
    const tombstones = await readTombstones();
    if (assetIds.some((id) => Boolean(tombstones[id]))) throw new GenerationOutputAssetDeletedError();

    const availableIds = new Set(useAssetStore.getState().assets.map((asset) => asset.id));
    for (const output of materialized.outputs || []) {
        if (!output.materializedAssetId || availableIds.has(output.materializedAssetId)) continue;
        // 物化 effect 已完成但素材缺失：按同一 effectKey 重新登记。只在素材 ID 正是该 effectKey 派生的 ID 时补登，
        // 结果与原记录一致；来历不明的 ID 不重建，避免凭空生成新素材。
        const effectKey = materializeEffectKey(task.id, output.outputIndex);
        if ((await generationAssetId(effectKey)) !== output.materializedAssetId) throw new Error("生成任务输出素材不存在");
        const result = await materializeGenerationOutput({ task: projected, output, effectKey, signal });
        ensureCurrentScope();
        if (result.materializedAssetId !== output.materializedAssetId) throw new Error("生成任务输出素材不存在");
        availableIds.add(result.materializedAssetId);
    }
    const unavailableId = assetIds.find((id) => !new Set(useAssetStore.getState().assets.map((asset) => asset.id)).has(id));
    if (unavailableId) throw new Error("生成任务输出素材不存在");
    return materialized;
}

export function attachGenerationTaskNode(task: GenerationTask, nodeId: string, outputIndex: number, consumer: Parameters<ReturnType<typeof generationTaskMaterializer>["attachNode"]>[3], signal?: AbortSignal) {
    return generationTaskMaterializer(task).attachNode(task, nodeId, outputIndex, consumer, signal);
}

export function attachGenerationTaskMessage(task: GenerationTask, messageId: string, outputIndex: number, consumer: Parameters<ReturnType<typeof generationTaskMaterializer>["attachMessage"]>[3], signal?: AbortSignal) {
    return generationTaskMaterializer(task).attachMessage(task, messageId, outputIndex, consumer, signal);
}

export function resumeGenerationTaskAgent(task: GenerationTask, continuationId: string, consumer: Parameters<ReturnType<typeof generationTaskMaterializer>["resumeAgent"]>[2], signal?: AbortSignal) {
    return generationTaskMaterializer(task).resumeAgent(task, continuationId, consumer, signal);
}

export async function consumeGenerationTaskNode(
    task: GenerationTask,
    nodeId: string,
    outputIndex: number,
    consumer: (input: { task: GenerationTask; output: GenerationTaskOutput; effectKey: string; signal?: AbortSignal }) => Promise<void> | void,
    dependencies: {
        signal?: AbortSignal;
        managed?: true;
        materialize?: typeof materializeGenerationTaskAssets;
        attachNode?: typeof attachGenerationTaskNode;
    } = {},
): Promise<GenerationTask> {
    if (!dependencies.managed) {
        return runGenerationConsumer(dependencies.signal, (signal) => consumeGenerationTaskNode(task, nodeId, outputIndex, consumer, { ...dependencies, signal, managed: true }));
    }
    const materialized = await (dependencies.materialize ?? materializeGenerationTaskAssets)(task, dependencies.signal);
    const output = materialized.outputs?.find((candidate) => candidate.outputIndex === outputIndex);
    if (!output?.materializedAssetId) throw new Error("生成任务输出尚未物化");
    await (dependencies.attachNode ?? attachGenerationTaskNode)(
        materialized,
        nodeId,
        outputIndex,
        async ({ effectKey, signal }) => {
            await consumer({ task: materialized, output, effectKey, signal });
        },
        dependencies.signal,
    );
    return materialized;
}

export async function consumeGenerationTaskAgent(
    task: GenerationTask,
    continuationId: string,
    consumer: (input: { task: GenerationTask; effectKey: string; signal?: AbortSignal }) => Promise<void> | void,
    dependencies: {
        signal?: AbortSignal;
        managed?: true;
        materialize?: typeof materializeGenerationTaskAssets;
        resumeAgent?: typeof resumeGenerationTaskAgent;
    } = {},
): Promise<GenerationTask> {
    if (!dependencies.managed) {
        return runGenerationConsumer(dependencies.signal, (signal) => consumeGenerationTaskAgent(task, continuationId, consumer, { ...dependencies, signal, managed: true }));
    }
    const materialized = task.outputs?.length ? await (dependencies.materialize ?? materializeGenerationTaskAssets)(task, dependencies.signal) : task;
    await (dependencies.resumeAgent ?? resumeGenerationTaskAgent)(
        materialized,
        continuationId,
        async ({ effectKey, signal }) => {
            await consumer({ task: materialized, effectKey, signal });
        },
        dependencies.signal,
    );
    return materialized;
}

export async function consumeGenerationTaskMessage(
    task: GenerationTask,
    messageId: string,
    consumer: (input: { task: GenerationTask; resultUrls: string[]; resultStorageKeys: string[]; effectKey: string; signal?: AbortSignal }) => Promise<void> | void,
    dependencies: {
        signal?: AbortSignal;
        managed?: true;
        materialize?: typeof materializeGenerationTaskAssets;
        materializedUrls?: typeof generationTaskMaterializedUrls;
        materializedStorageKeys?: typeof generationTaskMaterializedStorageKeys;
        attachMessage?: typeof attachGenerationTaskMessage;
    } = {},
): Promise<GenerationTask> {
    if (!dependencies.managed) {
        return runGenerationConsumer(dependencies.signal, (signal) => consumeGenerationTaskMessage(task, messageId, consumer, { ...dependencies, signal, managed: true }));
    }
    const materialized = await (dependencies.materialize ?? materializeGenerationTaskAssets)(task, dependencies.signal);
    const resultUrls = (dependencies.materializedUrls ?? generationTaskMaterializedUrls)(materialized);
    const resultStorageKeys = (dependencies.materializedStorageKeys ?? generationTaskMaterializedStorageKeys)(materialized);
    const attach = dependencies.attachMessage ?? attachGenerationTaskMessage;
    const outputs = materialized.outputs?.filter((output) => output.materializedAssetId) ?? [];
    for (const output of outputs) {
        await attach(
            materialized,
            messageId,
            output.outputIndex,
            async ({ effectKey, signal }) => {
                await consumer({ task: materialized, resultUrls, resultStorageKeys, effectKey, signal });
            },
            dependencies.signal,
        );
    }
    return materialized;
}

export function generationTaskMaterializedUrls(task: GenerationTask): string[] {
    const assets = useAssetStore.getState().assets;
    return (task.outputs || []).flatMap((output) => {
        const asset = output.materializedAssetId ? assets.find((candidate) => candidate.id === output.materializedAssetId) : undefined;
        if (!asset) return [];
        if (asset.kind === "image") return [asset.data.dataUrl || asset.coverUrl].filter(Boolean);
        if (asset.kind === "video" || asset.kind === "audio") return [asset.data.url].filter(Boolean);
        return [];
    });
}

/**
 * 返回生成结果的稳定素材定位符。对于远程资源是 resource:<id>，对于本地降级素材是
 * 本地 IndexedDB storageKey。它可以持久化到历史记录，不能被短时效签名 URL 替代。
 */
export function generationTaskMaterializedStorageKeys(task: GenerationTask): string[] {
    const assets = useAssetStore.getState().assets;
    return (task.outputs || []).flatMap((output) => {
        const asset = output.materializedAssetId ? assets.find((candidate) => candidate.id === output.materializedAssetId) : undefined;
        const storageKey = asset && (asset.kind === "image" || asset.kind === "video" || asset.kind === "audio") ? asset.data.storageKey : "";
        if (storageKey) return [storageKey];
        // 物化结果复用时（幂等命中、换标签页、素材尚未同步）本地索引里可能没有这条素材，
        // 结果自己带着稳定的 resource:<id>；丢掉它会把已经生成成功的结果判成无法读取，
        // 展示地址随后仍由渲染层按需续签。
        return output.providerArtifactRef ? [output.providerArtifactRef] : [];
    });
}
