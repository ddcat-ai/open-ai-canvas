export type ShopCanvasProject = {
    id: string;
    name: string;
    updatedAt: string;
    unified?: boolean;
    coverKey?: string;
    pendingVideoIds?: string[];
    pendingImages?: { id: string; taskId?: string }[];
};

const key = (userId: string) => `shop-canvas-projects:${userId}`;

export function readShopCanvasProjects(userId: string): ShopCanvasProject[] {
    try {
        const saved = window.localStorage.getItem(key(userId));
        if (!saved) {
            const legacyLayers = window.localStorage.getItem(`ecommerce-canvas:shop-canvas:${userId}`);
            if (legacyLayers) {
                const legacyProject: ShopCanvasProject = { id: crypto.randomUUID(), name: window.localStorage.getItem(`shop-canvas-title:${userId}`) || "未命名画布", updatedAt: new Date().toISOString() };
                window.localStorage.setItem(`ecommerce-canvas:shop-canvas:${userId}:${legacyProject.id}`, legacyLayers);
                saveShopCanvasProjects(userId, [legacyProject]);
                return [legacyProject];
            }
        }
        const value: unknown = JSON.parse(saved || "[]");
        return Array.isArray(value) ? value.filter((item): item is ShopCanvasProject => Boolean(item && typeof item.id === "string" && typeof item.name === "string" && typeof item.updatedAt === "string")) : [];
    } catch {
        return [];
    }
}

export function saveShopCanvasProjects(userId: string, projects: ShopCanvasProject[]) {
    window.localStorage.setItem(key(userId), JSON.stringify(projects));
}

export async function addShopCanvasProject(userId: string, project: ShopCanvasProject) {
    const insert = () => {
        const current = readShopCanvasProjects(userId);
        if (!current.some((item) => item.id === project.id)) saveShopCanvasProjects(userId, [project, ...current]);
    };
    if (window.navigator.locks?.request) await window.navigator.locks.request(key(userId), insert);
    else insert();
}

export function watchShopCanvasProjects(userId: string, refresh: (projects: ShopCanvasProject[]) => void) {
    const changed = (event: StorageEvent) => {
        if (event.key === key(userId) || event.key === null) refresh(readShopCanvasProjects(userId));
    };
    window.addEventListener("storage", changed);
    return () => window.removeEventListener("storage", changed);
}

export function removeShopCanvasProjectCards(scope: string, ids: string[]) {
    if (typeof window === "undefined" || !window.localStorage?.getItem(key(scope))) return;
    const projects = readShopCanvasProjects(scope);
    const remaining = projects.filter((project) => !ids.includes(project.id));
    if (remaining.length !== projects.length) saveShopCanvasProjects(scope, remaining);
}
