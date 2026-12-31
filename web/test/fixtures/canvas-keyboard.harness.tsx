import { afterAll, afterEach, expect, mock, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/" });
for (const key of ["document", "navigator", "HTMLElement", "HTMLInputElement", "HTMLTextAreaElement", "HTMLSelectElement", "Element", "Node"] as const) {
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value: dom[key] });
}
Object.assign(globalThis, { window: dom, IS_REACT_ACT_ENVIRONMENT: true });
const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { useCanvasKeyboard } = await import("../../src/pages/canvas/use-canvas-keyboard");
type Options = Parameters<typeof useCanvasKeyboard>[0];
let root: ReturnType<typeof createRoot> | null = null;

async function mount(overrides: Partial<Options> = {}) {
    const noop = () => {};
    const options: Options = {
        nodesRef: { current: [] },
        selectedNodeIdsRef: { current: new Set(["video"]) },
        selectedConnectionId: null,
        setSelectedNodeIds: noop,
        setSelectedConnectionId: noop,
        setContextMenu: noop,
        setShortcutRequestNonce: noop,
        setInfoNodeId: mock(noop),
        setCropNodeId: noop,
        setRegionEditNodeId: noop,
        setAnnotationNodeId: noop,
        saveCanvasProject: noop,
        zoomToActualSize: noop,
        fitCanvasContent: noop,
        fitCanvasSelection: noop,
        undoCanvas: noop,
        redoCanvas: noop,
        cancelSelectionBox: noop,
        copySelectedNodes: noop,
        pasteCopiedNodes: () => false,
        restoreCopiedNodesFromText: () => false,
        shouldPreferCopiedNodes: () => false,
        pasteSystemClipboard: () => false,
        deleteNodes: noop,
        deleteConnections: noop,
        deselectCanvas: mock(noop),
        zoomCanvasIn: noop,
        zoomCanvasOut: noop,
        focusMode: false,
        exitFocusMode: mock(noop),
        toggleFocusMode: noop,
        onOpenSearch: noop,
        beginBatchConnection: noop,
        ...overrides,
    };
    function Harness() {
        useCanvasKeyboard(options);
        return <button data-testid="canvas">画布</button>;
    }
    const host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    await act(async () => root!.render(<Harness />));
    return options;
}

function overlay(className: string, rendered = true) {
    const element = document.createElement("div");
    element.className = className;
    element.getClientRects = () => (rendered ? [new dom.DOMRect(0, 0, 300, 200)] : []) as unknown as DOMRectList;
    const close = document.createElement("button");
    close.textContent = "关闭";
    element.append(close);
    document.body.append(element);
    return { element, close };
}

async function escape(target: Element = document.querySelector('[data-testid="canvas"]')!) {
    const event = new dom.KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true });
    await act(async () => target.dispatchEvent(event as unknown as Event));
    return event;
}

afterEach(async () => {
    if (root) await act(async () => root!.unmount());
    root = null;
    document.body.innerHTML = "";
});
afterAll(() => dom.happyDOM.abort());

test("放大弹窗关闭按钮上的 Esc 交给浮层，保留画布选中及编辑状态", async () => {
    const options = await mount();
    const { element, close } = overlay("ant-modal-wrap");
    const dismiss = mock(() => element.remove());
    element.addEventListener("keydown", dismiss);
    const event = await escape(close);
    expect(dismiss).toHaveBeenCalledTimes(1);
    expect(event.defaultPrevented).toBe(false);
    expect(options.deselectCanvas).not.toHaveBeenCalled();
    expect(options.setInfoNodeId).not.toHaveBeenCalled();
    await escape();
    expect(options.deselectCanvas).toHaveBeenCalledTimes(1);
});

test("没有浮层时 Esc 仍取消画布选择", async () => {
    const options = await mount();
    await escape();
    expect(options.deselectCanvas).toHaveBeenCalledTimes(1);
    expect(options.setInfoNodeId).toHaveBeenCalledWith(null);
});

