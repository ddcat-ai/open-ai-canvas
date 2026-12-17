import { afterAll, afterEach, beforeEach, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";
import type { CanvasLibrarySummary } from "@/services/api/user-data";

const dom = new Window({ url: "http://localhost/" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    localStorage: dom.localStorage,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}

let canSelect = true;
const conversations = Array.from({ length: 12 }, (_, index) => ({
    id: `conversation-${index + 1}`,
    title: `创作 ${index + 1}`,
    messages: [{ id: `message-${index}`, role: "user" as const, mode: (["video", "image", "text"] as const)[index % 3] }],
    updatedAt: new Date(Date.UTC(2026, 10, 10) - index * 1000).toISOString(),
}));
const readHistory = mock(async () => conversations);
mock.module("@/services/creation-conversation-store", () => ({ loadCreationConversations: readHistory }));
const session = { hydrated: true, user: { id: "user-a", role: "user" }, features: { teamsEnabled: false } };
mock.module("@/stores/use-user-store", () => ({ useUserStore: (selector: (state: typeof session) => unknown) => selector(session) }));
mock.module("@/components/layout/app-top-nav", () => ({ AppWorkspaceShell: ({ children }: { children: React.ReactNode }) => <main>{children}</main> }));
mock.module("@/components/canvas/canvas-cloud-agent-panel", () => ({ CanvasCloudAgentPanel: () => <aside aria-label="全局助手" /> }));
mock.module("@/components/layout/team-invitation-center", () => ({ TeamInvitationCenter: () => null }));
mock.module("@/components/layout/team-space-directory", () => ({ TeamSpaceDirectoryHost: () => null }));
mock.module("@/services/api/auth", () => ({ getFeatureAvailability: async () => ({ features: session.features }) }));
mock.module("@/lib/workspace-route-modules", () => ({ loadCanvasProjectPage: async () => ({}) }));
mock.module("@/stores/use-config-store", () => ({ resolveBackendApiUrl: (url: string) => url }));
mock.module("@/components/cached-resource-image", () => ({ CachedResourceImage: () => null }));

const calls: Array<{ page: number; pageSize: number; signal?: AbortSignal }> = [];
let failPage = 0;
let holdPage = 0;
let releasePage: (() => void) | undefined;
let overlapping = false;
const projects: CanvasLibrarySummary[] = Array.from({ length: 12 }, (_, index) => ({ id: `canvas-${index + 1}`, title: `画布 ${index + 1}`, createdAt: "2026-11-10T00:00:00Z", updatedAt: "2026-11-10T00:00:00Z", nodeCount: 0, previewNodes: [] }));
mock.module("@/services/api/user-data", () => ({
    listRemoteCanvasProjectsPage: async (options: { page: number; pageSize: number; signal?: AbortSignal }) => {
        calls.push(options);
        if (holdPage === options.page)
            await new Promise<void>((resolve) => {
                releasePage = resolve;
            });
        if (failPage === options.page) throw new Error("offline");
        const start = (options.page - 1) * options.pageSize;
        const pageProjects = projects.slice(start, start + options.pageSize);
        if (overlapping && options.page === 2) pageProjects[0] = projects[4];
        return { projects: pageProjects, page: options.page, pageSize: options.pageSize, total: projects.length, hasMore: options.page < 3 };
    },
}));

const { act } = await import("react");
const { ConfigProvider, theme } = await import("antd");
const { getAntThemeConfig } = await import("@/lib/app-theme");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { MemoryRouter, Link, useLocation } = await import("react-router");
await import("@/i18n");
const { default: UserLayout } = await import("@/layouts/user-layout");
const { setActiveUserScope } = await import("@/lib/user-scope");
const { preloadCreationSidebarHistory } = await import("@/hooks/use-creation-sidebar-history");
const { clearCreationConversationSnapshot, publishCreationConversationNavigation, readCreationConversationSnapshot, writeCreationConversationSnapshot } = await import("@/services/creation-conversation-snapshot");
const { WorkspaceSidebarHistory } = await import("@/components/layout/workspace-sidebar-history");
let root: ReturnType<typeof createRoot>;
let host: HTMLDivElement;
let client: InstanceType<typeof QueryClient>;
let navigated = 0;
function Location() {
    const location = useLocation();
    return (
        <output>
            {location.pathname}
            {location.search}
        </output>
    );
}
async function render(userId = "user-a") {
    setActiveUserScope(userId);
    publishCreationConversationNavigation(userId, "conversation-1", canSelect);
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <MemoryRouter>
                    <WorkspaceSidebarHistory
                        userId={userId}
                        onNavigate={() => {
                            navigated++;
                        }}
                    />
                    <Location />
                </MemoryRouter>
            </QueryClientProvider>,
        ),
    );
}
async function eventually(check: () => void) {
    const deadline = Date.now() + 1500;
    let failure: unknown;
    do {
        try {
            check();
            return;
        } catch (error) {
            failure = error;
        }
        await act(async () => {
            await new Promise((resolve) => setTimeout(resolve, 10));
        });
    } while (Date.now() < deadline);
    throw failure;
}
function section(label: string) {
    return host.querySelector<HTMLElement>(`section[aria-label="${label}"]`)!;
}
function rows(label: string) {
    return section(label).querySelectorAll("li");
}
function button(label: string, group: string) {
    const found = [...section(group).querySelectorAll("button")].find((element) => element.textContent?.trim() === label);
    expect(found).toBeDefined();
    return found!;
}
async function click(label: string, group: string) {
    await act(async () => button(label, group).click());
}

