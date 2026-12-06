import type { ComponentType } from "react";
import { preloadableLazy } from "@/lib/preloadable-lazy";

// 后台页面按需拆包，首次访问具体页面时才加载对应代码。

// 后台路由页面都不接收 props。
type AdminPageModule = { default: ComponentType };

export function lazyAdminPage(factory: () => Promise<AdminPageModule>) {
    return preloadableLazy(factory);
}
