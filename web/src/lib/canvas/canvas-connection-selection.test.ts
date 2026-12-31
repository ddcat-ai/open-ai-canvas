import assert from "node:assert/strict";
import test from "node:test";

import { canvasConnectionCurveIntersectsRect } from "./canvas-connection-selection";

const curve = [
    { x: 0, y: 0 },
    { x: 50, y: 0 },
    { x: 50, y: 100 },
    { x: 100, y: 100 },
] as const;

test("框选连线：选框碰到曲线即命中", () => {
    assert.equal(canvasConnectionCurveIntersectsRect(...curve, { left: 40, top: 40, right: 60, bottom: 60 }), true);
});

test("框选连线：选框完全框住连线命中", () => {
    assert.equal(canvasConnectionCurveIntersectsRect(...curve, { left: -10, top: -10, right: 110, bottom: 110 }), true);
});

test("框选连线：选框不碰曲线不命中", () => {
    assert.equal(canvasConnectionCurveIntersectsRect(...curve, { left: 0, top: 60, right: 20, bottom: 90 }), false);
});
