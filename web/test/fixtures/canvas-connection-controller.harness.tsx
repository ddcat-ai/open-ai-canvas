import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { CanvasNodeData, CanvasConnection } from "../../src/types/canvas";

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
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act, useRef, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { App } = await import("antd");
const { useCanvasConnectionController } = await import("../../src/pages/canvas/use-canvas-connection-controller");
const { CanvasConnectionDrafts } = await import("../../src/components/canvas/canvas-connection-drafts");
const { defaultConfig } = await import("../../src/stores/use-config-store");
const { canvasThemes } = await import("../../src/lib/canvas-theme");
const { CanvasNodeType } = await import("../../src/types/canvas");
const { CANVAS_GRAPHICS_VIEWPORT_PREVIEW_EVENT } = await import("../../src/lib/canvas/canvas-live-viewport");

afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, value] of originals) {
        if (value) Object.defineProperty(globalThis, key, value);
        else Reflect.deleteProperty(globalThis, key);
    }
});

const noop = () => {};
const nodes: CanvasNodeData[] = [
    { id: "source", title: "来源", type: CanvasNodeType.Text, position: { x: 0, y: 0 }, width: 100, height: 100 },
    { id: "front", title: "前景", type: CanvasNodeType.Text, position: { x: 300, y: 0 }, width: 200, height: 200 },
    { id: "back", title: "后景", type: CanvasNodeType.Text, position: { x: 300, y: 0 }, width: 200, height: 200 },
];

async function mount() {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    let controller!: ReturnType<typeof useCanvasConnectionController>;
    let edges: CanvasConnection[] = [];
    let hit: Element | null = null;
    const originalHit = document.elementFromPoint;
    document.elementFromPoint = () => hit;
    function Harness() {
        const [items, setNodes] = useState(nodes);
        const [connections, setConnections] = useState<CanvasConnection[]>([]);
        const nodesRef = useRef(items);
        nodesRef.current = items;
        const connectionsRef = useRef(connections);
        connectionsRef.current = connections;
        const viewportRef = useRef({ x: 0, y: 0, k: 1 });
        const containerRef = useRef<HTMLDivElement>(null);
        edges = connections;
        controller = useCanvasConnectionController({
            projectId: "test",
            config: defaultConfig,
            defaultDrawingEngine: "excalidraw",
            nodesRef,
            connectionsRef,
            containerRef,
            viewportRef,
            scriptScrollTopById: {},
            screenToCanvas: (x, y) => ({ x, y }),
            setNodes,
            setConnections,
            setSelectedNodeIds: noop,
            setSelectedConnectionId: noop,
            setContextMenu: noop,
            setDialogNodeId: noop,
            setDrawingNodeId: noop,
        });
        return (
            <div ref={containerRef} data-connection-container data-canvas-viewport>
                <button onPointerDown={(event) => controller.handleConnectStart(event, "source", "source")}>start</button>
                <button onPointerDown={(event) => controller.startBatchConnection(event, ["source"])}>batch</button>
                {items.map((node) => (
                    <div key={node.id} className="node-element" data-node-id={node.id}>
                        <span>{node.title}</span>
                    </div>
                ))}
                <CanvasConnectionDrafts
                    containerRef={containerRef}
                    viewport={viewportRef.current}
                    theme={canvasThemes.dark}
                    connectingParams={controller.connectingParams}
                    batchConnectionPreview={controller.batchConnectionPreview}
                    mouseWorld={controller.mouseWorld}
                    nodeById={new Map(items.map((node) => [node.id, node]))}
                    scriptScrollTopById={{}}
                />
            </div>
        );
    }
    await act(async () =>
        root.render(
            <App>
                <Harness />
            </App>,
        ),
    );
    const event = (type: string, x: number, y: number, extra: Record<string, unknown> = {}) =>
        new dom.PointerEvent(type, { bubbles: true, pointerId: 1, clientX: x, clientY: y, button: 0, buttons: type === "pointerdown" || type === "pointermove" ? 1 : 0, ...extra });
    return {
        host,
        controller: () => controller,
        edges: () => edges,
        hit: (id: string | null) => {
            hit = id ? host.querySelector(`[data-node-id="${id}"] span`) : null;
        },
        hitBackground: () => {
            hit = host.querySelector("[data-canvas-viewport]");
        },
        hitPopup: () => {
            hit = host.querySelector('[data-node-id="front"] span');
            hit!.setAttribute("role", "menu");
        },
        start: async (batch = false) => {
            await act(async () => host.querySelectorAll("button")[batch ? 1 : 0].dispatchEvent(event("pointerdown", 100, 50)));
        },
        pointer: async (type: string, x = 400, y = 100, extra: Record<string, unknown> = {}) => {
            await act(async () => {
                window.dispatchEvent(event(type, x, y, extra));
                if (type === "pointermove") await new Promise<void>((resolve) => window.requestAnimationFrame(() => resolve()));
            });
        },
        pinch: async () => {
            await act(async () => host.querySelector("[data-connection-container]")!.dispatchEvent(new dom.CustomEvent("canvas:pinch-start")));
        },
        lostCapture: async (x: number, y: number) => {
            await act(async () => host.querySelector("[data-connection-container]")!.dispatchEvent(event("lostpointercapture", x, y, { buttons: 0 })));
        },
        dispose: async () => {
            await act(async () => root.unmount());
            document.elementFromPoint = originalHit;
            host.remove();
        },
    };
}

