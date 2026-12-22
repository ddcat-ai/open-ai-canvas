import assert from "node:assert/strict";
import test from "node:test";

// @ts-expect-error -- Node 原生 TypeScript 测试运行器需要保留扩展名。
import { canvasEdgePanDelta } from "./canvas-edge-pan.ts";

const rect = { left: 0, top: 0, width: 1000, height: 800 };

test("指针在画布中间不平移", () => {
    assert.deepEqual(canvasEdgePanDelta({ x: 500, y: 400 }, rect), { x: 0, y: 0 });
});

test("连线拖到右边缘朝右平移，越靠边越快", () => {
    const near = canvasEdgePanDelta({ x: 976, y: 400 }, rect);
    const edge = canvasEdgePanDelta({ x: 1000, y: 400 }, rect);
    assert.ok(near.x < 0);
    assert.ok(edge.x < near.x);
    assert.equal(edge.y, 0);
});

test("左上边缘朝左上平移，超出容器继续加速但有上限", () => {
    assert.deepEqual(canvasEdgePanDelta({ x: -100, y: -100 }, rect), { x: 24, y: 24 });
});

test("小容器守卫：轴向不超过两倍边缘区不平移", () => {
    assert.deepEqual(canvasEdgePanDelta({ x: 0, y: 0 }, { left: 0, top: 0, width: 96, height: 96 }), { x: 0, y: 0 });
    assert.equal(canvasEdgePanDelta({ x: 0, y: 400 }, { left: 0, top: 0, width: 96, height: 800 }).x, 0);
});
