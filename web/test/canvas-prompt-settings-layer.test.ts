import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { Window } from "happy-dom";
import { expandedPromptPopupContainer } from "../src/components/canvas/canvas-node-prompt-panel";

const panel = readFileSync(new URL("../src/components/canvas/canvas-node-prompt-panel.tsx", import.meta.url), "utf8");
const popoverBlock = (component: string) => panel.split(`<${component}`)[1]?.split("/>")[0] || "";

test("放大编辑时图像与视频设置浮层挂进弹窗，并与未放大保持同一位置", () => {
    // 放大编辑弹窗位于提示词优化 Popover 的层级上下文里（z-index 1200），
    // 固定在 --z-dialog-popover 的设置浮层挂到 body 会被弹窗盖住。
    for (const component of ["CanvasImageSettingsPopover", "CanvasVideoSettingsPopover", "CanvasAudioSettingsPopover"]) {
        const block = popoverBlock(component);
        expect(block).toContain("getPopupContainer={expanded ? expandedPromptPopupContainer : undefined}");
        expect(block).not.toMatch(/placement=\{expanded/);
    }
});

test("放大编辑的浮层容器取最近的弹窗，不在弹窗内时回到 body", () => {
    const dom = new Window({ url: "http://localhost/" });
    const original = Object.getOwnPropertyDescriptor(globalThis, "document");
    Object.defineProperty(globalThis, "document", { configurable: true, value: dom.document });
    try {
        const dialog = dom.document.createElement("div");
        dialog.className = "ant-modal";
        const trigger = dom.document.createElement("button");
        const looseTrigger = dom.document.createElement("button");
        dialog.append(trigger);
        dom.document.body.append(dialog, looseTrigger);

        expect(expandedPromptPopupContainer(trigger)).toBe(dialog);
        expect(expandedPromptPopupContainer(looseTrigger)).toBe(dom.document.body);
    } finally {
        if (original) Object.defineProperty(globalThis, "document", original);
        else Reflect.deleteProperty(globalThis, "document");
        dom.happyDOM.abort();
    }
});
