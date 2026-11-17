import { afterEach, expect, test } from "bun:test";
import { apiClient } from "../src/services/api/request";
import { analyzeViral, generateViral, previewViral, saveViralDraft } from "../src/services/api/viral-video";

const original = apiClient.defaults.adapter;
afterEach(() => {
    apiClient.defaults.adapter = original;
});

test("策划阶段、修订与确认摘要经统一业务客户端提交", async () => {
    const requests: { path: string; body: unknown; method: string }[] = [];
    apiClient.defaults.adapter = async (config) => {
        expect(config.withCredentials).toBe(true);
        requests.push({ path: config.url || "", method: config.method || "", body: JSON.parse(config.data || "{}") });
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: { id: "project", revision: 4, digest: "preview-bound" }, msg: "ok" } };
    };
    await saveViralDraft("p/1", { revision: 3, selectedScriptId: "script-a" });
    await analyzeViral("p/1", 4, "recognize", "recognize-id");
    await analyzeViral("p/1", 5, "script", "script-id");
    await previewViral("p/1", 6);
    await generateViral("p/1", { revision: 6, previewDigest: "preview-bound", idempotencyKey: "generate-id", estimatedCredits: 3.5, budgetCredits: 4 });
    expect(requests).toEqual([
        { path: "/video-replication/projects/p%2F1/viral", method: "patch", body: { revision: 3, selectedScriptId: "script-a" } },
        { path: "/video-replication/projects/p%2F1/viral-analyze", method: "post", body: { revision: 4, stage: "recognize", idempotencyKey: "recognize-id" } },
        { path: "/video-replication/projects/p%2F1/viral-analyze", method: "post", body: { revision: 5, stage: "script", idempotencyKey: "script-id" } },
        { path: "/video-replication/projects/p%2F1/viral-preview", method: "post", body: { revision: 6 } },
        { path: "/video-replication/projects/p%2F1/viral-generate", method: "post", body: { revision: 6, previewDigest: "preview-bound", idempotencyKey: "generate-id", estimatedCredits: 3.5, budgetCredits: 4 } },
    ]);
    expect(JSON.stringify(requests)).not.toContain('"prompt"');
});

test("策划冲突与禁止提交的业务错误不会被当成成功", async () => {
    apiClient.defaults.adapter = async (config) => ({ config, headers: {}, status: 200, statusText: "OK", data: { code: 409, reason: "creation_conflict", msg: "请重新预览" } });
    await expect(previewViral("p", 3)).rejects.toMatchObject({ code: 409, reason: "creation_conflict" });
    apiClient.defaults.adapter = async (config) => ({ config, headers: {}, status: 200, statusText: "OK", data: { code: 403, reason: "feature_disabled", msg: "功能关闭" } });
    await expect(analyzeViral("p", 3, "script", "analyze-key")).rejects.toMatchObject({ code: 403, reason: "feature_disabled" });
});
