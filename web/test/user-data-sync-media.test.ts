import { describe, expect, test } from "bun:test";

import { ensureRemoteResourceReferences, inlineMediaUploadIdentity, normalizeKnownResourceReferences, restoreRemoteTextNodeContents } from "@/services/user-data-sync-media";

describe("画布资源引用同步", () => {
    test("文本节点保留正文，只同步资源定位键", async () => {
        const node = {
            type: "text",
            metadata: {
                content: "这是上传文件的正文",
                prompt: "这是上传文件的正文",
                storageKey: "resource:text-file",
                mimeType: "text/plain",
            },
        };

        const synced = await ensureRemoteResourceReferences(node);

        expect(synced.metadata.content).toBe(node.metadata.content);
        expect(synced.metadata.prompt).toBe(node.metadata.prompt);
        expect(synced.metadata.storageKey).toBe("resource:text-file");
    });

    test("媒体节点仍将展示字段转换为资源地址", async () => {
        const node = {
            type: "image",
            metadata: {
                content: "blob:image",
                storageKey: "resource:image-file",
            },
        };

        const synced = await ensureRemoteResourceReferences(node);

        expect(synced.metadata.content).toContain("/resources/image-file/file");
    });

    test("加载旧画布时恢复已被保存成资源 URL 的文本正文", async () => {
        const project = {
            nodes: [
                {
                    type: "text",
                    metadata: {
                        content: "/api/resources/text-file/file",
                        prompt: "上传文件的原始正文",
                        storageKey: "resource:text-file",
                    },
                },
            ],
        };

        const restored = await restoreRemoteTextNodeContents(project, async () => null);

        expect(restored.nodes[0].metadata.content).toBe("上传文件的原始正文");
    });

    test("没有可恢复的 prompt 时从资源文件读取正文", async () => {
        const project = {
            nodes: [{ type: "text", metadata: { content: "/api/resources/text-file/file", storageKey: "resource:text-file" } }],
        };

        const restored = await restoreRemoteTextNodeContents(project, async () => "从资源恢复的正文");

        expect(restored.nodes[0].metadata.content).toBe("从资源恢复的正文");
        expect(restored.nodes[0].metadata.prompt).toBe("从资源恢复的正文");
    });

    test("合并投影统一已知资源的显示地址，保留文本正文与未上传的新媒体", () => {
        const source = {
            nodes: [
                { type: "image", metadata: { storageKey: "resource:image", content: "https://cdn.example.com/image.png" } },
                { type: "text", metadata: { storageKey: "resource:text", content: "正文" } },
                { type: "image", metadata: { storageKey: "image:new", content: "blob:new" } },
            ],
        };
        const normalized = normalizeKnownResourceReferences(source);
        expect(normalized.nodes[0].metadata.content).toContain("/resources/image/file");
        expect(normalized.nodes[1].metadata.content).toBe("正文");
        expect(normalized.nodes[2].metadata).toEqual(source.nodes[2].metadata);
        expect(source.nodes[0].metadata.content).toBe("https://cdn.example.com/image.png");
    });

    test("合并投影复用本次已上传的本地键与内联媒体，不上传未知内容", () => {
        const inline = "data:image/png;base64,aW1hZ2U=";
        const source = [{ storageKey: "image:local", content: "blob:local" }, { content: inline }, { content: "data:image/png;base64,bmV3" }];
        const normalized = normalizeKnownResourceReferences(source, new Map([["image:local", "resource:local"], [inline, "resource:inline"]]));
        expect(normalized[0]).toMatchObject({ storageKey: "resource:local", content: "/api/resources/local/file" });
        expect(normalized[1]).toMatchObject({ storageKey: "resource:inline", content: "/api/resources/inline/file" });
        expect(normalized[2]).toEqual(source[2]);
    });

    test("内联媒体复用上传缓存后，合并投影也能识别原始内容", async () => {
        const inline = "data:image/png;base64,aW1hZ2U=";
        const uploaded = new Map([[await inlineMediaUploadIdentity(inline), "resource:cached-image"]]);
        const source = { type: "image", metadata: { content: inline } };
        const prepared = await ensureRemoteResourceReferences(source, uploaded);
        expect(normalizeKnownResourceReferences(source, uploaded)).toEqual(prepared);
        expect(source.metadata.content).toBe(inline);
    });
});
