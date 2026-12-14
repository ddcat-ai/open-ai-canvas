import { useCanvasStore, flushCanvasStorePersistence } from "@/stores/canvas/use-canvas-store";
import { captureUserSession, assertCurrentUserSession } from "@/lib/user-scope";
import { loadCanvasProjectForEditing, saveRemoteUserDataNow } from "@/services/user-data-sync";
import { localForageStorageForScope } from "@/lib/localforage-storage";
import { readShopCanvasProjects, saveShopCanvasProjects, shopCanvasProjectLayerKey, type ShopCanvasProject } from "./shop-canvas-projects";
import { cloneWorkflowNodes } from "./shop-canvas-workflows";
import { shopCanvasGeneratedCoverCandidates, unifiedCanvasCoverCandidates, type ShopCanvasProjectCover } from "./shop-canvas-project-cover";
import { readLegacyShopLayers, recoverCanvasCoverNodes } from "./shop-canvas-cover-recovery";
import { fillPendingShopVideos } from "./shop-workflow-import";

async function readUnifiedCovers(scope: string, project: ShopCanvasProject) {
    const nodes = useCanvasStore.getState().openProject(project.id)?.nodes ?? [];
    if (!project.pendingVideoIds?.length) return unifiedCanvasCoverCandidates(nodes);
    const layers = await readLegacyShopLayers(scope, project.id, project.pendingVideoIds).catch(() => []);
    return unifiedCanvasCoverCandidates(fillPendingShopVideos(nodes, layers));
}

export async function readCanvasProjectCovers(scope: string, userId: string, project: ShopCanvasProject): Promise<ShopCanvasProjectCover[]> {
    const storage = localForageStorageForScope(scope);
    const key = shopCanvasProjectLayerKey(userId, project.id);
    const [manual, generated] = await Promise.all([
        project.coverKey ? Promise.resolve(storage.getItem(project.coverKey)).catch(() => null) : null,
        project.unified
            ? readUnifiedCovers(scope, project)
            : Promise.resolve(storage.getItem(key))
                  .then(async (raw) => {
                      const nodes: unknown = JSON.parse(raw ?? localStorage.getItem(key) ?? "[]");
                      const recovered = await recoverCanvasCoverNodes(scope, nodes, project.id).catch(() => nodes);
                      return shopCanvasGeneratedCoverCandidates(recovered);
                  })
                  .catch(() => []),
    ]);
    return [...(manual ? [{ kind: "custom" as const, src: manual }] : []), ...generated];
}

export async function duplicateCanvasProject(scope: string, userId: string, source: ShopCanvasProject) {
    const storage = localForageStorageForScope(scope);
    if (source.unified) {
        const session = captureUserSession();
        const original = await loadCanvasProjectForEditing(source.id);
        assertCurrentUserSession(session);
        if (!original) throw new Error("无法读取画布，请重新打开项目后再复制");
        const name = source.name + " 副本";
        const id = useCanvasStore.getState().importProject({ ...structuredClone(original), title: name, chatSessions: [], activeChatId: null });
        await flushCanvasStorePersistence();
        assertCurrentUserSession(session);
        const project = { ...source, name, id, updatedAt: new Date().toISOString(), pendingVideoIds: undefined };
        saveShopCanvasProjects(userId, [project, ...readShopCanvasProjects(userId)]);
        await saveRemoteUserDataNow(id);
        return project;
    }
    const snapshot = await readLegacyShopLayers(scope, source.id);
    const project = { ...source, id: crypto.randomUUID(), name: `${source.name} 副本`, updatedAt: new Date().toISOString() };
    await storage.setItem(shopCanvasProjectLayerKey(userId, project.id), JSON.stringify(cloneWorkflowNodes(snapshot)));
    saveShopCanvasProjects(userId, [project, ...readShopCanvasProjects(userId)]);
    return project;
}

/** Store a bounded thumbnail in IndexedDB; metadata in localStorage never contains image bytes. */
export async function saveCanvasCover(scope: string, file: File) {
    if (!["image/png", "image/jpeg", "image/webp"].includes(file.type)) throw new Error("请选择 PNG、JPG 或 WebP 图片");
    if (file.size > 10 * 1024 * 1024) throw new Error("封面图片不能超过 10 MB");
    const bitmap = await createImageBitmap(file);
    try {
        const canvas = document.createElement("canvas");
        const scale = Math.min(1, 960 / Math.max(bitmap.width, bitmap.height));
        canvas.width = Math.max(1, Math.round(bitmap.width * scale));
        canvas.height = Math.max(1, Math.round(bitmap.height * scale));
        const context = canvas.getContext("2d");
        if (!context) throw new Error("无法读取图片，请换一张图片重试");
        context.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
        const coverKey = `shop-canvas-cover:${crypto.randomUUID()}`;
        await localForageStorageForScope(scope).setItem(coverKey, canvas.toDataURL("image/webp", 0.86));
        return coverKey;
    } finally {
        bitmap.close();
    }
}
