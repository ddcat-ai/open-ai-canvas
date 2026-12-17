import { lazy, Suspense, useEffect, useLayoutEffect, useMemo, useRef, type ReactNode } from "react";
import { useLocation } from "react-router";
import { ConfigProvider } from "antd";
import { merge } from "@rc-component/util";

import { AppWorkspaceShell } from "@/components/layout/app-top-nav";
import { useAgentPanelDock } from "@/components/canvas/use-agent-panel-dock";
import { cn } from "@/lib/utils";
import { isCloudCanvasEditor, isLocalShopCanvasEditor, isSpatialWorkbenchPath } from "@/lib/workspace-routes";
import { getAntThemeConfig, getWorkspaceAntThemeConfig } from "@/lib/app-theme";
import { useEffectiveSkin } from "@/stores/use-appearance-preferences-store";
import { useThemeStore } from "@/stores/use-theme-store";
import { workspaceAgentPage } from "@/lib/agent-page-context";
import { useGlobalAgentStore } from "@/stores/use-global-agent-store";
import { useUserStore } from "@/stores/use-user-store";
import { TeamInvitationCenter } from "@/components/layout/team-invitation-center";
import { TeamSpaceDirectoryHost } from "@/components/layout/team-space-directory";
import { AgentPageActivity } from "@/components/layout/agent-page-activity";
import { getFeatureAvailability } from "@/services/api/auth";
import "@/styles/workspace-product.css";
import "@/styles/workspace-menus.css";
import "@/styles/commerce-studio-shell.css";
import "@/styles/ecommerce-control-shapes.css";

const ShopAgentHost = lazy(() => import("@/pages/shop/shop-agent-host").then((module) => ({ default: module.ShopAgentHost })));
const workspaceTheme = getWorkspaceAntThemeConfig();
// AntD 在 theme 从 undefined 切换为对象时会插入一层 Provider，导致工作台和全局助手一起重挂载。
const inheritedTheme = {};
// 平台唯一的 Agent 面板按需加载，不拖慢首屏；画布编辑器只发布画布上下文，不再自己渲染面板。
const GlobalAgentPanel = lazy(() => import("@/components/canvas/canvas-cloud-agent-panel").then((module) => ({ default: module.CanvasCloudAgentPanel })));