test("不同画布、画布外面板和输入法不争抢删除、缩放或粘贴，当前画布的浮层优先", async () => {
    const host = document.createElement("div");
    const second = document.createElement("div");
    const panel = document.createElement("div");
    host.dataset.canvasViewport = second.dataset.canvasViewport = "true";
    document.body.append(host, second, panel);
    const remove = mock(() => {});
    const zoom = mock(() => {});
    const paste = mock(() => false);
    await mount({ canvasRef: { current: host }, deleteNodes: remove, zoomCanvasIn: zoom, pasteSystemClipboard: paste });
    function commands(target: Element) {
        target.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Delete", bubbles: true }) as unknown as Event);
        target.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "+", ctrlKey: true, bubbles: true }) as unknown as Event);
        target.dispatchEvent(new dom.ClipboardEvent("paste", { bubbles: true }) as unknown as Event);
    }
    commands(second);
    commands(panel);
    const menu = overlay("ant-dropdown");
    host.append(menu.element);
    commands(host);
    menu.element.remove();
    host.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Delete", bubbles: true, isComposing: true }) as unknown as Event);
    expect([remove.mock.calls.length, zoom.mock.calls.length, paste.mock.calls.length]).toEqual([0, 0, 0]);
    commands(host);
    expect([remove.mock.calls.length, zoom.mock.calls.length, paste.mock.calls.length]).toEqual([1, 1, 1]);
});

test("选中连线时 Tab 不创建节点，清空选择后不可见的对话框不拦截 Tab", async () => {
    const host = document.createElement("div");
    host.dataset.canvasViewport = "true";
    document.body.append(host);
    overlay("ant-modal-wrap", false).element.setAttribute("role", "dialog");
    const ids = new Set(["edge"]);
    const create = mock(() => {});
    await mount({ canvasRef: { current: host }, selectedNodeIdsRef: { current: new Set() }, selectedConnectionIdsRef: { current: ids }, onOpenCreateMenu: create });
    const tab = () => host.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Tab", code: "Tab", cancelable: true, bubbles: true }) as unknown as Event);
    expect(tab()).toBe(true);
    ids.clear();
    expect(tab()).toBe(false);
    expect(create).toHaveBeenCalledTimes(1);
});

test("已关闭但未卸载的 modal/dropdown 不阻止画布 Esc", async () => {
    const options = await mount();
    overlay("ant-modal-wrap", false).element.style.display = "none";
    overlay("ant-dropdown", false).element.style.display = "none";
    await escape();
    expect(options.deselectCanvas).toHaveBeenCalledTimes(1);
});

test("visibility、hidden、aria-hidden 与 inert 的残留浮层均不拦截 Esc", async () => {
    const options = await mount();
    overlay("ant-modal-wrap").element.style.visibility = "hidden";
    overlay("ant-popover").element.hidden = true;
    overlay("ant-dropdown").element.setAttribute("aria-hidden", "true");
    const parent = document.createElement("div");
    parent.setAttribute("inert", "");
    document.body.append(parent);
    parent.append(overlay("ant-select-dropdown").element);
    await escape();
    expect(options.deselectCanvas).toHaveBeenCalledTimes(1);
});

test("可见弹出菜单优先处理 Esc；关闭后无选中可退出专注模式", async () => {
    const options = await mount({ focusMode: true, selectedNodeIdsRef: { current: new Set() } });
    const { element } = overlay("ant-popover");
    await escape();
    expect(options.exitFocusMode).not.toHaveBeenCalled();
    expect(options.deselectCanvas).not.toHaveBeenCalled();
    element.style.display = "none";
    element.getClientRects = () => [] as unknown as DOMRectList;
    await escape();
    expect(options.exitFocusMode).toHaveBeenCalledTimes(1);
    expect(options.deselectCanvas).not.toHaveBeenCalled();
});

