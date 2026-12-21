import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/teams/team-a/canvas/canvas-a" });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLInputElement: dom.HTMLInputElement,
    HTMLTextAreaElement: dom.HTMLTextAreaElement,
    Document: dom.Document,
    DocumentFragment: dom.DocumentFragment,
    Event: dom.Event,
    MouseEvent: dom.MouseEvent,
    KeyboardEvent: dom.KeyboardEvent,
    Element: dom.Element,
    Node: dom.Node,
    ShadowRoot: dom.ShadowRoot,
    SVGElement: dom.SVGElement,
    ResizeObserver: dom.ResizeObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    __APP_VERSION__: "test",
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { createMemoryRouter, RouterProvider } = await import("react-router");
const { apiClient } = await import("@/services/api/request");
const { AssetsBatchBar } = await import("@/pages/assets/asset-library-panels");
const { TeamInvitationCenter } = await import("@/components/layout/team-invitation-center");
const { PersonalSpaceCreditOverview, TeamSpaceDirectoryHost, openSpaceDirectory } = await import("@/components/layout/team-space-directory");
const { WorkspaceTopBar } = await import("@/components/layout/workspace-top-bar");
const { useUserStore, defaultFeatureAvailability } = await import("@/stores/use-user-store");
const originalAdapter = apiClient.defaults.adapter;
afterAll(() => {
    apiClient.defaults.adapter = originalAdapter;
    dom.happyDOM.abort();
    for (const [key, descriptor] of originals) {
        if (descriptor) Object.defineProperty(globalThis, key, descriptor);
        else Reflect.deleteProperty(globalThis, key);
    }
});

test("personal overview distinguishes assigned and pooled funds, filters same-name groups and switches by ID", async () => {
    const original = useUserStore.getState();
    const user = { id: "viewer", username: "viewer", displayName: "成员", role: "user" as const, status: "active" as const };
    useUserStore.setState({ user, features: defaultFeatureAvailability });
    const requests: string[] = [];
    apiClient.defaults.adapter = async (config) => {
        requests.push(config.url!);
        const spaces = [
            { teamId: "a", name: "星河" },
            { teamId: "b", name: "南岸" },
            { teamId: "ag", name: "剪辑组", parentId: "a", parentName: "星河" },
            { teamId: "bg", name: "剪辑组", parentId: "b", parentName: "南岸" },
        ].map((space) => ({ ...space, role: "member", availableMicrocredits: space.teamId === "ag" ? 300_000_000 : 0, reservedMicrocredits: 20_000_000, poolAvailableMicrocredits: 70_000_000 }));
        return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data: { personal: { availableMicrocredits: 0, reservedMicrocredits: 80_000_000 }, spaces } } };
    };
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    function Home() {
        const enabled = useUserStore((state) => state.features.teamsEnabled);
        return (
            <>
                <PersonalSpaceCreditOverview />
                {enabled && <TeamSpaceDirectoryHost userId={user.id} />}
            </>
        );
    }
    const router = createMemoryRouter([
        { path: "/", element: <Home /> },
        { path: "/teams/:id", element: <div>当前小组</div> },
    ]);
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const settle = () =>
        act(async () => {
            await Bun.sleep(35);
        });
    try {
        await act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <App>
                        <RouterProvider router={router} />
                    </App>
                </QueryClientProvider>,
            ),
        );
        expect(requests).toEqual([]);
        expect(host.querySelector("section")).toBeNull();
        await act(async () => useUserStore.getState().setFeatures({ ...defaultFeatureAvailability, teamsEnabled: true }));
        await settle();
        const rows = host.querySelectorAll("li button");
        expect(rows).toHaveLength(5);
        expect(rows[0]?.textContent).toContain("0 积分");
        expect(rows[2]?.textContent).toContain("星河 · 小组300 积分公共待分配 70");
        await act(async () => {
            openSpaceDirectory();
        });
        await settle();
        const dialog = document.querySelector('[role="dialog"]')!;
        expect(dialog.querySelector('[aria-current="location"]')?.textContent).toContain("个人空间");
        const search = dialog.querySelector<HTMLInputElement>('input[aria-label="搜索空间"]')!;
        await act(async () => {
            Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!.call(search, "星河");
            search.dispatchEvent(new dom.Event("input", { bubbles: true }));
        });
        const filtered = dialog.querySelectorAll<HTMLButtonElement>("li button");
        expect(filtered).toHaveLength(2);
        expect(filtered[1]?.textContent).toContain("剪辑组");
        await act(async () => filtered[1]!.click());
        expect(router.state.location.pathname).toBe("/teams/ag");
        expect(new Set(requests)).toEqual(new Set(["/teams/credit-overview"]));
    } finally {
        await act(async () => root.unmount());
        router.dispose();
        client.clear();
        host.remove();
        useUserStore.setState(original);
    }
});

