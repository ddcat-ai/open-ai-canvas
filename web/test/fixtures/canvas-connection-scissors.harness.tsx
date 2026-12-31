import { afterAll, expect, jest, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/" });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    DOMPoint: dom.DOMPoint,
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const reducedMotion = Object.assign(new dom.EventTarget(), { matches: false });
(dom as unknown as { matchMedia: () => unknown }).matchMedia = () => reducedMotion;
const { act, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { ConnectionPath } = await import("../../src/components/canvas/canvas-connections");
const { CanvasNodeType } = await import("../../src/types/canvas");

afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, value] of originals) {
        if (value) Object.defineProperty(globalThis, key, value);
        else Reflect.deleteProperty(globalThis, key);
    }
});

test("M04 scissors cancellation and delayed exit keep the completed button inert", async () => {
    const clock = jest.useFakeTimers();
    clock.setSystemTime(0);
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const from = { id: "from", title: "from", type: CanvasNodeType.Text, position: { x: 0, y: 0 }, width: 100, height: 100 };
    const to = { ...from, id: "to", position: { x: 300, y: 0 } };
    const connection = { id: "edge", fromNodeId: "from", toNodeId: "to" };
    let deleted = 0;
    function Harness() {
        const [selected, setSelected] = useState(false);
        return (
            <svg>
                <ConnectionPath connection={connection} from={from} to={to} active={false} selected={selected} visualMode="hover-only" onSelect={() => setSelected(true)} onDelete={() => (deleted += 1)} />
            </svg>
        );
    }
    try {
        await act(async () => root.render(<Harness />));
        const svg = host.querySelector("svg")!;
        Object.defineProperty(svg, "getScreenCTM", { value: () => ({ inverse: () => ({}) }) });
        (dom as unknown as { DOMPoint: typeof DOMPoint }).DOMPoint = class {
            constructor(
                public x: number,
                public y: number,
            ) {}
            matrixTransform() {
                return this;
            }
        } as unknown as typeof DOMPoint;
        const hit = host.querySelector('[data-connection-id="edge"]')!;
        const move = async (target: Element, x: number, y: number) => act(async () => target.dispatchEvent(new dom.PointerEvent("pointermove", { bubbles: true, pointerType: "mouse", pointerId: 1, clientX: x, clientY: y })));
        // React synthesizes pointerenter/leave from pointerover/out and relatedTarget.
        const leave = async (target: Element, x: number, y: number) => act(async () => target.dispatchEvent(new dom.PointerEvent("pointerout", { bubbles: true, relatedTarget: host, pointerType: "mouse", pointerId: 1, clientX: x, clientY: y })));
        await move(hit, 150, 50);
        await act(async () => hit.dispatchEvent(new dom.MouseEvent("click", { bubbles: true, clientX: 150, clientY: 50 })));
        const button = () => host.querySelector<SVGGElement>("[data-connection-scissors]")!;
        expect(button()).not.toBeNull();
        expect(button().dataset.connectionScissorsExit).toBe("enter");
        await leave(button(), 150, 50);
        clock.advanceTimersByTime(100);
        await move(button(), 150, 50);
        clock.advanceTimersByTime(140);
        await act(async () => {});
        expect(button().dataset.connectionScissorsExit).toBe("enter");
        await leave(button(), 150, 50);
        clock.advanceTimersByTime(80);
        await act(async () => {});
        expect(button().dataset.connectionScissorsExit).toBe("enter");
        clock.advanceTimersByTime(40);
        await act(async () => {});
        expect(button().dataset.connectionScissorsExit).toBe("exit");
        expect(button().style.pointerEvents).toBe("none");
        await act(async () => button().dispatchEvent(new dom.MouseEvent("click", { bubbles: true })));
        expect(deleted).toBe(0);
        clock.advanceTimersByTime(149);
        await act(async () => {});
        // Completion unmounts the hit target, so it cannot be clicked or tabbed.
        expect(button()).not.toBeNull();
        expect(button().style.pointerEvents).toBe("none");
        clock.advanceTimersByTime(1);
        await act(async () => {});
        expect(button()).toBeNull();
        expect(deleted).toBe(0);
    } finally {
        await act(async () => root.unmount());
        clock.useRealTimers();
        host.remove();
    }
});

