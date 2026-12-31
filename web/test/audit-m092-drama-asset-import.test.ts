import { afterEach, describe, expect, test } from "bun:test";
import { apiClient } from "@/services/api/request";
import { applyDramaAssetImport, type DramaAssetImportPlan, type DramaAssetPackage } from "@/services/drama-asset-import";

const originalAdapter = apiClient.defaults.adapter;

afterEach(() => {
    apiClient.defaults.adapter = originalAdapter;
});

function emptyPackage(): DramaAssetPackage {
    return {
        file: new Blob(),
        manifest: { format: "yingce-drama-asset", version: 1, cast: [], episodes: [] } as never,
        entry: () => undefined,
    };
}

describe("M092 drama-asset-import 版本校验", () => {
    test("01-002 剧情段提示词写入携带预览时的 revision，版本变化进入 failed", async () => {
        const requests: Array<{ url: string; body: unknown }> = [];
        apiClient.defaults.adapter = async (config) => {
            requests.push({ url: String(config.url), body: JSON.parse(String(config.data)) });
            if (config.method === "patch" && String(config.url) === "/dramas/proj/episodes/ep1/segments/0") {
                return {
                    config,
                    status: 409,
                    statusText: "",
                    headers: {},
                    data: { code: 409, reason: "drama_segment_changed", msg: "segment changed" },
                };
            }
            throw new Error(`unexpected request: ${config.method} ${config.url}`);
        };
        const plan: DramaAssetImportPlan = {
            operations: [{ kind: "segment-prompt", label: "第 1 集第 1 段视频提示词", episodeId: "ep1", index: 0, prompt: "新提示词", expectedRevision: 7 }],
            skipped: [],
        };

        const result = await applyDramaAssetImport("proj", emptyPackage(), plan);

        expect(requests).toHaveLength(1);
        expect(requests[0]!.body).toMatchObject({ videoPromptOverride: "新提示词", expectedRevision: 7 });
        expect(result.succeeded).toBe(0);
        expect(result.failed).toHaveLength(1);
        expect(result.failed[0]!.message).toContain("重新预览");
    });
});
