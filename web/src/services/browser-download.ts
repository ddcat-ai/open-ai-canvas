import { suppressBeforeUnloadGuard } from "@/stores/use-sync-progress-store";

import { getResourceAccess, resolveResourceAccessURL, resourceIdFromStorageKey, type ResourceAccessVariant } from "@/services/api/resources";

export type BrowserMediaDownload = {
    fileName: string;
    storageKey?: string;
    url?: string;
    variant?: ResourceAccessVariant;
};

/**
 * Hand a media download directly to the browser.
 *
 * Remote resources use the OSS/CDN download access contract so the object
 * store sends the bytes and Content-Disposition header. This function must
 * not fetch the payload or materialize a Blob: doing so wastes browser memory
 * and can accidentally turn the platform into a media relay.
 */
export async function downloadBrowserMedia({ fileName, storageKey, url, variant = "original" }: BrowserMediaDownload) {
    startBrowserDownload(await resolveBrowserMediaDownloadHref({ fileName, storageKey, url, variant }), fileName);
}

/** 换取浏览器下载地址。批量下载先并发换取（资源访问请求会合并），再逐个交给浏览器。 */
export async function resolveBrowserMediaDownloadHref({ fileName, storageKey, url, variant = "original" }: BrowserMediaDownload) {
    const normalizedStorageKey = storageKey?.trim();
    const normalizedUrl = url?.trim();
    const href = normalizedStorageKey && resourceIdFromStorageKey(normalizedStorageKey) ? resolveResourceAccessURL((await getResourceAccess(normalizedStorageKey, "download", variant, fileName)).url) : normalizedUrl;
    if (!href) throw new Error("媒体资源不存在");
    return href;
}

export function startBrowserDownload(href: string, fileName: string) {
    const anchor = document.createElement("a");
    anchor.href = href;
    anchor.download = fileName;
    anchor.rel = "noopener noreferrer";
    anchor.style.display = "none";
    document.body.appendChild(anchor);
    // 跨域地址不会遵守 download 属性，点击会被当成一次导航；放行 beforeunload
    // 守卫，避免画布同步中弹出「离开此网站」确认框，让下载直接开始。
    suppressBeforeUnloadGuard();
    anchor.click();
    anchor.remove();
}

export type BrowserMediaBatchDownloadResult = {
    started: number;
    failures: string[];
    cancelled: boolean;
};

/** 批量原片下载：先并发换取授权地址（由资源访问层合并请求），再间隔触发浏览器直下，不把媒体字节读入内存。 */
export async function downloadBrowserMediaBatch(
    items: BrowserMediaDownload[],
    isCurrent: () => boolean,
    intervalMs = 400,
    deps?: {
        resolveHref?: (item: BrowserMediaDownload) => Promise<string>;
        triggerDownload?: (href: string, fileName: string) => void;
    },
): Promise<BrowserMediaBatchDownloadResult> {
    const resolveHref = deps?.resolveHref ?? resolveBrowserMediaDownloadHref;
    const triggerDownload = deps?.triggerDownload ?? startBrowserDownload;
    const resolved = await Promise.allSettled(items.map((item) => resolveHref(item)));
    let started = 0;
    const failures: string[] = [];
    for (const [index, result] of resolved.entries()) {
        if (!isCurrent()) return { started, failures, cancelled: true };
        if (result.status === "rejected") {
            failures.push(result.reason instanceof Error ? result.reason.message : "下载失败");
            continue;
        }
        if (started > 0 && intervalMs > 0) {
            await new Promise((resolve) => setTimeout(resolve, intervalMs));
        }
        if (!isCurrent()) return { started, failures, cancelled: true };
        triggerDownload(result.value, items[index].fileName);
        started += 1;
    }
    return { started, failures, cancelled: false };
}
