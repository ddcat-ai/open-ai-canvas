// 02-03：画布核心不得静态依赖短剧域的模块。
// 判据分工：本文件验源码形态（判定口径与 scripts/verify-deploy-profile-chunks.mjs 的 importForms() 相同：
// 静态值 import、import type 类型边、动态 import 三种形态都算边，只查静态 import 会漏掉残留类型边）；
// 产物里 chunk 是否真缺席由判据脚本的 personal 构建判定。
//
// 域源码可达数（与判据脚本的同名计数同口径）：核心源码沿 import 图能走到的被关域源文件数。
// 静态值 import、裸 import、require、未被档位闸保护的动态 import 都算活边；
// 被档位闸条件展开保护的死分支（导入方带该域档位常量 + 该 specifier 只有动态形态）不算可达。
// 判据脚本的那一版还要多一条「目标不在 personal 产物清单里」，那是构建期事实，源码级守卫拿不到；
// 两把尺子在这一条上不等价，但方向一致：源码级可达数为 0 是构建级可达数为 0 的必要条件。
//
// 扩展方式（02-04 / 02-10 等后续票）：在 DOMAINS 里加一条域规则（gate 常量、目录、前缀、显式路径、排除项），
// 把该域点名的核心文件加进 OWNED_FILES，其余断言自动覆盖新域。
import assert from "node:assert/strict";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, posix, relative } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import { loadPluginRegistry } from "../../scripts/plugin-registry.mjs";

const SRC_ROOT = fileURLToPath(new URL("../src", import.meta.url));
const REPO_ROOT = fileURLToPath(new URL("../..", import.meta.url));
const MAX_DEPTH = 12;
const MAX_FILES = 4000;

type DomainRule = {
    /** 域 key，也是产物清单里的模块名。 */
    key: string;
    /** 构建期档位常量：文件里出现它才算 gate 站点。 */
    gate: string;
    /** 域目录前缀（相对 web/src）。 */
    dirs: string[];
    /** 文件名或目录名的域前缀。 */
    namePrefixes: string[];
    /** 逐个点名的显式路径清单：登记「不在域目录里、也不带域前缀」的域文件。最具体，优先于前两类。 */
    paths: string[];
    /** 路径 token 撞域名但归属另有其域的显式排除项。 */
    exclusions: string[];
};

