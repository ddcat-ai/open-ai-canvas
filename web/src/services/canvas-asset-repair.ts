import { canvasNodeToAsset } from "@/lib/canvas/canvas-node-asset";
import { refreshResource, resourceIdFromStorageKey } from "@/services/api/resources";
import { ApiError } from "@/services/api/request";
import { useAssetStore, type Asset, type NewAsset } from "@/stores/use-asset-store";
import { useCanvasStore, type CanvasProject } from "@/stores/canvas/use-canvas-store";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import type { TimelineDirectMedia } from "@/types/timeline";
import { getActiveUserScope } from "@/lib/user-scope";

export type CanvasAssetRepairResult = {
    createdAssets: number;
    updatedProjects: number;
};

export function repairMissingCanvasAssets(projectIds?: Set<string>, partialAssets = false): CanvasAssetRepairResult {
    const assetStore = useAssetStore.getState();
    const canvasStore = useCanvasStore.getState();
    const assetIdByStorageKey = new Map<string, string>();
    const storageKeyByAssetId = new Map<string, string>();
    const knownAssetIds = new Set<string>();
    for (const asset of assetStore.assets) {
        knownAssetIds.add(asset.id);
        const storageKey = assetStorageKey(asset);
        // 场景、道具图片保留版本化引用；服务器仍以版本表校验历史资源归属。
        if (asset.category === "environment" || asset.category === "prop") {
            const history = asset.metadata?.projectAssetImageHistory;
            if (Array.isArray(history)) {
                for (const key of history) {
                    if (typeof key === "string" && key.startsWith("resource:") && !assetIdByStorageKey.has(key)) assetIdByStorageKey.set(key, asset.id);
                }
            }
        }
        if (storageKey) {
            storageKeyByAssetId.set(asset.id, storageKey);
            if (!assetIdByStorageKey.has(storageKey)) assetIdByStorageKey.set(storageKey, asset.id);
        }
    }

    let createdAssets = 0;
    let updatedProjects = 0;
    for (const project of canvasStore.projects) {
        if (projectIds && !projectIds.has(project.id)) continue;
        if (partialAssets) {
            for (const node of project.nodes) {
                if (node.metadata?.assetId) {
                    knownAssetIds.add(node.metadata.assetId);
                    // 节点声明只用于补充本地未加载的素材映射，不能覆盖素材库的真实绑定：
                    // 原地重生成的节点可能保留旧 assetId 却指向新资源，覆盖会让修复永远放行错误配对。
                    if (node.metadata.storageKey && !storageKeyByAssetId.has(node.metadata.assetId)) storageKeyByAssetId.set(node.metadata.assetId, node.metadata.storageKey);
                }
            }
            for (const clip of project.timeline?.clips || []) {
                if (clip.directMedia?.assetId) {
                    knownAssetIds.add(clip.directMedia.assetId);
                    if (clip.directMedia.storageKey && !storageKeyByAssetId.has(clip.directMedia.assetId)) storageKeyByAssetId.set(clip.directMedia.assetId, clip.directMedia.storageKey);
                }
            }
        }
        const repaired = repairProject(project, knownAssetIds, assetIdByStorageKey, storageKeyByAssetId, (node) => {
            // 受管生成结果由完成流程绑定身份，后台修复不能另建随机素材。
            if (node.metadata?.taskId && node.metadata.storageKey?.startsWith("resource:")) return undefined;
            const input = canvasNodeToAsset(node, { canvasId: project.id, source: "canvas-upload" });
            if (!input) return undefined;
            const assetId = useAssetStore.getState().addAsset(input);
            knownAssetIds.add(assetId);
            const storageKey = node.metadata?.storageKey;
            if (storageKey) {
                assetIdByStorageKey.set(storageKey, assetId);
                storageKeyByAssetId.set(assetId, storageKey);
            }
            createdAssets += 1;
            return assetId;
        });
        if (!repaired) continue;
        canvasStore.updateProject(project.id, repaired);
        updatedProjects += 1;
    }
    return { createdAssets, updatedProjects };
}

