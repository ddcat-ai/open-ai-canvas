import { afterEach, describe, expect, spyOn, test } from "bun:test";

import { apiClient } from "../src/services/api/request";
import { listCommerceKnowledgeEntries } from "../src/services/api/ecommerce-knowledge";

describe("audit M099 commerce knowledge query params", () => {
    afterEach(() => {
        apiClient.request.mockRestore();
    });

    test("列表查询走 params 而不是手工拼接 query 字符串", async () => {
        const request = spyOn(apiClient, "request").mockResolvedValue({
            data: { code: 0, data: { entries: [], total: 0, page: 2, limit: 20 }, msg: "ok" },
            headers: {},
            status: 200,
            statusText: "OK",
        } as never);
        await listCommerceKnowledgeEntries(2, 20, "approved", "商品 知识");
        expect(request).toHaveBeenCalledTimes(1);
        const config = request.mock.calls[0]?.[0] as { url?: string; params?: Record<string, unknown> };
        expect(config.url).toContain("/ecommerce/knowledge/entries");
        expect(config.params).toEqual({ page: 2, limit: 20, status: "approved", keyword: "商品 知识" });
    });
});
