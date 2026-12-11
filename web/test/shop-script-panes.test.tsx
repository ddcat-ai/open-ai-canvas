import { afterAll, afterEach, beforeEach, expect, test } from "bun:test";
import { Window } from "happy-dom";
import { readFileSync } from "node:fs";
import type { ComponentProps } from "react";

const dom = new Window({ url: "http://localhost/" });
const observers = new Set<TestResizeObserver>();
class TestResizeObserver {
    constructor(private callback: () => void) {}
    observe() {
        observers.add(this);
    }
    disconnect() {
        observers.delete(this);
    }
    notify() {
        this.callback();
    }
}
const originals = new Map<string, PropertyDescriptor | undefined>();
for (const [key, value] of Object.entries({
    window: dom,
    document: dom.document,
    navigator: dom.navigator,
    HTMLElement: dom.HTMLElement,
    Element: dom.Element,
    Node: dom.Node,
    ResizeObserver: TestResizeObserver,
    IS_REACT_ACT_ENVIRONMENT: true,
})) {
    originals.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value });
}

const { act } = await import("react");
const { createRoot } = await import("react-dom/client");
const { ResizablePanes } = await import("../src/pages/shop/resizable-panes");
type PaneProps = ComponentProps<typeof ResizablePanes>;
let host: HTMLDivElement;
let root: ReturnType<typeof createRoot>;
let containerWidth = 2400;

beforeEach(() => {
    dom.innerWidth = 2560;
    containerWidth = 2400;
    dom.localStorage.clear();
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
});
afterEach(async () => {
    await act(async () => root.unmount());
    host.remove();
    expect(observers.size).toBe(0);
});
afterAll(() => {
    dom.happyDOM.abort();
    for (const [key, value] of originals) {
        if (value) Object.defineProperty(globalThis, key, value);
        else Reflect.deleteProperty(globalThis, key);
    }
});

async function renderPanes(props: Partial<PaneProps> = {}) {
    await act(async () =>
        root.render(
            <ResizablePanes
                storageKey="shop-script"
                className="ss-script-page"
                defaults={{ left: 268, right: 340 }}
                rightLimits={{ min: 260, max: Number.POSITIVE_INFINITY }}
                centerMin={400}
                left={<nav>创作功能</nav>}
                center={<main>创作输入区</main>}
                right={<aside>视频作品</aside>}
                {...props}
            />,
        ),
    );
    const element = host.querySelector<HTMLElement>(".rp-panes")!;
    Object.defineProperty(element, "clientWidth", { configurable: true, get: () => containerWidth });
    await act(async () => {
        for (const observer of observers) observer.notify();
    });
    return element;
}
function widths() {
    const element = host.querySelector<HTMLElement>(".rp-panes")!;
    return { left: parseFloat(element.style.getPropertyValue("--rp-left")), right: parseFloat(element.style.getPropertyValue("--rp-right")) };
}
async function drag(side: "left" | "right", delta: number) {
    const handle = host.querySelector(`.rp-handle.is-${side}`)!;
    await act(async () => handle.dispatchEvent(new dom.PointerEvent("pointerdown", { bubbles: true, clientX: 1000 }) as unknown as Event));
    await act(async () => dom.dispatchEvent(new dom.PointerEvent("pointermove", { clientX: 1000 + delta })));
    await act(async () => dom.dispatchEvent(new dom.PointerEvent("pointerup")));
}

// DOM 测试模拟容器尺寸，不把它当成浏览器排版验收。
test("剧本作品栏可拖到1600px并保留创作区，不受620px上限限制", async () => {
    await renderPanes();
    await drag("right", -1260);
    expect(widths()).toEqual({ left: 268, right: 1600 });
    expect(containerWidth - widths().left - widths().right).toBeGreaterThanOrEqual(400);
    expect(JSON.parse(dom.localStorage.getItem("meiye.panes.shop-script")!)).toEqual(widths());
    expect(document.body.style.cursor).toBe("");
    expect(document.body.style.userSelect).toBe("");
});

test("拖到边界时按实际容器宽度限制，不能继续挤压创作区", async () => {
    await renderPanes();
    await drag("right", -10000);
    expect(widths()).toEqual({ left: 268, right: 1720 });
    expect(containerWidth - widths().left - widths().right).toBe(412);
    await drag("right", 10000);
    expect(widths()).toEqual({ left: 268, right: 260 });
});

