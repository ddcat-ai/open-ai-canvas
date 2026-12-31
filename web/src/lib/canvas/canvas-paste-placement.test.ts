import assert from "node:assert/strict";
import test from "node:test";

// @ts-expect-error -- Node 原生 TypeScript 测试运行器需要保留扩展名。
import { resolveCanvasPasteOffset, type CanvasNodeRect } from "./canvas-paste-placement.ts";

const node = (x: number, y: number, width = 200, height = 100): CanvasNodeRect => ({ position: { x, y }, width, height });

test("无重叠时整组左上角落在鼠标处", () => {
    const offset = resolveCanvasPasteOffset([node(0, 0)], [node(1000, 1000)], { x: 300, y: 400 });
    assert.deepEqual(offset, { x: 300, y: 400 });
});

test("整组粘贴保持相对位置且包围盒左上角对齐鼠标", () => {
    const group = [node(100, 50), node(400, 250)];
    const offset = resolveCanvasPasteOffset(group, [], { x: 10, y: 20 });
    assert.deepEqual(offset, { x: -90, y: -30 });
    assert.equal(group[1].position.x + offset.x - (group[0].position.x + offset.x), 300);
    assert.equal(group[1].position.y + offset.y - (group[0].position.y + offset.y), 200);
});

test("锚点被占时优先放右边，贴边留 24 间距", () => {
    const offset = resolveCanvasPasteOffset([node(0, 0)], [node(300, 400)], { x: 300, y: 400 });
    // 右边：已有节点右边缘 500 + 24 = 524，同高，不往下跳
    assert.deepEqual(offset, { x: 524, y: 400 });
    assert.equal(offset.x - (300 + 200), 24);
});

test("右边没位置时放下边", () => {
    const existing = [node(0, 0), node(224, 0)];
    const offset = resolveCanvasPasteOffset([node(0, 0)], existing, { x: 0, y: 0 });
    assert.deepEqual(offset, { x: 0, y: 124 });
});

test("右、下都没位置时放右下", () => {
    const existing = [node(0, 0), node(224, 0), node(0, 124)];
    const offset = resolveCanvasPasteOffset([node(0, 0)], existing, { x: 0, y: 0 });
    assert.deepEqual(offset, { x: 224, y: 124 });
});

test("连续粘贴依次填右、下、右下、再往右，紧挨排布不重叠", () => {
    const existing = [node(0, 0)];
    const placed: { x: number; y: number }[] = [];
    for (let i = 0; i < 4; i += 1) {
        const offset = resolveCanvasPasteOffset([node(0, 0)], existing, { x: 0, y: 0 });
        placed.push(offset);
        existing.push(node(offset.x, offset.y));
    }
    assert.deepEqual(placed, [
        { x: 224, y: 0 },
        { x: 0, y: 124 },
        { x: 224, y: 124 },
        { x: 448, y: 0 },
    ]);
    // 相邻节点间距恰为 24，不再整格跳远
    assert.equal(placed[0].x - 200, 24);
    assert.equal(placed[1].y - 100, 24);
});

test("部分重叠时贴已有节点边缘最小错开", () => {
    // 锚点压住已有节点左半边：右边候选 = 已有右边缘 300 + 24
    const offset = resolveCanvasPasteOffset([node(0, 0)], [node(100, 0)], { x: 0, y: 0 });
    assert.deepEqual(offset, { x: 324, y: 0 });
});

test("仅边缘相接不算重叠，仍放鼠标处", () => {
    const offset = resolveCanvasPasteOffset([node(0, 0)], [node(200, 0), node(0, 100)], { x: 0, y: 0 });
    assert.deepEqual(offset, { x: 0, y: 0 });
});
