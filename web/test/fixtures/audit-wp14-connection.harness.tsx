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
const { defaultConfig } = await import("../../src/stores/use-config-store");
const { CanvasNodeType } = await import("../../src/types/canvas");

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
];

async function mount() {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    let controller!: ReturnType<typeof useCanvasConnectionController>;
    let edges: CanvasConnection[] = [];
    function Harness() {
        const [items, setNodes] = useState(nodes);
        const [connections, setConnections] = useState<CanvasConnection[]>([]);
        const nodesRef = useRef(items);
        nodesRef.current = items;
        const connectionsRef = useRef(connections);
        connectionsRef.current = connections;
        const viewportRef = useRef({ x: 0, y: 0, k: 1 });
        edges = connections;
        controller = useCanvasConnectionController({
            projectId: "test",
            config: defaultConfig,
            defaultDrawingEngine: "excalidraw",
            nodesRef,
            connectionsRef,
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
        return <div ref={undefined}>{items.length}</div>;
    }
    await act(async () =>
        root.render(
            <App>
                <Harness />
            </App>,
        ),
    );
    const pointerEvent = (pointerId = 1, clientX = 100, clientY = 50) => ({ button: 0, pointerId, clientX, clientY, preventDefault: noop, stopPropagation: noop });
    return {
        controller: () => controller,
        edges: () => edges,
        start: async (nodeId: string, handleType: "source" | "target" = "source") => {
            await act(async () => controller.handleConnectStart(pointerEvent() as never, nodeId, handleType));
        },
        drop: async (nodeId: string) => {
            await act(async () => controller.handleConnectDrop(pointerEvent() as never, nodeId));
        },
        dispose: async () => {
            await act(async () => root.unmount());
            host.remove();
        },
    };
}

test("同节点拖放结束连线会话，不留草稿线", async () => {
    const h = await mount();
    try {
        await h.start("source");
        expect(h.controller().connectingParams?.nodeId).toBe("source");
        await h.drop("source");
        expect(h.controller().connectingParams).toBeNull();
        expect(h.edges()).toHaveLength(0);
    } finally {
        await h.dispose();
    }
});

test("拖到另一个节点仍会提交连线并结束会话", async () => {
    const h = await mount();
    try {
        await h.start("source");
        await h.drop("front");
        expect(h.controller().connectingParams).toBeNull();
        expect(h.edges()).toHaveLength(1);
        expect(h.edges()[0].toNodeId).toBe("front");
    } finally {
        await h.dispose();
    }
});
