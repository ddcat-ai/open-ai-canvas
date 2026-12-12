import { saveAs } from "file-saver";

import { createZip } from "@/lib/zip";
import { getResourceAccess, getResourceBlob, resolveResourceUrl, resourceFileUrl, resourceStorageKey } from "@/services/api/resources";
import { ApiError, apiBaseURL } from "@/services/api/request";
import { createClientUUID } from "@/lib/client-id";
import { getActiveUserScope } from "@/lib/user-scope";
import { useAssetStore } from "@/stores/use-asset-store";
import { loadAssetsForUse } from "@/services/user-data-sync";
import type { EcommercePlanImage } from "@/services/api/ecommerce";
import { ecommerceOutputSize } from "./output-size";
import { paintDetailJoin } from "./detail-seam";

export type EcommerceExportItem = { image: EcommercePlanImage; assetId: string; index: number; resourceId?: string };
export type EcommerceDownload = { blob: Blob; fileName: string };
export type EcommerceExportProgress = { phase: "fetch" | "compose" | "pack"; completed: number; total: number };

const DIRECT_FETCH_CONCURRENCY = 6;
const PROXY_FETCH_CONCURRENCY = 2;
const PROXY_FETCH_TIMEOUT_MS = 180_000;
const MAX_BROWSER_ZIP_ITEMS = 24;
// 1600px wide is >2x Retina for 750–790px e-commerce detail columns while
// keeping 10-screen stitched canvas encoding sub-second and upload-friendly.
const MAX_LONG_IMAGE_WIDTH = 1600;
const MAX_LONG_IMAGE_PIXELS = 48_000_000;

type FastFetchState = { preferProxy: boolean };

function deliverDownload(blob: Blob, fileName: string): EcommerceDownload {
    saveAs(blob, fileName);
    return { blob, fileName };
}

async function mapWithConcurrency<T, R>(items: readonly T[], limit: number, worker: (item: T, index: number) => Promise<R>): Promise<R[]> {
    const results = new Array<R>(items.length);
    let cursor = 0;
    const runners = Array.from({ length: Math.min(Math.max(1, limit), items.length) }, async () => {
        while (cursor < items.length) {
            const index = cursor++;
            results[index] = await worker(items[index], index);
        }
    });
    await Promise.all(runners);
    return results;
}

async function prewarmDirectAccess(items: EcommerceExportItem[]): Promise<{ directCount: number; total: number }> {
    const ids = items.flatMap((item) => (item.resourceId ? [item.resourceId] : []));
    if (!ids.length) return { directCount: 0, total: 0 };
    // Coalesce all access descriptors into a single batched /resources/access request.
    const settled = await Promise.allSettled(ids.map((id) => getResourceAccess(resourceStorageKey(id), "browser-process")));
    let directCount = 0;
    for (const result of settled) {
        if (result.status === "fulfilled" && (result.value.delivery === "cdn" || result.value.delivery === "origin")) {
            directCount++;
        }
    }
    return { directCount, total: ids.length };
}

async function fetchResourceBlobFast(resourceId: string, state: FastFetchState): Promise<Blob | null> {
    const storageKey = resourceStorageKey(resourceId);
    if (!state.preferProxy) {
        try {
            const direct = await getResourceBlob(storageKey, "browser-process");
            if (direct) return direct;
        } catch (error) {
            if (error instanceof ApiError && (error.status === 401 || error.status === 403 || error.status === 404)) throw error;
            state.preferProxy = true;
        }
    }
    return getResourceBlob(storageKey, "ecommerce-export", "original", { timeoutMs: PROXY_FETCH_TIMEOUT_MS });
}

/** Browser downloads start in the click handler; large ZIPs stream from storage. */
// Match nginx.conf /api/ proxy_read_timeout (3600s) so slow ZIP header responses
// are never aborted by premature iframe removal while still bounding lifetime.
const ZIP_DOWNLOAD_FRAME_MAX_AGE_MS = 3_600_000;

