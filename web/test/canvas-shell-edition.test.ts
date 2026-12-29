import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { resolve } from "node:path";
import { agentDockWidthBounds, AGENT_DOCK_DEFAULT_WIDTH, clampAgentDockWidth, restoreAgentPanelDock } from "@/lib/canvas/agent-panel-dock";
import { AGENT_PANEL_DRAG_THRESHOLD, AGENT_PANEL_LAYOUT_KEY, changeAgentPanelLayout, clampAgentPanelLayout, defaultAgentPanelLayout, restoreAgentPanelLayout } from "@/lib/canvas/agent-panel-layout";
import { clampAgentLauncherPosition, moveAgentLauncher, restoreAgentLauncherPosition, resolveAgentLauncherAvatarHeight } from "@/lib/canvas/agent-launcher-position";
import { DEFAULT_CANVAS_APPEARANCE } from "@/lib/canvas/agent-appearance";

const root = resolve(import.meta.dir, "../src/components/canvas");
const read = (file: string) => readFileSync(resolve(root, file), "utf8");
const parse = (file: string) => createRequire(resolve(import.meta.dir, "../package.json"))("postcss").parse(read(file));

describe("L08 float geometry", () => {
    test("initial sample is 400×640, 12px from right and bottom", () => {
        expect(AGENT_DOCK_DEFAULT_WIDTH).toBe(400);
        expect(defaultAgentPanelLayout({ width: 826, height: 943 })).toEqual({ width: 400, height: 640, left: 414, top: 291 });
        expect(defaultAgentPanelLayout({ width: 1175, height: 943 })).toEqual({ width: 400, height: 640, left: 763, top: 291 });
        expect(defaultAgentPanelLayout({ width: 1280, height: 800 })).toEqual({ width: 400, height: 640, left: 868, top: 148 });
    });
    test("a docked body starts below a 48px topbar, 4px from right/bottom; the height follows the viewport", () => {
        const selectors = new Set(parse("canvas-cloud-agent.css").nodes.flatMap((node: any) => (node.type === "rule" ? [node.selector] : [])));
        expect(selectors.has(".canvas-agent-panel.is-docked")).toBe(true);
        const css = read("canvas-cloud-agent.css");
        expect(css).toContain("inset: 48px 4px 4px auto");
        expect(css).toContain("height: calc(100% - 52px)");
        expect(css).toContain("width: min(var(--agent-dock-width, 400px), calc(100vw - 64px))");
    });
    test("drag threshold and secondary constraints", () => {
        expect(AGENT_PANEL_DRAG_THRESHOLD).toBe(4);
        const wide = { width: 1280, height: 800 };
        expect(changeAgentPanelLayout({ left: 400, top: 148, width: 400, height: 640 }, "move", 3, 0, wide)).toEqual({ left: 400, top: 148, width: 400, height: 640 });
        expect(changeAgentPanelLayout({ left: 400, top: 148, width: 400, height: 640 }, "move", 4, 0, wide).left).toBe(404);
        expect(changeAgentPanelLayout({ left: 868, top: 148, width: 400, height: 640 }, "northwest", -40, 25, wide)).toEqual({ left: 828, top: 173, width: 440, height: 615 });
        expect(changeAgentPanelLayout({ left: 868, top: 148, width: 400, height: 640 }, "northwest", -400, -148, wide)).toEqual({ left: 468, top: 48, width: 800, height: 728 });
        expect(changeAgentPanelLayout({ left: 868, top: 148, width: 400, height: 640 }, "move", 10000, 10000, wide)).toEqual({ left: 868, top: 148, width: 400, height: 640 });
        expect(clampAgentPanelLayout({ left: -12, top: -10, width: 1000, height: 1000 }, { width: 300, height: 360 })).toEqual({ left: 12, top: 48, width: 276, height: 288 });
        expect(clampAgentPanelLayout({ left: 0, top: 0, width: 20, height: 20 }, { width: 100, height: 100 })).toEqual({ left: 12, top: 48, width: 76, height: 28 });
        expect(AGENT_PANEL_LAYOUT_KEY).toBe("canvas:agent-panel-layout:v3");
        expect(restoreAgentPanelLayout("broken", wide)).toEqual(defaultAgentPanelLayout(wide));
        expect(restoreAgentPanelLayout(JSON.stringify({ left: 0, top: 0, width: 10, height: 10 }), wide)).toEqual({ left: 12, top: 48, width: 320, height: 400 });
        expect(restoreAgentPanelLayout(JSON.stringify({ left: 868, top: 148, width: 400, height: 640 }), wide)).toEqual({ left: 868, top: 148, width: 400, height: 640 });
    });
    test("dock width has 320–600 bounds and reserves the right corner at every viewport", () => {
        expect(agentDockWidthBounds(826)).toEqual({ min: 320, max: 600 });
        expect(agentDockWidthBounds(1024)).toEqual({ min: 320, max: 600 });
        expect(clampAgentDockWidth(999, 826)).toBe(600);
        expect(agentDockWidthBounds(826, 424)).toEqual({ min: 320, max: 402 });
        expect(clampAgentDockWidth(600, 768, 424)).toBe(344);
        expect(clampAgentDockWidth(600, 1024, 424)).toBe(600);
        expect(clampAgentDockWidth(600, 826, 520)).toBe(320);
        expect(clampAgentDockWidth(200, 826)).toBe(320);
        expect(clampAgentDockWidth(420, 320)).toBe(256);
        expect(clampAgentDockWidth(420, 40)).toBe(0);
        expect(clampAgentDockWidth(NaN, 826)).toBe(400);
        expect(restoreAgentPanelDock(null)).toEqual({ docked: false, width: 400 });
        expect(restoreAgentPanelDock('{"docked":true,"width":500}')).toEqual({ docked: true, width: 500 });
    });
    test("floating does not reserve editor width; only an active dock marks the editor", () => {
        const source = read("canvas-cloud-agent-panel.tsx");
        expect(source).toContain('data-agent-placement={dock.active ? "docked" : "floating"}');
        expect(source).toContain('className={`canvas-agent-panel fixed z-[calc(var(--z-toast)+1)] flex min-w-0 flex-col overflow-hidden${dock.active ? " is-docked" : ""}`}');
        expect(read("canvas-workspace-rail.css")).not.toContain(".canvas-main-toolbar");
        expect(read("canvas-workspace-rail.css")).toContain("top: calc(-1 * var(--canvas-topbar-h));");
        expect(read("canvas-workspace-panel.css")).not.toContain("container-type: inline-size");
    });
    test("docking narrows the editor but preserves the full width of the top bar", () => {
        const layout = read("../../layouts/user-layout.tsx");
        expect(layout).toContain('"--agent-dock-width": `${agentDock.width}px`');
        expect(layout).not.toContain("paddingRight: agentDock.width");
        const css = read("canvas-workspace-rail.css");
        expect(css).toMatch(/\[data-agent-docked="true"\] #canvas-main\s*\{[^}]*margin-right: var\(--agent-dock-width\);[^}]*overflow: visible;/);
        expect(css).toMatch(/\.canvas-editor-shell > \.canvas-topbar\s*\{[^}]*right: calc\(-1 \* var\(--agent-dock-width\)\);/);
        expect(css).toContain("grid-template-columns: minmax(0, 1fr) auto minmax(max-content, 1fr)");
        expect(css).not.toContain("@container canvas-editor");
    });
});

describe("L08 launcher and motion", () => {
    test("only an empty canvas uses the prompt; the shared avatar stays mounted while the panel opens", () => {
        const panel = read("canvas-cloud-agent-panel.tsx");
        expect(panel).toMatch(/: canvasEmpty \? \(\s*!open && <EmptyCanvasAgentLauncher[^>]+\/>\s*\) : \(\s*<AgentLauncher [^>]*hidden=\{open\}/);
        const { avatarHeight, avatarType } = DEFAULT_CANVAS_APPEARANCE;
        expect(avatarType).toBe("bundle");
        expect(resolveAgentLauncherAvatarHeight(avatarHeight, 480 / 432, { width: 1175, height: 943 }, true)).toBe(220);
        expect(resolveAgentLauncherAvatarHeight(avatarHeight, 480 / 432, { width: 390, height: 844 }, true)).toBe(120);
    });
    test("the shared avatar uses its saved anchor, size and drag threshold", () => {
        expect(restoreAgentLauncherPosition('{"right":700,"bottom":900}', { width: 826, height: 943 }, { width: 244, height: 220 })).toEqual({ right: 562, bottom: 703 });
        expect(restoreAgentLauncherPosition(null, { width: 826, height: 943 })).toEqual({ right: 20, bottom: 20 });
        expect(moveAgentLauncher({ start: { right: 20, bottom: 20 }, x: 0, y: 0, dragged: false }, 5.99, 0, { width: 1280, height: 800 })).toEqual({ dragged: false, position: { right: 20, bottom: 20 } });
        expect(moveAgentLauncher({ start: { right: 20, bottom: 20 }, x: 0, y: 0, dragged: false }, 6, 0, { width: 1280, height: 800 }).dragged).toBe(true);
        expect(clampAgentLauncherPosition({ right: 999, bottom: -4 }, { width: 90, height: 90 })).toEqual({ right: 7, bottom: 7 });
    });
    test("dock/float and secondary controls carry independent clocks, and reduced motion removes movement", () => {
        const css = read("canvas-cloud-agent.css");
        expect(css).toMatch(/transition:\s*right 280ms cubic-bezier\(\.?0?\.2, 0, 0, 1\),\s*bottom 280ms cubic-bezier\(\.?0?\.2, 0, 0, 1\),\s*border-radius 280ms cubic-bezier\(\.?0?\.2, 0, 0, 1\)/);
        expect(css).toContain("-webkit-backdrop-filter: blur(10px)");
        expect(css).toContain("--agent-panel-radius-float: 29px");
        expect(css).toContain("--agent-radius-shell: 20px");
        expect(css).toMatch(/\.canvas-agent-panel \.agent-composer-surface \{\s*border-radius: 21px;/);
        const source = read("canvas-cloud-agent-panel.tsx");
        expect(source).toContain("duration: reducedMotion ? 0 : 0.28, ease: [0.2, 0, 0, 1]");
        expect(source).toContain("y: 16, scale: 0.96");
        expect(source).toContain("exporting={exporting}");
        expect(source).toContain("onCollapse={onCollapse}");
        expect(source).toContain("onReplyOption={pendingQuestion ? undefined : (text) => void submit(text)}");
        expect(source).toContain("await createAgentRun(request)");
        expect(css).toContain("@media (max-width: 767px)");
        expect(css).toContain("visibility: hidden;");
        expect(css).toContain("transition: none;");
    });
});

describe("L01–L03 shell contracts and CSS", () => {
    test("desktop shell declares a 56px rail, 48px header and two rows", () => {
        const css = read("canvas-workspace-rail.css");
        expect(css).toContain("grid-template-columns: 56px minmax(0, 1fr)");
        expect(css).toContain("grid-template-rows: 48px minmax(0, 1fr)");
        expect(css).toContain("width: 56px");
        expect(css).toContain("height: 48px");
        expect(css).toMatch(/--rail-gap: clamp\(2px,[^;]+, 12px\);/);
        expect(css).toContain("gap: 3px");
        expect(css).toContain("height: 57px");
        expect(css).toContain("grid-column: 2;");
        expect(css).toContain("grid-row: 2;");
        expect(css).not.toContain("inset: max(var(--canvas-workspace-edge)");
        const panel = read("canvas-workspace-panel.tsx");
        expect(panel).toContain("canvas-workspace-rail-home");
        expect(panel).not.toContain("hasLocalHeading");
        expect(panel).not.toContain("heading:");
        for (const label of ["节点列表", "素材广场", "资产库", "添加节点", "全部功能", "导演台", "编辑器", "任务", "历史"]) expect(panel).toContain(label);
        expect(panel).toContain("onInsertAssets");
        expect(panel).toContain("onCancelTask");
        expect(panel).toContain("<CanvasWorkspaceHistoryPanel");
        expect(panel).toContain("<CanvasWorkspaceAssetPanel");
        expect(panel).toContain("<CanvasWorkspaceNodeListPanel");
        expect(panel).not.toContain("<strong>工作区</strong>");
        const menu = readFileSync(resolve(root, "../../pages/canvas/canvas-project-top-bar.tsx"), "utf8");
        expect(menu).toContain("projectContext?: CanvasContextSummary");
        expect(menu).toContain("CanvasProjectTabs");
        const tabs = readFileSync(resolve(root, "../../pages/canvas/canvas-project-tabs.tsx"), "utf8");
        expect(tabs).toContain("onCreateProject");
        expect(tabs).toContain("onDeleteProject");
        expect(menu).toContain("onOpenSearch");
        expect(menu).toContain("onImportJimeng");
        expect(menu).toContain("onShare");
        expect(menu).toContain("onEnterFocusMode");
        expect(menu).toContain("shortDramaGuide.onToggle");
        expect(menu).toContain("openWorkspaceWallet");
        expect(menu).toContain("CanvasShortcutsModal");
        expect(menu).toContain('aria-label="画布顶部功能区"');
    });
    test("project popover, 140 base/88 min, and zoom menu do not hard-code the sample's height", () => {
        const css = readFileSync(resolve(root, "../../pages/canvas/canvas-project-tabs.css"), "utf8");
        expect(css).toContain("width: 220px");
        expect(css).toContain("min-width: min(88px, 100%)");
        expect(css).toContain("max-width: min(140px, 100%)");
        expect(css).toContain("flex: 0 140px");
        expect(read("canvas-cloud-agent.css")).toContain("width: min(332px, calc(100vw - 24px))");
    });
    test("all owned stylesheets parse; no accidental universal modal or button overrides", () => {
        const files = ["canvas-cloud-agent.css", "canvas-workspace-panel.css", "canvas-workspace-rail.css"];
        for (const file of files) expect(parse(file).nodes.length).toBeGreaterThan(0);
        expect(read("canvas-workspace-rail.css")).not.toContain(".ant-modal");
        expect(read("canvas-cloud-agent.css")).toContain(".canvas-agent-launcher-hit");
        expect(read("canvas-workspace-rail.css")).toContain("border-radius: var(--r-2xl);");
    });
});
