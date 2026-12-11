import { nanoid } from "nanoid";
import { getActiveUserScope } from "@/lib/user-scope";
import { captureVideoCoverFrame } from "@/lib/canvas/canvas-video-frame";
import { resourceIdFromStorageKey, resourceStorageKey } from "@/services/api/resources";
import { getImageBlob, setImageBlob, uploadImage } from "@/services/image-storage";
import { hasRemoteUserDataSyncSession, saveRemoteUserDataNow } from "@/services/user-data-sync";
import { flushCanvasStorePersistence, useCanvasStore, type CanvasProject } from "@/stores/canvas/use-canvas-store";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

export async function prepareCanvasCover(node: CanvasNodeData, player?: HTMLVideoElement): Promise<NonNullable<CanvasProject["cover"]>> {
    const scope = getActiveUserScope();
    const key = node.metadata?.storageKey;
    const url = node.metadata?.content || node.metadata?.previewContent || "";
    let image: Blob | string;
    if (node.type === CanvasNodeType.Video) {
        if (!player) throw new Error("请选择视频画面");
        image = await captureVideoCoverFrame(player);
    } else {
        const resourceId = resourceIdFromStorageKey(key);
        if (resourceId) return { storageKey: resourceStorageKey(resourceId) };
        const stored = key ? await getImageBlob(key) : null;
        if (stored && key?.startsWith("image:")) return { storageKey: key };
        image = stored || url;
        if (!image) throw new Error("未找到可用的图片");
    }
    if (getActiveUserScope() !== scope) throw new Error("工作空间已切换");
    if (hasRemoteUserDataSyncSession()) {
        const uploaded = await uploadImage(image);
        if (uploaded.pendingRemoteUpload) throw new Error(uploaded.remoteUploadError || "封面上传失败");
        return { storageKey: uploaded.storageKey };
    }
    let blob: Blob;
    if (typeof image === "string") {
        const response = await fetch(image);
        if (!response.ok) throw new Error("读取封面图片失败");
        blob = await response.blob();
    } else {
        blob = image;
    }
    const storageKey = `image:${scope}:${nanoid()}`;
    if (getActiveUserScope() !== scope) throw new Error("工作空间已切换");
    await setImageBlob(storageKey, blob);
    return { storageKey };
}

export async function saveCanvasCover(projectId: string, cover: CanvasProject["cover"], scope: string) {
    const store = useCanvasStore.getState();
    if (scope !== getActiveUserScope()) throw new Error("工作空间已切换");
    const project = store.openProject(projectId);
    if (!project) throw new Error("画布不存在");
    store.updateProject(projectId, { cover });
    try {
        await flushCanvasStorePersistence();
        if (scope !== getActiveUserScope()) throw new Error("工作空间已切换");
        if (hasRemoteUserDataSyncSession()) {
            await saveRemoteUserDataNow(projectId);
            return "remote";
        }
        return "local";
    } catch (error) {
        if (scope === getActiveUserScope() && store.openProject(projectId)?.cover === cover) {
            store.updateProject(projectId, { cover: project.cover });
            await flushCanvasStorePersistence();
        }
        throw error;
    }
}
