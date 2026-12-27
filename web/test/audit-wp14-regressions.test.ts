import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { buildNodeConfig as buildConfigNodeConfig } from "@/components/canvas/canvas-config-node-panel";
import { defaultConfig } from "@/stores/use-config-store";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

const source = (path: string) => readFileSync(resolve(import.meta.dir, "..", path), "utf8");

test("工作流参数缺失时 videoSeconds 回退到全局默认时长", () => {
    const node: CanvasNodeData = {
        id: "workflow-node",
        type: CanvasNodeType.Config,
        title: "工作流",
        position: { x: 0, y: 0 },
        width: 320,
        height: 240,
        metadata: { workflowProvider: "runninghub", generationMode: "video", workflowParameters: {} },
    };
    const result = buildConfigNodeConfig({ ...defaultConfig, videoSeconds: "13" }, node, "video", { capability: "video" });
    expect(result.videoSeconds).toBe("13");
});

test("面板清理：恒定开关、无用 import、重复的挂载流程与删除对话的快照", () => {
    const panel = source("src/components/canvas/canvas-cloud-agent-panel.tsx");
    expect(panel).not.toContain("needsBrowserReceipt");
    expect(panel).not.toContain("CanvasNodeData");
    expect(panel).not.toMatch(/import \{[^}]*\bX\b[^}]*\} from "lucide-react"/);
    expect(panel).toContain("const mountSkillsToConversation = useCallback(");
    expect(panel.match(/const isCurrent = \(\) => presetApplyingRef\.current === token/g)?.length).toBe(1);
    // 技能市场请求传 AbortSignal；加载更多失败有提示。
    expect(panel.match(/controller\.signal,/g)?.length).toBeGreaterThanOrEqual(2);
    expect(panel).toContain('appMessage.error("加载更多技能失败，请重试")');
    // 删除当前对话：保存使用新建空白对话后的列表。
    expect(panel).toContain("const created = id === activeConversationId ? startNewConversation(next) : null;");
    expect(panel).toContain("created ? created.conversations : next");
});

test("配置面板清理：颜色 token、死代码删除、无重复的配置补丁", () => {
    const panel = source("src/components/canvas/canvas-config-node-panel.tsx");
    expect(panel).not.toContain('theme.accent.danger + "18"');
    expect(panel).not.toContain("videoOperationOptions");
    expect(panel).not.toContain("defaultVideoOperation");
    expect(panel).not.toContain("videoConfigPatch");
    expect(panel).not.toContain("audioConfigPatch");
    expect(panel).not.toContain("defaultImageParamsForModel");
    expect(panel).not.toContain("modelCompatibilityError");
    expect(panel).not.toContain("modelOptionName");
    expect(panel).not.toContain("resolveModelChannel");
    expect(panel).not.toContain("normalizeVideoValue");
    expect(panel).toContain("return value === undefined || value === null ? undefined : String(value);");
});

test("页面清理：投影入口死状态、颜色字面值与重复实现", () => {
    const page = source("src/pages/canvas/project.tsx");
    expect(page).not.toContain("CinematicAgentEntry");
    expect(page).not.toContain("artCritiqueRunningRef");
    expect(page).not.toContain("assistantClosing");
    expect(page).not.toContain("assistantMounted");
    expect(page).not.toContain("assistantOpen");
    expect(page).not.toContain("navigator.clipboard?.writeText(prompt).then(");
    expect(page).toContain("const revealCanvasNode = useCallback(");
    expect(page).toContain("removeNodeDrawingCaches(");
    expect(page).toContain("copyImageAddressFallback(");
    expect(page).toContain('cancelPendingConnectionCreate();\n            setContextMenu({ type: "connection"');
});

test("设置与连线：语义 token 与共享的贝塞尔路径", () => {
    const settings = source("src/components/canvas/canvas-cloud-agent-settings.tsx");
    expect(settings).not.toMatch(/#[0-9a-fA-F]{3,8}/);
    expect(settings).toContain("var(--status-error)");
    expect(settings).toContain("var(--status-warning)");
    const connections = source("src/components/canvas/canvas-connections.tsx");
    const paths = source("src/lib/canvas/canvas-connection-path.ts");
    expect(connections).toContain('from "@/lib/canvas/canvas-connection-path"');
    expect(source("src/pages/canvas/use-canvas-selection-controller.ts")).toContain('from "@/lib/canvas/canvas-connection-path"');
    expect((connections + paths).match(/function bezierConnectionPath\(/g)?.length).toBe(1);
    expect(paths.match(/C \$\{startX \+ controlOffset\}/g)?.length).toBe(1);
});

test("批量表：删除无调用方的导出并共用列上限常量", () => {
    const hook = source("src/pages/canvas/use-canvas-batch-table.ts");
    expect(hook).not.toContain("fillRowsFromConnections");
    expect(hook).not.toContain("moveReferenceCell");
    expect(hook).not.toContain("addTextColumn");
    expect(hook).not.toContain("syncRowsFromConnections");
    expect(hook).toContain("count: MAX_BATCH_REFERENCE_COLUMNS");
    expect(hook).not.toContain("count: 10");
});
