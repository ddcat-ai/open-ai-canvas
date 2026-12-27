import { expect, test } from "bun:test";

import { CANVAS_CONNECTION_DRAG_THRESHOLD, CANVAS_CONNECTION_HIT_WIDTH, CANVAS_CONNECTION_PORT_RADIUS, connectionCurve, cubicPointAt, distanceToCanvasConnection, hitCanvasConnection } from "../src/lib/canvas/canvas-connection-geometry";
import { canvasConnectionPath } from "../src/lib/canvas/canvas-connection-path";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "../src/types/canvas";

const from: CanvasNodeData = { id: "from", title: "from", type: CanvasNodeType.Text, position: { x: 0, y: 0 }, width: 100, height: 100 };
const to: CanvasNodeData = { id: "to", title: "to", type: CanvasNodeType.Text, position: { x: 300, y: 0 }, width: 100, height: 100 };
const edge: CanvasConnection = { id: "edge", fromNodeId: "from", toNodeId: "to" };

test("G11 geometry uses an 8 CSS px edge radius at every camera scale", () => {
    const path = canvasConnectionPath(edge, from, to);
    expect(CANVAS_CONNECTION_DRAG_THRESHOLD).toBe(1);
    expect(CANVAS_CONNECTION_PORT_RADIUS).toBe(80);
    expect(CANVAS_CONNECTION_HIT_WIDTH).toBe(8);
    for (const k of [0.25, 0.5, 1, 4]) {
        const viewport = { x: 30, y: 20, k };
        const at = (offset: number) => ({ x: viewport.x + 200 * k, y: viewport.y + 50 * k + offset });
        expect(hitCanvasConnection(path, edge, at(8), viewport)?.distance).toBeCloseTo(8, 6);
        expect(hitCanvasConnection(path, edge, at(-8), viewport)?.distance).toBeCloseTo(8, 6);
        expect(hitCanvasConnection(path, edge, at(8.01), viewport)).toBeNull();
        expect(hitCanvasConnection(path, edge, at(-8.01), viewport)).toBeNull();
    }
});

test("edge hit follows the cubic path, rejects degenerate input, and clamps tolerance", () => {
    const path = canvasConnectionPath(edge, from, to);
    const viewport = { x: 30, y: 20, k: 0.5 };
    expect(hitCanvasConnection(path, edge, { x: 130, y: 45 }, viewport, 0)).not.toBeNull();
    expect(hitCanvasConnection(path, edge, { x: 130, y: 47 }, viewport, 0)).toBeNull();
    expect(hitCanvasConnection(path, edge, { x: NaN, y: 0 }, viewport)).toBeNull();
    expect(hitCanvasConnection(path, edge, { x: 130, y: 65 }, { ...viewport, k: 0 })).toBeNull();
    expect(hitCanvasConnection({ ...path, pathD: "" }, edge, { x: 130, y: 45 }, viewport)).toBeNull();
    const curve = connectionCurve(path);
    expect(distanceToCanvasConnection(path, cubicPointAt(curve, 0.37))).toBeCloseTo(0, 6);
});

test("scissors projection finds the nearest point on the real curve, not its endpoint chord", () => {
    const curved = { pathD: "curved", startX: 0, startY: 0, endX: 0, endY: 200, control1X: 160, control1Y: 0, control2X: 160, control2Y: 200 };
    for (const t of [0, 0.2, 0.5, 0.8, 1]) {
        const point = cubicPointAt(connectionCurve(curved), t);
        expect(distanceToCanvasConnection(curved, { x: point.x, y: point.y }, 1)).toBeLessThan(1e-3);
    }
    const chordPoint = cubicPointAt(connectionCurve(curved), 0.2);
    expect(Math.abs(chordPoint.x)).toBeGreaterThan(8);
});
