#!/usr/bin/env node
/*
# reuse-check: none
出处说明（确实没有现成工具，故声明 none）：已检索仓库 scripts/ 与 backend/cmd/deploy-profile/——
后端生成器用 Go 读同一批 manifest（那是构建期路径，不能被 Node 脚本复用）；
判据脚本 verify-deploy-profile-chunks.mjs 与前端守卫测试 deploy-profile-core-deps.test.ts 各自
维护了一份**手写**的域规则表（DOMAIN_RULES / EXCLUSIONS / domains）——本模块把「读清单」这件事
收敛成一处，让这三方读同一份事实（域规则不再抄三遍）。
（标记写在块注释里：门禁按行首 `# reuse-check:` 匹配，而 `#` 在 JS 里不是注释语法。）
*/
/**
 * 插件清单读取器：`deploy/plugins/<id>/manifest.json` 是插件（域）事实的唯一来源。
 *
 * 清单里声明：我是谁（id / kind / name / description）、我依赖谁（dependencies）、
 * 我提供什么能力（contributes.capabilities）、我需要什么能力（requires.capabilities）、
 * 我包含哪些源码（contributes.sourcePaths）、哪些路径不算我的（contributes.exclusions）、
 * 我拥有哪些域（contributes.domains）。
 *
 * 能力条目有两种形态（说的是**能力条目**，与清单的 kind 无关）：
 *   - 开关型：带 feature，绑回既有运行期开关 key（可热切）；
 *   - 装配型：不带 feature，只随档位装载。
 *
 * 读方：
 *   - backend/cmd/deploy-profile（Go，构建期生成模块表）
 *   - scripts/verify-deploy-profile-chunks.mjs（判据：被关域入口残留 = 0）
 *   - scripts/measure-deploy-profile-sizes.mjs（矩阵：逐域体积与残留）
 *   - scripts/verify-plugin-capabilities.mjs（判据：清单能力声明与面板开关对账）
 *   - web/test/deploy-profile-core-deps.test.ts（守卫：core → 域的边只能是门控动态 import）
 */
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";

const PLUGIN_DIR = join("deploy", "plugins");
const ALLOWED_KINDS = new Set(["feature", "core-plugin"]);

/**
 * 读插件清单全量视图。
 *
 * 两类插件，两种语义（清单的 kind 划分，不是新造的机制）：
 *   - kind: feature      —— 业务插件：占**档位模块位**（档位档案逐个 true/false、关档即不装配）。
 *   - kind: core-plugin  —— 核心插件：随部署常驻，不占档位模块位（可切换性在运行期）。
 * 所以这里对外给两套 id 集合：keys（档位模块）与 pluginIds（全部插件），
 * 调用方不必各自按目录名猜哪个是哪个。
 *
 * @param {string} repoRoot 仓库根目录
 * @returns {{ plugins: Array<object>, byId: Map<string, object>, keys: string[], pluginIds: string[] }}
 */
