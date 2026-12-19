import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { canvasOverviewMode, compactCanvasImage, resolveCanvasNodeLOD } from "../src/lib/canvas/canvas-node-lod";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

describe("canvas overview rendering", () => {
    test("小图按屏幕宽度简化，选中后仍挂载完整控件", () => {
        const image: CanvasNodeData = { id: "image", type: CanvasNodeType.Image, title: "分镜", position: { x: 0, y: 0 }, width: 256, height: 144, metadata: { storageKey: "image.webp" } };
        const compact = compactCanvasImage(image, 0.44);
        expect(compact).toBe(true);
        expect(compactCanvasImage(image, 0.5)).toBe(false);
        expect(resolveCanvasNodeLOD(compact, true, true, false)).toBe("preview");
        expect(resolveCanvasNodeLOD(compact, true, true, true)).toBe("full");
        expect(compactCanvasImage({ ...image, type: CanvasNodeType.Video }, 0.44)).toBe(false);
        expect(compactCanvasImage({ ...image, metadata: {} }, 0.44)).toBe(false);
        for (const state of [{ status: "loading" }, { status: "error" }, { isBatchRoot: true }, { imageLayer: { groupId: "group", outputIndex: 0 } }, { fileUpload: "uploading" }] as const) {
            expect(compactCanvasImage({ ...image, metadata: { content: "image.webp", ...state } }, 0.44)).toBe(false);
        }
    });

    test("uses hysteresis without retaining full editors at 5%", () => {
        expect(canvasOverviewMode(0.05, false)).toBe(true);
        expect(canvasOverviewMode(0.24, false)).toBe(false);
        expect(canvasOverviewMode(0.24, true)).toBe(true);
        expect(canvasOverviewMode(0.27, true)).toBe(false);
    });
    test("keeps 5000 visible representations without 5000 business editors", () => {
        const levels = Array.from({ length: 5000 }, (_, i) => resolveCanvasNodeLOD(true, true, true, i === 23));
        expect(levels.filter((level) => level === "full")).toHaveLength(1);
        expect(levels.filter((level) => level === "preview")).toHaveLength(4999);
        expect(resolveCanvasNodeLOD(false, true, true, false)).toBe("full");
        expect(resolveCanvasNodeLOD(true, false, false, false)).toBe("shell");
        expect(resolveCanvasNodeLOD(true, false, false, true)).toBe("full");
    });
    test("wires LOD into both node kinds and the memo comparator", () => {
        const world = readFileSync(new URL("../src/pages/canvas/canvas-project-world-layers.tsx", import.meta.url), "utf8");
        const node = readFileSync(new URL("../src/components/canvas/canvas-node.tsx", import.meta.url), "utf8");
        expect(world.match(/renderLOD=\{gestureIds\.has\(node\.id\) \? "preview" : props\.nodeRenderLODById\.get\(node\.id\)/g)).toHaveLength(2);
        expect(node).toContain("previous.renderLOD === next.renderLOD");
        expect(node).not.toContain('|| isSelected || Boolean(dragOffset) ? "full"');
    });
});
