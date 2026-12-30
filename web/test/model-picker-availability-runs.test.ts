import { expect, test } from "bun:test";
import { groupAvailability } from "../src/components/model-picker";
import type { ModelPickerGroup } from "../src/lib/model-picker-groups";
import type { PublicChannelModelAvailability } from "../src/services/api/logical-models";
import type { AiConfig } from "../src/stores/use-config-store";

async function pickerSources() {
    const [component, styles] = await Promise.all([Bun.file(new URL("../src/components/model-picker.tsx", import.meta.url)).text(), Bun.file(new URL("../src/styles/shared/model-picker.css", import.meta.url)).text()]);
    return { component, styles };
}

function makeAvailability(runs: Array<{ success: boolean; seq: number }>, overrides?: Partial<PublicChannelModelAvailability>): PublicChannelModelAvailability {
    return {
        rate24h: 0.5,
        sampleCount24h: runs.length,
        trend7d: [],
        recentResults: runs.map((r) => r.success),
        recentRuns: runs,
        dataState: runs.length >= 10 ? "ready" : runs.length > 0 ? "insufficient" : "no_data",
        computedAt: "2026-01-01T00:00:00Z",
        ...overrides,
    };
}

function makeConfig(
    channels: Array<{
        id: string;
        name: string;
        scope?: "system" | "custom";
        models: Array<{
            model: string;
            channelModelId?: string;
            displayName?: string;
            availability?: PublicChannelModelAvailability;
        }>;
    }>,
): AiConfig {
    return {
        models: [],
        channels: channels.map((ch) => ({
            id: ch.id,
            name: ch.name,
            scope: ch.scope ?? "system",
            baseUrl: "",
            apiKey: "",
            models: ch.models.map((m) => m.model),
            modelCosts: ch.models.map((m) => ({
                model: m.model,
                channelModelId: m.channelModelId,
                displayName: m.displayName ?? m.model,
                availability: m.availability,
            })),
        })),
    } as unknown as AiConfig;
}

function makeGroup(members: Array<{ key: string; models: string[] }>, kind: "product" | "channel" = "product"): ModelPickerGroup {
    return {
        key: JSON.stringify([kind, "test-group"]),
        label: "Test Group",
        icon: "",
        scope: "平台服务",
        kind,
        models: members.map((m) => ({ key: m.key, label: m.key, models: m.models })),
    };
}

test("模型窗口渲染10个状态点的可用性指示条，区分成功、失败与未调用槽位", async () => {
    const { component, styles } = await pickerSources();

    // 状态条固定渲染 10 个点
    expect(component).toContain("model-picker-availability-track");
    expect(component).toContain("Array.from({ length: 10 })");
    expect(component).toContain("model-picker-availability-pill");
    expect(component).toContain("is-success");
    expect(component).toContain("is-failed");
    expect(component).toContain("is-empty");

    // CSS 样式定义了成功绿点、失败红点、未调用灰点
    expect(styles).toContain(".model-picker-availability-track");
    expect(styles).toContain(".model-picker-availability-pill.is-success");
    expect(styles).toContain(".model-picker-availability-pill.is-failed");
    expect(styles).toContain(".model-picker-availability-pill.is-empty");

    // 左侧目录/品牌栏中直接常驻挂载状态条，无需点进二级卡片即可直观感知模型可用性
    expect(component).toContain("<ModelRecentHealthTrack availability={groupAvailability(config, group)} />");
    expect(styles).toContain(".canvas-model-picker-brand-meta");
    expect(styles).toContain(".canvas-model-picker-brand-copy .model-picker-availability-track");
});

test("groupAvailability：A 先失败 10 次、B 后成功 10 次 -> 全组最近 10 条为 10/10", () => {
    const aRuns = Array.from({ length: 10 }, (_, i) => ({ success: false, seq: i + 1 }));
    const bRuns = Array.from({ length: 10 }, (_, i) => ({ success: true, seq: i + 11 }));

    const config = makeConfig([
        { id: "ch-a", name: "Channel A", models: [{ model: "model-a", channelModelId: "cm-a", availability: makeAvailability(aRuns) }] },
        { id: "ch-b", name: "Channel B", models: [{ model: "model-b", channelModelId: "cm-b", availability: makeAvailability(bRuns) }] },
    ]);

    const group = makeGroup([
        { key: "ch-a::model-a", models: ["ch-a::model-a"] },
        { key: "ch-b::model-b", models: ["ch-b::model-b"] },
    ]);

    const result = groupAvailability(config, group);
    expect(result?.recentRuns).toEqual(bRuns);
    expect(result?.recentResults).toEqual(Array(10).fill(true));
});

test("groupAvailability：交错 seq 按升序合并并保留旧到新最新 10 条", () => {
    const aRuns = [
        { success: false, seq: 1 },
        { success: true, seq: 4 },
        { success: false, seq: 6 },
        { success: true, seq: 8 },
        { success: false, seq: 10 },
        { success: true, seq: 12 },
    ];
    const bRuns = [
        { success: true, seq: 2 },
        { success: false, seq: 3 },
        { success: true, seq: 5 },
        { success: false, seq: 7 },
        { success: true, seq: 9 },
        { success: false, seq: 11 },
    ];

    const config = makeConfig([
        { id: "ch-a", name: "A", models: [{ model: "m-a", channelModelId: "cm-a", availability: makeAvailability(aRuns) }] },
        { id: "ch-b", name: "B", models: [{ model: "m-b", channelModelId: "cm-b", availability: makeAvailability(bRuns) }] },
    ]);

    const group = makeGroup([
        { key: "ch-a::m-a", models: ["ch-a::m-a"] },
        { key: "ch-b::m-b", models: ["ch-b::m-b"] },
    ]);

    const result = groupAvailability(config, group);
    // seq 3..12
    expect(result?.recentRuns?.map((r) => r.seq)).toEqual([3, 4, 5, 6, 7, 8, 9, 10, 11, 12]);
    expect(result?.recentResults).toEqual([false, true, true, false, false, true, true, false, false, true]);
});

