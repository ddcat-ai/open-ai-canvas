import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { bringCanvasNodeToFront, inCanvasPaintOrder, sortCanvasNodesByStackOrder } from "../src/lib/canvas/canvas-node-stack-order";
import { moduleGroupSource } from "./helpers/module-group-source";

const projectSource = moduleGroupSource("pages/canvas/project.tsx");
const worldLayersSource = readFileSync(resolve(import.meta.dir, "../src/pages/canvas/canvas-project-world-layers.tsx"), "utf8");
const selectionControllerSource = readFileSync(resolve(import.meta.dir, "../src/pages/canvas/use-canvas-selection-controller.ts"), "utf8");

describe("canvas node stack order", () => {
    test("合并视口、缓冲和临时预览后恢复文档顺序，保留手动置顶且不改写原数组", () => {
        const nodes = ["a", "b", "c", "d"].map((id) => ({ id }));
        const ranks = new Map(nodes.map(({ id }, i) => [id, i]));
        const merged = [nodes[1], nodes[3], nodes[0], nodes[2]];
        const getId = (node: { id: string }) => node.id;
        const ordered = inCanvasPaintOrder(merged, ranks, getId);
        expect(ordered).toEqual(nodes);
        expect(merged.map(getId)).toEqual(["b", "d", "a", "c"]);
        expect(inCanvasPaintOrder(ordered, ranks, getId)).toBe(ordered);
        expect(sortCanvasNodesByStackOrder(ordered, ["b"]).map(getId)).toEqual(["a", "c", "d", "b"]);
        const lines = merged.map((connection) => ({ connection }));
        expect(inCanvasPaintOrder(lines, ranks, (line) => line.connection.id).map((line) => line.connection)).toEqual(nodes);
    });

    test("moves the interacted node to the paint-order end", () => {
        expect(bringCanvasNodeToFront(["a", "b"], "a")).toEqual(["b", "a"]);
        expect(bringCanvasNodeToFront(["a", "b"], "c")).toEqual(["a", "b", "c"]);
        const alreadyFront = ["a", "b"];
        expect(bringCanvasNodeToFront(alreadyFront, "b")).toBe(alreadyFront);
    });

    test("keeps untouched nodes stable while the latest node remains on top after deselection", () => {
        const nodes = [{ id: "a" }, { id: "b" }, { id: "c" }];
        expect(sortCanvasNodesByStackOrder(nodes, ["b", "a"])).toEqual([{ id: "c" }, { id: "b" }, { id: "a" }]);
    });

    test("keeps stack state separate from transient canvas selection", () => {
        expect(projectSource).toContain("const [nodeStackOrder, setNodeStackOrder]");
        expect(projectSource).toContain("bringNodeToFront(node.id)");
        expect(projectSource).toContain("onNodeBringToFront: handleNodeBringToFront");
        expect(projectSource).toContain("const handleNodeBringToFront = useCallback");
        const mouseDown = selectionControllerSource.slice(selectionControllerSource.indexOf("const handleNodeMouseDown"));
        expect(mouseDown.indexOf("onNodeBringToFront?.(nodeId)")).toBeGreaterThanOrEqual(0);
        expect(mouseDown.indexOf("onNodeBringToFront?.(nodeId)")).toBeLessThan(mouseDown.indexOf("selectNodes(next)"));
        expect(mouseDown.indexOf("onNodeBringToFront?.(nodeId)")).toBeLessThan(mouseDown.indexOf("clickedNode?.metadata?.locked"));
        expect(projectSource).toContain("onDeselect: handleCanvasDeselect");
        expect(worldLayersSource).toContain("sortCanvasNodesByStackOrder");
        expect(worldLayersSource).toContain("props.nodeStackOrder");
    });
});
