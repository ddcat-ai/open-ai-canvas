import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { canDeferMediaControls, canvasMediaDensity, canvasOverviewMode, compactCanvasImage, resolveCanvasNodeLOD } from "../src/lib/canvas/canvas-node-lod";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

describe("canvas overview rendering", () => {
    test("密度只看屏内可精简的媒体，临界缩放和边缘滚动不反复挂载控件", () => {
        const nodes: CanvasNodeData[] = Array.from({ length: 40 }, (_, i) => ({
            id: String(i),
            title: String(i),
            type: CanvasNodeType.Image,
            position: { x: i * 400, y: 0 },
            width: 400,
            height: 240,
            metadata: { storageKey: "resource:" + i },
        }));
        const view = (visible: number) => ({ left: 0, top: 0, right: visible * 400, bottom: 400 });
        const empty = { dense: false, small: new Set<string>() };
        expect(canvasMediaDensity(nodes, view(35), 0.5, empty).dense).toBe(false);
        const dense = canvasMediaDensity(nodes, view(36), 0.5, empty);
        expect(dense.dense).toBe(true);
        expect(dense.small.size).toBe(36);
        const middle = canvasMediaDensity(nodes, view(28), 0.6, dense);
        expect(middle.dense).toBe(true);
        expect(middle.small.size).toBe(28);
        expect(canvasMediaDensity(nodes, view(28), 0.66, middle).small.size).toBe(0);
        expect(canvasMediaDensity(nodes, view(27), 0.5, middle).dense).toBe(false);
        expect(canvasMediaDensity(nodes, view(40), 0.55, empty).small.size).toBe(0);
    });

    test("不延后任务、锁定、图层与没有海报的视频", () => {
        const node: CanvasNodeData = { id: "media", title: "镜头", type: CanvasNodeType.Image, width: 320, height: 180, position: { x: 0, y: 0 }, metadata: { storageKey: "resource:img" } };
        const video = { ...node, type: CanvasNodeType.Video };
        expect(canDeferMediaControls(node)).toBe(true);
        expect(canDeferMediaControls(video)).toBe(false);
        expect(canDeferMediaControls({ ...video, metadata: { ...video.metadata, previewContent: "/poster.webp" } })).toBe(true);
        for (const state of [{ status: "loading" }, { status: "error" }, { locked: true }, { isBatchRoot: true }, { batchRootId: "root" }, { imageLayer: { groupId: "group", outputIndex: 0 } }, { fileUpload: "uploading" }] as const) {
            expect(canDeferMediaControls({ ...node, metadata: { ...node.metadata, ...state } })).toBe(false);
        }
    });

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
        expect(world).toContain("useCanvasProgressiveDetail(props.candidateNodes, props.nodeRenderLODById, props.priorityIds");
        expect(world.match(/renderLOD=\{gestureIds\.has\(node\.id\) \? "preview" : detail\.get\(node\.id\)/g)).toHaveLength(2);
        expect(node).toContain("previous.renderLOD === next.renderLOD");
        expect(node).not.toContain('|| isSelected || Boolean(dragOffset) ? "full"');
    });
});
