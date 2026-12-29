import { expect, jest, test } from "bun:test";
import { Window } from "happy-dom";
import type { ContextMenuState, ViewportTransform } from "@/types/canvas";
import type { CanvasZoomProfile } from "@/lib/canvas/canvas-wheel";

const dom = new Window({ url: "http://localhost/canvas/fixture" });
const frames = new Map<number, FrameRequestCallback>();
let id = 0;
Object.assign(globalThis, {
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    PointerEvent: dom.PointerEvent,
    ResizeObserver: dom.ResizeObserver,
    requestAnimationFrame: (fn: FrameRequestCallback) => {
        frames.set(++id, fn);
        return id;
    },
    cancelAnimationFrame: (index: number) => frames.delete(index),
    IS_REACT_ACT_ENVIRONMENT: true,
});
const { act, useMemo, useRef, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { CanvasViewport } = await import("@/components/canvas/canvas-viewport");
const { applyCanvasLiveViewport, refineCanvasTitles, registerActiveCanvasTitle, registerCanvasScreenControl, registerCanvasTitle, setCanvasGestureActive } = await import("@/lib/canvas/canvas-live-viewport");
const { useCanvasViewportController } = await import("@/pages/canvas/use-canvas-viewport-controller");
const { startCanvasRenderSession } = await import("@/lib/canvas/canvas-render-session");
const { useCanvasProgressiveDetail, useCanvasProgressiveNodeMount } = await import("@/pages/canvas/use-canvas-progressive-node-mount");
const { CANVAS_WHEEL_GESTURE_IDLE_MS } = await import("@/lib/canvas/canvas-wheel-intent");
const { scopedLocalStorage, setActiveUserScope, getActiveUserScope } = await import("@/lib/user-scope");
const { useCanvasInteractionPreferences, readInteractionPreferences } = await import("@/components/canvas/canvas-interaction-preferences");
const { CanvasNodeType } = await import("@/types/canvas");
const initial = { x: 33, y: -18, k: 0.3 };
const size = { width: 1200, height: 800 };
const noop = () => {};
const frame = (now = performance.now()) => {
    const pending = [...frames.values()];
    frames.clear();
    pending.forEach((fn) => fn(now));
};
const idle = () =>
    act(async () => {
        await Bun.sleep(CANVAS_WHEEL_GESTURE_IDLE_MS + 45);
        frame();
        frame();
        frame();
    });

test("交互偏好隔离账号，损坏或过期的数据回退到产品默认值", async () => {
    const root = createRoot(document.createElement("div"));
    const defaults = { dotSpacing: "adaptive", zoomProfile: "auto", snapToGrid: true };
    const prefs = { dotSpacing: "sparse", zoomProfile: "sensitive", snapToGrid: false } as const;
    let settings!: ReturnType<typeof useCanvasInteractionPreferences>;
    function Settings() {
        settings = useCanvasInteractionPreferences(getActiveUserScope());
        return null;
    }
    try {
        setActiveUserScope("first");
        await act(async () => root.render(<Settings />));
        expect(readInteractionPreferences()).toEqual(defaults);
        await act(async () => settings.update(prefs));
        expect(readInteractionPreferences()).toEqual(prefs);
        const stale = settings.update;
        setActiveUserScope("second");
        stale(prefs);
        await act(async () => root.render(<Settings />));
        expect(settings).toMatchObject(defaults);
        for (const invalid of ["{", "null", JSON.stringify({ dotSpacing: "bad", zoomProfile: 50, snapToGrid: "invalid" })]) {
            scopedLocalStorage.setItem("yingce:canvas-interaction", invalid);
            expect(readInteractionPreferences()).toEqual(defaults);
        }
        setActiveUserScope("first");
        expect(readInteractionPreferences()).toEqual(prefs);
    } finally {
        await act(async () => root.unmount());
        setActiveUserScope(null);
        dom.localStorage.clear();
    }
});

async function mount(
    profile: CanvasZoomProfile,
    run: (context: {
        viewport: HTMLDivElement;
        wheel: (deltaY: number, ctrl?: boolean, target?: Element) => void;
        pointer: (type: string, x: number, id?: number, touch?: boolean, buttons?: number) => void;
        commits: ViewportTransform[];
        menu: { current: ContextMenuState | null };
        live: () => ViewportTransform;
        commands: () => ReturnType<typeof useCanvasViewportController>;
    }) => Promise<void>,
) {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    let api!: ReturnType<typeof useCanvasViewportController>;
    let live!: { current: ViewportTransform };
    const commits: ViewportTransform[] = [];
    const menu: { current: ContextMenuState | null } = { current: null };
    function Fixture() {
        const containerRef = useRef<HTMLDivElement>(null);
        const [viewport, setViewport] = useState(initial);
        live = useRef(initial);
        api = useCanvasViewportController({
            agentFocus: null,
            containerRef,
            viewportRef: live,
            size,
            nodesRef: useRef([{ id: "img", type: CanvasNodeType.Image, title: "图", width: 360, height: 240, position: { x: 0, y: 0 } }]),
            selectedNodeIdsRef: useRef(new Set<string>()),
            setSelectedNodeIds: noop,
            setSelectedConnectionId: noop,
            setContextMenu: (update) => {
                menu.current = typeof update === "function" ? update(menu.current) : update;
            },
            setDialogNodeId: noop,
            setViewport: (update) => {
                commits.push(live.current);
                setViewport(update);
            },
        });
        return (
            <CanvasViewport
                viewport={viewport}
                containerRef={containerRef}
                dotSpacing="adaptive"
                zoomProfile={profile}
                onInterruptNavigation={api.interruptNavigation}
                onViewportChange={api.handleViewportChange}
                onViewportPreviewChange={api.handleViewportPreviewChange}
            >
                <span ref={registerCanvasTitle} data-title />
                <span ref={registerActiveCanvasTitle} data-active-title />
                <svg ref={registerCanvasScreenControl} data-connections />
                <div data-canvas-no-zoom>
                    <input />
                </div>
                <div role="menu" />
            </CanvasViewport>
        );
    }
    try {
        await act(async () => root.render(<Fixture />));
        const viewport = host.querySelector<HTMLDivElement>("[data-canvas-viewport]")!;
        const captures = new Set<number>();
        viewport.setPointerCapture = (id) => {
            captures.add(id);
        };
        viewport.hasPointerCapture = (id) => captures.has(id);
        viewport.releasePointerCapture = (id) => {
            captures.delete(id);
        };
        viewport.getBoundingClientRect = () => new dom.DOMRect(56, 48, size.width, size.height) as unknown as DOMRect;
        const wheel = (deltaY: number, ctrl = false, target: Element = viewport) => {
            const event = new dom.WheelEvent("wheel", { bubbles: true, cancelable: true, deltaY, deltaX: 0, deltaMode: 0 });
            // happy-dom 的 WheelEvent 不继承 MouseEvent，需要显式补齐指针与修饰键。
            Object.assign(event, { clientX: 456, clientY: 378, metaKey: !ctrl, ctrlKey: ctrl, shiftKey: false });
            target.dispatchEvent(event as unknown as Event);
        };
        const pointer = (type: string, x: number, id = 1, touch = false, buttons = 1) => {
            viewport.dispatchEvent(new PointerEvent(type, { pointerId: id, pointerType: touch ? "touch" : "mouse", isPrimary: id === 1, clientX: x, clientY: 200, button: 0, buttons, bubbles: true, cancelable: true }));
        };
        await run({ viewport, wheel, pointer, commits, menu, live: () => live.current, commands: () => api });
    } finally {
        await act(async () => root.unmount());
        document.documentElement.classList.remove("no-motion");
        host.remove();
        frames.clear();
    }
}

for (const profile of ["standard", "sensitive", "auto"] as const) {
    test(`${profile} 拆包一致，指针世界坐标不变，空闲只提交一次`, async () => {
        for (const packets of [[-100], [-50, -50], Array(10).fill(-10), [-100, 50, 50], [-3, -4, -3]]) {
            await mount(profile, async ({ wheel, commits, live }) => {
                const pinch = packets[0] === -3;
                await act(async () => {
                    for (const delta of packets) {
                        wheel(delta, pinch);
                        frame();
                    }
                });
                expect(commits).toHaveLength(0);
                const total = packets.reduce((sum: number, value: number) => sum + value, 0);
                const scale = profile === "auto" ? 0.3 * 2 ** (-total * 0.002 * (pinch && /Mac|iPhone|iPad/.test(navigator.platform) ? 10 : 1)) : 0.3 * 1.1 ** (-total / (profile === "standard" ? 72 : 24));
                expect(live().k).toBeCloseTo(scale, 10);
                expect((400 - live().x) / live().k).toBeCloseTo((400 - initial.x) / initial.k, 8);
                expect((330 - live().y) / live().k).toBeCloseTo((330 - initial.y) / initial.k, 8);
                await idle();
                expect(commits).toEqual([live()]);
            });
        }
    });
}

test("长帧后仍等待最后一帧，新滚轮取消旧提交，隐藏页面立即落地且不重复提交", async () =>
    mount("auto", async ({ viewport, commits, wheel, live }) => {
        await act(async () => {
            wheel(-120);
            await Bun.sleep(CANVAS_WHEEL_GESTURE_IDLE_MS + 45);
            frame();
        });
        expect(commits).toHaveLength(0);
        expect(viewport.dataset.canvasViewportInteracting).toBe("true");
        await act(async () => {
            wheel(-60);
            frame();
            frame();
        });
        expect(commits).toHaveLength(0);
        const last = live();
        await act(async () => {
            window.dispatchEvent(new Event("pagehide"));
        });
        expect(commits).toEqual([last]);
        expect(viewport.dataset.canvasViewportInteracting).toBeUndefined();
        await idle();
        expect(commits).toEqual([last]);
    }));

test("倍率输入失焦后同一按下事件接管画布，保留新倍率并只提交一次", async () =>
    mount("auto", async ({ viewport, commands, commits, live }) => {
        await act(async () => {
            commands().setZoomScale(2.1, "live");
            const layer = viewport.querySelector<SVGSVGElement>("[data-connections]")!;
            const inverse = Number(layer.style.getPropertyValue("--canvas-control-inverse-scale"));
            expect(8 * inverse * live().k).toBeCloseTo(8, 8);
            commands().interruptNavigation();
        });
        await idle();
        expect(live().k).toBe(2.1);
        expect(commits).toEqual([live()]);
        expect(viewport.dataset.canvasViewportInteracting).not.toBe("true");
    }));

test("相机提交保留右键与双击菜单的世界锚点", async () =>
    mount("auto", async ({ menu, commands }) => {
        for (const createOpen of [false, true]) {
            const start = { type: "canvas" as const, x: 240, y: 320, createOpen, position: { x: 100, y: 210 } };
            menu.current = start;
            await act(async () => commands().handleViewportChange({ x: 36, y: 75, k: 0.7 }));
            expect(menu.current).toBe(start);
        }
    }));

test("浮层和输入框不改变视口，滚轮紧接适屏后旧帧不可再提交", async () =>
    mount("standard", async ({ viewport, commands, live, commits, wheel }) => {
        await act(async () => {
            for (const el of viewport.querySelectorAll("input,[role=menu],[data-canvas-no-zoom]")) wheel(-100, true, el);
            frame();
        });
        await idle();
        expect(commits).toHaveLength(0);
        await act(async () => {
            wheel(-30);
            expect(live().k).toBeGreaterThan(initial.k);
            commands().fitCanvasContent();
            frame(performance.now() + 301);
        });
        await idle();
        expect(live()).toEqual({ x: 420, y: 280, k: 1 });
        expect(commits).toEqual([live()]);
        expect(viewport.dataset.canvasViewportInteracting).not.toBe("true");
    }));

async function withViewClock(run: (advance: (ms: number) => void) => Promise<void>) {
    const original = { setTimeout: window.setTimeout, clearTimeout: window.clearTimeout };
    const clock = jest.useFakeTimers();
    Object.assign(window, { setTimeout, clearTimeout });
    try {
        await run((ms) => clock.advanceTimersByTime(ms));
    } finally {
        Object.assign(window, original);
        clock.useRealTimers();
        frames.clear();
    }
}

test("重采样与精化独立计时，连续输入延后精化，提交不重复排程，销毁取消剩余工作", async () =>
    withViewClock(async (advance) => {
        const viewport = document.createElement("div");
        document.body.append(viewport);
        Object.defineProperties(viewport, { clientWidth: { value: 1200 }, clientHeight: { value: 800 } });
        const events: string[] = [];
        const session = startCanvasRenderSession(viewport, { resample: () => events.push("resample"), refine: () => events.push("refine"), changeTier: () => events.push("tier") });
        try {
            setCanvasGestureActive(viewport, "canvasViewportInteracting", true);
            session.preview(true);
            advance(99);
            expect(events).toEqual([]);
            advance(1);
            expect(events).toEqual(["resample"]);
            session.preview(false);
            advance(119);
            expect(events).toEqual(["resample"]);
            advance(1);
            expect(events).toEqual(["resample", "refine"]);
            setCanvasGestureActive(viewport, "canvasViewportInteracting", false);
            advance(181);
            expect(events).toHaveLength(2);
            setCanvasGestureActive(viewport, "canvasViewportInteracting", true);
            session.preview(true);
            advance(60);
            setCanvasGestureActive(viewport, "canvasViewportInteracting", false);
            advance(60);
            expect(events).toEqual(["resample", "refine", "refine"]);
            setCanvasGestureActive(viewport, "canvasViewportInteracting", true);
            session.preview(true);
        } finally {
            session.dispose();
            viewport.remove();
        }
        advance(500);
        expect(events).toHaveLength(3);
    }));

test("分帧恢复控件时优先中心、单选和状态变更，手势中暂停，卸载取消", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const containerRef = { current: host };
    const view = { left: 0, right: 1300, top: 0, bottom: 300 };
    const nodes = Array.from({ length: 13 }, (_, i) => ({ id: String(i), type: CanvasNodeType.Image, title: String(i), position: { x: i * 100, y: 100 }, width: 100, height: 100, metadata: { storageKey: "resource:" + i } }));
    const compact = new Map(nodes.map((node) => [node.id, "compact" as const]));
    const full = new Map(nodes.map((node) => [node.id, "full" as const]));
    const priority = new Set(["0"]);
    function TestLayer({ zoom, selecting }: { zoom: boolean; selecting?: boolean }) {
        const candidates = useMemo(() => (zoom ? nodes.map((node) => (node.id === "1" ? { ...node, metadata: { ...node.metadata, status: "error" as const } } : node)) : nodes), [zoom]);
        const levels = useCanvasProgressiveDetail(candidates, zoom ? full : compact, priority, view, containerRef, selecting);
        return (
            <span>
                {nodes
                    .filter(({ id }) => levels.get(id) === "full")
                    .map(({ id }) => id)
                    .join(",")}
            </span>
        );
    }
    try {
        await act(async () => root.render(<TestLayer zoom={false} />));
        setCanvasGestureActive(host, "canvasViewportInteracting", true);
        await act(async () => root.render(<TestLayer zoom />));
        await act(async () => frame());
        expect(host.textContent).toBe("0,1");
        await act(async () => root.render(<TestLayer zoom selecting />));
        setCanvasGestureActive(host, "canvasViewportInteracting", false);
        await act(async () => frame());
        expect(host.textContent).toBe("0,1");
        await act(async () => root.render(<TestLayer zoom />));
        await act(async () => frame());
        const first = host.textContent!.split(",");
        expect(first).toContain("6");
        expect(first).not.toContain("12");
        setCanvasGestureActive(host, "canvasNodeDragging", true);
        await act(async () => frame());
        expect(host.textContent).toBe(first.join(","));
        setCanvasGestureActive(host, "canvasNodeDragging", false);
        for (let i = 0; i < 6; i++) await act(async () => frame());
        expect(host.textContent).toBe(nodes.map(({ id }) => id).join(","));
        await act(async () => root.render(<TestLayer zoom={false} />));
        await act(async () => root.render(<TestLayer zoom />));
        expect(frames.size).toBeGreaterThan(0);
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
    expect(frames.size).toBe(0);
});

test("分帧预取暂停并续载，已挂载节点不挤占新一帧的名额，屏内项即时可用", async () =>
    withViewClock(async (advance) => {
        const host = document.createElement("div");
        document.body.append(host);
        const root = createRoot(host);
        const containerRef = { current: host };
        const nodes = Array.from({ length: 10 }, (_, i) => ({ id: String(i), type: CanvasNodeType.Image, title: String(i), position: { x: i * 200, y: 100 }, width: 120, height: 80 }));
        const view = { left: 0, right: 150, top: 0, bottom: 300 };
        const immediate = new Set(["0"]);
        function TestLayer({ count, ids }: { count: number; ids: Set<string> }) {
            const candidates = useMemo(() => nodes.slice(0, count), [count]);
            const mounted = useCanvasProgressiveNodeMount(candidates, ids, view, containerRef);
            return <span>{mounted.map((node) => node.id).join("")}</span>;
        }
        const tick = async (ms: number) =>
            act(async () => {
                advance(ms);
                frame();
            });
        try {
            await act(async () => root.render(<TestLayer count={5} ids={immediate} />));
            expect(host.textContent).toBe("0");
            setCanvasGestureActive(host, "canvasNodeDragging", true);
            await tick(500);
            expect(host.textContent).toBe("0");
            setCanvasGestureActive(host, "canvasNodeDragging", false);
            await tick(119);
            expect(host.textContent).toBe("0");
            await tick(1);
            expect(host.textContent).toBe("01234");
            await act(async () => root.render(<TestLayer count={10} ids={new Set(["9"])} />));
            expect(host.textContent).toBe("012349");
            await tick(1);
            expect(host.textContent).toBe("0123456789");
            await act(async () => root.render(<TestLayer count={2} ids={immediate} />));
            expect(host.textContent).toBe("01");
        } finally {
            await act(async () => root.unmount());
            host.remove();
        }
    }));

test("缩放时仅当前操作的标题与连线控件实时反向补偿，其余标题在精化或提交时同步", async () =>
    mount("auto", async ({ viewport }) => {
        const scale = (selector: string, prop = "--canvas-title-scale") => Number(viewport.querySelector<HTMLElement>(selector)!.style.getPropertyValue(prop));
        applyCanvasLiveViewport(viewport, { ...initial, k: 0.5 });
        setCanvasGestureActive(viewport, "canvasViewportInteracting", true);
        for (const k of [0.6, 0.72, 0.8]) {
            applyCanvasLiveViewport(viewport, { ...initial, k });
            expect(scale("[data-title]")).toBe(2);
            expect(scale("[data-active-title]")).toBeCloseTo(1 / k);
            expect(scale("[data-connections]", "--canvas-control-inverse-scale")).toBeCloseTo(1 / k);
        }
        refineCanvasTitles(viewport, 0.8);
        expect(scale("[data-title]")).toBeCloseTo(1.25);
        expect(viewport.dataset.canvasViewportInteracting).toBe("true");
        applyCanvasLiveViewport(viewport, { ...initial, k: 8 });
        expect(scale("[data-title]")).toBeCloseTo(0.125);
        applyCanvasLiveViewport(viewport, { ...initial, k: 0.05 });
        expect(scale("[data-title]")).toBeCloseTo(2);
        setCanvasGestureActive(viewport, "canvasViewportInteracting", false);
        applyCanvasLiveViewport(viewport, { ...initial, k: 1.25 });
        expect(scale("[data-title]")).toBeCloseTo(0.8);
        expect(scale("[data-active-title]")).toBeCloseTo(0.8);
    }));

test("自适应点阵在合成期间保持精确屏幕间距，停手后恢复实际点径和尺寸", async () =>
    mount("auto", async ({ viewport }) => {
        const grid = viewport.querySelector<HTMLElement>("[data-canvas-grid-layer]")!;
        applyCanvasLiveViewport(viewport, { ...initial, k: 0.38 });
        setCanvasGestureActive(viewport, "canvasViewportInteracting", true);
        for (const k of [0.39, 0.41, 0.37, 1.5, 8, 0.05, 0.1, 0.24]) {
            applyCanvasLiveViewport(viewport, { ...initial, k });
            const factor = Number(grid.style.transform.match(/scale\(([^)]+)\)/)?.[1] ?? 1);
            expect(factor).toBeGreaterThanOrEqual(0.875);
            expect(parseFloat(grid.style.backgroundSize) * factor).toBeCloseTo(k * Math.min(80, Math.max(16, Math.round(16 / k))), 4);
            expect(Math.abs(parseFloat(grid.style.getPropertyValue("--canvas-dot-radius")) * factor - k / 2)).toBeLessThanOrEqual(0.08);
            if (k === 0.39) expect(parseFloat(grid.style.backgroundSize)).toBeCloseTo(15.96);
        }
        setCanvasGestureActive(viewport, "canvasViewportInteracting", false);
        applyCanvasLiveViewport(viewport, { ...initial, k: 0.41 });
        expect(grid.style.transform).not.toContain("scale(");
        expect(parseFloat(grid.style.getPropertyValue("--canvas-dot-radius"))).toBeCloseTo(0.205);
    }));

