import { createZip } from "@/lib/zip";
import { getImageBlob } from "@/services/image-storage";
import { getMediaBlob } from "@/services/file-storage";
import type { CanvasExportAsset } from "@/types/canvas-export";

/** UTF-8 percent encoding keeps distinct storage IDs distinct inside an archive. */
export function packageSegment(value: string): string {
    return encodeURIComponent(value).replace(/\./g, "%2E");
}
export function downloadName(value: string): string {
    return value.replace(/[\x00-\x1f\\/:*?"<>|]/g, "_").trim() || "画布";
}

export class MediaPackage {
    private readonly entries = new Map<string, BlobPart>();

    put(path: string, data: BlobPart): void {
        if (this.entries.has(path)) throw new Error(`导出文件路径重复：${path}`);
        this.entries.set(path, data);
    }

    async collect(keys: Iterable<string>, directory: string, imageKeys?: ReadonlySet<string>, onProgress?: (completed: number, total: number) => void): Promise<CanvasExportAsset[]> {
        const uniqueKeys = [...new Set(keys)];
        const assets: Array<CanvasExportAsset | undefined> = new Array(uniqueKeys.length);
        let next = 0;
        let completed = 0;
        let failed = false;
        onProgress?.(0, uniqueKeys.length);
        // 有界并发避免慢素材阻塞整条队列，同时限制视频下载的内存与网络占用。
        await Promise.all(
            Array.from({ length: Math.min(4, uniqueKeys.length) }, async () => {
                while (!failed && next < uniqueKeys.length) {
                    const index = next++;
                    const storageKey = uniqueKeys[index];
                    try {
                        const image = imageKeys ? imageKeys.has(storageKey) : storageKey.startsWith("image:") || storageKey.startsWith("generation-image:");
                        const blob = await (image ? getImageBlob(storageKey) : getMediaBlob(storageKey));
                        if (failed) return;
                        // 无本地文件的引用继续保留在清单中，沿用原有导入合同。
                        if (blob) {
                            const path = `${directory}/${packageSegment(storageKey)}`;
                            this.put(path, blob);
                            assets[index] = { path, storageKey, mimeType: blob.type || "application/octet-stream", bytes: blob.size };
                        }
                        onProgress?.(++completed, uniqueKeys.length);
                    } catch (error) {
                        failed = true;
                        throw error;
                    }
                }
            }),
        );
        return assets.filter((asset): asset is CanvasExportAsset => !!asset);
    }

    async finish(manifestPath: string, manifest: unknown): Promise<Blob> {
        this.put(manifestPath, JSON.stringify(manifest, null, 2));
        return createZip([...this.entries].map(([name, data]) => ({ name, data })));
    }
}

export function referencedStorageKeys(root: unknown): Set<string> {
    const result = new Set<string>();
    const visited = new Set<object>();
    const queue = [root];
    while (queue.length) {
        const item = queue.pop();
        if (item === null || typeof item !== "object" || visited.has(item)) continue;
        visited.add(item);
        for (const [name, child] of Object.entries(item)) {
            if (name === "storageKey" && typeof child === "string" && child.includes(":")) result.add(child);
            else if (child && typeof child === "object") queue.push(child);
        }
    }
    return result;
}
