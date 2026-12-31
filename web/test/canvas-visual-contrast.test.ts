import { describe, expect, test } from "bun:test";
import { Window } from "happy-dom";
import { readFileSync } from "node:fs";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { CanvasGrid } from "../src/components/canvas/canvas-viewport";
import { CanvasNode } from "../src/components/canvas/canvas-node";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

import { canvasThemes } from "../src/lib/canvas-theme";

describe("canvas visual contrast", () => {
    test("uses white light surfaces and contrasting dark canvas surfaces", () => {
        expect(canvasThemes.light.canvas.background.toLowerCase()).toBe(canvasThemes.light.node.fill.toLowerCase());
        expect(canvasThemes.dark.canvas.background.toLowerCase()).not.toBe(canvasThemes.dark.node.fill.toLowerCase());
        expect(canvasThemes.light.node.panel.toLowerCase()).toBe(canvasThemes.light.canvas.background.toLowerCase());
        expect(canvasThemes.dark.node.panel.toLowerCase()).not.toBe(canvasThemes.dark.canvas.background.toLowerCase());
    });

    test("changes only the canvas substrate while retaining original surfaces", () => {
        expect(canvasThemes.light.canvas.background).toBe("#FFFFFF");
        expect(canvasThemes.light.node.fill).toBe("#ffffff");
        expect(canvasThemes.light.node.edge).toBe("rgba(15,23,42,.16)");
        expect(canvasThemes.light.node.shadow).toBe("0 6px 18px rgba(15,23,42,.08)");
        expect(canvasThemes.light.node.hoverShadow).toBe("0 10px 24px rgba(15,23,42,.12)");
        expect(canvasThemes.light.toolbar.panel).toBe("rgba(255,255,255,.94)");
        expect(canvasThemes.light.spatial.elevated).toBe("rgba(255,255,255,.94)");

        expect(canvasThemes.dark.canvas.background).toBe("#1A1A1A");
        expect(canvasThemes.dark.node.fill).toBe("#181818");
        expect(canvasThemes.dark.node.edge).toBe("rgba(255,255,255,.18)");
        expect(canvasThemes.dark.node.shadow).toBe("0 8px 24px rgba(0,0,0,.34)");
        expect(canvasThemes.dark.node.hoverShadow).toBe("0 12px 30px rgba(0,0,0,.46)");
        expect(canvasThemes.dark.toolbar.panel).toBe("rgba(20,20,20,.97)");
        expect(canvasThemes.dark.toolbar.border).toBe("rgba(255,255,255,.1)");
        expect(canvasThemes.dark.spatial.elevated).toBe("rgba(15,15,15,.97)");
    });

    test("pins intentional grid tokens while retaining canvas grid opacity", () => {
        expect(canvasThemes.light.canvas.dot).toBe("rgba(0,0,0,.80)");
        expect(canvasThemes.light.canvas.line).toBe("rgba(0,0,0,.80)");
        expect(canvasThemes.dark.canvas.dot).toBe("rgba(255,255,255,.32)");
        expect(canvasThemes.dark.canvas.line).toBe("rgba(255,255,255,.32)");

        const grid = (mode: "dots" | "lines") => renderToStaticMarkup(createElement(CanvasGrid, { mode, viewport: { x: 0, y: 0, k: 1 } }));
        expect(grid("dots")).toContain("opacity:0.54");
        expect(grid("lines")).toContain("opacity:0.4");
    });

    function renderImage(metadata?: CanvasNodeData["metadata"], isSelected = false) {
        const noop = () => {};
        return renderToStaticMarkup(
            createElement(CanvasNode, {
                data: { type: CanvasNodeType.Image, title: "图片", id: "image", width: 350, height: 175, position: { x: 0, y: 0 }, metadata },
                scale: 1,
                isSelected,
                isRelated: false,
                isFocusRelated: false,
                isConnectionTarget: false,
                showImageInfo: false,
                onMouseDown: noop,
                onHoverStart: noop,
                onHoverEnd: noop,
                onConnectStart: noop,
                onResize: noop,
                onContentChange: noop,
                onContextMenu: noop,
                onReplaceMedia: noop,
            }),
        );
    }

    test("keeps the original transparent edge for standard canvas nodes", () => {
        const html = renderImage();
        const shell = html.match(/<div [^>]*class="canvas-node-shell [^>]*>/)?.[0];
        expect(shell).toContain("border:1px solid transparent");
        expect(shell).not.toContain("data-preserve-media-size");
    });

    test("图片操作行出现更高的替换按钮时，已上传标签仍贴在行首上沿", () => {
        const dom = new Window();
        try {
            const { document } = dom;
            const style = document.createElement("style");
            style.textContent = readFileSync(new URL("../src/components/canvas/canvas-node-fidelity.css", import.meta.url), "utf8");
            document.head.append(style);
            for (const selected of [false, true]) {
                document.body.innerHTML = renderImage({ content: "data:image/png;base64,AA==", storageKey: "resource:image" }, selected);
                const row = document.querySelector(".canvas-node-badges")!;
                expect(Boolean(row.querySelector('[aria-label="替换图片"]'))).toBe(selected);
                const badge = row.querySelector(".canvas-image-uploaded")!;
                expect(badge.textContent).toBe("已上传");
                const computed = dom.getComputedStyle(badge);
                expect(computed.alignSelf).toBe("flex-start");
                expect(computed.marginRight).toBe("auto");
            }
        } finally {
            dom.happyDOM.abort();
        }
    });
});
