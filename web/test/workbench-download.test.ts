import { afterEach, beforeEach, describe, expect, mock, spyOn, test } from "bun:test";
import { readFileSync } from "node:fs";

import { taskPreview, workbenchTaskDownload } from "@/pages/workbench/image-workbench-page";
import { http } from "@/services/api/request";
import type { GenerationTask } from "@/services/api/task-center";
import { downloadBrowserMedia } from "@/services/browser-download";

function task(result?: unknown, overrides: Partial<GenerationTask> = {}): GenerationTask {
    return {
        id: "task-1",
        type: "canvas_image",
        status: "succeeded",
        prompt: "",
        attempts: 1,
        createdAt: "2026-10-19T00:00:00Z",
        updatedAt: "2026-10-19T00:00:00Z",
        ...(result === undefined ? {} : { resultJson: JSON.stringify(result) }),
        ...overrides,
    };
}

describe("workbench task download", () => {
    test("downloads the first original image instead of its preview", () => {
        const download = workbenchTaskDownload(task({
            images: [
                { storageKey: "resource:image-1", dataUrl: "/api/resources/image-1/file", mimeType: "image/jpeg; charset=binary" },
                { storageKey: "resource:image-2", dataUrl: "/api/resources/image-2/file", mimeType: "image/png" },
            ],
        }, { previewUrl: "https://cdn.example/thumbnail.webp" }), "image");
        expect(download).toEqual({
            storageKey: "resource:image-1",
            url: "/api/resources/image-1/file",
            fileName: "生成图片_task-1.jpg",
            variant: "original",
        });
    });

    test("accepts a resource key even when the result has no display URL", () => {
        expect(workbenchTaskDownload(task({ images: [{ storageKey: "resource:image-1", mimeType: "image/webp" }] }), "image"))
            .toMatchObject({ storageKey: "resource:image-1", fileName: "生成图片_task-1.webp" });
    });

    test("downloads the video original rather than its poster or playback preview", () => {
        expect(workbenchTaskDownload(task({
            video: { storageKey: "resource:video-1", dataUrl: "/api/resources/video-1/file", mimeType: "video/quicktime" },
        }, { previewKind: "video", previewUrl: "https://cdn.example/playback.mp4", previewPosterUrl: "https://cdn.example/poster.jpg" }), "video"))
            .toMatchObject({ storageKey: "resource:video-1", url: "/api/resources/video-1/file", fileName: "生成视频_task-1.mov", variant: "original" });
    });

    test("uses the workbench kind for a video without preview metadata", () => {
        const detail = task({ video: { dataUrl: "https://cdn.example/original.webm" } });
        expect(workbenchTaskDownload(detail, "video")?.fileName).toBe("生成视频_task-1.webm");
        expect(taskPreview(detail, "video")).toBe("https://cdn.example/original.webm");
        expect(taskPreview(task({ images: [{ dataUrl: "https://cdn.example/original.png" }] }), "image")).toBe("https://cdn.example/original.png");
    });

    test("uses MIME, then data URL or original URL, for the file extension", () => {
        expect(workbenchTaskDownload(task({ images: [{ dataUrl: "https://cdn.example/image.png", mimeType: "IMAGE/WEBP" }] }), "image")?.fileName).toEndWith(".webp");
        expect(workbenchTaskDownload(task({ images: [{ dataUrl: "data:image/avif;base64,AAAA" }] }), "image")?.fileName).toEndWith(".avif");
        expect(workbenchTaskDownload(task({ images: [{ url: "https://cdn.example/image.JPEG?token=private#image" }] }), "image")?.fileName).toEndWith(".jpg");
        expect(workbenchTaskDownload(task({ images: [{ storageKey: "resource:image-1" }] }), "image")?.fileName).toEndWith(".png");
    });

    test("never includes prompt text, URL credentials or unsafe path characters in the filename", () => {
        const download = workbenchTaskDownload(task({ images: [{ url: "https://cdn.example/original.png?token=private" }] }, { id: "../task:1", prompt: "private prompt" }), "image");
        expect(download?.fileName).toBe("生成图片____task_1.png");
        expect(download?.fileName).not.toContain("private");
    });

    test("does not download a task summary, unfinished task or malformed result", () => {
        expect(workbenchTaskDownload(task(undefined, { previewUrl: "https://cdn.example/thumbnail.png" }), "image")).toBeNull();
        for (const status of ["queued", "running", "failed", "cancelled"] as const) {
            expect(workbenchTaskDownload(task({ images: [{ storageKey: "resource:image-1" }] }, { status }), "image")).toBeNull();
        }
        for (const result of [null, [], {}, { images: [] }, { images: [null] }, { images: ["https://cdn.example/image.png"] }, { images: [{ dataUrl: " " }] }, { images: [{ storageKey: "resource:" }] }, { images: [{ storageKey: "not-a-resource" }] }]) {
            expect(workbenchTaskDownload(task(result), "image")).toBeNull();
        }
        expect(workbenchTaskDownload(task(undefined, { resultJson: "broken JSON" }), "image")).toBeNull();
    });

    test("all result detail entry points load full task details and guard the download action", () => {
        const source = readFileSync(new URL("../src/pages/workbench/image-workbench-page.tsx", import.meta.url), "utf8");
        expect(source.match(/onClick=\{\(\) => void openDetail\(resultTask\)\}/g)).toHaveLength(2);
        expect(source).not.toContain("setDetailTask(resultTask)");
        expect(source).toContain('disabled={detailLoading || !workbenchTaskDownload(detailTask, kind)}');
        expect(source).toContain("await downloadBrowserMedia(download)");
        expect(source).toContain("if (!download || downloadInFlightRef.current) return;");
        expect(source).toContain("message.error(error instanceof Error ? error.message : \"下载失败，请重试\")");
        expect(source).toContain("downloadInFlightRef.current = false;");
        expect(source).toContain("setDownloadBusy(false);");
    });
});

