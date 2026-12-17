#!/usr/bin/env node
/*
# reuse-check: none
出处说明（确实没有现成工具，故声明 none）：已逐个核对仓库 scripts/ 下的判据脚本与 web/test/ 下的守卫测试——
verify-deploy-profile-chunks.mjs 判的是「被关域入口残留 = 0」，verify-personal-hooks.mjs 判的是「个人档位的门控挂件」，
verify-feature-flag-runtime.mjs 判的是运行期 flag 的读写链路，web/test/feature-flag-combinations.test.ts 穷举 13 个 flag 的组合：
没有一个比对「清单里的能力声明 ↔ 功能开放面板的开关行」。
面板是 .tsx（Node 不能 import），事实只能从源码文本抽取（既有先例 web/test/deploy-profile-single-source.test.ts:102）。
→ 判据内容是新的；形态沿用仓库既有判据脚本（node + 只读文件扫描 + 环境变量开关）。
（标记写在块注释里：门禁按行首 `# reuse-check:` 匹配，而 `#` 在 JS 里不是注释语法。）
*/
/**
 * 插件能力声明对账：插件清单（唯一事实源）↔ 功能开放面板（派生视图）。
 *
 * 清单里每个插件声明两段能力：
 *   - contributes.capabilities —— 我提供什么能力（带 feature = 开关型，不带 = 装配型）；
 *   - requires.capabilities   —— 我需要什么能力（只有能力 id，提供方由声明推出）。
 * 「哪个开关归哪个插件」只在清单里声明一次（contributes.capabilities[].feature），
 * 生成器把它导出成 DEPLOY_CAPABILITY_OWNERS（web/src/lib/deploy-modules.generated.ts），
 * 面板与本脚本都读那份生成物 —— 面板不再手写第二份归属（03-R4）。
 * 两者漂移时按清单改，脚本要指名是哪个 flag、该改哪一侧。
 *
 * 判定五条：
 *   ① 面板行带 module 的每个 flag，其提供方插件必须声明一条带该 feature 的能力；
 *   ② 清单声明的每个 feature 必须是面板可编辑开关，且面板把该开关归给声明它的插件；
 *   ③ 能力 id 全局唯一；
 *   ④ requires.capabilities 的每条能力有且只有一个提供方（0 个 = MISSING_PROVIDER，多个 = AMBIGUOUS_PROVIDER）；
 *   ⑤ 装配型能力不得带 feature；每份清单至少声明一条能力。
 *
 * 抽取失配不许静默：面板行抽不出来 / 生成物里的归属表抽不出来，一律报 CAPABILITY_MISMATCH（红），
 * 不许当成「没有提供方」放过——那会造出假绿。
 *
 * 用法：node scripts/verify-plugin-capabilities.mjs
 * 环境门：CANVAS_PLUGIN_CAPABILITIES=0 时打印 SKIP 并以 0 退出（默认跑）。
 *
 * 末行固定：PLUGIN_CAPABILITIES_OK plugins=<n> capabilities=<n>
 *           PLUGIN_CAPABILITIES_FAIL <失败条数> 条
 * 失败以非零退出。
 */
import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { loadPluginRegistry } from "./plugin-registry.mjs";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const PANEL_SOURCE = "web/src/pages/admin/components/feature-availability-panel.tsx";
const GENERATED_SOURCE = "web/src/lib/deploy-modules.generated.ts";

// 环境门必须排在读仓库文件之前：没开环境的机器上不该先崩在「读不到文件」上。
if (process.env.CANVAS_PLUGIN_CAPABILITIES === "0") {
    console.log("SKIP: CANVAS_PLUGIN_CAPABILITIES=0，跳过插件能力声明对账。");
    process.exit(0);
}

const failures = [];

/** 记一条失败：code 是机器可读的判据编号，message 要指名改哪一侧。 */
function fail(code, message) {
    failures.push(`${code} ${message}`);
}

