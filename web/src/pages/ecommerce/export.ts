import { saveAs } from "file-saver";

import { createZip } from "@/lib/zip";
import { getResourceBlob, resolveResourceUrl, resourceFileUrl, resourceStorageKey } from "@/services/api/resources";
import { apiBaseURL } from "@/services/api/request";
import { createClientUUID } from "@/lib/client-id";
import { getActiveUserScope } from "@/lib/user-scope";
import { useAssetStore } from "@/stores/use-asset-store";
import { loadAssetsForUse } from "@/services/user-data-sync";
import type { EcommercePlanImage } from "@/services/api/ecommerce";
import { ecommerceOutputSize } from "./output-size";
import { paintDetailJoin } from "./detail-seam";

export type EcommerceExportItem = { image: EcommercePlanImage; assetId: string; index: number; resourceId?: string };
export type EcommerceDownload = { blob: Blob; fileName: string };

function deliverDownload(blob: Blob, fileName: string): EcommerceDownload {
    saveAs(blob, fileName);
    return { blob, fileName };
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

async function imageBlob(assetId: string): Promise<Blob> {
    if (!useAssetStore.getState().assets.some((item) => item.id === assetId)) await loadAssetsForUse([assetId]);
    const asset = useAssetStore.getState().assets.find((item) => item.id === assetId && item.kind === "image");
    if (!asset || asset.kind !== "image") throw new Error("图片尚未保存到资产库，请稍后重试");
    if (asset.data.storageKey) {
        const stored = await getResourceBlob(asset.data.storageKey, "ecommerce-export");
        if (stored) return stored;
    }
    const url = asset.data.storageKey ? resolveResourceUrl(asset.data.storageKey) : asset.data.dataUrl;
    if (!url) throw new Error("图片资源地址不可用");
    const response = await fetch(url, { credentials: "include" });
    if (!response.ok) throw new Error(`读取图片失败（${response.status}）`);
    return response.blob();
}

async function composedImageBlob(item: EcommerceExportItem): Promise<Blob> {
    // Completed task resources are available before an asset-library entry exists.
    // Export those original pixels, without adding margins or changing their ratio.
    if (item.resourceId) {
        // Display URLs may redirect to a CDN that allows embedding but not byte reads.
        const blob = await getResourceBlob(resourceStorageKey(item.resourceId), "ecommerce-export");
        if (!blob) throw new Error(`第 ${item.index + 1} 张原图不可用，请重新打开详情图工作台后重试`);
        return blob;
    }
    const original = await imageBlob(item.assetId);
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

export async function exportEcommerceZip(projectName: string, items: EcommerceExportItem[]) {
    if (!items.length) throw new Error("请先选择已完成的图片");
    const files = await Promise.all(
        items.map(async (item) => {
            const data = await composedImageBlob(item);
            return { name: `${safeName(item.image.imageType)}/${String(item.index + 1).padStart(2, "0")}.${imageExtension(data)}`, data };
        }),
    );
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
    return deliverDownload(await createZip(files), `${safeName(projectName)}-电商图片.zip`);
}

export async function exportEcommerceLongImage(projectName: string, items: EcommerceExportItem[]) {
    if (!items.length) throw new Error("请先选择已完成的图片");
    const decoded = await Promise.allSettled(
        items.map(async (item) => {
            const blob = !item.resourceId && item.image.imageType === "detail" ? await imageBlob(item.assetId) : await composedImageBlob(item);
            try {
                return await createImageBitmap(blob);
            } catch (cause) {
                throw new Error(`第 ${item.index + 1} 张原图无法打开，请重试或使用打包下载`, { cause });
            }
        }),
    );
    const bitmaps = decoded.flatMap((result) => (result.status === "fulfilled" ? [result.value] : []));
    try {
        const failed = decoded.find((result) => result.status === "rejected");
        if (failed) throw failed.reason;
        const totalRatio = bitmaps.reduce((sum, image) => sum + image.height / image.width, 0);
        // Very long sets must remain downloadable: proportionally reduce the whole
        // strip to the browser's canvas limits, preserving every screen and no gaps.
        const width = Math.max(1, Math.floor(Math.min(Math.max(...bitmaps.map((image) => image.width)), 16384, (32767 - bitmaps.length) / totalRatio, Math.sqrt(179_000_000 / totalRatio))));
        const height = bitmaps.reduce((sum, image) => sum + Math.round((image.height * width) / image.width), 0);
        if (width > 16384 || height > 32767 || width * height > 180_000_000) throw new Error("长图超出浏览器可靠尺寸，请使用 ZIP 分段导出");
        const canvas = document.createElement("canvas");
        canvas.width = width;
        canvas.height = height;
        const context = canvas.getContext("2d");
        if (!context) throw new Error("浏览器无法创建长图画布");
        let y = 0;
        const band = document.createElement("canvas");
        for (const [index, bitmap] of bitmaps.entries()) {
            const scaledHeight = Math.round((bitmap.height * width) / bitmap.width);
            context.drawImage(bitmap, 0, y, width, scaledHeight);
            if (index && items[index].image.imageType === "detail" && items[index - 1].image.imageType === "detail" && paintDetailJoin(band, bitmaps[index - 1], bitmap, width)) {
                context.drawImage(band, 0, y - band.height / 2);
            }
            y += scaledHeight;
        }
        const blob = await new Promise<Blob>((resolve, reject) => canvas.toBlob((value) => (value ? resolve(value) : reject(new Error("长图编码失败"))), "image/png"));
        return deliverDownload(blob, `${safeName(projectName)}-详情长图.png`);
    } finally {
        bitmaps.forEach((bitmap) => bitmap.close());
    }
}
