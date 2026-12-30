import assert from "node:assert/strict";
import test from "node:test";

import { referenceReorderPreviewIds, referenceReorderShift, referenceReorderTargetIndex } from "./canvas-reference-reorder";

test("参考排序落点：过半格才换位并钳制在两端", () => {
    assert.equal(referenceReorderTargetIndex(0, 30, 72, 4), 0);
    assert.equal(referenceReorderTargetIndex(0, 40, 72, 4), 1);
    assert.equal(referenceReorderTargetIndex(0, 500, 72, 4), 3);
    assert.equal(referenceReorderTargetIndex(3, -500, 72, 4), 0);
    assert.equal(referenceReorderTargetIndex(1, 10, 0, 4), 1);
});

test("参考排序预览顺序与让位方向一致", () => {
    assert.deepEqual(referenceReorderPreviewIds(["a", "b", "c", "d"], 0, 2), ["b", "c", "a", "d"]);
    assert.deepEqual(referenceReorderPreviewIds(["a", "b", "c", "d"], 3, 1), ["a", "d", "b", "c"]);
    assert.deepEqual(
        [0, 1, 2, 3].map((index) => referenceReorderShift(index, 0, 2)),
        [0, -1, -1, 0],
    );
    assert.deepEqual(
        [0, 1, 2, 3].map((index) => referenceReorderShift(index, 3, 1)),
        [0, 1, 1, 0],
    );
});
