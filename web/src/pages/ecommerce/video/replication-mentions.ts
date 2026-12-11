import type { VideoReplicationAsset, VideoReplicationAssetCategory } from "@/services/api/video-replication";

export type MaterialMention = { token: string; resourceId: string; category: VideoReplicationAssetCategory };

export function bindMaterialMention(bindings: MaterialMention[], label: string, resourceId: string, category: VideoReplicationAssetCategory): MaterialMention {
    const existing = bindings.find((item) => item.resourceId === resourceId && item.category === category);
    if (existing) return existing;
    let token = label;
    for (let suffix = 2; bindings.some((item) => item.token === token); suffix++) token = `${label}（${suffix}）`;
    return { token, resourceId, category };
}

function mentionPattern(bindings: MaterialMention[]) {
    const tokens = bindings.map((item) => item.token).sort((a, b) => b.length - a.length);
    return new RegExp(`@(${tokens.map((token) => token.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|")})(?![A-Za-z\\p{N}_])`, "gu");
}

export function compileMaterialMentions(notes: string, bindings: MaterialMention[], assets: Pick<VideoReplicationAsset, "id" | "resourceId" | "category">[]) {
    if (!bindings.length) return notes;
    return notes.replace(mentionPattern(bindings), (_match, token: string) => {
        const binding = bindings.find((item) => item.token === token)!;
        const asset = assets.find((item) => item.resourceId === binding.resourceId && item.category === binding.category);
        if (!asset) throw new Error(`引用的「${token}」已移除，请重新选择素材`);
        return `@[node:${asset.id}]`;
    });
}

export function restoreMaterialMentions(prompt: string, assets: VideoReplicationAsset[]) {
    const bindings: MaterialMention[] = [];
    const notes = prompt.replace(/@\[node:([A-Za-z0-9_-]{1,64})\]/g, (raw, id: string) => {
        const asset = assets.find((item) => item.id === id);
        if (!asset) throw new Error("作品引用的素材已移除，请先恢复素材");
        const binding = bindMaterialMention(bindings, asset.label || asset.name, asset.resourceId, asset.category);
        if (!bindings.includes(binding)) bindings.push(binding);
        return `@${binding.token}`;
    });
    return { notes, bindings };
}
