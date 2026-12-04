import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/" });
for (const key of ["document", "navigator", "HTMLElement", "Element", "Node", "SVGElement", "ShadowRoot", "Event", "CustomEvent", "ResizeObserver", "MutationObserver", "localStorage", "sessionStorage"] as const) {
    Object.defineProperty(globalThis, key, { configurable: true, value: dom[key] });
}
Object.assign(globalThis, { window: dom, getComputedStyle: dom.getComputedStyle.bind(dom), requestAnimationFrame: dom.requestAnimationFrame.bind(dom), cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom), IS_REACT_ACT_ENVIRONMENT: true });
Object.defineProperty(dom.Element.prototype, "animate", { configurable: true, value: undefined });
await import("../../src/i18n");
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { MemoryRouter, Routes, Route, useLocation } = await import("react-router");
const { App, ConfigProvider } = await import("antd");
const { QueryClientProvider, QueryClient } = await import("@tanstack/react-query");
const { WorkspaceSidebarNav } = await import("../../src/components/layout/workspace-sidebar-nav");
const { TeamSpaceDirectoryHost } = await import("../../src/components/layout/team-space-directory");
const { WorkspaceAccountMenu } = await import("../../src/components/layout/workspace-account-menu");
const { default: TeamsPage } = await import("../../src/pages/teams");
const { useUserStore, defaultFeatureAvailability } = await import("../../src/stores/use-user-store");
const { apiClient } = await import("../../src/services/api/request");
const { teamKeys } = await import("../../src/lib/team-query-keys");
afterAll(() => dom.happyDOM.abort());
const noop = () => {};
function CurrentPath() {
    return <output>{useLocation().pathname}</output>;
}

for (const [source, trigger] of [
    ["左下角", ".app-workspace-sidebar-profile"],
    ["右上角", ".app-workspace-account-trigger"],
] as const) {
    test(`${source}个人中心导航到团队列表和已加入的小组`, async () => {
        const host = document.createElement("div");
        document.body.appendChild(host);
        const root = createRoot(host);
        const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
        const teams = [
            { id: "studio", name: "测试公司", role: "member" },
            { id: "artists", parentId: "studio", name: "美术组", role: "member" },
        ];
        client.setQueryData(teamKeys.list("member"), teams);
        const adapter = apiClient.defaults.adapter;
        apiClient.defaults.adapter = async (config) => {
            if (config.url !== "/teams") throw new Error(`No fixture for ${config.url}`);
            return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data: teams } };
        };
        useUserStore.setState({ hydrated: true, user: { id: "member", username: "member", displayName: "组员", role: "user", status: "active" }, features: { ...defaultFeatureAvailability, creditsEnabled: false, teamsEnabled: true } });
        try {
            await act(async () =>
                root.render(
                    <MemoryRouter>
                        <QueryClientProvider client={client}>
                            <ConfigProvider theme={{ token: { motion: false } }}>
                                <App>
                                    <WorkspaceSidebarNav collapsed={false} onNavigate={noop} onOpenSearch={noop} onExpand={noop} onCollapse={noop} />
                                    <WorkspaceAccountMenu />
                                    <TeamSpaceDirectoryHost userId="member" />
                                    <CurrentPath />
                                    <Routes>
                                        <Route path="/teams" element={<TeamsPage />} />
                                        <Route path="*" element={null} />
                                    </Routes>
                                </App>
                            </ConfigProvider>
                        </QueryClientProvider>
                    </MemoryRouter>,
                ),
            );
            expect(host.querySelector("a[href='/'] .brand-logo-frame")).toBeTruthy();
            expect(host.querySelector(".app-workspace-brand-wordmark")?.textContent).toBeTruthy();
            expect(host.querySelector("[aria-label^='切换空间']")).toBeNull();
            expect(host.querySelector(".app-workspace-sidebar-navigation a[href='/teams']")).toBeNull();
            await act(async () => host.querySelector<HTMLElement>(trigger)!.click());
            const teamLink = () => document.querySelector<HTMLAnchorElement>(".workspace-account-card-actions a[href='/teams']");
            expect(teamLink()?.textContent).toContain("公司与团队");
            await act(async () => useUserStore.setState({ features: { ...useUserStore.getState().features, teamsEnabled: false } }));
            expect(teamLink()).toBeNull();
            await act(async () => useUserStore.setState({ features: { ...useUserStore.getState().features, teamsEnabled: true } }));
            await act(async () => teamLink()!.click());
            expect(host.querySelector("output")?.textContent).toBe("/teams");
            expect(host.querySelector("a[href='/teams/studio']")?.textContent).toContain("测试公司");
            await act(async () => host.querySelector<HTMLAnchorElement>("a[href='/teams/artists']")!.click());
            expect(host.querySelector("output")?.textContent).toBe("/teams/artists");
            await act(async () => host.querySelector<HTMLElement>("[aria-label='切换空间：美术组']")!.click());
            const personalSpace = Array.from(document.querySelectorAll<HTMLButtonElement>(".space-directory button")).find((button) => button.textContent?.includes("个人空间"));
            await act(async () => personalSpace!.click());
            expect(host.querySelector("output")?.textContent).toBe("/");
            expect(host.querySelector("a[href='/'] .brand-logo-frame")).toBeTruthy();
        } finally {
            await act(async () => root.unmount());
            host.remove();
            client.clear();
            apiClient.defaults.adapter = adapter;
        }
    });
}
