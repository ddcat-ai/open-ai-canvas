import localforage from "localforage";
import { nanoid } from "nanoid";

import { assertCurrentUserSession, captureUserSession, getActiveUserScope } from "@/lib/user-scope";
import { captureVideoPoster, detectVideoAudioTrackFromBlob } from "@/lib/video-poster";
import { getResourceAccess, resolveResourceAccessURL, resourceFileUrl, resourceIdFromStorageKey, resourceStorageKey, ResourceUploadError, uploadResourceFile, type ResourceAccessVariant } from "@/services/api/resources";
import { uploadImage, type UploadedImage } from "@/services/image-storage";
import { getCachedResourceBlob, primeResourceBlobCache } from "@/services/resource-blob-cache";
import { assertLocalMediaSession, localMediaSession, peekLocalMediaObjectUrl, releaseLocalMediaObjectUrls, storeLocalMediaObjectUrl } from "@/services/local-media-object-urls";

export type UploadedFile = {
    url: string;
    storageKey: string;
    bytes: number;
    mimeType: string;
    width?: number;
    height?: number;
    durationMs?: number;
    hasAudio?: boolean;
    preview?: UploadedImage;
    /**
     * true 表示直传失败、文件当前只存在于本机 IndexedDB。语义与 UploadedImage 一致：
     * 云端数据同步会用同一幂等键重传，但在那之前 `url` 是页面级 objectURL，刷新即失效。
     */
    pendingRemoteUpload?: boolean;
    /** 直传失败原因，仅在 pendingRemoteUpload 为 true 时有值。 */
    remoteUploadError?: string;
};

const store = localforage.createInstance({ name: "yingce", storeName: "media_files" });

export type MediaUploadOptions = {
    signal?: AbortSignal;
    expectedUserId?: string;
    idempotencyKey?: string;
    fileName?: string;
};

