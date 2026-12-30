import assert from "node:assert/strict";
import test from "node:test";

import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";
import { ensureMediaNodeMinimumSize, fitVideoNodeToSource, preserveImageNodeSize } from "./canvas-node-size";

const node = (type: CanvasNodeType, width: number, height: number, metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData => ({ id: "n1", type, title: "节点", position: { x: 123, y: 456 }, width, height, metadata }) as CanvasNodeData;

test("图片节点加载后尺寸位置不变（非手动、原图比例不同）", () => {
    const input = node(CanvasNodeType.Image, 300, 300, { content: "x", naturalWidth: 4000, naturalHeight: 1000 });
    const out = ensureMediaNodeMinimumSize(input);
    assert.equal(out, input);
    assert.deepEqual([out.width, out.height, out.position], [300, 300, { x: 123, y: 456 }]);
});

test("图片节点小尺寸不被最小尺寸撑大，标题修正保留", () => {
    const input = { ...node(CanvasNodeType.Image, 100, 80, { content: "x", naturalWidth: 4000, naturalHeight: 3000 }), title: "New Generation" };
    const out = ensureMediaNodeMinimumSize(input);
    assert.deepEqual([out.width, out.height, out.position, out.title], [100, 80, { x: 123, y: 456 }, "图片"]);
});

test("视频节点加载后尺寸位置不变（竖屏不校正横框）", () => {
    const input = node(CanvasNodeType.Video, 720, 405, { content: "x", naturalWidth: 1080, naturalHeight: 1920 });
    assert.equal(ensureMediaNodeMinimumSize(input), input);
    assert.equal(fitVideoNodeToSource(input, 1080, 1920), input);
});

test("手动/锁定节点同样不变", () => {
    const input = node(CanvasNodeType.Image, 250, 900, { manualSize: true, naturalWidth: 1000, naturalHeight: 1000 });
    assert.equal(ensureMediaNodeMinimumSize(input), input);
});

test("尺寸为 0 时按原图比例兜底，位置不动", () => {
    const out = ensureMediaNodeMinimumSize(node(CanvasNodeType.Image, 0, 0, { naturalWidth: 1600, naturalHeight: 900 }));
    assert.ok(out.width > 0 && out.height > 0);
    assert.ok(Math.abs(out.width / out.height - 16 / 9) < 0.01);
    assert.deepEqual(out.position, { x: 123, y: 456 });
    const video = ensureMediaNodeMinimumSize(node(CanvasNodeType.Video, 0, 0, {}));
    assert.deepEqual([video.width, video.height], [720, 405]);
});

test("生成回填保持占位框尺寸，仅异常时用建议尺寸", () => {
    assert.deepEqual(preserveImageNodeSize(node(CanvasNodeType.Image, 360, 640), { width: 720, height: 405 }), { width: 360, height: 640 });
    assert.deepEqual(preserveImageNodeSize(node(CanvasNodeType.Image, 0, 0), { width: 720, height: 405 }), { width: 720, height: 405 });
    assert.deepEqual(preserveImageNodeSize(null, { width: 720, height: 405 }), { width: 720, height: 405 });
});
