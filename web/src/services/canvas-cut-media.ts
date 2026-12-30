import { type CanvasCutSource } from "@/lib/canvas/canvas-cut";
import { paintCutTitleCard } from "@/lib/drama/cut-caption";
import { cutFrameSize } from "@/lib/drama/episode-cut";
import { getMediaBlob } from "./file-storage";
import { isResourceUrl, resourceIdFromStorageKey } from "./api/resources";
import { importCutFile } from "./drama-cut-media";

async function sourceBlob(source: CanvasCutSource, signal: AbortSignal) {
    const { storageKey, content } = source.node.metadata ?? {};
    if (storageKey) {
        const blob = await getMediaBlob(storageKey, signal);
        if (blob) return blob;
    }
    if (content && /^(?:https?:|data:|blob:|\/)/i.test(content)) {
        const response = await fetch(content, { credentials: "same-origin", signal });
        if (response.ok) return response.blob();
    }
    throw new Error(`无法读取「${source.name}」，请检查画布素材`);
}

export async function readCutText(source: CanvasCutSource, signal: AbortSignal) {
    const { content, prompt } = source.node.metadata ?? {};
    if (content && !isResourceUrl(content) && !/^(?:data:text\/|blob:)/.test(content)) return content;
    if (prompt && isResourceUrl(content) && !isResourceUrl(prompt)) return prompt;
    return (await sourceBlob(source, signal)).text();
}

function canvasPng(canvas: HTMLCanvasElement, name: string) {
    return new Promise<File>((resolve, reject) => {
        canvas.toBlob((blob) => (blob ? resolve(new File([blob], name, { type: "image/png" })) : reject(new Error("无法读取图片像素"))), "image/png");
    });
}

// 统一保存静帧，确保浏览器预览、FFmpeg 与工程包使用相同的像素和方向。
async function stillFile(blob: Blob, name: string) {
    const image = await createImageBitmap(blob);
    try {
        const canvas = document.createElement("canvas");
        canvas.width = image.width;
        canvas.height = image.height;
        const ctx = canvas.getContext("2d");
        if (!ctx) throw new Error("无法创建图片画布");
        ctx.drawImage(image, 0, 0);
        return canvasPng(canvas, name);
    } finally {
        image.close();
    }
}

export async function importCanvasCutSource(source: CanvasCutSource | File, key: string, signal: AbortSignal) {
    const name = source.name;
    const blob = source instanceof File ? source : await sourceBlob(source, signal);
    signal.throwIfAborted();
    const kind = source instanceof File ? source.type.split("/")[0] : source.kind;
    const type = blob.type.startsWith(`${kind}/`) ? blob.type : (!(source instanceof File) && source.node.metadata?.mimeType) || (kind === "audio" ? "audio/mpeg" : "video/mp4");
    const file = kind === "image" ? await stillFile(blob, name) : new File([blob], name, { type });
    signal.throwIfAborted();
    return importCutFile(file, key, signal, source instanceof File ? undefined : resourceIdFromStorageKey(source.node.metadata?.storageKey));
}

export async function importCutCard(text: string, durationMs: number, ratio: string, key: string, signal: AbortSignal) {
    const canvas = document.createElement("canvas");
    Object.assign(canvas, cutFrameSize(ratio));
    paintCutTitleCard(canvas, text);
    const asset = await importCutFile(await canvasPng(canvas, `字卡 · ${text}`), key, signal);
    return { ...asset, durationMs: Math.max(asset.durationMs, durationMs), contentDurationMs: durationMs };
}
