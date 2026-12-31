import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/teams/team-a/wallet" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLInputElement: dom.HTMLInputElement,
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
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { createMemoryRouter, RouterProvider } = await import("react-router");
const { TeamWorkspacePage } = await import("@/pages/teams/index");
const { TeamMembersPane } = await import("@/pages/teams/members");
const { TeamWalletPane } = await import("@/pages/teams/wallet");
const { apiClient } = await import("@/services/api/request");
const { useUserStore, defaultFeatureAvailability } = await import("@/stores/use-user-store");
const originalAdapter = apiClient.defaults.adapter;
afterAll(() => dom.happyDOM.abort());

test("team wallet sends ledger pagination and resets it when switching teams", async () => {
    const original = useUserStore.getState();
    const user = { id: "viewer", username: "viewer", displayName: "成员", role: "user" as const, status: "active" as const };
    useUserStore.setState({ user, features: { ...defaultFeatureAvailability, teamsEnabled: true, creditsEnabled: true } });
    const requests: { teamId: string; params: unknown }[] = [];
    const nextTeamLedger = Promise.withResolvers<void>();
    apiClient.defaults.adapter = async (config) => {
        const [, teamId, endpoint] = config.url!.split("/").slice(1);
        let data: unknown = { id: teamId, name: teamId, role: "member", membershipId: "member", ownerUserId: "owner" };
        if (endpoint === "wallet") data = { poolAvailableMicrocredits: 0 };
        if (endpoint === "members") data = [{ id: "viewer-membership", username: user.username, displayName: user.displayName, role: "member", userId: user.id }];
        if (config.url?.endsWith("/wallet/ledger")) {
            requests.push({ teamId, params: config.params });
            if (teamId === "team-b") await nextTeamLedger.promise;
            const { page, pageSize = 30 } = config.params;
            data = {
                page,
                limit: pageSize,
                total: 85,
                entries: [{ id: `${teamId}-${page}-${pageSize}`, type: "consume", createdAt: "2026-11-30T00:00:00Z", availableDeltaMicrocredits: -1000000, reservedDeltaMicrocredits: 0, availableAfterMicrocredits: 1000000 }],
            };
        }
        return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data } };
    };
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const router = createMemoryRouter(
        [
            {
                path: "/teams/:teamId",
                element: <TeamWorkspacePage />,
                children: [
                    { path: "wallet", element: <TeamWalletPane /> },
                    { path: "members", element: <TeamMembersPane /> },
                ],
            },
        ],
        {
            initialEntries: ["/teams/team-a/wallet"],
        },
    );
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const settle = () =>
        act(async () => {
            await Bun.sleep(35);
        });
    const waitFor = async (isReady: () => boolean) => {
        for (let attempt = 0; attempt < 15 && !isReady(); attempt++) await settle();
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
        await waitFor(() => requests.length > 0);
        expect(requests).toEqual([{ teamId: "team-a", params: { page: 1, pageSize: 20 } }]);
        expect(host.querySelector("main.app-workspace-scroll")).not.toBeNull();

        await waitFor(() => Boolean(host.querySelector('[data-row-key="team-a-1-20"]')));
        const pageTwo = host.querySelector<HTMLElement>('.ant-pagination-item[title="2"]');
        expect(pageTwo, host.textContent).not.toBeNull();
        await act(async () => pageTwo!.click());
        await waitFor(() => Boolean(host.querySelector('[data-row-key="team-a-2-20"]')));
        expect(requests.at(-1)).toEqual({ teamId: "team-a", params: { page: 2, pageSize: 20 } });
        expect(host.querySelector('[data-row-key="team-a-2-20"]')).not.toBeNull();

        const sizeSelect = host.querySelector<HTMLElement>(".ant-pagination-options-size-changer [role=combobox]")!;
        await act(async () => sizeSelect.dispatchEvent(new dom.MouseEvent("mousedown", { bubbles: true })));
        await waitFor(() => Boolean(document.querySelector(".ant-select-item-option")));
        const option = Array.from(document.querySelectorAll<HTMLElement>(".ant-select-item-option")).find((entry) => entry.textContent?.startsWith("50"));
        expect(option).toBeDefined();
        await act(async () => option!.click());
        await waitFor(() => Boolean(host.querySelector('[data-row-key="team-a-1-50"]')));
        expect(requests.at(-1)).toEqual({ teamId: "team-a", params: { page: 1, pageSize: 50 } });
        expect(host.querySelector('[data-row-key="team-a-1-50"]')).not.toBeNull();

        await act(async () => router.navigate("/teams/team-b/wallet"));
        await waitFor(() => requests.at(-1)?.teamId === "team-b");
        expect(requests.at(-1)).toEqual({ teamId: "team-b", params: { page: 1, pageSize: 20 } });
        expect(host.querySelector('[data-row-key^="team-a-"]')).toBeNull();
        nextTeamLedger.resolve();
        await waitFor(() => Boolean(host.querySelector('[data-row-key="team-b-1-20"]')));
        expect(host.querySelector('[data-row-key="team-b-1-20"]')).not.toBeNull();

        await act(async () => router.navigate("/teams/team-b/members"));
        await waitFor(() => Boolean(host.querySelector('[data-row-key="viewer-membership"]')));
        expect(host.querySelector('main.app-workspace-scroll [data-row-key="viewer-membership"]')).not.toBeNull();
    } finally {
        nextTeamLedger.resolve();
        await act(async () => root.unmount());
        router.dispose();
        client.clear();
        host.remove();
        useUserStore.setState(original);
        apiClient.defaults.adapter = originalAdapter;
    }
});
