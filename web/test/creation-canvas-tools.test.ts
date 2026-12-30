import { expect, test } from "bun:test";
import { canvasToolDraft, canvasToolHandoff, canvasToolKind, creationCanvasTools } from "../src/lib/creation/canvas-tools";
import { batchGenerationRows } from "../src/lib/canvas/canvas-batch-table";
import { syncBatchColumnReferences } from "../src/lib/canvas/canvas-batch-references";
import { createCanvasNode } from "../src/lib/canvas/canvas-project-domain";
import { CanvasNodeType } from "../src/types/canvas";
import type { ImageAsset, VideoAsset } from "../src/stores/use-asset-store";

const base = { id: "first", title: "素材", createdAt: "", updatedAt: "", coverUrl: "", tags: [] };
const image: ImageAsset = { ...base, kind: "image", data: { storageKey: "resource:image", dataUrl: "", width: 1024, height: 1024, bytes: 10, mimeType: "image/png" } };
const video: VideoAsset = { ...base, kind: "video", data: { storageKey: "resource:video", url: "", width: 1920, height: 1080, bytes: 10, mimeType: "video/mp4" } };

test("创作页的画布工具只接受与动作匹配的本账号素材", async () => {
    for (const [title, tool] of Object.entries(creationCanvasTools)) {
        const kind = ["视频复刻", "深度复刻", "智能拉片", "视频剪辑"].includes(title) ? "video" : "image";
        expect(canvasToolKind(tool!)).toBe(kind);
        const params = new URLSearchParams({ mode: "handoff", asset: base.id, studioTool: tool! });
        const asset = kind === "image" ? image : video;
        const next = await canvasToolHandoff(params, true, async (id) => {
            expect(id).toBe(base.id);
            return { asset };
        });
        expect(next).toEqual({ tool, asset });
        await expect(canvasToolHandoff(params, true, async () => ({ asset: kind === "image" ? video : image }))).rejects.toThrow("请重新选择");
    }
});

test("错误动作、多素材和已有画布不会触发转入", async () => {
    const link = "mode=handoff&asset=first&studioTool=region";
    const load = async () => {
        throw new Error("不应读取素材");
    };
    for (const query of [link + "&asset=second", link + "&studioTool=edit", link.replace("region", "__proto__"), link.replace("handoff", "new"), link.replace("first", "")]) {
        await expect(canvasToolHandoff(new URLSearchParams(query), true, load)).rejects.toThrow("画布工具链接无效");
    }
    const params = new URLSearchParams(link);
    await expect(canvasToolHandoff(params, false, load)).rejects.toThrow("画布工具链接无效");
    await expect(canvasToolHandoff(params, true, async () => ({ asset: { ...image, id: "other" } }))).rejects.toThrow("请重新选择");
    await expect(canvasToolHandoff(params, true, async () => ({ asset: { ...image, status: "archived" } }))).rejects.toThrow("请重新选择");
});

test("换装草稿保留人物引用，补齐服装图前没有可生成的行", () => {
    const person = createCanvasNode(CanvasNodeType.Image, { x: 0, y: 0 }, { storageKey: "resource:person" });
    const draft = canvasToolDraft("try-on", person.id);
    const target = createCanvasNode(draft.type, { x: 1000, y: 0 }, draft.metadata);
    const nodes = syncBatchColumnReferences([person, target], [{ id: "edge", ...draft.connection, toNodeId: target.id }]);
    const table = nodes[1].metadata!.batchTable!;
    expect(table.operation).toBe("try_on");
    expect(table.rows[0].inputNodeIds).toEqual([person.id, ""]);
    expect(batchGenerationRows(nodes[1], nodes)).toHaveLength(0);
    const garment = createCanvasNode(CanvasNodeType.Image, { x: 0, y: 500 }, { storageKey: "resource:garment" });
    table.rows[0].inputNodeIds[1] = garment.id;
    expect(batchGenerationRows(nodes[1], [...nodes, garment])).toHaveLength(1);
});

test("智能拉片使用与视频相连的列表模式文本草稿", () => {
    const draft = canvasToolDraft("breakdown", "video-source");
    expect(draft.type).toBe(CanvasNodeType.Text);
    expect(draft.metadata.listMode).toBe(true);
    expect(draft.metadata.composerContent).toContain("分镜表");
    expect(draft.connection.fromNodeId).toBe("video-source");
    expect(draft.metadata.taskId).toBeUndefined();
});
