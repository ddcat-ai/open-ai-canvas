import workspacePages from "../../../backend/internal/app/agent_workspace_pages.json";
import type { FeatureAvailability } from "@/stores/use-user-store";

export const dramaAgentViewLabels = { overview: "作品总览", script: "剧本", board: "片场", final: "成片", cast: "资产", inbox: "待处理", settings: "制作设置" } as const;
export type DramaAgentView = keyof typeof dramaAgentViewLabels;

export const dramaAgentShortcuts = [
    { label: "查看进度与卡点", hint: "哪一集遇到了问题？下一步怎么做？", prompt: "读取这部作品最新的制作进度和待处理事项。现在卡在哪一集、哪个环节？告诉我下一步可以做什么。" },
    { label: "调整制作参数", hint: "单集时长、审阅方式、同时生成数", prompt: "我想调整这部作品的制作参数。先读出当前设置，问我想改哪项，再给我看修改前后值。" },
    { label: "比较视频模型", hint: "按作品画幅、衔接方式和价格比较", prompt: "查一下我现在可用的视频模型。哪些适合这部作品？和当前模型相比有什么取舍？" },
    { label: "排查素材地址", hint: "查看本地资源地址或对象存储配置", prompt: "参考素材地址失败。请检查存储配置，告诉我这个账号可以处理哪一步。" },
];

export type DramaAgentPageContext = {
    kind: "drama";
    projectId: string;
    view?: DramaAgentView;
    episodeId?: string;
    shotId?: string;
};

export type AgentPageContext = DramaAgentPageContext | { kind: "workspace"; pageId: WorkspacePageId; projectId?: never; view?: never; episodeId?: never; shotId?: never };

export type AgentRequestTarget = {
    canvasId: string;
    pageContext?: AgentPageContext;
};

export function agentPageContextKey(context?: AgentPageContext | null) {
    if (context?.kind === "workspace") return JSON.stringify([context.kind, context.pageId]);
    return context ? JSON.stringify([context.kind, context.projectId, context.episodeId || "", context.shotId || "", context.view || ""]) : "";
}

export function sameAgentRequestTarget(left: AgentRequestTarget, right: AgentRequestTarget) {
    return left.canvasId === right.canvasId && agentPageContextKey(left.pageContext) === agentPageContextKey(right.pageContext);
}

export function isAgentPageContext(value: unknown): value is AgentPageContext {
    if (!value || typeof value !== "object" || Array.isArray(value)) return false;
    const context = value as Record<string, unknown>;
    if (context.kind === "workspace") return Object.keys(context).every((key) => key === "kind" || key === "pageId") && typeof context.pageId === "string" && Object.hasOwn(workspacePages, context.pageId);
    const id = (value: unknown) => typeof value === "string" && value.length > 0 && value.length <= 80 && value.trim() === value && !/[\s\u0000-\u001f\u007f]/u.test(value);
    return (
        context.kind === "drama" &&
        context.pageId === undefined &&
        id(context.projectId) &&
        (context.view === undefined || (typeof context.view === "string" && Object.hasOwn(dramaAgentViewLabels, context.view))) &&
        (context.episodeId === undefined || id(context.episodeId)) &&
        (context.shotId === undefined || (id(context.shotId) && id(context.episodeId)))
    );
}

export function dramaAgentDestination(current: AgentPageContext, destination: unknown) {
    if (current.kind !== "drama" || !isAgentPageContext(destination) || destination.kind !== "drama" || destination.projectId !== current.projectId || !destination.view || destination.shotId) return;
    if ([destination.projectId, destination.episodeId].some((part) => part === "." || part === "..")) return;
    const base = `/projects/${encodeURIComponent(destination.projectId)}`;
    const { view, episodeId } = destination;
    if (view === "script" || view === "final" || view === "board") {
        if (episodeId) return `${base}/e/${encodeURIComponent(episodeId)}${view === "board" ? "" : `?tab=${view}`}`;
    } else if (!episodeId) return view === "overview" ? base : `${base}?view=${view}`;
}

export function dramaProjectDestination(destination: unknown) {
    if (!isAgentPageContext(destination) || destination.kind !== "drama" || destination.view !== "overview" || destination.episodeId || destination.shotId) return;
    if ([destination.projectId, destination.episodeId].some((part) => part === "." || part === "..") || /[\\/?#%\u0000-\u001f\u007f]/u.test(destination.projectId)) return;
    return `/projects/${encodeURIComponent(destination.projectId)}`;
}

export type WorkspacePageId = keyof typeof workspacePages;
export function workspaceCommandLabel(pageId: WorkspacePageId, command: string) {
    const page = workspacePages[pageId];
    return "commands" in page && Object.hasOwn(page.commands, command) ? (page.commands as Record<string, string>)[command] : undefined;
}
export const AGENT_CHANNELS_CHANGED = "yingce:agent:channels-changed";
type PageAccess = { admin: boolean; features: FeatureAvailability; referralAvailable?: boolean };

function workspacePageAvailable(pageId: WorkspacePageId, access: PageAccess) {
    const page = workspacePages[pageId];
    if (page.path.startsWith("/admin") && !access.admin) return false;
    if (pageId === "referral" && !access.referralAvailable) return false;
    return !("feature" in page) || access.features[`${page.feature}Enabled` as keyof FeatureAvailability] === true;
}

const workspacePagesByPath = new Map(Object.entries(workspacePages).map(([id, page]) => [page.path, id as WorkspacePageId]));

export function workspaceAgentPage(pathname: string, access: PageAccess) {
    const path = pathname.replace(/\/+$/u, "") || "/";
    const pageId = workspacePagesByPath.get(path === "/create" ? "/" : path);
    if (pageId && workspacePageAvailable(pageId, access)) return { context: { kind: "workspace" as const, pageId }, label: workspacePages[pageId].title };
}

export function workspaceAgentDestination(value: unknown, access: PageAccess) {
    if (!value || typeof value !== "object" || Array.isArray(value)) return;
    const destination = value as Record<string, unknown>;
    if (Object.keys(destination).length === 1 && typeof destination.canvasId === "string" && /^[^\s/\\?#%\u0000-\u001f\u007f]{1,80}$/u.test(destination.canvasId) && destination.canvasId !== "." && destination.canvasId !== "..")
        return `/canvas/${encodeURIComponent(destination.canvasId)}`;
    if (Object.keys(destination).some((key) => key !== "pageId" && key !== "setup")) return;
    if (typeof destination.pageId !== "string" || !Object.hasOwn(workspacePages, destination.pageId)) return;
    const pageId = destination.pageId as WorkspacePageId;
    if (!workspacePageAvailable(pageId, access) || (destination.setup !== undefined && typeof destination.setup !== "boolean") || (destination.setup && pageId !== "channels")) return;
    return workspacePages[pageId].path + (destination.setup ? "?setup=new" : "");
}