function repairProject(
    project: CanvasProject,
    knownAssetIds: Set<string>,
    assetIdByStorageKey: Map<string, string>,
    storageKeyByAssetId: Map<string, string>,
    createAsset: (node: CanvasNodeData) => string | undefined,
): Pick<CanvasProject, "nodes" | "timeline"> | null {
    let changed = false;
    const nodes = project.nodes.map((node) => {
        if (!isDurableMediaNode(node)) return node;
        const assetId = matchingAssetId(node.metadata?.assetId, node.metadata?.storageKey, knownAssetIds, assetIdByStorageKey, storageKeyByAssetId) || createAsset(node);
        if (!assetId || node.metadata?.assetId === assetId) return node;
        changed = true;
        return { ...node, metadata: { ...node.metadata, assetId } };
    });
    const timeline = project.timeline
        ? {
              ...project.timeline,
              clips: project.timeline.clips.map((clip) => {
                  const media = clip.directMedia;
                  if (!media || media.kind === "text" || !mediaContent(media)) return clip;
                  const assetId = matchingAssetId(media.assetId, media.storageKey, knownAssetIds, assetIdByStorageKey, storageKeyByAssetId) || createAsset(timelineMediaNode(media));
                  if (!assetId || media.assetId === assetId) return clip;
                  changed = true;
                  return { ...clip, directMedia: { ...media, assetId } };
              }),
          }
        : project.timeline;
    return changed ? { nodes, timeline } : null;
}

function matchingAssetId(explicitId: string | undefined, storageKey: string | undefined, knownAssetIds: Set<string>, assetIdByStorageKey: Map<string, string>, storageKeyByAssetId: Map<string, string>) {
    if (explicitId && knownAssetIds.has(explicitId) && (!storageKey || storageKeyByAssetId.get(explicitId) === storageKey)) return explicitId;
    return storageKey ? assetIdByStorageKey.get(storageKey) : undefined;
}

function isDurableMediaNode(node: CanvasNodeData) {
    return isCanvasMediaNodeType(node) && Boolean(node.metadata?.content || node.metadata?.storageKey);
}

function timelineMediaNode(media: TimelineDirectMedia): CanvasNodeData {
    const type = media.kind === "audio" ? CanvasNodeType.Audio : media.kind === "video" ? CanvasNodeType.Video : CanvasNodeType.Image;
    return {
        id: media.id,
        type,
        title: media.title,
        position: { x: 0, y: 0 },
        width: media.width || 320,
        height: media.height || (type === CanvasNodeType.Audio ? 120 : 240),
        metadata: {
            content: mediaContent(media),
            storageKey: media.storageKey,
            naturalWidth: media.width,
            naturalHeight: media.height,
            durationMs: media.durationMs,
            bytes: media.bytes,
            mimeType: media.mimeType,
        },
    };
}

function mediaContent(media: TimelineDirectMedia) {
    return media.url || media.dataUrl || media.content || "";
}

function assetStorageKey(asset: Asset) {
    return asset.kind === "text" || asset.kind === "entity" ? undefined : asset.data.storageKey;
}

export type CanvasVideoPreviewRepairResult = {
    clearedPreviews: number;
    updatedProjects: number;
};

/** 仅清理确认缺失的派生封面；网络/鉴权失败必须上抛，不能当作不存在。 */
export async function repairMissingCanvasVideoPreviews(projectIds?: Set<string>, lookup = refreshResource): Promise<CanvasVideoPreviewRepairResult> {
    const scope = getActiveUserScope();
    const projects = useCanvasStore.getState().projects.filter((project) => !projectIds || projectIds.has(project.id));
    const previewResourceIds = new Set<string>();
    for (const project of projects) {
        for (const node of project.nodes) {
            for (const id of previewResourceIDs(node)) previewResourceIds.add(id);
        }
    }
    const invalidIds = new Set<string>();
    const ids = [...previewResourceIds];
    for (let offset = 0; offset < ids.length; offset += 8) {
        await Promise.all(
            ids.slice(offset, offset + 8).map(async (id) => {
                try {
                    const resource = await lookup(id);
                    if (resource.status !== "ready") invalidIds.add(id);
                } catch (error) {
                    if (error instanceof ApiError && error.status === 404) invalidIds.add(id);
                    else throw error;
                }
            }),
        );
    }
    if (getActiveUserScope() !== scope) throw new Error("账号已切换，已停止修复视频封面");
    if (!invalidIds.size) return { clearedPreviews: 0, updatedProjects: 0 };

    let clearedPreviews = 0;
    let updatedProjects = 0;
    const canvasStore = useCanvasStore.getState();
    // Re-read live projects after I/O; never replace edits made while diagnosing.
    for (const project of canvasStore.projects.filter((item) => !projectIds || projectIds.has(item.id))) {
        let changed = false;
        const nodes = project.nodes.map((node) => {
            if (!previewResourceIDs(node).some((id) => invalidIds.has(id)) || !node.metadata?.videoPreview) return node;
            const { videoPreview: _videoPreview, ...metadata } = node.metadata;
            changed = true;
            clearedPreviews += 1;
            return { ...node, metadata };
        });
        if (!changed) continue;
        canvasStore.updateProject(project.id, { nodes });
        updatedProjects += 1;
    }
    return { clearedPreviews, updatedProjects };
}

