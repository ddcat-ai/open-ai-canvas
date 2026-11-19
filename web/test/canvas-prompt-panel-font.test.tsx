import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/" });
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    localStorage: dom.localStorage,
    HTMLElement: dom.HTMLElement,
    SVGElement: dom.SVGElement,
    Element: dom.Element,
    ShadowRoot: dom.ShadowRoot,
    Node: dom.Node,
    Event: dom.Event,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    ResizeObserver: dom.ResizeObserver,
    requestAnimationFrame: dom.requestAnimationFrame.bind(dom),
    cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom),
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { CanvasNodePromptPanel } = await import("@/components/canvas/canvas-node-prompt-panel");
const { CanvasNodeType } = await import("@/types/canvas");
const { useCanvasPromptPreferencesStore: store } = await import("@/stores/canvas/use-canvas-prompt-preferences-store");

afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, descriptor] of originals) {
        if (descriptor) Object.defineProperty(globalThis, key, descriptor);
        else Reflect.deleteProperty(globalThis, key);
    }
});

test("real prompt panel follows font preferences without losing the compact editor or draft", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const previousSize = store.getState().fontSize;
    store.getState().setFontSize(12);
    try {
        await act(async () =>
            root.render(
                <CanvasNodePromptPanel
                    projectId="font-test"
                    node={{ id: "font-node", type: CanvasNodeType.Image, title: "image", position: { x: 0, y: 0 }, width: 320, height: 180, metadata: { prompt: "kept draft" } }}
                    isRunning={false}
                    workspaceMode="simple"
                    onPromptChange={() => {}}
                    onConfigChange={() => {}}
                    onGenerate={() => {}}
                />,
            ),
        );
        const fontTrigger = host.querySelector<HTMLButtonElement>("[data-canvas-prompt-font-trigger]")!;
        expect(fontTrigger).not.toBeNull();
        await act(async () => {
            fontTrigger.click();
            await Promise.resolve();
        });
        const input = document.querySelector<HTMLInputElement>('input[type="range"]')!;
        const editor = host.querySelector<HTMLTextAreaElement>("textarea")!;
        expect(input).not.toBeNull();
        expect(editor).not.toBeNull();
        expect(editor.style.fontSize).toBe("12px");
        expect(host.querySelector<HTMLElement>(".canvas-node-composer-editor")!.style.height).toBe("104px");
        expect(editor.value).toBe("kept draft");
        const content = editor.value;
        const maxBefore = Number(host.querySelector('[role="separator"]')!.getAttribute("aria-valuemax"));
        await act(async () => store.getState().setFontSize(20));
        expect(input.value).toBe("20");
        expect(editor.style.fontSize).toBe("20px");
        expect(editor.style.lineHeight).toBe("1.6");
        expect(editor.value).toBe(content);
        expect(Number(host.querySelector('[role="separator"]')!.getAttribute("aria-valuemax"))).toBeGreaterThan(maxBefore);
        expect(JSON.parse(window.localStorage.getItem("yingce:canvas-prompt-preferences")!).state.fontSize).toBe(20);
        await act(async () => host.querySelector<HTMLButtonElement>('[aria-label="放大编辑提示词"]')!.click());
        const expanded = document.querySelector<HTMLTextAreaElement>(".ant-modal textarea")!;
        expect(expanded).not.toBeNull();
        expect(expanded.style.fontSize).toBe("20px");
        await act(async () => store.getState().setFontSize(14));
        expect(document.querySelector(".ant-modal textarea")).toBe(expanded);
        expect(expanded.style.fontSize).toBe("14px");
        expect(editor.style.fontSize).toBe("14px");
        expect(expanded.value).toBe(content);
    } finally {
        await act(async () => root.unmount());
        store.getState().setFontSize(previousSize);
        host.remove();
    }
});
