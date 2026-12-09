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

const SRC_ROOT = fileURLToPath(new URL("../src", import.meta.url));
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

const DOMAINS: DomainRule[] = [
    {
        key: "drama",
        gate: "__M_DRAMA__",
        dirs: ["pages/projects/"],
        namePrefixes: ["drama"],
        // i18n 区域文案目录属核心 i18n 设施（裁决见 .planning/02-CONTEXT.md D-29）。
        exclusions: ["i18n/messages/areas/drama/"],
        paths: [],
    },
    {
        key: "teams",
        gate: "__M_TEAMS__",
        dirs: [],
        // 团队域的判定跟判据仪器同口径：文件名或目录名以 team 开头即属域内。
        namePrefixes: ["team"],
        exclusions: [],
        paths: [],
    },
    {
        key: "traffic",
        gate: "__M_TRAFFIC__",
        dirs: [],
        // 访问统计域的判定跟判据仪器同口径：文件名以 traffic / site-traffic 开头即属域内。
        namePrefixes: ["traffic", "site-traffic"],
        exclusions: [],
        paths: [],
    },
    {
        key: "ark",
        gate: "__M_ARK__",
        dirs: [],
        // 方舟域的判定跟判据仪器同口径：文件名以 ark 开头即属域内。
        namePrefixes: ["ark"],
        exclusions: [],
        paths: [],
    },
    {
        key: "inspiration",
        gate: "__M_INSPIRATION__",
        // 灵感域的可摘半：灵感大厅页面 + 它的专属 store / service（B4 归属裁决）。
        // core 半 lib/inspirations/ 任何档位都装，**不**登记进来——登记了会把创作页打断。
        dirs: ["pages/inspirations/"],
        namePrefixes: ["inspiration-feed", "inspirationFeed"],
        exclusions: [],
        paths: ["stores/use-inspiration-store.ts", "services/inspiration-catalog.ts"],
    },
];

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

test("两把尺子的排除项同源：判据脚本与守卫对同一个域的排除项必须一致", () => {
    // 判据脚本（scripts/verify-deploy-profile-chunks.mjs）与本守卫各维护一份域规则与排除项。
    // 排除项会把边从计数里拿掉 —— 两边漂移就意味着「判据说没有、守卫说有」或反过来，
    // 而没有任何检查会发现。守卫覆盖到的域，排除项必须逐字一致。
    const scriptSource = readFileSync(join(SRC_ROOT, "..", "..", "scripts", "verify-deploy-profile-chunks.mjs"), "utf8");
    const scriptExclusions = new Map<string, string[]>();
    for (const match of scriptSource.matchAll(/prefix:\s*"([^"]+)"[\s\S]*?module:\s*"([^"]+)"/g)) {
        const list = scriptExclusions.get(match[2]) ?? [];
        list.push(match[1]);
        scriptExclusions.set(match[2], list);
    }
    // 守卫的路径相对 web/src，脚本的相对仓库根 —— 统一到仓库根再比。
    const repoRelative = (path: string) => (path.startsWith("src/") ? path : `src/${path}`);
    // 域规则本身（dirs / namePrefixes / paths）也要比：漂移会让两把尺子对「谁是域文件」的判断不同。
    // 规则可能跨多行（prettier 会把长规则拆开），所以按「`key: {` 起到 `},` 止」收集。
    const scriptRules = new Map<string, { dirs: string[]; namePrefixes: string[]; paths: string[] }>();
    const rulesBlock = scriptSource.slice(scriptSource.indexOf("const DOMAIN_RULES = {"));
    let currentKey = "";
    let currentBody = "";
    for (const line of rulesBlock.split("\n")) {
        if (!currentKey) {
            const start = line.match(/^\s*(\w+):\s*\{(.*)\r?$/);
            if (!start) continue;
            currentKey = start[1];
            currentBody = start[2];
            // 单行规则在这一行就闭合；跨行规则靠下面的 `},` 收尾。
            if (/\},?\s*$/.test(currentBody)) {
                const list = (field: string) => {
                    const hit = currentBody.match(new RegExp(`${field}:\\s*\\[([^\\]]*)\\]`));
                    return hit ? [...hit[1].matchAll(/"([^"]*)"/g)].map((item) => item[1]) : [];
                };
                scriptRules.set(currentKey, { dirs: list("dirs"), namePrefixes: list("namePrefixes"), paths: list("paths") });
                currentKey = "";
                currentBody = "";
            }
            continue;
        }
        currentBody += "\n" + line;
        if (/^\s*\},?\s*\r?$/.test(line)) {
            const list = (field: string) => {
                const hit = currentBody.match(new RegExp(`${field}:\\s*\\[([^\\]]*)\\]`));
                return hit ? [...hit[1].matchAll(/"([^"]*)"/g)].map((item) => item[1]) : [];
            };
            scriptRules.set(currentKey, { dirs: list("dirs"), namePrefixes: list("namePrefixes"), paths: list("paths") });
            currentKey = "";
            currentBody = "";
        }
    }
    for (const rule of DOMAINS) {
        const expected = (scriptExclusions.get(rule.key) ?? []).map(repoRelative).sort();
        assert.deepEqual(rule.exclusions.map(repoRelative).sort(), expected, `域 ${rule.key} 的排除项与判据脚本不一致：守卫 ${JSON.stringify(rule.exclusions)} vs 脚本 ${JSON.stringify(expected)}`);
        const scriptRule = scriptRules.get(rule.key);
        assert.ok(scriptRule, `判据脚本里没有域 ${rule.key} 的规则`);
        assert.deepEqual(rule.dirs.map(repoRelative), scriptRule.dirs, `域 ${rule.key} 的 dirs 与判据脚本不一致`);
        assert.deepEqual(rule.namePrefixes, scriptRule.namePrefixes, `域 ${rule.key} 的 namePrefixes 与判据脚本不一致`);
        assert.deepEqual(rule.paths.map(repoRelative), scriptRule.paths, `域 ${rule.key} 的 paths 与判据脚本不一致`);
        assert.equal(rule.gate, `__M_${rule.key.toUpperCase()}__`, `域 ${rule.key} 的档位常量与约定不符`);
    }
});

test("点名文件清单里的文件都还在（文件被删掉也要红）", () => {
    for (const owned of OWNED_FILES) {
        const full = join(SRC_ROOT, owned);
        assert.ok(statSync(full).isFile(), `点名文件缺失：${owned}`);
    }
});