export function loadPluginRegistry(repoRoot) {
    const dir = join(repoRoot, PLUGIN_DIR);
    // 用 statSync 判目录而不是 readdirSync 的 withFileTypes：不同 Node 版本返回的对象形状不一致
    // （22.x 的某些构建返回的条目没有 isDir 方法），statSync 的判定在所有版本上一致。
    const entries = readdirSync(dir);
    const plugins = [];
    const byId = new Map();
    for (const name of entries) {
        if (!statSync(join(dir, name)).isDirectory()) continue;
        const rel = join(PLUGIN_DIR, name, "manifest.json");
        const manifest = JSON.parse(readFileSync(join(repoRoot, rel), "utf8"));
        if (!manifest.id) throw new Error(`${rel} 缺少 id`);
        if (manifest.id !== name) {
            throw new Error(`${rel} 的 id 是 ${manifest.id}，与目录名 ${name} 不一致`);
        }
        if (!String(manifest.apiVersion || "").startsWith("yingce.plugin/")) {
            throw new Error(`${rel} 的 apiVersion 是 ${manifest.apiVersion}，应为 yingce.plugin/vN`);
        }
        if (!ALLOWED_KINDS.has(manifest.kind)) {
            throw new Error(`${rel} 的 kind 是 ${manifest.kind}，只允许 feature 或 core-plugin`);
        }
        if (byId.has(manifest.id)) throw new Error(`插件 id ${manifest.id} 重复`);
        const contributes = manifest.contributes || {};
        const sourcePaths = contributes.sourcePaths || { dirs: [], namePrefixes: [], paths: [] };
        const plugin = {
            id: manifest.id,
            kind: manifest.kind,
            name: manifest.name || manifest.id,
            dependencies: (manifest.dependencies || []).map((dep) =>
                typeof dep === "string" ? { id: dep, optional: false } : { id: dep.id, optional: Boolean(dep.optional) },
            ),
            capabilities: readCapabilities(rel, contributes.capabilities),
            requiresCapabilities: readRequires(rel, manifest.requires),
            sourcePaths: {
                dirs: sourcePaths.dirs || [],
                namePrefixes: sourcePaths.namePrefixes || [],
                paths: sourcePaths.paths || [],
            },
            exclusions: contributes.exclusions || [],
            domains: contributes.domains || [],
        };
        plugins.push(plugin);
        byId.set(plugin.id, plugin);
    }
    if (plugins.length === 0) throw new Error(`${PLUGIN_DIR} 下没有任何插件清单`);
    plugins.sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
    // 档位模块位只给业务插件（kind: feature）：核心插件随部署常驻，不进档位档案与模块表。
    const keys = plugins.filter((plugin) => plugin.kind === "feature").map((plugin) => plugin.id);
    return { plugins, byId, keys, pluginIds: plugins.map((plugin) => plugin.id) };
}

/**
 * 读清单里的能力声明（contributes.capabilities）。
 * 每条能力：id（稳定标识）+ 可选的 feature（绑回既有运行期开关 key）。
 * feature 为空串 = 装配型能力（没有运行期开关，只随档位装载）。
 * @param {string} rel 清单相对路径（报错时指明是哪份清单）
 * @param {unknown} raw 清单里的 contributes.capabilities 原始值
 * @returns {Array<{ id: string, feature: string }>}
 */
function readCapabilities(rel, raw) {
    const list = Array.isArray(raw) ? raw : [];
    const seen = new Set();
    return list.map((cap, index) => {
        const id = typeof cap?.id === "string" ? cap.id.trim() : "";
        if (!id) throw new Error(`${rel} 的第 ${index + 1} 条能力缺少 id`);
        if (seen.has(id)) throw new Error(`${rel} 的能力 id ${id} 重复`);
        seen.add(id);
        const feature = typeof cap?.feature === "string" ? cap.feature.trim() : "";
        return { id, feature };
    });
}

/**
 * 读清单里的能力需求（requires.capabilities）：只有能力 id，没有提供方。
 * 没有插件提供方的能力（核心能力）不进这里——构建期只建模插件依赖。
 * @param {string} rel 清单相对路径（报错时指明是哪份清单）
 * @param {unknown} raw 清单里的 requires 原始值
 * @returns {string[]}
 */
function readRequires(rel, raw) {
    const list = Array.isArray(raw?.capabilities) ? raw.capabilities : [];
    return list.map((id, index) => {
        if (typeof id !== "string" || !id.trim()) throw new Error(`${rel} 的 requires.capabilities 第 ${index + 1} 条不是能力 id`);
        return id.trim();
    });
}

/**
 * 域规则表：域 key → 源码归属判定（目录前缀 / 文件名域前缀 / 显式路径清单 / 排除项）。
 * 形状与判据脚本、守卫测试原先各自手写的那份一致，只是数据来源换成清单。
 *
 * 只收业务插件（kind: feature）：核心插件随部署常驻、没有可关档的域归属，
 * 也不占档位模块位——一处过滤，判据脚本与矩阵脚本自动只含业务插件。
 * @param {string} repoRoot 仓库根目录
 */
export function loadDomainRules(repoRoot) {
    const { plugins } = loadPluginRegistry(repoRoot);
    const rules = {};
    for (const plugin of plugins) {
        if (plugin.kind !== "feature") continue;
        rules[plugin.id] = {
            dirs: plugin.sourcePaths.dirs,
            namePrefixes: plugin.sourcePaths.namePrefixes,
            paths: plugin.sourcePaths.paths,
            exclusions: plugin.exclusions,
        };
    }
    return rules;
}
