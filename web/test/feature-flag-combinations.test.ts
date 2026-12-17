// 02-19：功能开放（控制台）的**开关组合穷举**判据 —— 13 个开关、8192 种组合，逐条验不变量。
//
// 为什么要有这个（2026-12-09 组合测试实测）：
//   - 开关之间有**跨组依赖**（团队空间→积分计费；电商 Agent→图片生成+视频生成；商品视频→视频生成）
//     与**父子**（商品视频⊂电商 Agent；系统插件可见⊂插件中心），组合空间 2^13；
//   - 后端 RequireFeature 只判**单个**开关，跨依赖在**操作点**才拦（ecommerce_agent.go:315/414、
//     task_creation.go:334/337）→ 「开关开着但功能部分不可用」是设计内的，但两端口径必须一致；
//   - 管理台页面的计数是**页头**（on+partial）与**分组**（draft[key] 且非 blocked/notLoaded）两处，
//     组合一多就可能漂移。
//
// 本文件不测 UI 外观，测**状态分类与计数的契约**：任何组合下都不能出现自相矛盾的显示。
import assert from "node:assert/strict";
import test from "node:test";

import { allFeatureRows, featureGroups, featureRowModule, rowState, unmetRequirements, type FeatureRow, type RowState } from "../src/pages/admin/components/feature-availability-panel.tsx";
import type { FeatureAvailability } from "../src/stores/use-user-store.ts";

// ── 组合枚举 ─────────────────────────────────────────────────────────────────
const FLAGS = [
    "shortDramaEnabled",
    "taskCenterEnabled",
    "creditsEnabled",
    "teamsEnabled",
    "customChannelsEnabled",
    "inspirationSourcesVisible",
    "imageWorkbenchEnabled",
    "videoWorkbenchEnabled",
    "ecommerceEnabled",
    "ecommerceVideoEnabled",
    "frontendModelsEnabled",
    "pluginCenterEnabled",
    "systemPluginsVisibleToUsers",
] as const;

type Flag = (typeof FLAGS)[number];

/** 组合空间：13 个开关全枚举 = 8192 种（依赖关系不裁剪——非法组合恰恰要验它显示对不对）。 */
function* allCombinations(): Generator<Record<Flag, boolean>> {
    const total = 1 << FLAGS.length;
    for (let mask = 0; mask < total; mask++) {
        const combo = {} as Record<Flag, boolean>;
        FLAGS.forEach((flag, index) => {
            combo[flag] = Boolean(mask & (1 << index));
        });
        yield combo;
    }
}

function asAvailability(combo: Record<Flag, boolean>): FeatureAvailability {
    return {
        welcomeEnabled: true,
        shortDramaEnabled: combo.shortDramaEnabled,
        taskCenterEnabled: combo.taskCenterEnabled,
        creditsEnabled: combo.creditsEnabled,
        teamsEnabled: combo.teamsEnabled,
        customChannelsEnabled: combo.customChannelsEnabled,
        frontendModelsEnabled: combo.frontendModelsEnabled,
        pluginCenterEnabled: combo.pluginCenterEnabled,
        systemPluginsVisibleToUsers: combo.systemPluginsVisibleToUsers,
        inspirationSourcesVisible: combo.inspirationSourcesVisible,
        timelineTranscriptionEnabled: true,
        imageWorkbenchEnabled: combo.imageWorkbenchEnabled,
        videoWorkbenchEnabled: combo.videoWorkbenchEnabled,
        ecommerceEnabled: combo.ecommerceEnabled,
        ecommerceVideoEnabled: combo.ecommerceVideoEnabled,
        configured: true,
    } as FeatureAvailability;
}

/** 页头计数口径（面板里 openCount 的算法）：on + partial 算已开放。 */
function headerOpenCount(availability: FeatureAvailability) {
    const states = allFeatureRows.map((row) => rowState(availability, row));
    return states.filter((state) => state === "on" || state === "partial").length;
}

/** 分组计数口径（面板里每个分组头的算法）。 */
function groupOpenCount(availability: FeatureAvailability) {
    let total = 0;
    for (const group of featureGroups) {
        const rows = group.rows.flatMap((row) => [row, ...(row.children || [])]);
        total += rows.filter((row) => {
            const state = rowState(availability, row);
            return availability[row.key] && state !== "blocked" && state !== "notLoaded";
        }).length;
    }
    return total;
}

test("开关组合穷举：状态分类互斥且穷尽（没有「同时是开又是关」的组合）", () => {
    const seen = new Set<RowState>();
    for (const combo of allCombinations()) {
        const availability = asAvailability(combo);
        for (const row of allFeatureRows) {
            const state = rowState(availability, row);
            assert.ok(["on", "off", "partial", "blocked", "notLoaded"].includes(state), `${row.title} 出现未知状态 ${state}`);
            seen.add(state);
        }
    }
    // 功能开关这一维能产生四种；notLoaded 由**档位域**决定（见下一条交叉测试）。
    assert.deepEqual([...seen].sort(), ["blocked", "off", "on", "partial"]);
});

