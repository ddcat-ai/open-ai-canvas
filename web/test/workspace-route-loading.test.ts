import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { createElement, Suspense } from "react";
import { renderToString } from "react-dom/server";
import { preloadableLazy } from "../src/lib/preloadable-lazy";

function source(path: string) {
    return readFileSync(resolve(import.meta.dir, path), "utf8");
}

describe("workspace route loading", () => {
    test("keeps lazy workspace routes inside the workspace stage", () => {
        const router = source("../src/router.tsx");
        const deferred = router.slice(router.indexOf("function deferred"), router.indexOf("function fullScreenDeferred"));

        expect(deferred).toContain("<WorkspaceRouteLoader />");
        expect(deferred).not.toContain("FullScreenLoader");
        expect(router).toContain("fullScreenDeferred(<LoginPage />)");
        expect(router).toContain("fullScreenDeferred(<SharedCanvasPage />)");
    });

    test("preloads the reported workspace routes before navigation", () => {
        const modules = source("../src/lib/workspace-route-modules.ts");
        const navigation = source("../src/components/layout/workspace-sidebar-nav.tsx");

        for (const route of ["projects", "canvas", "assets", "create"]) {
            expect(modules).toContain(`${route}: preloadableLazy(() => import`);
        }
        expect(modules).toContain('projectDetail: preloadableLazy(() => import("@/pages/projects/detail"))');
        expect(modules).toContain('slug === "projects" && segments.length > 1');
        // A stationary pointer can land on a different link when the canvas menu disappears.
        expect(navigation).not.toContain("onPointerEnter={() => preloadWorkspaceRoute(linkTo)}");
        expect(navigation).toContain("onPointerMove=");
        expect(navigation).toContain("onPointerDown={() => preloadWorkspaceRoute(linkTo)}");
        expect(navigation).toContain("onFocus={() => preloadWorkspaceRoute(linkTo)}");
    });

    test("warms both creative canvas exits, without preloading personal pages in commerce or teams", () => {
        const menu = source("../src/pages/canvas/canvas-project-top-bar.tsx");
        expect(menu).toContain("workspaceRoutePages.create.preload");
        expect(menu).toContain("workspaceRoutePages.canvas.preload");
        expect(menu).toMatch(/!isCommerce && !workspaceTeamId|isCommerce \|\| workspaceTeamId/);
    });

    test("uses the canvas page query for a signed-in user's first page on navigation intent", () => {
        const menu = source("../src/pages/canvas/canvas-project-top-bar.tsx");
        const page = source("../src/pages/canvas/index.tsx");
        expect(menu).toContain("preloadCreationSidebarHistory");
        expect(menu).toContain("prefetchInfiniteQuery(canvasLibraryQueryOptions(");
        expect(menu).toContain("await workspaceRoutePages.canvas.preload()");
        expect(menu).not.toContain('await import("@/pages/canvas")');
        expect(page).toContain("...canvasLibraryQueryOptions(userId, projectFilter, sort, debouncedKeyword)");
        expect(page).toContain('["canvas-library", userId, projectFilter, sort, debouncedKeyword]');
        expect(page).toContain("if (userId) return []");
    });

    test("shows canvas exit destinations without waiting for staggered entry effects", () => {
        const menu = source("../src/pages/canvas/canvas-project-top-bar.tsx");
        const nav = source("../src/components/layout/workspace-sidebar-nav.tsx");
        const page = source("../src/pages/canvas/index.tsx");
        expect(menu).toContain("fromCanvasEditor: true");
        expect(nav).toContain("[&_.app-workspace-nav-link]:!animate-none");
        expect(page).toContain("[&_.canvas-collection-card]:!animate-none");
    });

    test("renders cached canvas rows before requesting another server page", () => {
        const page = source("../src/pages/canvas/index.tsx");
        const observer = page.slice(page.indexOf("const node = loadMoreRef.current"), page.indexOf("const associateSelected"));
        expect(observer).toContain("hasMoreCards");
        expect(observer.indexOf("setLoadedProjectCount")).toBeLessThan(observer.indexOf("libraryQuery.fetchNextPage()"));
        expect(page).toContain("pageSize: 40");
        expect(page).toContain("const selectedProjects = projects.filter(");
    });

    test("avoids mounting home suggestions and offscreen inspiration contents with the returning composer", () => {
        const page = source("../src/pages/create/index.tsx");
        expect(page).toMatch(/<CreationHomeSections>\s*\{!workspaceTeamId && \(\s*<CreationEmptySuggest/);
        const gallery = source("../src/pages/inspirations/index.tsx");
        expect(gallery).toContain("[&_.inspiration-card]:[content-visibility:auto]");
        expect(gallery).toContain("aria-busy={count < children.length}");
        expect(gallery).toContain("pageSizeOptions={[30, 60, 90]}");
        expect(page.indexOf("<CreationHomeSections>")).toBeGreaterThan(page.indexOf("<CreationModeCard"));
    });

    test("does not measure shared layout for highlights mounted on a canvas exit", () => {
        const navigation = source("../src/components/layout/workspace-sidebar-nav.tsx");
        const home = source("../src/pages/create/creation-workspace.tsx");
        expect(navigation).not.toContain('layoutId="workspace-nav-active-pill"');
        expect(home).not.toContain('layoutId="creation-mode-pill-indicator"');
        expect(navigation).toContain("app-workspace-nav-active-pill");
        expect(home).toContain("creation-mode-pill-indicator");
    });

    test("defers history and project dialogs until first use without dropping their close transition", () => {
        const create = source("../src/pages/create/index.tsx");
        const canvas = source("../src/pages/canvas/index.tsx");
        expect(create).toMatch(/historyOpen !== undefined \? \(\s*<CreationHistoryDrawer/);
        expect(canvas).toContain("historyOpen !== undefined ? <CanvasHistoryDrawer");
        expect(canvas).toMatch(/associationOpen !== undefined \? \(\s*<Modal/);
    });

    test("renders preloaded workspace pages without suspending the layout", async () => {
        const router = source("../src/router.tsx");
        const layout = source("../src/layouts/user-layout.tsx");
        const html = source("../index.html");

        // 功能守卫在页面 Suspense 之外，懒加载会把整个工作区换成全屏加载页。
        expect(router).toContain('import { RequireFeature } from "@/components/auth/require-feature";');
        expect(router).not.toContain("const RequireFeature = lazy(");
        expect(router).not.toMatch(/const \w+Page = lazy\(load\w+Page\)/);
        expect(layout).not.toContain("preloadWorkspaceNavigationPages");
        expect(source("../src/lib/workspace-route-modules.ts")).not.toContain("preloadWhenIdle");
        expect(html).not.toContain('style="background:#ffffff"');
        expect(html).toContain("html.dark body");

        function Loaded() {
            return createElement("div", null, "route ready");
        }
        let calls = 0;
        const Page = preloadableLazy(async () => {
            calls += 1;
            return { default: Loaded };
        });
        await Page.preload();
        expect(renderToString(createElement(Suspense, { fallback: "loading" }, createElement(Page)))).toContain("route ready");
        expect(calls).toBe(1);
    });

    test("keeps the creation page at root and preserves the create compatibility route", () => {
        const router = source("../src/router.tsx");
        const navigation = source("../src/components/layout/workspace-sidebar-nav.tsx");

        expect(router).toContain('{ path: "/", element: deferred(<CreatePage />) }');
        expect(router).toContain('{ path: "/create", element: deferred(<CreatePage />) }');
        expect(router).toContain("<RequireAuth allowAnonymous={isGuestWorkspacePath(pathname)}>");
        expect(router).toContain('{ path: "/assets", element: <RequireAuth>{deferred(<AssetsPage />)}</RequireAuth> }');
        expect(router).toMatch(/path: "\/canvas\/:id",\s+element: \(\s+<RequireAuth>\s+<CanvasProjectPage \/>\s+<\/RequireAuth>\s+\),/);
        expect(router).not.toContain('path: "/home"');
        expect(router).not.toContain("HomePage");
        expect(navigation).toContain('{ ...toolItem("create", "/", t), id: "home", title: t("nav.sidebar.home") }');
        expect(navigation).not.toContain('to: "/create"');
        expect(navigation).not.toContain('to: "/home"');
    });

    test("preloads canvas detail and paints opening feedback before navigation", () => {
        const modules = source("../src/lib/workspace-route-modules.ts");
        const router = source("../src/router.tsx");
        const canvasLibrary = source("../src/pages/canvas/index.tsx");
        const canvasCard = source("../src/components/canvas/canvas-folder-card.tsx");

        expect(modules).toContain('canvasProject: preloadableLazy(() => import("@/pages/canvas/project"))');
        expect(modules).toContain("loadCanvasProjectPage = workspaceRoutePages.canvasProject.preload");
        expect(router).toContain("const CanvasProjectPage = workspaceRoutePages.canvasProject;");
        expect(canvasLibrary).toContain("setOpeningProjectId(id)");
        expect(canvasLibrary).toContain("window.requestAnimationFrame(() => navigate(");
        expect(canvasCard).toContain("onPointerEnter={onPrefetch}");
        expect(canvasCard).toContain("正在打开");
    });

    test("keeps the drama studio views in-page and canvas-only state out of the global layout", () => {
        const detail = source("../src/pages/projects/detail.tsx");
        const layout = source("../src/layouts/user-layout.tsx");
        const canvas = source("../src/pages/canvas/index.tsx");

        // 角色、待处理、设置都是制作台内的整页视图，不再用抽屉遮挡分镜。
        for (const panel of ["CastPanel", "InboxPanel", "SettingsPanel"]) expect(detail).toContain(`<${panel}`);
        expect(detail).not.toContain("AppDrawer");
        expect(layout).not.toContain("useCanvasUiStore");
        expect(layout).not.toContain("CanvasDeleteProjectsDialog");
        expect(canvas).toMatch(/deleteDialogOpen\s*\?\s*\(?\s*<Suspense/);
    });

    test("does not poll wallet balance from permanent workspace chrome", () => {
        const wallet = source("../src/hooks/use-wallet-balance.ts");
        expect(wallet).not.toContain("refetchInterval:");
        expect(wallet).toContain("wallet:updated");
        expect(wallet).toContain("WALLET_STALE_TIME_MS");
    });

    test("defers modal-only markdown runtimes until interaction", () => {
        const changelogButton = source("../src/components/layout/app-changelog-modal.tsx");
        const announcements = source("../src/components/layout/system-announcement-center.tsx");

        expect(changelogButton).toContain('lazy(() => import("@/components/layout/app-changelog-dialog")');
        expect(changelogButton).not.toContain('from "react-markdown"');
        expect(announcements).toContain('lazy(() => import("@/components/ui/aceternity/announcement-timeline-modal")');
    });

    test("uses a quiet brand loader for initial hydration", () => {
        const loader = source("../src/components/ui/aceternity/full-screen-loader.tsx");
        const css = source("../src/styles/globals.css");

        expect(loader).toContain("full-screen-loader-mark");
        expect(loader).toContain("LoadingSignal");
        expect(loader).not.toContain("YINGCE STUDIO");
        expect(loader).not.toContain("loading-cue");
        expect(css).toContain("@keyframes loading-signal-sweep");
        expect(css).toContain("@media (prefers-reduced-motion: reduce)");
        expect(css).not.toContain("@keyframes loading-cue-pulse");
    });
});

describe("workspace wallet entry", () => {
    test("opens the credits modal instead of a dedicated wallet page", () => {
        const router = source("../src/router.tsx");
        const modules = source("../src/lib/workspace-route-modules.ts");
        const host = source("../src/components/layout/workspace-wallet-modal.tsx");
        const palette = source("../src/components/layout/workspace-command-palette.tsx");
        const canvasTopBar = source("../src/pages/canvas/canvas-project-top-bar.tsx");
        const topBar = source("../src/components/layout/workspace-top-bar.tsx");
        const accountMenu = source("../src/components/layout/workspace-account-menu.tsx");
        const marketPage = source("../src/pages/credits-market-page.tsx");
        const css = source("../src/styles/globals.css");

        expect(router).toContain('path: "/wallet"');
        expect(router).toContain("element: <RequireAuth>{null}</RequireAuth>");
        expect(router).not.toMatch(/\bWalletPage\b/);
        expect(router).not.toContain("loadWalletPage");
        expect(modules).not.toContain("pages/wallet");
        expect(host).toContain('pathname !== "/wallet"');
        expect(host).toContain("openWorkspaceWallet");
        expect(palette).toContain("run: () => openWorkspaceWallet()");
        expect(palette).not.toContain('"/wallet"');
        expect(canvasTopBar).toContain("openWorkspaceWallet()");
        expect(canvasTopBar).not.toContain('to="/wallet"');
        expect(topBar).toContain('navigate("/credits-market")');
        expect(topBar).toContain('openWorkspaceWallet({ tab: "history", balance: true');
        const notificationAt = topBar.indexOf("<SystemAnnouncementCenter");
        const themeAt = topBar.indexOf("<AnimatedThemeToggler");
        const marketAt = topBar.indexOf("app-workspace-topbar-market-pill");
        const balanceAt = topBar.indexOf("app-workspace-topbar-balance");
        const accountAt = topBar.indexOf("<WorkspaceAccountMenu");
        expect(notificationAt).toBeGreaterThan(0);
        expect(notificationAt).toBeLessThan(themeAt);
        expect(themeAt).toBeLessThan(marketAt);
        expect(marketAt).toBeLessThan(balanceAt);
        expect(balanceAt).toBeLessThan(accountAt);
        expect(topBar).not.toContain("<TopbarFeedbackButton");
        expect(topBar).toContain("{!user ? <LanguageMenu");
        expect(topBar).toContain("creditsMarketBadgeEnabled");
        expect(host).toContain("marketMode");
        expect(host).toContain("balanceMode");
        expect(router).toContain('path: "/credits-market"');
        expect(marketPage).toContain("CreditsCheckoutModal");
        expect(marketPage).toContain("openCheckout");
        expect(marketPage).not.toContain("openWorkspaceWallet");
        expect(marketPage).toContain("bonusCreditsMicrocredits");
        expect(marketPage).toContain("credits-market-hero");
        expect(accountMenu).toContain("<LanguageMenu");
        expect(accountMenu).toContain("<FeedbackModal");
        expect(css).not.toContain(".wallet-library-page");
        expect(css).not.toContain(".wallet-market-page");
    });
});
