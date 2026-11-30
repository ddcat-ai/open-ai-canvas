import { afterEach, describe, expect, test } from "bun:test";
import { agentPageContextKey, dramaAgentDestination, dramaProjectDestination, isAgentPageContext, sameAgentRequestTarget, workspaceAgentDestination, workspaceAgentPage, type AgentPageContext } from "@/lib/agent-page-context";
import { useUserStore } from "@/stores/use-user-store";
import { agentOutboxDispatchBlocker, agentOutboxInterjectBlocker, parseAgentOutbox, rebindAgentOutboxItem, type AgentOutbox, type AgentOutboxDispatchContext } from "@/lib/canvas/agent-outbox";
import { useGlobalAgentStore } from "@/stores/use-global-agent-store";

const page: AgentPageContext = { kind: "drama", projectId: "project", episodeId: "episode", shotId: "shot" };
const queued: AgentOutbox = {
    version: 1,
    items: [
        {
            id: "queued-message",
            text: "优化这镜对白",
            canvasId: "",
            pageContext: page,
            focusNodeIds: [],
            focusNodeOmittedCount: 0,
            status: "queued",
            createdAt: "2026-11-13T00:00:00Z",
            settings: { model: "test", permissionMode: "request_approval", reasoningMode: "auto", skillIds: [], contextScope: [], maxCredits: "20", maxGenerationTasks: "0", maxVideoSeconds: "0" },
        },
    ],
};
const ready: AgentOutboxDispatchContext = { ready: true, requestInFlight: false, run: null, connected: true, canvasBusy: false, canvasId: "", canvasReady: true, pageContext: page };
afterEach(() => useGlobalAgentStore.getState().reset());

test("工作区只使用已登记的目的地和当前账号可进入的页面", () => {
    const access = { admin: false, features: useUserStore.getState().features };
    for (const target of [{ pageId: "channels" }, { pageId: "teams" }, { pageId: "home", url: "/admin" }, { canvasId: "../other" }, { pageId: "home", setup: true }])
        expect(workspaceAgentDestination(target, access)).toBeUndefined();
    expect(workspaceAgentDestination({ pageId: "home" }, access)).toBe("/");
    expect(workspaceAgentDestination({ pageId: "referral" }, access)).toBe("/invite");
    expect(workspaceAgentPage("/invite", access)?.context.pageId).toBe("referral");
    expect(workspaceAgentDestination({ canvasId: "oKLKAjtTAxPhtQ36wn5GI" }, access)).toBe("/canvas/oKLKAjtTAxPhtQ36wn5GI");
    expect(workspaceAgentDestination({ pageId: "channels", setup: true }, { ...access, admin: true })).toBe("/admin/channels?setup=new");
    expect(workspaceAgentPage("/teams/team-A/wallet", { ...access, admin: true })).toBeUndefined();
});

