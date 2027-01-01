import { describe, expect, test } from "bun:test";
import { CANVAS_CREATE_NODE_DND_TYPE, isCanvasCreateCommandDraggable } from "@/lib/canvas/canvas-create-node-drag";

describe("canvas add-node drag support", () => {
    test("marks creatable node and workflow commands as draggable while excluding project and resource actions", () => {
        expect(CANVAS_CREATE_NODE_DND_TYPE).toBe("application/x-canvas-create-node");
        expect(isCanvasCreateCommandDraggable({ id: "text", section: "node" })).toBe(true);
        expect(isCanvasCreateCommandDraggable({ id: "image", section: "node" })).toBe(true);
        expect(isCanvasCreateCommandDraggable({ id: "video", section: "node" })).toBe(true);
        expect(isCanvasCreateCommandDraggable({ id: "audio", section: "node" })).toBe(true);
        expect(isCanvasCreateCommandDraggable({ id: "folder", section: "node" })).toBe(true);
        expect(isCanvasCreateCommandDraggable({ id: "workflow", section: "workflow" })).toBe(true);
        expect(isCanvasCreateCommandDraggable({ id: "previs", section: "node" })).toBe(true);
        expect(isCanvasCreateCommandDraggable({ id: "project-character", section: "node" })).toBe(true);
        expect(isCanvasCreateCommandDraggable({ id: "upload", section: "resource" })).toBe(false);
        expect(isCanvasCreateCommandDraggable({ id: "style", section: "project" })).toBe(false);
    });
});