export function startEcommerceDownload(items: EcommerceExportItem[]): boolean {
    if (!items.length || items.some((item) => !item.resourceId)) return false;
    if (items.length > 1) {
        const owner = getActiveUserScope();
        const frame = document.createElement("iframe");
        frame.name = `commerce-download-${createClientUUID()}`;
        frame.hidden = true;
        frame.title = "图片 ZIP 下载";
        let settled = false;
        let submitted = false;
        let timer: ReturnType<typeof setTimeout> | undefined;
        const cleanup = () => {
            if (settled) return;
            settled = true;
            if (timer !== undefined) globalThis.clearTimeout(timer);
            if (typeof window !== "undefined") window.removeEventListener("pagehide", cleanup);
            frame.remove();
        };
        timer = globalThis.setTimeout(cleanup, ZIP_DOWNLOAD_FRAME_MAX_AGE_MS);
        (timer as ReturnType<typeof setTimeout> & { unref?: () => void }).unref?.();
        if (typeof window !== "undefined") window.addEventListener("pagehide", cleanup, { once: true });
        frame.onerror = cleanup;
        frame.onload = () => {
            try {
                const raw = frame.contentDocument?.body?.textContent?.trim();
                if (!raw) {
                    if (submitted && frame.contentWindow?.location?.href !== "about:blank") cleanup();
                    return;
                }
                const failure = JSON.parse(raw) as { code?: number; msg?: string };
                if (failure.code && owner === getActiveUserScope() && typeof window !== "undefined") {
                    window.dispatchEvent(new CustomEvent("commerce-download-error", { detail: { owner, message: failure.msg || "下载未完成，请重试" } }));
                }
                cleanup();
            } catch {
                /* Attachment responses are handled by the browser download manager. */
                cleanup();
            }
        };
        document.body.append(frame);
        const downloadDocument = frame.contentDocument;
        if (!downloadDocument) {
            cleanup();
            return false;
        }
        // A native POST from the site's no-referrer document sends Origin: null.
        // Scope the origin-only policy to this download navigation.
        const policy = downloadDocument.createElement("meta");
        policy.name = "referrer";
        policy.content = "strict-origin";
        downloadDocument.head.append(policy);
        const form = downloadDocument.createElement("form");
        form.method = "post";
        form.action = new URL(`${String(apiBaseURL).replace(/\/+$/, "")}/ecommerce/download`, document.baseURI).href;
        form.hidden = true;
        form.target = frame.name;
        for (const item of items) {
            const field = downloadDocument.createElement("input");
            field.type = "hidden";
            field.name = "resourceId";
            field.value = item.resourceId!;
            form.append(field);
        }
        downloadDocument.body.append(form);
        submitted = true;
        form.submit();
        form.remove();
        return true;
    }
    const url = `${resourceFileUrl(items[0].resourceId!)}?download=1`;
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = "";
    document.body.append(anchor);
    anchor.click();
    anchor.remove();
    return true;
}

async function imageBlob(assetId: string, state: FastFetchState = { preferProxy: false }): Promise<Blob> {
    if (!useAssetStore.getState().assets.some((item) => item.id === assetId)) await loadAssetsForUse([assetId]);
    const asset = useAssetStore.getState().assets.find((item) => item.id === assetId && item.kind === "image");
    if (!asset || asset.kind !== "image") throw new Error("图片尚未保存到资产库，请稍后重试");
    if (asset.data.storageKey) {
        const stored = !state.preferProxy
            ? await getResourceBlob(asset.data.storageKey, "browser-process").catch((error) => {
                  if (error instanceof ApiError && (error.status === 401 || error.status === 403 || error.status === 404)) throw error;
                  state.preferProxy = true;
                  return getResourceBlob(asset.data.storageKey!, "ecommerce-export", "original", { timeoutMs: PROXY_FETCH_TIMEOUT_MS });
              })
            : await getResourceBlob(asset.data.storageKey, "ecommerce-export", "original", { timeoutMs: PROXY_FETCH_TIMEOUT_MS });
        if (stored) return stored;
    }
    const url = asset.data.storageKey ? resolveResourceUrl(asset.data.storageKey) : asset.data.dataUrl;
    if (!url) throw new Error("图片资源地址不可用");
    const response = await fetch(url, { credentials: "include" });
    if (!response.ok) throw new Error(`读取图片失败（${response.status}）`);
    return response.blob();
}

async function composedImageBlob(item: EcommerceExportItem, state: FastFetchState = { preferProxy: false }): Promise<Blob> {
    // Completed task resources are available before an asset-library entry exists.
    // Prefer direct CORS-enabled CDN/OSS bytes so large 4K sets download at edge speed
    // instead of saturating the application server proxy; transparently fall back to
    // the same-origin proxy on private non-CORS storage.
    if (item.resourceId) {
        const blob = await fetchResourceBlobFast(item.resourceId, state);
        if (!blob) throw new Error(`第 ${item.index + 1} 张原图不可用，请重新打开详情图工作台后重试`);
        return blob;
    }
    const original = await imageBlob(item.assetId, state);
    const bitmap = await createImageBitmap(original);
    try {
        const target = ecommerceOutputSize(item.image.ratio, bitmap.width, bitmap.height);
        if (target.width === bitmap.width && target.height === bitmap.height) return original;
        const canvas = document.createElement("canvas");
        canvas.width = target.width;
        canvas.height = target.height;
        const context = canvas.getContext("2d");
        if (!context) throw new Error("浏览器无法创建文字排版画布");
        context.fillStyle = "#ffffff";
        context.fillRect(0, 0, canvas.width, canvas.height);
        const photoHeight = canvas.height;
        const scale = Math.min(canvas.width / bitmap.width, photoHeight / bitmap.height);
        const width = bitmap.width * scale;
        const height = bitmap.height * scale;
        context.imageSmoothingEnabled = true;
        context.imageSmoothingQuality = "high";
        context.drawImage(bitmap, (canvas.width - width) / 2, (photoHeight - height) / 2, width, height);
        return await new Promise<Blob>((resolve, reject) => canvas.toBlob((value) => (value ? resolve(value) : reject(new Error("文字图层导出失败"))), "image/png"));
    } finally {
        bitmap.close();
    }
}

