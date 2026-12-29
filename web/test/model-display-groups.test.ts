import { expect, test } from "bun:test";

import { canDeleteDisplayGroup, countModelsByDisplayGroup, removeDisplayGroupFromOrder } from "../src/pages/admin/channels/model-display-groups";

test("countModelsByDisplayGroup aggregates trimmed display names and groups blank values into 未分类", () => {
    const counts = countModelsByDisplayGroup([{ displayName: "GPT Image 2.5" }, { displayName: " GPT Image 2.5 " }, { displayName: "" }, { displayName: "   " }, { displayName: undefined }, { displayName: "Seedance 2.6" }]);
    expect(counts.get("GPT Image 2.5")).toBe(2);
    expect(counts.get("未分类")).toBe(3);
    expect(counts.get("Seedance 2.6")).toBe(1);
    expect(counts.get("Empty Group")).toBeUndefined();
});

test("canDeleteDisplayGroup only allows persisted empty non-default groups once models have loaded", () => {
    const saved = ["GPT Image 2.5", "GPT Image 2.6", "未分类"];
    expect(canDeleteDisplayGroup("GPT Image 2.6", 0, saved, false, "")).toBe(true);
    expect(canDeleteDisplayGroup("未分类", 0, saved, false, "")).toBe(false);
    expect(canDeleteDisplayGroup("GPT Image 2.5", 1, saved, false, "")).toBe(false);
    expect(canDeleteDisplayGroup("Unsaved Empty", 0, saved, false, "")).toBe(false);
    expect(canDeleteDisplayGroup("GPT Image 2.6", 0, saved, true, "")).toBe(false);
    expect(canDeleteDisplayGroup("GPT Image 2.6", 0, saved, false, "读取失败")).toBe(false);
});

test("removeDisplayGroupFromOrder removes only the target group while preserving order", () => {
    expect(removeDisplayGroupFromOrder(["A", "B", "C"], "B")).toEqual(["A", "C"]);
    expect(removeDisplayGroupFromOrder(["A", "B"], "Missing")).toEqual(["A", "B"]);
});

test("AllChannelModelsPanel wires empty group delete button and resets active filter on removal", async () => {
    const panel = await Bun.file(new URL("../src/pages/admin/channels/all-channel-models-panel.tsx", import.meta.url)).text();
    expect(panel).toContain("canDeleteDisplayGroup(group, count, savedGroupOrder, loading, loadError)");
    expect(panel).toContain("removeDisplayGroupFromOrder(savedGroupOrder, group)");
    expect(panel).toContain("aria-label={`删除空分组 ${group}`}");
    expect(panel).toContain("if (groupFilter === group)");
});
