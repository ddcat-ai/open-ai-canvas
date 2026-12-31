import { describe, expect, test } from "bun:test";

import { buildImageToolbarTools, getNineGridMenuItems } from "@/components/canvas/canvas-image-toolbar-tools";
import { resolveNodeToolbarPlacement, resolveToolbarTools, type ToolContext, type ToolbarHandlers } from "@/lib/canvas/tool-registry";
import { CanvasNodeType, type CanvasNodeData } from "@/types/canvas";

function createNodeContext(node: CanvasNodeData): ToolContext {
    return {
        selectedCount: 0,
        selectedNodeTypes: new Set(),
        selectedVideoCount: 0,
        canvasTool: "move",
        workspaceMode: "professional",
        isProjectLinked: false,
        canUndo: false,
        canRedo: false,
        node,
        nodeMetadata: node.metadata,
        extractingVideoFrames: false,
        extractingAudio: false,
        trimmingVideo: false,
        mergingVideos: false,
        addPanelOpen: false,
        appearancePanelOpen: false,
        settingsPanelOpen: false,
        handlers: {} as ToolbarHandlers,
    };
}

describe("canvas node toolbar model", () => {
    test("图片的版本历史收在更多中，视频保留主工具条入口，两者都打开原节点", () => {
        for (const type of [CanvasNodeType.Image, CanvasNodeType.Video]) {
            const node: CanvasNodeData = {
                id: "versioned",
                type,
                title: "版本",
                position: { x: 0, y: 0 },
                width: 512,
                height: 286,
                metadata: { content: "current", mediaVersions: [{ id: "previous", number: 1, source: "upload", createdAt: "2026-01-01T00:00:00Z", media: { content: "previous" } }] },
            };
            const ctx = createNodeContext(node);
            const received: CanvasNodeData[] = [];
            ctx.handlers.onNodeVersions = (target) => {
                received.push(target);
            };
            const tool = resolveToolbarTools("node-hover", ctx, null).find((item) => item.id === "mediaVersions")!;
            expect(tool).toBeDefined();
            expect(resolveNodeToolbarPlacement(tool, ctx).group).toBe(type === CanvasNodeType.Image ? "more" : "workspace");
            tool.run(ctx);
            expect(received).toEqual([node]);
        }
    });

    test("audio separation is available only with an editable audio handler", () => {
        const node: CanvasNodeData = { id: "audio", type: CanvasNodeType.Audio, title: "音频", position: { x: 0, y: 0 }, width: 320, height: 180, metadata: { storageKey: "resource:audio" } };
        const ctx = createNodeContext(node);
        const tools = () => resolveToolbarTools("node-hover", ctx, null);
        expect(tools().some((tool) => tool.id === "separateAudio")).toBe(false);
        const received: CanvasNodeData[] = [];
        ctx.handlers.onNodeSeparateAudio = (source) => received.push(source);
        const tool = tools().find((tool) => tool.id === "separateAudio")!;
        expect(tool).toBeDefined();
        tool.run(ctx);
        expect(received).toEqual([node]);
        for (const metadata of [
            { ...node.metadata, locked: true },
            { ...node.metadata, status: "loading" as const },
            { ...node.metadata, fileUpload: "uploading" as const },
        ]) {
            expect(tool.disabled?.({ ...ctx, nodeMetadata: metadata })).toBe(true);
        }
        expect(tool.applicable?.({ ...ctx, node: { ...node, type: CanvasNodeType.Video } })).toBe(false);
        expect(tool.applicable?.({ ...ctx, nodeMetadata: {} })).toBe(false);
        expect(tool.applicable?.({ ...ctx, workspaceMode: "simple" })).toBe(true);
    });
    test("relative depth is offered only for available, non-loading videos and runs lazily", () => {
        const node: CanvasNodeData = { id: "video", type: CanvasNodeType.Video, title: "视频", position: { x: 0, y: 0 }, width: 720, height: 405, metadata: { storageKey: "resource:video" } };
        const ctx = createNodeContext(node);
        expect(resolveToolbarTools("node-hover", ctx, null).some((tool) => tool.id === "depthVideo")).toBe(false);
        const received: CanvasNodeData[] = [];
        ctx.handlers.onNodeDepthVideo = (source) => received.push(source);
        const tool = resolveToolbarTools("node-hover", ctx, null).find((tool) => tool.id === "depthVideo")!;
        expect(tool).toBeDefined();
        expect(received).toEqual([]);
        tool.run(ctx);
        expect(received).toEqual([node]);
        for (const unavailable of [
            { ...ctx, nodeMetadata: { status: "loading" as const } },
            { ...ctx, nodeMetadata: {} },
            { ...ctx, workspaceMode: "simple" as const },
        ]) {
            expect(resolveToolbarTools("node-hover", unavailable, null).some((tool) => tool.id === "depthVideo")).toBe(false);
        }
    });

    test("edit copy delegates the selected image once and refuses unavailable sources", () => {
        const node: CanvasNodeData = { id: "image", type: CanvasNodeType.Image, title: "图片", position: { x: 0, y: 0 }, width: 320, height: 180, metadata: { content: "image.png" } };
        const ctx = createNodeContext(node);
        const tool = resolveToolbarTools("node-hover", ctx, null).find((item) => item.id === "createEditCopy")!;
        expect(tool).toBeDefined();
        expect(tool.disabled?.(ctx)).toBe(true);
        const received: CanvasNodeData[] = [];
        ctx.handlers.onNodeCreateEditCopy = (source) => received.push(source);
        expect(received).toEqual([]);
        expect(tool.disabled?.(ctx)).toBe(false);
        tool.run(ctx);
        expect(received).toEqual([node]);
        for (const metadata of [
            { ...node.metadata, locked: true },
            { ...node.metadata, status: "loading" as const },
        ]) {
            const withExistingMedia = createNodeContext({ ...node, metadata });
            withExistingMedia.handlers = ctx.handlers;
            expect(tool.disabled?.(withExistingMedia)).toBe(false);
        }
        const uploading = createNodeContext({ ...node, metadata: { ...node.metadata, fileUpload: "uploading" } });
        uploading.handlers = ctx.handlers;
        expect(tool.disabled?.(uploading)).toBe(true);
        const empty = createNodeContext({ ...node, metadata: {} });
        expect(resolveToolbarTools("node-hover", empty, null).some((item) => item.id === "createEditCopy")).toBe(false);
        const video = createNodeContext({ ...node, type: CanvasNodeType.Video });
        expect(resolveToolbarTools("node-hover", video, null).some((item) => item.id === "createEditCopy")).toBe(false);
    });

    test("preserves empty, simple and busy video states", () => {
        const ctx = createNodeContext({ id: "video", type: CanvasNodeType.Video, title: "视频", position: { x: 0, y: 0 }, width: 320, height: 180, metadata: {} });
        const emptyTools = resolveToolbarTools("node-hover", ctx, null);
        expect(emptyTools.some((tool) => tool.id === "extractAudio")).toBe(false);
        expect(
            resolveNodeToolbarPlacement(
                emptyTools.find((tool) => tool.id === "uploadVideo")!,
                ctx,
            ).group,
        ).toBe("primary");
        ctx.nodeMetadata = { content: "video.mp4" };
        ctx.extractingAudio = true;
        const audio = resolveToolbarTools("node-hover", ctx, null).find((tool) => tool.id === "extractAudio")!;
        expect(audio.disabled?.(ctx)).toBe(true);
        ctx.workspaceMode = "simple";
        expect(resolveToolbarTools("node-hover", ctx, null).some((tool) => tool.id === "extractAudio")).toBe(false);
    });

    test("image menu actions remain lazy and keep the original node", () => {
        const node: CanvasNodeData = { id: "image", type: CanvasNodeType.Image, title: "图片", position: { x: 0, y: 0 }, width: 320, height: 180, metadata: { content: "image.png", freeResize: true } };
        const received: CanvasNodeData[] = [];
        const tools = buildImageToolbarTools(node, { onCrop: (target: CanvasNodeData) => received.push(target) } as never);
        expect(received).toEqual([]);
        tools.find((tool) => tool.id === "crop")!.onClick();
        expect(received).toEqual([node]);
        expect(tools.find((tool) => tool.id === "resize")?.active).toBe(false);
    });

    test("keeps video primary actions compact and moves secondary processing into a menu", () => {
        const ctx = createNodeContext({ id: "video", type: CanvasNodeType.Video, title: "视频", position: { x: 0, y: 0 }, width: 320, height: 180, metadata: { content: "video.mp4" } });
        const received: CanvasNodeData[] = [];
        ctx.handlers.onNodeRemakeVideo = (node) => received.push(node);
        const tools = resolveToolbarTools("node-hover", ctx, null);
        const groups = new Map(tools.map((tool) => [tool.id, resolveNodeToolbarPlacement(tool, ctx).group]));

        const primary = tools.filter((tool) => groups.get(tool.id) === "primary").sort((left, right) => resolveNodeToolbarPlacement(left, ctx).order - resolveNodeToolbarPlacement(right, ctx).order);
        expect(primary.map((tool) => tool.id)).toEqual(["remakeVideo", "trimRegenerate"]);
        expect(primary[0].displayLabel).toBe("视频复刻");
        expect(received).toEqual([]);
        primary[0].run(ctx);
        expect(received).toEqual([ctx.node!]);
        expect([...groups].filter(([, group]) => group === "process").map(([id]) => id)).toEqual(["extractFrames", "extractAudio"]);
        expect(groups.get("download")).toBe("utility");
        expect(groups.has("timeline")).toBe(false);
        expect(groups.has("subtitles")).toBe(false);
        expect(groups.get("uploadVideo")).toBe("more");
        expect(groups.get("delete")).toBe("more");
        expect(groups.get("node-lock")).toBe("more");
    });

    test("remake requires writable canvas and actual video media, not a preview or pending upload", () => {
        const ctx = createNodeContext({ id: "upload", type: CanvasNodeType.Video, title: "上传视频", position: { x: 0, y: 0 }, width: 320, height: 180, metadata: { storageKey: "resource:original" } });
        const hasRemake = (context: ToolContext) => resolveToolbarTools("node-hover", context, null).some((tool) => tool.id === "remakeVideo");
        expect(hasRemake(ctx)).toBe(false);
        ctx.handlers.onNodeRemakeVideo = () => {};
        expect(hasRemake(ctx)).toBe(true);
        expect(hasRemake({ ...ctx, workspaceMode: "simple" })).toBe(false);
        for (const nodeMetadata of [{}, { previewContent: "poster.jpg" }, { storageKey: "resource:old", fileUpload: "uploading" }, { content: "old.mp4", status: "loading" }] as const) {
            expect(hasRemake({ ...ctx, node: { ...ctx.node!, metadata: nodeMetadata }, nodeMetadata })).toBe(false);
        }
    });

    test("uses the redesigned video terminology from the registry", () => {
        const ctx = createNodeContext({ id: "video", type: CanvasNodeType.Video, title: "视频", position: { x: 0, y: 0 }, width: 320, height: 180, metadata: { content: "video.mp4" } });
        const tools = new Map(resolveToolbarTools("node-hover", ctx, null).map((tool) => [tool.id, tool]));
        const displayLabel = (id: string) => {
            const value = tools.get(id)?.displayLabel;
            return typeof value === "function" ? value(ctx) : value;
        };

        expect(displayLabel("subtitles")).toBeUndefined();
        expect(displayLabel("timeline")).toBeUndefined();
        expect(displayLabel("extractFrames")).toBe("提取画面");
        expect(displayLabel("extractAudio")).toBe("提取音频");
    });

    test("preserves delivery of existing subtitles without an editing entry", () => {
        const node: CanvasNodeData = { id: "video", type: CanvasNodeType.Video, title: "视频", position: { x: 0, y: 0 }, width: 320, height: 180, metadata: { subtitleEntries: [{ index: 1, startMs: 0, endMs: 1200, text: "保留字幕" }] } };
        const ctx = createNodeContext(node);
        const received: CanvasNodeData[] = [];
        ctx.handlers.onNodeDownloadSubtitles = (target) => {
            received.push(target);
        };
        const tool = resolveToolbarTools("node-hover", ctx, null).find((item) => item.id === "downloadSubtitles")!;
        expect(tool).toBeDefined();
        expect(resolveNodeToolbarPlacement(tool, ctx).group).toBe("more");
        tool.run(ctx);
        expect(received).toEqual([node]);
        ctx.nodeMetadata = { subtitleEntries: [] };
        expect(resolveToolbarTools("node-hover", ctx, null).some((item) => item.id === "downloadSubtitles")).toBe(false);
    });

    test("image-only tools carry presentation metadata instead of relying on component ID lists", () => {
        const node: CanvasNodeData = { id: "image", type: CanvasNodeType.Image, title: "图片", position: { x: 0, y: 0 }, width: 320, height: 180, metadata: { content: "image.png" } };
        const tools = buildImageToolbarTools(node, {} as never);

        expect(tools.find((tool) => tool.id === "angle")?.group).toBe("camera");
        expect(tools.find((tool) => tool.id === "regionEdit")?.group).toBe("primary");
        expect(tools.some((tool) => tool.id === "superResolve")).toBe(false);
        expect(tools.find((tool) => tool.id === "emotion")?.group).toBe("adjust");
        const presets = getNineGridMenuItems();
        expect(presets.find((tool) => tool.id === "cinematic_light_correction")?.section).toBe("机位与光影");
        expect(presets.find((tool) => tool.id === "image_projection_after_3s")?.section).toBe("画面推演");
        expect(presets.filter((tool) => tool.section === "设定图").map((tool) => tool.id)).toEqual(["character_four_view", "character_three_view_generation", "character_face_three_view", "product_three_view"]);
        expect(tools.find((tool) => tool.id === "upscale")?.description).toContain("不是 AI 超分");
        expect(tools.find((tool) => tool.id === "crop")?.section).toBe("构图与尺寸");
        expect(tools.find((tool) => tool.id === "resize")?.active).toBe(true);
        expect(tools.find((tool) => tool.id === "copyPrompt")?.group).toBe("more");
        expect(tools.find((tool) => tool.id === "previs")?.group).toBe("camera");
        expect(tools.find((tool) => tool.id === "previs")?.description).toContain("Agent");
    });
});
