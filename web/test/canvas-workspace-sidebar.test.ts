import { expect, test } from "bun:test";
import { zhCN as canvasAZh } from "../src/i18n/messages/areas/canvasA/zh-CN";
import { zhCN as canvasCZh } from "../src/i18n/messages/areas/canvasC/zh-CN";
import { readFileSync } from "node:fs";
import { canvasDockStyle } from "../src/lib/canvas/canvas-aceternity-style";
import { canvasThemes } from "../src/lib/canvas-theme";

const component = (name: string) => readFileSync(new URL(`../src/components/canvas/${name}`, import.meta.url), "utf8");

test("canvas removes the standalone asset tray while retaining sidebar assets and zoom controls", () => {
    const page = readFileSync(new URL("../src/pages/canvas/project.tsx", import.meta.url), "utf8");
    expect(page).not.toContain("CanvasAssetTray");
    expect(page).toContain("<CanvasZoomControls");
    expect(page).toContain("<CanvasWorkspacePanel");
    expect(component("canvas-workspace-panel.tsx")).toContain("<CanvasWorkspaceAssetPanel");
});

test("workspace keeps a permanent rail and independent task/history entries", () => {
    const source = component("canvas-workspace-panel.tsx");
    for (const label of ["节点列表", "素材广场", "资产库", "添加节点", "全部功能", "导演台", "编辑器", "任务", "历史"]) expect(source).toContain(label);
    expect(source).not.toContain("主页");
    expect(source).not.toContain('id: "tools"');
    expect(source).not.toContain("CanvasWorkspaceToolPanel");
    expect(source).not.toContain("onInsertTool");
    expect(source).toContain('aria-label="画布工作区菜单"');
    expect(source).toContain('aria-pressed={id === "editor" ? undefined : open && pinned === id}');
    expect(source).toContain('aria-expanded={id === "editor" ? undefined : visible && tab === id}');
    expect(source).toContain('aria-haspopup={id === "editor" ? "dialog" : undefined}');
    expect(source).toContain("<CanvasWorkspaceHistoryPanel");
    expect(source).toContain("<CanvasWorkspaceAssetPanel");
    expect(source).toContain('aria-label="画布工作区"');
    expect(source).not.toContain("<AppDrawer");
});

test("asset panel uses scoped paginated data and existing insertion contract", () => {
    const source = component("canvas-workspace-asset-panel.tsx");
    expect(source).toContain('["canvas-workspace-assets", userId, category, kind, search]');
    expect(source).toContain("loadAssetLibraryPage");
    expect(source).toContain('useState<AssetCategory | "all">("all")');
    expect(source).toContain('category: category === "all" ? undefined : category');
    expect(source).toContain("assetPickerItemsToInsertPayloads");
    expect(source).toContain("query.fetchNextPage()");
    expect(source).toContain('role="alert"');
    expect(source).toContain("disabled={!insertable || Boolean(inserting)}");
});

test("image style and presets remain visible without the prompt template picker", () => {
    const source = component("canvas-node-prompt-panel.tsx");
    expect(source).toContain("canvas-node-tool-controls-inline");
    expect(source).toContain("<CanvasChooseImageStylePicker");
    expect(source).toContain("<CanvasNineGridPicker");
    expect(source).toMatch(/dense\s+appearance="quiet"/);
    expect(source).toContain('const showPromptTemplates = !simpleMode && mode !== "image"');
    expect(source).toMatch(/\{showPromptTemplates\s*\?\s*\(?\s*<CanvasPresetPicker/);
    expect(source).toContain("if (showPromptTemplates &&");
    expect(source).not.toContain('aria-label="生成工具"');
    expect(component("canvas-choose-image-style-picker.tsx")).toContain('resolvedLabel || t("canvasA.toolPicker.style.short")');
    expect(canvasAZh.toolPicker.style.short).toBe("风格");
});

test("history explicitly describes its bounded dataset", () => {
    expect(component("canvas-workspace-history-panel.tsx")).toContain('t("canvasC.workspaceHistory.title")');
    expect(canvasCZh.workspaceHistory.title).toContain("最近 30 条（含 Agent）");
});

test("cleared tool references do not fall back to the original generation prompt", () => {
    const source = readFileSync(new URL("../src/pages/canvas/use-canvas-render-model.ts", import.meta.url), "utf8");
    const toolReferences = source.split("const toolMentionReferencesByNodeId = useMemo")[1].split("const tokens =")[0];
    expect(toolReferences).toContain("const text = nodeGenerationPrompt(node);");
    expect(toolReferences).not.toContain("||");
});

test("workspace starts collapsed and keeps separated navigation and toggle below history", () => {
    const page = readFileSync(new URL("../src/pages/canvas/project.tsx", import.meta.url), "utf8");
    expect(page).toContain("const [workspaceOpen, setWorkspaceOpen] = useState(false)");
    const panel = component("canvas-workspace-panel.tsx");
    expect(panel).toContain('className="canvas-workspace-rail-items"');
    expect(panel.lastIndexOf("<button")).toBeGreaterThan(panel.indexOf("entries.map"));
    const css = component("canvas-workspace-panel.css");
    const geometry = component("canvas-workspace-rail.css");
    expect(geometry).toContain("gap: var(--rail-gap)");
    expect(geometry).toContain("padding: 0 0 var(--space-3)");
    expect(geometry).toMatch(/\.canvas-workspace-rail-button\s*\{[^}]*width: 56px;[^}]*height: 57px;[^}]*gap: 3px;/);
    expect(css).toContain(".canvas-workspace-rail > .canvas-workspace-rail-toggle");
    expect(css).toContain("prefers-reduced-motion: reduce");
    expect(geometry).not.toContain("transition: all");
});

