import { describe, expect, test } from "bun:test";
import { createRef } from "react";
import { renderToStaticMarkup } from "react-dom/server";

import { CanvasViewport } from "../src/components/canvas/canvas-viewport";
import { canvasAppearanceForTheme } from "../src/lib/canvas/canvas-appearance";
import { applyCanvasLiveViewport, CANVAS_GRAPHICS_VIEWPORT_PREVIEW_EVENT, CANVAS_GRID_BLEED, CANVAS_VIEWPORT_PREVIEW_EVENT, canvasGridMetrics, registerCanvasScreenControl } from "../src/lib/canvas/canvas-live-viewport";
import type { CanvasBackgroundMode } from "../src/lib/canvas-theme";
import type { ViewportTransform } from "../src/types/canvas";

const viewports: ViewportTransform[] = [
    { x: 0, y: 0, k: 1 },
    { x: 389.5, y: -207.25, k: 0.05 },
    { x: -17.125, y: 20.875, k: 0.119 },
    { x: -17.125, y: 20.875, k: 0.12 },
    { x: 150.2, y: -40.1, k: 0.666 },
    { x: 150.2, y: -40.1, k: 0.667 },
    { x: -1800.5, y: 3100.75, k: 2 },
];

function renderGrid(mode: CanvasBackgroundMode, viewport: ViewportTransform, theme: "light" | "dark" = "dark") {
    const markup = renderToStaticMarkup(
        <CanvasViewport containerRef={createRef<HTMLDivElement>()} viewport={viewport} onViewportChange={() => {}} backgroundMode={mode} appearance={canvasAppearanceForTheme(theme)}>
            <div data-test-node />
        </CanvasViewport>,
    );
    return markup.match(/<div data-canvas-grid-layer[^>]*>/)?.[0] ?? null;
}

