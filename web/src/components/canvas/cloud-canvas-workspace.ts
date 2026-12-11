import { createContext, useMemo } from "react";
import { useMatch } from "react-router";

import { workspacePath } from "@/lib/workspace-routes";
import { useUserStore } from "@/stores/use-user-store";

export const SHOP_CLOUD_CANVAS_PATH = "/shop/canvas/cloud";
export const COMMERCE_NODE_CREATION_HINT = "请在电商工作区的云画布中创建一键详情或一键复刻节点";

const creativeWorkspace = { isCommerce: false, commerceNodesEnabled: false, libraryPath: workspacePath("/canvas") };
export const CloudCanvasWorkspaceContext = createContext(creativeWorkspace);

export function useCommerceCanvasAvailable() {
    return useUserStore((state) => state.hydrated && Boolean(state.user?.id) && state.user?.status === "active" && state.features.ecommerceEnabled);
}

// 同一云文档可从两个入口打开；创建权限只由当前路由和登录账号决定，不写入文档或浏览器偏好。
export function useCloudCanvasRoute() {
    const isCommerce = useMatch(`${SHOP_CLOUD_CANVAS_PATH}/:id?`) !== null;
    const available = useCommerceCanvasAvailable();
    return useMemo(() => (isCommerce ? { isCommerce, commerceNodesEnabled: available, libraryPath: SHOP_CLOUD_CANVAS_PATH } : creativeWorkspace), [isCommerce, available]);
}
