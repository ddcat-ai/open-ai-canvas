import { afterEach, describe, expect, test } from "bun:test";

import { imageToDataUrl, uploadImage } from "../src/services/image-storage";

const originalFetch = globalThis.fetch;
const originalFileReader = globalThis.FileReader;

afterEach(() => {
    globalThis.fetch = originalFetch;
    globalThis.FileReader = originalFileReader;
});

describe("image storage fetch contract", () => {
    test("HTTP 错误不会被当成图片继续编码", async () => {
        globalThis.fetch = (async () => new Response("not found", { status: 404 })) as typeof fetch;

        await expect(imageToDataUrl({ url: "https://cdn.example.test/missing.png" })).rejects.toThrow("HTTP 404");
    });

    test("HTTP 200 的 HTML 登录页不会按文件名伪装成图片", async () => {
        globalThis.fetch = (async () => new Response("<!doctype html><html>login</html>", { status: 200, headers: { "content-type": "text/html" } })) as typeof fetch;

        await expect(imageToDataUrl({ url: "https://cdn.example.test/image.png" })).rejects.toThrow("网页或 JSON");
    });

    test("错误 JSON 即使被标成图片也不会进入上传", async () => {
        globalThis.fetch = (async () => new Response('{"code":401,"msg":"登录已过期"}', { status: 200, headers: { "content-type": "image/png" } })) as typeof fetch;

        await expect(imageToDataUrl({ url: "https://cdn.example.test/image.png" })).rejects.toThrow("网页或 JSON");
    });

    test("对象存储 XML 权限错误即使标成图片也不会进入上传", async () => {
        globalThis.fetch = (async () => new Response('<?xml version="1.0"?><Error><Code>AccessDenied</Code></Error>', { status: 200, headers: { "content-type": "image/png" } })) as typeof fetch;

        await expect(imageToDataUrl({ url: "https://cdn.example.test/image.png" })).rejects.toThrow("XML 错误");
    });

    test("空图片响应不会进入本机上传路径", async () => {
        globalThis.fetch = (async () => new Response(new Blob([], { type: "image/png" }), { status: 200 })) as typeof fetch;

        await expect(uploadImage("data:image/png;base64,")).rejects.toThrow("图片响应为空");
    });

    test("空 data URL 不会绕过图片响应校验", async () => {
        await expect(imageToDataUrl({ dataUrl: "data:image/png;base64," })).rejects.toThrow("图片响应为空");
    });

    test("有效图片仍可读取为 data URL", async () => {
        const bytes = Uint8Array.from(atob("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="), (value) => value.charCodeAt(0));
        const blob = new Blob([bytes], { type: "image/png" });
        globalThis.fetch = (async () => new Response(blob, { status: 200 })) as typeof fetch;
        globalThis.FileReader = class {
            result: string | null = null;
            onload: ((event: ProgressEvent<FileReader>) => void) | null = null;
            onerror: ((event: ProgressEvent<FileReader>) => void) | null = null;
            readAsDataURL(value: Blob) {
                this.result = `data:${value.type};base64,AA==`;
                this.onload?.({} as ProgressEvent<FileReader>);
            }
        } as unknown as typeof FileReader;

        await expect(imageToDataUrl({ url: "https://cdn.example.test/image.png" })).resolves.toMatch(/^data:image\/png;base64,/);
    });
});
