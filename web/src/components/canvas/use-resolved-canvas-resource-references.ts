import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import type { CanvasResourceReference } from "@/lib/canvas/canvas-resource-references";
import { loadCanvasDrawingPreview } from "@/lib/canvas/canvas-drawing-storage";
import { getActiveUserScope } from "@/lib/user-scope";
import { getResourceAccess, resolveResourceAccessURL, resolveResourceUrl, resolveResourceVariantUrl, resourceIdFromStorageKey } from "@/services/api/resources";
import { resolveImageUrl } from "@/services/image-storage";
import { translate } from "@/i18n";

type ResolvedPreview = {
    identity: string;
    url: string;
};

type CachedPreview = {
    promise: Promise<string>;
    expiresAt: number;
    url?: string;
};

/**
 * 引用预览地址是短签名地址：本地资源 display 与云资源 OSS 直链都只有 5 分钟寿命，
 * 后端 refreshAt 是它的 80%。缓存必须早于签名失效就重新解析，否则长驻面板里的引用
 * chip、以及重新挂载的节点会一直复用过期地址：<img> 收到 403 只能显示裂图，且只有
 * 整页刷新（内存缓存清空后重新签发）才会恢复。
 */
const PREVIEW_URL_TTL_MS = 4 * 60 * 1000;

// 签名地址的有效期由 getResourceAccess 的缓存判断；这里只合并短时间内同一素材的重复解析。
// 不能永久持有：地址过期后重新打开提示词面板仍会拿到旧地址，@ 缩略图就显示空白。
const STORAGE_PREVIEW_CACHE_MS = 60_000;
// 同一素材加载失败后强制换新地址的最短间隔，避免坏文件反复请求后端。
const PREVIEW_REFRESH_COOLDOWN_MS = 30_000;

const previewPromiseCache = new Map<string, CachedPreview>();
const forcedRefreshAt = new Map<string, number>();
const pendingForceRefresh = new Set<string>();
const previewFailureListeners = new Set<() => void>();

// 视频只取独立的海报资源。绘图、本地素材与未生成的引用沿用自己的预览。
function thumbnailKey(reference: CanvasResourceReference) {
    if (reference.drawingId || reference.pendingGeneration) return;
    if (reference.kind === "video") return reference.previewStorageKey;
    if (reference.kind === "image" || reference.kind === "character") return reference.storageKey;
}

export function canvasReferenceOriginalUrl(reference: CanvasResourceReference) {
    const key = thumbnailKey(reference);
    return key && reference.previewUrl === resolveResourceVariantUrl(key, "thumbnail") ? resolveResourceUrl(key, reference.previewUrl) : reference.previewUrl;
}

/** 缩略图加载失败时调用：作废对应地址，并让正在使用它的提示词编辑器换新签名地址。 */
export function reportResourcePreviewFailure(url: string) {
    if (!url) return;
    const now = Date.now();
    let refreshed = false;
    previewPromiseCache.forEach((entry, identity) => {
        if (entry.url !== url) return;
        previewPromiseCache.delete(identity);
        if (now - (forcedRefreshAt.get(identity) ?? 0) < PREVIEW_REFRESH_COOLDOWN_MS) return;
        forcedRefreshAt.set(identity, now);
        pendingForceRefresh.add(identity);
        refreshed = true;
    });
    if (refreshed) previewFailureListeners.forEach((listener) => listener());
}

