import { expect, test } from "bun:test";

import { CANVAS_ALIGNMENT_THRESHOLD, canvasBoxSelectThresholdMet, canvasDragThresholdMet, constrainCanvasDragOffset, createCanvasDragSnapper, snapCanvasDragOffset } from "@/lib/canvas/canvas-drag-geometry";
import { canvasConnectionPointAt, canvasConnectionCurveIntersectsRect } from "@/lib/canvas/canvas-connection-selection";
import { canvasConnectionPath } from "@/lib/canvas/canvas-connection-path";
import { canvasSelectionNodeHits, createCanvasSelectionSpatialIndexCache } from "@/lib/canvas/canvas-selection";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

const node = (id: string, x: number, y: number, width = 100, height = 100, extra: Partial<CanvasNodeData> = {}): CanvasNodeData => ({ id, type: CanvasNodeType.Image, title: id, position: { x, y }, width, height, ...extra });
const snapshot = (nodes: CanvasNodeData[], ids: string[]) => createCanvasDragSnapper(nodes, new Set(ids), new Map(nodes.filter((n) => ids.includes(n.id)).map((n) => [n.id, n.position])));
const drag = (nodes: CanvasNodeData[], ids: string[], dx: number, dy: number, grid = true) => snapshot(nodes, ids).snap({ x: dx, y: dy }, grid);
const frame = (id: string, x: number, y: number, width: number, height: number, extra: Partial<CanvasNodeData> = {}) => ({ ...node(id, x, y, width, height, extra), type: CanvasNodeType.Frame });

test("G06: node intent is a strict 1 screen-pixel Euclidean distance", () => {
    expect(canvasDragThresholdMet(1, 0)).toBe(false);
    expect(canvasDragThresholdMet(1, 1)).toBe(true);
    expect(canvasDragThresholdMet(0.6, 0.81)).toBe(true);
});

test("G07/G08: strict axis overlap, group expansion, edge-only sampling and empty selection", () => {
    expect(canvasBoxSelectThresholdMet(5, 5)).toBe(false);
    expect(canvasBoxSelectThresholdMet(6, 0)).toBe(true);
    const touching = { left: 100, top: 100, right: 106, bottom: 100 };
    expect(canvasSelectionNodeHits([node("touching", 0, 0), node("hit", 105, 99, 20, 20)], touching).size).toBe(0);
    expect(canvasSelectionNodeHits([node("hit", 105, 99, 20, 20)], { ...touching, bottom: 101 }).size).toBe(1);
    expect(canvasSelectionNodeHits([node("bad", 0, 0)], { left: NaN, top: 0, right: 10, bottom: 10 }).size).toBe(0);
    const group = frame("g", 40, 40, 60, 40);
    const child = node("c", 140, 60, 20, 30, { parentId: "g" });
    const nested = frame("nested", 200, 0, 30, 30, { parentId: "g" });
    const grandchild = node("grand", 215, 0, 30, 30, { parentId: "nested" });
    const hit = canvasSelectionNodeHits([group, child, nested, grandchild], { left: 152, top: 70, right: 175, bottom: 95 });
    expect([...hit]).toEqual(["g"]);
    expect(canvasSelectionNodeHits([group, child], { left: 160, top: 70, right: 175, bottom: 95 }).size).toBe(0);
    expect(canvasSelectionNodeHits([nested, grandchild], { left: 190, top: 5, right: 215, bottom: 25 }).has("nested")).toBe(true);
    const collapsed = frame("collapsed", 0, 0, 30, 30, { metadata: { frame: { collapsed: true, expandedWidth: 30, expandedHeight: 30 } } });
    const hidden = node("hidden", 0, 0, 100, 100, { parentId: "collapsed" });
    expect([...canvasSelectionNodeHits([collapsed, hidden], { left: 0, top: 0, right: 100, bottom: 100 })]).toEqual(["collapsed"]);
    const curve = { start: { x: 300, y: 50 }, control1: { x: 350, y: 50 }, control2: { x: 350, y: 150 }, end: { x: 300, y: 150 } };
    expect(canvasConnectionCurveIntersectsRect(curve.start, curve.control1, curve.control2, curve.end, { left: 300, top: 50, right: 300, bottom: 50 })).toBe(true);
    const sample = canvasConnectionPointAt(curve.start, curve.control1, curve.control2, curve.end, 0.4);
    const off = canvasConnectionPointAt(curve.start, curve.control1, curve.control2, curve.end, 0.42);
    expect(canvasConnectionCurveIntersectsRect(curve.start, curve.control1, curve.control2, curve.end, { left: Math.min(sample.x, 306), top: Math.min(sample.y, 74), right: Math.max(sample.x, 306), bottom: Math.max(sample.y, 74) })).toBe(true);
    expect(off.x).toBeGreaterThan(sample.x);
    expect(canvasConnectionCurveIntersectsRect(curve.start, curve.control1, curve.control2, curve.end, { left: 305.99, top: 73, right: 305.997, bottom: 80 })).toBe(false);
    const diagonal = canvasConnectionPath({ id: "edge", fromNodeId: "a", toNodeId: "b" }, node("a", -100, -50), node("b", 200, 150));
    const mid = { x: 85, y: 115 };
    expect(
        canvasConnectionCurveIntersectsRect(
            { x: diagonal.startX, y: diagonal.startY },
            { x: diagonal.control1X, y: diagonal.control1Y },
            { x: diagonal.control2X, y: diagonal.control2Y },
            { x: diagonal.endX, y: diagonal.endY },
            { left: mid.x - 1, top: mid.y - 0.1, right: mid.x + 1, bottom: mid.y + 0.1 },
        ),
    ).toBe(false);
});

