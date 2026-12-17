import { describe, expect, test } from "bun:test";

import { issueAdminSystemChannelApiKey, listAdminSystemChannelApiKeys, revokeAdminSystemChannelApiKey } from "@/services/api/auth";
import { ApiError, apiClient, http } from "@/services/api/request";

type MockConfig = {
    method?: string;
    url?: string;
    data?: unknown;
    headers?: unknown;
};

type FakeKey = {
    id: string;
    label: string;
    userId: string;
    channels: string[];
    enabled: boolean;
    createdAt: string;
    rateLimitPerMinute: number;
    /** 服务端只保存哈希：明文只在签发响应里出现一次。 */
    hash: string;
};

const fakeKeys = new Map<string, FakeKey>();

function fakeHash(rawKey: string) {
    let hash = 0;
    for (let index = 0; index < rawKey.length; index += 1) hash = (hash * 31 + rawKey.charCodeAt(index)) >>> 0;
    return hash.toString(16).padStart(8, "0");
}

/** 故意带上哈希字段：服务端即使误发，客户端也不该把它带进界面。 */
function fakeItem(key: FakeKey) {
    return {
        id: key.id,
        label: key.label,
        userId: key.userId,
        channels: key.channels,
        enabled: key.enabled,
        createdAt: key.createdAt,
        rateLimitPerMinute: key.rateLimitPerMinute,
        keyHash: key.hash,
    };
}

function readHeader(config: MockConfig, name: string) {
    const headers = config.headers as { get?: (key: string) => string | undefined } | Record<string, unknown> | undefined;
    if (headers && typeof (headers as { get?: unknown }).get === "function") {
        return (headers as { get: (key: string) => string | undefined }).get(name) ?? "";
    }
    const record = (headers ?? {}) as Record<string, unknown>;
    const value = record[name] ?? record[name.toLowerCase()];
    return typeof value === "string" ? value : "";
}

function envelope(data: unknown) {
    return { data: { code: 0, data, msg: "ok" }, status: 200, headers: {} };
}

function unauthorized() {
    return { data: { code: 40101, data: null, msg: "请先登录", reason: "unauthorized" }, status: 401, headers: {} };
}

function installFakeBackend() {
    const original = apiClient.request;
    apiClient.request = (async (config: MockConfig) => {
        const method = (config.method ?? "get").toLowerCase();
        const url = config.url ?? "";
        if (method === "get" && url.startsWith("/admin/system-channel-api-keys")) {
            return envelope({
                enabled: true,
                channelEnabled: { "channel-1": true },
                keys: [...fakeKeys.values()].map(fakeItem),
            });
        }
        if (method === "post" && url === "/admin/system-channel-api-keys") {
            const payload = (config.data ?? {}) as { userId?: string; label?: string; channels?: string[]; rateLimitPerMinute?: number };
            const rawKey = `yck-${fakeHash(`${payload.userId}-${fakeKeys.size}-${Date.now()}`)}${fakeKeys.size}`.padEnd(40, "a");
            const key: FakeKey = {
                id: `key_${fakeKeys.size + 1}`,
                label: payload.label ?? "",
                userId: payload.userId ?? "",
                channels: payload.channels ?? [],
                enabled: true,
                createdAt: new Date().toISOString(),
                rateLimitPerMinute: payload.rateLimitPerMinute ?? 0,
                hash: fakeHash(rawKey),
            };
            fakeKeys.set(key.id, key);
            return envelope({ key: rawKey, item: fakeItem(key) });
        }
        if (method === "post" && url.startsWith("/admin/system-channel-api-keys/") && url.endsWith("/revoke")) {
            const id = decodeURIComponent(url.slice("/admin/system-channel-api-keys/".length, -"/revoke".length));
            const key = fakeKeys.get(id);
            if (!key) return { data: { code: 40401, data: null, msg: "渠道 API Key 不存在", reason: "not_found" }, status: 404, headers: {} };
            key.enabled = false;
            return envelope({ revoked: true });
        }
        if (method === "get" && url.startsWith("/ai/system/")) {
            const authorization = readHeader(config, "Authorization");
            const rawKey = authorization.replace(/^Bearer\s+/i, "").trim();
            const matched = [...fakeKeys.values()].find((key) => key.hash === fakeHash(rawKey));
            if (!matched || !matched.enabled) return unauthorized();
            return envelope({ userId: matched.userId });
        }
        return { data: { code: 40401, data: null, msg: "未匹配到测试路由", reason: "not_found" }, status: 404, headers: {} };
    }) as unknown as typeof apiClient.request;
    return () => {
        apiClient.request = original;
    };
}

describe("管理台可签发与吊销渠道 API Key", () => {
    test("签发返回一次明文，列表不含明文与哈希，吊销后该 Key 鉴权失败", async () => {
        fakeKeys.clear();
        const restore = installFakeBackend();
        try {
            const issued = await issueAdminSystemChannelApiKey({ userId: "user-1", label: "运营侧调用", channels: ["channel-1"], rateLimitPerMinute: 30 });
            expect(issued.key.startsWith("yck-")).toBe(true);
            expect(issued.item.id).toBe("key_1");
            expect(issued.item.userId).toBe("user-1");

            // 服务端只保存哈希：明文不出现在任何落库形态里。
            const stored = [...fakeKeys.values()][0];
            expect(stored.hash).not.toBe(issued.key);
            expect(JSON.stringify(stored)).not.toContain(issued.key);

            // 列表响应不带明文，也不带哈希。
            const list = await listAdminSystemChannelApiKeys();
            expect(list.enabled).toBe(true);
            expect(list.channelEnabled["channel-1"]).toBe(true);
            expect(list.keys).toHaveLength(1);
            expect(Object.keys(list.keys[0])).not.toContain("keyHash");
            expect(JSON.stringify(list)).not.toContain(issued.key);
            expect(JSON.stringify(list)).not.toContain(stored.hash);

            // 吊销前该 Key 可以鉴权。
            await expect(http.get("/ai/system/channel-1/probe", { headers: { Authorization: `Bearer ${issued.key}` } })).resolves.toEqual({ userId: "user-1" });

            await revokeAdminSystemChannelApiKey(issued.item.id);
            const afterRevoke = await listAdminSystemChannelApiKeys();
            expect(afterRevoke.keys[0].enabled).toBe(false);

            // 吊销后该 Key 鉴权失败。
            const thrown = await http.get("/ai/system/channel-1/probe", { headers: { Authorization: `Bearer ${issued.key}` } }).catch((error) => error);
            expect(thrown).toBeInstanceOf(ApiError);
            expect(thrown).toMatchObject({ status: 401, reason: "unauthorized" });
        } finally {
            restore();
        }
    });
});
