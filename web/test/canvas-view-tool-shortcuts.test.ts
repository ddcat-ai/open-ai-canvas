import { describe, expect, test } from "bun:test";
import { resolve } from "node:path";

import { resolveCanvasViewToolShortcut, type CanvasViewToolShortcutInput } from "../src/components/canvas/canvas-view-tool-shortcuts";

type FakeElement = { closest: (selector: string) => FakeElement | null; ownerDocument?: FakeDocument };
type FakeDocument = {
    designMode: string;
    activeElement: FakeElement | null;
    querySelectorAll: (selector: string) => FakeElement[];
};

const doc = (overrides: Partial<FakeDocument> = {}): FakeDocument => ({
    designMode: "off",
    activeElement: null,
    querySelectorAll: () => [],
    ...overrides,
});
const input = (overrides: Partial<CanvasViewToolShortcutInput> = {}): CanvasViewToolShortcutInput => ({
    key: "v",
    ctrlKey: false,
    metaKey: false,
    altKey: false,
    shiftKey: false,
    repeat: false,
    isComposing: false,
    target: null,
    ...overrides,
});

describe("V/H 工具快捷键", () => {
    test("V=移动（box-select）、H=抓手（move），大小写均可", () => {
        const fakeDoc = doc() as unknown as Document;
        expect(resolveCanvasViewToolShortcut(input({ key: "v" }), fakeDoc)).toBe("box-select");
        expect(resolveCanvasViewToolShortcut(input({ key: "V" }), fakeDoc)).toBe("box-select");
        expect(resolveCanvasViewToolShortcut(input({ key: "h" }), fakeDoc)).toBe("move");
        expect(resolveCanvasViewToolShortcut(input({ key: "H" }), fakeDoc)).toBe("move");
    });

    test("有修饰键、重复或输入法合成时不触发", () => {
        const fakeDoc = doc() as unknown as Document;
        for (const patch of [{ ctrlKey: true }, { metaKey: true }, { altKey: true }, { shiftKey: true }, { repeat: true }, { isComposing: true }] as const) {
            expect(resolveCanvasViewToolShortcut(input(patch), fakeDoc)).toBeNull();
        }
    });

    test("非 V/H 按键不处理", () => {
        const fakeDoc = doc() as unknown as Document;
        expect(resolveCanvasViewToolShortcut(input({ key: "b" }), fakeDoc)).toBeNull();
        expect(resolveCanvasViewToolShortcut(input({ key: "Escape" }), fakeDoc)).toBeNull();
    });

    test("焦点在输入框、按钮、页签、菜单项等交互控件时防穿透", () => {
        const target = { closest: (selector: string) => (selector.includes("input") ? ({} as FakeElement) : null) } as FakeElement;
        expect(resolveCanvasViewToolShortcut(input({ target }), doc() as unknown as Document)).toBeNull();
        const button = { closest: () => ({}) as FakeElement } as FakeElement;
        expect(resolveCanvasViewToolShortcut(input({ target: button }), doc() as unknown as Document)).toBeNull();
    });

    test("activeElement 在交互控件里时也防穿透", () => {
        const activeElement = { closest: () => ({}) as FakeElement } as FakeElement;
        expect(resolveCanvasViewToolShortcut(input(), doc({ activeElement }) as unknown as Document)).toBeNull();
    });

    test("可见浮层打开时让位；隐藏浮层不拦截", () => {
        const visibleOverlay: FakeElement = { closest: () => null, getClientRects: () => [{}] } as unknown as FakeElement;
        const hiddenOverlay: FakeElement = { closest: (selector: string) => (selector.includes("hidden") ? ({} as FakeElement) : null), getClientRects: () => [] } as unknown as FakeElement;
        expect(resolveCanvasViewToolShortcut(input(), doc({ querySelectorAll: () => [visibleOverlay] }) as unknown as Document)).toBeNull();
        expect(resolveCanvasViewToolShortcut(input(), doc({ querySelectorAll: () => [hiddenOverlay] }) as unknown as Document)).toBe("box-select");
    });

    test("设计模式 on 时不触发", () => {
        expect(resolveCanvasViewToolShortcut(input(), doc({ designMode: "on" }) as unknown as Document)).toBeNull();
    });
});

test("V/H 集成：真实窗口事件切换工具，输入框/按钮/修饰键不穿透", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/canvas-view-tool-shortcuts.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 20000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
}, 25000);
