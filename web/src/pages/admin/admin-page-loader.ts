import type { ComponentType } from "react";
import { preloadableLazy, type PreloadableComponent } from "@/lib/preloadable-lazy";

// 后台页面按需拆包，首次访问具体页面时才加载对应代码；同组页签支持空闲预取以实现零闪烁切换。

// 后台路由页面都不接收 props。
type AdminPageModule = { default: ComponentType };

const adminRoutePreloaders = new Map<string, () => Promise<unknown>>();

export function lazyAdminPage(factory: () => Promise<AdminPageModule>) {
    return preloadableLazy(factory);
}

export function registerAdminRoutePreloaders(entries: Record<string, PreloadableComponent<object>>) {
    for (const [path, component] of Object.entries(entries)) {
        adminRoutePreloaders.set(path, component.preload);
    }
}

export function preloadAdminPath(path: string): Promise<unknown> {
    const cleanPath = path.split("?")[0] || path;
    const loader = adminRoutePreloaders.get(cleanPath);
    return loader ? loader().catch(() => undefined) : Promise.resolve();
}
