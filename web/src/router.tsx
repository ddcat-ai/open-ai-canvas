import { lazy, Suspense, type ReactNode } from "react";
import { createBrowserRouter, Navigate, Outlet, redirectDocument, useLocation, type RouteObject } from "react-router";
import { lazyAdminPage } from "@/pages/admin/admin-page-loader";

import { AuthDialogHost } from "@/components/auth/auth-dialog-host";
import { RequireAuth } from "@/components/auth/require-auth";
import { RequireSkillAdmin } from "@/components/auth/require-skill-admin";
// 功能开关守卫包在页面 Suspense 之外，懒加载会让整个工作区退回全屏加载页；体积很小，直接静态引入。
import { RequireFeature } from "@/components/auth/require-feature";
import { FullScreenLoader, WorkspaceRouteLoader } from "@/components/ui/aceternity/full-screen-loader";
import { StudioOpening } from "@/pages/projects/studio/studio-opening";
import { workspaceRoutePages } from "@/lib/workspace-route-modules";
import { preloadableLazy } from "@/lib/preloadable-lazy";
import { CanvasRefreshShell } from "@/pages/canvas/canvas-refresh-shell";
import { AuthScene } from "@/pages/auth/auth-scene";
import RouteErrorPage from "@/pages/route-error";
import { isGuestWorkspacePath } from "@/lib/guest-workspace";
import { teamIdFromPath } from "@/lib/team-query-keys";
import { isCloudCanvasEditor, isLocalShopCanvasEditor, workspaceTeamId } from "@/lib/workspace-routes";

