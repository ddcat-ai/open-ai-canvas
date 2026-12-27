import { describe, expect, test } from "bun:test";
import { resolve } from "node:path";

import { CANVAS_WORKSPACE_PANEL_DEFAULT_WIDTH, CANVAS_WORKSPACE_PANEL_MAX_WIDTH, CANVAS_WORKSPACE_PANEL_VIEWPORT_RESERVE, clampCanvasWorkspacePanelWidth, resolveCanvasWorkspacePanelMaxWidth } from "../src/components/canvas/canvas-workspace-panel";

describe("左侧工作区面板宽度公式", () => {
    test("桌面默认 320，上限 380，窄窗保留 48", () => {
        expect(CANVAS_WORKSPACE_PANEL_DEFAULT_WIDTH).toBe(320);
        expect(CANVAS_WORKSPACE_PANEL_MAX_WIDTH).toBe(380);
        expect(CANVAS_WORKSPACE_PANEL_VIEWPORT_RESERVE).toBe(48);
        expect(resolveCanvasWorkspacePanelMaxWidth(826)).toBe(380);
        expect(clampCanvasWorkspacePanelWidth(0, 826)).toBe(320);
        expect(clampCanvasWorkspacePanelWidth(320, 826)).toBe(320);
        expect(clampCanvasWorkspacePanelWidth(380, 826)).toBe(380);
        expect(clampCanvasWorkspacePanelWidth(999, 826)).toBe(380);
    });

    test("窄窗时上下界一起收缩并保留 48 余量", () => {
        // n = 360 − 48 = 312 < 320：上下界都是 312。
        expect(resolveCanvasWorkspacePanelMaxWidth(360)).toBe(312);
        expect(clampCanvasWorkspacePanelWidth(320, 360)).toBe(312);
        expect(clampCanvasWorkspacePanelWidth(200, 360)).toBe(312);
    });

    test("左侧 Agent 占位计入上限", () => {
        expect(resolveCanvasWorkspacePanelMaxWidth(826, 240)).toBe(380);
        expect(resolveCanvasWorkspacePanelMaxWidth(600, 240)).toBe(312);
        expect(clampCanvasWorkspacePanelWidth(380, 600, 240)).toBe(312);
    });

    test("按 main.clientWidth 扣轨道 56 与余量 48：826 可到 380，826−400 只剩 322", () => {
        expect(resolveCanvasWorkspacePanelMaxWidth(826, 56)).toBe(380);
        // 右侧 Agent 停靠后 main 可用宽 426：426 − 56 − 48 = 322。
        expect(resolveCanvasWorkspacePanelMaxWidth(426, 56)).toBe(322);
        expect(clampCanvasWorkspacePanelWidth(380, 426, 56)).toBe(322);
    });

    test("非法持久值回落到默认，整数化后仍钳制", () => {
        expect(clampCanvasWorkspacePanelWidth(Number.NaN, 826)).toBe(320);
        expect(clampCanvasWorkspacePanelWidth(Number.POSITIVE_INFINITY, 826)).toBe(320);
        expect(clampCanvasWorkspacePanelWidth(351.6, 826)).toBe(352);
    });
});

test("真实左侧工作区面板支持拖拽、键盘与安全收尾", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/canvas-workspace-width.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
}, 35000);
