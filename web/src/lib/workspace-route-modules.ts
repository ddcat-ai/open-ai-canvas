import { preloadableLazy } from "@/lib/preloadable-lazy";

// 部署档位模块开关，由 vite.config.ts 的 define 注入（生成器见 backend/cmd/deploy-profile）。
// 必须是构建期常量：被关域的 import() 落在死分支里，摇树才能连同 chunk 一起删掉。
declare const __M_DRAMA__: boolean;
declare const __M_ECOMMERCE__: boolean;
declare const __M_WORKBENCH__: boolean;

// 用户端页面统一在这里声明：路由渲染和导航意图预取用同一个组件实例，
// 预取完成后切换页面同步渲染，不再闪出加载提示。
// 被关域的条目整条省略 key（不能置 null）：warm() 会直接解引用，置 null 会崩。
export const workspaceRoutePages = {
    assets: preloadableLazy(() => import("@/pages/assets")),
    canvas: preloadableLazy(() => import("@/pages/canvas")),
    canvasProject: preloadableLazy(() => import("@/pages/canvas/project")),
    create: preloadableLazy(() => import("@/pages/create")),
    ...(__M_ECOMMERCE__ ? { ecommerce: preloadableLazy(() => import("@/pages/ecommerce")) } : {}),
    ...(__M_WORKBENCH__
        ? {
              imageWorkbench: preloadableLazy(() => import("@/pages/workbench/image-workbench-route")),
              videoWorkbench: preloadableLazy(() => import("@/pages/workbench/video-workbench-page")),
          }
        : {}),
    ...(__M_DRAMA__
        ? {
              projects: preloadableLazy(() => import("@/pages/projects")),
              projectDetail: preloadableLazy(() => import("@/pages/projects/detail")),
              projectCreate: preloadableLazy(() => import("@/pages/projects/create")),
          }
        : {}),
    skills: preloadableLazy(() => import("@/pages/skills")),
    skillWorkbench: preloadableLazy(() => import("@/pages/skills/skill-workbench-route")),
    plugins: preloadableLazy(() => import("@/pages/plugins")),
    eagleLibrary: preloadableLazy(() => import("@/pages/plugins/eagle")),
    tasks: preloadableLazy(() => import("@/pages/tasks")),
    settings: preloadableLazy(() => import("@/pages/settings")),
    referral: preloadableLazy(() => import("@/pages/referral")),
};

export const loadCanvasProjectPage = workspaceRoutePages.canvasProject.preload;

const workspaceRouteSlugs: Record<string, keyof typeof workspaceRoutePages> = {
    create: "create",
    canvas: "canvas",
    assets: "assets",
    projects: "projects",
    tasks: "tasks",
    skills: "skills",
    plugins: "plugins",
    settings: "settings",
    referral: "referral",
    ecommerce: "ecommerce",
};

function warm(key: keyof typeof workspaceRoutePages) {
    // 条件展开让被关域的 key 变成可选：档位里不存在的页面直接跳过预取。
    const page = workspaceRoutePages[key];
    if (!page) return;
    // 预取失败不打断交互；真正打开页面时会重新拉取并交给路由错误页。
    void page.preload().catch(() => undefined);
}

export function preloadWorkspaceRoute(pathnameOrSlug: string) {
    // 根路径就是创作页，预加载时仍映射到其内部模块名。
    const segments = pathnameOrSlug.split(/[?#]/, 1)[0].split("/").filter(Boolean);
    const slug = segments[0] || "create";
    // 具体画布项目由 /canvas/:id 自己加载；不要在认证恢复阶段额外预加载画布列表。
    if (slug === "canvas" && segments.length > 1) return;
    if (slug === "projects" && segments.length > 1) {
        warm(segments[1] === "new" ? "projectCreate" : "projectDetail");
        return;
    }
    if (slug === "skills" && segments[2] === "edit") {
        warm("skillWorkbench");
        return;
    }
    if (slug === "plugins" && segments[1] === "eagle") {
        warm("eagleLibrary");
        return;
    }
    if (slug === "toolbox") {
        if (segments[1] === "image") warm("imageWorkbench");
        if (segments[1] === "video") warm("videoWorkbench");
        return;
    }
    const key = workspaceRouteSlugs[slug];
    if (key) warm(key);
}
