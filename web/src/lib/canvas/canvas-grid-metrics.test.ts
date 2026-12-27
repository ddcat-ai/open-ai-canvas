import assert from "node:assert/strict";
import test from "node:test";

// @ts-expect-error -- Node 原生 TypeScript 测试运行器需要保留扩展名。
import { canvasGridMetrics } from "./canvas-live-viewport.ts";

test("点阵间距随缩放与画布内容同比例变化", () => {
    assert.equal(canvasGridMetrics({ x: 0, y: 0, k: 1 }, 24).spacing, 24);
    assert.equal(canvasGridMetrics({ x: 0, y: 0, k: 2 }, 24).spacing, 48);
    assert.equal(canvasGridMetrics({ x: 0, y: 0, k: 0.5 }, 24).spacing, 12);
    assert.ok(Math.abs(canvasGridMetrics({ x: 0, y: 0, k: 0.1 }, 24).spacing - 2.4) < 1e-9);
    assert.equal(canvasGridMetrics({ x: 0, y: 0, k: 1.5 }, 32).spacing, 48);
});

test("平移跟随 offset 并按间距取模对齐不跳动", () => {
    const a = canvasGridMetrics({ x: 0, y: 0, k: 1 }, 24);
    const b = canvasGridMetrics({ x: 10, y: -10, k: 1 }, 24);
    assert.equal((b.offsetX - a.offsetX + 24) % 24, 10);
    assert.equal((b.offsetY - a.offsetY + 24) % 24, 14);
    // 平移整整一个间距，点阵位置不变。
    const c = canvasGridMetrics({ x: 24, y: 48, k: 1 }, 24);
    assert.equal(c.offsetX, a.offsetX);
    assert.equal(c.offsetY, a.offsetY);
});

test("点阵低倍率下保持最小屏幕间距，平移仍按实际间距取模", () => {
    const metrics = canvasGridMetrics({ x: -81, y: 0, k: 0.05 }, 36, 24);
    assert.equal(metrics.spacing, 24);
    assert.equal(metrics.offsetX, 23);
    assert.deepEqual(canvasGridMetrics({ x: -57, y: 0, k: 0.5 }, 36, 24), metrics);
    assert.equal(canvasGridMetrics({ x: 0, y: 0, k: 1 }, 36, 24).spacing, 36);
});