export function useResolvedCanvasResourceReferences(references: CanvasResourceReference[], options?: { projectId?: string; resolvePreviews?: boolean }) {
    const projectId = options?.projectId;
    const scope = getActiveUserScope();
    const resolvePreviews = options?.resolvePreviews ?? true;
    const [refreshEpoch, setRefreshEpoch] = useState(0);
    useEffect(() => {
        if (!resolvePreviews) return;
        const listener = () => setRefreshEpoch((value) => value + 1);
        previewFailureListeners.add(listener);
        return () => {
            previewFailureListeners.delete(listener);
        };
    }, [resolvePreviews]);
    const requests = useMemo(
        () =>
            references.flatMap((reference) => {
                const identity = previewIdentity(reference, scope, projectId);
                return identity ? [{ reference, identity }] : [];
            }),
        [projectId, references, scope],
    );
    const [resolvedById, setResolvedById] = useState<Record<string, ResolvedPreview>>({});
    const [revision, setRevision] = useState(0);
    const refreshTimerRef = useRef<number | null>(null);

    // 请求列表每次渲染都会换新数组，所以定时器只能在没有的时候挂一个：
    // 否则高频渲染的提示词面板会不断重置定时器，换签永远不会发生。
    const ensureRefreshTimer = useCallback(() => {
        if (refreshTimerRef.current !== null || typeof window === "undefined") return;
        refreshTimerRef.current = window.setTimeout(() => {
            refreshTimerRef.current = null;
            setRevision((value) => value + 1);
        }, PREVIEW_URL_TTL_MS);
    }, []);

    useEffect(() => () => {
        if (refreshTimerRef.current !== null) {
            window.clearTimeout(refreshTimerRef.current);
            refreshTimerRef.current = null;
        }
    }, []);

    useEffect(() => {
        if (!resolvePreviews || !requests.length) return;
        ensureRefreshTimer();
        let cancelled = false;
        void Promise.all(
            requests.map(async ({ reference, identity }) => ({
                id: reference.id,
                identity,
                url: await resolveReferencePreview(reference, identity, projectId),
            })),
        ).then((resolved) => {
            if (cancelled || scope !== getActiveUserScope()) return;
            setResolvedById((current) => {
                let changed = false;
                const next = { ...current };
                resolved.forEach(({ id, identity, url }) => {
                    if (!url || (current[id]?.identity === identity && current[id]?.url === url)) return;
                    next[id] = { identity, url };
                    changed = true;
                });
                return changed ? next : current;
            });
        });
        return () => {
            cancelled = true;
        };
    }, [ensureRefreshTimer, projectId, refreshEpoch, requests, resolvePreviews, revision]);

    return useMemo(
        () =>
            !resolvePreviews
                ? references
                : references.map((reference) => {
                      const identity = previewIdentity(reference, scope, projectId);
                      const resolved = identity ? resolvedById[reference.id] : undefined;
                      // 首帧就走当前空间的缩略图路由，避免先下载一次原图。
                      const previewUrl = resolved?.identity === identity ? resolved.url : resolveResourceVariantUrl(thumbnailKey(reference), "thumbnail", reference.previewUrl);
                      return previewUrl && previewUrl !== reference.previewUrl ? { ...reference, previewUrl } : reference;
                  }),
        [projectId, references, resolvePreviews, resolvedById, scope],
    );
}

function previewIdentity(reference: CanvasResourceReference, scope: string, projectId?: string) {
    // 只有当 drawingId 和 projectId 同时存在时才返回绘图身份,避免不完整的缓存键导致运行时错误
    if (reference.drawingId) {
        if (!projectId) return "";
        return `${scope}:drawing:${projectId}:${reference.drawingId}:${reference.drawingRevision || 0}`;
    }
    const storageKey = thumbnailKey(reference);
    return storageKey ? `${scope}:${reference.kind}:${storageKey}` : "";
}

function resolveReferencePreview(reference: CanvasResourceReference, identity: string, projectId?: string) {
    const cached = previewPromiseCache.get(identity);
    if (cached && cached.expiresAt > Date.now()) return cached.promise;
    const fallback = reference.previewUrl || "";
    let resolving: Promise<string>;
    let expiresAt: number;
    if (reference.drawingId && projectId) {
        // 绘图预览按修订号区分且是本地 data URL，不会过期。
        resolving = loadCanvasDrawingPreview(projectId, reference.drawingId).then((preview) => (preview ? blobToDataUrl(preview) : ""));
        expiresAt = Number.POSITIVE_INFINITY;
    } else {
        const storageKey = thumbnailKey(reference);
        const refresh = pendingForceRefresh.delete(identity);
        if (resourceIdFromStorageKey(storageKey)) {
            resolving = refresh ? getResourceAccess(storageKey, "display", "original", "", { forceRefresh: true }).then((access) => resolveResourceAccessURL(access.url)) : Promise.resolve(resolveResourceVariantUrl(storageKey, "thumbnail"));
        } else {
            resolving = resolveImageUrl(storageKey, "", { cacheMiss: true });
        }
        expiresAt = Date.now() + STORAGE_PREVIEW_CACHE_MS;
    }
    const entry: CachedPreview = { promise: Promise.resolve(""), expiresAt };
    // 解析失败只退回引用自带的地址，不进缓存：它可能已过期或已被释放，下次仍要重新解析。
    entry.promise = resolving
        .catch(() => "")
        .then((url) => {
            if (!url) {
                if (previewPromiseCache.get(identity) === entry) previewPromiseCache.delete(identity);
                return fallback;
            }
            entry.url = url;
            return url;
        });
    previewPromiseCache.set(identity, entry);
    return entry.promise;
}

function blobToDataUrl(blob: Blob) {
    return new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onerror = () => reject(reader.error || new Error(translate("canvasC.resourceRefs.drawingPreviewReadFailed")));
        reader.onload = () => resolve(typeof reader.result === "string" ? reader.result : "");
        reader.readAsDataURL(blob);
    });
}