test("rail inherits canvas dock colors from the workspace shell", () => {
    const panel = component("canvas-workspace-panel.tsx");
    expect(panel).toContain("const colorTheme = useActiveTheme()");
    expect(panel).toContain("canvasThemes[colorTheme]");
    expect(panel).toContain("...canvasDockStyle(theme)");
    expect(panel).toContain("background: undefined");
    expect(panel).not.toContain('boxShadow: "none"');
    const styles = component("canvas-workspace-panel.css");
    const railCss = styles.slice(styles.indexOf(".canvas-workspace-rail {")).split(".canvas-workspace-rail :focus")[0] + component("canvas-workspace-rail.css");
    expect(railCss).not.toContain("var(--muted-foreground)");
    expect(railCss).not.toContain("var(--workspace-navigation)");
    for (const token of ["--dock-command-hover", "--dock-command-active", "--dock-command-active-text"]) expect(railCss).toContain(`var(${token})`);
    for (const theme of Object.values(canvasThemes)) {
        const style = canvasDockStyle(theme);
        expect(style.background).toBe("var(--dock-surface)");
        expect(style.color).toBe(theme.toolbar.item);
    }
});

test("project heading, rail and inline panel stay in one corner without intercepting the rest of the canvas", () => {
    const page = readFileSync(new URL("../src/pages/canvas/project.tsx", import.meta.url), "utf8");
    const panel = component("canvas-workspace-panel.tsx");
    const styles = component("canvas-workspace-panel.css");
    expect(page).toContain("<CanvasViewport");
    expect(page).not.toContain("canvas-workspace-backdrop");
    expect(page).toContain("canvas-main-with-workspace");
    expect(styles).toContain(".canvas-main-with-workspace .canvas-editor-shell {\n    z-index: 0;");
    expect(page).toContain("projectHeading={projectHeading}");
    expect(panel).toMatch(/<div\s+className="canvas-workspace-shell"/);
    expect(panel).not.toContain("hasLocalHeading");
    expect(panel).not.toContain("screens.lg");
    expect(styles).toMatch(/\.canvas-workspace-corner \{[^}]*pointer-events: none;/);
    expect(styles).toMatch(/\.canvas-workspace-shell \{[^}]*pointer-events: auto;/);
    expect(component("canvas-workspace-rail.css")).toContain("grid-template-columns: 56px minmax(0, 1fr)");
    expect(styles).toContain("left: var(--canvas-workspace-inset)");
    expect(styles).toContain(".canvas-workspace-zoom-controls");
    expect(styles).toContain(".canvas-main-with-workspace > .canvas-project-sidebar {\n        margin-left: var(--space-16);");
    expect(styles).not.toContain(".canvas-main-with-workspace .canvas-topbar {");
    expect(panel).not.toContain("canvas-workspace-rail-divider");
    expect(panel).not.toContain("<strong>工作区</strong>");
    expect(styles).toMatch(/\.canvas-workspace-rail > \.canvas-workspace-rail-toggle\s*\{[^}]+margin-top: auto;/);
    expect(styles).not.toContain("border-right: 1px solid var(--dock-border)");
    expect(styles).not.toContain('canvas-workspace-rail-button[aria-pressed="true"]::before');
    const rail = component("canvas-workspace-rail.css");
    expect(page).toContain("data-canvas-theme={colorTheme}");
    expect(rail).toContain("background: var(--canvas-frame, var(--canvas-workspace-material));");
    expect(rail).toMatch(/\.canvas-main-with-workspace\[data-canvas-theme="light"\]\s*\{[^}]*--canvas-frame: #fff;[^}]*--canvas-paper: #f6f6f6;/);
    expect(rail).not.toMatch(/\[data-canvas-editor\]::after\s*\{[^}]*box-shadow/);
    expect(rail).toMatch(/\[data-canvas-editor\]\s*\{[^}]*overflow: hidden;[^}]*isolation: isolate;/);
    expect(styles).toContain(".canvas-workspace-panel > :is(header, .border-b) {\n    border-bottom: 0 !important;");
    expect(page).toContain('workspaceOpen ? "canvas-workspace-expanded" : ""');
});