const safeName = (value: string) => value.replace(/[\\/:*?"<>|\x00-\x1f]/g, "-").slice(0, 64) || "商品";
const imageExtension = (blob: Blob) => (blob.type === "image/jpeg" ? "jpg" : blob.type === "image/webp" ? "webp" : "png");

export async function downloadEcommerceImage(item: EcommerceExportItem) {
    const blob = await composedImageBlob(item);
    return deliverDownload(blob, `${String(item.index + 1).padStart(2, "0")}-${safeName(item.image.imageType)}.${imageExtension(blob)}`);
}

export async function exportEcommerceZip(projectName: string, items: EcommerceExportItem[], onProgress?: (progress: EcommerceExportProgress) => void) {
    if (!items.length) throw new Error("请先选择已完成的图片");
    const { directCount } = await prewarmDirectAccess(items);
    const state: FastFetchState = { preferProxy: directCount === 0 && items.some((item) => Boolean(item.resourceId)) };
    const concurrency = state.preferProxy ? PROXY_FETCH_CONCURRENCY : DIRECT_FETCH_CONCURRENCY;
    let completed = 0;
    onProgress?.({ phase: "fetch", completed: 0, total: items.length });
    const files = await mapWithConcurrency(items, concurrency, async (item) => {
        const data = await composedImageBlob(item, state);
        completed++;
        onProgress?.({ phase: "fetch", completed, total: items.length });
        return { name: `${safeName(item.image.imageType || "detail")}/${String(item.index + 1).padStart(2, "0")}.${imageExtension(data)}`, data };
    });
    files.push({
        name: "策划信息.json",
        data: new Blob(
            [
                JSON.stringify(
                    items.map(({ image, index }) => ({ order: index + 1, type: image.imageType, prompt: image.prompt, copy: image.copy, model: image.imageModel, taskId: image.taskId })),
                    null,
                    2,
                ),
            ],
            { type: "application/json" },
        ),
    });
    onProgress?.({ phase: "pack", completed: items.length, total: items.length });
    return deliverDownload(await createZip(files), `${safeName(projectName)}-电商图片.zip`);
}

/**
 * High-speed package download: fetches original images directly from CDN in
 * parallel and packs a STORE ZIP in browser memory (<50ms) for standard sets
 * (2–24 images). Single images use direct CDN redirect; huge batches or
 * private non-CORS storage transparently fall back to server streaming ZIP.
 */
export async function downloadEcommercePackage(projectName: string, items: EcommerceExportItem[], onProgress?: (progress: EcommerceExportProgress) => void): Promise<EcommerceDownload | null> {
    if (!items.length) return null;
    if (items.length === 1) {
        if (items[0].resourceId) {
            startEcommerceDownload(items);
            return null;
        }
        return downloadEcommerceImage(items[0]);
    }
    if (items.length > MAX_BROWSER_ZIP_ITEMS || items.some((item) => !item.resourceId)) {
        if (startEcommerceDownload(items)) return null;
        return exportEcommerceZip(projectName, items, onProgress);
    }
    const { directCount, total } = await prewarmDirectAccess(items);
    if (directCount < total) {
        startEcommerceDownload(items);
        return null;
    }
    let completed = 0;
    onProgress?.({ phase: "fetch", completed: 0, total: items.length });
    try {
        const files = await mapWithConcurrency(items, DIRECT_FETCH_CONCURRENCY, async (item, index) => {
            const data = await getResourceBlob(resourceStorageKey(item.resourceId!), "browser-process");
            if (!data) throw new Error(`第 ${index + 1} 张原图不可用`);
            completed++;
            onProgress?.({ phase: "fetch", completed, total: items.length });
            return { name: `${String(index + 1).padStart(2, "0")}.${imageExtension(data)}`, data };
        });
        onProgress?.({ phase: "pack", completed: items.length, total: items.length });
        return deliverDownload(await createZip(files), `${safeName(projectName)}-电商图片.zip`);
    } catch (error) {
        if (error instanceof ApiError && (error.status === 401 || error.status === 403 || error.status === 404)) throw error;
        // Direct CDN CORS unavailable or interrupted: seamlessly fall back to server ZIP stream.
        startEcommerceDownload(items);
        return null;
    }
}

export async function exportEcommerceLongImage(projectName: string, items: EcommerceExportItem[], onProgress?: (progress: EcommerceExportProgress) => void) {
    if (!items.length) throw new Error("请先选择已完成的图片");
    const { directCount } = await prewarmDirectAccess(items);
    const state: FastFetchState = { preferProxy: directCount === 0 && items.some((item) => Boolean(item.resourceId)) };
    const concurrency = state.preferProxy ? PROXY_FETCH_CONCURRENCY : DIRECT_FETCH_CONCURRENCY;
    let completed = 0;
    onProgress?.({ phase: "fetch", completed: 0, total: items.length });
    const bitmaps: Array<ImageBitmap | undefined> = new Array(items.length);
    const closeBitmaps = () => {
        for (let i = 0; i < bitmaps.length; i++) {
            bitmaps[i]?.close();
            bitmaps[i] = undefined;
        }
    };
    try {
        await mapWithConcurrency(items, concurrency, async (item, index) => {
            const blob = !item.resourceId && item.image.imageType === "detail" ? await imageBlob(item.assetId, state) : await composedImageBlob(item, state);
            try {
                bitmaps[index] = await createImageBitmap(blob);
            } catch (cause) {
                throw new Error(`第 ${item.index + 1} 张原图无法打开，请重试或使用打包下载`, { cause });
            }
            completed++;
            onProgress?.({ phase: "fetch", completed, total: items.length });
        });
        const ready = bitmaps as ImageBitmap[];
        onProgress?.({ phase: "compose", completed: items.length, total: items.length });
        const totalRatio = ready.reduce((sum, image) => sum + image.height / image.width, 0);
        // Cap stitched width to 2x Retina e-commerce resolution (1600px) and
        // 48M total pixels so encoding completes in <1s with crisp typography
        // and platform-uploadable file sizes instead of 100+ MB lossless PNGs.
        const width = Math.max(
            1,
            Math.floor(
                Math.min(
                    Math.max(...ready.map((image) => image.width)),
                    MAX_LONG_IMAGE_WIDTH,
                    (32767 - ready.length) / totalRatio,
                    Math.sqrt(MAX_LONG_IMAGE_PIXELS / totalRatio),
                ),
            ),
        );
        const height = ready.reduce((sum, image) => sum + Math.round((image.height * width) / image.width), 0);
        if (width > 16384 || height > 32767 || width * height > 180_000_000) throw new Error("长图超出浏览器可靠尺寸，请使用打包下载");
        const canvas = document.createElement("canvas");
        canvas.width = width;
        canvas.height = height;
        const context = canvas.getContext("2d");
        if (!context) throw new Error("浏览器无法创建长图画布");
        context.fillStyle = "#ffffff";
        context.fillRect(0, 0, width, height);
        context.imageSmoothingEnabled = true;
        context.imageSmoothingQuality = "high";
        let y = 0;
        const band = document.createElement("canvas");
        for (const [index, bitmap] of ready.entries()) {
            const scaledHeight = Math.round((bitmap.height * width) / bitmap.width);
            context.drawImage(bitmap, 0, y, width, scaledHeight);
            if (index && (items[index].image.imageType || "detail") === "detail" && (items[index - 1].image.imageType || "detail") === "detail" && paintDetailJoin(band, ready[index - 1], bitmap, width)) {
                context.drawImage(band, 0, y - band.height / 2);
            }
            y += scaledHeight;
        }
        band.width = 0;
        band.height = 0;
        // Release decoded 4K source bitmaps before encoding the stitched output.
        closeBitmaps();
        const blob = await new Promise<Blob>((resolve, reject) =>
            canvas.toBlob(
                (value) => {
                    if (value) {
                        resolve(value);
                        return;
                    }
                    canvas.toBlob((fallback) => (fallback ? resolve(fallback) : reject(new Error("长图编码失败"))), "image/png");
                },
                "image/jpeg",
                0.92,
            ),
        );
        canvas.width = 0;
        canvas.height = 0;
        return deliverDownload(blob, `${safeName(projectName)}-详情长图.${imageExtension(blob)}`);
    } finally {
        closeBitmaps();
    }
}
