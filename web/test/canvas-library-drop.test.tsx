import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/canvas/test" });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    Element: dom.Element,
    HTMLElement: dom.HTMLElement,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    ResizeObserver: dom.ResizeObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    requestAnimationFrame: dom.requestAnimationFrame.bind(dom),
    cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}

const { act, createRef } = await import("react");
const { createRoot } = await import("react-dom/client");
const { CanvasViewport } = await import("../src/components/canvas/canvas-viewport");
const { CANVAS_LIBRARY_ASSET_DND_TYPE, CANVAS_OFFICIAL_ASSET_DND_TYPE } = await import("../src/lib/canvas/canvas-library-drag");
const { CANVAS_IMAGE_ASSET_DND_TYPE } = await import("../src/lib/canvas/canvas-asset-dnd");

afterAll(() => dom.happyDOM.abort());
afterAll(() => {
    for (const [key, descriptor] of originals) {
        if (descriptor) Object.defineProperty(globalThis, key, descriptor);
        else Reflect.deleteProperty(globalThis, key);
    }
});

test.each([CANVAS_IMAGE_ASSET_DND_TYPE, CANVAS_LIBRARY_ASSET_DND_TYPE, CANVAS_OFFICIAL_ASSET_DND_TYPE])("canvas receives asset drop %s inside a batch table", async (type) => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const received: string[] = [];
    const dataTransfer = {
        types: [type],
        dropEffect: "none",
        effectAllowed: "copy",
        getData: (requested: string) => (requested === type ? (type === CANVAS_LIBRARY_ASSET_DND_TYPE || type === CANVAS_IMAGE_ASSET_DND_TYPE ? "asset-video-1" : '{"id":"official-video-1"}') : ""),
    };
    try {
        await act(async () => {
            root.render(
                <CanvasViewport
                    containerRef={createRef<HTMLDivElement>()}
                    viewport={{ x: 0, y: 0, k: 1 }}
                    onViewportChange={() => {}}
                    onFileDragOver={(event) => {
                        received.push("over:" + Array.from(event.dataTransfer.types)[0]);
                    }}
                    onDrop={(event) => {
                        received.push("drop:" + event.dataTransfer.getData(type));
                    }}
                >
                    <div data-canvas-batch-table>
                        <div data-testid="drop-target" />
                    </div>
                </CanvasViewport>,
            );
        });
        const viewport = host.querySelector<HTMLElement>("[data-canvas-viewport]")!;
        const target = host.querySelector<HTMLElement>("[data-testid=drop-target]")!;
        const makeEvent = (name: string) => {
            const event = new dom.Event(name, { bubbles: true, cancelable: true });
            Object.defineProperties(event, { dataTransfer: { value: dataTransfer }, clientX: { value: 100 }, clientY: { value: 120 } });
            return event;
        };
        await act(async () => target.dispatchEvent(makeEvent("dragover")));
        await act(async () => target.dispatchEvent(makeEvent("drop")));
        expect(received).toEqual([`over:${type}`, `drop:${type === CANVAS_LIBRARY_ASSET_DND_TYPE || type === CANVAS_IMAGE_ASSET_DND_TYPE ? "asset-video-1" : `{\"id\":\"official-video-1\"}`}`]);
        expect(dataTransfer.dropEffect).toBe("copy");
        expect(viewport).toBeTruthy();
    } finally {
        await act(async () => root.unmount());
        host.remove();
    }
});