test("G09/G10: grid rounds offsets, then strict world-distance alignment, with conflict removal", () => {
    const moving = node("m", 100, 300);
    expect(snapCanvasDragOffset({ x: 5, y: -5 }, true)).toEqual({ x: 0, y: -0 });
    expect(snapCanvasDragOffset({ x: 6, y: -6 }, true)).toEqual({ x: 12, y: -0 });
    expect(drag([moving], ["m"], 5, 0).offset).toEqual({ x: 0, y: 0 });
    expect(drag([moving], ["m"], 6, 0).offset).toEqual({ x: 12, y: 0 });
    const offsetStart = node("m", 100.3, 300);
    expect(offsetStart.position.x + drag([offsetStart], ["m"], 6, 0).offset.x).toBeCloseTo(112.3, 9);
    expect(drag([offsetStart], ["m"], 12.5, 0).offset.x).toBe(12);
    const target = node("t", 500, 500, 100, 50);
    const aligned = (dx: number, grid: boolean) => drag([moving, target], ["m"], dx, 0, grid);
    expect(aligned(392.01, false).guides.vertical).toBe(500);
    expect(aligned(392.01, false).offset.x).toBe(400);
    expect(aligned(391, false).guides.vertical).toBeUndefined();
    expect(aligned(408, true).guides.vertical).toBeUndefined();
    expect(aligned(396, true)).toMatchObject({ offset: { x: 400, y: 0 }, guides: { vertical: 500 } });
    const gridTarget = (gap: number) => drag([moving, node("t", 496 + gap, 500, 100, 50)], ["m"], 395, 0, true);
    expect(gridTarget(7.99).guides.vertical).toBeCloseTo(503.99, 9);
    expect(gridTarget(8).guides.vertical).toBeUndefined();
    expect(gridTarget(8).offset.x).toBe(396);
    expect(aligned(300, false).guides.vertical).toBe(500);
    expect(CANVAS_ALIGNMENT_THRESHOLD).toBe(8);
    expect(aligned(391.99, false).guides.vertical).toBeUndefined();
    expect(aligned(391.99, false).offset.x).toBe(391.99);
    expect(aligned(388, false).guides.vertical).toBeUndefined();
    expect(aligned(388, false).offset).toEqual({ x: 388, y: 0 });
    expect(aligned(12.4, false).guides.vertical).toBeUndefined();
});

