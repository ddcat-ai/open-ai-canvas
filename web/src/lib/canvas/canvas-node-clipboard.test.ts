import assert from "node:assert/strict";
import test from "node:test";

import { canvasNodesClipboardHtml, canvasNodesClipboardMarker, canvasNodesClipboardPlainText, extractCanvasNodesMarker, isCanvasNodesClipboardPlainText } from "./canvas-node-clipboard";

test("plain text is the brand sentence, not the internal marker", () => {
    assert.equal(canvasNodesClipboardPlainText("影策"), "当前内容只能在影策画布中粘贴，如需复制图片，请使用右键菜单中“复制为图片”");
    assert.equal(canvasNodesClipboardPlainText(" 某品牌 "), "当前内容只能在某品牌画布中粘贴，如需复制图片，请使用右键菜单中“复制为图片”");
    assert.equal(canvasNodesClipboardPlainText(""), "当前内容只能在影策画布中粘贴，如需复制图片，请使用右键菜单中“复制为图片”");
});

test("marker round-trips through custom format and html comment", () => {
    const marker = canvasNodesClipboardMarker(3, 123);
    assert.equal(marker, "open-ai-canvas-nodes:123:3");
    assert.equal(extractCanvasNodesMarker({ custom: marker }), marker);
    assert.equal(extractCanvasNodesMarker({ html: canvasNodesClipboardHtml(marker, canvasNodesClipboardPlainText("影策")) }), marker);
    assert.equal(extractCanvasNodesMarker({ plain: marker }), marker);
    assert.equal(extractCanvasNodesMarker({ plain: canvasNodesClipboardPlainText("影策") }), null);
});

test("plain text recognition covers sentence and legacy marker", () => {
    assert.equal(isCanvasNodesClipboardPlainText("当前内容只能在影策画布中粘贴，如需复制图片，请使用右键菜单中“复制为图片”"), true);
    assert.equal(isCanvasNodesClipboardPlainText("当前复制的内容只能在影策画布中识别"), true);
    assert.equal(isCanvasNodesClipboardPlainText("open-ai-canvas-nodes:1:1"), true);
    assert.equal(isCanvasNodesClipboardPlainText("普通文本"), false);
});
