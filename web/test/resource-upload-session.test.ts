import { afterAll, beforeEach, expect, test } from "bun:test";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve, sep } from "node:path";

const dir = mkdtempSync(join(tmpdir(), "resource-upload-session-"));
const dependencies = join(dir, "dependencies.ts");
writeFileSync(
    dependencies,
    `
export const fixture = { scope: "previous-user", requests: [], hook: undefined };
export const getActiveUserScope = () => fixture.scope;
export const localForageStorageForScope = () => ({ getItem: async () => null, setItem: async () => {} });
export const apiBaseURL = "/api";
export const workspaceApiPath = (path) => path;
export const workspacePath = (path) => path;
export class ApiError extends Error {}
async function request(method, path, body, config) {
    fixture.requests.push({ method, path, scope: fixture.scope });
    await fixture.hook?.(method, path);
    config?.onUploadProgress?.({ loaded: 1, total: 1 });
    if (method === "get") return { resource: { id: path.split("/").at(-1), userId: fixture.scope } };
    if (path === "/resources/uploads") return { uploadId: "previous-session", chunkCount: 2, chunkSize: 32 * 1024 * 1024 };
    if (path.includes("/chunks/")) return { index: Number(path.split("/").at(-1)) };
    return { resource: { id: "previous-resource", userId: "previous-user" } };
}
export const http = {
    get: (path, config) => request("get", path, undefined, config),
    post: (path, body, config) => request("post", path, body, config),
    put: (path, body, config) => request("put", path, body, config),
};
`,
);
const source = readFileSync(new URL("../src/services/api/resources.ts", import.meta.url), "utf8");
writeFileSync(join(dir, "resources.ts"), source.replace(/"@\/[^"]+"/g, JSON.stringify(dependencies)));
const { fixture } = await import(dependencies);
const resources: typeof import("@/services/api/resources") = await import(join(dir, "resources.ts"));
const largeFile = new Blob([new Uint8Array(51 * 1024 * 1024)], { type: "video/mp4" });

function deferred() {
    let resolve!: () => void;
    const promise = new Promise<void>((done) => {
        resolve = done;
    });
    return { promise, resolve };
}

beforeEach(() => {
    resources.clearResourceAccessCache();
    fixture.scope = "previous-user";
    fixture.requests = [];
    fixture.hook = undefined;
});

afterAll(() => {
    if (!resolve(dir).startsWith(resolve(tmpdir()) + sep)) throw new Error("unexpected fixture directory");
    rmSync(dir, { recursive: true, force: true });
});

test.each(["invalidate", "abort", "expected-user"])("上传会话隔离：%s 返回原生取消错误且不缓存响应", async (reason) => {
    const controller = new AbortController();
    fixture.hook = async () => {
        if (reason === "invalidate") resources.clearResourceAccessCache();
        if (reason === "abort") controller.abort();
    };
    const error = await resources
        .uploadResourceFile(new Blob(["private"]), "file", {
            signal: controller.signal,
            expectedUserId: reason === "expected-user" ? "another-user" : "previous-user",
        })
        .catch((error: unknown) => error);
    expect(error).toBeInstanceOf(DOMException);
    expect(error).toMatchObject({ name: "AbortError" });
    if (reason === "expected-user") expect(fixture.requests).toHaveLength(0);
    fixture.hook = undefined;
    await resources.getResource("previous-resource");
    expect(fixture.requests.at(-1)).toEqual({ method: "get", path: "/resources/previous-resource", scope: "previous-user" });
});

test.each(["multipart", "session", "chunk", "chunk-error", "complete"])("上传会话隔离：%s 等待期间切换账号，不继续分片或向新账号缓存旧资源", async (stage) => {
    const entered = deferred(),
        release = deferred();
    fixture.hook = async (_method: string, path: string) => {
        const shouldWait = stage === "multipart" ? path === "/resources" : stage === "session" ? path === "/resources/uploads" : stage === "complete" ? path.endsWith("/complete") : path.endsWith("/chunks/0");
        if (!shouldWait) return;
        entered.resolve();
        await release.promise;
        if (stage === "chunk-error") throw new Error("Interrupted upload");
    };
    const progress: number[][] = [];
    const upload = resources.uploadResourceFile(stage === "multipart" ? new Blob(["private"]) : largeFile, "video", undefined, (loaded, total) => progress.push([loaded, total])).catch((error: unknown) => error);
    await entered.promise;
    fixture.scope = "next-user";
    const progressAtSwitch = progress.slice();
    release.resolve();

    expect(await upload).toMatchObject({ name: "AbortError" });
    expect(fixture.requests.every((request: { scope: string }) => request.scope === "previous-user")).toBe(true);
    expect(progress).toEqual(progressAtSwitch);
    const nextResource = await resources.getResource("previous-resource");
    expect(nextResource.userId).toBe("next-user");
    expect(fixture.requests.at(-1)).toEqual({ method: "get", path: "/resources/previous-resource", scope: "next-user" });
    const oldWrites = fixture.requests.filter((request: { method: string }) => request.method !== "get");
    expect(oldWrites.filter((request: { path: string }) => request.path === "/resources/uploads")).toHaveLength(stage === "multipart" ? 0 : 1);
    if (stage === "session") expect(oldWrites).toHaveLength(1);
    if (stage === "chunk" || stage === "chunk-error") expect(oldWrites.map((request: { path: string }) => request.path)).toEqual(["/resources/uploads", "/resources/uploads/previous-session/chunks/0"]);
});
