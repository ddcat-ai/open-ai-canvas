import { afterAll, expect, jest, test } from "bun:test";
import { Window } from "happy-dom";

const dom = new Window({ url: "http://localhost/" });
const context2d = new Proxy({} as Record<string | symbol, unknown>, {
    get: (target, key) => (key in target ? target[key] : () => {}),
    set: (target, key, value) => {
        target[key] = value;
        return true;
    },
});
Object.defineProperty(dom.HTMLCanvasElement.prototype, "getContext", { configurable: true, value: () => context2d });
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    HTMLInputElement: dom.HTMLInputElement,
    HTMLTextAreaElement: dom.HTMLTextAreaElement,
    HTMLCanvasElement: dom.HTMLCanvasElement,
    Element: dom.Element,
    Node: dom.Node,
    SVGElement: dom.SVGElement,
    Event: dom.Event,
    CustomEvent: dom.CustomEvent,
    ResizeObserver: dom.ResizeObserver,
    getComputedStyle: dom.getComputedStyle.bind(dom),
    requestAnimationFrame: dom.requestAnimationFrame.bind(dom),
    cancelAnimationFrame: dom.cancelAnimationFrame.bind(dom),
    innerWidth: 1024,
    innerHeight: 768,
    IS_REACT_ACT_ENVIRONMENT: true,
}))
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });

const { act, useRef, useState } = await import("react");
const { createRoot } = await import("react-dom/client");
const { CanvasFreeformEmptyState, resolveCanvasEntryCards, CANVAS_ENTRY_CARD_DURATION_MS, CANVAS_ENTRY_STAGGER_MS, CANVAS_ENTRY_RIPPLE_DURATION_MS } = await import("@/components/canvas/canvas-short-drama-entry");
const { resolveCanvasCreateGroups, CanvasCreateMenu } = await import("@/components/canvas/canvas-create-menu");
const { CanvasNodeContextMenu, readCanvasLiveCamera } = await import("@/components/canvas/canvas-context-menu");
const { CANVAS_GRAPHICS_VIEWPORT_PREVIEW_EVENT } = await import("@/lib/canvas/canvas-live-viewport");
import type { ContextMenuState } from "@/types/canvas";

const noop = () => {};
afterAll(() => dom.happyDOM.abort());

const commandNames = ["text", "drawing", "script", "frame", "folder", "image", "project-character", "video", "preview", "audio", "workflow", "upload", "assets"];
const commands = commandNames.map((id, index) => ({ id, label: `命令${index}`, icon: null, section: id === "workflow" || id === "upload" || id === "assets" ? "resource" : "node", onClick: noop }));

test("入口配置只接受四张合规卡，坏配置整组拒绝", () => {
    const card = (id: string, action?: string) => ({ id, title: `节点${id}`, icon: "script", ...(action ? { action } : {}) });
    const base = { version: 1, enabled: true, items: ["a", "b", "c", "d"].map((id) => card(id)) };
    expect(resolveCanvasEntryCards(base).map((item) => item.id)).toEqual(["a", "b", "c", "d"]);
    expect(resolveCanvasEntryCards({ ...base, items: [...base.items, card("e")] })).toEqual([]);
    expect(resolveCanvasEntryCards({ ...base, items: [card("a"), card("a")] })).toEqual([]);
    expect(resolveCanvasEntryCards({ ...base, version: 2 })).toEqual([]);
    expect(resolveCanvasEntryCards({ ...base, items: [{ id: "a", title: "", icon: "script" }] })).toEqual([]);
    expect(resolveCanvasEntryCards({ ...base, items: [{ id: "a", title: "甲", icon: "unknown" }] })).toEqual([]);
    expect(resolveCanvasEntryCards({ ...base, items: [{ id: "a", title: "甲", icon: "script", action: "hack" }] })).toEqual([]);
    expect(resolveCanvasEntryCards({ ...base, items: [{ id: "a", title: "甲", icon: "script", action: "audio" }] }, { audio: false })).toEqual([]);
    expect(resolveCanvasEntryCards({ ...base, items: [{ id: "a", title: "甲", icon: "script", action: "audio" }] }, { audio: true })).toHaveLength(1);
});

