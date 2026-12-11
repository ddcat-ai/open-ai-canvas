import type { GalleryBatch, GalleryFilter } from "./workbench-gallery";

/** 视频网格按单张卡片筛选，批次本身仍完整保留给取消、恢复和下载整组操作。 */
export function filterVideoGalleryTiles(batch: Pick<GalleryBatch, "tiles" | "prompt" | "promptHidden" | "toolName">, filter: GalleryFilter, query = "") {
    const normalized = query.trim().toLocaleLowerCase();
    if (filter === "all" && !normalized) return batch.tiles;
    const filtered = batch.tiles.filter((tile) => {
        const task = "task" in tile ? tile.task : undefined;
        const prompt = batch.promptHidden || task?.promptHidden ? "" : task?.prompt || batch.prompt;
        if (normalized && !`${prompt} ${batch.toolName || ""}`.toLocaleLowerCase().includes(normalized)) return false;
        if (filter === "active") return tile.type === "active" || (tile.type === "pending" && tile.state === "submitting");
        if (filter === "done") return tile.type === "output" || tile.type === "loading";
        if (filter === "failed") return tile.type === "failed" || (tile.type === "pending" && tile.state === "unsubmitted");
        return true;
    });
    // 大部分视频批次只有一张卡；筛选未改变该批内容时保留引用，避免让 memo 卡片重渲。
    return filtered.length === batch.tiles.length ? batch.tiles : filtered;
}