export async function uploadMediaFile(input: Blob, prefix = "file", onProgress?: (uploadedBytes: number, totalBytes: number) => void, options: MediaUploadOptions = {}): Promise<UploadedFile> {
    // 直传和失败后的本地同步必须复用同一上传身份，避免响应丢失后创建第二个对象。
    const session = localMediaSession();
    const userSession = captureUserSession();
    const signal = options.signal ? AbortSignal.any([options.signal, userSession.signal]) : userSession.signal;
    const assertUploadActive = () => {
        signal.throwIfAborted();
        assertCurrentUserSession(userSession);
        assertLocalMediaSession(session);
        if (options.expectedUserId && options.expectedUserId !== session.scope) throw new DOMException("上传所属账号已变化", "AbortError");
    };
    assertUploadActive();
    const storageKey = options.idempotencyKey?.trim() || `${prefix}:${session.scope}:${nanoid()}`;
    const blob = input;
    const previewUrl = URL.createObjectURL(blob);
    let retainPreviewUrl = false;

    try {
        let captured: Awaited<ReturnType<typeof captureVideoPoster>> | undefined;
        if (blob.type.startsWith("video/")) {
            try {
                captured = await captureVideoPoster(previewUrl, { signal });
            } catch (error) {
                assertUploadActive();
                // 封面和轨道信息属于展示增强：失败不阻断原文件上传，但必须留下可诊断信号。
                console.warn("读取视频封面与媒体信息失败，继续上传原文件", { mimeType: blob.type, bytes: blob.size, error });
            }
        }

        // 浏览器轨道探测对部分 MP4/MOV 会误报；只有未确认存在音轨时才做二次解析，
        // 避免正常上传重复读取整个文件。
        let parsedHasAudio: boolean | undefined;
        if (blob.type.startsWith("video/") && captured?.hasAudio !== true) {
            try {
                parsedHasAudio = await waitForMediaOperation(() => detectVideoAudioTrackFromBlob(blob), signal);
            } catch (error) {
                assertUploadActive();
                console.warn("解析视频音轨失败，继续上传但不写入音轨结论", { mimeType: blob.type, bytes: blob.size, error });
            }
        }
        const resolvedHasAudio = parsedHasAudio ?? (captured?.hasAudio === false ? undefined : captured?.hasAudio);

        let meta: { width?: number; height?: number; durationMs?: number; hasAudio?: boolean };
        if (captured) {
            meta = { width: captured.width, height: captured.height, durationMs: captured.durationMs, hasAudio: resolvedHasAudio };
        } else if (blob.type.startsWith("audio/")) {
            try {
                meta = await readAudioMeta(previewUrl, signal);
            } catch (error) {
                assertUploadActive();
                console.warn("读取音频时长失败，继续上传原文件", { mimeType: blob.type, bytes: blob.size, error });
                meta = {};
            }
        } else {
            meta = { hasAudio: resolvedHasAudio };
        }

        assertUploadActive();
        let poster: UploadedImage | undefined;
        if (captured?.poster) {
            try {
                poster = await uploadImage(captured.poster);
            } catch (error) {
                assertUploadActive();
                // 预览图失败不应把已经可用的视频降级成本地文件；视频本体仍按强校验上传。
                console.warn("上传视频预览图失败，继续保存视频本体", { mimeType: blob.type, bytes: blob.size, error });
            }
        }

        assertUploadActive();
        let remoteUploadError = "";
        try {
            const kind = blob.type.startsWith("video/") ? "video" : blob.type.startsWith("audio/") ? "audio" : "file";
            const resource = await uploadResourceFile(blob, kind, { ...meta, fileName: options.fileName || (input instanceof File ? input.name : undefined), idempotencyKey: storageKey, signal, expectedUserId: session.scope }, onProgress);
            assertUploadActive();
            try {
                await primeResourceBlobCache(resourceStorageKey(resource.id), blob);
            } catch (error) {
                // 缓存只影响后续读取性能，服务端资源已经成功落盘，不得把缓存失败误报为上传失败。
                console.warn("预热媒体缓存失败，服务端资源已保存", { resourceId: resource.id, error });
            }
            assertUploadActive();
            return {
                url: resource.publicUrl || resourceFileUrl(resource.id),
                storageKey: resourceStorageKey(resource.id),
                bytes: resource.size || blob.size,
                mimeType: resource.mimeType || blob.type || "application/octet-stream",
                width: resource.width || meta.width,
                height: resource.height || meta.height,
                durationMs: resource.durationMs || meta.durationMs,
                hasAudio: meta.hasAudio,
                preview: poster,
            };
        } catch (error) {
            assertUploadActive();
            if (error instanceof Error && error.name === "AbortError") throw error;
            // 与图片上传同一套判定：永久性失败必须当场暴露，不能混进“稍后自动同步”。
            if (error instanceof ResourceUploadError && error.permanent) throw error;
            remoteUploadError = error instanceof Error ? error.message : "媒体直传失败";
        }

        // 瞬时失败退回本机：文件仍可用，且云端数据同步会用同一幂等键重传。
        assertUploadActive();
        await store.setItem(storageKey, blob);
        assertUploadActive();
        storeLocalMediaObjectUrl("media", storageKey, blob, session, { replace: true, url: previewUrl });
        retainPreviewUrl = true;
        return { url: previewUrl, storageKey, bytes: blob.size, mimeType: blob.type || "application/octet-stream", ...meta, preview: poster, pendingRemoteUpload: true, remoteUploadError };
    } finally {
        // 只有本地降级结果需要把 objectURL 留给页面；成功上传和所有异常路径都及时释放。
        if (!retainPreviewUrl) URL.revokeObjectURL(previewUrl);
    }
}

export async function resolveMediaUrl(storageKey?: string, fallback = "", variant: ResourceAccessVariant = "original") {
    if (!storageKey) return fallback;
    const resourceId = resourceIdFromStorageKey(storageKey);
    if (resourceId) {
        // 展示直接命中 OSS/CDN；平台资源文件接口只保留给私有源站代理或本地存储兜底。
        return resolveResourceAccessURL((await getResourceAccess(storageKey, "display", variant)).url);
    }
    const session = localMediaSession();
    const cached = peekLocalMediaObjectUrl("media", storageKey);
    if (cached) return cached;
    const blob = await store.getItem<Blob>(storageKey);
    assertLocalMediaSession(session);
    if (!blob) return fallback;
    return storeLocalMediaObjectUrl("media", storageKey, blob, session);
}

