import type { DramaCast, DramaCastKind, DramaEpisode, DramaSegment, DramaShot, DramaStatus, DramaTakeKind } from "@/lib/canvas/canvas-short-drama-api";

// 短剧制作台（短剧域）与精修画布（核心）共用的常量与纯函数。
// 放在核心侧，两边都从这里取：核心因此不必静态依赖短剧域的实现文件。

/** 短剧查询键：制作台与精修画布共用，任一侧写入后失效同一份缓存。 */
export const dramaKeys = {
    summary: (projectId: string) => ["drama", projectId, "summary"] as const,
    episode: (projectId: string, episodeId: string) => ["drama", projectId, "episode", episodeId] as const,
    /** 全部单集详情；插入或删除集会改动后续各集的集号。 */
    episodes: (projectId: string) => ["drama", projectId, "episode"] as const,
    cast: (projectId: string) => ["drama", projectId, "cast"] as const,
    castImpact: (projectId: string, castId: string) => ["drama", projectId, "cast-impact", castId] as const,
    jobs: (projectId: string) => ["drama", projectId, "jobs"] as const,
    takes: (projectId: string, kind: DramaTakeKind, ownerId: string) => ["drama", projectId, "takes", kind, ownerId] as const,
    canvas: (projectId: string) => ["drama", projectId, "canvas"] as const,
    chapters: (projectId: string) => ["drama", projectId, "chapters"] as const,
};

/** 短剧服务端错误原因：制作台与画布按同一组 reason 判断。 */
export const DRAMA_ERROR_REASON = { budgetExhausted: "drama_budget_exhausted", segmentChanged: "drama_segment_changed", episodeConfirmRequired: "drama_episode_confirm_required" } as const;

/** 短剧文案与数字格式：制作台和精修画布共用，避免两边各写一份。 */
export const DRAMA_CAST_KIND_LABEL: Record<DramaCastKind | "image", string> = { character: "角色", prop: "道具", scene: "场景", image: "图片" };

export const DRAMA_STATUS_LABEL: Record<DramaStatus, string> = { draft: "未开始", running: "制作中", paused: "已暂停", completed: "已完成" };

export function dramaCastDisplayName(cast: Pick<DramaCast, "name" | "lookName">) {
    return cast.lookName ? `${cast.name} · ${cast.lookName}` : cast.name;
}

export function formatDramaCredits(microcredits: number) {
    const credits = microcredits / 1_000_000;
    if (credits >= 10_000) return `${(credits / 10_000).toFixed(credits >= 100_000 ? 0 : 1)}万`;
    return credits.toLocaleString("zh-CN", { maximumFractionDigits: credits >= 100 ? 0 : 2 });
}

/** 短剧 ↔ 精修画布的跳转参数与定位对象。 */
export const DRAMA_CANVAS_PARAM = "drama";
export const DRAMA_CANVAS_FOCUS_PARAM = "dramaFocus";
export const DRAMA_CANVAS_EDITOR_PARAM = "dramaEditor";
export type DramaCanvasEditor = "canvas" | "previs" | "timeline";

/** 从制作台跳到画布时要投送或定位的对象。 */
export type DramaCanvasFocus = { kind: "cast"; castId: string } | { kind: "segment"; episodeId: string; segmentIndex: number } | { kind: "episode"; episodeId: string } | { kind: "final"; episodeId: string };

export function parseDramaCanvasEditor(value: string | null | undefined): DramaCanvasEditor | null {
    if (!value || value === "canvas") return "canvas";
    return value === "previs" || value === "timeline" ? value : null;
}

export function encodeDramaCanvasFocus(focus: DramaCanvasFocus) {
    switch (focus.kind) {
        case "cast":
            return `cast:${focus.castId}`;
        case "segment":
            return `segment:${focus.episodeId}:${focus.segmentIndex}`;
        default:
            return `${focus.kind}:${focus.episodeId}`;
    }
}

export function parseDramaCanvasFocus(value: string | null | undefined): DramaCanvasFocus | null {
    const [kind, id, index] = (value || "").split(":");
    if (!id) return null;
    if (kind === "cast") return { kind, castId: id };
    if (kind === "segment") {
        const segmentIndex = Number(index);
        return Number.isInteger(segmentIndex) && segmentIndex >= 0 ? { kind, episodeId: id, segmentIndex } : null;
    }
    if (kind === "episode" || kind === "final") return { kind, episodeId: id };
    return null;
}

export type DramaCanvasAssetItem = { resourceId: string; title?: string; category?: string };

/** 剧情段投送到预演台的请求。 */
export type DramaPrevisRequest = {
    episode: Pick<DramaEpisode, "id" | "projectId" | "number">;
    segment: DramaSegment;
    shots: DramaShot[];
    aspectRatio: string;
    sourceNodeId: string;
};