const AdminPage = preloadableLazy(() => import("@/pages/admin"));
const ShopPage = lazy(() => import("@/pages/shop"));
const ShopCanvasLibraryPage = lazy(() => import("@/pages/shop/shop-canvas-home"));
const ShopProjectEntry = lazy(() => import("@/pages/shop/shop-project-entry"));
const DouyinPage = lazyAdminPage(() => import("@/pages/admin/douyin-page"));
const EcommerceServicesPage = lazyAdminPage(() => import("@/pages/admin/ecommerce-services-page"));
const ShopClipKnowledgePage = lazyAdminPage(() => import("@/pages/admin/shop-clip-knowledge-page"));
const ShopWorkflowsPage = lazyAdminPage(() => import("@/pages/admin/shop-workflows-page"));
const TemplateReviewsPage = lazyAdminPage(() => import("@/pages/admin/template-reviews/template-reviews-page"));
const TemplateWorkPage = preloadableLazy(() => import("@/pages/works/template-work-page"));
const EcommerceManagementPage = lazyAdminPage(() => import("@/pages/admin/ecommerce-management-page"));
const EcommerceFeaturesPage = lazyAdminPage(() => import("@/pages/admin/ecommerce-features-page"));
const GarmentLibraryAdminPage = lazyAdminPage(() => import("@/pages/admin/pose-library/garment-library-page"));
const EcommerceAgentConfigPage = lazyAdminPage(() => import("@/pages/admin/ecommerce-agent-config-page"));
const AnalyticsPage = lazyAdminPage(() => import("@/pages/admin/admin-route-pages").then((module) => ({ default: module.AnalyticsPage })));
const TrafficPage = lazyAdminPage(() => import("@/pages/admin/traffic/traffic-page"));
const AnnouncementsPage = lazyAdminPage(() => import("@/pages/admin/admin-route-pages").then((module) => ({ default: module.AnnouncementsPage })));
const BannerAnnouncementsPage = lazyAdminPage(() => import("@/pages/admin/admin-route-pages").then((module) => ({ default: module.BannerAnnouncementsPage })));
const StorageResourcesPage = lazyAdminPage(() => import("@/pages/admin/admin-route-pages").then((module) => ({ default: module.StorageResourcesPage })));
const CreditOperationsPage = lazyAdminPage(() => import("@/pages/admin/admin-route-pages").then((module) => ({ default: module.CreditOperationsPage })));
const AccessSettingsPage = lazyAdminPage(() => import("@/pages/admin/admin-route-pages").then((module) => ({ default: module.AccessSettingsPage })));
const EmailSettingsPage = lazyAdminPage(() => import("@/pages/admin/admin-route-pages").then((module) => ({ default: module.EmailSettingsPage })));
const FeatureAvailabilityPage = lazyAdminPage(() => import("@/pages/admin/admin-route-pages").then((module) => ({ default: module.FeatureAvailabilityPage })));
const NativeVideoProtocolsPage = lazyAdminPage(() => import("@/pages/admin/admin-route-pages").then((module) => ({ default: module.NativeVideoProtocolsPage })));
const AgentLessonsPage = lazyAdminPage(() => import("@/pages/admin/admin-route-pages").then((module) => ({ default: module.AgentLessonsPage })));
const ChannelsPage = lazyAdminPage(() => import("@/pages/admin/channels/channels-page"));
const RequestProtocolsPage = lazyAdminPage(() => import("@/pages/admin/request-protocols/protocols-page"));
const LogicalModelsPage = lazyAdminPage(() => import("@/pages/admin/logical-models/logical-models-page"));
const AdminPluginsPage = lazyAdminPage(() => import("@/pages/admin/plugins/plugins-page"));
const AdminOfficialAssetsPage = lazyAdminPage(() => import("@/pages/admin/official-assets-page"));
const AdminDiscoverCanvasesPage = lazyAdminPage(() => import("@/pages/admin/discover-canvases-page"));
const AdminOfficialAssetRecommendationsPage = lazyAdminPage(() => import("@/pages/admin/official-asset-recommendations-page"));
const AdminMCPPage = lazyAdminPage(() => import("@/pages/admin/mcp/mcp-page"));
const SkillCurationPage = lazyAdminPage(() => import("@/pages/admin/skill-curation-page"));
const AdminSkillsPage = lazyAdminPage(() => import("@/pages/admin/skills/skills-page"));
const AdminSkillWorkbenchPage = lazyAdminPage(() => import("@/pages/admin/skills/admin-skill-workbench-page"));
const AdminPaymentsPage = lazyAdminPage(() => import("@/pages/admin/payments/payments-page"));
const LogsPage = lazyAdminPage(() => import("@/pages/admin/logs/logs-page"));
const LoginLogsPage = lazyAdminPage(() => import("@/pages/admin/login-logs/login-logs-page"));
const EmailLogsPage = lazyAdminPage(() => import("@/pages/admin/email-logs/email-logs-page"));
const RedemptionCodesPage = lazyAdminPage(() => import("@/pages/admin/redemption-codes/redemption-codes-page"));
const RuntimePolicySettingsPage = lazyAdminPage(() => import("@/pages/admin/settings/runtime-policy-settings-page"));
const AppearanceSettingsPage = lazyAdminPage(() => import("@/pages/admin/settings/appearance-settings-page"));
const SmsSettingsPage = lazyAdminPage(() => import("@/pages/admin/settings/sms-settings-page"));
const DrawingEngineSettingsPage = lazyAdminPage(() => import("@/pages/admin/settings/drawing-engine-settings-page"));
const StorageSettingsPage = lazyAdminPage(() => import("@/pages/admin/settings/storage-settings-page"));
const DatabaseBackupSettingsPage = lazyAdminPage(() => import("@/pages/admin/settings/database-backup-settings-page"));
const ArkPrivateAssetsSettingsPage = lazyAdminPage(() => import("@/pages/admin/settings/ark-private-assets-settings-page"));
const ResponseInterceptionSettingsPage = lazyAdminPage(() => import("@/pages/admin/settings/response-interception-settings-page"));
const ThirdPartySettingsPage = lazyAdminPage(() => import("@/pages/admin/settings/libtv-settings-page"));
const WorkbenchToolsPage = lazyAdminPage(() => import("@/pages/admin/workbench-tools/workbench-tools-page"));
const PoseLibraryAdminPage = lazyAdminPage(() => import("@/pages/admin/pose-library/pose-library-page"));
const SystemUpdatePage = lazyAdminPage(() => import("@/pages/admin/settings/system-update-page"));
const SystemPerformancePage = lazyAdminPage(() => import("@/pages/admin/settings/system-performance-page"));
const StoryboardPromptsPage = lazyAdminPage(() => import("@/pages/admin/storyboard-prompts/storyboard-prompts-page"));
const AdminFeedbacksPage = lazyAdminPage(() => import("@/pages/admin/feedbacks/feedbacks-page"));
const UsersPage = lazyAdminPage(() => import("@/pages/admin/users/users-page"));
const UserGroupsPage = lazyAdminPage(() => import("@/pages/admin/user-groups/user-groups-page"));
const AssetsPage = workspaceRoutePages.assets;
const LoginPage = preloadableLazy(() => import("@/pages/auth/login"));
const RegisterPage = preloadableLazy(() => import("@/pages/auth/register"));
const ForgotPasswordPage = preloadableLazy(() => import("@/pages/auth/forgot-password"));
const CanvasPage = workspaceRoutePages.canvas;
const CanvasProjectPage = workspaceRoutePages.canvasProject;
const SharedCanvasPage = preloadableLazy(() => import("@/pages/canvas/shared"));
const ArkPortraitResultPage = preloadableLazy(() => import("@/pages/ark-portrait-result"));
const CreatePage = workspaceRoutePages.create;
const EcommercePage = workspaceRoutePages.ecommerce;
const ImageWorkbenchPage = workspaceRoutePages.imageWorkbench;
const VideoWorkbenchPage = workspaceRoutePages.videoWorkbench;
const NotFound = preloadableLazy(() => import("@/pages/not-found"));
const SkillsPage = workspaceRoutePages.skills;
const SkillWorkbenchPage = workspaceRoutePages.skillWorkbench;
const PluginsPage = workspaceRoutePages.plugins;
const EagleLibraryPage = workspaceRoutePages.eagleLibrary;
const TasksPage = workspaceRoutePages.tasks;
const ProjectsPage = workspaceRoutePages.projects;
const ProjectDetailPage = workspaceRoutePages.projectDetail;
const ProjectCreatePage = workspaceRoutePages.projectCreate;
const SettingsPage = workspaceRoutePages.settings;
const SubscriptionsAdminPage = lazyAdminPage(() => import("@/pages/admin/subscriptions/subscriptions-page"));
const AdminInvitesPage = lazyAdminPage(() => import("@/pages/admin/invites/invites-page"));
const AdminWithdrawalsPage = lazyAdminPage(() => import("@/pages/admin/withdrawals/withdrawals-page"));
const InviteSettingsPage = lazyAdminPage(() => import("@/pages/admin/settings/invite-settings-page"));
const InvitePage = lazy(() => import("@/pages/invite"));
const CreditsMarketPage = lazy(() => import("@/pages/credits-market-page").then((module) => ({ default: module.CreditsMarketPage })));
const AgreementPage = lazy(() => import("@/pages/agreement"));
const TestVoiceRecording = lazy(() => import("@/pages/test-voice-recording"));
const VideoReplicationAdminPage = lazyAdminPage(() => import("@/pages/admin/video-replication-page"));
const UserLayout = preloadableLazy(() => import("@/layouts/user-layout"));
const TeamsPage = preloadableLazy(() => import("@/pages/teams"));
const TeamWorkspacePage = preloadableLazy<object>(() => import("@/pages/teams").then((module) => ({ default: module.TeamWorkspacePage })));
const TeamMembersPage = preloadableLazy<object>(() => import("@/pages/teams/members").then((module) => ({ default: module.TeamMembersPane })));
const TeamWalletPage = preloadableLazy<object>(() => import("@/pages/teams/wallet").then((module) => ({ default: module.TeamWalletPane })));