test("groupAvailability：不同 channel 同名成员不误合并，各自 recentRuns 均保留", () => {
    const config = makeConfig([
        {
            id: "ch-1",
            name: "Channel 1",
            models: [{ model: "gpt-4o", channelModelId: "cm-1", availability: makeAvailability([{ success: false, seq: 1 }]) }],
        },
        {
            id: "ch-2",
            name: "Channel 2",
            models: [{ model: "gpt-4o", channelModelId: "cm-2", availability: makeAvailability([{ success: true, seq: 2 }]) }],
        },
    ]);

    const group = makeGroup([
        { key: "ch-1::gpt-4o", models: ["ch-1::gpt-4o"] },
        { key: "ch-2::gpt-4o", models: ["ch-2::gpt-4o"] },
    ]);

    const result = groupAvailability(config, group);
    expect(result?.recentRuns).toEqual([
        { success: false, seq: 1 },
        { success: true, seq: 2 },
    ]);
    expect(result?.recentResults).toEqual([false, true]);
});

test("groupAvailability：同一模型在组内重复出现时按稳定身份去重", () => {
    const runs = [
        { success: true, seq: 5 },
        { success: false, seq: 6 },
    ];
    const config = makeConfig([{ id: "ch-1", name: "Channel 1", models: [{ model: "m1", channelModelId: "cm-1", availability: makeAvailability(runs) }] }]);

    const group = makeGroup([
        { key: "dup-1", models: ["ch-1::m1"] },
        { key: "dup-2", models: ["ch-1::m1"] },
    ]);

    const result = groupAvailability(config, group);
    expect(result?.recentRuns).toEqual(runs);
    expect(result?.recentResults).toEqual([true, false]);
});

test("groupAvailability：少于 10 条与空结果处理", () => {
    const configFew = makeConfig([
        {
            id: "ch-1",
            name: "Channel 1",
            models: [
                {
                    model: "m1",
                    channelModelId: "cm-1",
                    availability: makeAvailability([
                        { success: true, seq: 10 },
                        { success: false, seq: 20 },
                    ]),
                },
            ],
        },
    ]);
    const groupFew = makeGroup([{ key: "ch-1::m1", models: ["ch-1::m1"] }]);
    expect(groupAvailability(configFew, groupFew)?.recentResults).toEqual([true, false]);

    const configEmpty = makeConfig([{ id: "ch-1", name: "Channel 1", models: [{ model: "m1", channelModelId: "cm-1", availability: makeAvailability([]) }] }]);
    const groupEmpty = makeGroup([{ key: "ch-1::m1", models: ["ch-1::m1"] }]);
    expect(groupAvailability(configEmpty, groupEmpty)?.recentResults).toEqual([]);

    const configNoAvail = makeConfig([{ id: "ch-1", name: "Channel 1", models: [{ model: "m1", channelModelId: "cm-1" }] }]);
    expect(groupAvailability(configNoAvail, groupEmpty)).toBeUndefined();
});

test("groupAvailability：成员顺序与置顶变化不改变最终合并结果", () => {
    const aRuns = [
        { success: false, seq: 1 },
        { success: true, seq: 5 },
    ];
    const bRuns = [
        { success: true, seq: 2 },
        { success: false, seq: 10 },
    ];

    const config = makeConfig([
        { id: "ch-a", name: "A", models: [{ model: "m-a", channelModelId: "cm-a", availability: makeAvailability(aRuns) }] },
        { id: "ch-b", name: "B", models: [{ model: "m-b", channelModelId: "cm-b", availability: makeAvailability(bRuns) }] },
    ]);

    const groupAB = makeGroup([
        { key: "ch-a::m-a", models: ["ch-a::m-a"] },
        { key: "ch-b::m-b", models: ["ch-b::m-b"] },
    ]);
    const groupBA = makeGroup([
        { key: "ch-b::m-b", models: ["ch-b::m-b"] },
        { key: "ch-a::m-a", models: ["ch-a::m-a"] },
    ]);

    expect(groupAvailability(config, groupAB)?.recentRuns).toEqual(groupAvailability(config, groupBA)?.recentRuns);
    expect(groupAvailability(config, groupAB)?.recentResults).toEqual([false, true, true, false]);
});

test("groupAvailability：不修改单模型原始 recentResults", () => {
    const singleAvail = makeAvailability([
        { success: false, seq: 1 },
        { success: false, seq: 2 },
    ]);
    const otherAvail = makeAvailability([
        { success: true, seq: 3 },
        { success: true, seq: 4 },
    ]);
    const config = makeConfig([
        { id: "ch-a", name: "A", models: [{ model: "m-a", channelModelId: "cm-a", availability: singleAvail }] },
        { id: "ch-b", name: "B", models: [{ model: "m-b", channelModelId: "cm-b", availability: otherAvail }] },
    ]);

    const group = makeGroup([
        { key: "ch-a::m-a", models: ["ch-a::m-a"] },
        { key: "ch-b::m-b", models: ["ch-b::m-b"] },
    ]);

    const grouped = groupAvailability(config, group);
    expect(grouped?.recentResults).toEqual([false, false, true, true]);
    expect(singleAvail.recentResults).toEqual([false, false]);
    expect(otherAvail.recentResults).toEqual([true, true]);
});
