import { describe, expect, test } from "bun:test";

import { canvasBatchDownloadTargets, downloadableCanvasMediaNodes } from "../src/lib/canvas/canvas-batch-download";
import { CanvasNodeType, type CanvasNodeData } from "../src/types/canvas";

function node(overrides: Partial<CanvasNodeData> = {}): CanvasNodeData {
    return {
        id: "node-1",
        type: CanvasNodeType.Image,
        title: "分镜 1",
        position: { x: 0, y: 0 },
        width: 1024,
        height: 1024,
        metadata: { content: "https://cdn.example/a.png", mimeType: "image/png", status: "success" },
        ...overrides,
    };
}

describe("downloadableCanvasMediaNodes", () => {
    test("只保留有内容或存储键的图片、视频与音频", () => {
        const nodes = [
            node({ id: "image", type: CanvasNodeType.Image }),
            node({ id: "video", type: CanvasNodeType.Video, metadata: { storageKey: "resource:v1" } }),
            node({ id: "audio", type: CanvasNodeType.Audio }),
            node({ id: "text", type: CanvasNodeType.Text, metadata: { content: "文案" } }),
            node({ id: "empty", type: CanvasNodeType.Image, metadata: { status: "loading" } }),
        ];
        expect(downloadableCanvasMediaNodes(nodes).map((item) => item.id)).toEqual(["image", "video", "audio"]);
    });

    test("图层合成未完成时跳过，完成后参与下载", () => {
        const pending = node({ id: "pending", metadata: { content: "https://cdn.example/b.png", imageLayerGroup: { compositeStatus: "processing" } as CanvasNodeData["metadata"]["imageLayerGroup"] } });
        const ready = node({ id: "ready", metadata: { content: "https://cdn.example/c.png", imageLayerGroup: { compositeStatus: "ready" } as CanvasNodeData["metadata"]["imageLayerGroup"] } });
        expect(downloadableCanvasMediaNodes([pending, ready]).map((item) => item.id)).toEqual(["ready"]);
    });

    test("按画布阅读顺序排列，避免批量下载次序随机", () => {
        const nodes = [
            node({ id: "third", position: { x: 0, y: 200 } }),
            node({ id: "second", position: { x: 300, y: 0 } }),
            node({ id: "first", position: { x: 0, y: 0 } }),
        ];
        expect(downloadableCanvasMediaNodes(nodes).map((item) => item.id)).toEqual(["first", "second", "third"]);
    });
});

describe("canvasBatchDownloadTargets", () => {
    test("文件名带画布名、节点名与日期，并保持扩展名", () => {
        const targets = canvasBatchDownloadTargets("短剧", [node({ title: "镜头A" })], new Date(2026, 9, 22));
        expect(targets).toHaveLength(1);
        expect(targets[0].fileName).toBe("短剧_镜头A_20261022.png");
    });

    test("同名素材追加序号，避免浏览器覆盖", () => {
        const targets = canvasBatchDownloadTargets("短剧", [
            node({ id: "a", title: "镜头" }),
            node({ id: "b", title: "镜头" }),
            node({ id: "c", title: "镜头" }),
        ], new Date(2026, 9, 22));
        expect(targets.map((item) => item.fileName)).toEqual([
            "短剧_镜头_20261022.png",
            "短剧_镜头_20261022_2.png",
            "短剧_镜头_20261022_3.png",
        ]);
    });

    test("只有存储键的视频同样可以批量下载", () => {
        const targets = canvasBatchDownloadTargets("短剧", [
            node({ type: CanvasNodeType.Video, title: "镜头B", metadata: { storageKey: "resource:v1", mimeType: "video/mp4" } }),
        ], new Date(2026, 9, 22));
        expect(targets[0].fileName).toBe("短剧_镜头B_20261022.mp4");
    });
});
