import { expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { CanvasNodeData, ViewportTransform } from "@/types/canvas";

const dom = new Window({ url: "http://localhost/canvas/test" });
let frameId = 0;
const frames = new Map<number, FrameRequestCallback>();
Object.assign(globalThis, {
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    Element: dom.Element,
    HTMLElement: dom.HTMLElement,
    Node: dom.Node,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    MouseEvent: dom.MouseEvent,
    ResizeObserver: dom.ResizeObserver,
    requestAnimationFrame: (callback: FrameRequestCallback) => {
        frames.set(++frameId, callback);
        return frameId;
    },
    cancelAnimationFrame: (id: number) => frames.delete(id),
    IS_REACT_ACT_ENVIRONMENT: true,
});
const { act, useLayoutEffect, useRef, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { CanvasViewport } = await import("@/components/canvas/canvas-viewport");
const { useCanvasSelectionController } = await import("@/pages/canvas/use-canvas-selection-controller");
const { useCanvasNodeEvent } = await import("@/components/canvas/canvas-node-action-context");
const { subscribeCanvasEdgeSelectionPreview, subscribeCanvasNodeDragPreview, observeCanvasGestureActive, setCanvasGestureActive, applyCanvasLiveViewport } = await import("@/lib/canvas/canvas-live-viewport");
const { CanvasGestureRenderWindow } = await import("@/pages/canvas/canvas-gesture-render-window");
const { buildCanvasSpatialIndex, canvasNodeBounds } = await import("@/lib/canvas/canvas-spatial-index");
const { CanvasNodeType } = await import("@/types/canvas");
const noop = () => {};

test("节点事件保留入口，只调用最新提交的处理函数且卸载后失效", async () => {
    const root = createRoot(document.createElement("div"));
    const calls: string[] = [];
    const node: CanvasNodeData = { id: "n", type: CanvasNodeType.Text, title: "镜头", position: { x: 0, y: 0 }, width: 100, height: 80 };
    const handlers: Array<(node: CanvasNodeData) => void> = [];
    function Harness({ label }: { label: string }) {
        const invoke = useCanvasNodeEvent((item) => calls.push(label + item.id));
        useLayoutEffect(() => {
            handlers.push(invoke);
            invoke(node);
        });
        return null;
    }
    await act(async () => root.render(<Harness label="a" />));
    await act(async () => root.render(<Harness label="b" />));
    expect(handlers[1]).toBe(handlers[0]);
    handlers[0](node);
    await act(async () => root.unmount());
    handlers[0](node);
    expect(calls).toEqual(["an", "bn", "bn"]);
});

test("仅框中连线时，松手清除旧单选不会抹掉已预览的多选连线", async () => {
    const nodes: CanvasNodeData[] = [100, 400].map((x) => ({ id: String(x), type: CanvasNodeType.Text, title: "镜头", position: { x, y: 100 }, width: 100, height: 80 }));
    const edges = { current: new Set<string>() };
    const selectedNodes = { current: new Set<string>() };
    const previews: (string[] | null)[] = [];
    let writes = 0;
    function Harness() {
        const containerRef = useRef<HTMLDivElement>(null);
        const controller = useCanvasSelectionController({
            containerRef,
            nodesRef: useRef(nodes),
            viewportRef: useRef({ x: 0, y: 0, k: 1 }),
            selectedNodeIdsRef: selectedNodes,
            historyPausedRef: useRef(false),
            screenToCanvas: (x, y) => ({ x, y }),
            setNodes: noop,
            setSelectedNodeIds: noop,
            setSelectedConnectionId: () => {
                edges.current = new Set();
            },
            connectionsRef: useRef([{ id: "edge", fromNodeId: "100", toNodeId: "400" }]),
            selectedConnectionIdsRef: edges,
            setSelectedConnectionIds: () => writes++,
            cancelPendingConnectionCreate: noop,
            onCanvasSelectionStart: noop,
            onNodeInteractionStart: noop,
            onNodeClick: noop,
            onDeselect: noop,
        });
        return <div ref={containerRef} data-canvas-viewport onPointerDown={controller.handleCanvasMouseDown} />;
    }
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    try {
        await act(async () => root.render(<Harness />));
        const viewport = host.firstElementChild as HTMLDivElement;
        const stop = subscribeCanvasEdgeSelectionPreview(viewport, (ids) => previews.push(ids ? [...ids] : null));
        for (const type of ["pointerdown", "pointermove", "pointermove", "pointercancel", "pointerdown", "pointermove", "pointerup"]) {
            await act(async () => {
                const start = type === "pointerdown";
                viewport.dispatchEvent(
                    new dom.PointerEvent(type, { pointerId: 1, isPrimary: true, pointerType: "mouse", button: 0, buttons: type === "pointerup" ? 0 : 1, bubbles: true, clientX: start ? 260 : 340, clientY: start ? 110 : 170 }) as unknown as Event,
                );
                const pending = [...frames.values()];
                frames.clear();
                pending.forEach((callback) => callback(performance.now()));
            });
            if (type === "pointermove") expect(previews.at(-1)).toEqual(["edge"]);
            if (type === "pointercancel") expect(previews.at(-1)).toBeNull();
            expect(writes).toBe(type === "pointerup" ? 1 : 0);
            expect([...edges.current]).toEqual(type === "pointerup" ? ["edge"] : []);
        }
        expect(previews).toEqual([["edge"], null, ["edge"], null]);
        const point = (type: string, x: number, y: number, modifiers: PointerEventInit = {}) =>
            act(async () => {
                viewport.dispatchEvent(new dom.PointerEvent(type, { pointerId: 1, isPrimary: true, pointerType: "mouse", button: 0, buttons: type === "pointerup" ? 0 : 1, bubbles: true, clientX: x, clientY: y, ...modifiers }) as unknown as Event);
                const pending = [...frames.values()];
                frames.clear();
                pending.forEach((callback) => callback(performance.now()));
            });
        await point("pointerdown", 260, 110, { ctrlKey: true });
        await point("pointermove", 340, 170);
        expect(previews.at(-1)).toEqual([]);
        expect([...edges.current]).toEqual(["edge"]);
        await point("pointercancel", 340, 170);
        expect([...edges.current]).toEqual(["edge"]);
        expect(writes).toBe(1);
        await point("pointerdown", 260, 110, { altKey: true });
        await point("pointermove", 340, 170);
        await point("pointerup", 340, 170);
        expect(edges.current.size).toBe(0);
        // 松手的坐标可以先于下一帧到达。最终框到节点时，不能把上一帧的连线一同选中。
        await point("pointerdown", 260, 80);
        await point("pointermove", 340, 170);
        expect(previews.at(-1)).toEqual(["edge"]);
        await point("pointerup", 520, 220);
        expect([...selectedNodes.current]).toEqual(["400"]);
        expect(edges.current.size).toBe(0);
        stop();
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});

test("触摸拖动只接收所属指针，第二指取消拖动且不打开编辑面板", async () => {
    const nodes: CanvasNodeData[] = [{ id: "touch", type: CanvasNodeType.Text, title: "文本", position: { x: 100, y: 100 }, width: 100, height: 80 }];
    let written = nodes;
    let opened = 0;
    function Harness() {
        const containerRef = useRef<HTMLDivElement>(null);
        const controller = useCanvasSelectionController({
            containerRef,
            nodesRef: useRef(nodes),
            viewportRef: useRef({ x: 0, y: 0, k: 1 }),
            selectedNodeIdsRef: useRef(new Set<string>()),
            historyPausedRef: useRef(false),
            screenToCanvas: (x, y) => ({ x, y }),
            setNodes: (update) => {
                written = typeof update === "function" ? update(nodes) : update;
            },
            setSelectedNodeIds: noop,
            setSelectedConnectionId: noop,
            connectionsRef: useRef([]),
            selectedConnectionIdsRef: useRef(new Set<string>()),
            setSelectedConnectionIds: noop,
            cancelPendingConnectionCreate: noop,
            onCanvasSelectionStart: noop,
            onNodeInteractionStart: noop,
            onNodeClick: () => {
                opened++;
            },
            onDeselect: noop,
        });
        return (
            <div ref={containerRef} data-canvas-viewport>
                <div data-node-id="touch" onPointerDown={(event) => controller.handleNodeMouseDown(event, "touch")} />
            </div>
        );
    }
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    try {
        await act(async () => root.render(<Harness />));
        const node = host.querySelector<HTMLElement>("[data-node-id]")!;
        node.setPointerCapture = noop;
        const pointer = (target: EventTarget, type: string, id: number, x: number, y: number) =>
            act(async () => {
                target.dispatchEvent(new dom.PointerEvent(type, { bubbles: true, cancelable: true, button: 0, pointerType: "touch", pointerId: id, isPrimary: id === 1, clientX: x, clientY: y }) as unknown as Event);
                const pending = [...frames.values()];
                frames.clear();
                pending.forEach((callback) => callback(performance.now()));
            });
        await pointer(node, "pointerdown", 1, 110, 110);
        const initialTranslate = node.style.translate;
        await pointer(window, "pointermove", 2, 900, 900);
        expect(node.style.translate).toBe(initialTranslate);
        await pointer(window, "pointermove", 1, 150, 170);
        await pointer(window, "pointerup", 1, 150, 170);
        expect(written[0].position).toEqual({ x: 140, y: 160 });
        expect(opened).toBe(0);
        await pointer(node, "pointerdown", 1, 110, 110);
        await pointer(window, "pointerdown", 2, 200, 200);
        await pointer(window, "pointermove", 1, 700, 700);
        expect(host.querySelector<HTMLElement>("[data-canvas-viewport]")!.dataset.canvasNodeDragging).toBeUndefined();
        expect(opened).toBe(0);
    } finally {
        await act(async () => root.unmount());
        host.remove();
        frames.clear();
    }
});
// happy-dom 的 WheelEvent 未初始化 MouseEvent 坐标，显式补齐浏览器会提供的字段。
function wheelAt(point: { x: number; y: number }, deltaY: number) {
    const event = new dom.WheelEvent("wheel", { bubbles: true, cancelable: true, deltaY });
    Object.defineProperties(event, { clientX: { value: point.x }, clientY: { value: point.y }, ctrlKey: { value: true } });
    return event;
}

test("跨吸附线时只刷新绘制预览，松手提交最后的位置并清理手势", async () => {
    const nodes: CanvasNodeData[] = [100, 400].map((left) => ({ id: `node-${left}`, type: CanvasNodeType.Text, title: "镜头", position: { x: left, y: 100 }, width: 100, height: 80, metadata: {} }));
    let commits = 0;
    let written: CanvasNodeData[] | undefined;
    const guides: Array<number | undefined> = [];
    const activity: boolean[] = [];
    function Harness() {
        const containerRef = useRef<HTMLDivElement>(null);
        const controller = useCanvasSelectionController({
            containerRef,
            nodesRef: useRef(nodes),
            viewportRef: useRef({ x: 0, y: 0, k: 1 }),
            selectedNodeIdsRef: useRef(new Set<string>()),
            historyPausedRef: useRef(false),
            screenToCanvas: (x, y) => ({ x, y }),
            setNodes: (update) => {
                written = typeof update === "function" ? update(nodes) : update;
            },
            setSelectedNodeIds: noop,
            setSelectedConnectionId: noop,
            connectionsRef: useRef([]),
            selectedConnectionIdsRef: useRef(new Set<string>()),
            setSelectedConnectionIds: noop,
            cancelPendingConnectionCreate: noop,
            onCanvasSelectionStart: noop,
            onNodeInteractionStart: noop,
            onNodeClick: noop,
            onDeselect: noop,
        });
        useLayoutEffect(() => {
            commits++;
        });
        useLayoutEffect(() => subscribeCanvasNodeDragPreview(containerRef.current!, (preview) => guides.push(preview?.guides?.vertical)), []);
        return (
            <div ref={containerRef} data-canvas-viewport>
                <div data-node-id="node-100" style={{ width: 100, height: 80 }} onMouseDown={(event) => controller.handleNodeMouseDown(event, "node-100")} />
            </div>
        );
    }
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const stop = observeCanvasGestureActive(document, (active) => activity.push(active));
    try {
        await act(async () => root.render(<Harness />));
        const node = host.querySelector<HTMLElement>("[data-node-id]")!;
        await act(async () => node.dispatchEvent(new dom.MouseEvent("mousedown", { bubbles: true, button: 0, clientX: 140, clientY: 140 })));
        const afterDown = commits;
        const flush = () => {
            const pending = [...frames.values()];
            frames.clear();
            pending.forEach((callback) => callback(performance.now()));
        };
        // At 332 the right edge is 392 (exactly 8 off); 441 moves it to 492, 468 returns to 400.
        for (const clientX of [332, 441, 468, 443]) {
            await act(async () => {
                window.dispatchEvent(new dom.MouseEvent("mousemove", { clientX, clientY: 177 }));
                flush();
            });
        }
        expect(guides.slice(-4)).toEqual([undefined, 400, undefined, 400]);
        expect(commits).toBe(afterDown + 1);
        const [previewX, previewY] = node.style.translate.split(" ").map(parseFloat);
        expect(previewX).toBeCloseTo(300);
        expect(previewY).toBeCloseTo(40);
        expect(node.dataset.canvasNodeDragging).toBeUndefined();
        await act(async () => window.dispatchEvent(new dom.MouseEvent("mouseup", { clientX: 443, clientY: 177 })));
        await act(async () => flush());
        // Source (100,100), pointer delta (303,37). Nearby target midline is 450; snapped dx is 300.
        expect(written?.[0].position).toEqual({ x: 400, y: 140 });
        expect(node.style.translate).toBe("");
        expect(activity).toEqual([false, true, false]);
    } finally {
        stop();
        await act(async () => root.unmount());
        host.remove();
    }
});

test.each([0.5, 1.2])("Ctrl+滚轮、多选拖拽和松手在初始缩放 %s 保持鼠标锚点", async (scale) => {
    let latestNodes: CanvasNodeData[] = [];
    let latestViewport: ViewportTransform = { x: 60, y: 40, k: scale };
    const original = [
        { x: 100, y: 160 },
        { x: 500, y: 600 },
    ];
    function Harness() {
        const containerRef = useRef<HTMLDivElement>(null);
        const [nodes, setNodes] = useState<CanvasNodeData[]>(original.map((position, i) => ({ id: `node-${i}`, type: CanvasNodeType.Text, title: `node-${i}`, position, width: 100, height: 80, metadata: {} })));
        latestNodes = nodes;
        const nodesRef = useRef(nodes);
        nodesRef.current = nodes;
        const [viewport, setViewport] = useState(latestViewport);
        const viewportRef = useRef(viewport);
        const selectedNodeIdsRef = useRef(new Set(["node-0", "node-1"]));
        const historyPausedRef = useRef(false);
        const controller = useCanvasSelectionController({
            containerRef,
            nodesRef,
            viewportRef,
            selectedNodeIdsRef,
            historyPausedRef,
            screenToCanvas: (x, y) => ({ x: (x - viewportRef.current.x) / viewportRef.current.k, y: (y - viewportRef.current.y) / viewportRef.current.k }),
            setNodes,
            setSelectedNodeIds: noop,
            setSelectedConnectionId: noop,
            connectionsRef: useRef([]),
            selectedConnectionIdsRef: useRef(new Set<string>()),
            setSelectedConnectionIds: noop,
            cancelPendingConnectionCreate: noop,
            onCanvasSelectionStart: noop,
            onNodeInteractionStart: noop,
            onNodeClick: noop,
            onDeselect: noop,
        });
        const preview = (next: ViewportTransform) => {
            latestViewport = next;
            viewportRef.current = next;
        };
        return (
            <CanvasViewport
                containerRef={containerRef}
                viewport={viewport}
                onViewportPreviewChange={preview}
                onViewportChange={(next) => {
                    preview(next);
                    setViewport(next);
                }}
            >
                {nodes.map((node) => (
                    <div key={node.id} data-node-id={node.id} onMouseDown={(event) => controller.handleNodeMouseDown(event, node.id)}>
                        {node.title}
                    </div>
                ))}
            </CanvasViewport>
        );
    }
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const flush = () => {
        const pending = [...frames.values()];
        frames.clear();
        pending.forEach((callback) => callback(performance.now()));
    };
    await act(async () => root.render(<Harness />));
    try {
        const node = host.querySelector<HTMLElement>('[data-node-id="node-0"]')!;
        const grab = { x: 20, y: 30 };
        let mouse = { x: 60 + 120 * scale, y: 40 + 190 * scale };
        await act(async () => node.dispatchEvent(new dom.MouseEvent("mousedown", { bubbles: true, button: 0, clientX: mouse.x, clientY: mouse.y })));
        mouse = { x: mouse.x + 110, y: mouse.y + 77 };
        await act(async () => {
            window.dispatchEvent(new dom.MouseEvent("mousemove", { clientX: mouse.x, clientY: mouse.y }));
            flush();
        });
        expect(host.querySelector<HTMLElement>("[data-canvas-viewport]")?.dataset.canvasNodeDragging).toBe("true");
        for (const deltaY of [-120, 120, -120]) {
            await act(async () => {
                const wheel = wheelAt(mouse, deltaY);
                node.dispatchEvent(wheel);
                expect(wheel.defaultPrevented).toBe(true);
                flush();
            });
            mouse = { x: mouse.x + 31, y: mouse.y + 19 };
            await act(async () => {
                window.dispatchEvent(new dom.MouseEvent("mousemove", { clientX: mouse.x, clientY: mouse.y }));
                flush();
            });
            const [dx, dy] = node.style.translate.split(" ").map(parseFloat);
            expect(node.style.translate, host.innerHTML).not.toBe("");
            expect(latestViewport.x + (original[0].x + dx + grab.x) * latestViewport.k).toBeCloseTo(mouse.x, 6);
            expect(latestViewport.y + (original[0].y + dy + grab.y) * latestViewport.k).toBeCloseTo(mouse.y, 6);
        }
        // 最后一次缩放后直接松手，不依赖补发 mousemove。
        await act(async () => {
            node.dispatchEvent(wheelAt(mouse, 120));
            flush();
        });
        await act(async () => {
            window.dispatchEvent(new dom.MouseEvent("mouseup", { clientX: mouse.x, clientY: mouse.y }));
            flush();
        });
        expect(latestViewport.x + (latestNodes[0].position.x + grab.x) * latestViewport.k).toBeCloseTo(mouse.x, 6);
        expect(latestViewport.y + (latestNodes[0].position.y + grab.y) * latestViewport.k).toBeCloseTo(mouse.y, 6);
        expect(latestNodes[1].position.x - latestNodes[0].position.x).toBeCloseTo(400, 6);
        expect(latestNodes[1].position.y - latestNodes[0].position.y).toBeCloseTo(440, 6);
    } finally {
        await act(async () => root.unmount());
        host.remove();
        frames.clear();
    }
});

test("平移中补入新视区，折返或结束后不累积预览节点", async () => {
    const nodes: CanvasNodeData[] = [1600, 1650, 3000].map((left) => ({ id: String(left), type: CanvasNodeType.Text, title: "镜头", position: { x: left, y: 60 }, width: 40, height: 30 }));
    const index = buildCanvasSpatialIndex(nodes.map((node) => ({ id: node.id, value: node, bounds: canvasNodeBounds(node) })));
    const connection = { connection: { id: "adjacent", fromNodeId: "1600", toNodeId: "1650" }, from: nodes[0], to: nodes[1] };
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    let queryCount = 0;
    let pageCommits = 0;
    function Harness() {
        const containerRef = useRef<HTMLDivElement>(null);
        useLayoutEffect(() => {
            pageCommits++;
        });
        return (
            <CanvasGestureRenderWindow
                containerRef={containerRef}
                viewport={{ x: 0, y: 0, k: 1 }}
                size={{ width: 400, height: 200 }}
                connections={[]}
                sourceConnections={[connection.connection]}
                filterConnections={(entries) => entries}
                query={(_view, bounds) => {
                    queryCount++;
                    const visible = index.query(bounds);
                    return { nodes: visible, connections: visible.includes(nodes[0]) ? [connection] : [] };
                }}
            >
                {(incoming, edges) => (
                    <div ref={containerRef} data-canvas-viewport>
                        {[...incoming.map((node) => node.id), ...edges.map((edge) => edge.connection.id)].join(",")}
                    </div>
                )}
            </CanvasGestureRenderWindow>
        );
    }
    try {
        await act(async () => root.render(<Harness />));
        const container = host.querySelector<HTMLDivElement>("[data-canvas-viewport]")!;
        const move = (x: number) => act(async () => applyCanvasLiveViewport(container, { x, y: 0, k: 1 }));
        await act(async () => setCanvasGestureActive(container, "canvasViewportInteracting", true));
        await move(-1400);
        expect(container.textContent).toBe("1600,1650,adjacent");
        await move(-1410);
        expect(queryCount).toBe(1);
        await move(-2800);
        expect(container.textContent).toBe("3000");
        await move(0);
        expect(container.textContent).toBe("");
        await move(-1400);
        await act(async () => setCanvasGestureActive(container, "canvasViewportInteracting", false));
        expect(container.textContent).toBe("");
        expect(pageCommits).toBe(1);
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});