function deferred(element: ReactNode, fallback: ReactNode = <WorkspaceRouteLoader />) {
    return <Suspense fallback={fallback}>{element}</Suspense>;
}

function fullScreenDeferred(element: ReactNode) {
    return <Suspense fallback={<FullScreenLoader label="正在打开创作空间" detail="准备当前页面" />}>{element}</Suspense>;
}

function AuthenticatedWorkspaceLayout() {
    const { pathname } = useLocation();
    const isCanvasProjectRoute = isCloudCanvasEditor(pathname) || isLocalShopCanvasEditor(pathname);
    const fallback = isCanvasProjectRoute ? <CanvasRefreshShell /> : <FullScreenLoader label="正在打开创作空间" detail="准备当前页面" />;
    return (
        <RequireAuth allowAnonymous={isGuestWorkspacePath(pathname)}>
            <Suspense fallback={fallback}>
                <UserLayout>
                    <Outlet />
                </UserLayout>
            </Suspense>
        </RequireAuth>
    );
}

function RootLayout() {
    return (
        <>
            <Outlet />
            <AuthDialogHost />
        </>
    );
}

/**
 * DEV 专用实验室路由。
 *
 * lazy(() => import(...)) 写在函数体内，而不是模块顶层常量：
 * 生产构建时 import.meta.env.DEV 被替换为 false，本函数随之不可达，
 * 摇树会连同其中的动态 import 一起删除，实验室代码不进入生产依赖图。
 * 若把 lazy 提到模块顶层，动态 import 会被静态分析成真实 chunk 并打进 dist。
 */
