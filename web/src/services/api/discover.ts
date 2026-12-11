import { compactApiParams, http } from "@/services/api/request";
import type { PublicCanvasShareProject } from "@/services/api/canvas-share";

export type DiscoverCanvasStatus = "draft" | "published" | "unpublished";
export type DiscoverSortKey = "recommend" | "clones" | "likes" | "latest";

export type DiscoverCanvasItem = {
    id: string;
    sourceCanvasId?: string;
    title: string;
    description: string;
    coverResourceId: string;
    coverUrl: string;
    customCover?: boolean;
    category: string;
    tags: string[];
    nodeCount: number;
    assetCount: number;
    totalBytes: number;
    status: DiscoverCanvasStatus;
    sortOrder: number;
    viewCount: number;
    likeCount: number;
    cloneCount: number;
    liked: boolean;
    publishedAt?: string | null;
    createdAt: string;
    updatedAt: string;
};

export type DiscoverCategoryFacet = {
    category: string;
    count: number;
};

export type DiscoverCanvasPage = {
    items: DiscoverCanvasItem[];
    categories: DiscoverCategoryFacet[];
    page: number;
    pageSize: number;
    total: number;
    hasMore: boolean;
};

export type PublicDiscoverCanvasDetail = {
    item: DiscoverCanvasItem;
    project: PublicCanvasShareProject;
};

export type DiscoverCloneStatus = {
    cloneId: string;
    discoverId: string;
    status: "running" | "succeeded" | "failed";
    progress: number;
    stage: string;
    newCanvasId?: string;
    copiedAssetCount: number;
    copiedBytes: number;
    copiedAssetIds?: string[];
    error?: string;
};

export type DiscoverSourceCanvasSummary = {
    id: string;
    userId: string;
    title: string;
    updatedAt: string;
};

export type AdminCreateDiscoverCanvasBody = {
    sourceCanvasId: string;
    title?: string;
    description?: string;
    coverResourceId?: string;
    category?: string;
    tags?: string[];
    sortOrder?: number;
    publishNow?: boolean;
};

export type AdminUpdateDiscoverCanvasBody = {
    title?: string;
    description?: string;
    coverResourceId?: string;
    category?: string;
    tags?: string[];
    sortOrder?: number;
    refreshSnapshot?: boolean;
};

export function listPublicDiscoverCanvases(params: { page?: number; pageSize?: number; category?: string; q?: string; sort?: DiscoverSortKey }, signal?: AbortSignal) {
    return http.get<DiscoverCanvasPage>("/public/discover/canvases", {
        params: compactApiParams({
            page: params.page ?? 1,
            pageSize: params.pageSize ?? 20,
            category: params.category && params.category !== "all" && params.category !== "全部" ? params.category : undefined,
            q: params.q?.trim() || undefined,
            sort: params.sort || undefined,
        }),
        signal,
        session: "public",
    });
}

export function getPublicDiscoverCanvas(id: string, signal?: AbortSignal) {
    return http.get<PublicDiscoverCanvasDetail>(`/public/discover/canvases/${encodeURIComponent(id)}`, {
        signal,
        session: "public",
    });
}

export function toggleDiscoverCanvasLike(id: string) {
    return http.post<{ liked: boolean; likeCount: number }>(`/discover/canvases/${encodeURIComponent(id)}/like`);
}

export function cloneDiscoverCanvas(id: string) {
    return http.post<{ clone: DiscoverCloneStatus }>(`/discover/canvases/${encodeURIComponent(id)}/clone`);
}

export function getDiscoverCloneStatus(cloneId: string, signal?: AbortSignal) {
    return http.get<{ clone: DiscoverCloneStatus }>(`/discover/clones/${encodeURIComponent(cloneId)}`, { signal });
}

export function listAdminDiscoverSourceCanvases(q?: string, limit = 30, signal?: AbortSignal) {
    return http.get<{ items: DiscoverSourceCanvasSummary[] }>("/admin/discover/source-canvases", {
        params: compactApiParams({ q: q?.trim() || undefined, limit }),
        signal,
    });
}

export function listAdminDiscoverCanvases(params: { page?: number; pageSize?: number; status?: DiscoverCanvasStatus | "all"; category?: string; q?: string; sort?: DiscoverSortKey }, signal?: AbortSignal) {
    return http.get<DiscoverCanvasPage>("/admin/discover/canvases", {
        params: compactApiParams({
            page: params.page ?? 1,
            pageSize: params.pageSize ?? 20,
            status: params.status && params.status !== "all" ? params.status : undefined,
            category: params.category && params.category !== "all" ? params.category : undefined,
            q: params.q?.trim() || undefined,
            sort: params.sort || undefined,
        }),
        signal,
    });
}

export function getAdminDiscoverCanvas(id: string, signal?: AbortSignal) {
    return http.get<PublicDiscoverCanvasDetail>(`/admin/discover/canvases/${encodeURIComponent(id)}`, { signal });
}

export function createAdminDiscoverCanvas(body: AdminCreateDiscoverCanvasBody) {
    return http.post<{ item: DiscoverCanvasItem }>("/admin/discover/canvases", body);
}

export function updateAdminDiscoverCanvas(id: string, body: AdminUpdateDiscoverCanvasBody) {
    return http.patch<{ item: DiscoverCanvasItem }>(`/admin/discover/canvases/${encodeURIComponent(id)}`, body);
}

export function publishAdminDiscoverCanvas(id: string) {
    return http.patch<{ item: DiscoverCanvasItem }>(`/admin/discover/canvases/${encodeURIComponent(id)}/publish`);
}

export function unpublishAdminDiscoverCanvas(id: string) {
    return http.patch<{ item: DiscoverCanvasItem }>(`/admin/discover/canvases/${encodeURIComponent(id)}/unpublish`);
}

export function deleteAdminDiscoverCanvas(id: string) {
    return http.delete<{ id: string }>(`/admin/discover/canvases/${encodeURIComponent(id)}`);
}
