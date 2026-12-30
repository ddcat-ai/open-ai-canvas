import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/" });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    Event: dom.Event,
    KeyboardEvent: dom.KeyboardEvent,
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });

const { act, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { useCanvasViewToolShortcuts } = await import("../../src/components/canvas/canvas-view-tool-shortcuts");
afterAll(() => dom.happyDOM.abort());

function Harness() {
    const [tool, setTool] = useState<"move" | "box-select">("move");
    useCanvasViewToolShortcuts({ canvasTool: tool, onToolChange: setTool });
    return (
        <div>
            <span data-current>{tool}</span>
            <input data-input />
            <button data-button>按钮</button>
        </div>
    );
}

const press = async (key: string, options: { ctrlKey?: boolean } = {}, target: EventTarget = dom.window) => {
    await act(async () => target.dispatchEvent(new dom.KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...options })));
};

test("V/H 在画布空白处切换工具；输入框、按钮聚焦或有修饰键时不触发", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    await act(async () => root.render(<Harness />));
    const current = () => host.querySelector("[data-current]")?.textContent;
    const input = host.querySelector<HTMLInputElement>("[data-input]")!;
    const button = host.querySelector<HTMLButtonElement>("[data-button]")!;

    expect(current()).toBe("move");
    await press("h");
    expect(current()).toBe("move");
    await press("v");
    expect(current()).toBe("box-select");

    input.focus();
    await press("h", {}, input);
    expect(current()).toBe("box-select");

    button.focus();
    await press("h", {}, button);
    expect(current()).toBe("box-select");

    button.blur();
    input.blur();
    await press("h", { ctrlKey: true });
    expect(current()).toBe("box-select");
    await press("h");
    expect(current()).toBe("move");
    await act(async () => root.unmount());
    host.remove();
});
