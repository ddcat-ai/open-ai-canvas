import { preloadableLazy, type PreloadableComponent } from "@/lib/preloadable-lazy";

/** 电商模式各页面的代码入口。单独成一个小模块：侧栏悬停预下载时只引入这里，不把页面本身打进外壳。 */
export const SHOP_PAGE_LOADERS = {
    home: () => import("./shop-home"),
    canvas: () => import("./shop-canvas-home"),
    image: () => import("./shop-image"),
    detail: () => import("./shop-detail"),
    video: () => import("./shop-video"),
    clip: () => import("./shop-clip"),
    script: () => import("./shop-script"),
    hot: () => import("./shop-hot"),
    batch: () => import("./shop-batch"),
    works: () => import("./shop-works"),
    covers: () => import("./shop-covers-studio"),
};
export type ShopPageKey = keyof typeof SHOP_PAGE_LOADERS;

/** 预取与渲染共用同一组件实例：预取或打开过的页面直接同步渲染，不再闪出加载提示。 */
export const SHOP_PAGES = Object.fromEntries(Object.entries(SHOP_PAGE_LOADERS).map(([key, load]) => [key, preloadableLazy(load)])) as unknown as Record<ShopPageKey, PreloadableComponent<object>>;

export function shopPageKey(pathname: string): ShopPageKey {
    const key = pathname.split("/")[2] || "home";
    return Object.hasOwn(SHOP_PAGE_LOADERS, key) ? (key as ShopPageKey) : "home";
}
/** 预先下载某个电商页面的代码：导航悬停时调用，点下去就不用再等下载。失败后下次重新拉取。 */
export function preloadShopPage(pathname: string) {
    if (!pathname.startsWith("/shop")) return;
    void SHOP_PAGES[shopPageKey(pathname)].preload().catch(() => undefined);
}
