import { expect, test } from "bun:test";
import { IMAGE_WORKFLOW_LIBRARY } from "../src/pages/shop/shop-image-workflow-library";
import { importShopLayers } from "../src/pages/shop/shop-workflow-import";
import { cloneWorkflowNodes } from "../src/pages/shop/shop-canvas-workflows";

test("旧个人工作流按草稿类型取回最后输入，主动清空不恢复成模板内容", () => {
    const config = { chat: { text: "对话提示" }, image: { notes: "换装提示" }, notes: "复刻提示" };
    const layers = ["chat", "outfit", "video-replace", "product-video"].map((draftKind) => ({ id: draftKind, type: "draft" as const, draftKind, x: 0, y: 0, prompt: "模板", config }));
    const { nodes } = importShopLayers([
        ...cloneWorkflowNodes(layers),
        { ...layers[0], config: { chat: { text: "" } } },
        { ...layers[1], config: { image: { notes: "" } } },
        { ...layers[2], config: { notes: "" } },
        { ...layers[3], normalVideoDraft: { prompt: "视频提示", model: "", ratio: "", seconds: "", resolution: "", audio: false, watermark: false, references: [] } },
    ]);
    const expected = ["对话提示", "换装提示", "复刻提示", "模板", "", "", "", "视频提示"];
    expect(nodes.map((node) => node.metadata?.prompt)).toEqual(expected);
    expect(nodes.map((node) => node.metadata?.composerContent)).toEqual(expected);
});

test("120 个电商工作流复制后保留提示词、参考连线，示例图不进入生成参数", () => {
    expect(IMAGE_WORKFLOW_LIBRARY).toHaveLength(120);
    for (const workflow of IMAGE_WORKFLOW_LIBRARY) {
        const layers = cloneWorkflowNodes(workflow.nodes, true);
        const { nodes, connections } = importShopLayers(layers);
        expect(nodes.map((n) => n.type)).toEqual(["image", "image", "image"]);
        expect(nodes[0].id).not.toBe("product");
        expect(connections.map((c) => [c.fromNodeId, c.toNodeId])).toEqual([
            [nodes[0].id, nodes[1].id],
            [nodes[0].id, nodes[2].id],
        ]);
        expect(nodes[1].metadata?.prompt).toBe(workflow.nodes[1].prompt);
        expect(nodes[2].metadata?.composerContent).toBe(workflow.nodes[2].prompt);
        expect(JSON.stringify(nodes)).not.toContain("/commerce-workflows/");
    }
});
test("旧项目迁移保留素材、位置和文字，不恢复过期任务或无效连接", () => {
    const { nodes, connections } = importShopLayers([
        { id: "a", type: "text", text: "原文", x: -10, y: 80 },
        { id: "b", type: "generation", resourceId: "asset", generationKey: "stale", inputs: ["a", "a", "b", "missing"], x: 10, y: 20 },
        { id: "c", type: "video", resourceId: "clip", x: 30, y: 40 },
    ]);
    expect(nodes[0].metadata?.content).toBe("原文");
    expect(nodes[0].position).toEqual({ x: -10, y: 80 });
    expect(nodes[1].metadata?.storageKey).toBe("resource:asset");
    expect(nodes[2].type).toBe("video");
    expect(connections).toHaveLength(1);
    expect(JSON.stringify(nodes)).not.toContain("stale");
    expect(importShopLayers([])).toEqual({ nodes: [], connections: [] });
});