describe("当前短剧页面目标", () => {
    test("总览可定位同一作品的真实页面，切换页签改变本轮目标", () => {
        const overview: AgentPageContext = { kind: "drama", projectId: "project", view: "overview" };
        expect(isAgentPageContext(overview)).toBe(true);
        expect(sameAgentRequestTarget({ canvasId: "", pageContext: overview }, { canvasId: "", pageContext: { ...overview, view: "settings" } })).toBe(false);
        expect(dramaAgentDestination(overview, { ...overview, view: "script", episodeId: "episode" })).toBe("/projects/project/e/episode?tab=script");
        expect(dramaAgentDestination(overview, { ...overview, view: "inbox" })).toBe("/projects/project?view=inbox");
        for (const destination of [
            { ...overview, projectId: "other" },
            { ...overview, view: "script" },
            { ...overview, view: "admin" },
            { ...overview, view: "final", episodeId: ".." },
        ])
            expect(dramaAgentDestination(overview, destination)).toBeUndefined();
    });
    test("新建作品的服务端回执只允许进入该作品总览", () => {
        expect(dramaProjectDestination({ kind: "drama", projectId: "new-project", view: "overview" })).toBe("/projects/new-project");
        expect(dramaProjectDestination({ kind: "drama", projectId: "new-project", view: "script" })).toBeUndefined();
        expect(dramaProjectDestination({ kind: "drama", projectId: "new-project", view: "overview", episodeId: "episode" })).toBeUndefined();
        expect(dramaProjectDestination({ kind: "drama", projectId: "../other", view: "overview" })).toBeUndefined();
    });
    test("页面身份校验拒绝缺少集的镜头，身份比较包括项目、集与镜头", () => {
        expect(isAgentPageContext(page)).toBe(true);
        expect(isAgentPageContext({ kind: "drama", projectId: "p" })).toBe(true);
        expect(isAgentPageContext({ kind: "drama", projectId: "p", shotId: "shot" })).toBe(false);
        expect(isAgentPageContext({ ...page, projectId: " " })).toBe(false);
        expect(isAgentPageContext({ ...page, episodeId: "e\n1" })).toBe(false);
        expect(agentPageContextKey(null)).toBe("");
        expect(sameAgentRequestTarget({ canvasId: "", pageContext: page }, { canvasId: "", pageContext: { ...page, shotId: "other" } })).toBe(false);
    });

    test("全局预填只打开助手并冻结目标，不随页面后来切换，连续请求也不复用编号", () => {
        const store = useGlobalAgentStore.getState();
        store.setPage({ context: page, label: "第 1 集 · 镜头 1" });
        store.requestPrefill({ text: "读取当前镜头", displayText: "讨论镜头 1" });
        const first = useGlobalAgentStore.getState().prefillRequest!;
        expect(useGlobalAgentStore.getState().open).toBe(true);
        expect(first.autoSubmit).toBeUndefined();
        store.setPage({ context: { ...page, shotId: "other" }, label: "镜头 2" });
        expect(first.target).toEqual({ canvasId: "", pageContext: page });
        store.requestPrefill({ text: "另一个镜头" });
        const second = useGlobalAgentStore.getState().prefillRequest!;
        expect(second.id).not.toBe(first.id);
        store.clearPrefill(first.id);
        expect(useGlobalAgentStore.getState().prefillRequest?.id).toBe(second.id);
        store.clearPrefill(second.id);
        expect(useGlobalAgentStore.getState().prefillRequest).toBeNull();
    });

    test("队列重载保留目标，换项目、集、镜头或离页均暂停自动发送", () => {
        const restored = parseAgentOutbox(JSON.parse(JSON.stringify(queued)))!;
        expect(restored.items[0].pageContext).toEqual(page);
        expect(agentOutboxDispatchBlocker(restored, ready)).toBeNull();
        for (const next of [undefined, { ...page, projectId: "another" }, { ...page, episodeId: "another" }, { ...page, shotId: "another" }]) {
            expect(agentOutboxDispatchBlocker(restored, { ...ready, pageContext: next })).toBe("scope_changed");
        }
        expect(parseAgentOutbox({ ...queued, items: [{ ...queued.items[0], pageContext: { ...page, episodeId: undefined } }] })).toBeNull();
        const rebound = rebindAgentOutboxItem(restored, restored.items[0].id, "", { ...page, shotId: "chosen" });
        expect(rebound.items[0].pageContext?.shotId).toBe("chosen");
        expect(restored.items[0].pageContext?.shotId).toBe("shot");
    });

    test("当前页消息不能插入另一个分镜或全局对话的运行", () => {
        const context = { run: { status: "running" as const, canvasId: "", pageContext: page }, connected: true, stopping: false, canvasBusy: false, requestPending: false };
        expect(agentOutboxInterjectBlocker(queued.items[0], context)).toBeNull();
        expect(agentOutboxInterjectBlocker(queued.items[0], { ...context, run: { ...context.run, pageContext: { ...page, shotId: "other" } } })).toContain("分镜已变化");
        expect(agentOutboxInterjectBlocker(queued.items[0], { ...context, run: { ...context.run, pageContext: undefined } })).toContain("分镜已变化");
    });
});
