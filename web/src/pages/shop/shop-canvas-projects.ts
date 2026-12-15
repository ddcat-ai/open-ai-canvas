import { localForageStorageForScope } from "@/lib/localforage-storage";
import { shopCanvasGeneratedCoverCandidates } from "./shop-canvas-project-cover";

export { addShopCanvasProject, readShopCanvasProjects, saveShopCanvasProjects, watchShopCanvasProjects, type ShopCanvasProject } from "@/lib/shop-canvas-project-index";

export const SHOP_CANVAS_SNAPSHOT_SAVED = "shop-canvas-snapshot-saved";

export function shopCanvasProjectLayerKey(userId: string, projectId: string) {
    return `ecommerce-canvas:shop-canvas:${userId}:${projectId}`;
}

export function shopCanvasCoverCandidates(value: unknown) {
    return shopCanvasGeneratedCoverCandidates(value).map((cover) => cover.resourceId);
}

export async function readShopCanvasCoverCandidates(scope: string, storageKey: string) {
    const raw = (await localForageStorageForScope(scope).getItem(storageKey)) ?? localStorage.getItem(storageKey);
    return shopCanvasCoverCandidates(raw ? JSON.parse(raw) : []);
}