for (const batch of [false, true]) {
    test(`${batch ? "批量" : "普通"}拖线松在节点内的菜单上不穿透，也不打开新增菜单`, async () => {
        const h = await mount();
        try {
            await h.start(batch);
            h.hitPopup();
            await h.pointer("pointermove", 305, 100);
            expect(h.controller().connectionTargetNodeId).toBeNull();
            await h.pointer("pointerup", 305, 100);
            expect(h.edges()).toHaveLength(0);
            expect(h.controller().pendingConnectionCreate).toBeNull();
            expect(h.host.querySelector("[data-canvas-connection-drafts]")).toBeNull();
        } finally {
            await h.dispose();
        }
    });

    test(`${batch ? "批量" : "普通"}连接只在释放时提交到可见前景节点`, async () => {
        const h = await mount();
        try {
            await h.start(batch);
            h.hit("front");
            await h.pointer("pointermove");
            expect(h.edges()).toHaveLength(0);
            expect(batch ? h.controller().batchConnectionPreview?.targetNodeId : h.controller().connectionTargetNodeId).toBe("front");
            const draft = h.host.querySelector("[data-canvas-connection-drafts]")!;
            const base = draft.querySelector("path")!;
            const beam = draft.querySelector("[data-connection-beam]")!;
            expect(base.parentElement === beam.parentElement).toBe(true);
            expect(base.nextElementSibling === beam).toBe(true);
            expect(base.getAttribute("d")).toEndWith("400 100");
            draft.parentElement!.dispatchEvent(new dom.CustomEvent(CANVAS_GRAPHICS_VIEWPORT_PREVIEW_EVENT, { detail: { x: 80, y: 40, k: 0.5 } }));
            expect((draft.firstElementChild as HTMLElement).style.transform).toBe("translate3d(80px, 40px, 0) scale(0.5)");
            await h.pointer("pointerup");
            expect(h.edges()).toHaveLength(1);
            expect(h.edges()[0].toNodeId).toBe("front");
            expect(h.host.querySelector("[data-canvas-connection-drafts]") === null).toBe(true);
        } finally {
            await h.dispose();
        }
    });
}

test("无效可见主体不穿透也不打开新增菜单", async () => {
    const h = await mount();
    try {
        await h.start();
        h.hit("source");
        await h.pointer("pointermove");
        await h.pointer("pointerup");
        expect(h.edges()).toHaveLength(0);
        expect(h.controller().pendingConnectionCreate).toBeNull();
        expect(h.controller().connectingParams).toBeNull();
    } finally {
        await h.dispose();
    }
});

test("取消不提交连线，空白处释放仍可新增", async () => {
    const h = await mount();
    try {
        await h.start();
        h.hit("front");
        await h.pointer("pointermove");
        await h.pointer("pointercancel");
        expect(h.edges()).toHaveLength(0);
        expect(h.host.querySelector("[data-canvas-connection-drafts]") === null).toBe(true);
        await h.start();
        h.hit(null);
        await h.pointer("pointerup", 900, 900);
        expect(h.edges()).toHaveLength(0);
        expect(h.controller().pendingConnectionCreate).not.toBeNull();
    } finally {
        await h.dispose();
    }
});

