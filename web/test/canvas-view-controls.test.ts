import { describe, expect, test } from "bun:test";

import { canvasViewPillAvailableWidth, placeCanvasDockPopover, resolveCanvasViewPillOrientation, resolveCanvasZoomInputCommit, sanitizeCanvasZoomInput, CANVAS_ZOOM_PERCENT_MAX, CANVAS_ZOOM_PERCENT_MIN } from "../src/lib/canvas/canvas-view-controls";

describe("左下视图胶囊换向（24px 滞回）", () => {
    test("W=206：A=222 横、221 竖、245 竖、246 横", () => {
        expect(resolveCanvasViewPillOrientation("horizontal", 206, 222)).toBe("horizontal");
        expect(resolveCanvasViewPillOrientation("horizontal", 206, 221)).toBe("vertical");
        expect(resolveCanvasViewPillOrientation("vertical", 206, 245)).toBe("vertical");
        expect(resolveCanvasViewPillOrientation("vertical", 206, 246)).toBe("horizontal");
    });

    test("W=210（三位数）：阈值整体右移 4，回展与收起仍差 24", () => {
        expect(resolveCanvasViewPillOrientation("horizontal", 210, 226)).toBe("horizontal");
        expect(resolveCanvasViewPillOrientation("horizontal", 210, 225)).toBe("vertical");
        expect(resolveCanvasViewPillOrientation("vertical", 210, 249)).toBe("vertical");
        expect(resolveCanvasViewPillOrientation("vertical", 210, 250)).toBe("horizontal");
    });

    test("W 未测出时保持方向", () => {
        expect(resolveCanvasViewPillOrientation("horizontal", 0, 10)).toBe("horizontal");
        expect(resolveCanvasViewPillOrientation("vertical", Number.NaN, 9999)).toBe("vertical");
    });
});

describe("可用宽度预算", () => {
    test("无遮挡时就是画布宽扣 16", () => {
        expect(canvasViewPillAvailableWidth({ canvasWidth: 767, toolbarLeft: 8, toolbarTop: 700, toolbarBottom: 740 })).toBe(751);
    });

    test("迷你剪辑面板与底条高度相交时取面板左缘到工具栏左缘的距离", () => {
        expect(
            canvasViewPillAvailableWidth({
                canvasWidth: 767,
                toolbarLeft: 8,
                toolbarTop: 700,
                toolbarBottom: 740,
                clipPanels: [{ left: 300, right: 420, top: 650, bottom: 760 }],
            }),
        ).toBe(292);
    });

    test("不相交的剪辑面板不参与预算", () => {
        expect(
            canvasViewPillAvailableWidth({
                canvasWidth: 767,
                toolbarLeft: 8,
                toolbarTop: 700,
                toolbarBottom: 740,
                clipPanels: [{ left: 300, right: 420, top: 200, bottom: 300 }],
            }),
        ).toBe(751);
    });
});

describe("缩放数字输入", () => {
    test("只保留数字：粘贴 38.5% 得到 385", () => {
        expect(sanitizeCanvasZoomInput("38.5%")).toBe("385");
        expect(sanitizeCanvasZoomInput("1 0 0 %")).toBe("100");
        expect(sanitizeCanvasZoomInput("abc")).toBe("");
    });

    test("空串、未改动或钳制后等于当前读数都不提交", () => {
        expect(resolveCanvasZoomInputCommit("", 38)).toBeNull();
        expect(resolveCanvasZoomInputCommit("38", 38)).toBeNull();
        expect(resolveCanvasZoomInputCommit("038", 38)).toBeNull();
        expect(resolveCanvasZoomInputCommit("38.5%", 38)).toBe(3.85);
    });

    test("整数钳到 5–800", () => {
        expect(CANVAS_ZOOM_PERCENT_MIN).toBe(5);
        expect(CANVAS_ZOOM_PERCENT_MAX).toBe(800);
        expect(resolveCanvasZoomInputCommit("1", 100)).toBe(0.05);
        expect(resolveCanvasZoomInputCommit("9999", 100)).toBe(8);
        expect(resolveCanvasZoomInputCommit("200", 100)).toBe(2);
    });
});

describe("上方居中浮层定位", () => {
    test("常规锚点：居中、间距 8、留白 12", () => {
        const box = placeCanvasDockPopover({ left: 160, top: 700, right: 188 }, { preferredWidth: 200, viewportWidth: 1000, viewportHeight: 800 });
        expect(box.width).toBe(200);
        expect(box.left).toBe(74);
        expect(box.bottom).toBe(108);
        expect(box.maxHeight).toBe(680);
        expect(box.transformOriginX).toBe(100);
    });

    test("靠左/小视窗时夹在 12 留白内", () => {
        const box = placeCanvasDockPopover({ left: 8, top: 60, right: 36 }, { preferredWidth: 200, viewportWidth: 220, viewportHeight: 400 });
        expect(box.width).toBe(196);
        expect(box.left).toBe(12);
        expect(box.transformOriginX).toBe(10);
        expect(box.maxHeight).toBe(40);
    });
});
