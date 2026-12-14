import { lazy, Suspense, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { useLocation } from "react-router";
import { ConfigProvider } from "antd";

import { AppWorkspaceShell } from "@/components/layout/app-top-nav";
import { useAgentPanelDock } from "@/components/canvas/use-agent-panel-dock";
import { useAgentLauncherPosition } from "@/components/canvas/use-agent-launcher-position";
import { cn } from "@/lib/utils";
import { isSpatialWorkbenchPath, workspacePagePath } from "@/lib/workspace-routes";
import { getWorkspaceAntThemeConfig } from "@/lib/app-theme";
import { workspaceAgentPage } from "@/lib/agent-page-context";
import { useGlobalAgentStore } from "@/stores/use-global-agent-store";
import { useUserStore } from "@/stores/use-user-store";
import { YoruWidget } from "@/components/layout/yoru-widget";
import { modeFromPath, useWorkspaceModeStore } from "@/stores/use-workspace-mode-store";
import { TeamInvitationCenter } from "@/components/layout/team-invitation-center";
import { TeamSpaceDirectoryHost } from "@/components/layout/team-space-directory";
import { AgentPageActivity } from "@/components/layout/agent-page-activity";
import { getFeatureAvailability } from "@/services/api/auth";
import "@/styles/workspace-product.css";
import "@/styles/workspace-menus.css";
import "@/styles/ecommerce-control-shapes.css";

const workspaceTheme = getWorkspaceAntThemeConfig();
// 平台唯一的 Agent 面板按需加载，不拖慢首屏；画布编辑器只发布画布上下文，不再自己渲染面板。
const GlobalAgentPanel = lazy(() => import("@/components/canvas/canvas-cloud-agent-panel").then((module) => ({ default: module.CanvasCloudAgentPanel })));
const LoginDialogHost = lazy(() => import("@/pages/auth/login-dialog").then((module) => ({ default: module.LoginDialogHost })));

function CanvasAgentLoadingLauncher() {
    const openAgent = useGlobalAgentStore((state) => state.openAgent);
    const { position, handlers } = useAgentLauncherPosition(openAgent, 58, 78, true, 0, 80);
    return (
        <div className="canvas-agent-orb-launcher" style={position} data-canvas-no-zoom data-agent-loading-launcher>
            <button type="button" className="canvas-agent-orb-launcher__trigger" aria-label="画布助手加载中，点击后自动打开" aria-busy="true" title="画布助手加载中，点击后自动打开" {...handlers}>
                <span className="yoru-orb" aria-hidden="true">
                    <span className="yoru-orb-ring" />
                    <span className="yoru-orb-core" />
                    <span className="yoru-orb-glint" />
                </span>
                <span className="canvas-agent-orb-launcher__label">正在加载助手</span>
            </button>
        </div>
    );
}

export default function UserLayout({ children }: { children: ReactNode }) {
    const { pathname, search, state: routeState } = useLocation();
    const adminWorkspace = pathname === "/admin" || pathname.startsWith("/admin/");
    const teamWorkspace = pathname.startsWith("/teams/");
    const spatialWorkbench = isSpatialWorkbenchPath(pathname);
    const canvasEditor = /^\/(?:shop\/)?canvas\/[^/]+(?:\/|$)/.test(workspacePagePath(pathname));
    const storedMode = useWorkspaceModeStore((state) => state.mode);
    const ecommerceMode = !adminWorkspace && (modeFromPath(pathname) || storedMode) === "ecommerce";
    const productWorkspace = !adminWorkspace && !canvasEditor;
    const userId = useUserStore((state) => state.user?.id);
    const admin = useUserStore((state) => state.user?.role === "admin");
    const features = useUserStore((state) => state.features);
    const referralAvailable = useUserStore((state) => state.referralAvailable);
    const pageActivity = useGlobalAgentStore((state) => state.pageActivity);
    useEffect(() => {
        if (pageActivity?.status !== "running" || pageActivity.kind !== "navigation" || !pageActivity.target) return;
        if (`${pathname}${search}` === pageActivity.target) useGlobalAgentStore.getState().finishPageActivity(pageActivity.id, "success");
    }, [pageActivity, pathname, search]);
    useLayoutEffect(() => {
        const binding = userId && workspaceAgentPage(pathname, { admin, features, referralAvailable });
        if (!binding) return;
        useGlobalAgentStore.getState().setPage(binding);
        return () => {
            const current = useGlobalAgentStore.getState().page?.context;
            if (current?.kind === "workspace" && current.pageId === binding.context.pageId) useGlobalAgentStore.getState().setPage(null);
        };
    }, [pathname, userId, admin, features, referralAvailable]);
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
        return () => {
            document.body.classList.remove("app-user-overlays");
            document.body.classList.remove("app-spatial-overlays");
            document.body.classList.remove("app-product-overlays");
        };
    }, [adminWorkspace, spatialWorkbench, productWorkspace]);

    // 后台和隐藏助手的电商页不提前下载面板。已打开的助手继续保留，画布编辑器或明确请求时立即挂载。
    const agentRequested = useGlobalAgentStore((state) => state.open || Boolean(state.prefillRequest));
    const [agentMountAllowed, setAgentMountAllowed] = useState(false);
    const agentMountNow = canvasEditor || agentRequested;
    useEffect(() => {
        if (!userId || agentMountAllowed) return;
        if (agentMountNow) {
            setAgentMountAllowed(true);
            return;
        }
        if (adminWorkspace || ecommerceMode) return;
        if (typeof window.requestIdleCallback === "function") {
            const handle = window.requestIdleCallback(() => setAgentMountAllowed(true), { timeout: 4000 });
            return () => window.cancelIdleCallback(handle);
        }
        const timer = window.setTimeout(() => setAgentMountAllowed(true), 1500);
        return () => window.clearTimeout(timer);
    }, [userId, agentMountAllowed, agentMountNow, adminWorkspace, ecommerceMode]);
    // 所有登录页面共用同一个面板实例：跨路由不卸载，对话、运行和事件流都不中断。
    const globalAgent =
        userId && !teamWorkspace && (agentMountAllowed || agentMountNow) ? (
            <Suspense fallback={canvasEditor ? <CanvasAgentLoadingLauncher /> : null}>
                <GlobalAgentPanel key={userId} />
            </Suspense>
        ) : null;

    return (
        <ConfigProvider
            theme={productWorkspace ? workspaceTheme : undefined}
            select={productWorkspace ? { classNames: { popup: { root: "workspace-quiet-popup" } } } : undefined}
            dropdown={productWorkspace ? { classNames: { root: "workspace-quiet-popup" } } : undefined}
            popover={productWorkspace ? { classNames: { root: "workspace-quiet-popup" } } : undefined}
        >
            {adminWorkspace ? (
                children
            ) : (
                <div
                    className={cn("app-user-workspace h-dvh overflow-hidden text-foreground", spatialWorkbench && "app-spatial-workspace", productWorkspace && "app-product-workspace")}
                    style={agentDocked ? { paddingRight: agentDock.width } : undefined}
                    data-agent-docked={agentDocked || undefined}
                >
                    <AppWorkspaceShell>{children}</AppWorkspaceShell>
                </div>
            )}
            {!ecommerceMode ? <YoruWidget /> : null}
            {!userId ? (
                <Suspense fallback={null}>
                    <LoginDialogHost />
                </Suspense>
            ) : null}
            {/* 普通画布可从电商工作台或分享链接进入，不能让上次的工作台模式隐藏画布助手。 */}
            <div hidden={ecommerceMode && !canvasEditor}>{globalAgent}</div>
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
