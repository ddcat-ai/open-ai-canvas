import { describe, expect, test } from "bun:test";

import { resolveMergeVideoBlob } from "../src/lib/canvas/canvas-video-merge-resource";

function videoBlob(value: string) {
    return new Blob([value], { type: "video/mp4" });
}

describe("resolveMergeVideoBlob", () => {
    test("优先读取本地媒体缓存，不访问远程资源", async () => {
        const cached = videoBlob("cached");
        let resourceReads = 0;
        let fetches = 0;

        const result = await resolveMergeVideoBlob({ id: "node-1", storageKey: "video:user:cached", url: "https://cdn.example/video.mp4" }, 0, {
            getMediaBlob: async () => cached,
            getResourceBlob: async () => {
                resourceReads += 1;
                return null;
            },
            fetch: async () => {
                fetches += 1;
                return new Response(videoBlob("remote"));
            },
        });

        expect(await result.text()).toBe("cached");
        expect(resourceReads).toBe(0);
        expect(fetches).toBe(0);
    });

    test("resource storageKey 的本地缓存未命中时，改走资源访问接口拿最新 Blob", async () => {
        const remote = videoBlob("resource-api");
        let resourceKey = "";
        let fetches = 0;

        const result = await resolveMergeVideoBlob({ id: "node-2", storageKey: "resource:res-123", url: "/api/resources/res-123/file" }, 1, {
            getMediaBlob: async () => null,
            getResourceBlob: async (key) => {
                resourceKey = key;
                return remote;
            },
            fetch: async () => {
                fetches += 1;
                return new Response(videoBlob("unexpected"));
            },
        });

        expect(await result.text()).toBe("resource-api");
        expect(resourceKey).toBe("resource:res-123");
        expect(fetches).toBe(0);
    });

    test("旧画布只保存 /api/resources/:id/file 时，先解析成稳定 resource key", async () => {
        const remote = videoBlob("legacy-resource");
        let resourceKey = "";
        let fetches = 0;

        const result = await resolveMergeVideoBlob({ id: "legacy-node", url: "https://canvas.example/api/resources/legacy-456/file?download=1" }, 0, {
            getResourceBlob: async (key) => {
                resourceKey = key;
                return remote;
            },
            fetch: async () => {
                fetches += 1;
                return new Response(videoBlob("unexpected"));
            },
        });

        expect(await result.text()).toBe("legacy-resource");
        expect(resourceKey).toBe("resource:legacy-456");
        expect(fetches).toBe(0);
    });

    test("普通远程 URL 使用 CORS 读取并检查空响应", async () => {
        const remote = videoBlob("direct-url");
        let requestedURL = "";
        let requestedInit: RequestInit | undefined;

        const result = await resolveMergeVideoBlob({ id: "node-3", url: "https://cdn.example/video.mp4" }, 2, {
            fetch: async (url, init) => {
                requestedURL = String(url);
                requestedInit = init;
                return new Response(remote);
            },
        });

        expect(await result.text()).toBe("direct-url");
        expect(requestedURL).toBe("https://cdn.example/video.mp4");
        expect(requestedInit?.mode).toBe("cors");
        expect(requestedInit?.credentials).toBe("omit");
        expect(requestedInit?.signal).toBeDefined();
    });

    test("协议相对的 CDN 地址不携带平台 Cookie", async () => {
        let credentials = "";
        await resolveMergeVideoBlob({ id: "node-protocol-relative", url: "//cdn.example/video.mp4" }, 0, {
            fetch: async (_url, init) => {
                credentials = String(init?.credentials);
                return new Response(videoBlob("protocol-relative"));
            },
        });
        expect(credentials).toBe("omit");
    });

    test("资源访问接口暂时失败时，仍可回退到节点保存的可访问 URL", async () => {
        const remote = videoBlob("url-fallback");
        let fetches = 0;

        const result = await resolveMergeVideoBlob({ id: "node-fallback", storageKey: "resource:res-fallback", url: "https://cdn.example/video.mp4" }, 0, {
            getMediaBlob: async () => null,
            getResourceBlob: async () => {
                throw new Error("资源访问接口暂时不可用");
            },
            fetch: async () => {
                fetches += 1;
                return new Response(remote);
            },
        });

        expect(await result.text()).toBe("url-fallback");
        expect(fetches).toBe(1);
    });

    test("外链禁止 CORS 读取时，交给后端导入后再读取稳定资源", async () => {
        const imported = videoBlob("imported-url");
        let importedURL = "";
        let importedKey = "";

        const result = await resolveMergeVideoBlob({ id: "node-import", url: "https://provider.example/video.mp4?token=expired" }, 0, {
            fetch: async () => {
                throw new TypeError("Failed to fetch");
            },
            importResourceFromUrl: async (url, kind, meta) => {
                importedURL = url;
                expect(kind).toBe("video");
                expect(meta?.idempotencyKey).toContain("canvas-merge-video:node-import:");
                expect(meta?.idempotencyKey).not.toContain("expired");
                return { id: "imported-1" } as never;
            },
            getMediaBlob: async (key) => {
                importedKey = key;
                return imported;
            },
        });

        expect(await result.text()).toBe("imported-url");
        expect(importedURL).toContain("https://provider.example/video.mp4");
        expect(importedKey).toBe("resource:imported-1");
    });

    test("所有读取路径失败时，错误包含视频序号和可操作原因", async () => {
        await expect(
            resolveMergeVideoBlob({ id: "node-failed", storageKey: "resource:missing", url: "https://cdn.example/missing.mp4" }, 1, {
                getMediaBlob: async () => null,
                getResourceBlob: async () => {
                    throw new TypeError("Failed to fetch");
                },
                fetch: async () => {
                    throw new TypeError("Failed to fetch");
                },
            }),
        ).rejects.toThrow("第 2 个视频读取失败：浏览器无法访问资源");
    });
});
