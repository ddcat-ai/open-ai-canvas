import { afterAll, expect, spyOn, test } from "bun:test";
import { Window } from "happy-dom";
import type { BannerAnnouncement } from "../src/services/api/announcements";

const dom = new Window({ url: "http://localhost/" });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    localStorage: dom.localStorage,
    HTMLElement: dom.HTMLElement,
    SVGElement: dom.SVGElement,
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { MemoryRouter } = await import("react-router");
const { BannerAnnouncementsSlider } = await import("../src/components/layout/banner-announcements-slider");

afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, original] of originals) {
        if (original) Object.defineProperty(globalThis, key, original);
        else Reflect.deleteProperty(globalThis, key);
    }
});

const start = Date.parse("2026-01-01T12:00:00Z");
const key = ["active-banner-announcements"];
function banner(id: string, noticeType: BannerAnnouncement["noticeType"], end?: number): BannerAnnouncement {
    return { id, title: id, noticeType, endsAt: end === undefined ? undefined : new Date(end).toISOString(), createdBy: "test", createdAt: "v1", updatedAt: "v1", status: "active" };
}

async function mount(banners: BannerAnnouncement[]) {
    const client = new QueryClient();
    client.setQueryData(key, { banners });
    const host = document.createElement("div");
    const root = createRoot(host);
    await act(async () =>
        root.render(
            <QueryClientProvider client={client}>
                <MemoryRouter>
                    <BannerAnnouncementsSlider />
                </MemoryRouter>
            </QueryClientProvider>,
        ),
    );
    return {
        host,
        client,
        async dispose() {
            await act(async () => root.unmount());
            client.clear();
            localStorage.clear();
        },
    };
}

test("slider removes a just-expired activity before the next second and preserves the server feed's dismissal fingerprint", async () => {
    const clock = spyOn(Date, "now").mockReturnValue(start);
    const activity = banner("sale", "activity", start + 40);
    const notice = banner("notice", "notice");
    const view = await mount([activity, notice]);
    try {
        expect(view.host.textContent).toContain("sale");
        clock.mockReturnValue(start + 40);
        await act(async () => {
            await Bun.sleep(90);
        });
        expect(view.host.textContent).not.toContain("sale");
        expect(view.host.textContent).toContain("notice");
        await act(async () => view.host.querySelector<HTMLButtonElement>("button[aria-label]")!.click());
        expect(localStorage.getItem("yingce.banner-announcements.dismissed.anonymous")).toBe("notice:v1|sale:v1");
        expect(view.host.childElementCount).toBe(0);
        await act(async () => {
            view.client.setQueryData(key, { banners: [activity, { ...notice, updatedAt: "v2" }] });
            await Bun.sleep(10);
        });
        expect(view.host.textContent).toContain("notice");
    } finally {
        await view.dispose();
        clock.mockRestore();
    }
});

test("slider catches up immediately on tab restore and removes the final activity", async () => {
    const clock = spyOn(Date, "now").mockReturnValue(start);
    const view = await mount([banner("sale", "activity", start + 60_000)]);
    try {
        expect(view.host.textContent).toContain("sale");
        Object.defineProperty(document, "hidden", { configurable: true, value: true });
        await act(async () => {
            document.dispatchEvent(new window.Event("visibilitychange"));
        });
        clock.mockReturnValue(start + 60_000);
        Object.defineProperty(document, "hidden", { configurable: true, value: false });
        await act(async () => {
            document.dispatchEvent(new window.Event("visibilitychange"));
        });
        expect(view.host.childElementCount).toBe(0);
    } finally {
        Reflect.deleteProperty(document, "hidden");
        await view.dispose();
        clock.mockRestore();
    }
});