describe("workbench original download contract", () => {
    const documentDescriptor = Object.getOwnPropertyDescriptor(globalThis, "document");
    let post: ReturnType<typeof spyOn>;
    let anchor: { href: string; download: string; rel: string; style: { display: string }; click: ReturnType<typeof mock>; remove: ReturnType<typeof mock> };
    let appendChild: ReturnType<typeof mock>;
    let createElement: ReturnType<typeof mock>;

    const accessResponse = (id: string) => ({
        items: [{
            resourceId: id,
            access: {
                resourceId: id,
                requestedVariant: "original",
                actualVariant: "original",
                url: `/api/resources/${id}/file?download=1`,
                delivery: "platform-local",
                issuedAt: new Date().toISOString(),
                refreshAt: new Date(Date.now() + 60_000).toISOString(),
                revision: "test",
            },
        }],
    });

    beforeEach(() => {
        anchor = { href: "", download: "", rel: "", style: { display: "" }, click: mock(() => {}), remove: mock(() => {}) };
        appendChild = mock(() => {});
        createElement = mock(() => anchor);
        Object.defineProperty(globalThis, "document", { configurable: true, value: { createElement, body: { appendChild } } });
        post = spyOn(http, "post");
    });

    afterEach(() => {
        post.mockRestore();
        if (documentDescriptor) Object.defineProperty(globalThis, "document", documentDescriptor);
        else Reflect.deleteProperty(globalThis, "document");
    });

    for (const kind of ["image", "video"] as const) {
        test(`${kind} requests original download access and hands the signed URL to the browser`, async () => {
            const id = `workbench-download-contract-${kind}`;
            const media = { storageKey: `resource:${id}`, dataUrl: "/thumbnail", mimeType: kind === "image" ? "image/jpeg" : "video/mp4" };
            const download = workbenchTaskDownload(task(kind === "image" ? { images: [media] } : { video: media }), kind);
            if (!download) throw new Error("Expected a downloadable task");
            post.mockResolvedValue(accessResponse(id));
            await downloadBrowserMedia(download);
            expect(post).toHaveBeenCalledWith("/resources/access", [{ resourceId: id, purpose: "download", variant: "original", downloadName: download.fileName }], { timeout: 15_000 });
            expect(createElement).toHaveBeenCalledWith("a");
            expect(appendChild).toHaveBeenCalledWith(anchor);
            expect(anchor.href).toBe(`/api/resources/${id}/file?download=1`);
            expect(anchor.download).toBe(download.fileName);
            expect(anchor.rel).toBe("noopener noreferrer");
            expect(anchor.style.display).toBe("none");
            expect(anchor.click).toHaveBeenCalledTimes(1);
            expect(anchor.remove).toHaveBeenCalledTimes(1);
        });
    }

    test("failed access does not navigate and can request a fresh URL on retry", async () => {
        const id = "workbench-download-contract-retry";
        const download = { storageKey: `resource:${id}`, fileName: "result.png" };
        post.mockResolvedValueOnce({ items: [{ resourceId: id, error: { msg: "下载授权失败" } }] });
        await expect(downloadBrowserMedia(download)).rejects.toThrow("下载授权失败");
        expect(createElement).not.toHaveBeenCalled();
        post.mockResolvedValueOnce(accessResponse(id));
        await downloadBrowserMedia(download);
        expect(post).toHaveBeenCalledTimes(2);
        expect(anchor.click).toHaveBeenCalledTimes(1);
    });

    test("missing media cannot create a download link", async () => {
        await expect(downloadBrowserMedia({ fileName: "missing.png" })).rejects.toThrow("媒体资源不存在");
        expect(post).not.toHaveBeenCalled();
        expect(createElement).not.toHaveBeenCalled();
    });
});