test("alignment excludes moved descendants, includes group extent, preserves target order and ties", () => {
    const group = frame("g", 0, 300, 100, 100);
    const child = node("c", 0, 300, 100, 100, { parentId: "g" });
    const target = node("t", 240, 0, 80, 80);
    const snap = snapshot([group, child, target], ["g", "c"]);
    const aligned = snap.snap({ x: 140, y: -11 }, false);
    expect(aligned.guides.vertical).toBe(240);
    expect(aligned.guides.horizontal).toBeUndefined();
    expect(aligned.offset).toEqual({ x: 140, y: -11 });
    expect(snap.snap({ x: 134, y: 0 }, false).offset.y).toBe(0);
    const tiedSnap = snapshot([group, node("a", 240, 0), node("b", 240, 0)], ["g"]).snap({ x: 234, y: 0 }, false);
    expect(tiedSnap.guides.vertical).toBe(240);
    expect(tiedSnap.offset.x).toBe(240);
    const nested = frame("p", 0, 0, 140, 120);
    const inner = frame("i", 30, 30, 50, 50, { parentId: "p" });
    const leaf = node("l", 30, 30, 80, 30, { parentId: "i" });
    const bounded = snapshot([nested, inner, leaf, target], ["i", "l"]);
    const limited = bounded.snap({ x: 92, y: 0 }, false);
    expect(limited.offset.x).toBe(30);
    expect(limited.guides.vertical).toBeUndefined();
    const pinned = snapshot([nested, node("pinned", 10, 10, 20, 20, { metadata: { locked: true } }), target], ["nested", "pinned"]);
    const limitedPinned = pinned.snap({ x: 70, y: 0 }, false);
    expect(limitedPinned.offset).toEqual({ x: 70, y: 0 });
    expect(limitedPinned.guides).toEqual({});
    const extentAtOrigin = snapshot([node("inside", 10, 10, 50, 50, { parentId: "g" }), group, node("other", 500, 500)], ["inside"]);
    const ext = extentAtOrigin.snap({ x: 200, y: -11 }, false);
    expect(ext.offset.x).toBe(40);
    expect(ext.guides.vertical).toBeUndefined();
    const extPure = snapshot([node("inside", 10, 10, 50, 50, { parentId: "g" }), group], ["inside"]).snap({ x: 200, y: 0 }, false);
    expect(extPure.offset.x).toBe(40);
    expect(extPure.guides.horizontal).toBeUndefined();
    expect(extPure.guides).toEqual({});
    const extGuide = snapshot([node("inside", 10, 10, 50, 50, { parentId: "g" }), group], ["inside"]).snap({ x: 208, y: 0 }, false);
    expect(extGuide.offset.x).toBe(40);
    expect(extGuide.guides).toEqual({});
    const extLine = snapshot([node("inside", 10, 10, 50, 50, { parentId: "g" }), group], ["inside"]).snap({ x: 247, y: -11 }, false);
    expect(extLine.offset.x).toBe(40);
    expect(extLine.guides.vertical).toBeUndefined();
    const offAxis = snapshot([node("m", 100, 100), target], ["m"]).snap({ x: 402, y: -400 }, false);
    expect(offAxis.offset).toEqual({ x: 402, y: -400 });
    expect(offAxis.guides).toEqual({});
    const bad = constrainCanvasDragOffset({ x: 600, y: 100 }, { left: 100, top: 100, right: 150, bottom: 140 }, { left: 0, top: 0, right: 200, bottom: 180 });
    expect(bad).toEqual({ x: 50, y: 40 });
    const outside = snapshot([node("m", 100, 100), target], ["m"]).snap({ x: 400, y: 0 }, false);
    expect(outside.offset.x).toBe(400);
});

test("alignment can be suspended without disabling the 12-unit grid", () => {
    const moving = node("m", 100, 100);
    const target = node("t", 500, 100);
    const snapper = snapshot([moving, target], ["m"]);
    snapper.setGuidesSuspended(true);
    expect(snapper.snap({ x: 394, y: 0 }, true)).toMatchObject({ offset: { x: 396, y: 0 }, guides: {} });
    snapper.setGuidesSuspended(false);
    expect(snapper.snap({ x: 394, y: 0 }, true)).toMatchObject({ offset: { x: 400, y: 0 }, guides: { vertical: 500 } });
});

test("spatial cache hits root group extents with O(n) indexing and retains the leaf index", () => {
    const group = frame("g", 100, 100, 10, 10);
    const child = node("child", 300, 100, 40, 30, { parentId: "g" });
    const normal = node("normal", 600, 100, 20, 20);
    const nodes = [group, child, normal];
    const cache = createCanvasSelectionSpatialIndexCache();
    const index = cache.get(nodes);
    expect(index.query({ left: 320, top: 110, right: 330, bottom: 120 }).map((node) => node.id)).toContain("child");
    expect(cache.hits(nodes, { left: 320, top: 110, right: 330, bottom: 120 })).toEqual(new Set(["g"]));
    expect(cache.hits(nodes, { left: 619, top: 115, right: 621, bottom: 116 })).toEqual(new Set(["normal"]));
    expect(cache.hits(nodes, { left: 620, top: 115, right: 621, bottom: 116 }).size).toBe(0);
    expect(cache.hits(nodes, { left: 340, top: 100, right: 350, bottom: 200 }).size).toBe(0);
    expect(cache.hits([group, child], { left: 320, top: 110, right: 330, bottom: 120 })).toEqual(new Set(["g"]));
});

test("同一空间格内横排和跨行节点不会互相覆盖，拖选不重复返回跨格节点", () => {
    const cache = createCanvasSelectionSpatialIndexCache();
    const nodes = [node("left", 0, 480, 350, 175), node("right", 480, 480, 350, 175), node("script", 0, 0, 920, 350), node("wide", -120, 1000, 1800, 350)];
    expect(
        cache
            .get(nodes)
            .query({ left: -200, top: -100, right: 1800, bottom: 1400 })
            .map(({ id }) => id),
    ).toEqual(["left", "right", "script", "wide"]);
    expect(cache.hits(nodes, { left: 0, top: 470, right: 830, bottom: 656 })).toEqual(new Set(["left", "right"]));
});
