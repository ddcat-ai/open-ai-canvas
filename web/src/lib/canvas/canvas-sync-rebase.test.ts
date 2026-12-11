import assert from "node:assert/strict";
import test from "node:test";

import type { CanvasProject } from "../../stores/canvas/use-canvas-store.ts";
import type { CanvasNodeData } from "../../types/canvas.ts";
// @ts-expect-error -- Node 原生 TypeScript 测试运行器需要保留扩展名。
import { adoptServerMediaAssetBindings } from "./canvas-sync-rebase.ts";

function project(nodes: CanvasNodeData[]): CanvasProject {
    return {
        id: "canvas",
        title: "测试画布",
        createdAt: "2026-01-01T00:00:00.000Z",
        updatedAt: "2026-01-01T00:00:00.000Z",
        nodes,
        connections: [],
        chatSessions: [],
        activeChatId: null,
        backgroundMode: "dots",
        showImageInfo: false,
        viewport: { x: 0, y: 0, k: 1 },
        previsScenes: [],
    };
}

function image(assetId: string, content = "/api/resources/r1/file", storageKey = "resource:r1"): CanvasNodeData {
    return {
        id: "image-1",
        type: "image",
        title: "素材",
        position: { x: 0, y: 0 },
        width: 320,
        height: 180,
        metadata: { assetId, content, storageKey, status: "success" },
    };
}

test("媒体资源未变时采纳服务端重新对齐的 assetId", () => {
    const server = project([image("asset-b")]);
    const editor = [image("asset-a")];
    const next = adoptServerMediaAssetBindings(server, editor);
    assert.equal(next[0].metadata?.assetId, "asset-b");
    assert.equal(editor[0].metadata?.assetId, "asset-a");
});

test("编辑器替换过媒体时保留本地绑定", () => {
    const server = project([image("asset-b")]);
    const editor = [image("asset-a", "/api/resources/r2/file", "resource:r2")];
    const next = adoptServerMediaAssetBindings(server, editor);
    assert.equal(next[0], editor[0]);
});

test("服务端没有该节点或绑定一致时不改动编辑器节点", () => {
    const server = project([image("asset-a")]);
    const editor = [image("asset-a")];
    assert.equal(adoptServerMediaAssetBindings(server, editor), editor);

    const missing = project([]);
    assert.equal(adoptServerMediaAssetBindings(missing, editor), editor);
});

test("没有资源标识的媒体按内容比较，内容一致才采纳绑定", () => {
    const server = project([image("asset-b", "https://example.com/a.png", "")]);
    assert.equal(adoptServerMediaAssetBindings(server, [image("asset-a", "https://example.com/a.png", "")])[0].metadata?.assetId, "asset-b");
    assert.equal(adoptServerMediaAssetBindings(server, [image("asset-a", "https://example.com/b.png", "")])[0].metadata?.assetId, "asset-a");
});