test("the actual personal asset batch toolbar exposes sharing for all selected items and disables it when busy", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    let clicked = 0;
    const render = (busy: boolean) => (
        <AssetsBatchBar
            count={43}
            allSelected={false}
            busy={busy}
            onSelectAll={() => {}}
            onClear={() => {}}
            onExport={() => {}}
            onDelete={() => {}}
            onShareTeam={() => {
                clicked++;
            }}
        />
    );
    try {
        await act(async () => root.render(render(false)));
        expect(host.textContent).toContain("43");
        let button = Array.from(host.querySelectorAll("button")).find((item) => item.textContent === "共享到团队");
        expect(button).toBeDefined();
        await act(async () => button!.click());
        expect(clicked).toBe(1);
        await act(async () => root.render(render(true)));
        button = Array.from(host.querySelectorAll("button")).find((item) => item.textContent === "共享到团队");
        expect(button?.disabled).toBe(true);
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});

test("the workspace invitation dot tracks pending invitations for the signed-in account", async () => {
    const original = useUserStore.getState();
    const user = { id: "invitee", username: "invitee", displayName: "受邀人", role: "user" as const, status: "active" as const };
    const features = { ...defaultFeatureAvailability, teamsEnabled: true, creditsEnabled: false };
    useUserStore.setState({ user, features });
    const invitation = {
        role: "member",
        status: "pending",
        inviterName: "管理员",
        expiresAt: new Date(Date.now() + 60_000).toISOString(),
    };
    let pending = [
        { ...invitation, id: "invitation-a", teamId: "team-a", teamName: "星河" },
        { ...invitation, id: "invitation-b", teamId: "team-b", teamName: "南岸" },
    ];
    let inboxReads = 0;
    apiClient.defaults.adapter = async (config) => {
        let data: unknown = { unreadCount: 0, announcements: [] };
        if (config.url === "/team-invitations") {
            inboxReads++;
            data = useUserStore.getState().user?.id === user.id ? pending : [];
        }
        if (config.url === "/team-invitations/invitation-a/reject") {
            data = { ...pending[0], status: "rejected" };
            pending = pending.filter(({ id }) => id !== "invitation-a");
        }
        if (config.url === "/team-invitations/invitation-b/accept") {
            data = { ...pending[0], status: "accepted" };
            pending = [];
        }
        return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data } };
    };
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    function WorkspaceHeader() {
        const userId = useUserStore((state) => state.user?.id);
        return (
            <>
                <WorkspaceTopBar sidebarOpen={false} onToggleSidebar={() => {}} />
                <TeamInvitationCenter key={userId} />
            </>
        );
    }
    const router = createMemoryRouter([{ path: "/", element: <WorkspaceHeader /> }]);
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const settle = () =>
        act(async () => {
            await Bun.sleep(35);
        });
    const getTrigger = () => host.querySelector<HTMLButtonElement>('button[title="团队邀请"]')!;
    const getDialog = () => document.querySelector('[role="dialog"]')!;
    const getAction = (teamName: string, action: string) => {
        const row = Array.from(getDialog().querySelectorAll("article")).find((article) => article.querySelector("strong")?.textContent === teamName);
        return Array.from(row!.querySelectorAll("button")).find((button) => button.textContent?.replace(/\s/g, "") === action)!;
    };
    try {
        await act(async () =>
            root.render(
                <QueryClientProvider client={client}>
                    <App>
                        <RouterProvider router={router} />
                    </App>
                </QueryClientProvider>,
            ),
        );
        await settle();
        expect(getTrigger().getAttribute("aria-label")).toBe("团队邀请，2 个待处理邀请");
        expect(getTrigger().querySelector(".bg-red-500")).not.toBeNull();
        expect(inboxReads).toBe(1);

        await act(async () => getTrigger().click());
        await settle();
        expect(getDialog().textContent).toContain("星河");
        await act(async () => getAction("星河", "拒绝").click());
        await settle();
        expect(getTrigger().getAttribute("aria-label")).toBe("团队邀请，1 个待处理邀请");

        await act(async () => useUserStore.setState({ user: { ...user, id: "another-user" }, features }));
        await settle();
        expect(getTrigger().getAttribute("aria-label")).toBe("团队邀请");
        expect(getTrigger().querySelector(".bg-red-500")).toBeNull();

        await act(async () => useUserStore.setState({ user, features }));
        await settle();
        expect(getTrigger().getAttribute("aria-label")).toBe("团队邀请，1 个待处理邀请");
        await act(async () => getTrigger().click());
        await settle();
        await act(async () => getAction("南岸", "接受邀请").click());
        await settle();
        expect(getDialog().textContent).toContain("暂无待处理邀请");
        expect(getTrigger().getAttribute("aria-label")).toBe("团队邀请");
        expect(getTrigger().querySelector(".bg-red-500")).toBeNull();
        expect(inboxReads).toBe(4);
    } finally {
        await act(async () => root.unmount());
        router.dispose();
        client.clear();
        host.remove();
        useUserStore.setState(original);
        apiClient.defaults.adapter = originalAdapter;
    }
});
