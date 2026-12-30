import { describe, expect, test } from "bun:test";
import { canvasContentFit, canvasNavigableNodes } from "@/lib/canvas/canvas-content-fit";
import { isCanvasViewportEmpty } from "@/lib/canvas/canvas-empty-viewport";
import { getCanvasNodesBounds, interpolateViewport, viewportAtScale, viewportForBounds, viewportForCanvasImage } from "@/lib/canvas/canvas-viewport";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

const size = { width: 1200, height: 800 };
const image = (x: number, y: number): CanvasNodeData => ({ type: CanvasNodeType.Image, title: "图", id: `${x},${y}`, position: { x, y }, width: 360, height: 240 });
const main = [image(0, 0), image(420, 0), image(0, 320), image(420, 320)];

describe("画布适屏", () => {
    for (const [x, y] of [
        [30_000, 0],
        [-30_000, 0],
        [0, 30_000],
        [0, -30_000],
    ]) {
        test(`主体与位于 ${x},${y} 的离群图可以分别访问`, () => {
            const far = image(x, y);
            const nodes = [...main, far];
            const fit = canvasContentFit(nodes, size, false)!;
            expect(fit.regions[0].viewport.k).toBe(0.05);
            expect(isCanvasViewportEmpty(nodes, fit.regions[0].viewport, size)).toBe(true);
            const active = fit.regions[fit.active];
            expect(active.label).toBe("主体");
            expect(nodes.filter((node) => !isCanvasViewportEmpty([node], active.viewport, size))).toEqual(main);
            expect(isCanvasViewportEmpty([far], fit.regions.find((r) => r.label === "远处")!.viewport, size)).toBe(false);
        });
    }
    test("均衡双组不自动跳到其中一侧", () => {
        const nodes = [...main, ...main.map((node) => image(30000 + node.position.x, node.position.y))];
        const fit = canvasContentFit(nodes, size, false)!;
        expect(fit.active).toBe(0);
        expect(fit.regions.map((r) => [r.label, r.count])).toEqual([
            ["全部", 8],
            ["左侧", 4],
            ["右侧", 4],
        ]);
    });
    test("有选中时保留完整边界", () => {
        const nodes = [...main, image(30000, 0)];
        expect(canvasContentFit(nodes, size, true)?.regions).toEqual([{ count: 5, label: "全部", viewport: viewportForBounds(getCanvasNodesBounds(nodes)!, size, { padding: 88 }) }]);
    });
    test("中心已有节点，无需推荐远处", () => {
        expect(canvasContentFit([...main, image(30000, 0), image(15000, 0)], size, false)?.regions.length).toBe(1);
    });
    test("空白、单卡和未布局的容器", () => {
        expect(canvasContentFit([], size, false)).toBeNull();
        expect(canvasContentFit(main, { ...size, width: 0 }, false)).toBeNull();
        expect(canvasContentFit([main[0]], size, false)?.regions[0].viewport).toEqual({ k: 1, x: 420, y: 280 });
    });
    test("忽略隐藏于分组和批次内的项，放过已失去父项的普通卡", () => {
        const frame = { ...image(0, 0), type: CanvasNodeType.Frame, metadata: { frame: { collapsed: true } } } as CanvasNodeData;
        const nodes = [frame, { ...image(400, 0), parentId: frame.id }, { ...image(800, 0), metadata: { batchRootId: frame.id } }, { ...image(1200, 0), parentId: "missing" }];
        expect(canvasNavigableNodes(nodes)).toEqual([frame, nodes[3]]);
    });
    test("图片双击保留工具条、标题与上下占位，反投影和模型取较大尺寸", () => {
        const image = { position: { x: 200, y: -45 }, width: 300, height: 200 };
        const area = { width: 1200, height: 800 };
        const fallback = viewportForCanvasImage(image, area);
        expect(fallback.k).toBe(2);
        expect(fallback.x + 350 * fallback.k).toBe(600);
        expect(fallback.y + 55 * fallback.k).toBe((800 + 59 + 24 * 2) / 2);
        const wide = viewportForCanvasImage(image, area, { width: 1040, height: 100 });
        expect(wide.k).toBe(1);
        expect(wide.x + image.position.x).toBe(80);
        const tall = viewportForCanvasImage(image, area, { height: 600, toolbarHeight: 38, topInset: 18, bottomInset: 34 });
        expect(tall.k).toBeCloseTo(700 / 624);
        expect(tall.y + (image.position.y - 24) * tall.k).toBeCloseTo(66);
        expect(tall.y + (image.position.y + 600) * tall.k).toBeCloseTo(766);
        expect(viewportForCanvasImage(image, { width: 145, height: 30 }).k).toBe(0.05);
    });
    test("300ms 取景在中点达到 50%，每帧都保持视口中心", () => {
        const from = { x: 1445, y: 459, k: 0.5 };
        const to = viewportAtScale(from, { width: 2587, height: 1201 }, 1);
        expect(to).toEqual({ x: 1596.5, y: 317.5, k: 1 });
        for (const [t, fraction] of [
            [0, 0],
            [0.25, 0.15625],
            [0.5, 0.5],
            [0.75, 0.84375],
            [1, 1],
        ]) {
            const frame = interpolateViewport(from, to, t);
            expect(frame.k).toBeCloseTo(0.5 + fraction / 2, 9);
            expect((1293.5 - frame.x) / frame.k).toBeCloseTo(-303, 9);
            expect((600.5 - frame.y) / frame.k).toBeCloseTo(283, 9);
        }
    });
});