test("键盘调整与双击复位仍然可用", async () => {
    dom.localStorage.setItem("meiye.panes.shop-script", JSON.stringify({ left: 268, right: 1000 }));
    await renderPanes();
    const handle = host.querySelector(".rp-handle.is-right")!;
    await act(async () => handle.dispatchEvent(new dom.KeyboardEvent("keydown", { bubbles: true, key: "ArrowLeft", shiftKey: true }) as unknown as Event));
    expect(widths().right).toBe(1040);
    await act(async () => handle.dispatchEvent(new dom.KeyboardEvent("keydown", { bubbles: true, key: "ArrowRight" }) as unknown as Event));
    expect(widths().right).toBe(1028);
    await act(async () => handle.dispatchEvent(new dom.MouseEvent("dblclick", { bubbles: true }) as unknown as Event));
    expect(widths()).toEqual({ left: 268, right: 340 });
});

test("重新打开时恢复已保存的超宽作品栏", async () => {
    dom.localStorage.setItem("meiye.panes.shop-script", JSON.stringify({ left: 268, right: 1600 }));
    await renderPanes();
    expect(widths()).toEqual({ left: 268, right: 1600 });
});

test("容器收窄但窗口不变时仍收缩右栏", async () => {
    dom.localStorage.setItem("meiye.panes.shop-script", JSON.stringify({ left: 268, right: 1600 }));
    await renderPanes();
    containerWidth = 1100;
    await act(async () => {
        for (const observer of observers) observer.notify();
    });
    expect(widths()).toEqual({ left: 268, right: 420 });
});

test("小桌面先缩右栏再缩左栏，保留400px创作区", async () => {
    await renderPanes();
    containerWidth = 950;
    dom.innerWidth = 1100;
    await act(async () => dom.dispatchEvent(new dom.Event("resize")));
    expect(widths()).toEqual({ left: 268, right: 270 });
    containerWidth = 900;
    await act(async () => {
        for (const observer of observers) observer.notify();
    });
    expect(widths()).toEqual({ left: 228, right: 260 });
});

test("切换到手机上下布局不覆盖桌面拖拽设置", async () => {
    dom.localStorage.setItem("meiye.panes.shop-script", JSON.stringify({ left: 268, right: 1600 }));
    await renderPanes();
    dom.innerWidth = 390;
    containerWidth = 390;
    await act(async () => {
        dom.dispatchEvent(new dom.Event("resize"));
        for (const observer of observers) observer.notify();
    });
    expect(widths()).toEqual({ left: 268, right: 1600 });
    expect(JSON.parse(dom.localStorage.getItem("meiye.panes.shop-script")!)).toEqual(widths());
    dom.innerWidth = 2560;
    containerWidth = 2400;
    await act(async () => dom.dispatchEvent(new dom.Event("resize")));
    expect(widths()).toEqual({ left: 268, right: 1600 });
});

test("非法缓存数值回到默认宽度，不产生Infinity或NaN样式", async () => {
    dom.localStorage.setItem("meiye.panes.shop-script", '{"left":1e400,"right":1e400}');
    await renderPanes();
    expect(widths()).toEqual({ left: 268, right: 340 });
});

test("其他页面仍使用原有620px右栏上限", async () => {
    await renderPanes({ storageKey: "shop-video", rightLimits: undefined, centerMin: undefined });
    await drag("right", -2000);
    expect(widths()).toEqual({ left: 268, right: 620 });
    await drag("left", 10000);
    expect(widths()).toEqual({ left: 420, right: 620 });
});

test("重复渲染和尺寸通知不会重复订阅或修改相同宽度", async () => {
    await renderPanes();
    const observer = [...observers][0];
    await renderPanes();
    expect(observers.size).toBe(1);
    expect([...observers][0]).toBe(observer);
    expect(widths()).toEqual({ left: 268, right: 340 });
});

test("剧本页面启用超宽配置，窄创作栏换行且保留移动端单栏", () => {
    const page = readFileSync(new URL("../src/pages/shop/shop-script.tsx", import.meta.url), "utf8");
    const css = readFileSync(new URL("../src/pages/shop/script/script.css", import.meta.url), "utf8");
    const panesCSS = readFileSync(new URL("../src/pages/shop/resizable-panes.css", import.meta.url), "utf8");
    expect(page).toContain('className="sp-page ss-page ss-script-page ms-scope"');
    expect(page).toContain("rightLimits={{ min: 260, max: Number.POSITIVE_INFINITY }}");
    expect(page).toContain("centerMin={400}");
    expect(css).toContain("container: script-center / inline-size");
    expect(css).toContain("@container script-center (max-width: 520px)");
    expect(css).toMatch(/\.ss-script-page \.ss-bar > \.ss-pop\s*\{\s*flex-basis: 100%;/);
    expect(panesCSS).toMatch(/@media \(max-width: 1024px\)[\s\S]*grid-template-columns: minmax\(0, 1fr\)/);
    expect(panesCSS).toMatch(/@media \(max-width: 1024px\)[\s\S]*\.rp-handle\s*\{\s*display: none/);
});