export default function UserLayout({ children }: { children: ReactNode }) {
    const { pathname, search, state: routeState } = useLocation();
    const adminWorkspace = pathname === "/admin" || pathname.startsWith("/admin/");
    const teamWorkspace = pathname.startsWith("/teams/");
    const spatialWorkbench = isSpatialWorkbenchPath(pathname);
    const canvasEditor = isCloudCanvasEditor(pathname) || isLocalShopCanvasEditor(pathname);
    const shopWorkspace = pathname === "/shop" || pathname.startsWith("/shop/");
    const productWorkspace = !adminWorkspace && !canvasEditor;
    const fromCanvasEditor = productWorkspace && Boolean(routeState?.fromCanvasEditor);
    const workspaceDark = useThemeStore((state) => state.theme === "dark");
    const skin = useEffectiveSkin();
    const productTheme = useMemo(() => {
        if (!fromCanvasEditor) return workspaceTheme;
        // 画布在卸载时才释放全局主题。首轮直接使用工作台配色，避免整页控件先按画布配色初始化。
        const base = getAntThemeConfig(workspaceDark, skin);
        return { ...merge(base, workspaceTheme), inherit: false, cssVar: {} };
    }, [fromCanvasEditor, workspaceDark, skin]);
    const userId = useUserStore((state) => state.user?.id);
    const admin = useUserStore((state) => state.user?.role === "admin");
    const features = useUserStore((state) => state.features);
    const pageActivity = useGlobalAgentStore((state) => state.pageActivity);
    useEffect(() => {
        if (pageActivity?.status !== "running" || pageActivity.kind !== "navigation" || !pageActivity.target) return;
        if (`${pathname}${search}` === pageActivity.target) useGlobalAgentStore.getState().finishPageActivity(pageActivity.id, "success");
    }, [pageActivity, pathname, search]);
    useLayoutEffect(() => {
        const binding = userId && workspaceAgentPage(pathname, { admin, features });
        if (!binding) return;
        useGlobalAgentStore.getState().setPage(binding);
        return () => {
            const current = useGlobalAgentStore.getState().page?.context;
            if (current?.kind === "workspace" && current.pageId === binding.context.pageId) useGlobalAgentStore.getState().setPage(null);
        };
    }, [pathname, userId, admin, features]);
    const teamsEnabled = useUserStore((state) => state.features.teamsEnabled);
    useEffect(() => {
        if (!userId || adminWorkspace) return;
        let active = true;
        const refresh = async () => {
            if (document.visibilityState !== "visible") return;
            try {
                const { features } = await getFeatureAvailability();
                if (active && useUserStore.getState().user?.id === userId) useUserStore.getState().setFeatures(features);
            } catch (error) {
                if (active) console.warn("工作台功能开放状态刷新失败", error);
            }
        };
        document.addEventListener("visibilitychange", refresh);
        return () => {
            active = false;
            document.removeEventListener("visibilitychange", refresh);
        };
    }, [userId, adminWorkspace]);
    // Agent 停靠在画布右侧时，工作区让出同样的宽度，画布、顶栏和角落控件都不被遮挡。
    const agentDock = useAgentPanelDock();
    const agentDocked = Boolean(userId) && canvasEditor && agentDock.active;
    const creationWorkspace = pathname === "/" || pathname === "/create" || pathname === "/shop/canvas";
    const wasCanvasEditorRef = useRef(canvasEditor);
    useLayoutEffect(() => {
        if (teamWorkspace) useGlobalAgentStore.getState().reset();
    }, [teamWorkspace]);
    // 从画布编辑器回到创作首页时收起 Agent：画布里停靠在右侧的面板到首页会变成浮窗，挡住首页。
    // 只收起面板，对话和运行照常继续；在绘制前收起，首页不会先闪出浮窗。
    useLayoutEffect(() => {
        const leftCanvasEditor = wasCanvasEditorRef.current && !canvasEditor;
        wasCanvasEditorRef.current = canvasEditor;
        if (leftCanvasEditor && creationWorkspace && !routeState?.agentNavigation) useGlobalAgentStore.getState().closeAgent();
    }, [canvasEditor, creationWorkspace, routeState]);

    useLayoutEffect(() => {
        // Ant Design 浮层挂载在 body，必须用路由级标记隔离用户工作台与画布编辑器、运营后台。
        document.body.classList.toggle("app-user-overlays", !adminWorkspace);
        document.body.classList.toggle("app-spatial-overlays", spatialWorkbench);
        document.body.classList.toggle("app-product-overlays", productWorkspace);
        document.body.classList.toggle("app-commerce-studio-overlays", productWorkspace);
    }, [adminWorkspace, spatialWorkbench, productWorkspace]);

    useLayoutEffect(() => {
        return () => {
            document.body.classList.remove("app-user-overlays", "app-spatial-overlays", "app-product-overlays", "app-commerce-studio-overlays");
        };
    }, []);

    // 所有登录页面共用同一个面板实例：跨路由不卸载，对话、运行和事件流都不中断。
    const globalAgent =
        userId && !teamWorkspace ? (
            <div hidden={shopWorkspace && !canvasEditor}>
                <Suspense fallback={null}>
                    <GlobalAgentPanel key={userId} />
                </Suspense>
            </div>
        ) : null;

    return (
        <ConfigProvider
            theme={adminWorkspace ? undefined : productWorkspace ? productTheme : inheritedTheme}
            select={productWorkspace ? { classNames: { popup: { root: "workspace-quiet-popup" } } } : undefined}
            dropdown={productWorkspace ? { classNames: { root: "workspace-quiet-popup" } } : undefined}
            popover={productWorkspace ? { classNames: { root: "workspace-quiet-popup" } } : undefined}
        >
            {adminWorkspace ? (
                children
            ) : (
                <div
                    className={cn("app-user-workspace h-dvh overflow-hidden text-foreground", spatialWorkbench && "app-spatial-workspace", productWorkspace && "app-product-workspace app-commerce-studio")}
                    style={agentDocked ? { paddingRight: agentDock.width } : undefined}
                    data-agent-docked={agentDocked || undefined}
                >
                    <AppWorkspaceShell>{children}</AppWorkspaceShell>
                </div>
            )}
            {globalAgent}
            {shopWorkspace && !canvasEditor && userId && features.ecommerceEnabled ? (
                <Suspense fallback={null}>
                    <ShopAgentHost key={userId} active />
                </Suspense>
            ) : null}
            {userId ? <AgentPageActivity /> : null}
            {!adminWorkspace && userId && teamsEnabled ? (
                <>
                    <TeamSpaceDirectoryHost key={`directory:${userId}`} userId={userId} />
                    <TeamInvitationCenter key={userId} />
                </>
            ) : null}
        </ConfigProvider>
    );
}