// 域规则从插件清单读（deploy/plugins/*/manifest.json 是唯一事实源）：
// 清单里的 contributes.sourcePaths 给出目录/前缀/显式路径，contributes.exclusions 给出排除项，
// gate 常量由域 key 派生（__M_<大写 id>）并与 web/vite.config.ts 的 define 交叉核对。
// 只收业务插件（kind: feature）：核心插件（kind: core-plugin）随部署常驻，
// 没有「关档即不装配」这层语义，也就没有档位常量与被关域残留判定——
// 与 scripts/plugin-registry.mjs 的 loadDomainRules 同一口径（两把尺子读同一份规则）。
const REGISTRY = loadPluginRegistry(REPO_ROOT);
const DOMAINS: DomainRule[] = REGISTRY.plugins
    .filter((plugin) => plugin.kind === "feature")
    .map((plugin) => ({
        key: plugin.id,
        gate: `__M_${plugin.id.toUpperCase()}__`,
        dirs: plugin.sourcePaths.dirs.map((dir) => dir.replace(/^src\//, "")),
        namePrefixes: plugin.sourcePaths.namePrefixes,
        paths: plugin.sourcePaths.paths.map((rel) => rel.replace(/^src\//, "")),
        exclusions: plugin.exclusions.map((exclusion) => exclusion.prefix.replace(/^src\//, "")),
    }));

/** 本票点名的核心文件：逐个断言，缺一个文件都要红。 */
const OWNED_FILES = [
    // 路由表 gate 站点：按档位常量条件展开域页面（被关域整条省略 key）。
    // 它是「核心引用域」的合法形态，但必须被点名——无主边即红的检测靠清单完整。
    "lib/workspace-route-modules.ts",
    "components/canvas/canvas-cloud-agent-panel.tsx",
    "components/canvas/canvas-drama-adopt-modal.tsx",
    "components/canvas/canvas-drama-sidebar.tsx",
    "hooks/use-workspace-document-title.ts",
    "lib/canvas/canvas-short-drama-api.ts",
    "lib/canvas/canvas-short-drama-cast.ts",
    "lib/canvas/canvas-short-drama-contract.ts",
    "lib/canvas/canvas-short-drama-nodes.ts",
    "pages/canvas/project.tsx",
    "pages/canvas/use-canvas-drama.ts",
    "pages/canvas/use-canvas-previs.ts",
    "router.tsx",
    "themes/longying-ink/index.ts",
    // 02-10：团队组的核心侧文件。团队域原先寄居的 team-query-keys.ts 已整体迁到核心，
    // 迁出的落点（space-contract / space-domain）与三个跨组共享文件一并点名。
    "components/layout/workspace-sidebar-nav.tsx",
    "components/layout/workspace-top-bar.tsx",
    "hooks/use-space-credit-overview.ts",
    "hooks/use-wallet-balance.ts",
    "layouts/user-layout.tsx",
    "lib/space-domain.ts",
    "lib/space-contract.ts",
    "lib/workspace-routes.ts",
    "pages/assets/index.tsx",
    "pages/create/index.tsx",
    "pages/settings/profile-pane.tsx",
    // 02-04：流量组的核心侧文件。流量域的装配点（采集器安装、埋点上报）都改走核心网关
    // @/lib/workspace-traffic，网关本身也点名——它是核心触达流量域的唯一入口。
    "application.tsx",
    "welcome-application.tsx",
    "lib/workspace-traffic.ts",
    "pages/canvas/index.tsx",
    "pages/canvas/use-canvas-project-lifecycle.ts",
    "pages/create/creation-recent-canvases.tsx",
    // 灵感域 feed 半的核心侧文件：功能开放页按档位常量条件展开「灵感上新」行
    // （__M_INSPIRATION__ 门控的 lazy import）。core 半（lib/inspirations/）常驻，不在此列。
    "pages/admin/components/feature-availability-panel.tsx",
    // 档位门控的界面模块 lib：灵感 feed 半的门控 import 在这里（面板只负责渲染），
    // 它是「核心引用域」的核心侧文件，必须被点名。
    "lib/deploy-gated-modules.ts",
    // 02-04：方舟组的核心侧文件。域的客户端与设置页分栏改走核心网关 @/lib/workspace-ark，
    // 认证角标的纯派生规则归属重划到核心 @/lib/asset-certification（域内实现仍留域内）。
    "lib/workspace-ark.ts",
    "lib/asset-certification.ts",
    "components/canvas/canvas-node-generation.ts",
    "components/canvas/canvas-node.tsx",
    "hooks/use-ark-library-reconcile.ts",
    "pages/assets/asset-library-cards.tsx",
    "pages/assets/asset-library-panels.tsx",
    "pages/settings/index.tsx",
];

function listSourceFiles(dir: string, depth = 0, out: string[] = []): string[] {
    if (depth > MAX_DEPTH || out.length >= MAX_FILES) return out;
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
        if (out.length >= MAX_FILES) break;
        const full = join(dir, entry.name);
        if (entry.isDirectory()) {
            if (["node_modules", "test", "tests", "__tests__"].includes(entry.name)) continue;
            listSourceFiles(full, depth + 1, out);
        } else if (/\.(ts|tsx)$/.test(entry.name) && !/\.test\.(ts|tsx)$/.test(entry.name)) {
            out.push(full);
        }
    }
    return out;
}

const sourceFiles = listSourceFiles(SRC_ROOT);
const relOf = (file: string) => relative(SRC_ROOT, file).split("\\").join("/");
const fileSet = new Set(sourceFiles.map(relOf));

/** 与判据脚本同口径：显式路径清单最具体，目录其次，文件名再次，最后目录名。 */
function domainOf(rel: string): DomainRule | null {
    for (const rule of DOMAINS) {
        if (rule.exclusions.some((prefix) => rel.startsWith(prefix))) continue;
        if (rule.paths.some((path) => rel === path)) return rule;
    }
    for (const rule of DOMAINS) {
        if (rule.exclusions.some((prefix) => rel.startsWith(prefix))) continue;
        if (rule.dirs.some((dir) => rel.startsWith(dir))) return rule;
    }
    for (const rule of DOMAINS) {
        if (rule.exclusions.some((prefix) => rel.startsWith(prefix))) continue;
        const base = rel
            .split("/")
            .pop()!
            .replace(/\.(tsx?|css)$/, "");
        if (rule.namePrefixes.some((prefix) => base.startsWith(prefix))) return rule;
    }
    for (const rule of DOMAINS) {
        if (rule.exclusions.some((prefix) => rel.startsWith(prefix))) continue;
        const segments = rel.split("/");
        if (rule.namePrefixes.some((prefix) => segments.slice(0, -1).some((segment) => segment.startsWith(prefix)))) return rule;
    }
    return null;
}

const IMPORT_PATTERNS = [/\bfrom\s*["']([^"'\n]+)["']/g, /\bimport\s*["']([^"'\n]+)["']/g, /\bimport\s*\(\s*["']([^"'\n]+)["']\s*\)/g, /\brequire\s*\(\s*["']([^"'\n]+)["']\s*\)/g];
const RESOLVE_SUFFIXES = ["", ".ts", ".tsx", ".css", "/index.ts", "/index.tsx"];

function resolveSpecifier(fromRel: string, spec: string) {
    let base: string;
    if (spec.startsWith("@/")) base = spec.slice(2);
    else if (spec.startsWith("./") || spec.startsWith("../")) base = posix.join(posix.dirname(fromRel), spec);
    else return null;
    for (const suffix of RESOLVE_SUFFIXES) {
        const candidate = base + suffix;
        if (fileSet.has(candidate)) return candidate;
    }
    return null;
}

/** 与判据脚本 importForms() 同口径：三种形态都记录，谁出现都要判。 */
function importForms(code: string, spec: string) {
    const escaped = spec.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    const quoted = new RegExp(`["']${escaped}["']`, "g");
    const forms = { dynamic: false, staticValue: false, typeOnly: false };
    let match: RegExpExecArray | null;
    while ((match = quoted.exec(code)) !== null) {
        const before = code.slice(Math.max(0, match.index - 400), match.index);
        const stmt = before.slice(before.lastIndexOf(";") + 1);
        if (/\bimport\s*\(\s*$/.test(stmt)) forms.dynamic = true;
        else if (/\brequire\s*\(\s*$/.test(stmt)) forms.staticValue = true;
        else if (/\bfrom\s*$/.test(stmt)) {
            if (/\b(?:import|export)\s+type\s/.test(stmt)) forms.typeOnly = true;
            else if (/\b(?:import|export)\b/.test(stmt)) forms.staticValue = true;
        } else if (/\bimport\s*$/.test(stmt)) forms.staticValue = true;
    }
    return forms;
}

type Edge = {
    core: string;
    target: string;
    /** 目标所属域规则；目标不是域文件时为 null（可达数要走完整 import 图，用得上）。 */
    rule: DomainRule | null;
    domain: string | null;
    dynamic: boolean;
    staticValue: boolean;
    typeOnly: boolean;
    gateSite: boolean;
};

/** 全部 import 边（源文件是不是域文件都收：可达数要沿完整 import 图走）。 */
function collectGraph(): Edge[] {
    const edges: Edge[] = [];
    for (const file of sourceFiles) {
        const core = relOf(file);
        const code = readFileSync(file, "utf8");
        const specs = new Set<string>();
        for (const pattern of IMPORT_PATTERNS) {
            pattern.lastIndex = 0;
            let match: RegExpExecArray | null;
            while ((match = pattern.exec(code)) !== null) specs.add(match[1]);
        }
        for (const spec of specs) {
            const target = resolveSpecifier(core, spec);
            if (!target) continue;
            const rule = domainOf(target);
            const forms = rule ? importForms(code, spec) : { dynamic: false, staticValue: false, typeOnly: false };
            edges.push({
                core,
                target,
                rule,
                domain: rule ? rule.key : null,
                dynamic: forms.dynamic,
                staticValue: forms.staticValue,
                typeOnly: forms.typeOnly,
                gateSite: rule ? code.includes(rule.gate) : false,
            });
        }
    }
    return edges;
}

const graph = collectGraph();
/** 核心文件指向被关域模块的全部 import 边（动态与静态都收；域内部互引不算核心依赖）。 */
const edges = graph.filter((edge) => edge.rule !== null && domainOf(edge.core) === null);

/**
 * 域源码可达数（与判据脚本同口径）：核心源码沿 import 图能走到的被关域源文件。
 * 活边判据：静态值 import、裸 import、require、未被档位闸保护的动态 import 都算活边；
 * 被档位闸条件展开保护的死分支（导入方是该域 gate 站点 + 该 specifier 只有动态形态）不算可达。
 */
function reachableDomainFiles(): Map<string, string[]> {
    const reachable = new Map<string, string[]>();
    const bySource = new Map<string, Edge[]>();
    for (const edge of graph) {
        const bucket = bySource.get(edge.core) ?? [];
        bucket.push(edge);
        bySource.set(edge.core, bucket);
    }
    const visited = new Set<string>();
    const queue: string[] = [];
    for (const file of sourceFiles) {
        const core = relOf(file);
        if (domainOf(core)) continue;
        visited.add(core);
        queue.push(core);
    }
    while (queue.length > 0) {
        const core = queue.shift()!;
        for (const edge of bySource.get(core) ?? []) {
            if (visited.has(edge.target)) continue;
            if (edge.rule) {
                const deadBranch = edge.gateSite && edge.dynamic && !edge.staticValue;
                if (deadBranch) continue; // 死分支：域关闭时不装载，既不可达也不往下走
                const bucket = reachable.get(edge.rule.key) ?? [];
                bucket.push(edge.target);
                reachable.set(edge.rule.key, bucket);
            }
            visited.add(edge.target);
            queue.push(edge.target);
        }
    }
    return reachable;
}

const reachableByDomain = reachableDomainFiles();

/** 计数边：静态值 import 或类型边——判据脚本会把它们算进 CORE_DEPS。 */
function countedEdges(list: Edge[]) {
    return list.filter((edge) => edge.staticValue || edge.typeOnly || !edge.dynamic);
}

test("守卫自身跑起来了：扫描到核心源码且点名文件都存在", () => {
    assert.ok(sourceFiles.length > 0, "没有扫描到任何源码，守卫等于没跑");
    assert.ok(OWNED_FILES.length > 0, "点名文件清单为空，守卫等于没跑");
    for (const owned of OWNED_FILES) {
        assert.ok(fileSet.has(owned), `点名文件不存在：${owned}`);
    }
    assert.ok(edges.length > 0, "核心源码里一条域 import 都没扫到，扫描口径坏了");
});

for (const rule of DOMAINS) {
    test(`${rule.key} 域：核心没有静态或类型依赖被关域模块`, () => {
        const counted = countedEdges(edges.filter((edge) => edge.domain === rule.key));
        assert.deepEqual(
            counted.map((edge) => `${edge.core} -> ${edge.target}`),
            [],
            "核心对被关域只允许被 gate 的动态 import；静态值 import 与类型边都会进 CORE_DEPS",
        );
    });

    test(`${rule.key} 域：域源码可达数为 0（核心沿 import 图够不到该域任何源文件）`, () => {
        assert.deepEqual((reachableByDomain.get(rule.key) ?? []).slice().sort(), [], "核心沿 import 图能走到该域的源文件：这些文件在 personal 档位下仍会被核心装载");
    });

    for (const owned of OWNED_FILES) {
        test(`${rule.key} 域：${owned} 不再静态依赖被关域模块`, () => {
            const own = edges.filter((edge) => edge.core === owned && edge.domain === rule.key);
            for (const edge of own) {
                assert.ok(edge.dynamic, `${edge.target} 必须是动态 import 形态`);
                assert.ok(!edge.staticValue, `${edge.target} 不能同时有静态值 import`);
                assert.ok(!edge.typeOnly, `${edge.target} 不能同时有 import type 类型边`);
                assert.ok(edge.gateSite, `${owned} 引用 ${edge.target} 时必须带 ${rule.gate} 档位常量`);
            }
        });
    }
}

test("域源码可达数：全域加起来是 0", () => {
    const all = [...reachableByDomain.entries()].flatMap(([key, files]) => files.map((file) => `${key}:${file}`));
    assert.deepEqual(all.sort(), [], "personal 档位下核心源码仍够得到被关域的源文件");
});

test("被关域的动态 import 站点都带档位常量", () => {
    for (const edge of edges.filter((item) => item.dynamic)) {
        assert.ok(edge.gateSite, `${edge.core} 里的动态 import ${edge.target} 没有 ${edge.domain} 档位常量`);
    }
});

test("每条核心 → 域的边，其核心侧文件都在点名清单里（无主边即红）", () => {
    // 票据所有权以「判据输出的边」为准，不是以票面清单为准：边的核心侧文件若不在点名清单里，
    // 说明这条边没有主人——那一组永远清不到 0，而票面检查全绿。
    // 点名清单的语义 = 「引用过域的核心文件全集」，不只包含被某张票改过的那些。
    const owned = new Set(OWNED_FILES);
    const unowned = [...new Set(edges.map((edge) => edge.core))].filter((core) => !owned.has(core)).sort();
    assert.deepEqual(unowned, [], `有边但没有票负责的核心文件：${unowned.join("、")}`);
});

test("两把尺子读同一份域规则：判据脚本与守卫都从插件清单读，没有第二份手写规则表", () => {
    // 判据脚本与本守卫曾各维护一份手写规则表（域规则漂移的根源）。现在两边都读
    // scripts/plugin-registry.mjs（唯一事实源），本断言守住「不再出现第二份手写表」。
    const scriptSource = readFileSync(join(REPO_ROOT, "scripts", "verify-deploy-profile-chunks.mjs"), "utf8");
    assert.match(scriptSource, /loadPluginRegistry/, "判据脚本必须从共享清单读取器读域规则");
    assert.doesNotMatch(scriptSource, /namePrefixes:\s*\[/, "判据脚本不得再手写域规则表（namePrefixes 只能来自清单）");
    assert.doesNotMatch(scriptSource, /prefix:\s*"/, "判据脚本不得再手写排除项表（排除项只能来自清单）");

    // 核心插件不进域规则：它随部署常驻，没有「关档即不装配」的语义，
    // 也就没有档位常量（web/vite.config.ts 里没有它的 define）与被关域残留判定。
    for (const plugin of REGISTRY.plugins.filter((item) => item.kind === "core-plugin")) {
        assert.ok(!DOMAINS.some((rule) => rule.key === plugin.id), `核心插件 ${plugin.id} 不该出现在域规则里`);
    }

    // 守卫自己的规则也来自清单：逐条与清单核对（清单改了、守卫没跟上 → 红）。
    for (const rule of DOMAINS) {
        const plugin = REGISTRY.byId.get(rule.key);
        assert.ok(plugin, `插件清单里没有域 ${rule.key}`);
        assert.deepEqual(
            rule.dirs.map((dir) => `src/${dir}`),
            plugin.sourcePaths.dirs,
            `域 ${rule.key} 的 dirs 与插件清单不一致`,
        );
        assert.deepEqual(rule.namePrefixes, plugin.sourcePaths.namePrefixes, `域 ${rule.key} 的 namePrefixes 与插件清单不一致`);
        assert.deepEqual(
            rule.paths.map((rel) => `src/${rel}`),
            plugin.sourcePaths.paths,
            `域 ${rule.key} 的 paths 与插件清单不一致`,
        );
        assert.deepEqual(
            rule.exclusions.map((exclusion) => `src/${exclusion}`),
            plugin.exclusions.map((exclusion) => exclusion.prefix),
            `域 ${rule.key} 的排除项与插件清单不一致`,
        );
        assert.equal(rule.gate, `__M_${rule.key.toUpperCase()}__`, `域 ${rule.key} 的档位常量与约定不符`);
    }
});

test("点名文件清单里的文件都还在（文件被删掉也要红）", () => {
    for (const owned of OWNED_FILES) {
        const full = join(SRC_ROOT, owned);
        assert.ok(statSync(full).isFile(), `点名文件缺失：${owned}`);
    }
});