function devRoutes() {
    const FolderPreviewLab = lazy(() => import("@/pages/dev/folder-preview-lab"));
    const PrevisReproLab = lazy(() => import("@/pages/dev/previs-repro-lab"));
    const TestVoiceRecording = lazy(() => import("@/pages/test-voice-recording"));
    return [
        { path: "/dev/folders", element: fullScreenDeferred(<FolderPreviewLab />), errorElement: <RouteErrorPage /> },
        { path: "/dev/previs-repro", element: fullScreenDeferred(<PrevisReproLab />), errorElement: <RouteErrorPage /> },
        { path: "/test-voice-recording", element: <RequireAuth>{fullScreenDeferred(<TestVoiceRecording />)}</RequireAuth>, errorElement: <RouteErrorPage /> },
    ];
}

const routes: RouteObject[] = [
    {
        element: <AuthScene />,
        errorElement: <RouteErrorPage />,
        children: [
            { path: "/login", element: fullScreenDeferred(<LoginPage />) },
            { path: "/register", element: fullScreenDeferred(<RegisterPage />) },
            { path: "/forgot-password", element: fullScreenDeferred(<ForgotPasswordPage />) },
        ],
    },
    { path: "/works/:id", element: fullScreenDeferred(<TemplateWorkPage />), errorElement: <RouteErrorPage /> },
    { path: "/share/canvas/:token", element: fullScreenDeferred(<SharedCanvasPage />), errorElement: <RouteErrorPage /> },
    // 站点协议可被登录页、钱包和页脚直接打开，不要求登录。
    { path: "/agreement/:kind", element: fullScreenDeferred(<AgreementPage />), errorElement: <RouteErrorPage /> },
    // H5 真人认证回跳页：多在未登录的手机上打开，不进入工作区登录守卫。
    { path: "/ark-portrait/result", element: fullScreenDeferred(<ArkPortraitResultPage />), errorElement: <RouteErrorPage /> },
    ...(import.meta.env.DEV ? devRoutes() : []),
    {
        element: <AuthenticatedWorkspaceLayout />,
        errorElement: <RouteErrorPage />,
        children: [
            { path: "/", element: deferred(<CreatePage />) },
            { path: "/create", element: deferred(<CreatePage />) },
            {
                path: "/shop",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="ecommerceEnabled">
                            <Outlet />
                        </RequireFeature>
                    </RequireAuth>
                ),
                children: [
                    { index: true, element: deferred(<ShopPage />) },
                    { path: "canvas", element: deferred(<ShopCanvasLibraryPage />) },
                    { path: "canvas/cloud", element: deferred(<CanvasPage />) },
                    { path: "canvas/cloud/:id", element: deferred(<CanvasProjectPage />, <CanvasRefreshShell />) },
                    {
                        path: "canvas/:id",
                        element: deferred(
                            <ShopProjectEntry>
                                <CanvasProjectPage />
                            </ShopProjectEntry>,
                            <CanvasRefreshShell />,
                        ),
                    },
                    { path: "*", element: deferred(<ShopPage />) },
                ],
            },
            { path: "/ecommerce", element: <RequireAuth>{deferred(<EcommercePage />)}</RequireAuth> },
            {
                path: "/toolbox/image",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="imageWorkbenchEnabled">{deferred(<ImageWorkbenchPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/toolbox/video",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="videoWorkbenchEnabled">{deferred(<VideoWorkbenchPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/tasks",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="taskCenterEnabled">{deferred(<TasksPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            { path: "/assets", element: <RequireAuth>{deferred(<AssetsPage />)}</RequireAuth> },
            {
                path: "/teams",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="teamsEnabled">{deferred(<TeamsPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/teams/:teamId",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="teamsEnabled">{deferred(<TeamWorkspacePage />)}</RequireFeature>
                    </RequireAuth>
                ),
                children: [
                    { index: true, element: <Navigate to="canvas" replace /> },
                    { path: "canvas", element: deferred(<CanvasPage />) },
                    { path: "canvas/:id", element: deferred(<CanvasProjectPage />, <CanvasRefreshShell />) },
                    { path: "assets", element: deferred(<AssetsPage />) },
                    { path: "create", element: <RequireFeature feature="creditsEnabled">{deferred(<CreatePage />)}</RequireFeature> },
                    { path: "members", element: deferred(<TeamMembersPage />) },
                    { path: "wallet", element: <RequireFeature feature="creditsEnabled">{deferred(<TeamWalletPage />)}</RequireFeature> },
                    { path: "*", element: deferred(<NotFound />) },
                ],
            },
            { path: "/skills", element: <RequireAuth>{deferred(<SkillsPage />)}</RequireAuth> },
            { path: "/skills/:skillId/edit", element: <RequireSkillAdmin>{deferred(<SkillWorkbenchPage />)}</RequireSkillAdmin> },
            {
                path: "/plugins",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="pluginCenterEnabled">{deferred(<PluginsPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/plugins/eagle",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="pluginCenterEnabled">{deferred(<EagleLibraryPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/wallet",
                element: <RequireAuth>{null}</RequireAuth>,
            },
            { path: "/settings", element: <RequireAuth>{deferred(<SettingsPage />)}</RequireAuth> },
            { path: "/invite", element: <RequireAuth>{deferred(<InvitePage />)}</RequireAuth> },
            { path: "/credits-market", element: <RequireAuth>{deferred(<CreditsMarketPage />)}</RequireAuth> },
            { path: "/test-voice-recording", element: <RequireAuth>{deferred(<TestVoiceRecording />)}</RequireAuth> },
            {
                path: "/projects",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="shortDramaEnabled">{deferred(<ProjectsPage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/projects/new",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="shortDramaEnabled">{deferred(<ProjectCreatePage />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/projects/:projectId",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="shortDramaEnabled">{deferred(<ProjectDetailPage />, <StudioOpening />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            {
                path: "/projects/:projectId/e/:episodeId",
                element: (
                    <RequireAuth>
                        <RequireFeature feature="shortDramaEnabled">{deferred(<ProjectDetailPage />, <StudioOpening />)}</RequireFeature>
                    </RequireAuth>
                ),
            },
            { path: "/projects/:projectId/*", element: <Navigate to=".." relative="path" replace /> },
            { path: "/canvas", element: <RequireAuth>{deferred(<CanvasPage />)}</RequireAuth> },
            {
                path: "/canvas/:id",
                element: (
                    <RequireAuth>
                        <CanvasProjectPage />
                    </RequireAuth>
                ),
            },
            {
                path: "/admin",
                element: <RequireAuth>{deferred(<AdminPage />)}</RequireAuth>,
                children: [
                    { index: true, element: <AnalyticsPage /> },
                    { path: "traffic", element: <TrafficPage /> },
                    { path: "users", element: <UsersPage /> },
                    { path: "user-groups", element: <UserGroupsPage /> },
                    { path: "login-logs", element: <LoginLogsPage /> },
                    { path: "email-logs", element: <EmailLogsPage /> },
                    { path: "feedbacks", element: <AdminFeedbacksPage /> },
                    { path: "channels", element: <ChannelsPage /> },
                    { path: "request-protocols", element: <RequestProtocolsPage /> },
                    // 关闭前台模型只影响用户端模型来源；后台仍可进入，便于开启前先配置。
                    { path: "models", element: <LogicalModelsPage /> },
                    { path: "ecommerce", element: <Navigate to="/admin/ecommerce/agent" replace /> },
                    { path: "ecommerce/agent", element: <EcommerceAgentConfigPage /> },
                    { path: "ecommerce/douyin", element: <DouyinPage /> },
                    { path: "ecommerce/services", element: <EcommerceServicesPage /> },
                    { path: "video-agent", element: <Navigate to="/admin/video-agent/overview" replace /> },
                    { path: "video-agent/:section", element: <VideoReplicationAdminPage /> },
                    { path: "ecommerce/video", element: <Navigate to="/admin/video-agent/overview" replace /> },
                    { path: "ecommerce/clip", element: <ShopClipKnowledgePage /> },
                    { path: "ecommerce/workflows", element: <ShopWorkflowsPage /> },
                    { path: "template-reviews", element: <TemplateReviewsPage /> },
                    { path: "video-replication", element: <Navigate to="/admin/video-agent/overview" replace /> },
                    { path: "ecommerce/features", element: <EcommerceFeaturesPage /> },
                    { path: "ecommerce/library", element: <EcommerceManagementPage /> },
                    { path: "ecommerce/library/skills", element: <EcommerceManagementPage /> },
                    { path: "ecommerce/library/categories", element: <EcommerceManagementPage /> },
                    // 旧地址：知识库、Skills、品类并入「知识与技能」，小夜设置并入「电商 Agent 配置」
                    { path: "ecommerce/skills", element: <Navigate to="/admin/ecommerce/library/skills" replace /> },
                    { path: "ecommerce/categories", element: <Navigate to="/admin/ecommerce/library/categories" replace /> },
                    { path: "ecommerce-knowledge", element: <Navigate to="/admin/ecommerce/library" replace /> },
                    { path: "ecommerce-skills", element: <Navigate to="/admin/ecommerce/library/skills" replace /> },
                    { path: "ecommerce-categories", element: <Navigate to="/admin/ecommerce/library/categories" replace /> },
                    { path: "plugins", element: <AdminPluginsPage /> },
                    { path: "official-assets", element: <AdminOfficialAssetsPage /> },
                    { path: "discover-canvases", element: <AdminDiscoverCanvasesPage /> },
                    { path: "official-asset-recommendations", element: <AdminOfficialAssetRecommendationsPage /> },
                    { path: "mcp", element: <AdminMCPPage /> },
                    { path: "workbench-tools", element: <WorkbenchToolsPage /> },
                    { path: "pose-library", element: <PoseLibraryAdminPage /> },
                    { path: "garment-library", element: <GarmentLibraryAdminPage /> },
                    { path: "skills", element: <AdminSkillsPage /> },
                    { path: "skills/:skillId/edit", element: <AdminSkillWorkbenchPage /> },
                    { path: "skill-curation", element: <SkillCurationPage /> },
                    { path: "payments", element: <AdminPaymentsPage /> },
                    { path: "prompt-templates", element: <StoryboardPromptsPage /> },
                    { path: "storyboard-prompts", element: <Navigate to="/admin/prompt-templates" replace /> },
                    { path: "announcements", element: <AnnouncementsPage /> },
                    { path: "banner-announcements", element: <BannerAnnouncementsPage /> },
                    { path: "agent-lessons", element: <AgentLessonsPage /> },
                    { path: "resources", element: <StorageResourcesPage /> },
                    { path: "credit-operations", element: <CreditOperationsPage /> },
                    { path: "redemption-codes", element: <RedemptionCodesPage /> },
                    { path: "subscriptions", element: <SubscriptionsAdminPage /> },
                    { path: "invites", element: <AdminInvitesPage /> },
                    { path: "withdrawals", element: <AdminWithdrawalsPage /> },
                    { path: "settings/invite", element: <InviteSettingsPage /> },
                    { path: "settings/sms", element: <SmsSettingsPage /> },
                    { path: "logs", element: <LogsPage /> },
                    { path: "settings", element: <Navigate to="runtime-policy" replace /> },
                    { path: "settings/appearance", element: <AppearanceSettingsPage /> },
                    { path: "settings/drawing-engine", element: <DrawingEngineSettingsPage /> },
                    { path: "settings/concurrency", element: <Navigate to="/admin/settings/runtime-policy" replace /> },
                    { path: "settings/runtime-policy", element: <RuntimePolicySettingsPage /> },
                    { path: "settings/features", element: <FeatureAvailabilityPage /> },
                    { path: "settings/native-video-protocols", element: <NativeVideoProtocolsPage /> },
                    { path: "settings/access", element: <AccessSettingsPage /> },
                    { path: "settings/email", element: <EmailSettingsPage /> },
                    { path: "settings/storage", element: <StorageSettingsPage /> },
                    { path: "settings/database-backup", element: <DatabaseBackupSettingsPage /> },
                    { path: "settings/ark-private-assets", element: <ArkPrivateAssetsSettingsPage /> },
                    { path: "settings/response-interception", element: <ResponseInterceptionSettingsPage /> },
                    { path: "settings/third-party", element: <ThirdPartySettingsPage /> },
                    { path: "settings/system-update", element: <SystemUpdatePage /> },
                    { path: "settings/system-performance", element: <SystemPerformancePage /> },
                    { path: "settings/libtv", element: <Navigate to="/admin/settings/third-party" replace /> },
                ],
            },
        ],
    },
    { path: "*", element: fullScreenDeferred(<NotFound />) },
];

export const router = createBrowserRouter([
    {
        element: <RootLayout />,
        children: routes,
        loader: ({ request }) => (teamIdFromPath(new URL(request.url).pathname) !== workspaceTeamId ? redirectDocument(request.url) : null),
        shouldRevalidate: ({ nextUrl }) => teamIdFromPath(nextUrl.pathname) !== workspaceTeamId,
    },
]);
