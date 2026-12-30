import assert from "node:assert/strict";
import test from "node:test";

// @ts-expect-error -- Node 原生 TypeScript 测试运行器需要保留扩展名。
import { canvasMenuWheelBoundary, scrollCanvasMenuWheel } from "./canvas-wheel-intent.ts";

function fakeElement(overrides: Record<string, unknown> = {}) {
    return {
        parentElement: null,
        scrollTop: 0,
        scrollLeft: 0,
        scrollHeight: 100,
        clientHeight: 100,
        scrollWidth: 100,
        clientWidth: 100,
        closest: () => null,
        ...overrides,
    } as never;
}

test("节点工具条、二级菜单面板与下拉弹层命中菜单滚轮边界，画布空白不命中", () => {
    const toolbar = fakeElement();
    const inToolbar = fakeElement({ closest: (selector: string) => (selector.includes("data-canvas-node-toolbar") ? toolbar : null) });
    assert.equal(canvasMenuWheelBoundary(inToolbar), toolbar);
    const panel = fakeElement();
    const inPanel = fakeElement({ closest: (selector: string) => (selector.includes("data-canvas-node-panel") ? panel : null) });
    assert.equal(canvasMenuWheelBoundary(inPanel), panel);
    const dropdown = fakeElement();
    const inDropdown = fakeElement({ closest: (selector: string) => (selector.includes("ant-select-dropdown") ? dropdown : null) });
    assert.equal(canvasMenuWheelBoundary(inDropdown), dropdown);
    assert.equal(canvasMenuWheelBoundary(fakeElement()), null);
    assert.equal(canvasMenuWheelBoundary(null), null);
});

test("菜单可滚时 Ctrl+滚轮滚菜单内容", () => {
    const panel = fakeElement({ scrollHeight: 400, clientHeight: 200 });
    const child = fakeElement({ parentElement: panel });
    assert.equal(scrollCanvasMenuWheel(panel, child, 0, 120), true);
    assert.equal((panel as { scrollTop: number }).scrollTop, 120);
});

test("菜单不可滚或已贴边时无事发生，不外溢到画布", () => {
    const panel = fakeElement({ scrollHeight: 200, clientHeight: 200 });
    assert.equal(scrollCanvasMenuWheel(panel, panel, 0, 120), false);
    const edge = fakeElement({ scrollHeight: 400, clientHeight: 200, scrollTop: 200 });
    assert.equal(scrollCanvasMenuWheel(edge, edge, 0, 120), false);
    assert.equal((edge as { scrollTop: number }).scrollTop, 200);
});
