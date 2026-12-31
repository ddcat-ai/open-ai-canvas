import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { ComponentProps } from "react";

const dom = new Window({ url: "http://localhost/" });
let reduceMotion = false;
const matchMedia = (query: string) => ({
    matches: query.includes("prefers-reduced-motion") ? reduceMotion : false,
    media: query,
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false,
});
const context = {
    clearRect: () => {},
    fillRect: () => {},
    strokeRect: () => {},
    fillStyle: "",
    strokeStyle: "",
    globalAlpha: 1,
    lineWidth: 0,
};
type AnimationRecord = { element: Element; keyframes: unknown; options: unknown; canceled: boolean; cancel: () => void };
const animations: AnimationRecord[] = [];
dom.HTMLCanvasElement.prototype.getContext = (() => context) as unknown as HTMLCanvasElement["getContext"];
dom.Element.prototype.animate = function (keyframes: unknown, options: unknown) {
    const record: AnimationRecord = {
        element: this as Element,
        keyframes,
        options,
        canceled: false,
        cancel: () => {
            record.canceled = true;
        },
    };
    animations.push(record);
    return record as unknown as Animation;
} as Element["animate"];
dom.window.matchMedia = matchMedia as unknown as typeof window.matchMedia;

for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLCanvasElement: dom.HTMLCanvasElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    PointerEvent: dom.PointerEvent,
    MouseEvent: dom.MouseEvent,
    Event: dom.Event,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    matchMedia,
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });

const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
await import("../../src/i18n");
const { Minimap, canvasMinimapEase, CANVAS_MINIMAP_HEIGHT, CANVAS_MINIMAP_TOGGLE_MS } = await import("../../src/components/canvas/canvas-mini-map");
afterAll(() => dom.happyDOM.abort());

const rect = (left: number, top: number, width: number, height: number) => new dom.DOMRect(left, top, width, height);

test("小地图常驻显隐：高度 0↔110、透明度 0↔1，250ms ease-in-out；减弱动效直接到位", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const noop = () => {};
    const props: ComponentProps<typeof Minimap> = {
        nodes: [],
        viewport: { x: 0, y: 0, k: 1 },
        viewportSize: { width: 800, height: 600 },
        onViewportChange: noop,
        open: false,
    };
    const render = (next: Partial<ComponentProps<typeof Minimap>>) => root.render(<Minimap {...props} {...next} />);
    await act(async () => render({}));
    const wrapper = host.querySelector<HTMLElement>(".canvas-mini-map")!;
    expect(wrapper.style.height).toBe("0px");
    expect(wrapper.style.opacity).toBe("0");
    expect(wrapper.style.pointerEvents).toBe("none");
    expect(wrapper.getAttribute("aria-hidden")).toBe("true");

    await act(async () => render({ open: true }));
    const openAnimation = animations.at(-1)!;
    expect(openAnimation.options).toMatchObject({ duration: CANVAS_MINIMAP_TOGGLE_MS, easing: "ease-in-out" });
    expect(openAnimation.keyframes).toEqual([
        { height: "0px", opacity: 0 },
        { height: `${CANVAS_MINIMAP_HEIGHT}px`, opacity: 1 },
    ]);
    expect(wrapper.style.height).toBe(`${CANVAS_MINIMAP_HEIGHT}px`);
    expect(wrapper.style.opacity).toBe("1");
    expect(wrapper.style.pointerEvents).toBe("auto");

    reduceMotion = true;
    await act(async () => render({ open: false }));
    expect(animations).toHaveLength(1);
    expect(wrapper.style.height).toBe("0px");
    expect(wrapper.style.opacity).toBe("0");
    reduceMotion = false;
    await act(async () => root.unmount());
    host.remove();
});

test("点按松手请求页面导航到点击处居中；拖拽走 preview/change；锁定时不响应", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const previews: unknown[] = [];
    const commits: unknown[] = [];
    const navigations: unknown[] = [];
    const props: ComponentProps<typeof Minimap> = {
        nodes: [{ id: "n", type: "image", position: { x: 0, y: 0 }, width: 100, height: 100 } as never],
        viewport: { x: 0, y: 0, k: 1 },
        viewportSize: { width: 800, height: 600 },
        onViewportChange: (viewport) => commits.push(viewport),
        onViewportPreviewChange: (viewport) => previews.push(viewport),
        onNavigate: (viewport) => navigations.push(viewport),
        open: true,
    };
    await act(async () => root.render(<Minimap {...props} />));
    const surface = host.querySelector<HTMLElement>(".canvas-mini-map-surface")!;
    const originalRect = dom.HTMLElement.prototype.getBoundingClientRect;
    dom.HTMLElement.prototype.getBoundingClientRect = function () {
        if (this === surface) return rect(0, 0, 150, 110);
        return originalRect.call(this);
    };
    const fire = (type: string, clientX: number, clientY: number) => {
        surface.dispatchEvent(new dom.PointerEvent(type, { bubbles: true, cancelable: true, clientX, clientY, pointerId: 1, button: 0 } as never));
    };
    try {
        // 单节点 100×100 + 四周 500 padding：scale=.1、offset=(20,0)，世界原点在小地图 (70,50)。
        await act(async () => fire("pointerdown", 70, 50));
        await act(async () => fire("pointerup", 70, 50));
        expect(navigations).toEqual([{ x: 400, y: 300, k: 1 }]);
        expect(previews).toHaveLength(0);
        expect(commits).toHaveLength(0);

        await act(async () => fire("pointerdown", 70, 50));
        await act(async () => fire("pointermove", 90, 50));
        await act(async () => fire("pointerup", 90, 50));
        expect(previews.length).toBe(1);
        expect(commits.length).toBe(1);
        expect(navigations.length).toBe(1);

        await act(async () => root.render(<Minimap {...props} locked />));
        previews.length = 0;
        commits.length = 0;
        navigations.length = 0;
        await act(async () => fire("pointerdown", 70, 50));
        await act(async () => fire("pointermove", 90, 50));
        await act(async () => fire("pointerup", 90, 50));
        expect(previews).toHaveLength(0);
        expect(commits).toHaveLength(0);
        expect(navigations).toHaveLength(0);
    } finally {
        dom.HTMLElement.prototype.getBoundingClientRect = originalRect;
        await act(async () => root.unmount());
        host.remove();
    }
});

test("300ms 分段二次缓动：前半 2t²、后半 1−2(1−t)²", () => {
    expect(canvasMinimapEase(0)).toBe(0);
    expect(canvasMinimapEase(0.25)).toBeCloseTo(0.125, 8);
    expect(canvasMinimapEase(0.5)).toBeCloseTo(0.5, 8);
    expect(canvasMinimapEase(0.75)).toBeCloseTo(0.875, 8);
    expect(canvasMinimapEase(1)).toBe(1);
    expect(canvasMinimapEase(-1)).toBe(0);
    expect(canvasMinimapEase(2)).toBe(1);
});
