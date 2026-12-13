import { describe, expect, spyOn, test } from "bun:test";

import { getActiveUserScope } from "@/lib/user-scope";
import * as resources from "@/services/api/resources";
import * as files from "@/services/file-storage";
import * as images from "@/services/image-storage";
import { generationArtifactStorageKey } from "@/services/generation-artifact-sink";
import { collectLocalMediaKeys, ensureRemoteResourceReferences, restoreRemoteTextNodeContents } from "@/services/user-data-sync-media";

describe("画布资源引用同步", () => {
    for (const type of ["image", "video"] as const) {
        test(`生成 ${type} 的素材、节点和历史版本共用一次上传及同一资源`, async () => {
            const storageKey = generationArtifactStorageKey("materialize:output:0", type, getActiveUserScope());
            const blob = new Blob(["media"], { type: type === "video" ? "video/mp4" : "image/png" });
            const read = type === "video" ? spyOn(files, "getMediaBlob").mockResolvedValue(blob) : spyOn(images, "getImageBlob").mockResolvedValue(blob);
            const upload = spyOn(resources, "uploadResourceFile").mockResolvedValue({ id: "saved" } as resources.RemoteResource);
            try {
                const metadata = { storageKey, content: "blob:preview" };
                const source = { data: { storageKey, url: metadata.content }, metadata, mediaVersions: [{ media: metadata }] };
                expect(collectLocalMediaKeys(source)).toEqual([storageKey]);
                const saved = await ensureRemoteResourceReferences(source);
                expect(read).toHaveBeenCalledWith(storageKey);
                expect(upload).toHaveBeenCalledTimes(1);
                expect(upload).toHaveBeenCalledWith(blob, type, expect.objectContaining({ idempotencyKey: storageKey }));
                expect(saved.data).toEqual({ storageKey: "resource:saved", url: "/api/resources/saved/file" });
                expect(saved.metadata).toEqual({ storageKey: "resource:saved", content: "/api/resources/saved/file" });
                expect(saved.mediaVersions[0]?.media).toEqual(saved.metadata);
                expect(metadata.storageKey).toBe(storageKey);
            } finally {
                read.mockRestore();
                upload.mockRestore();
            }
        });
    }

    test("不读取其他空间的生成缓存，也不上传缓存中的错误页", async () => {
        const read = spyOn(files, "getMediaBlob").mockResolvedValue(new Blob(["<html>"], { type: "text/html" }));
        const upload = spyOn(resources, "uploadResourceFile").mockRejectedValue(new Error("不能上传网页"));
        try {
            const key = (scope: string) => generationArtifactStorageKey("materialize:clip:0", "video", scope);
            await expect(ensureRemoteResourceReferences({ storageKey: key(`${getActiveUserScope()}:team:other`) })).rejects.toThrow("不属于当前工作区");
            expect(read).not.toHaveBeenCalled();
            await expect(ensureRemoteResourceReferences({ storageKey: key(getActiveUserScope()) })).rejects.toThrow("缓存无效");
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
