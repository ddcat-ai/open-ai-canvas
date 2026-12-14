import { loadCanvasDrawing, loadCanvasDrawingPreview, loadCanvasDrawingRender } from "@/lib/canvas/canvas-drawing-storage";
import { resourceFileUrl, resourceStorageKey, uploadResourceFile } from "@/services/api/resources";
import type { CanvasProject } from "@/stores/canvas/use-canvas-store";
import type { CanvasTransferMode } from "@/services/api/canvas-transfer";

async function uploadDrawingFile(blob: Blob, signal: AbortSignal) {
    const checksum = [...new Uint8Array(await crypto.subtle.digest("SHA-256", await blob.arrayBuffer()))].map((byte) => byte.toString(16).padStart(2, "0")).join("");
    const resource = await uploadResourceFile(blob, "image", { signal, idempotencyKey: `canvas-transfer-drawing:${checksum}` });
    return { storageKey: resourceStorageKey(resource.id), url: resourceFileUrl(resource.id) };
}

export async function prepareCanvasTransferDrawings(projects: CanvasProject[], mode: CanvasTransferMode, signal: AbortSignal) {
    const drawings: Record<string, Record<string, unknown>> = {};
    const inline = new Map<string, string>();
    const materialize = async (value: unknown): Promise<unknown> => {
        signal.throwIfAborted();
        if (Array.isArray(value)) {
            const result: unknown[] = [];
            for (const child of value) result.push(await materialize(child));
            return result;
        }
        if (value && typeof value === "object") {
            const result: Record<string, unknown> = {};
            for (const [key, child] of Object.entries(value)) result[key] = await materialize(child);
            return result;
        }
        if (typeof value === "string" && /^(?:data:image\/|blob:)/.test(value)) {
            if (mode === "internal") throw new Error("绘图包含本机图片，请先使用完整导出");
            if (inline.has(value)) return inline.get(value);
            const response = await fetch(value, { signal });
            if (!response.ok) throw new Error("绘图依赖图片读取失败");
            const file = await uploadDrawingFile(await response.blob(), signal);
            inline.set(value, file.url);
            return file.url;
        }
        return value;
    };
    for (const project of projects) {
        const saved: Record<string, unknown> = {};
        for (const node of project.nodes) {
            const id = node.type === "drawing" ? node.metadata?.drawingId : undefined;
            if (!id || saved[id]) continue;
            const document = await loadCanvasDrawing(project.id, id, { hydrateImages: false });
            if (!document) throw new Error(`绘图「${node.title}」的本机文档缺失，请在原设备导出`);
            const result: Record<string, unknown> = { ...document, snapshot: await materialize(document.snapshot) };
            const previewKey = node.metadata?.drawingPreviewStorageKey;
            if (previewKey?.startsWith("resource:")) result.previewStorageKey = previewKey;
            if (mode === "portable") {
                const [preview, render] = await Promise.all([loadCanvasDrawingPreview(project.id, id), loadCanvasDrawingRender(project.id, id)]);
                if (preview && !result.previewStorageKey) result.previewStorageKey = (await uploadDrawingFile(preview, signal)).storageKey;
                if (render) {
                    const media = render.storageKey?.startsWith("resource:") ? { storageKey: render.storageKey } : await uploadDrawingFile(render.blob, signal);
                    result.generationRender = { storageKey: media.storageKey, pageId: render.pageId, width: render.width, height: render.height, mimeType: render.mimeType, background: render.background };
                }
            }
            saved[id] = result;
        }
        if (Object.keys(saved).length) drawings[project.id] = saved;
    }
    return drawings;
}
