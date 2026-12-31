import { prepareRasterSource } from "@/lib/image-raster";
import { getMediaBlob } from "@/services/file-storage";
import { getImageBlob } from "@/services/image-storage";
import type { CanvasNodeData } from "@/types/canvas";

// 使用 browser-process 授权读取原图，资源读取失败时保留错误。
export function resolveProcessableImageSource(node: CanvasNodeData) {
    const { content = "", storageKey } = node.metadata ?? {};
    if (!storageKey) return prepareRasterSource(content);
    const readBlob = storageKey.startsWith("image:") || storageKey.startsWith("generation-image:") ? getImageBlob : getMediaBlob;
    return prepareRasterSource(content, () => readBlob(storageKey));
}