beforeEach(() => {
    calls.length = 0;
    failPage = 0;
    holdPage = 0;
    releasePage = undefined;
    overlapping = false;
    canSelect = true;
    readHistory.mockReset().mockImplementation(async () => conversations);
    clearCreationConversationSnapshot();
    setActiveUserScope("user-a");
    navigated = 0;
    client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
});
afterEach(async () => {
    await act(async () => root.unmount());
    client.clear();
    host.remove();
});
afterAll(() => dom.happyDOM.abort());

test("从画布项目往返主页和画布列表时保留同一个工作台和全局助手", async () => {
    await act(async () =>
        root.render(
            <MemoryRouter initialEntries={["/canvas/one"]}>
                <UserLayout>
                    <Link to="/">主页</Link>
                    <Link to="/canvas">画布</Link>
                    <Link to="/canvas/one">项目</Link>
                    <Location />
                </UserLayout>
            </MemoryRouter>,
        ),
    );
    const workspace = host.querySelector(".app-user-workspace");
    const assistant = host.querySelector("aside");
    expect(workspace).not.toBeNull();
    expect(assistant).not.toBeNull();
    for (const path of ["/", "/canvas/one", "/canvas"]) {
        await act(async () => host.querySelector<HTMLAnchorElement>('a[href="' + path + '"]')!.click());
        expect(host.querySelector("output")?.textContent).toBe(path);
        expect(host.querySelector(".app-user-workspace") === workspace).toBe(true);
        expect(host.querySelector("aside") === assistant).toBe(true);
        expect(workspace!.classList.contains("app-product-workspace")).toBe(path !== "/canvas/one");
    }
});

test("深色画布退出时，工作台首轮渲染就使用用户的浅色主题和工作台尺寸", async () => {
    const dark = getAntThemeConfig(true);
    const rendered: string[] = [];
    function Control() {
        const { token } = theme.useToken();
        rendered.push(token.colorBgBase);
        return <output>{token.controlHeight}</output>;
    }
    await act(async () =>
        root.render(
            <ConfigProvider theme={dark}>
                <MemoryRouter initialEntries={["/canvas/one"]}>
                    <UserLayout>
                        <Link to="/" state={{ fromCanvasEditor: true }}>主页</Link>
                        <Control />
                    </UserLayout>
                </MemoryRouter>
            </ConfigProvider>,
        ),
    );
    expect(rendered.at(-1)).toBe(theme.getDesignToken(dark).colorBgBase);
    rendered.length = 0;
    await act(async () => host.querySelector<HTMLAnchorElement>('a[href="/"]')!.click());
    expect(rendered[0]).toBe(theme.getDesignToken(getAntThemeConfig(false)).colorBgBase);
    expect(host.querySelector("output")?.textContent).toBe("34");
});

test("画布预读与侧栏共用一次读取，不覆盖先到的主页记录", async () => {
    const pending = Promise.withResolvers<typeof conversations>();
    readHistory.mockReturnValueOnce(pending.promise);
    const warm = preloadCreationSidebarHistory("user-a");
    await render();
    expect(readHistory).toHaveBeenCalledTimes(1);
    await act(async () => {
        writeCreationConversationSnapshot("user-a", conversations.slice(0, 1));
        pending.resolve(conversations);
        await warm;
    });
    expect(rows("对话")).toHaveLength(1);
});

test("账号切换后忽略已失效的预读，重新登录同一账号也不会复用", async () => {
    const pending = Promise.withResolvers<typeof conversations>();
    readHistory.mockReturnValueOnce(pending.promise);
    const warm = preloadCreationSidebarHistory("user-a");
    setActiveUserScope("user-b");
    await preloadCreationSidebarHistory("user-a");
    setActiveUserScope("user-a");
    pending.resolve(conversations);
    await warm;
    expect(readCreationConversationSnapshot("user-a")).toBeNull();
    expect(readHistory).toHaveBeenCalledTimes(1);
});

