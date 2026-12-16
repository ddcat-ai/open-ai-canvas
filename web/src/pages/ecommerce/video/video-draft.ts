import { resourceFileUrl } from "@/services/api/resources";

import type { DraftImage, DraftVideo, VideoRegions, VideoTrim } from "./use-ecommerce-video";
import type { AudioChoice, EcommerceVideoFeature, MaterialSlot, ReplaceKind } from "./video-kinds";
import type { MaterialMention } from "./replication-mentions";

/*
 * 商品视频左侧面板的草稿：刷新或切换页面后恢复已经上传好的素材、参考视频和填写的内容。
 * 只保存资源 ID 与文字（几 KB），不保存文件本身；还在上传中的素材不会写入草稿。
 * 按用户分开存，换账号不会看到别人的草稿。
 */

export type VideoDraft = {
    model?: string;
    feature: EcommerceVideoFeature;
    kind: ReplaceKind;
    images: Array<Pick<DraftImage, "slot" | "category" | "resourceId" | "name" | "durationMs" | "canvasNodeId">>;
    video: Pick<DraftVideo, "resourceId" | "name" | "durationMs" | "width" | "height" | "projectId" | "canvasNodeId"> | null;
    linkText: string;
    notes: string;
    mentions?: MaterialMention[];
    originalSpeed?: boolean;
    subjectHint: string;
    productName?: string;
    subjectHintCleared?: boolean;
    productNameCleared?: boolean;
    audio: AudioChoice;
    keepMusic: boolean;
    talking: boolean;
    faceConsent: boolean;
    trim: VideoTrim | null;
    regions: VideoRegions | null;
    ratio: string;
    resolution: string;
    canvasLinks?: CanvasVideoLinkSnapshot;
};

export type CanvasVideoSource = { id: string; resourceId: string; name: string; category?: string };
export type CanvasVideoLinks = { images: CanvasVideoSource[]; video?: CanvasVideoSource; notes: string; connectedNotes?: string[] };
type CanvasVideoLinkSnapshot = { signature: string; imageSignature: string; imageKeys: string[]; videoSignature: string; videoId?: string; sourceNotes: string; appendedNotes: string };

export function reconcileCanvasVideoLinks(links: CanvasVideoLinks, slots: MaterialSlot[], kind: ReplaceKind, current: { images: DraftImage[]; video: DraftVideo | null; notes: string; snapshot?: CanvasVideoLinkSnapshot }, createId: () => string) {
    const signature = JSON.stringify([kind, links]);
    const previous = current.snapshot;
    if (previous?.signature === signature) return;

    const key = ({ slot, resourceId }: { slot: string; resourceId: string }) => JSON.stringify([slot, resourceId]);
    const imageSlots = slots.filter((slot) => slot.media !== "audio");
    const selected = links.images.flatMap((source) => {
        const matches = imageSlots.filter((slot) => slot.category === source.category);
        const slot =
            matches.find((candidate) => current.images.some((image) => image.slot === candidate.key && image.category === candidate.category && image.resourceId === source.resourceId)) ?? matches[0] ?? (kind !== "combination" ? imageSlots[0] : undefined);
        return slot ? [{ source, slot }] : [];
    });
    const imageSignature = JSON.stringify(selected.map(({ source, slot }) => [slot.key, source.id, source.resourceId]));
    let images = current.images;
    let imageKeys = previous?.imageKeys || [];
    if (previous?.imageSignature !== imageSignature) {
        const previousKeys = new Set(previous?.imageKeys ?? images.filter((image) => image.name === "上游参考图").map(key));
        const desiredKeys = new Set(selected.map(({ source, slot }) => key({ slot: slot.key, resourceId: source.resourceId })));
        images = images.filter((image) => !previousKeys.has(key(image)) || desiredKeys.has(key(image)));
        const managed = new Set(images.filter((image) => previousKeys.has(key(image))).map(key));
        for (const { source, slot } of selected) {
            const resourceKey = key({ slot: slot.key, resourceId: source.resourceId });
            if (images.some((image) => key(image) === resourceKey) || images.filter((image) => image.slot === slot.key && image.category === slot.category).length >= slot.max) continue;
            images.push({ id: createId(), slot: slot.key, category: slot.category, resourceId: source.resourceId, name: source.name, previewUrl: resourceFileUrl(source.resourceId), canvasNodeId: source.id });
            managed.add(resourceKey);
        }
        imageKeys = [...managed];
    }

    const previousVideoId = previous?.videoId ?? (current.video?.name === "上游参考视频" ? current.video.resourceId : undefined);
    const source = links.video;
    const videoSignature = JSON.stringify(source || null);
    let video = current.video;
    let videoId = previousVideoId;
    if (previous?.videoSignature !== videoSignature && (!video || previousVideoId === video.resourceId)) {
        if (source?.resourceId !== video?.resourceId) {
            video = source ? { resourceId: source.resourceId, name: source.name, previewUrl: resourceFileUrl(source.resourceId), durationMs: 0, width: 0, height: 0, canvasNodeId: source.id } : null;
        }
        videoId = source?.resourceId;
    }

    let notes = current.notes;
    let appendedNotes = previous?.appendedNotes || "";
    const sources = [links.notes, ...(links.connectedNotes || [])].filter(Boolean);
    const sourceNotes = sources.join("\n");
    if (previous?.sourceNotes !== sourceNotes) {
        if (appendedNotes && notes === appendedNotes) notes = "";
        else if (appendedNotes && notes.endsWith(`\n${appendedNotes}`)) notes = notes.slice(0, -appendedNotes.length - 1);
        appendedNotes = sources.filter((text) => !notes.includes(text)).join("\n");
        if (appendedNotes) notes = [notes, appendedNotes].filter(Boolean).join("\n");
    }
    return { images, video, notes, snapshot: { signature, imageSignature, imageKeys, videoSignature, videoId, sourceNotes, appendedNotes } };
}

const KEY = "ecv-draft:v1:";

export function loadVideoDraft(userId: string): VideoDraft | null {
    if (!userId) return null;
    try {
        const raw = window.localStorage.getItem(KEY + userId);
        if (!raw) return null;
        const draft = JSON.parse(raw) as VideoDraft;
        return draft && typeof draft === "object" && Array.isArray(draft.images) ? draft : null;
    } catch {
        return null;
    }
}

export function saveVideoDraft(userId: string, draft: VideoDraft) {
    if (!userId) return;
    try {
        window.localStorage.setItem(KEY + userId, JSON.stringify(draft));
    } catch {
        // 存储已满或被禁用：草稿只在本次页面内保留。
    }
}

/** 旧的无来源草稿只归入一个入口，不能复制给首页和其他页面。 */
export function loadWorkspaceVideoDraft(userId: string, workspace: string): VideoDraft | null {
    if (!userId) return null;
    const own = loadVideoDraft(`${userId}:${workspace}`);
    if (own) return own;
    if (workspace !== "script" && workspace !== "video") return null;
    const legacy = loadVideoDraft(userId);
    if (!legacy || (legacy.feature === "viral" ? "script" : "video") !== workspace) return null;
    return legacy;
}

export function draftImages(draft: VideoDraft | null, createId: () => string): DraftImage[] {
    return (draft?.images || []).filter((item) => item.resourceId).map((item) => ({ ...item, id: createId(), previewUrl: item.category === "voice_audio" ? "" : resourceFileUrl(item.resourceId) }));
}

export function draftVideo(draft: VideoDraft | null): DraftVideo | null {
    const video = draft?.video;
    return video?.resourceId ? { ...video, previewUrl: resourceFileUrl(video.resourceId) } : null;
}
