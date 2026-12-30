import { afterAll, expect, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/" });
const matchMedia = (query: string) => ({
    matches: query === "(min-width: 768px)",
    media: query,
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false,
});
const observers = new Set<TestResizeObserver>();
class TestResizeObserver {
    elements = new Set<Element>();
    constructor(readonly callback: () => void) {
        observers.add(this);
    }
    observe(element: Element) {
        this.elements.add(element);
    }
    unobserve(element: Element) {
        this.elements.delete(element);
    }
    disconnect() {
        this.elements.clear();
        observers.delete(this);
    }
}
let workspacePixelWidth = 826;
Object.defineProperty(dom.HTMLElement.prototype, "clientWidth", {
    configurable: true,
    get() {
        return this.classList?.contains("canvas-main-with-workspace") ? workspacePixelWidth : 0;
    },
});
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    Event: dom.Event,
    PointerEvent: dom.PointerEvent,
    MouseEvent: dom.MouseEvent,
    ResizeObserver: TestResizeObserver,
    MutationObserver: dom.MutationObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    matchMedia,
    localStorage: dom.localStorage,
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
dom.window.matchMedia = matchMedia as unknown as typeof window.matchMedia;

const { act, useState } = await import("react");
const { createPortal } = await import("react-dom");
const { createRoot } = await import("react-dom/client");
const { QueryClient, QueryClientProvider } = await import("@tanstack/react-query");
const { MemoryRouter } = await import("react-router");
const { CanvasWorkspacePanel, CANVAS_WORKSPACE_PANEL_WIDTH_KEY } = await import("../../src/components/canvas/canvas-workspace-panel");
const { scopedLocalStorage, setActiveUserScope } = await import("../../src/lib/user-scope");
const { useCanvasThemeStore } = await import("../../src/stores/canvas/use-canvas-theme-store");
const { useGlobalAgentStore } = await import("../../src/stores/use-global-agent-store");
await import("../../src/i18n");
afterAll(() => dom.happyDOM.abort());

setActiveUserScope("canvas-workspace-width-test");
useCanvasThemeStore.setState({ theme: "dark", active: true });
scopedLocalStorage.removeItem(CANVAS_WORKSPACE_PANEL_WIDTH_KEY);

const noop = () => {};

test("工作区悬停只预览，点击才固定，触控、按键、移出与卸载分别处理", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let creates = 0;
    let editorOpens = 0;
    const actions = {
        commands: [
            {
                id: "image",
                label: "图片",
                icon: createPortal(<span role="dialog" data-test-preview />, document.body),
                section: "node" as const,
                onClick: () => {
                    creates++;
                },
            },
        ],
        showAssets: noop,
        search: noop,
        openShot: noop,
        openEditor: () => {
            editorOpens++;
        },
    };
    function Workspace() {
        const [open, setOpen] = useState(false);
        return (
            <main className="canvas-main-with-workspace">
                <CanvasWorkspacePanel
                    projectId="project-2"
                    actions={actions}
                    nodes={[]}
                    selectedNodeIds={new Set()}
                    open={open}
                    onOpen={() => setOpen(true)}
                    onClose={() => setOpen(false)}
                    onInsertAssets={async () => undefined}
                    onFocus={noop}
                    onAssets={noop}
                    onCancelTask={noop}
                />
            </main>
        );
    }
    await act(async () =>
        root.render(
            <MemoryRouter>
                <QueryClientProvider client={client}>
                    <Workspace />
                </QueryClientProvider>
            </MemoryRouter>,
        ),
    );
    const trigger = (tab: string) => host.querySelector<HTMLButtonElement>(`[data-workspace-tab="${tab}"]`)!;
    const enter = (target: Element, type = "mouse", buttons = 0) => target.dispatchEvent(new dom.PointerEvent("pointerover", { bubbles: true, pointerType: type, buttons } as never));
    const settle = async (action: () => void) =>
        act(async () => {
            action();
            await new Promise((resolve) => setTimeout(resolve, 185));
        });
    const nodes = trigger("nodes");
    const create = trigger("create");
    try {
        await settle(() => enter(nodes, "touch"));
        expect(host.querySelector("aside")).toBeNull();
        await settle(() => enter(nodes, "mouse", 1));
        expect(host.querySelector("aside")).toBeNull();
        await settle(() => enter(nodes));
        expect(useGlobalAgentStore.getState().canvasWorkspaceMinWidth).toBe(424);
        expect(nodes.getAttribute("aria-expanded")).toBe("true");
        expect(nodes.getAttribute("aria-pressed")).toBe("false");
        expect(host.querySelector(".canvas-workspace-resize")).toBeNull();
        await act(async () => nodes.click());
        expect(nodes.getAttribute("aria-pressed")).toBe("true");
        await settle(() => enter(create));
        expect(create.getAttribute("aria-expanded")).toBe("true");
        expect(nodes.getAttribute("aria-pressed")).toBe("true");
        expect(creates).toBe(0);
        const escapePreview = new dom.KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true });
        await act(async () => document.querySelector("[data-test-preview]")!.dispatchEvent(escapePreview));
        expect(escapePreview.defaultPrevented).toBe(false);
        expect(create.getAttribute("aria-expanded")).toBe("true");
        await settle(() => create.dispatchEvent(new dom.PointerEvent("pointerout", { bubbles: true, pointerType: "mouse" } as never)));
        expect(nodes.getAttribute("aria-expanded")).toBe("true");
        await act(async () => nodes.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true })));
        expect(host.querySelector("aside")).toBeNull();
        expect(document.activeElement).toBe(nodes);
        expect(useGlobalAgentStore.getState().canvasWorkspaceMinWidth).toBe(0);
        await settle(() => enter(create));
        await act(async () => host.querySelector<HTMLButtonElement>(".canvas-workspace-action-list button")!.click());
        expect(creates).toBe(1);
        expect(host.querySelector("aside")).toBeNull();
        const editor = trigger("editor");
        await settle(() => enter(editor));
        expect(editorOpens).toBe(0);
        expect(host.querySelector("aside")).toBeNull();
        expect(editor.getAttribute("aria-haspopup")).toBe("dialog");
        expect(editor.hasAttribute("aria-expanded")).toBe(false);
        expect(editor.hasAttribute("aria-pressed")).toBe(false);
        await act(async () => editor.click());
        expect(editorOpens).toBe(1);
        expect(host.querySelector("aside")).toBeNull();
        await act(async () => enter(nodes));
    } finally {
        await act(async () => root.unmount());
        client.clear();
        host.remove();
    }
});