/** Resolve a video through the browser-compatible playback variant when one exists. */
export function resolveVideoMediaUrl(storageKey?: string, fallback = "") {
    return resolveMediaUrl(storageKey, fallback, "playback");
}

export async function getMediaBlob(storageKey: string, signal?: AbortSignal) {
    // 缓存下载可能由播放器等调用方共享，只取消本次等待，不中止其他调用方的读取。
    return waitForMediaOperation(() => (resourceIdFromStorageKey(storageKey) ? getCachedResourceBlob(storageKey) : store.getItem<Blob>(storageKey)), signal);
}

export async function setMediaBlob(storageKey: string, blob: Blob) {
    if (resourceIdFromStorageKey(storageKey)) return primeResourceBlobCache(storageKey, blob);
    const session = localMediaSession();
    await store.setItem(storageKey, blob);
    return storeLocalMediaObjectUrl("media", storageKey, blob, session, { replace: true });
}

export async function deleteStoredMedia(keys: Iterable<string>) {
    await Promise.all(
        Array.from(new Set(keys)).map(async (key) => {
            if (resourceIdFromStorageKey(key)) return;
            await store.removeItem(key);
            releaseLocalMediaObjectUrls("media", key);
        }),
    );
}

export async function cleanupUnusedMedia(usedData: unknown, scope = getActiveUserScope()) {
    const usedKeys = collectMediaStorageKeys(usedData);
    const currentScope = scope;
    const unused: string[] = [];
    await store.iterate((_value, key) => {
        const parts = key.split(":");
        if (parts.length >= 3 && parts[1] === currentScope && !usedKeys.has(key)) unused.push(key);
    });
    await deleteStoredMedia(unused);
}

export function collectMediaStorageKeys(value: unknown, keys = new Set<string>()) {
    if (!value || typeof value !== "object") return keys;
    if ("storageKey" in value && typeof value.storageKey === "string" && (value.storageKey.includes(":") || resourceIdFromStorageKey(value.storageKey))) keys.add(value.storageKey);
    Object.values(value).forEach((item) => (Array.isArray(item) ? item.forEach((child) => collectMediaStorageKeys(child, keys)) : collectMediaStorageKeys(item, keys)));
    return keys;
}

function waitForMediaOperation<T>(operation: () => Promise<T>, signal?: AbortSignal): Promise<T> {
    signal?.throwIfAborted();
    if (!signal) return operation();
    return new Promise((resolve, reject) => {
        const cleanup = () => signal.removeEventListener("abort", abort);
        const abort = () => {
            cleanup();
            reject(signal.reason || new DOMException("操作已取消", "AbortError"));
        };
        signal.addEventListener("abort", abort, { once: true });
        Promise.resolve()
            .then(() => {
                signal.throwIfAborted();
                return operation();
            })
            .then(
                (value) => {
                    cleanup();
                    signal.aborted ? abort() : resolve(value);
                },
                (error) => {
                    cleanup();
                    reject(error);
                },
            );
    });
}

function readAudioMeta(url: string, signal: AbortSignal) {
    signal.throwIfAborted();
    return new Promise<{ durationMs?: number }>((resolve, reject) => {
        const audio = document.createElement("audio");
        const cleanup = () => {
            signal.removeEventListener("abort", abort);
            audio.onloadedmetadata = null;
            audio.onerror = null;
            audio.removeAttribute("src");
            audio.load();
        };
        const abort = () => {
            cleanup();
            reject(signal.reason || new DOMException("操作已取消", "AbortError"));
        };
        const done = () => {
            const durationMs = Number.isFinite(audio.duration) ? Math.round(audio.duration * 1000) : undefined;
            cleanup();
            resolve({ durationMs });
        };
        audio.onloadedmetadata = done;
        audio.onerror = done;
        signal.addEventListener("abort", abort, { once: true });
        audio.src = url;
    });
}