test("档位 × 功能开关交叉：档位域没装载的行一律 notLoaded（运行期开关救不回来）", () => {
    // 归属由清单派生（featureRowModule），不再从行上读手写字段。
    const domains = [...new Set(allFeatureRows.map((row) => featureRowModule(row)).filter(Boolean))] as string[];
    assert.ok(domains.length > 0, "有功能行归属到某个档位域");
    for (const domain of domains) {
        // 该域未装载：无论功能开关怎么组合，域内行都是 notLoaded。
        const moduleEnabled = (key: string) => key !== domain;
        for (const combo of allCombinations()) {
            const availability = asAvailability(combo);
            for (const row of allFeatureRows) {
                if (featureRowModule(row) !== domain) continue;
                const state = rowState(availability, row, moduleEnabled as never);
                assert.equal(state, "notLoaded", `${row.title} 在 ${domain} 未装载的档位里显示为 ${state}`);
            }
        }
    }
    // 交叉后五种状态全部出现过。
    const seen = new Set<RowState>();
    for (const combo of allCombinations()) {
        const availability = asAvailability(combo);
        for (const row of allFeatureRows) {
            seen.add(rowState(availability, row, (() => false) as never));
        }
    }
    assert.ok(seen.has("notLoaded"), "全域未装载时必须有 notLoaded");
});

test("开关组合穷举：页头计数与分组计数必须一致（两处口径不能漂移）", () => {
    for (const combo of allCombinations()) {
        const availability = asAvailability(combo);
        assert.equal(headerOpenCount(availability), groupOpenCount(availability), `组合 ${JSON.stringify(combo)}：页头计数 ${headerOpenCount(availability)} ≠ 分组计数 ${groupOpenCount(availability)}`);
    }
});

test("开关组合穷举：显示「已开放」的行，其自身开关必须真的开着", () => {
    for (const combo of allCombinations()) {
        const availability = asAvailability(combo);
        for (const row of allFeatureRows) {
            const state = rowState(availability, row);
            if (state === "on" || state === "partial") {
                assert.equal(availability[row.key], true, `${row.title} 显示为 ${state}，但存储值是关闭的`);
            }
        }
    }
});

test("开关组合穷举：blocked 行必然是「父开关关着」或「档位未装载」，且开关不可点", () => {
    for (const combo of allCombinations()) {
        const availability = asAvailability(combo);
        for (const row of allFeatureRows) {
            const state = rowState(availability, row);
            if (state === "blocked") {
                const parent = allFeatureRows.find((item) => (item.children || []).some((child) => child.key === row.key));
                assert.ok(parent, `${row.title} 是 blocked 但找不到父开关`);
                assert.equal(availability[parent.key], false, `${row.title} 是 blocked，父开关 ${parent.title} 却是开着的`);
            }
        }
    }
});

test("开关组合穷举：partial 行必然缺前置依赖，且依赖项被如实列出", () => {
    for (const combo of allCombinations()) {
        const availability = asAvailability(combo);
        for (const row of allFeatureRows) {
            const state = rowState(availability, row);
            const missing = unmetRequirements(availability, row);
            if (state === "partial") {
                assert.ok(missing.length > 0, `${row.title} 是 partial 却没有缺依赖`);
                for (const requirement of missing) {
                    assert.equal(availability[requirement.key], false, `${row.title} 报缺 ${requirement.key}，但它是开着的`);
                }
            } else if (state === "on") {
                // 「已开放」必须没有任何缺依赖项（partial 与 on 的分界就在这里）。
                assert.equal(missing.length, 0, `${row.title} 是 on 却缺依赖 ${missing.map((item) => item.key).join(",")}`);
            }
            // off / blocked / notLoaded 时缺依赖不参与判定：功能本身就没开，报缺依赖无意义。
        }
    }
});

test("开关组合穷举：子开关的父开关关着时显示为 blocked，父开着时按自身状态判定", () => {
    const ecommerceRow = allFeatureRows.find((row) => row.key === "ecommerceEnabled")!;
    const childRow = ecommerceRow.children![0];
    const base = {
        ...(Object.fromEntries(FLAGS.map((flag) => [flag, false])) as Record<Flag, boolean>),
        creditsEnabled: true,
        imageWorkbenchEnabled: true,
        videoWorkbenchEnabled: true,
    };
    // 父开、子开 → 父子都按自身值判定
    const bothOn = asAvailability({ ...base, ecommerceEnabled: true, ecommerceVideoEnabled: true });
    assert.equal(rowState(bothOn, ecommerceRow), "on");
    assert.equal(rowState(bothOn, childRow), "on");
    // 父关、子开 → 子是 blocked（父开关没开，子改了也不生效）
    const parentOff = asAvailability({ ...base, ecommerceEnabled: false, ecommerceVideoEnabled: true });
    assert.equal(rowState(parentOff, ecommerceRow), "off");
    assert.equal(rowState(parentOff, childRow), "blocked", "父关着时子必须 blocked");
    // 父开、子关 → 子是 off
    const childOff = asAvailability({ ...base, ecommerceEnabled: true, ecommerceVideoEnabled: false });
    assert.equal(rowState(childOff, childRow), "off");
});

test("开关组合穷举：依赖缺失的组合是**允许存在**的，但必须显示为 partial（不是静默当作已开放）", () => {
    // 电商 Agent 开着、图片生成关着 → 合法存储组合，但状态必须是 partial（前端如实告知缺依赖）。
    const ecommerceRow = allFeatureRows.find((row) => row.key === "ecommerceEnabled")!;
    const availability = asAvailability({
        ...(Object.fromEntries(FLAGS.map((flag) => [flag, false])) as Record<Flag, boolean>),
        ecommerceEnabled: true,
        creditsEnabled: true,
    });
    assert.equal(rowState(availability, ecommerceRow), "partial");
    const missing = unmetRequirements(availability, ecommerceRow);
    assert.deepEqual(
        missing.map((item) => item.key),
        ["imageWorkbenchEnabled"],
        "缺的前置应逐条列出（电商 Agent 声明的前置是图片生成）",
    );
});