describe("canvas screen-space background", () => {
    const baseByMode = { lines: 32, dots: 36 } as const;

    for (const mode of ["lines", "dots"] as const) {
        test(`${mode} keeps stable screen-space geometry across zoom and pan`, () => {
            for (const theme of ["light", "dark"] as const) {
                for (const viewport of viewports) {
                    const markup = renderGrid(mode, viewport, theme);
                    const base = baseByMode[mode];
                    const { spacing, offsetX, offsetY } = canvasGridMetrics(viewport, base, mode === "dots" ? 24 : 0);
                    expect(markup).not.toBeNull();
                    expect(markup).toContain(`data-canvas-grid-base="${base}"`);
                    expect(markup).toContain(`top:-${CANVAS_GRID_BLEED}px`);
                    expect(markup).toContain(`left:-${CANVAS_GRID_BLEED}px`);
                    expect(markup).toContain(`background-size:${spacing}px ${spacing}px`);
                    expect(markup).toContain(`transform:translate3d(${offsetX}px, ${offsetY}px, 0)`);
                    expect(markup).not.toContain("var(--canvas-");
                    if (mode === "dots") {
                        expect(markup).toContain('data-canvas-grid-min="24"');
                        expect(markup).toContain("0.75px, transparent 1.25px");
                    }
                }
            }
        });
    }

    test("blank mode renders no grid at any viewport", () => {
        for (const viewport of viewports) expect(renderGrid("blank", viewport)).toBeNull();
    });

    test("live dot spacing agrees with the committed grid on both sides of the minimum", () => {
        const grid = { isConnected: true, dataset: { canvasGridBase: "36", canvasGridMin: "24" }, style: { backgroundSize: "", transform: "" } };
        const container = Object.assign(new EventTarget(), {
            style: { getPropertyValue: () => "1" },
            dataset: { canvasViewportInteracting: "true" },
            querySelector: (selector: string) => (selector === "[data-canvas-grid-layer]" ? grid : null),
        });
        for (const viewport of viewports) {
            applyCanvasLiveViewport(container as unknown as HTMLDivElement, viewport, false);
            const markup = renderGrid("dots", viewport);
            expect(markup).toContain(`background-size:${grid.style.backgroundSize}`);
            expect(markup).toContain(`transform:${grid.style.transform}`);
            expect(parseFloat(grid.style.backgroundSize)).toBeGreaterThanOrEqual(24);
        }
    });

    test("live updates transform the world and grid without mutating inherited canvas variables", () => {
        const properties = new Map<string, string>([["--canvas-committed-scale", "0.5"]]);
        const world = { isConnected: true, style: { transform: "", transformOrigin: "", willChange: "" } };
        const grid = { isConnected: true, dataset: { canvasGridBase: "32" }, style: { backgroundSize: "", transform: "" } };
        const container = Object.assign(new EventTarget(), {
            style: {
                getPropertyValue: (name: string) => properties.get(name) ?? "",
                setProperty: (name: string, value: string) => properties.set(name, value),
            },
            dataset: { canvasViewportInteracting: "true" },
            querySelector: (selector: string) => (selector === "[data-canvas-world-layer]" ? world : grid),
        });
        const graphics: ViewportTransform[] = [];
        const previews: ViewportTransform[] = [];
        let scrolls = 0;
        container.addEventListener(CANVAS_GRAPHICS_VIEWPORT_PREVIEW_EVENT, (event) => graphics.push((event as CustomEvent<ViewportTransform>).detail));
        container.addEventListener(CANVAS_VIEWPORT_PREVIEW_EVENT, (event) => previews.push((event as CustomEvent<ViewportTransform>).detail));
        container.addEventListener("scroll", () => scrolls++);

        for (const viewport of viewports) {
            const { spacing, offsetX, offsetY } = canvasGridMetrics(viewport, 32);
            applyCanvasLiveViewport(container as unknown as HTMLDivElement, viewport, false);
            expect(world.style.transform).toBe(`translate3d(${viewport.x}px, ${viewport.y}px, 0) scale(${viewport.k / 0.5})`);
            expect(grid.style.backgroundSize).toBe(`${spacing}px ${spacing}px`);
            expect(grid.style.transform).toBe(`translate3d(${offsetX}px, ${offsetY}px, 0)`);
            // 交互期不改根容器继承变量，避免整棵节点子树每帧强制重算样式。
            expect(properties.has("--canvas-live-scale")).toBe(false);
            expect(properties.has("--canvas-live-inverse-scale")).toBe(false);
        }
        expect(graphics).toEqual(viewports);
        expect(previews).toEqual([]);
        expect(scrolls).toBe(0);
        expect(world.style.willChange).toBe("transform");

        container.dataset.canvasViewportInteracting = "false";
        applyCanvasLiveViewport(container as unknown as HTMLDivElement, viewports[0]);
        expect(properties.get("--canvas-live-scale")).toBe("1");
        expect(properties.get("--canvas-live-inverse-scale")).toBe("1");
        expect(world.style.willChange).toBe("");
        expect(previews).toEqual([viewports[0]]);
        expect(scrolls).toBe(1);
    });

    test("screen controls compensate live zoom, initialize on mount and stop updating on unmount", () => {
        const viewport = Object.assign(new EventTarget(), {
            dataset: { canvasViewportInteracting: "true" },
            style: { getPropertyValue: () => "1" },
            querySelector: () => null,
        }) as unknown as HTMLDivElement;
        const inverseScale = "--canvas-control-inverse-scale";
        const mountControl = () => {
            const properties = new Map<string, string>();
            const writes: string[] = [];
            const element = {
                closest: () => viewport,
                style: {
                    setProperty(name: string, value: string) {
                        properties.set(name, value);
                        writes.push(value);
                    },
                    removeProperty: (name: string) => properties.delete(name),
                },
            } as unknown as HTMLElement;
            return { properties, writes, unmount: registerCanvasScreenControl(element)! };
        };

        const first = mountControl();
        for (const transform of viewports) {
            applyCanvasLiveViewport(viewport, transform, false);
            expect(Number(first.properties.get(inverseScale)) * transform.k).toBeCloseTo(1);
        }

        const second = mountControl();
        expect(second.properties.get(inverseScale)).toBe("0.5");
        applyCanvasLiveViewport(viewport, { x: 110, y: 0, k: 2 }, false);
        expect(second.writes).toEqual(["0.5"]);
        second.unmount();
        applyCanvasLiveViewport(viewport, { x: 0, y: 0, k: 1 }, false);
        expect(first.properties.get(inverseScale)).toBe("1");
        expect(second.properties.has(inverseScale)).toBe(false);
        expect(second.writes).toEqual(["0.5"]);
        first.unmount();
    });
});
