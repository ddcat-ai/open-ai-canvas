import { describe, expect, test } from "bun:test";

import {
    arrangeCanvasByConnections,
    arrangeCanvasGraphWithChildren,
    arrangeViewportForBounds,
    CANVAS_GRAPH_GROUP_GAP,
    CANVAS_GRAPH_LAYER_GAP,
    CANVAS_GRAPH_NODE_GAP,
    CANVAS_GRAPH_ROW_WIDTH,
    type ArrangementGraphRect,
} from "../src/lib/canvas/canvas-node-arrangement";

const node = (id: string, x: number, y: number, width = 100, height = 50, extra: Partial<ArrangementGraphRect> = {}): ArrangementGraphRect => ({ id, position: { x, y }, width, height, ...extra });
const sorted = (positions: Map<string, { x: number; y: number }>) => Object.fromEntries([...positions.entries()].sort(([a], [b]) => a.localeCompare(b)));

describe("全画布自动整理（按连线分层）", () => {
    test("顶层节点不足两个时直接返回空结果", () => {
        expect(arrangeCanvasByConnections([], []).size).toBe(0);
        expect(arrangeCanvasByConnections([node("only", 10, 10)], []).size).toBe(0);
        // 只有一个顶层根，其余都是子项：不整理。
        expect(arrangeCanvasByConnections([node("root", 10, 10), node("child", 50, 50, 40, 30, { parentId: "root" })], []).size).toBe(0);
    });

    test("单组有向链按 RIGHT 分层：层间距 200、层内间距 100、对齐 12", () => {
        const nodes = [node("a", 100, 100, 100, 50), node("b", 24, 24, 120, 40), node("c", 50, 200, 80, 80)];
        const positions = arrangeCanvasByConnections(nodes, [
            { source: "a", target: "b" },
            { source: "b", target: "c" },
            { source: "a", target: "b" }, // 平行同向边去重
        ]);
        // 起点为全部顶层原最小 x/y=24 各自对齐 12 得 24。层宽 [100,120,80]：a.x=24, b.x=24+300=324, c.x=24+620=644→648；
        // 最大层高 80 内垂直居中：a.y=24+15=39→36, b.y=24+20=44→48, c.y=24。
        expect(sorted(positions)).toEqual({ a: { x: 24, y: 36 }, b: { x: 324, y: 48 }, c: { x: 648, y: 24 } });
        expect(CANVAS_GRAPH_LAYER_GAP).toBe(200);
        expect(CANVAS_GRAPH_NODE_GAP).toBe(100);
        // 每个输出坐标都是 12 的整数倍。
        for (const point of positions.values()) {
            expect(point.x % 12).toBe(0);
            expect(point.y % 12).toBe(0);
        }
    });

    test("无连线节点各自成组：组间距 150，下一组右边超过 3200 时换行，首个超宽组独占一行", () => {
        const nodes = [node("a", 0, 0, 1500, 100), node("b", 200, 500, 1500, 100), node("c", 0, 700, 100, 50)];
        const positions = arrangeCanvasByConnections(nodes, []);
        // a 原地不动不输出；b 在第一行 x=1500+150=1650→对齐 12 得 1656；c 换到下一行 y=100+150=250→252。
        expect(sorted(positions)).toEqual({ b: { x: 1656, y: 0 }, c: { x: 0, y: 252 } });
        expect(CANVAS_GRAPH_ROW_WIDTH).toBe(3200);
        expect(CANVAS_GRAPH_GROUP_GAP).toBe(150);
    });

    test("首个超宽组也允许独占一行，后续组换行", () => {
        const nodes = [node("wide", 0, 0, 3300, 80), node("next", 0, 500, 200, 60)];
        const positions = arrangeCanvasByConnections(nodes, []);
        // wide 原地不动；next 因 3300+150+200>3200 换行，y=80+150=230→对齐 12 得 228。
        expect(sorted(positions)).toEqual({ next: { x: 0, y: 228 } });
    });

    test("组间排序纵差不超过 1 时按最小横向位置，组内也按同样规则", () => {
        const nodes = [node("right", 500, 100, 100, 50), node("left", 100, 100.8, 100, 50)];
        const positions = arrangeCanvasByConnections(nodes, []);
        // 两组纵差 0.8≤1，按最小 x：left 组先排（原 x=100 → 对齐到 96），right 组第二（96+100+150=346→348）。
        expect(sorted(positions)).toEqual({ left: { x: 96, y: 96 }, right: { x: 348, y: 96 } });
    });

    test("环路与自环不会死循环，结果确定", () => {
        const nodes = [node("a", 300, 300), node("b", 40, 40)];
        const first = arrangeCanvasByConnections(nodes, [
            { source: "a", target: "b" },
            { source: "b", target: "a" },
            { source: "a", target: "a" },
        ]);
        const second = arrangeCanvasByConnections(nodes, [
            { source: "a", target: "b" },
            { source: "b", target: "a" },
            { source: "a", target: "a" },
        ]);
        expect(sorted(first)).toEqual(sorted(second));
        expect(first.get("a")?.x).not.toBe(first.get("b")?.x);
    });

    test("连线两端沿父链接力到顶层根；父链循环与过深父链被忽略", () => {
        const nodes = [
            node("a", 300, 300, 100, 50),
            node("aChild", 320, 360, 40, 30, { parentId: "a" }),
            node("aGrand", 330, 400, 20, 20, { parentId: "aChild" }),
            node("b", 40, 40, 100, 50),
            node("bChild", 60, 100, 40, 30, { parentId: "b" }),
            // 无顶层可归属的循环父链：不参与，也不影响其他组。
            node("cycle1", 900, 900, 30, 30, { parentId: "cycle2" }),
            node("cycle2", 940, 940, 30, 30, { parentId: "cycle1" }),
        ];
        const positions = arrangeCanvasByConnections(nodes, [
            { source: "aChild", target: "bChild" },
            { source: "a", target: "b" }, // 与上行提升后是同一对根、同向：去重
            { source: "cycle1", target: "a" },
        ]);
        // 只有顶层根 a、b 参与：起点 origin=(min x 40→36, min y 40→36)，a→b 故 a 在层 0、b 在层 1。
        expect(sorted(positions)).toEqual({ a: { x: 36, y: 36 }, b: { x: 336, y: 36 } });
    });

    test("带出子项：父链后代、孙级与批次子项与所属根平移同一向量", () => {
        const nodes = [
            node("a", 100, 100, 100, 50),
            node("aChild", 110, 160, 40, 30, { parentId: "a" }),
            node("aGrand", 120, 200, 20, 20, { parentId: "aChild" }),
            node("b", 24, 24, 100, 50),
            node("bChild", 26, 100, 40, 30, { parentId: "b" }),
            node("bBatch", 130, 30, 40, 40, { batchRootId: "b" }),
        ];
        const positions = arrangeCanvasGraphWithChildren(nodes, [{ source: "aChild", target: "bBatch" }]);
        // 连线 aChild→bBatch 提升为 a→b，所以 a 在层 0 落 (24,24)，b 在层 1 落 (24+300=324,24)。
        // a 位移 (−76,−76)，b 位移 (+300,0)；各自父链后代与批次子项跟随同一向量。
        expect(sorted(positions)).toEqual({
            a: { x: 24, y: 24 },
            aChild: { x: 34, y: 84 },
            aGrand: { x: 44, y: 124 },
            b: { x: 324, y: 24 },
            bChild: { x: 326, y: 100 },
            bBatch: { x: 430, y: 30 },
        });
    });

    test("未移动的根不输出，其子项也不跟随", () => {
        const nodes = [node("a", 0, 0, 100, 50), node("aChild", 10, 60, 40, 30, { parentId: "a" }), node("b", 250, 0, 100, 50)];
        const positions = arrangeCanvasGraphWithChildren(nodes, []);
        // a 原地；b 的对齐位置 250→252。aChild 不因 b 的移动而变化。
        expect(sorted(positions)).toEqual({ b: { x: 252, y: 0 } });
    });

    test("批次子项不单独成为顶层候选组", () => {
        const nodes = [node("root", 0, 0, 100, 50), node("batch", 50, 100, 100, 50, { batchRootId: "root" })];
        // 只有一个真正的顶层根，批次子项不单独整理。
        expect(arrangeCanvasByConnections(nodes, []).size).toBe(0);
    });

    test("位置变化不超过 0.5 的节点不输出", () => {
        const nodes = [node("a", 12.2, 12.2, 100, 50), node("b", 500, 500, 100, 50)];
        // 两个独立组：origin=(12,12)。a 落在 (12,12)，与原位置仅差 0.2≤0.5，不输出；
        // b 落在 (12+100+150=262→264, 12)，变化超过 0.5，输出。
        const positions = arrangeCanvasByConnections(nodes, []);
        expect(sorted(positions)).toEqual({ b: { x: 264, y: 12 } });
    });
});

describe("整理后的取景（padding 0.12、左上 48）", () => {
    test("按全部边界计算倍率并使左上角落在 (48,48)", () => {
        const bounds = { left: 100, top: 50, right: 1100, bottom: 650 };
        const viewport = arrangeViewportForBounds(bounds, { width: 800, height: 600 });
        const expectedScale = 800 / (1000 * 1.24);
        expect(viewport.k).toBeCloseTo(expectedScale, 8);
        expect(bounds.left * viewport.k + viewport.x).toBeCloseTo(48, 8);
        expect(bounds.top * viewport.k + viewport.y).toBeCloseTo(48, 8);
    });

    test("倍率钳制在 0.05–8", () => {
        expect(arrangeViewportForBounds({ left: 0, top: 0, right: 10, bottom: 10 }, { width: 4000, height: 4000 }).k).toBe(8);
        expect(arrangeViewportForBounds({ left: 0, top: 0, right: 1_000_000, bottom: 1_000_000 }, { width: 800, height: 600 }).k).toBe(0.05);
    });
});
