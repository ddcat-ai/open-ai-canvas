import { CanvasNodeType, type CanvasDramaRef, type CanvasNodeData } from "@/types/canvas";

// 画布节点上的短剧绑定读数：只读节点自身的 metadata，不认识短剧数据，
// 因此核心可以同步使用，不必等短剧域的实现文件装载。

export type DramaProjectionMedia = {
    /** 资源对应的素材记录；画布媒体节点必须带 assetId 才能保存。 */
    assetIdOf: (resourceId: string) => string | undefined;
    /** 资源文件地址；节点实际展示时按 storageKey 换取授权地址。 */
    urlOf: (resourceId: string) => string;
    imageSizeOf?: (resourceId: string) => { width: number; height: number } | undefined;
};

export type DramaCanvasPresence = {
    cast: ReadonlyMap<string, boolean>;
    segment: ReadonlyMap<string, boolean>;
    final: ReadonlyMap<string, boolean>;
};

export type DramaCurrentMedia = {
    castImage: (castId: string) => string | undefined | null;
    segmentVideo: (segmentId: string) => string | undefined | null;
    finalVideo: (episodeId: string) => string | undefined | null;
};

export type DramaAdoptTarget = { kind: "cast"; castId: string } | { kind: "segment"; episodeId: string; segmentIndex: number; segmentId: string };

/** 节点自身或所在剧情段框上的短剧绑定。 */
export function dramaRefOf(node: CanvasNodeData | undefined, nodes: CanvasNodeData[]): CanvasDramaRef | undefined {
    if (!node) return undefined;
    if (node.metadata?.dramaRef) return node.metadata.dramaRef;
    const parent = node.parentId ? nodes.find((item) => item.id === node.parentId) : undefined;
    return parent?.metadata?.dramaRef;
}

/** 旧节点没有记录投送用途，按所在的剧情段框识别参考图副本。 */
export function dramaSettingNodes(nodes: CanvasNodeData[], projectId: string) {
    const segments = new Set(nodes.filter((node) => node.type === CanvasNodeType.Frame && node.metadata?.dramaRef?.kind === "segment").map((node) => node.id));
    const settings = new Map<string, CanvasNodeData>();
    for (const node of nodes) {
        const ref = node.metadata?.dramaRef;
        if (node.type !== CanvasNodeType.Image || ref?.projectId !== projectId || ref.kind !== "cast" || ref.castRole === "reference") continue;
        if (!ref.castRole && node.parentId && segments.has(node.parentId)) continue;
        if (!settings.has(ref.id)) settings.set(ref.id, node);
    }
    return settings;
}

/**
 * 短剧侧是否已更新：短剧当前资源与投送时不同，且与节点正在显示的媒体也不同。
 * 未加载到短剧数据（null）时不判断，避免误报。
 */
export function isDramaNodeStale(node: CanvasNodeData, current: DramaCurrentMedia) {
    const ref = node.metadata?.dramaRef;
    if (!ref || node.type === CanvasNodeType.Frame) return false;
    const latest = ref.kind === "cast" ? current.castImage(ref.id) : ref.kind === "segment" ? current.segmentVideo(ref.id) : current.finalVideo(ref.id);
    if (latest === null || !latest) return false;
    const shown = node.metadata?.storageKey?.startsWith("resource:") ? node.metadata.storageKey.slice("resource:".length) : "";
    return latest !== (ref.baseResourceId || "") && latest !== shown;
}

/** 节点默认的采用目标：图片按设定绑定，视频按所在剧情段；无绑定时返回 null，由用户选择。 */
export function defaultDramaAdoptTarget(node: CanvasNodeData, nodes: CanvasNodeData[]): DramaAdoptTarget | null {
    const ref = dramaRefOf(node, nodes);
    if (!ref) return null;
    if (node.type === CanvasNodeType.Image && ref.kind === "cast") return { kind: "cast", castId: ref.id };
    if (node.type === CanvasNodeType.Video && ref.kind === "segment" && ref.episodeId && ref.segmentIndex !== undefined) return { kind: "segment", episodeId: ref.episodeId, segmentIndex: ref.segmentIndex, segmentId: ref.id };
    return null;
}

/**
 * 画布分镜脚本 → 短剧自动制作的分镜原文：输出 {"shots":[...]} JSON，字段与服务端分镜导入一致，
 * 服务端直接转录，不经过文本模型；台词按“名字：台词”拆出说话人。
 */
export function canvasStoryboardToDramaSource(node: CanvasNodeData): { text: string; shotCount: number } | null {
    const rows = node.metadata?.storyboard?.rows || [];
    // 旧画布或 Agent 写入的行可能缺字段，统一按空串处理。
    const text = (value: unknown) => (typeof value === "string" ? value.trim() : "");
    const shots = rows
        .map((row) => {
            const dialogue = text(row.dialogue);
            const speakerMatch = dialogue.match(/^([^：:\n]{1,20})[：:]\s*([\s\S]+)$/);
            const characters = (row.characters || []).map((item) => text(item.characterName)).filter(Boolean);
            const shot: Record<string, unknown> = {
                action: text(row.plotDescription),
                imagePrompt: text(row.imageGenerationPrompt),
                videoPrompt: [row.videoMotionPrompt, row.motion].map(text).filter(Boolean).join("；"),
                shotSize: text(row.shotSize),
                camera: text(row.camera),
                durationSeconds: row.durationSeconds > 0 ? row.durationSeconds : undefined,
                characters: characters.length ? characters : undefined,
                speaker: speakerMatch ? speakerMatch[1].trim() : undefined,
                dialogue: speakerMatch ? speakerMatch[2].trim() : dialogue || undefined,
            };
            return Object.fromEntries(Object.entries(shot).filter(([, value]) => value !== undefined && value !== ""));
        })
        .filter((shot) => shot.action || shot.dialogue || shot.imagePrompt);
    if (!shots.length) return null;
    return { text: JSON.stringify({ shots }), shotCount: shots.length };
}