test("创建菜单四卡引领、全部影策命令保留并由更多与搜索到达", () => {
    const full = resolveCanvasCreateGroups(commands, undefined, "");
    expect(full.primary.map((item) => item.id)).toEqual(["text", "image", "video", "audio"]);
    expect([...full.primary, ...full.moreNodes]).toHaveLength(commands.filter((item) => item.section === "node").length);
    expect(new Set([...full.primary, ...full.moreNodes].map((item) => item.id)).size).toBe(commands.filter((item) => item.section === "node").length);
    expect(full.secondary.map((item) => item.id)).toEqual(["workflow", "upload", "assets"]);
    const hit = resolveCanvasCreateGroups(commands, undefined, "命令6");
    expect(hit.primary).toEqual([]);
    expect(hit.moreNodes.map((item) => item.id)).toEqual(["project-character"]);
    expect(hit.secondary).toEqual([]);
    expect(resolveCanvasCreateGroups(commands, undefined, "不存在").moreNodes).toEqual([]);
});

test("空态真实入口：四卡触发命令、未生成节点前无副作用，菜单支持收起、搜索和键盘", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const calls: string[] = [];
    const menuCommands = commands.map((command, index) => ({ ...command, onClick: () => calls.push(command.id + `:${index}`) }));
    const root = createRoot(host);
    const bindViewport = (element: HTMLDivElement | null) => {
        if (!element) return;
        element.getBoundingClientRect = () => ({ left: 0, top: 0, right: 1024, bottom: 700, width: 1024, height: 700, x: 0, y: 0, toJSON: () => ({}) }) as DOMRect;
        element.getClientRects = () => [element.getBoundingClientRect()] as unknown as DOMRectList;
    };
    await act(async () =>
        root.render(
            <>
                <div data-canvas-viewport ref={bindViewport} />
                <CanvasFreeformEmptyState commands={menuCommands} allowEntrance={false} />
            </>,
        ),
    );
    const viewport = host.querySelector<HTMLElement>("[data-canvas-viewport]")!;
    const cards = Array.from(host.querySelectorAll<HTMLButtonElement>(".canvas-entry-board__card"));
    expect(cards).toHaveLength(4);
    expect(cards.map((card) => card.textContent)).toEqual(["分镜脚本", "角色卡", "图片", "视频"]);
    await act(async () => cards[2].click());
    expect(calls).toEqual(["image:5"]);
    expect(viewport.querySelector("[data-node-id]")).toBeNull();

    const trigger = host.querySelector<HTMLButtonElement>(".canvas-entry-board__card")!;
    await act(async () => trigger.dispatchEvent(new dom.MouseEvent("dblclick", { bubbles: true, cancelable: true, clientX: 100, clientY: 120 }) as unknown as Event));
    expect(viewport.querySelector("[data-node-id]")).toBeNull();

    await act(async () => root.unmount());
    host.remove();
});