test("数字取景和 Option+Shift+F 使用原有命令，框选连线只发出一次批量删除", async () => {
    const edges = { current: new Set(["a", "b"]) };
    const deleted: string[][] = [];
    const options = await mount({
        selectedNodeIdsRef: { current: new Set() },
        selectedConnectionIdsRef: edges,
        deleteConnections: (ids) => {
            deleted.push([...ids]);
            edges.current = new Set();
        },
        zoomToActualSize: mock(() => {}),
        fitCanvasContent: mock(() => {}),
        fitCanvasSelection: mock(() => {}),
        onAutoArrange: mock(() => {}),
    });
    for (const key of ["0", "1", "2", "3"]) document.body.dispatchEvent(new dom.KeyboardEvent("keydown", { key, metaKey: true, bubbles: true }) as unknown as Event);
    document.body.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Ï", code: "KeyF", altKey: true, shiftKey: true, bubbles: true }) as unknown as Event);
    document.body.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Delete", bubbles: true }) as unknown as Event);
    expect(options.zoomToActualSize).toHaveBeenCalledTimes(2);
    expect(options.fitCanvasContent).toHaveBeenCalledTimes(1);
    expect(options.fitCanvasSelection).toHaveBeenCalledTimes(1);
    expect(options.onAutoArrange).toHaveBeenCalledTimes(1);
    expect(deleted).toEqual([["a", "b"]]);
    expect(edges.current.size).toBe(0);
});

test("画布参考模式保留搜索、缩放、撤销和画布粘贴", async () => {
    const options = await mount({
        onExitReferencePick: mock(() => {}),
        onOpenSearch: mock(() => {}),
        zoomCanvasIn: mock(() => {}),
        zoomCanvasOut: mock(() => {}),
        zoomToActualSize: mock(() => {}),
        undoCanvas: mock(() => {}),
        pasteSystemClipboard: mock(() => true),
    });
    const canvas = document.querySelector('[data-testid="canvas"]')!;
    await act(async () => {
        for (const key of ["f", "=", "-", "0", "z"]) {
            canvas.dispatchEvent(new dom.KeyboardEvent("keydown", { key, ctrlKey: true, bubbles: true, cancelable: true }) as unknown as Event);
        }
        canvas.dispatchEvent(new dom.ClipboardEvent("paste", { bubbles: true, cancelable: true }) as unknown as Event);
    });
    expect(options.onOpenSearch).toHaveBeenCalledTimes(1);
    expect(options.zoomCanvasIn).toHaveBeenCalledTimes(1);
    expect(options.zoomCanvasOut).toHaveBeenCalledTimes(1);
    expect(options.zoomToActualSize).toHaveBeenCalledTimes(1);
    expect(options.undoCanvas).toHaveBeenCalledTimes(1);
    expect(options.pasteSystemClipboard).toHaveBeenCalledTimes(1);
    expect(options.onExitReferencePick).not.toHaveBeenCalled();
});

test("画布参考模式沿用输入框和控件的快捷键焦点规则，Esc 优先交给浮层", async () => {
    const options = await mount({ onExitReferencePick: mock(() => {}), deleteNodes: mock(() => {}), pasteSystemClipboard: mock(() => true) });
    const input = document.createElement("input");
    const control = document.createElement("button");
    control.setAttribute("data-canvas-no-zoom", "");
    document.body.append(input, control);
    await act(async () => {
        for (const target of [input, control]) {
            target.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Delete", bubbles: true, cancelable: true }) as unknown as Event);
        }
        input.dispatchEvent(new dom.ClipboardEvent("paste", { bubbles: true, cancelable: true }) as unknown as Event);
    });
    expect(options.deleteNodes).not.toHaveBeenCalled();
    expect(options.pasteSystemClipboard).not.toHaveBeenCalled();

    const { element, close } = overlay("ant-modal-wrap");
    await escape(close);
    expect(options.onExitReferencePick).not.toHaveBeenCalled();
    element.remove();
    const exitEvent = await escape(control);
    expect(exitEvent.defaultPrevented).toBe(true);
    expect(options.onExitReferencePick).toHaveBeenCalledTimes(1);
    expect(options.deselectCanvas).not.toHaveBeenCalled();
});