/**
 * 从面板源码抽出行表：key → module（该开关归哪个插件；没有 module 的是核心能力）。
 *
 * 先摘掉 `requires: [{ key: "...", effect: "..." }]`——那是「行依赖哪个前置」的声明，
 * 不是行本身；不摘的话 key 会被当成行抽出来，配对就错了。
 *
 * 03-R4 起「行归哪个插件」不再手写在面板里（面板手写第二份 = 两份事实源，改一处忘另一处就漂），
 * 而是从生成物 DEPLOY_CAPABILITY_OWNERS 派生 ⇒ 归属从那份生成物读，行表只负责抽「有哪些行」。
 */
function readPanelRows(source, owners) {
    const withoutRequires = source.replace(/requires:\s*\[[^\]]*\]/g, "requires: []");
    const keyMatches = [...withoutRequires.matchAll(/key:\s*"([^"]+)"/g)];
    return keyMatches.map((match) => ({ key: match[1], module: owners[match[1]] ?? "" }));
}

/**
 * 读生成物里的「能力（开关）→ 拥有它的插件」映射。
 *
 * 这份映射由清单的 contributes.capabilities[].feature 派生（生成器写出），
 * 是「哪个开关归哪个插件」的唯一声明处。
 */
function readCapabilityOwners(generated) {
    const block = /export const DEPLOY_CAPABILITY_OWNERS = \{([\s\S]*?)\} as const;/.exec(generated);
    if (!block) return null;
    const owners = {};
    for (const match of block[1].matchAll(/(\w+):\s*"([^"]+)"/g)) {
        owners[match[1]] = match[2];
    }
    return owners;
}

/** 从面板源码抽可编辑开关名单（editableFeatureKeys）。 */
function readEditableFeatureKeys(source) {
    const block = /const\s+editableFeatureKeys[^=]*=\s*\[([\s\S]*?)\]/.exec(source);
    if (!block) return [];
    return [...block[1].matchAll(/"([^"]+)"/g)].map((match) => match[1]);
}

