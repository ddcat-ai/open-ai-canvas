import assert from "node:assert/strict";
import test from "node:test";

import { canvasDragDimKeepNodeIds } from "./canvas-drag-dim";

test("拖节点时只有被拖节点保持正常，连线另一端也变灰", () => {
    const keep = canvasDragDimKeepNodeIds({ activeNodeIds: ["a"] });
    assert.deepEqual([...keep], ["a"]);
});

test("多选一起拖时只有被拖节点保持正常", () => {
    const keep = canvasDragDimKeepNodeIds({ activeNodeIds: ["b", "d"] });
    assert.deepEqual([...keep].sort(), ["b", "d"]);
});

test("拖连线时源节点与悬停落点目标保持正常，源已有连线另一端变灰", () => {
    const keep = canvasDragDimKeepNodeIds({ activeNodeIds: ["a"], extraKeepNodeIds: ["e", null, undefined] });
    assert.deepEqual([...keep].sort(), ["a", "e"]);
});

test("无连线的孤立节点只保留自身", () => {
    const keep = canvasDragDimKeepNodeIds({ activeNodeIds: ["z"] });
    assert.deepEqual([...keep], ["z"]);
});