test("G06 连线独立阈值为严格大于 1：恰好 1px 不更新候选，越界才更新", async () => {
    const h = await mount();
    try {
        await h.start();
        h.hit("front");
        await h.pointer("pointermove", 101, 50);
        expect(h.controller().connectionTargetNodeId).toBeNull();
        await h.pointer("pointermove", 101.01, 50);
        expect(h.controller().connectionTargetNodeId).toBe("front");
        await h.pointer("pointerup", 101.01, 50);
        expect(h.edges()).toHaveLength(1);
    } finally {
        await h.dispose();
    }
});

test("G11 普通拖线在背景上吸附 80 世界单位内的端口，浮层不穿透", async () => {
    const h = await mount();
    try {
        await h.start();
        h.hit(null);
        await h.pointer("pointermove", 221, 100);
        expect(h.controller().connectionTargetNodeId).toBeNull();
        h.hitBackground();
        await h.pointer("pointermove", 219.99, 100);
        expect(h.controller().connectionTargetNodeId).toBeNull();
        await h.pointer("pointermove", 220, 100);
        expect(h.controller().connectionTargetNodeId).toBe("back");
        expect(h.controller().mouseWorld).toEqual({ x: 300, y: 100 });
        expect(h.edges()).toHaveLength(0);
        await h.pointer("pointerup", 220, 100);
        expect(h.edges().map((edge) => edge.toNodeId)).toEqual(["back"]);
    } finally {
        await h.dispose();
    }
});

test("G12 端口已吸附但抬起瞬间超过半径，不沿用预览", async () => {
    const h = await mount();
    try {
        await h.start();
        h.hitBackground();
        await h.pointer("pointermove", 250, 100);
        expect(h.controller().connectionTargetNodeId).toBe("back");
        await h.pointer("pointerup", 219, 100);
        expect(h.edges()).toHaveLength(0);
        expect(h.controller().pendingConnectionCreate?.position).toEqual({ x: 219, y: 100 });
    } finally {
        await h.dispose();
    }
});

test("G12 释放时按最终位置重新判定：移过有效端口再移走不提交", async () => {
    const h = await mount();
    try {
        await h.start();
        h.hit("front");
        await h.pointer("pointermove");
        expect(h.controller().connectionTargetNodeId).toBe("front");
        h.hit("source");
        await h.pointer("pointermove");
        expect(h.controller().connectionTargetNodeId).toBeNull();
        await h.pointer("pointerup");
        expect(h.edges()).toHaveLength(0);
        expect(h.controller().connectingParams).toBeNull();
        expect(h.host.querySelector("[data-canvas-connection-drafts]")).toBeNull();
    } finally {
        await h.dispose();
    }
});

test("G14 取消事件清理草稿与悬停；blur 不提交", async () => {
    for (const cancellation of ["pinch", "blur", "cancel"] as const) {
        const h = await mount();
        try {
            await h.start();
            h.hit("front");
            await h.pointer("pointermove");
            expect(h.controller().connectionTargetNodeId).toBe("front");
            expect(h.host.querySelector("[data-canvas-connection-drafts]")).not.toBeNull();
            if (cancellation === "pinch") await h.pinch();
            else if (cancellation === "blur") await act(async () => window.dispatchEvent(new dom.Event("blur")));
            else await h.pointer("pointercancel");
            expect(h.controller().connectingParams).toBeNull();
            expect(h.controller().connectionTargetNodeId).toBeNull();
            expect(h.host.querySelector("[data-canvas-connection-drafts]")).toBeNull();
            await h.pointer("pointerup");
            expect(h.edges()).toHaveLength(0);
        } finally {
            await h.dispose();
        }
    }
});

test("G14 根元素丢捕获且 buttons=0 时按最后一次有效位置提交一次", async () => {
    const h = await mount();
    try {
        await h.start();
        h.hit("front");
        await h.pointer("pointermove");
        await h.lostCapture(900, 900);
        expect(h.edges()).toHaveLength(1);
        expect(h.edges()[0].toNodeId).toBe("front");
        expect(h.controller().connectingParams).toBeNull();
        await h.pointer("pointerup", 900, 900);
        expect(h.edges()).toHaveLength(1);
    } finally {
        await h.dispose();
    }
});