const renderPanel = (open: boolean) => (
    <main className="canvas-main-with-workspace">
        <CanvasWorkspacePanel projectId="project-1" nodes={[]} selectedNodeIds={new Set()} open={open} onOpen={noop} onClose={noop} onInsertAssets={async () => undefined} onFocus={noop} onAssets={noop} onCancelTask={noop} />
    </main>
);

test("左侧工作区：320 默认、拖拽到 380、键盘调整、blur/cancel/unmount 安全、偏好按用户隔离", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const paint = async (open: boolean) =>
        act(async () =>
            root.render(
                <MemoryRouter>
                    <QueryClientProvider client={queryClient}>{renderPanel(open)}</QueryClientProvider>
                </MemoryRouter>,
            ),
        );
    await paint(true);
    const main = host.querySelector<HTMLElement>(".canvas-main-with-workspace")!;
    const handle = () => host.querySelector<HTMLElement>(".canvas-workspace-resize");
    expect(handle()).not.toBeNull();
    expect(handle()!.getAttribute("aria-valuenow")).toBe("320");
    expect(main.style.getPropertyValue("--canvas-workspace-open-width")).toBe("calc(var(--canvas-workspace-rail-width, 56px) + 320px)");
    // 暗色工作区底片改用 rail.css 的 #111111 语义色，不再是 node.panel 的 #141414。
    expect(host.querySelector<HTMLElement>(".canvas-workspace-corner")!.style.getPropertyValue("--canvas-workspace-base")).toBe("var(--canvas-rail-surface, #111111)");

    const fire = (type: string, clientX: number) => handle()!.dispatchEvent(new dom.PointerEvent(type, { bubbles: true, cancelable: true, clientX, pointerId: 1, button: 0 } as never));

    // 从 320 拖到 380（上限）。
    await act(async () => fire("pointerdown", 500));
    await act(async () => fire("pointermove", 700));
    await act(async () => fire("pointerup", 700));
    expect(handle()!.getAttribute("aria-valuenow")).toBe("380");
    expect(main.style.getPropertyValue("--canvas-workspace-open-width")).toBe("calc(var(--canvas-workspace-rail-width, 56px) + 380px)");
    expect(scopedLocalStorage.getItem(CANVAS_WORKSPACE_PANEL_WIDTH_KEY)).toBe("380");

    // 键盘：左 16、Home 回默认、End 到上限，并写回偏好。
    await act(async () => handle()!.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true, cancelable: true })));
    expect(handle()!.getAttribute("aria-valuenow")).toBe("364");
    await act(async () => handle()!.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "Home", bubbles: true, cancelable: true })));
    expect(handle()!.getAttribute("aria-valuenow")).toBe("320");
    await act(async () => handle()!.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "End", bubbles: true, cancelable: true })));
    expect(handle()!.getAttribute("aria-valuenow")).toBe("380");
    expect(scopedLocalStorage.getItem(CANVAS_WORKSPACE_PANEL_WIDTH_KEY)).toBe("380");

    // 临时窄窗只钳制显示：main.clientWidth=426（826−400）时显示 322，但偏好仍是 380。
    const observer = [...observers].find((item) => item.elements.has(main))!;
    expect(observer).toBeDefined();
    workspacePixelWidth = 426;
    await act(async () => observer.callback());
    expect(handle()!.getAttribute("aria-valuenow")).toBe("322");
    expect(main.style.getPropertyValue("--canvas-workspace-open-width")).toBe("calc(var(--canvas-workspace-rail-width, 56px) + 322px)");
    expect(scopedLocalStorage.getItem(CANVAS_WORKSPACE_PANEL_WIDTH_KEY)).toBe("380");
    workspacePixelWidth = 826;
    await act(async () => observer.callback());
    expect(handle()!.getAttribute("aria-valuenow")).toBe("380");

    // blur 收尾：回到按下宽度，不持久化半途值。
    await act(async () => fire("pointerdown", 700));
    await act(async () => fire("pointermove", 680));
    expect(handle()!.dataset.dragging).toBe("true");
    // 停靠栏在拖动中变宽，应立刻钳制显示值，松开前仍保留指针意图。
    workspacePixelWidth = 426;
    await act(async () => observer.callback());
    expect(handle()!.getAttribute("aria-valuenow")).toBe("322");
    expect(scopedLocalStorage.getItem(CANVAS_WORKSPACE_PANEL_WIDTH_KEY)).toBe("380");
    workspacePixelWidth = 826;
    await act(async () => observer.callback());
    expect(handle()!.getAttribute("aria-valuenow")).toBe("360");
    await act(async () => window.dispatchEvent(new dom.Event("blur")));
    expect(handle()!.dataset.dragging).toBeUndefined();
    expect(handle()!.getAttribute("aria-valuenow")).toBe("380");
    expect(scopedLocalStorage.getItem(CANVAS_WORKSPACE_PANEL_WIDTH_KEY)).toBe("380");

    // pointercancel 收尾也回到按下宽度，不写半途值。
    await act(async () => fire("pointerdown", 700));
    await act(async () => fire("pointermove", 680));
    await act(async () => fire("pointercancel", 700));
    expect(handle()!.dataset.dragging).toBeUndefined();
    expect(handle()!.getAttribute("aria-valuenow")).toBe("380");
    expect(scopedLocalStorage.getItem(CANVAS_WORKSPACE_PANEL_WIDTH_KEY)).toBe("380");

    // 丢失捕获同 pointercancel：回到按下宽度，不写半途值。
    await act(async () => fire("pointerdown", 700));
    await act(async () => fire("pointermove", 680));
    await act(async () => fire("lostpointercapture", 680));
    expect(handle()!.dataset.dragging).toBeUndefined();
    expect(handle()!.getAttribute("aria-valuenow")).toBe("380");
    expect(scopedLocalStorage.getItem(CANVAS_WORKSPACE_PANEL_WIDTH_KEY)).toBe("380");

    // 关闭后不渲染拖拽条。
    await paint(false);
    expect(handle()).toBeNull();
    await paint(true);

    // 卸载发生在拖拽中也不能抛错，并保留原持久化宽度（不回写半途值）。
    await act(async () => fire("pointerdown", 700));
    await act(async () => fire("pointermove", 680));
    await act(async () => root.unmount());
    host.remove();
    expect(scopedLocalStorage.getItem(CANVAS_WORKSPACE_PANEL_WIDTH_KEY)).toBe("380");
});
