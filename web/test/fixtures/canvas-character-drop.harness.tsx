import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";
import type { CharacterMediaDrop } from "@/lib/canvas/canvas-character-drop";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

const dom = new Window({ url: "http://localhost/" });
const originals = new Map<string, PropertyDescriptor | undefined>();
originals.set("CustomEvent", Object.getOwnPropertyDescriptor(globalThis, "CustomEvent"));
Object.defineProperty(globalThis, "CustomEvent", { configurable: true, writable: true, value: dom.CustomEvent });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    Event: dom.Event,
    PointerEvent: dom.PointerEvent,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    requestAnimationFrame: dom.requestAnimationFrame.bind(dom),
    cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom),
    getComputedStyle: dom.getComputedStyle.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act, useRef, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { useCanvasSelectionController } = await import("@/pages/canvas/use-canvas-selection-controller");
afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, value] of originals) {
        if (value) Object.defineProperty(globalThis, key, value);
        else Reflect.deleteProperty(globalThis, key);
    }
});
const noop = () => {};
const initial: CanvasNodeData[] = [
    { id: "image", title: "图片", type: CanvasNodeType.Image, position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { storageKey: "resource:image" } },
    { id: "character", title: "角色", type: CanvasNodeType.Image, position: { x: 300, y: 0 }, width: 100, height: 100, metadata: { workflowKind: "character", characterAssetId: "asset" } },
];

for (const ending of ["drop", "outside", "cancel", "blur", "click"] as const)
    test(`drag lifecycle: ${ending}`, async () => {
        const host = document.createElement("div");
        document.body.append(host);
        const root = createRoot(host);
        let controller!: ReturnType<typeof useCanvasSelectionController>;
        let current = initial;
        const drops: CharacterMediaDrop[] = [];
        function Harness() {
            const [nodes, setNodes] = useState(initial);
            current = nodes;
            const nodesRef = useRef(nodes);
            nodesRef.current = nodes;
            const containerRef = useRef<HTMLDivElement>(null);
            const viewportRef = useRef({ x: 0, y: 0, k: 1 });
            const selectedNodeIdsRef = useRef(new Set<string>());
            const connectionsRef = useRef([]);
            const selectedConnectionIdsRef = useRef(new Set<string>());
            const historyPausedRef = useRef(false);
            controller = useCanvasSelectionController({
                containerRef,
                nodesRef,
                connectionsRef,
                viewportRef,
                selectedNodeIdsRef,
                selectedConnectionIdsRef,
                historyPausedRef,
                screenToCanvas: (x, y) => ({ x, y }),
                setNodes,
                setSelectedNodeIds: noop,
                setSelectedConnectionId: noop,
                setSelectedConnectionIds: noop,
                cancelPendingConnectionCreate: noop,
                onCanvasSelectionStart: noop,
                onNodeInteractionStart: noop,
                onNodeClick: noop,
                onDeselect: noop,
                onCharacterMediaDrop: (drop) => drops.push(drop),
            });
            return (
                <div ref={containerRef}>
                    <div data-node-id="image" onPointerDown={(event) => controller.handleNodeMouseDown(event, "image")}>
                        image
                    </div>
                </div>
            );
        }
        const pointer = (type: string, x: number) => new dom.PointerEvent(type, { bubbles: true, button: 0, pointerId: 1, isPrimary: true, pointerType: "mouse", clientX: x, clientY: 50 });
        try {
            await act(async () => root.render(<Harness />));
            await act(async () => host.querySelector("[data-node-id]")!.dispatchEvent(pointer("pointerdown", 50)));
            if (ending !== "click") {
                await act(async () => {
                    window.dispatchEvent(pointer("pointermove", 350));
                    await new Promise<void>((resolve) => window.requestAnimationFrame(() => resolve()));
                });
                expect(controller.characterDropTargetId).toBe("character");
            }
            await act(async () => {
                window.dispatchEvent(ending === "blur" ? new dom.Event("blur") : pointer(ending === "cancel" ? "pointercancel" : "pointerup", ending === "outside" ? 200 : ending === "click" ? 50 : 350));
            });
            expect(drops.length).toBe(ending === "drop" ? 1 : 0);
            expect(controller.characterDropTargetId).toBeNull();
            expect(controller.isNodeDragging).toBe(false);
            expect(current[0].position.x).toBe(ending === "outside" ? 150 : 0);
            expect(host.firstElementChild?.hasAttribute("data-canvas-node-dragging")).toBe(false);
        } finally {
            await act(async () => root.unmount());
            host.remove();
        }
    });
