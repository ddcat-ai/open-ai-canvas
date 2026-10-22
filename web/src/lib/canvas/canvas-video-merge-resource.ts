import { getResourceBlob, importResourceFromUrl, resolveResourceAccessURL, resourceIdFromStorageKey, resourceStorageKey } from "@/services/api/resources";
import { getMediaBlob } from "@/services/file-storage";

export type MergeVideoInput = { id: string; url?: string; storageKey?: string };

type BlobReader = (storageKey: string) => Promise<Blob | null>;
type Fetcher = typeof fetch;
type RemoteImporter = typeof importResourceFromUrl;

export type MergeVideoBlobDependencies = {
    getMediaBlob?: BlobReader;
    getResourceBlob?: BlobReader;
    fetch?: Fetcher;
    importResourceFromUrl?: RemoteImporter;
    resolveResourceAccessURL?: (url: string) => string;
};

const DEFAULT_TIMEOUT_MS = 60_000;

/**
 * Read one video for browser-side FFmpeg.
 *
 * Older canvas snapshots only stored `/api/resources/:id/file` in `content`.
 * Resolve that URL back to a stable resource key first so reads use the current
 * resource-access contract and can obtain a fresh signed URL.
 */
export async function resolveMergeVideoBlob(input: MergeVideoInput, index: number, dependencies: MergeVideoBlobDependencies = {}) {
    const readMedia = dependencies.getMediaBlob || getMediaBlob;
    const readResource = dependencies.getResourceBlob || getResourceBlob;
    const fetcher = dependencies.fetch || globalThis.fetch.bind(globalThis);
    const importRemote = dependencies.importResourceFromUrl || importResourceFromUrl;
    const resolveURL = dependencies.resolveResourceAccessURL || resolveResourceAccessURL;
    const resourceKey = input.storageKey || resourceStorageKeyFromURL(input.url);
    const remoteResourceKey = resourceKey && resourceIdFromStorageKey(resourceKey) ? resourceKey : "";
    const errors: unknown[] = [];

    if (input.storageKey) {
        try {
            const stored = await readMedia(input.storageKey);
            if (stored) return stored;
        } catch (error) {
            errors.push(error);
        }
    }

    // If a resource-backed key was not found in the local Blob cache, bypass
    // the cache once and ask the resource API for a fresh browser-process URL.
    if (remoteResourceKey) {
        try {
            const remote = await readResource(remoteResourceKey);
            if (remote) return remote;
        } catch (error) {
            errors.push(error);
        }
    }

    if (input.url) {
        try {
            const resolvedURL = resolveURL(input.url);
            const response = await fetcher(resolvedURL, {
                credentials: shouldIncludeCredentials(input.url, resolvedURL) ? "include" : "omit",
                mode: "cors",
                signal: timeoutSignal(),
            });
            if (!response.ok) throw new Error(`视频资源请求失败（${response.status}）`);
            const remote = await response.blob();
            if (remote.size > 0) return remote;
            throw new Error("视频资源为空");
        } catch (error) {
            errors.push(error);
        }
    }

    // Provider URLs commonly allow a <video> element to play while denying
    // JavaScript Blob reads through CORS. Let the backend import one copy in
    // that case, then read the stable resource through the normal access path.
    if (input.url && !remoteResourceKey && isImportableRemoteURL(input.url)) {
        try {
            const imported = await importRemote(input.url, "video", {
                idempotencyKey: importIdentity(input),
            });
            const importedKey = resourceStorageKey(imported.id);
            const importedBlob = await readMedia(importedKey);
            if (importedBlob) return importedBlob;
            const remote = await readResource(importedKey);
            if (remote) return remote;
            errors.push(new Error("服务器代取视频后没有返回内容"));
        } catch (error) {
            errors.push(error);
        }
    }

    const cause = errors.at(-1);
    throw new Error(`第 ${index + 1} 个视频读取失败：${describeReadError(cause)}`, { cause });
}

function resourceStorageKeyFromURL(url?: string) {
    if (!url || url.startsWith("blob:") || url.startsWith("data:")) return "";
    try {
        const parsed = new URL(url, "http://canvas.local");
        const segments = parsed.pathname.split("/").filter(Boolean);
        const resourceIndex = segments.lastIndexOf("resources");
        if (resourceIndex < 1 || !["api", "public"].includes(segments[resourceIndex - 1] || "") || segments[resourceIndex + 2] !== "file") return "";
        const id = decodeURIComponent(segments[resourceIndex + 1] || "");
        return id ? resourceStorageKey(id) : "";
    } catch {
        return "";
    }
}

function shouldIncludeCredentials(originalURL: string, resolvedURL: string) {
    if ((originalURL.startsWith("/") && !originalURL.startsWith("//")) || /^\.{1,2}\//.test(originalURL)) return true;
    try {
        return typeof window !== "undefined" && new URL(resolvedURL, window.location.href).origin === window.location.origin;
    } catch {
        return false;
    }
}

function isImportableRemoteURL(url: string) {
    return /^https?:\/\//i.test(url);
}

function importIdentity(input: MergeVideoInput) {
    // Keep signed provider URLs out of request headers/logs while still making
    // retries idempotent for the same canvas node and source URL.
    let hash = 2166136261;
    for (const character of input.url || "") {
        hash ^= character.charCodeAt(0);
        hash = Math.imul(hash, 16777619);
    }
    return `canvas-merge-video:${input.id}:${(hash >>> 0).toString(36)}`;
}

function timeoutSignal() {
    return typeof AbortSignal !== "undefined" && typeof AbortSignal.timeout === "function" ? AbortSignal.timeout(DEFAULT_TIMEOUT_MS) : undefined;
}

function describeReadError(error: unknown) {
    if (typeof DOMException !== "undefined" && error instanceof DOMException && error.name === "AbortError") return "请求超时，请刷新页面后重试";
    if (error instanceof TypeError && /failed to fetch/i.test(error.message)) return "浏览器无法访问资源，可能是地址已过期、跨域配置或服务器暂时不可用";
    if (error instanceof Error && error.message) return error.message;
    return "资源地址不可用，请刷新页面后重试";
}