function previewResourceIDs(node: CanvasNodeData): string[] {
    const preview = node.metadata?.videoPreview;
    if (!preview) return [];
    return Object.entries(preview).flatMap(([key, value]) => {
        if (!["storageKey", "url", "dataUrl", "content"].includes(key) || typeof value !== "string") return [];
        const id = resourceIdFromStorageKey(value) || value.match(/(?:^|\/)api\/resources\/([A-Za-z0-9_-]+)\/file(?:[?#]|$)/)?.[1];
        return id ? [id] : [];
    });
}

export type CanvasAssetRebindResult = {
    reboundNodes: number;
    createdAssets: number;
    updatedProjects: number;
};

const LOCAL_MEDIA_KEY_PATTERN = /^(image|video|audio|file|video-reference|audio-reference):/;
const RESOURCE_URL_PATTERN = /\/resources\/([A-Za-z0-9_-]{1,80})\/file/;
const RESOURCE_ID_PATTERN = /^[A-Za-z0-9_-]{1,80}$/;

/**
 * 强制对齐画布媒体与素材的绑定：以素材记录实际引用的资源为准校验节点声明的
 * (assetId, 资源) 对，不一致时重绑到引用同一资源的现有素材，缺失则按节点新建。
 * 服务端画布不变式只认「资源被 assetId 对应素材引用」，重绑后按素材先于画布
 * 推送即可在不破坏该不变式的前提下用本地画布覆盖云端。
 */
export function rebindInconsistentCanvasAssets(records: Asset[], projectIds?: Set<string>): CanvasAssetRebindResult {
    const identitiesByAssetId = new Map<string, Set<string>>();
    const assetIdByIdentity = new Map<string, string>();
    const registerAsset = (asset: Asset) => {
        const identities = assetIdentities(asset);
        identitiesByAssetId.set(asset.id, identities);
        for (const identity of identities) {
            if (!assetIdByIdentity.has(identity)) assetIdByIdentity.set(identity, asset.id);
        }
    };
    // 拒绝恢复路径只按当前画布声明的 assetId 拉取记录；修复过程中新建的素材不在
    // 这份清单里，下一轮会再次新建，形成每次重试都多一份重复素材的死循环。
    // 已在本机内存中的素材同样能通过服务端不变式，因此先一并登记，只补缺失的素材。
    for (const asset of records) registerAsset(asset);
    for (const asset of useAssetStore.getState().assets) {
        if (!identitiesByAssetId.has(asset.id)) registerAsset(asset);
    }

    let reboundNodes = 0;
    let createdAssets = 0;
    let updatedProjects = 0;
    const canvasStore = useCanvasStore.getState();
    for (const project of canvasStore.projects) {
        if (projectIds && !projectIds.has(project.id)) continue;
        let projectChanged = false;
        const resolveAssetId = (declaredId: string | undefined, identity: string, buildAsset: () => NewAsset | null): string | undefined => {
            if (declaredId && identitiesByAssetId.get(declaredId)?.has(identity)) return declaredId;
            const candidate = assetIdByIdentity.get(identity);
            if (candidate) return candidate;
            const input = buildAsset();
            if (!input) return declaredId;
            const assetStore = useAssetStore.getState();
            const assetId = assetStore.addAsset(input);
            identitiesByAssetId.set(assetId, new Set([identity]));
            if (!assetIdByIdentity.has(identity)) assetIdByIdentity.set(identity, assetId);
            createdAssets += 1;
            return assetId;
        };
        const nodes = project.nodes.map((node) => {
            if (!isCanvasMediaNodeType(node)) return node;
            const identity = mediaNodeIdentity(node.metadata?.storageKey, node.metadata?.content);
            if (!identity) return node;
            const assetId = resolveAssetId(node.metadata?.assetId, identity, () => canvasNodeToAsset(node, { canvasId: project.id, source: "canvas-manual" }));
            if (!assetId || node.metadata?.assetId === assetId) return node;
            reboundNodes += 1;
            projectChanged = true;
            return { ...node, metadata: { ...node.metadata, assetId } };
        });
        const timeline = project.timeline
            ? {
                  ...project.timeline,
                  clips: project.timeline.clips.map((clip) => {
                      const media = clip.directMedia;
                      const identity = media && media.kind !== "text" ? mediaNodeIdentity(media.storageKey, mediaContent(media)) : undefined;
                      if (!media || !identity) return clip;
                      const assetId = resolveAssetId(media.assetId, identity, () => canvasNodeToAsset(timelineMediaNode(media), { canvasId: project.id, source: "canvas-manual" }));
                      if (!assetId || media.assetId === assetId) return clip;
                      reboundNodes += 1;
                      projectChanged = true;
                      return { ...clip, directMedia: { ...media, assetId } };
                  }),
              }
            : project.timeline;
        if (!projectChanged) continue;
        canvasStore.updateProject(project.id, { nodes, timeline });
        updatedProjects += 1;
    }
    return { reboundNodes, createdAssets, updatedProjects };
}

/** 收集画布媒体节点与时间线片段声明过 assetId 的媒体引用，供强制覆盖前批量拉取服务端素材记录。 */
export function collectCanvasMediaAssetIds(projects: CanvasProject[]): Set<string> {
    const ids = new Set<string>();
    for (const project of projects) {
        for (const node of project.nodes) {
            if (isCanvasMediaNodeType(node) && node.metadata?.assetId && mediaNodeIdentity(node.metadata.storageKey, node.metadata.content)) ids.add(node.metadata.assetId);
        }
        for (const clip of project.timeline?.clips || []) {
            const media = clip.directMedia;
            if (media?.assetId && media.kind !== "text" && mediaNodeIdentity(media.storageKey, mediaContent(media))) ids.add(media.assetId);
        }
    }
    return ids;
}

function isCanvasMediaNodeType(node: CanvasNodeData) {
    return node.type === CanvasNodeType.Image || node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio;
}

function mediaNodeIdentity(storageKey: string | undefined, content: string | undefined) {
    const fromKey = mediaIdentityFromValue(storageKey);
    if (fromKey) return fromKey;
    const resourceId = resourceIdFromStorageKey(content);
    if (resourceId) return resourceIdFromIdentity(resourceId);
    const urlMatch = RESOURCE_URL_PATTERN.exec(content || "");
    return urlMatch ? urlMatch[1] : undefined;
}

function mediaIdentityFromValue(value: string | undefined) {
    const key = value?.trim();
    if (!key || key.startsWith("data:") || key.startsWith("blob:")) return undefined;
    const resourceId = resourceIdFromStorageKey(key);
    if (resourceId) return resourceIdFromIdentity(resourceId);
    const urlMatch = RESOURCE_URL_PATTERN.exec(key);
    if (urlMatch) return urlMatch[1];
    // 本地存储 key（image:/video:…）上传时以 key 为幂等标识，同名必得同资源，可作稳定身份。
    return LOCAL_MEDIA_KEY_PATTERN.test(key) ? key : undefined;
}

function resourceIdFromIdentity(candidate: string | undefined) {
    const id = candidate?.trim() || "";
    return RESOURCE_ID_PATTERN.test(id) ? id : undefined;
}

/** 镜像服务端 guard 的素材资源定位来源：storageKey、resourceKey 与 URL 形态的资源引用。 */
function assetIdentities(asset: Asset) {
    const identities = new Set<string>();
    const data = asset.kind === "text" || asset.kind === "entity" ? undefined : asset.data;
    const values = [
        ...((asset.category === "environment" || asset.category === "prop") && Array.isArray(asset.metadata?.projectAssetImageHistory) ? asset.metadata.projectAssetImageHistory.filter((value): value is string => typeof value === "string") : []),
        typeof asset.metadata?.resourceKey === "string" ? asset.metadata.resourceKey : "",
        assetStorageKey(asset) || "",
        ...(data && "url" in data && typeof data.url === "string" ? [data.url] : []),
        ...(data && "dataUrl" in data && typeof data.dataUrl === "string" ? [data.dataUrl] : []),
        asset.coverUrl || "",
    ];
    for (const value of values) {
        const identity = mediaIdentityFromValue(value);
        if (identity) identities.add(identity);
    }
    return identities;
}
