import { lazy, Suspense, useEffect, useLayoutEffect, useRef, type ReactNode } from "react";
import { useLocation } from "react-router";
import { ConfigProvider } from "antd";

import { AppWorkspaceShell } from "@/components/layout/app-top-nav";
import { useAgentPanelDock } from "@/components/canvas/use-agent-panel-dock";
import { cn } from "@/lib/utils";
import { isSpatialWorkbenchPath, workspacePagePath } from "@/lib/workspace-routes";
import { getWorkspaceAntThemeConfig } from "@/lib/app-theme";
import { workspaceAgentPage } from "@/lib/agent-page-context";
import { useGlobalAgentStore } from "@/stores/use-global-agent-store";
import { useUserStore } from "@/stores/use-user-store";
import { AgentPageActivity } from "@/components/layout/agent-page-activity";
import { getFeatureAvailability } from "@/services/api/auth";
import { deployModuleEnabled } from "@/lib/deploy-modules";
import { loadTeamInvitationCenter, loadTeamSpaceDirectory } from "@/lib/space-domain";
import "@/styles/workspace-product.css";
import "@/styles/workspace-menus.css";

// 团队域的宿主组件按档位装载：核心侧的入口在 @/lib/space-domain（那里才有档位常量，
// 动态 import 必须待在带档位常量的文件里，摇树才删得掉）。团队域没装载时入口随域一起消失。
const TeamSpaceDirectoryHost = lazy(() => loadTeamSpaceDirectory().then((module) => ({ default: module.TeamSpaceDirectoryHost })));
const TeamInvitationCenter = lazy(() => loadTeamInvitationCenter().then((module) => ({ default: module.TeamInvitationCenter })));

const workspaceTheme = getWorkspaceAntThemeConfig();
// 平台唯一的 Agent 面板按需加载，不拖慢首屏；画布编辑器只发布画布上下文，不再自己渲染面板。
const GlobalAgentPanel = lazy(() => import("@/components/canvas/canvas-cloud-agent-panel").then((module) => ({ default: module.CanvasCloudAgentPanel })));

export default function UserLayout({ children }: { children: ReactNode }) {
    const { pathname, search, state: routeState } = useLocation();
    const adminWorkspace = pathname === "/admin" || pathname.startsWith("/admin/");
    const teamWorkspace = pathname.startsWith("/teams/");
    const spatialWorkbench = isSpatialWorkbenchPath(pathname);
    const canvasEditor = /^\/canvas\/[^/]+(?:\/|$)/.test(workspacePagePath(pathname));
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
        if (!userId) return;
        let active = true;
        const refresh = async () => {
            if (document.visibilityState !== "visible") return;
            try {
                const { features, widgets } = await getFeatureAvailability();
                if (active && useUserStore.getState().user?.id === userId) useUserStore.getState().setFeatures(features, widgets);
            } catch (error) {
                if (active) console.warn("工作台功能开放状态刷新失败", error);
            }
        };
        // 挂载时也刷一次：只在 visibilitychange 上刷的话，**页面刷新 / 新开标签页**
        // 会继续用 localforage 里的旧值（实测：关掉「任务中心」后刷新页面，任务入口仍在）。
        // 管理台工作区不能跳过：会话恢复的 payload 只有 features 没有 widgets，
        // agent-launcher 挂件（角落的 Agent 入口）在管理台也渲染，跳过的话新开标签页先按默认值显示。
        void refresh();
        document.addEventListener("visibilitychange", refresh);
        return () => {
            active = false;
            document.removeEventListener("visibilitychange", refresh);
        };
    }, [userId]);
    // Agent 停靠在画布右侧时，工作区让出同样的宽度，画布、顶栏和角落控件都不被遮挡。
    const agentDock = useAgentPanelDock();
    const agentDocked = Boolean(userId) && canvasEditor && agentDock.active;
    const creationWorkspace = pathname === "/" || pathname === "/create";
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

    // 所有登录页面共用同一个面板实例：跨路由不卸载，对话、运行和事件流都不中断。
    const globalAgent =
        userId && !teamWorkspace ? (
            <Suspense fallback={null}>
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
            {globalAgent}
            {userId ? <AgentPageActivity /> : null}
            {!adminWorkspace && userId && teamsEnabled && deployModuleEnabled("teams") ? (
                <Suspense fallback={null}>
                    <TeamSpaceDirectoryHost key={`directory:${userId}`} userId={userId} />
                    <TeamInvitationCenter key={userId} />
                </Suspense>
            ) : null}
        </ConfigProvider>
    );
}
