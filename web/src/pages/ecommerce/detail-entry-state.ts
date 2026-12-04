import { createClientUUID } from "@/lib/client-id";
import { scopedStorageKey } from "@/lib/user-scope";
import { emptyEcommerceDraft, normalizeEcommerceReferenceGroups, projectDraft, type EcommerceDraft, type EcommerceProject } from "@/services/api/ecommerce";
import localforage from "localforage";

export type DetailCreationMode = "free" | "reference";

export function detailProductDraft(source: EcommerceDraft): EcommerceDraft {
    const draft = emptyEcommerceDraft();
    for (const key of ["productName", "category", "brand", "description", "claims", "materials", "colors", "specifications", "packaging", "dimensions", "audience", "scene", "pricePosition", "lockedDetails", "platform", "region", "language"] as const) {
        draft[key] = source[key] ?? draft[key];
    }
    draft.imageType = "detail";
    draft.count = 9;
    draft.references = normalizeEcommerceReferenceGroups(source)
        .references.filter((ref) => ref.role !== "model")
        .map((ref) => ({ ...ref }));
    draft.skus = (source.skus || []).map((sku) => ({ ...sku, id: createClientUUID() }));
    return draft;
}

export function ecommerceProjectEntryUrl(project: EcommerceProject, focusId?: string): string {
    const params = new URLSearchParams({ project: project.id });
    if (projectDraft(project).typeOptions?.detailCreationMode === "reference") params.set("detailMode", "reference");
    else if (focusId) params.set("focus", focusId);
    return `/ecommerce?${params}`;
}

const seedKey = (scope: string, workspaceId: string) => scopedStorageKey(`ecommerce-detail-product:${workspaceId}`, scope);
export async function startDetailProduct(scope: string, source: EcommerceDraft, mode: DetailCreationMode): Promise<string> {
    const workspaceId = createClientUUID();
    await localforage.setItem(seedKey(scope, workspaceId), detailProductDraft(source));
    return `/ecommerce?${new URLSearchParams({ detailMode: mode, new: workspaceId })}`;
}

export function clearDetailProduct(scope: string, workspaceId: string) {
    return localforage.removeItem(seedKey(scope, workspaceId));
}

export function readDetailProduct(scope: string, workspaceId: string) {
    return localforage.getItem<EcommerceDraft>(seedKey(scope, workspaceId));
}