function main() {
    const registry = loadPluginRegistry(ROOT);
    const panel = readFileSync(path.join(ROOT, PANEL_SOURCE), "utf8");
    const generated = readFileSync(path.join(ROOT, GENERATED_SOURCE), "utf8");
    const owners = readCapabilityOwners(generated);
    // 抽取失配 = 判据本身失效：必须红，不许当成「没有提供方」放过。
    if (!owners) {
        fail("CAPABILITY_MISMATCH", `从 ${GENERATED_SOURCE} 抽不出 DEPLOY_CAPABILITY_OWNERS（抽取失配，判据失效）`);
    }
    const panelRows = readPanelRows(panel, owners ?? {});
    const editableKeys = new Set(readEditableFeatureKeys(panel));

    if (panelRows.length === 0) {
        fail("CAPABILITY_MISMATCH", `从 ${PANEL_SOURCE} 抽不出任何功能行（抽取失配，判据失效）`);
    }
    if (editableKeys.size === 0) {
        fail("CAPABILITY_MISMATCH", `从 ${PANEL_SOURCE} 抽不出 editableFeatureKeys 名单（抽取失配，判据失效）`);
    }

    // 能力 id → 提供方插件列表。
    const providers = new Map();
    for (const plugin of registry.plugins) {
        for (const capability of plugin.capabilities) {
            providers.set(capability.id, [...(providers.get(capability.id) || []), plugin.id]);
        }
    }

    // ① 面板行带 module 的每个 flag，提供方插件必须声明一条带该 feature 的能力。
    for (const row of panelRows) {
        if (!row.module) continue;
        const provider = registry.byId.get(row.module);
        if (!provider) {
            fail("CAPABILITY_MISMATCH", `面板行 ${row.key} 指向模块 ${row.module}，清单里没有这个插件 → 改面板`);
            continue;
        }
        if (!provider.capabilities.some((capability) => capability.feature === row.key)) {
            fail("CAPABILITY_MISMATCH", `面板行 ${row.key}（模块 ${row.module}）在清单里没有对应的能力声明（缺一条 feature=${row.key} 的能力）→ 改清单 ${provider.id}/manifest.json`);
        }
    }

    // ② 清单声明的每个 feature 必须是面板可编辑开关，且面板把该开关归给声明它的插件。
    for (const plugin of registry.plugins) {
        for (const capability of plugin.capabilities) {
            if (!capability.feature) continue;
            if (!editableKeys.has(capability.feature)) {
                fail("CAPABILITY_MISMATCH", `清单 ${plugin.id} 的能力 ${capability.id} 绑了 ${capability.feature}，它不在面板的可编辑开关名单里 → 改清单`);
                continue;
            }
            const row = panelRows.find((item) => item.key === capability.feature);
            if (!row) {
                fail("CAPABILITY_MISMATCH", `清单 ${plugin.id} 的能力 ${capability.id} 绑了 ${capability.feature}，面板里抽不到这个开关行 → 改面板`);
                continue;
            }
            if (!row.module) {
                fail("CAPABILITY_MISMATCH", `清单 ${plugin.id} 的能力 ${capability.id} 绑了 ${capability.feature}，它是核心能力（面板行没有 module），不许被插件认领 → 改清单`);
                continue;
            }
            if (row.module !== plugin.id) {
                fail("CAPABILITY_MISMATCH", `清单 ${plugin.id} 的能力 ${capability.id} 绑了 ${capability.feature}，面板把这个开关归给 ${row.module} → 改面板（module: "${plugin.id}"）`);
            }
        }
    }

    // ③ 能力 id 全局唯一。
    for (const [capabilityId, owners] of providers) {
        if (owners.length > 1) {
            fail("DUPLICATE_CAPABILITY", `能力 id ${capabilityId} 被多个插件声明：${owners.join("、")} → 改清单（能力 id 必须全局唯一）`);
        }
    }

    // ④ requires 的每条能力必须有且只有一个提供方。
    for (const plugin of registry.plugins) {
        for (const capabilityId of plugin.requiresCapabilities) {
            const owners = providers.get(capabilityId) || [];
            if (owners.length === 0) {
                fail("MISSING_PROVIDER", `插件 ${plugin.id} 需要能力 ${capabilityId}，清单里没有提供方（核心能力不进 requires.capabilities）→ 改清单`);
            } else if (owners.length > 1) {
                fail("AMBIGUOUS_PROVIDER", `插件 ${plugin.id} 需要能力 ${capabilityId}，提供方不唯一：${owners.join("、")} → 改清单（先定一个提供方）`);
            }
        }
    }

    // ⑤ 装配型能力不得带 feature（装配型插件 = 面板里没有开关行的插件）；每份清单至少声明一条能力。
    for (const plugin of registry.plugins) {
        if (plugin.capabilities.length === 0) {
            fail("CAPABILITY_MISMATCH", `清单 ${plugin.id} 没有声明任何能力（每份清单至少声明一条）→ 改清单`);
        }
        if (panelRows.some((row) => row.module === plugin.id)) continue;
        for (const capability of plugin.capabilities) {
            if (capability.feature) {
                fail("CAPABILITY_MISMATCH", `插件 ${plugin.id}（装配型，面板没有它的开关行）的能力 ${capability.id} 带了 feature ${capability.feature}：装配型能力不得带 feature → 改清单`);
            }
        }
    }

    if (failures.length > 0) {
        for (const failure of failures) console.error(`[verify-plugin-capabilities] ${failure}`);
        console.log(`PLUGIN_CAPABILITIES_FAIL ${failures.length} 条`);
        process.exit(1);
    }

    const capabilityCount = registry.plugins.reduce((total, plugin) => total + plugin.capabilities.length, 0);
    console.log(`PLUGIN_CAPABILITIES_OK plugins=${registry.plugins.length} capabilities=${capabilityCount}`);
}

try {
    main();
} catch (error) {
    console.error(`[verify-plugin-capabilities] CAPABILITY_MISMATCH 判据自身跑不起来：${error.message}`);
    console.log("PLUGIN_CAPABILITIES_FAIL 1 条");
    process.exit(1);
}
