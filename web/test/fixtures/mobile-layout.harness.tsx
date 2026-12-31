import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import { restoreAgentLauncherPosition } from "../../src/lib/canvas/agent-launcher-position";

test("default phone canvas launcher clears bottom tools and preserves dragged positions", () => {
    for (const viewport of [
        { width: 320, height: 568 },
        { width: 390, height: 844 },
        { width: 568, height: 320 },
    ]) {
        const position = restoreAgentLauncherPosition(null, viewport, { width: 133, height: 120 }, true);
        expect(position.bottom).toBeGreaterThanOrEqual(100);
        expect(viewport.height - position.bottom - 120).toBeGreaterThanOrEqual(60);
    }
    expect(restoreAgentLauncherPosition(JSON.stringify({ right: 40, bottom: 40 }), { width: 390, height: 844 }, { width: 133, height: 120 }, true)).toEqual({ right: 40, bottom: 40 });
    expect(restoreAgentLauncherPosition(null, { width: 1440, height: 900 }, { width: 133, height: 120 }, true)).toEqual({ right: 20, bottom: 20 });
});

const dom = new Window({ url: "http://localhost/" });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({ window: dom, document: dom.document, navigator: dom.navigator, localStorage: dom.localStorage, HTMLElement: dom.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true })) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { useMediaQuery } = await import("../../src/hooks/use-media-query");
const { useAgentPanelLayout } = await import("../../src/components/canvas/use-agent-panel-layout");

afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, value] of originals) {
        if (value) Object.defineProperty(globalThis, key, value);
        else Reflect.deleteProperty(globalThis, key);
    }
});

test("breakpoint changes update mounted UI and release old subscriptions", async () => {
    const listeners = new Map<string, Set<() => void>>();
    let width = 1024;
    Object.defineProperty(dom, "matchMedia", {
        configurable: true,
        value: (query: string) => ({
            matches: width <= Number(query.match(/\d+/)?.[0]),
            addEventListener: (_: string, listener: () => void) => {
                if (!listeners.has(query)) listeners.set(query, new Set());
                listeners.get(query)!.add(listener);
            },
            removeEventListener: (_: string, listener: () => void) => listeners.get(query)?.delete(listener),
        }),
    });
    function Probe({ query }: { query: string }) {
        return <output>{useMediaQuery(query) ? "mobile" : "desktop"}</output>;
    }
    const host = document.createElement("div");
    const root = createRoot(host);
    try {
        await act(() => root.render(<Probe query="(max-width: 1023px)" />));
        expect(host.textContent).toBe("desktop");
        await act(() => {
            width = 375;
            listeners.get("(max-width: 1023px)")?.forEach((notify) => notify());
        });
        expect(host.textContent).toBe("mobile");
        await act(() => root.render(<Probe query="(max-width: 320px)" />));
        expect(host.textContent).toBe("desktop");
        expect(listeners.get("(max-width: 1023px)")?.size).toBe(0);
    } finally {
        await act(() => root.unmount());
    }
    expect(listeners.get("(max-width: 320px)")?.size).toBe(0);
});

test("compact Agent follows keyboard-sized viewport and restores its full visible height", async () => {
    Object.defineProperty(dom, "innerWidth", { configurable: true, value: 375 });
    Object.defineProperty(dom, "innerHeight", { configurable: true, value: 812 });
    const visual = new EventTarget();
    const size = { height: 812, offsetTop: 0 };
    Object.defineProperties(visual, { height: { get: () => size.height }, offsetTop: { get: () => size.offsetTop } });
    Object.defineProperty(dom, "visualViewport", { configurable: true, value: visual });
    function Probe() {
        return <div style={useAgentPanelLayout().style} />;
    }
    const host = document.createElement("div");
    const root = createRoot(host);
    try {
        await act(() => root.render(<Probe />));
        const panel = host.firstElementChild as HTMLElement;
        expect(panel.style.height).toBe("804px");
        await act(() => {
            size.height = 320;
            size.offsetTop = 24;
            visual.dispatchEvent(new Event("resize"));
        });
        expect(panel.style.height).toBe("312px");
        expect(panel.style.top).toBe("32px");
        await act(() => {
            size.height = 812;
            size.offsetTop = 0;
            visual.dispatchEvent(new Event("scroll"));
        });
        expect(panel.style.height).toBe("804px");
        expect(panel.style.top).toBe("8px");
    } finally {
        await act(() => root.unmount());
    }
});
