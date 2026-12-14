import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import type { VideoReplicationProject } from "../src/services/api/video-replication";

test("后台跨用户查看视频任务时，框选画面、成片与三类素材均使用管理员预览接口", async () => {
    const globals = globalThis as Record<string, unknown>;
    const previous = globals.__APP_VERSION__;
    globals.__APP_VERSION__ = "test";
    const { TaskDetail } = await import("../src/pages/admin/video-replication-page").finally(() => {
        if (previous === undefined) delete globals.__APP_VERSION__;
        else globals.__APP_VERSION__ = previous;
    });
    const project = {
        id: "test-project",
        parameters: { regions: [{}] },
        analysis: { regionFrameResourceId: "frame" },
        outputs: [{ id: "output", status: "succeeded", resourceId: "result" }],
        assets: ["reference_video", "voice_audio", "product_image"].map((category) => ({ id: category, category, resourceId: category })),
        runs: [],
    } as unknown as VideoReplicationProject;
    const html = renderToStaticMarkup(<TaskDetail project={project} />);
    expect([...html.matchAll(/<(img|video|audio)\b[^>]*\bsrc="([^"]+)"/g)].map((match) => [match[1], new URL(match[2], "https://example.org").pathname])).toEqual([
        ["img", "/api/admin/resources/frame/file"],
        ["video", "/api/admin/resources/result/file"],
        ["video", "/api/admin/resources/reference_video/file"],
        ["audio", "/api/admin/resources/voice_audio/file"],
        ["img", "/api/admin/resources/product_image/file"],
    ]);
    expect(html).not.toContain("download=1");
});
