import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { describe, expect, test } from "bun:test";

const canvasStylesSource = readFileSync(resolve(import.meta.dir, "../src/styles/globals.css"), "utf8");
const nodeSource = readFileSync(resolve(import.meta.dir, "../src/components/canvas/canvas-node.tsx"), "utf8");
const liveViewportSource = readFileSync(resolve(import.meta.dir, "../src/lib/canvas/canvas-live-viewport.ts"), "utf8");

describe("canvas node title interaction", () => {
    test("disables iframe hit testing only during node dragging", () => {
        expect(canvasStylesSource).toMatch(/\[data-canvas-node-dragging="true"\] \.node-element iframe\s*\{\s*pointer-events: none;/);
        expect(liveViewportSource).toContain('setCanvasGestureActive(container, "canvasNodeDragging", Boolean(preview))');
        expect(liveViewportSource).toContain('if (active) container.dataset[attribute] = "true"');
        expect(liveViewportSource).toContain("else delete container.dataset[attribute]");
    });
    test("keeps title editing separate from node-body dragging and protects locked titles", () => {
        expect(nodeSource).toContain("editable={!onPickReference && !readOnly && !data.metadata?.locked && Boolean(onTitleChange)}");
        expect(nodeSource).toContain("onMouseDown={(event) => onMouseDown(event, data.id)}");
        const selection = readFileSync(resolve(import.meta.dir, "../src/pages/canvas/use-canvas-selection-controller.ts"), "utf8");
        expect(selection).toContain("clickedNode?.metadata?.locked");
        expect(selection).toContain("if (!node || node.metadata?.locked || moving.has(id)) continue;");
        expect(nodeSource).toContain("onClick={onEdit}");
    });
    test("keeps the toolbar hover bridge from intercepting the external title", () => {
        const hoverBridge = canvasStylesSource.match(/\.canvas-node-toolbar::after\s*\{([\s\S]*?)\}/)?.[1] || "";

        expect(hoverBridge).toContain("pointer-events: none;");
    });
});