test("大量选中时连线保持静态描边，悬停单条仍显示流光和剪刀", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const from = { id: "from", title: "from", type: CanvasNodeType.Text, position: { x: 0, y: 0 }, width: 100, height: 100 };
    const to = { ...from, id: "to", position: { x: 300, y: 0 } };
    const deleted: string[] = [];
    try {
        await act(async () => {
            root.render(
                <svg>
                    {["a", "b"].map((id) => (
                        <ConnectionPath key={id} connection={{ id, fromNodeId: from.id, toNodeId: to.id }} from={from} to={to} active selected visualMode="bulk" onSelect={() => {}} onDelete={(key) => deleted.push(key)} />
                    ))}
                </svg>,
            );
        });
        expect(host.querySelectorAll(".canvas-connection-visible")).toHaveLength(2);
        expect(host.querySelectorAll("[data-connection-beam]")).toHaveLength(0);
        Object.defineProperty(host.querySelector("svg")!, "getScreenCTM", { value: () => ({ inverse: () => ({}) }) });
        const hit = host.querySelector('[data-connection-id="b"]')!;
        await act(async () => {
            hit.dispatchEvent(new dom.PointerEvent("pointermove", { bubbles: true, pointerType: "mouse", clientX: 150, clientY: 50 }));
        });
        expect(host.querySelectorAll("[data-connection-beam]")).toHaveLength(1);
        const scissors = host.querySelector("[data-connection-scissors]")!;
        await act(async () => {
            scissors.dispatchEvent(new dom.MouseEvent("click", { bubbles: true }));
        });
        expect(deleted).toEqual(["b"]);
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});

test("生成入边在悬停退出后继续流动，并随动画预算和减少动态效果切换", async () => {
    const host = document.createElement("div");
    const root = createRoot(host);
    const from = { id: "source", title: "source", type: CanvasNodeType.Text, position: { x: 0, y: 0 }, width: 100, height: 100 };
    const to = { ...from, id: "target", position: { x: 300, y: 0 }, metadata: { status: "loading" as const } };
    const connection = { id: "input", fromNodeId: from.id, toNodeId: to.id };
    const onSelect = () => {};
    const render = (mode?: "animated" | "static", delayMs = 0) =>
        act(async () => {
            root.render(
                <svg>
                    <ConnectionPath connection={connection} from={from} to={to} active={false} visualMode="bulk" generationFlow={mode && { mode, delayMs }} onSelect={onSelect} />
                </svg>,
            );
        });
    try {
        await render();
        const hit = host.querySelector("[data-connection-id]")!;
        const beam = host.querySelector("[data-connection-beam]");
        expect(beam).not.toBeNull();
        await act(async () => hit.dispatchEvent(new dom.MouseEvent("mouseover", { bubbles: true })));
        expect(host.querySelectorAll("[data-connection-beam]")).toHaveLength(1);
        expect(beam!.classList.contains("canvas-connection-flow-persistent")).toBe(true);
        await act(async () => hit.dispatchEvent(new dom.MouseEvent("mouseout", { bubbles: true, relatedTarget: host })));
        expect(host.querySelector("[data-connection-beam]")).toBe(beam);
        expect(beam!.classList.contains("canvas-connection-flow-persistent")).toBe(false);
        await render("static");
        expect(host.querySelector("[data-connection-beam]")).toBeNull();
        expect(host.querySelector(".canvas-connection-visible")).not.toBeNull();
        await render("animated");
        expect(host.querySelector("[data-connection-beam]")).not.toBeNull();
        await render("animated", -800);
        expect(host.querySelector<SVGGElement>("[data-connection-beam]")?.style.animationDelay).toBe("-800ms");
        reducedMotion.matches = true;
        await act(async () => reducedMotion.dispatchEvent(new dom.Event("change")));
        expect(host.querySelector("[data-connection-beam]")).toBeNull();
        expect(host.querySelector(".canvas-connection-visible")).not.toBeNull();
    } finally {
        await act(async () => root.unmount());
        reducedMotion.matches = false;
    }
});

test("连线在父层更新后使用最新的选择、菜单和删除回调并传递自己的 ID", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const from = { id: "from", title: "from", type: CanvasNodeType.Text, position: { x: 0, y: 0 }, width: 100, height: 100 };
    const to = { ...from, id: "to", position: { x: 300, y: 0 } };
    const connection = { id: "edge-2", fromNodeId: "from", toNodeId: "to" };
    const calls: string[] = [];
    const onDelete = (id: string) => calls.push(`delete ${id}`);
    const render = (label: string, selected = false) =>
        act(async () => {
            root.render(
                <svg>
                    <ConnectionPath connection={connection} from={from} to={to} active={false} selected={selected} onSelect={(id) => calls.push(`${label} select ${id}`)} onContextMenu={(_, id) => calls.push(`${label} menu ${id}`)} onDelete={onDelete} />
                </svg>,
            );
        });
    try {
        await render("old");
        const hit = host.querySelector('[data-connection-id="edge-2"]')!;
        Object.defineProperty(host.querySelector("svg")!, "getScreenCTM", { value: () => null });
        await render("new");
        const fire = (type: string) =>
            act(async () => {
                hit.dispatchEvent(new dom.MouseEvent(type, { bubbles: true }));
            });
        await fire("contextmenu");
        await fire("click");
        await render("new", true);
        await fire("click");
        expect(calls).toEqual(["new menu edge-2", "new select edge-2", "delete edge-2"]);
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});
