import { afterAll, beforeEach, describe, expect, test } from "bun:test";
import React, { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { Window } from "happy-dom";

const win = new Window({ url: "http://localhost:3000/admin/settings/storage" });
const prevGlobals = {
    window: globalThis.window,
    document: globalThis.document,
    navigator: globalThis.navigator,
    HTMLElement: globalThis.HTMLElement,
    Element: globalThis.Element,
    Node: globalThis.Node,
    SVGElement: globalThis.SVGElement,
    ShadowRoot: globalThis.ShadowRoot,
    HTMLInputElement: globalThis.HTMLInputElement,
    Event: globalThis.Event,
    MouseEvent: globalThis.MouseEvent,
    ResizeObserver: globalThis.ResizeObserver,
    MutationObserver: globalThis.MutationObserver,
    getComputedStyle: globalThis.getComputedStyle,
    localStorage: globalThis.localStorage,
    sessionStorage: globalThis.sessionStorage,
    IS_REACT_ACT_ENVIRONMENT: (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT,
};

Object.assign(globalThis, {
    window: win,
    document: win.document,
    navigator: win.navigator,
    HTMLElement: win.HTMLElement,
    Element: win.Element,
    Node: win.Node,
    SVGElement: win.SVGElement,
    ShadowRoot: win.ShadowRoot,
    HTMLInputElement: win.HTMLInputElement,
    Event: win.Event,
    MouseEvent: win.MouseEvent,
    ResizeObserver: win.ResizeObserver,
    MutationObserver: win.MutationObserver,
    getComputedStyle: win.getComputedStyle.bind(win),
    localStorage: win.localStorage,
    sessionStorage: win.sessionStorage,
    IS_REACT_ACT_ENVIRONMENT: true,
});

const { apiClient } = await import("@/services/api/request");
const { S3MigrationModal } = await import("@/pages/admin/settings/s3-migration-modal");

const TARGET = {
    storageLocationId: "loc-target-active",
    provider: "s3" as const,
    region: "us-east-1",
    testedAt: "2026-12-22T00:00:00Z",
};

const ID_SHA = "a".repeat(64);
const ID_SIZE = "b".repeat(64);
const ID_403 = "c".repeat(64);
const ID_404 = "d".repeat(64);
const ID_TIMEOUT = "e".repeat(64);

const makeObj = (objectId: string, overrides: Partial<{ eligible: boolean; reason?: string; message?: string }> = {}) => ({
    objectId,
    provider: "s3",
    size: 1024,
    resourceCount: 2,
    eligible: true,
    ...overrides,
});

async function flush() {
    await act(async () => {
        await new Promise((r) => setTimeout(r, 0));
    });
}

function findButton(container: HTMLElement, text: string): HTMLButtonElement {
    const btn = Array.from(container.querySelectorAll("button")).find((el) => el.textContent?.includes(text));
    if (!btn) throw new Error(`Button not found: ${text}`);
    return btn as HTMLButtonElement;
}

describe("S3MigrationModal", () => {
    let container: HTMLDivElement;
    let root: Root;
    let recorded: Array<{ url?: string; data?: unknown; params?: unknown }> = [];
    let switchCount = 0;
    const origAdapter = apiClient.defaults.adapter;

    const ok = (config: { url?: string; data?: unknown; params?: unknown }, data: unknown) => Promise.resolve({ data: { code: 0, data, msg: "ok" }, status: 200, statusText: "OK", headers: {}, config });

    beforeEach(() => {
        recorded = [];
        switchCount = 0;
        document.body.innerHTML = "";
        container = document.createElement("div");
        document.body.appendChild(container);
        root = createRoot(container);
    });

    afterAll(() => {
        apiClient.defaults.adapter = origAdapter;
        Object.assign(globalThis, prevGlobals);
    });

    test("splits mixed batch switch into hash-only (confirmSizeOnly:false) and confirmed size_only (confirmSizeOnly:true), clears stale candidates, and preserves receipts", async () => {
        apiClient.defaults.adapter = async (config) => {
            const payload = typeof config.data === "string" ? JSON.parse(config.data) : config.data;
            recorded.push({ url: config.url, data: payload, params: config.params });
            if (config.url?.includes("/candidates")) {
                return ok(config, {
                    target: TARGET,
                    items: [makeObj(ID_SHA), makeObj(ID_SIZE), makeObj(ID_403), makeObj(ID_404), makeObj(ID_TIMEOUT)],
                    hasMore: true,
                    nextCursor: ID_TIMEOUT,
                    totals: { objectCount: 5, readyResourceCount: 10, bytes: 5120 },
                });
            }
            if (config.url?.includes("/verify")) {
                return ok(config, {
                    target: TARGET,
                    items: [
                        { ...makeObj(ID_SHA), verification: "sha256_match", readable: true, sizeMatched: true, contentVerified: true, requiresConfirmation: false },
                        { ...makeObj(ID_SIZE), verification: "size_only", readable: true, sizeMatched: true, contentVerified: false, requiresConfirmation: true },
                        { ...makeObj(ID_403), verification: "forbidden", readable: false, sizeMatched: false, contentVerified: false, requiresConfirmation: false },
                        { ...makeObj(ID_404), verification: "not_found", readable: false, sizeMatched: false, contentVerified: false, requiresConfirmation: false },
                        { ...makeObj(ID_TIMEOUT), verification: "timeout", readable: false, sizeMatched: false, contentVerified: false, requiresConfirmation: false },
                    ],
                    needsConfirmation: [ID_SIZE],
                    hasMore: true,
                    nextCursor: ID_TIMEOUT,
                    counts: { contentVerified: 1, sizeOnly: 1, failed: 3, skipped: 0 },
                });
            }
            if (config.url?.includes("/switch")) {
                switchCount += 1;
                if (switchCount === 1) {
                    return ok(config, {
                        target: TARGET,
                        switched: [{ objectId: ID_SHA, verification: "sha256_match" }],
                        skipped: [],
                        needsConfirmation: [],
                        targetChanged: false,
                    });
                }
                if (switchCount === 2) {
                    return ok(config, {
                        target: TARGET,
                        switched: [{ objectId: ID_SHA, verification: "sha256_match" }],
                        skipped: [],
                        needsConfirmation: [],
                        targetChanged: false,
                    });
                }
                return ok(config, {
                    target: TARGET,
                    switched: [{ objectId: ID_SIZE, verification: "size_only_confirmed" }],
                    skipped: [],
                    needsConfirmation: [],
                    targetChanged: false,
                });
            }
            throw new Error(`Unexpected URL: ${config.url}`);
        };

        await act(async () => {
            root.render(<S3MigrationModal open onClose={() => {}} />);
        });
        await flush();

        const bodyText = document.body.textContent ?? "";
        expect(bodyText).toContain("loc-target-active");
        expect(bodyText).toContain("us-east-1");
        expect(bodyText).not.toContain("endpoint");
        expect(bodyText).not.toContain("bucket");
        expect(bodyText).not.toContain("objectKey");

        await act(async () => {
            findButton(document.body, "核验本页目标对象").click();
        });
        await flush();

        const verifyText = document.body.textContent ?? "";
        expect(verifyText).toContain("SHA-256 匹配（已校验内容）");
        expect(verifyText).toContain("只确认对象可读且大小相同，未验证内容");
        expect(verifyText).toContain("403 无权读取目标对象");
        expect(verifyText).toContain("404 目标对象缺失");
        expect(verifyText).toContain("读取超时");
        expect(verifyText).not.toContain("复制成功");

        const checkbox = document.body.querySelector('input[type="checkbox"]') as HTMLInputElement;
        expect(checkbox.checked).toBe(false);

        await act(async () => {
            findButton(document.body, "切换所选绑定（1）").click();
        });
        await flush();
        await act(async () => {
            findButton(document.body, "确认切换").click();
        });
        await flush();

        const firstSwitch = recorded.find((r) => r.url?.includes("/switch"));
        expect(firstSwitch?.data).toEqual({
            targetStorageLocationId: "loc-target-active",
            objectIds: [ID_SHA],
            confirmSizeOnly: false,
        });
        expect(document.body.textContent ?? "").toContain("已切换绑定 1 项");
        expect(document.body.textContent ?? "").toContain("旧候选列表已清空");
        expect(document.body.querySelector("table")).toBeNull();
        expect(findButton(document.body, "核验本页目标对象").disabled).toBe(true);
        expect(findButton(document.body, "切换所选绑定（0）").disabled).toBe(true);

        await act(async () => {
            findButton(document.body, "重新扫描").click();
        });
        await flush();
        await act(async () => {
            findButton(document.body, "核验本页目标对象").click();
        });
        await flush();

        const sizeOnlyCheckbox = document.body.querySelector('input[type="checkbox"]') as HTMLInputElement;
        expect(sizeOnlyCheckbox.checked).toBe(false);
        await act(async () => sizeOnlyCheckbox.click());
        await flush();
        expect(sizeOnlyCheckbox.checked).toBe(true);

        await act(async () => {
            findButton(document.body, "切换所选绑定（2）").click();
        });
        await flush();
        await act(async () => {
            findButton(document.body, "确认切换").click();
        });
        await flush();

        const switchCalls = recorded.filter((r) => r.url?.includes("/switch"));
        expect(switchCalls).toHaveLength(3);
        expect(switchCalls[1]?.data).toEqual({
            targetStorageLocationId: "loc-target-active",
            objectIds: [ID_SHA],
            confirmSizeOnly: false,
        });
        expect(switchCalls[2]?.data).toEqual({
            targetStorageLocationId: "loc-target-active",
            objectIds: [ID_SIZE],
            confirmSizeOnly: true,
        });
        const afterMixedText = document.body.textContent ?? "";
        expect(afterMixedText).toContain("已切换绑定 2 项");
        expect(afterMixedText).toContain("SHA-256 匹配（已校验内容）");
        expect(afterMixedText).toContain("size_only_confirmed（已确认未验证内容）");
        expect(afterMixedText).not.toContain("未核验");
        expect(document.body.querySelector("table")).toBeNull();

        await act(async () => {
            root.unmount();
        });
    });

    test("prevents downgraded sha256 object from being confirmed by size_only batch and preserves skipped receipt", async () => {
        apiClient.defaults.adapter = async (config) => {
            const payload = typeof config.data === "string" ? JSON.parse(config.data) : config.data;
            recorded.push({ url: config.url, data: payload, params: config.params });
            if (config.url?.includes("/candidates")) {
                return ok(config, {
                    target: TARGET,
                    items: [makeObj(ID_SHA), makeObj(ID_SIZE)],
                    hasMore: false,
                    totals: { objectCount: 2, readyResourceCount: 4, bytes: 2048 },
                });
            }
            if (config.url?.includes("/verify")) {
                return ok(config, {
                    target: TARGET,
                    items: [
                        { ...makeObj(ID_SHA), verification: "sha256_match", readable: true, sizeMatched: true, contentVerified: true, requiresConfirmation: false },
                        { ...makeObj(ID_SIZE), verification: "size_only", readable: true, sizeMatched: true, contentVerified: false, requiresConfirmation: true },
                    ],
                    needsConfirmation: [ID_SIZE],
                    hasMore: false,
                    counts: { contentVerified: 1, sizeOnly: 1, failed: 0, skipped: 0 },
                });
            }
            if (config.url?.includes("/switch")) {
                switchCount += 1;
                if (switchCount === 1) {
                    return ok(config, {
                        target: TARGET,
                        switched: [],
                        skipped: [{ objectId: ID_SHA, verification: "size_only", reason: "confirmation_required", message: "复核降级为 size_only" }],
                        needsConfirmation: [ID_SHA],
                        targetChanged: false,
                    });
                }
                return ok(config, {
                    target: TARGET,
                    switched: [{ objectId: ID_SIZE, verification: "size_only_confirmed" }],
                    skipped: [],
                    needsConfirmation: [],
                    targetChanged: false,
                });
            }
            throw new Error(`Unexpected URL: ${config.url}`);
        };

        await act(async () => {
            root.render(<S3MigrationModal open onClose={() => {}} />);
        });
        await flush();
        await act(async () => {
            findButton(document.body, "核验本页目标对象").click();
        });
        await flush();
        await act(async () => {
            (document.body.querySelector('input[type="checkbox"]') as HTMLInputElement).click();
        });
        await flush();
        await act(async () => {
            findButton(document.body, "切换所选绑定（2）").click();
        });
        await flush();
        await act(async () => {
            findButton(document.body, "确认切换").click();
        });
        await flush();

        const switchCalls = recorded.filter((r) => r.url?.includes("/switch"));
        expect(switchCalls).toHaveLength(2);
        expect(switchCalls[0]?.data).toEqual({
            targetStorageLocationId: "loc-target-active",
            objectIds: [ID_SHA],
            confirmSizeOnly: false,
        });
        expect(switchCalls[1]?.data).toEqual({
            targetStorageLocationId: "loc-target-active",
            objectIds: [ID_SIZE],
            confirmSizeOnly: true,
        });
        const text = document.body.textContent ?? "";
        expect(text).toContain("已切换绑定 1 项 · 跳过/失败 1 项");
        expect(text).toContain("size_only_confirmed（已确认未验证内容）");
        expect(text).toContain("复核降级为 size_only");
        expect(text).toContain("未越权切换");
        expect(text).not.toContain("未核验");
        expect(document.body.querySelector("table")).toBeNull();

        await act(async () => {
            root.unmount();
        });
    });

    test("detects eligible/reason drift for the same objectId during verify, displays latest snapshot, and requires rescan", async () => {
        apiClient.defaults.adapter = async (config) => {
            recorded.push({ url: config.url, data: config.data, params: config.params });
            if (config.url?.includes("/candidates")) {
                return ok(config, {
                    target: TARGET,
                    items: [makeObj(ID_SHA, { eligible: true }), makeObj(ID_SIZE, { eligible: false, reason: "export_pinned", message: "导出包保留引用" })],
                    hasMore: false,
                    totals: { objectCount: 2, readyResourceCount: 2, bytes: 2048 },
                });
            }
            if (config.url?.includes("/verify")) {
                return ok(config, {
                    target: TARGET,
                    items: [
                        {
                            ...makeObj(ID_SHA, { eligible: false, reason: "deletion_pending", message: "存在待删除任务" }),
                            verification: "skipped",
                            readable: false,
                            sizeMatched: false,
                            contentVerified: false,
                            requiresConfirmation: false,
                        },
                        {
                            ...makeObj(ID_SIZE, { eligible: true }),
                            verification: "sha256_match",
                            readable: true,
                            sizeMatched: true,
                            contentVerified: true,
                            requiresConfirmation: false,
                        },
                    ],
                    needsConfirmation: [],
                    hasMore: false,
                    counts: { contentVerified: 1, sizeOnly: 0, failed: 0, skipped: 1 },
                });
            }
            throw new Error(`Unexpected URL: ${config.url}`);
        };

        await act(async () => {
            root.render(<S3MigrationModal open onClose={() => {}} />);
        });
        await flush();
        await act(async () => {
            findButton(document.body, "核验本页目标对象").click();
        });
        await flush();

        const text = document.body.textContent ?? "";
        expect(text).toContain("当前页候选对象的可迁移状态或原因已变化");
        expect(text).toContain("跳过：存在待删除任务");
        expect(text).toContain("SHA-256 匹配（已校验内容）");
        expect(text).not.toContain("导出包保留引用");
        expect(findButton(document.body, "切换所选绑定（1）").disabled).toBe(true);
        expect(recorded.some((r) => r.url?.includes("/switch"))).toBe(false);

        await act(async () => {
            root.unmount();
        });
    });

    test("stops remaining batch when first batch reports targetChanged and records remaining items as skipped", async () => {
        apiClient.defaults.adapter = async (config) => {
            const payload = typeof config.data === "string" ? JSON.parse(config.data) : config.data;
            recorded.push({ url: config.url, data: payload, params: config.params });
            if (config.url?.includes("/candidates")) {
                return ok(config, {
                    target: TARGET,
                    items: [makeObj(ID_SHA), makeObj(ID_SIZE)],
                    hasMore: false,
                    totals: { objectCount: 2, readyResourceCount: 2, bytes: 2048 },
                });
            }
            if (config.url?.includes("/verify")) {
                return ok(config, {
                    target: TARGET,
                    items: [
                        { ...makeObj(ID_SHA), verification: "sha256_match", readable: true, sizeMatched: true, contentVerified: true, requiresConfirmation: false },
                        { ...makeObj(ID_SIZE), verification: "size_only", readable: true, sizeMatched: true, contentVerified: false, requiresConfirmation: true },
                    ],
                    needsConfirmation: [ID_SIZE],
                    hasMore: false,
                    counts: { contentVerified: 1, sizeOnly: 1, failed: 0, skipped: 0 },
                });
            }
            if (config.url?.includes("/switch")) {
                return ok(config, {
                    target: TARGET,
                    switched: [],
                    skipped: [{ objectId: ID_SHA, reason: "target_changed", message: "目标存储已变化" }],
                    needsConfirmation: [],
                    targetChanged: true,
                });
            }
            throw new Error(`Unexpected URL: ${config.url}`);
        };

        await act(async () => {
            root.render(<S3MigrationModal open onClose={() => {}} />);
        });
        await flush();
        await act(async () => {
            findButton(document.body, "核验本页目标对象").click();
        });
        await flush();
        await act(async () => {
            (document.body.querySelector('input[type="checkbox"]') as HTMLInputElement).click();
        });
        await flush();
        await act(async () => {
            findButton(document.body, "切换所选绑定（2）").click();
        });
        await flush();
        await act(async () => {
            findButton(document.body, "确认切换").click();
        });
        await flush();

        const switchCalls = recorded.filter((r) => r.url?.includes("/switch"));
        expect(switchCalls).toHaveLength(1);
        const text = document.body.textContent ?? "";
        expect(text).toContain("跳过/失败 2 项");
        expect(text).toContain("平台 S3 目标存储已变化，未执行");
        expect(document.body.querySelector("table")).toBeNull();

        await act(async () => {
            root.unmount();
        });
    });

    test("resets size_only confirmation on pagination and handles 409 conflict", async () => {
        let verifyCount = 0;
        apiClient.defaults.adapter = async (config) => {
            if (config.url?.includes("/candidates")) {
                const nextPage = Boolean((config.params as { cursor?: string } | undefined)?.cursor);
                return ok(config, {
                    target: TARGET,
                    items: [makeObj(ID_SIZE)],
                    hasMore: !nextPage,
                    nextCursor: nextPage ? undefined : ID_SIZE,
                    totals: { objectCount: 2, readyResourceCount: 2, bytes: 2048 },
                });
            }
            if (config.url?.includes("/verify")) {
                verifyCount += 1;
                if (verifyCount === 1) {
                    return ok(config, {
                        target: TARGET,
                        items: [{ ...makeObj(ID_SIZE), verification: "size_only", readable: true, sizeMatched: true, contentVerified: false, requiresConfirmation: true }],
                        hasMore: true,
                        nextCursor: ID_SIZE,
                        needsConfirmation: [ID_SIZE],
                        counts: { contentVerified: 0, sizeOnly: 1, failed: 0, skipped: 0 },
                    });
                }
                return Promise.reject(Object.assign(new Error("目标存储已变化"), { status: 409, response: { status: 409 } }));
            }
            throw new Error(`Unexpected URL: ${config.url}`);
        };

        await act(async () => {
            root.render(<S3MigrationModal open onClose={() => {}} />);
        });
        await flush();

        await act(async () => {
            findButton(document.body, "核验本页目标对象").click();
        });
        await flush();
        const sizeOnlyCheckbox = document.body.querySelector('input[type="checkbox"]') as HTMLInputElement;
        await act(async () => sizeOnlyCheckbox.click());
        await flush();
        expect((document.body.querySelector('input[type="checkbox"]') as HTMLInputElement).checked).toBe(true);

        await act(async () => {
            findButton(document.body, "下一页").click();
        });
        await flush();
        expect(document.body.querySelector('input[type="checkbox"]')).toBeNull();

        await act(async () => {
            findButton(document.body, "核验本页目标对象").click();
        });
        await flush();
        expect(document.body.textContent ?? "").toContain("平台 S3 目标存储已变化，请重新扫描");

        await act(async () => {
            root.unmount();
        });
    });
});
