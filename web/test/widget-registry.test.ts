import { expect, test } from "bun:test";

import { defaultWidgetAvailability, type WidgetKey } from "../src/lib/widget-registry";
import { defaultFeatureAvailability, useUserStore } from "../src/stores/use-user-store";

// backend/internal/app/widget_registry.go 的 ProjectWidgets 是 SSOT：
// 这四个字符串就是后端投影 key 的逐一对照，类型层面 WidgetKey 也由它们构成，
// satisfies 把编译期同源检查钉死在这里，后端增删 key 时此断言必须同步更新。
const BACKEND_WIDGET_KEYS = ["credits-balance", "tasks-entry", "inspirations", "announcements"] as const satisfies readonly WidgetKey[];

/**
 * 复位两份状态。widgets 必须**显式**传默认投影：
 * `setFeatures(features)` 不带 widgets 时按当前契约**保留现值**、不重置
 * （2026-12-09 事故的对策：新登录的用户仍看到已关闭的挂件，就是「缺 widgets 时重置为全开」造成的）。
 */
function resetWidgets() {
    useUserStore.getState().setFeatures(undefined, defaultWidgetAvailability);
}

test("TestWidgetRegistry: default availability keeps every widget on for old backends", () => {
    expect([...Object.keys(defaultWidgetAvailability)].sort()).toEqual([...BACKEND_WIDGET_KEYS].sort());
    expect(defaultWidgetAvailability["credits-balance"]).toBe(true);
    expect(defaultWidgetAvailability["tasks-entry"]).toBe(true);
    expect(defaultWidgetAvailability.inspirations).toBe(true);
    expect(defaultWidgetAvailability.announcements).toBe(true);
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