test("自由画布创建菜单打开后四卡仍在、更多可展开所有命令、搜索无结果有反馈", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    const opened: string[] = [];
    const editable = commands.map((command, index) => ({ ...command, onClick: () => opened.push(command.id + `:${index}`) }));
    function Harness() {
        const [open, setOpen] = useState(true);
        return open ? <CanvasCreateMenu commands={editable} onDismiss={() => setOpen(false)} initialFocus="active" /> : null;
    }
    await act(async () => root.render(<Harness />));
    const menu = document.querySelector<HTMLElement>(".canvas-create-menu")!;
    expect(menu.querySelectorAll(".canvas-create-pinned")).toHaveLength(4);
    expect(menu.querySelector<HTMLButtonElement>("[data-menu-primary]")!.textContent).toContain("命令0");
    expect(document.activeElement === menu.querySelector("[data-menu-primary]")).toBe(true);
    const toggle = menu.querySelector<HTMLButtonElement>(".canvas-create-menu__more-toggle")!;
    const moreContent = document.getElementById(toggle.getAttribute("aria-controls")!)!;
    expect(moreContent.hidden).toBe(true);
    await act(async () => toggle.click());
    expect(moreContent.hidden).toBe(false);
    const reachable = Array.from(menu.querySelectorAll<HTMLButtonElement>("[role='menuitem']:not(:disabled)")).filter(
        (button) => !button.closest("[hidden]") && !button.classList.contains("canvas-create-menu__tool") && !button.classList.contains("canvas-create-menu__more-toggle"),
    );
    expect(new Set(reachable.map((button) => button.textContent)).size).toBe(commands.length);
    for (const id of ["drawing", "script", "frame", "folder", "video", "audio"]) {
        expect(Array.from(reachable).some((button) => button.textContent?.startsWith(`命令${commandNames.indexOf(id)}`))).toBe(true);
    }
    const searchToggle = menu.querySelector<HTMLButtonElement>(".canvas-create-menu__search-toggle")!;
    await act(async () => searchToggle.click());
    const search = menu.querySelector<HTMLInputElement>("input[role='combobox']")!;
    expect(document.activeElement === search).toBe(true);
    await act(async () => {
        const setter = Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!;
        setter.call(search, "不存在");
        search.dispatchEvent(new dom.Event("input", { bubbles: true }) as unknown as Event);
    });
    expect(menu.querySelector("[role='status']")?.textContent).toContain("没有匹配");
    await act(async () => {
        const setter = Object.getOwnPropertyDescriptor(dom.HTMLInputElement.prototype, "value")!.set!;
        setter.call(search, "命令0");
        search.dispatchEvent(new dom.Event("input", { bubbles: true }) as unknown as Event);
    });
    expect(menu.querySelectorAll(".canvas-create-pinned")).toHaveLength(1);
    await act(async () => {
        search.dispatchEvent(new dom.KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true, cancelable: true }) as unknown as Event);
    });
    expect(document.activeElement === menu.querySelector(".canvas-create-pinned")).toBe(true);
    await act(async () => root.unmount());
    host.remove();
});

test("右键与双击共用世界锚点菜单：相机变化逐帧重投影，菜单始终留在护边区", async () => {
    const host = document.createElement("div");
    document.body.append(host);
    const container = document.createElement("div");
    container.setAttribute("data-canvas-viewport", "");
    container.style.setProperty("--canvas-committed-scale", "2");
    container.style.setProperty("--canvas-live-scale", "2");
    container.getBoundingClientRect = () => ({ left: 50, top: 40, right: 850, bottom: 640, width: 800, height: 600, x: 50, y: 40, toJSON: () => ({}) }) as DOMRect;
    const world = document.createElement("div");
    world.setAttribute("data-canvas-world-layer", "");
    world.style.transform = "translate3d(30px, 50px, 0) scale(1.5)";
    container.append(world);
    host.before(container);
    container.style.removeProperty("--canvas-committed-scale");
    container.style.removeProperty("--canvas-live-scale");
    expect(readCanvasLiveCamera(container).k).toBe(1.5);
    container.style.setProperty("--canvas-committed-scale", "2");
    expect(readCanvasLiveCamera(container)).toEqual({ x: 30, y: 50, k: 3 });
    const containerRef = { current: container as HTMLDivElement };
    const menu: ContextMenuState = { type: "canvas", x: 1, y: 1, position: { x: 10, y: 20 }, createOpen: true };
    const root = createRoot(host);
    const adds: string[] = [];
    await act(async () =>
        root.render(
            <CanvasNodeContextMenu
                menu={menu}
                containerRef={containerRef}
                canUndo={false}
                canRedo={false}
                canPaste={false}
                onClose={noop}
                onAddNode={(type) => adds.push(type)}
                onAddFolder={noop}
                onChooseStyle={noop}
                onOpenPrevis={noop}
                onUpload={noop}
                onOpenAssets={noop}
                onOpenProjectCharacters={noop}
                onUndo={noop}
                onRedo={noop}
                onPaste={noop}
                onCopyNode={noop}
                onCreateGenerationCopy={noop}
                onDuplicate={noop}
                onDelete={noop}
                onSaveAsset={noop}
                onViewMedia={noop}
                onEditText={noop}
                onOpenDrawing={noop}
                onGenerateImage={noop}
                onCopyContent={noop}
                onCopyMediaUrl={noop}
                onUploadToArkPrivateAsset={noop}
                onSetAssetCategory={noop}
                onToggleFrame={noop}
            />,
        ),
    );
    const addLayer = document.querySelector<HTMLElement>("[data-canvas-command-layer^='canvas-context-add']")!;
    expect(addLayer).not.toBeNull();
    expect(document.querySelectorAll("[data-canvas-command-layer^='canvas-context-root']").length).toBe(0);
    expect(addLayer.style.left).toBe("110px");
    expect(addLayer.style.top).toBe("150px");
    expect(adds).toEqual([]);
    world.style.transform = "translate3d(-25px, 80px, 0) scale(0.5)";
    await act(async () => {
        container.dispatchEvent(new dom.CustomEvent(CANVAS_GRAPHICS_VIEWPORT_PREVIEW_EVENT, { detail: { x: -25, y: 80, k: 1 } }) as unknown as Event);
    });
    expect(readCanvasLiveCamera(container)).toEqual({ x: -25, y: 80, k: 1 });
    expect(addLayer.style.left).toBe("35px");
    expect(addLayer.style.top).toBe("140px");
    // 世界菜单没有先选类型就创建节点。
    const first = addLayer.querySelector<HTMLButtonElement>("[data-menu-primary]")!;
    expect(first.textContent).toContain("文本");
    await act(async () => first.click());
    expect(adds).toEqual(["text"]);
    await act(async () => root.unmount());
    container.remove();
    host.remove();
});

