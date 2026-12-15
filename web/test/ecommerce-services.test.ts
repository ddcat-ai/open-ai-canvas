import { afterEach, expect, test } from "bun:test";

import { getEcommerceServices, removeEcommerceServiceKey, saveEcommerceServiceKey, testEcommerceService } from "../src/services/api/ecommerce-services";
import { apiClient } from "../src/services/api/request";

const adapter = apiClient.defaults.adapter;
afterEach(() => {
    apiClient.defaults.adapter = adapter;
});

test("密钥只在保存或主动测试新值时通过请求体提交，每项操作只发一次请求", async () => {
    const calls: unknown[] = [];
    apiClient.defaults.adapter = async (config) => {
        const body = config.data ? JSON.parse(config.data) : null;
        calls.push([config.method, config.url, body]);
        const result = config.method === "post" ? { source: body.useCurrent ? "environment" : "draft", elapsedMs: 18 } : null;
        return { config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data: result } };
    };
    await saveEcommerceServiceKey("sandbase", "fixture-save");
    expect(await testEcommerceService("volc")).toEqual({ source: "environment", elapsedMs: 18 });
    expect(await testEcommerceService("brave", "fixture-test")).toEqual({ source: "draft", elapsedMs: 18 });
    await removeEcommerceServiceKey("sandbase");
    expect(calls).toEqual([
        ["put", "/admin/ecommerce/services/sandbase", { apiKey: "fixture-save" }],
        ["post", "/admin/ecommerce/services/volc/test", { useCurrent: true }],
        ["post", "/admin/ecommerce/services/brave/test", { apiKey: "fixture-test" }],
        ["delete", "/admin/ecommerce/services/sandbase", null],
    ]);
});

test("三项配置必须完整，不能把无效来源或错误测试对象报为成功", async () => {
    const statuses = [
        { provider: "volc", source: "environment", hasEnvironment: true, unreadable: false },
        { provider: "sandbase", source: "admin", hasEnvironment: true, unreadable: false },
        { provider: "brave", source: "none", hasEnvironment: false, unreadable: false },
    ];
    let data: unknown = statuses;
    apiClient.defaults.adapter = async (config) => ({ config, headers: {}, status: 200, statusText: "OK", data: { code: 0, data } });
    expect(await getEcommerceServices()).toEqual(statuses);
    for (data of [null, statuses.slice(1), [...statuses.slice(1), statuses[1]], [{ ...statuses[0], hasEnvironment: false }, ...statuses.slice(1)]]) {
        await expect(getEcommerceServices()).rejects.toThrow("服务配置状态不完整");
    }
    data = { source: "admin", elapsedMs: 4 };
    await expect(testEcommerceService("volc", "fixture-new")).rejects.toThrow("未收到有效的测试结果");
    data = { source: "draft", elapsedMs: -1 };
    await expect(testEcommerceService("volc")).rejects.toThrow("未收到有效的测试结果");
});

test("测试失败直接显示服务错误，不自动重试", async () => {
    let calls = 0;
    apiClient.defaults.adapter = async (config) => {
        calls++;
        return { config, headers: {}, status: 422, statusText: "Unprocessable Entity", data: { code: 422, msg: "请检查服务额度" } };
    };
    await expect(testEcommerceService("sandbase")).rejects.toThrow("请检查服务额度");
    expect(calls).toBe(1);
});
