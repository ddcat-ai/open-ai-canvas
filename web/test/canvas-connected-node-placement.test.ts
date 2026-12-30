import { describe, expect, it } from "bun:test";

import { connectedNodeCenterFromEdgeDrop, resolveNonOverlappingConnectedNodePosition } from "@/lib/canvas/canvas-connected-node-placement";
import { CanvasNodeType } from "@/types/canvas";

describe("connectedNodeCenterFromEdgeDrop", () => {
    it("uses an output drop as the new target node's left-edge midpoint", () => {
        expect(connectedNodeCenterFromEdgeDrop({ x: 900, y: 320 }, { width: 720, height: 405 }, "source")).toEqual({ x: 1260, y: 320 });
    });

    it("uses an input drop as the new source node's right-edge midpoint", () => {
        expect(connectedNodeCenterFromEdgeDrop({ x: 900, y: 320 }, { width: 340, height: 120 }, "target")).toEqual({ x: 730, y: 320 });
    });
});

describe("resolveNonOverlappingConnectedNodePosition", () => {
    it("keeps the original position when no existing node collides", () => {
        const next = resolveNonOverlappingConnectedNodePosition({ id: "new-node", position: { x: 600, y: 100 }, width: 320, height: 240 }, [{ id: "source", type: CanvasNodeType.Image, position: { x: 100, y: 100 }, width: 320, height: 240 }]);
        expect(next).toEqual({ x: 600, y: 100 });
    });

    it("shifts downward past stacked obstacles while preserving vertical clearance", () => {
        const next = resolveNonOverlappingConnectedNodePosition({ id: "new-node", position: { x: 600, y: 100 }, width: 320, height: 240 }, [
            { id: "obs-1", type: CanvasNodeType.Image, position: { x: 580, y: 120 }, width: 320, height: 200 },
            { id: "obs-2", type: CanvasNodeType.Text, position: { x: 610, y: 400 }, width: 300, height: 180 },
        ]);
        expect(next).toEqual({ x: 600, y: 652 });
    });

    it("ignores surrounding frame nodes as collision obstacles", () => {
        const next = resolveNonOverlappingConnectedNodePosition({ id: "new-node", position: { x: 600, y: 100 }, width: 320, height: 240 }, [{ id: "frame-1", type: CanvasNodeType.Frame, position: { x: 400, y: 0 }, width: 1200, height: 800 }]);
        expect(next).toEqual({ x: 600, y: 100 });
    });
});
