import { describe, expect, spyOn, test } from "bun:test";

import * as resources from "@/services/api/resources";
import * as files from "@/services/file-storage";
import { generationArtifactStorageKey } from "@/services/generation-artifact-sink";
import { collectLocalMediaKeys, ensureRemoteResourceReferences, MissingLocalMediaError, restoreRemoteTextNodeContents } from "@/services/user-data-sync-media";

describe("画布资源引用同步", () => {
    test("没有资源 ID 的生成视频上传一次，素材、节点和历史版本不写入本机临时地址", async () => {
        const storageKey = generationArtifactStorageKey("materialize:clip:0", "video", "alice");
        const blob = new Blob(["clip"], { type: "video/mp4" });
        const read = spyOn(files, "getMediaBlob").mockResolvedValue(blob);
        const upload = spyOn(resources, "uploadResourceFile").mockResolvedValue({ id: "saved-clip" } as resources.RemoteResource);
        try {
            const metadata = { storageKey, content: "blob:local-video" };
            const source = { data: { storageKey, url: metadata.content }, metadata, mediaVersions: [{ media: metadata }] };
            expect(collectLocalMediaKeys(source)).toEqual([storageKey]);
            const saved = await ensureRemoteResourceReferences(source);
            expect(read).toHaveBeenCalledWith(storageKey);
            expect(upload).toHaveBeenCalledTimes(1);
            expect(upload).toHaveBeenCalledWith(blob, "video", expect.objectContaining({ idempotencyKey: storageKey }));
            expect(saved.data).toEqual({ storageKey: "resource:saved-clip", url: "/api/resources/saved-clip/file" });
            expect(saved.metadata).toEqual({ storageKey: "resource:saved-clip", content: "/api/resources/saved-clip/file" });
            expect(saved.mediaVersions[0]?.media).toEqual(saved.metadata);
            expect(metadata.storageKey).toBe(storageKey);
        } finally {
            read.mockRestore();
            upload.mockRestore();
        }
    });

    test("生成缓存里只有旧错误页时，不能当视频上传或确认已保存", async () => {
        const storageKey = generationArtifactStorageKey("materialize:bad:0", "video", "alice");
        const read = spyOn(files, "getMediaBlob").mockResolvedValue(new Blob(["<html>"], { type: "text/html" }));
        const upload = spyOn(resources, "uploadResourceFile").mockRejectedValue(new Error("不能上传网页"));
        try {
            await expect(ensureRemoteResourceReferences({ storageKey, content: "blob:invalid" })).rejects.toBeInstanceOf(MissingLocalMediaError);
            expect(upload).not.toHaveBeenCalled();
        } finally {
            read.mockRestore();
            upload.mockRestore();
        }
    });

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
});
