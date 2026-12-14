export type ShopCanvasProject = { id: string; name: string; updatedAt: string; unified?: boolean; coverKey?: string; pendingVideoIds?: string[] };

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

export function removeShopCanvasProjectCards(scope: string, ids: string[]) {
    if (typeof window === "undefined" || !window.localStorage?.getItem(key(scope))) return;
    const projects = readShopCanvasProjects(scope);
    const remaining = projects.filter((project) => !ids.includes(project.id));
    if (remaining.length !== projects.length) saveShopCanvasProjects(scope, remaining);
}
