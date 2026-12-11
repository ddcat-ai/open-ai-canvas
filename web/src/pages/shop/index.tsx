import { Suspense, useLayoutEffect, useState } from "react";
import { Navigate, useLocation } from "react-router";

import { RequireFeature } from "@/components/auth/require-feature";
import { WorkspaceRouteLoader } from "@/components/ui/aceternity/full-screen-loader";
import { useUserStore } from "@/stores/use-user-store";
import "@/components/mode/mode-shell.css";
import "./shop.css";
import { SHOP_PAGE_LOADERS, SHOP_PAGES, shopPageKey, type ShopPageKey } from "./shop-preload";
import { ShopWorkspaceContext } from "./shop-context";

/**
 * 电商模式：/shop 下各页面按第二段地址切换。
 * 路由跳转在 React 过渡里进行：新页面代码没下载完时旧页面会停在原地，看起来像「点了没反应」。
 * 这里把页面切换放到过渡之外——地址一变侧栏高亮立即更新，内容区马上出现加载动画；
 * 其他页面仅在导航悬停或聚焦时预取，避免刷新后同时下载、执行多个大工作台。
 */
export default function ShopPage() {
    const { pathname } = useLocation();
    const scope = useUserStore((state) => state.user?.id);
    const target = shopPageKey(pathname);
    const [active, setActive] = useState<ShopPageKey>(target);
    useLayoutEffect(() => {
        setActive(target);
    }, [target]);
    const Page = SHOP_PAGES[active];
    if (!scope) return null;
    if (!Object.hasOwn(SHOP_PAGE_LOADERS, pathname.split("/")[2] || "home")) return <Navigate to="/shop" replace />;
    const content = (
        <div className="ms-stage-body h-full min-h-0 overflow-hidden">
            <Suspense fallback={<WorkspaceRouteLoader />}>
                <ShopWorkspaceContext value={active}>
                    <Page key={`${scope}:${active}`} />
                </ShopWorkspaceContext>
            </Suspense>
        </div>
    );
    if (active === "video" || active === "script") {
        return <RequireFeature feature="ecommerceVideoEnabled"><RequireFeature feature="videoWorkbenchEnabled">{content}</RequireFeature></RequireFeature>;
    }
    return content;
}
