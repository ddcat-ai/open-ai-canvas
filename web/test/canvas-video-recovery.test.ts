import { afterEach, expect, test } from "bun:test";
import { resolve } from "node:path";
import { recoveredVideoPayload, unlinkedCanvasVideos } from "@/lib/canvas/canvas-video-recovery";
import { getActiveUserScope, setActiveUserScope } from "@/lib/user-scope";
import { getGenerationOutputAsset, type GenerationTask } from "@/services/api/task-center";
import { apiClient } from "@/services/api/request";
import type { CanvasNodeData } from "@/types/canvas";

const originalAdapter = apiClient.defaults.adapter;
const originalScope = getActiveUserScope();
afterEach(() => {
    apiClient.defaults.adapter = originalAdapter;
    setActiveUserScope(originalScope);
});

const task = (id: string): GenerationTask => ({
    id,
    projectId: "board",
    type: "canvas_video",
    status: "succeeded",
    previewKind: "video",
    previewUrl: `/api/resources/${id}/file`,
    clientContext: { nodeId: "original" },
    prompt: "scene",
    attempts: 1,
    createdAt: "2026-01-01",
    updatedAt: "2026-01-01",
});
const asset = {
    id: "video-asset",
    kind: "video" as const,
    title: "result",
    tags: [],
    coverUrl: "",
    createdAt: "2026-01-01",
    updatedAt: "2026-01-01",
    metadata: { librarySaved: false, taskId: "replacement" },
    data: { url: "https://expired.invalid/video.mp4", storageKey: "resource:replacement", width: 1280, height: 720, bytes: 5000, mimeType: "video/mp4" },
};

test("旧节点仍有任务 ID、新节点未进快照时均能找回，按资源去掉当前、历史及重复结果", () => {
    const nodes = [
        { type: "video", id: "original", metadata: { storageKey: "resource:first", taskId: "old", mediaVersions: [{ media: { storageKey: "resource:prior" } }] } },
        { type: "video", id: "other", metadata: { content: "/api/resources/elsewhere/file?download=1" } },
    ] as CanvasNodeData[];
    const tasks = [
        task("replacement"),
        { ...task("copy"), clientContext: { nodeId: "lost-copy" } },
        task("first"),
        task("prior"),
        task("elsewhere"),
        { ...task("replacement"), id: "duplicate" },
        { ...task("other"), projectId: "other-board" },
        { ...task("failed"), status: "failed" as const },
        { ...task("image"), type: "canvas_image" },
        { ...task("gone"), previewUrl: "" },
    ];
    expect([...unlinkedCanvasVideos("board", nodes, tasks)]).toEqual([
        ["replacement", "replacement"],
        ["copy", "copy"],
    ]);
    const restored = recoveredVideoPayload(asset, "replacement")!;
    expect(restored).toMatchObject({ kind: "video", url: "/api/resources/replacement/file", storageKey: "resource:replacement", assetId: asset.id, width: 1280 });
    expect(unlinkedCanvasVideos("board", [...nodes, { ...nodes[0]!, id: "new", metadata: { storageKey: restored.storageKey } }], tasks).size).toBe(1);
    expect(nodes[0]?.metadata?.taskId).toBe("old");
    expect(recoveredVideoPayload(asset, "other")).toBeUndefined();
    expect(recoveredVideoPayload({ ...asset, status: "archived" }, "replacement")).toBeUndefined();
});

test("找回只读原任务素材，不生成、不改入库状态，账号切换后丢弃迟到响应", async () => {
    let changed = false;
    let calls = 0;
    apiClient.defaults.adapter = async (config) => {
        calls++;
        expect(config.method).toBe("get");
        expect(config.url).toBe("/tasks/replacement/output-asset");
        expect(config.params).toEqual({ resourceId: "replacement" });
        if (changed) setActiveUserScope("new-owner");
        return { config, status: 200, statusText: "OK", headers: {}, data: { code: 0, data: { asset } } };
    };
    setActiveUserScope("first-owner");
    const result = await getGenerationOutputAsset("replacement", "replacement");
    expect(result.id).toBe(asset.id);
    expect(result.metadata?.librarySaved).toBe(false);
    changed = true;
    await expect(getGenerationOutputAsset("replacement", "replacement")).rejects.toThrow();
    expect(calls).toBe(2);
});

test("真实历史面板能翻页、预览和找回未关联的视频，任务中心能继续加载", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/canvas-video-recovery.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("2 pass");
    expect(output).toContain("0 fail");
}, 35000);