test("预读失败不发布空对话，侧栏挂载时仍可正常读取", async () => {
    readHistory.mockRejectedValueOnce(new Error("offline"));
    await expect(preloadCreationSidebarHistory("user-a")).rejects.toThrow("offline");
    expect(readCreationConversationSnapshot("user-a")).toBeNull();
    await render();
    await eventually(() => expect(rows("对话")).toHaveLength(5));
    expect(readHistory).toHaveBeenCalledTimes(2);
});

test("两组首屏最多五条，创作对话用视频、图片、文本图标并链接到首页", async () => {
    await render();
    await eventually(() => expect(rows("画布")).toHaveLength(5));
    expect(rows("对话")).toHaveLength(5);
    expect(calls.map(({ page, pageSize }) => [page, pageSize])).toEqual([[1, 5]]);
    expect(calls[0].signal).toBeInstanceOf(AbortSignal);
    expect([...section("对话").querySelectorAll('[role="img"]')].slice(0, 3).map((node) => node.getAttribute("aria-label"))).toEqual(["视频", "图片", "文本"]);
    await act(async () => section("对话").querySelectorAll<HTMLAnchorElement>("li a")[1].click());
    expect(host.querySelector("output")?.textContent).toBe("/?conversation=conversation-2");
    expect(navigated).toBe(1);
});

test("每次追加五条，末页停止，收起后重新展开复用缓存", async () => {
    await render();
    await eventually(() => expect(rows("画布")).toHaveLength(5));
    await click("加载更多", "对话");
    expect(rows("对话")).toHaveLength(10);
    await click("加载更多", "画布");
    await eventually(() => expect(rows("画布")).toHaveLength(10));
    await click("加载更多", "画布");
    await eventually(() => expect(rows("画布")).toHaveLength(12));
    expect([...section("画布").querySelectorAll("button")].some((node) => node.textContent?.includes("加载更多"))).toBe(false);
    await click("收起", "画布");
    expect(rows("画布")).toHaveLength(5);
    await click("加载更多", "画布");
    expect(rows("画布")).toHaveLength(10);
    expect(calls.map((call) => call.page)).toEqual([1, 2, 3]);
});

test("下一页失败保留已加载记录，重试同一页且不重复条目", async () => {
    await render();
    await eventually(() => expect(rows("画布")).toHaveLength(5));
    failPage = 2;
    await click("加载更多", "画布");
    await eventually(() => expect(section("画布").querySelector('[role="alert"]')).not.toBeNull());
    expect(rows("画布")).toHaveLength(5);
    failPage = 0;
    overlapping = true;
    await click("重试", "画布");
    await eventually(() => expect(rows("画布")).toHaveLength(9));
    expect(new Set([...rows("画布")].map((row) => row.textContent)).size).toBe(9);
    expect(calls.map((call) => call.page)).toEqual([1, 2, 2]);
});

test("加载中禁止重复点击，完成后只追加一页", async () => {
    await render();
    await eventually(() => expect(rows("画布")).toHaveLength(5));
    holdPage = 2;
    await click("加载更多", "画布");
    await eventually(() => expect(button("加载中…", "画布").disabled).toBe(true));
    await click("加载中…", "画布");
    expect(calls.map((call) => call.page)).toEqual([1, 2]);
    await act(async () => releasePage?.());
    await eventually(() => expect(rows("画布")).toHaveLength(10));
});

test("创作中阻止切换和新建，账号切换将两组重置为五条", async () => {
    canSelect = false;
    await render();
    await eventually(() => expect(rows("画布")).toHaveLength(5));
    const second = section("对话").querySelectorAll<HTMLAnchorElement>("li a")[1];
    expect(second.getAttribute("aria-disabled")).toBe("true");
    await act(async () => second.click());
    await act(async () => section("对话").querySelector<HTMLAnchorElement>('a[aria-label="新建对话"]')!.click());
    expect(host.querySelector("output")?.textContent).toBe("/");
    expect(navigated).toBe(0);
    await click("加载更多", "对话");
    await click("加载更多", "画布");
    await eventually(() => expect(rows("画布")).toHaveLength(10));
    await render("user-b");
    await eventually(() => expect(rows("画布")).toHaveLength(5));
    expect(rows("对话")).toHaveLength(5);
    expect(calls.map((call) => call.page)).toEqual([1, 2, 1]);
});