test("减弱动效、标题投影、自适应点距和极限倍率", async () =>
    mount("auto", async ({ viewport, commands, live }) => {
        document.documentElement.classList.add("no-motion");
        for (const [scale, expected, spacing, title] of [
            [0, 0.05, 4, 1.3],
            [0.25, 0.25, 16, 6.5],
            [0.38, 0.38, 15.96, 9.88],
            [0.5, 0.5, 16, 13],
            [1, 1, 16, 13],
            [9, 8, 128, 13],
        ]) {
            await act(async () => commands().setZoomScale(scale));
            expect(live().k).toBe(expected);
            const grid = viewport.querySelector<HTMLElement>("[data-canvas-grid-layer]")!;
            expect(parseFloat(grid.style.backgroundSize)).toBeCloseTo(spacing);
            const inverse = viewport.querySelector<HTMLElement>("[data-title]")!.style.getPropertyValue("--canvas-title-scale");
            expect(13 * Number(inverse) * expected).toBeCloseTo(title);
        }
    }));

test("失焦、取消回到起点，丢捕获只结束一次，双指开始通知其他手势", async () =>
    mount("standard", async ({ viewport, pointer, live, commits }) => {
        let pinches = 0;
        viewport.addEventListener("canvas:pinch-start", () => {
            pinches++;
        });
        for (const reason of ["blur", "pointercancel", "pinch"]) {
            await act(async () => {
                const touch = reason === "pinch";
                pointer("pointerdown", 250, 1, touch);
                if (touch) pointer("pointerdown", 350, 2, true);
                pointer("pointermove", 200, 1, touch);
                frame();
            });
            expect(live()).not.toEqual(initial);
            await act(async () => {
                if (reason === "blur") window.dispatchEvent(new Event("blur"));
                else pointer("pointercancel", 200, 1, reason === "pinch", 0);
                frame();
            });
            expect(live()).toEqual(initial);
            expect(viewport.hasPointerCapture(1)).toBe(false);
            expect(commits).toHaveLength(0);
        }
        expect(pinches).toBe(1);
        await act(async () => {
            pointer("pointerdown", 100);
            pointer("pointermove", 119);
            pointer("lostpointercapture", 119, 1, false, 0);
            pointer("pointerup", 119, 1, false, 0);
            frame();
        });
        expect(commits).toEqual([{ ...initial, x: initial.x + 19 }]);
    }));

test("双指抬起其一时释放双方，适屏接手后旧指针不再写回", async () =>
    mount("standard", async ({ viewport, commands, pointer, live, commits }) => {
        await act(async () => {
            pointer("pointerdown", 250, 1, true);
            pointer("pointerdown", 350, 2, true);
            pointer("pointermove", 200, 1, true);
            pointer("pointerup", 200, 1, true, 0);
            pointer("pointermove", 500, 2, true);
            pointer("pointerup", 500, 2, true, 0);
            frame();
        });
        expect(viewport.hasPointerCapture(1)).toBe(false);
        expect(viewport.hasPointerCapture(2)).toBe(false);
        expect(live().k).toBeCloseTo(0.45);
        expect(commits).toHaveLength(1);
        await act(async () => {
            pointer("pointerdown", 100);
            pointer("pointermove", 110);
            commands().fitCanvasContent();
            pointer("pointermove", 170);
            pointer("pointerup", 170, 1, false, 0);
            frame(performance.now() + 301);
        });
        expect(viewport.hasPointerCapture(1)).toBe(false);
        expect(commits).toHaveLength(2);
        expect(live()).toEqual({ x: 420, y: 280, k: 1 });
    }));
