import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { defaultWidgetAvailability } from "../src/lib/widget-registry";
import { defaultFeatureAvailability, useUserStore } from "../src/stores/use-user-store";

// backend/internal/app/widget_registry.go 是 SSOT：直接读它声明的 WidgetKey 常量，
// 前端 WidgetKey 必须与后端投影 key 逐一相同——后端增删 key 而前端没跟上时这条会红，
// 不靠手抄一份清单来对账。
function backendWidgetKeys(): string[] {
    const source = readFileSync(fileURLToPath(new URL("../../backend/internal/app/widget_registry.go", import.meta.url)), "utf8");
    return [...source.matchAll(/Widget\w+\s+WidgetKey\s*=\s*"([^"]+)"/g)].map((match) => match[1]!).sort();
}

/**
 * 复位两份状态。widgets 必须**显式**传默认投影：
 * `setFeatures(features)` 不带 widgets 时按当前契约**保留现值**、不重置
 * （2026-12-09 事故的对策：新登录的用户仍看到已关闭的挂件，就是「缺 widgets 时重置为全开」造成的）。
 */
function resetWidgets() {
    useUserStore.getState().setFeatures(undefined, defaultWidgetAvailability);
}

test("TestWidgetRegistry: widget keys match the backend projection one for one", () => {
    const backendKeys = backendWidgetKeys();
    // 正则一条都没匹配上时不能悄悄通过。
    expect(backendKeys.length).toBeGreaterThan(4);
    expect(backendKeys).toContain("agent-launcher");
    expect(Object.keys(defaultWidgetAvailability).sort()).toEqual(backendKeys);
});

test("TestWidgetRegistry: default availability keeps every widget on for old backends", () => {
    expect(defaultWidgetAvailability["credits-balance"]).toBe(true);
    expect(defaultWidgetAvailability["tasks-entry"]).toBe(true);
    expect(defaultWidgetAvailability.inspirations).toBe(true);
    expect(defaultWidgetAvailability.announcements).toBe(true);
    expect(defaultWidgetAvailability["agent-launcher"]).toBe(true);
});

test("TestWidgetRegistry: partial projection merges over defaults instead of replacing them", () => {
    resetWidgets();
    useUserStore.getState().setFeatures({ ...defaultFeatureAvailability }, { "credits-balance": false });
    const widgets = useUserStore.getState().widgets;
    expect(widgets["credits-balance"]).toBe(false);
    expect(widgets["tasks-entry"]).toBe(true);
    expect(widgets.inspirations).toBe(true);
    expect(widgets.announcements).toBe(true);
});

test("TestWidgetRegistry: payload without widgets keeps the current projection instead of resetting to all-on", () => {
    resetWidgets();
    useUserStore.getState().setFeatures({ ...defaultFeatureAvailability, taskCenterEnabled: false }, { "tasks-entry": false });
    // 缺 widgets 的后续调用**保留现值**，不得重置为默认（全开）——这正是 2026-12-09 事故的根因。
    useUserStore.getState().setFeatures({ ...defaultFeatureAvailability, taskCenterEnabled: false });
    const widgets = useUserStore.getState().widgets;
    expect(widgets["tasks-entry"]).toBe(false);
    expect(widgets["credits-balance"]).toBe(true);
});

test("TestWidgetRegistry: widget keys stay aligned with the backend projection", () => {
    resetWidgets();
    expect(useUserStore.getState().widgets).toEqual(defaultWidgetAvailability);
});
