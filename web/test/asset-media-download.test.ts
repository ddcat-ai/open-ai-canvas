import { describe, expect, it } from "bun:test";

import { buildAssetDownloadFileName, deduplicateDownloadFileNames, formatAssetBatchDownloadNotice, resolveAssetMediaDownload } from "@/lib/asset-media-download";
import { downloadBrowserMediaBatch } from "@/services/browser-download";
import type { Asset } from "@/stores/use-asset-store";

describe("asset-media-download", () => {
    it("skips pure inline text assets without media sources", () => {
        const textAsset: Asset = {
            id: "txt-1",
            kind: "text",
            title: "分镜笔记",
            coverUrl: "",
            tags: [],
            createdAt: "2026-12-30T00:00:00Z",
            updatedAt: "2026-12-30T00:00:00Z",
            data: { content: "纯文本内容" },
        };
        expect(resolveAssetMediaDownload({ title: textAsset.title, asset: textAsset })).toBeNull();
    });

    it("resolves image, video, model, entity cover and external plugin items with safe filenames", () => {
        const videoAsset: Asset = {
            id: "vid-1",
            kind: "video",
            title: "第1集/片头:主镜",
            coverUrl: "",
            tags: [],
            createdAt: "2026-12-30T00:00:00Z",
            updatedAt: "2026-12-30T00:00:00Z",
            data: { url: "", storageKey: "resource:res-video-1", width: 1920, height: 1080, bytes: 100, mimeType: "video/mp4" },
        };
        expect(resolveAssetMediaDownload({ title: videoAsset.title, asset: videoAsset })).toEqual({
            storageKey: "resource:res-video-1",
            fileName: "第1集_片头_主镜.mp4",
        });

        const entityAsset: Asset = {
            id: "char-1",
            kind: "entity",
            title: "CON",
            coverUrl: "",
            tags: [],
            createdAt: "2026-12-30T00:00:00Z",
            updatedAt: "2026-12-30T00:00:00Z",
            data: { definition: {}, coverStorageKey: "resource:res-cover-1" },
        };
        expect(resolveAssetMediaDownload({ title: entityAsset.title, asset: entityAsset })).toEqual({
            storageKey: "resource:res-cover-1",
            fileName: "_CON.png",
        });

        expect(
            buildAssetDownloadFileName({
                title: "配音片段",
                kind: "audio",
                mimeType: "audio/mpeg",
            }),
        ).toBe("配音片段.mp3");
    });

    it("deduplicates colliding file names case-insensitively", () => {
        const result = deduplicateDownloadFileNames([
            { fileName: "Hero.png", storageKey: "resource:1" },
            { fileName: "hero.png", storageKey: "resource:2" },
            { fileName: "hero.png", storageKey: "resource:3" },
        ]);
        expect(result.map((item) => item.fileName)).toEqual(["Hero.png", "hero (2).png", "hero (3).png"]);
    });

    it("formats batch notices for success, partial failure, and total failure", () => {
        expect(formatAssetBatchDownloadNotice({ started: 3, failures: [], skipped: 1 })).toEqual({
            level: "success",
            text: "已请求浏览器下载 3 个文件，跳过 1 个不支持下载的素材",
        });
        expect(formatAssetBatchDownloadNotice({ started: 2, failures: ["权限不足"], skipped: 0 })).toEqual({
            level: "warning",
            text: "已请求下载 2 个文件，1 个失败：权限不足",
        });
        expect(formatAssetBatchDownloadNotice({ started: 0, failures: ["网络错误"], skipped: 0 })).toEqual({
            level: "error",
            text: "下载失败：网络错误",
        });
    });

    it("reports partial failures while completing remaining items in a batch", async () => {
        const triggered: Array<{ href: string; fileName: string }> = [];
        const result = await downloadBrowserMediaBatch(
            [
                { fileName: "a.png", storageKey: "resource:a" },
                { fileName: "b.png", storageKey: "resource:b" },
                { fileName: "c.png", storageKey: "resource:c" },
            ],
            () => true,
            0,
            {
                resolveHref: async (item) => {
                    if (item.fileName === "b.png") throw new Error("授权过期");
                    return `https://cdn.example/${item.fileName}`;
                },
                triggerDownload: (href, fileName) => {
                    triggered.push({ href, fileName });
                },
            },
        );
        expect(triggered).toEqual([
            { href: "https://cdn.example/a.png", fileName: "a.png" },
            { href: "https://cdn.example/c.png", fileName: "c.png" },
        ]);
        expect(result).toEqual({ started: 2, failures: ["授权过期"], cancelled: false });
    });

    it("cancels immediately when scope changes mid-batch", async () => {
        const triggered: Array<{ href: string; fileName: string }> = [];
        let active = true;
        const result = await downloadBrowserMediaBatch(
            [
                { fileName: "a.png", storageKey: "resource:a" },
                { fileName: "b.png", storageKey: "resource:b" },
            ],
            () => active,
            0,
            {
                resolveHref: async (item) => `https://cdn.example/${item.fileName}`,
                triggerDownload: (href, fileName) => {
                    triggered.push({ href, fileName });
                    if (fileName === "a.png") active = false;
                },
            },
        );
        expect(triggered).toEqual([{ href: "https://cdn.example/a.png", fileName: "a.png" }]);
        expect(result).toEqual({ started: 1, failures: [], cancelled: true });
    });
});