test("空态入场时钟：卡片 580ms、步进 80ms、波纹独立 980ms，标记仅消费一次", async () => {
    expect(CANVAS_ENTRY_CARD_DURATION_MS).toBe(580);
    expect(CANVAS_ENTRY_STAGGER_MS).toBe(80);
    expect(CANVAS_ENTRY_RIPPLE_DURATION_MS).toBe(980);
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    let consumed = 0;
    const clock = jest.useFakeTimers();
    const bindViewport = (element: HTMLDivElement | null) => {
        if (!element) return;
        element.getBoundingClientRect = () => ({ left: 0, top: 0, right: 1024, bottom: 700, width: 1024, height: 700, x: 0, y: 0, toJSON: () => ({}) }) as DOMRect;
        element.getClientRects = () => [element.getBoundingClientRect()] as unknown as DOMRectList;
    };
    const view = (allow: boolean) => (
        <>
            <div data-canvas-viewport ref={bindViewport} />
            <CanvasFreeformEmptyState commands={commands} allowEntrance={allow} onEntranceConsumed={() => consumed++} />
        </>
    );
    const advance = (ms: number) =>
        act(async () => {
            clock.advanceTimersByTime(ms);
        });
    try {
        await act(async () => root.render(view(true)));
        const stage = host.querySelector<HTMLElement>("[data-canvas-entry]")!;
        const ripple = () => Boolean(stage.querySelector("canvas.canvas-entry-board__ripple"));
        expect(stage.dataset.cardsEntrance).toBe("pending");
        expect(stage.dataset.entrance).toBe("pending");
        expect(ripple()).toBe(true);
        expect(Array.from(stage.querySelectorAll<HTMLElement>(".canvas-entry-board__card"), (item) => item.style.getPropertyValue("--entry-index"))).toEqual(["0", "1", "2", "3"]);
        await advance(819);
        expect(consumed).toBe(0);
        await advance(1);
        expect(consumed).toBe(1);
        expect(stage.dataset.cardsEntrance).toBe("ready");
        expect(ripple()).toBe(true);
        await act(async () => root.render(view(false)));
        await advance(159);
        expect(consumed).toBe(1);
        expect(ripple()).toBe(true);
        expect(stage.dataset.cardsEntrance).toBe("ready");
        await advance(1);
        expect(ripple()).toBe(false);
    } finally {
        await act(async () => root.unmount());
        host.remove();
        clock.useRealTimers();
    }
});
