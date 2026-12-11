#!/usr/bin/env node
/*
# reuse-check: none
出处说明（确实没有现成工具，故声明 none）：已逐个核对仓库 scripts/ 下的判据脚本与 .github/workflows/quality.yml 的既有步骤——
没有任何一个把「默认档位（full）的功能集合」与上游逐项对账：verify-deploy-profile-generated.mjs 判的是生成物与档位档案逐字一致
（档案里把某个域改成 false 它照样绿）、verify-deploy-profile-chunks.mjs 判的是被关域入口残留、verify-no-silent-removal.mjs（本仓另一门禁）
判的是文件删除登记，都不覆盖「默认档位全开 + 上游入口不缺失 + 默认执行体是 pi」这三条。
本脚本要判的是默认部署对上游无感——没有现成工具可抄。
（标记写在块注释里：门禁按行首 `# reuse-check:` 匹配，而 `#` 在 JS 里不是注释语法。）
*/
/**
 * 默认档位对上游无感门禁：三条断言，缺一条都不算这道门。
 *
 *   A. 默认档位必须全开：deploy/profiles/full.json 的 modules 里每个 key 都必须是 true。
 *      生成期不拦这个（validateModules 只要求「恰好登记每个 key」，值可以是 false），
 *      所以「把某个域悄悄关掉」目前没有任何机制会报红 —— 这正是本断言补上的洞。
 *   B. 上游入口不得缺失：用**同一段枚举代码**在两棵树上跑，比较用户看得见的入口集合
 *      （前端路由 path / 管理台导航项 path / 后端 handler 注册的路径字面量）。
 *      上游有而我们没有的 → 缺失判红（登记过的重命名不算缺失）；我们多出来的 → 只提示
 *      （新增是加法，与「默认执行体保持 pi 是加法」同一条原则）。
 *   C. 默认执行体是 pi：读**签入生成物**里的 defaultExecutionBody 字段
 *      （字段名由 03-03 单点固定；读生成物而不是源码正则，因为生成物是唯一被逐字对账的落点）。
 *
 * 基准线 = 我们与上游线的共同祖先（merge-base），不是上游 tip：上游 tip 会把「我们还没合上游」
 * 误判成几百条删除。枚举自检：基准枚举为空、或两棵树形状明显不对应 → 判红
 * （否则「抽取失配」会静默变成「基线为空 → 全算新增 → 只提示」）。
 *
 * 末行：PARITY_OK / PARITY_FAIL；--self-test 跑负例（自检红 = 自检通过）。
 */
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve, sep } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

import { mergeBaseWith, readRemovalRegistry, resolveUpstreamRef } from "./verify-no-silent-removal.mjs";

const ROOT = resolve(fileURLToPath(new URL(".", import.meta.url)), "..");

/** 环境门：没有上游参考线就 SKIP（判据没跑过 ≠ 判据通过）。 */
function skip() {
    console.log("SKIP: 没有上游参考线（设 YINGCE_UPSTREAM_REF，或仓库里有 refs/remotes/854771076/main）；本次未判定。");
    process.exit(0);
}

/**
 * 用户看得见的入口集合：前端路由 path + 管理台导航项 path + 后端 handler 注册的路径字面量。
 * 两棵树用同一段代码跑——抽取口径变了就会在枚举自检里露出来。
 */
export function enumerateEntries(treeRoot) {
    const routes = new Set();
    const nav = new Set();
    const backend = new Set();

    const routerFile = join(treeRoot, "web", "src", "router.tsx");
    if (existsSync(routerFile)) {
        const source = readFileSync(routerFile, "utf8");
        for (const match of source.matchAll(/path:\s*"([^"]+)"/g)) routes.add(match[1]);
    }

    const navFile = join(treeRoot, "web", "src", "pages", "admin", "components", "admin-shell.tsx");
    if (existsSync(navFile)) {
        const source = readFileSync(navFile, "utf8");
        for (const match of source.matchAll(/path:\s*"(\/admin\/[^"]*)"/g)) nav.add(match[1]);
    }

    const handlerDir = join(treeRoot, "backend", "internal", "handler");
    if (existsSync(handlerDir)) {
        for (const file of listGoFiles(handlerDir)) {
            const source = readFileSync(file, "utf8");
            for (const match of source.matchAll(/\.(?:GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|Any|Handle)\("([^"]*)"/g)) backend.add(match[1]);
        }
    }

    return { routes, nav, backend };
}

/** 目录下的 .go 文件（不含测试文件：测试里的注册调用不是对外入口）。 */
function listGoFiles(dir) {
    const files = [];
    for (const name of readdirSync(dir)) {
        const full = join(dir, name);
        if (statSync(full).isDirectory()) files.push(...listGoFiles(full));
        else if (name.endsWith(".go") && !name.endsWith("_test.go")) files.push(full);
    }
    return files;
}

/** 断言 A：默认档位必须全开。 */
export function checkDefaultProfile(profile) {
    const problems = [];
    for (const [key, value] of Object.entries(profile?.modules || {})) {
        if (value !== true) {
            problems.push(`FEATURE_PARITY_MISMATCH 默认档位 full 的 ${key} 是 ${value}：默认档位必须全开（关掉等于默认部署下线该域，而用户看不出任何变化）`);
        }
    }
    if (!profile || !profile.modules || Object.keys(profile.modules).length === 0) {
        problems.push("FEATURE_PARITY_MISMATCH 默认档位档案里没有 modules（抽取失配）");
    }
    return problems;
}

/** 断言 B：上游入口不得缺失（缺失判红、新增只提示）。 */
export function checkEntries({ baseline, current, registry }) {
    const problems = [];
    const hints = [];
    const renamed = new Map(registry.renames.map((entry) => [entry.path, entry.renamedTo]));
    const categories = [
        ["前端路由", baseline.routes, current.routes],
        ["管理台导航", baseline.nav, current.nav],
        ["后端路径", baseline.backend, current.backend],
    ];
    for (const [label, baseSet, currentSet] of categories) {
        // 枚举自检：基准为空 = 抽取失配；两棵树形状明显不对应 = 有一棵树的抽取坏了。
        if (baseSet.size === 0) problems.push(`FEATURE_PARITY_MISMATCH ${label} 的基准枚举为空（抽取失配，不能当成「上游没有入口」）`);
        if (currentSet.size === 0) problems.push(`FEATURE_PARITY_MISMATCH ${label} 的当前枚举为空（抽取失配）`);
        if (baseSet.size > 0 && (currentSet.size < baseSet.size / 2 || currentSet.size > baseSet.size * 2)) {
            problems.push(`FEATURE_PARITY_MISMATCH ${label} 的两棵树枚举形状不对应（基准 ${baseSet.size} / 当前 ${currentSet.size}）`);
        }
        for (const path of baseSet) {
            if (currentSet.has(path)) continue;
            const renamedTo = renamed.get(path);
            if (renamedTo && currentSet.has(renamedTo)) {
                hints.push(`${label} 的 ${path} 已登记为重命名（→ ${renamedTo}），不算缺失`);
                continue;
            }
            problems.push(`FEATURE_PARITY_MISMATCH ${label} 缺失 ${path}（上游有、我们没有；若是重命名，请登记在 deploy/removals.json 的 renames 段）`);
        }
        for (const path of currentSet) {
            if (!baseSet.has(path)) hints.push(`${label} 新增 ${path}（新增是加法，不判红）`);
        }
    }
    return { problems, hints };
}

/** 断言 C：默认执行体是 pi（读签入生成物，不是源码正则）。 */
export function checkDefaultExecutionBody(value) {
    if (value !== "pi") {
        return [`FEATURE_PARITY_MISMATCH 生成物里的默认执行体是 ${value}，必须是 pi（上游既有行为：请求未点名执行体时跑的就是 pi）`];
    }
    return [];
}

/** 读签入生成物里的 defaultExecutionBody。 */
function readGeneratedDefaultExecutionBody(root = ROOT) {
    const file = join(root, "web", "src", "lib", "deploy-modules.generated.ts");
    if (!existsSync(file)) throw new Error(`找不到生成物：${file}`);
    const source = readFileSync(file, "utf8");
    const match = /defaultExecutionBody:\s*"([^"]*)"/.exec(source);
    if (!match) throw new Error(`生成物里没有 defaultExecutionBody 字段：${file}`);
    return match[1];
}

/**
 * 把基准树落到临时目录（同一段枚举代码在两棵树上跑）。
 * 用 git 自己的 read-tree + checkout-index 展开，不依赖 tar：Windows 上 Git Bash 的 tar
 * 会把 "C:\..." 当成远端主机路径而失败。
 */
function materializeBaseline(ref, dir) {
    const tree = join(dir, "tree");
    mkdirSync(tree, { recursive: true });
    const prefix = tree.split("\\").join("/") + "/";
    const env = { ...process.env, GIT_INDEX_FILE: join(dir, "baseline.index") };
    execFileSync("git", ["read-tree", ref], { cwd: ROOT, env, stdio: ["ignore", "ignore", "inherit"] });
    execFileSync("git", ["checkout-index", "-a", `--prefix=${prefix}`], { cwd: ROOT, env, stdio: ["ignore", "ignore", "inherit"] });
    return tree;
}

/** 自检：在临时目录里造两种坏情形，判定必须把它们都判红。 */
function selfTest() {
    const dir = mkdtempSync(join(tmpdir(), "yingce-parity-self-test-"));
    try {
        // 坏情形一：默认档位里有一个域被关掉。
        const profileProblems = checkDefaultProfile({ profile: "full", modules: { drama: true, ecommerce: false } });
        if (!profileProblems.some((problem) => problem.includes("FEATURE_PARITY_MISMATCH"))) {
            console.error("PARITY_SELF_TEST_FAIL 默认档位被关掉一个域没有被判红");
            process.exit(1);
        }

        // 坏情形二：上游有、我们没有的入口。
        const base = writeFakeTree(join(dir, "base"), ["/admin/only-upstream"]);
        const current = writeFakeTree(join(dir, "current"), []);
        const missing = checkEntries({ baseline: enumerateEntries(base), current: enumerateEntries(current), registry: { renames: [] } });
        if (!missing.problems.some((problem) => problem.includes("FEATURE_PARITY_MISMATCH"))) {
            console.error("PARITY_SELF_TEST_FAIL 上游入口缺失没有被判红");
            process.exit(1);
        }

        // 坏情形三：默认执行体不是 pi。
        const runtimeProblems = checkDefaultExecutionBody("dramagon");
        if (runtimeProblems.length === 0) {
            console.error("PARITY_SELF_TEST_FAIL 默认执行体不是 pi 却没有判红");
            process.exit(1);
        }

        // 反向自检：默认执行体是 pi 时不得判红。
        if (checkDefaultExecutionBody("pi").length > 0) {
            console.error("PARITY_SELF_TEST_FAIL 默认执行体是 pi 却判红");
            process.exit(1);
        }

        console.log("PARITY_SELF_TEST_OK 默认档位被关域 / 上游入口缺失 / 默认执行体不是 pi 三种坏情形都会红");
    } finally {
        rmSync(dir, { recursive: true, force: true });
    }
}

/** 造一棵只有路由项的假树（自检夹具）。 */
function writeFakeTree(dir, routePaths) {
    mkdirSync(join(dir, "web", "src"), { recursive: true });
    mkdirSync(join(dir, "web", "src", "pages", "admin", "components"), { recursive: true });
    mkdirSync(join(dir, "backend", "internal", "handler"), { recursive: true });
    writeFileSync(join(dir, "web", "src", "router.tsx"), routePaths.map((path) => `    { path: "${path}", element: null },`).join("\n"));
    writeFileSync(join(dir, "web", "src", "pages", "admin", "components", "admin-shell.tsx"), "");
    writeFileSync(join(dir, "backend", "internal", "handler", "stub.go"), "package handler\n");
    return dir;
}

function main() {
    if (process.argv.includes("--self-test")) {
        selfTest();
        return;
    }
    const ref = resolveUpstreamRef();
    if (!ref) skip();
    const problems = [];
    const hints = [];
    let base = "";
    let dir = "";
    try {
        base = mergeBaseWith(ref);
        dir = mkdtempSync(join(tmpdir(), "yingce-parity-"));
        const baselineTree = materializeBaseline(base, dir);

        // 断言 A：默认档位必须全开。
        const profile = JSON.parse(readFileSync(join(ROOT, "deploy", "profiles", "full.json"), "utf8"));
        problems.push(...checkDefaultProfile(profile));

        // 断言 B：上游入口不得缺失（缺失判红、新增只提示）。
        const registry = readRemovalRegistry();
        const entries = checkEntries({ baseline: enumerateEntries(baselineTree), current: enumerateEntries(ROOT), registry });
        problems.push(...entries.problems);
        hints.push(...entries.hints);

        // 断言 C：默认执行体是 pi。
        problems.push(...checkDefaultExecutionBody(readGeneratedDefaultExecutionBody()));

        for (const hint of hints) console.log(`[verify-default-profile-parity] ${hint}`);
        if (problems.length > 0) {
            for (const problem of problems) console.error(`[verify-default-profile-parity] ${problem}`);
            console.log(`PARITY_FAIL ${problems.length} 条`);
            process.exit(1);
        }
        console.log(`PARITY_OK base=${base.slice(0, 8)} routes=${enumerateEntries(ROOT).routes.size} nav=${enumerateEntries(ROOT).nav.size} backend=${enumerateEntries(ROOT).backend.size}`);
    } catch (error) {
        console.error(`[verify-default-profile-parity] 判据自身跑不起来：${error instanceof Error ? error.message : error}`);
        console.log("PARITY_FAIL 判据自身跑不起来");
        process.exit(1);
    } finally {
        if (dir) rmSync(dir, { recursive: true, force: true });
    }
}

// 作为模块被 import 时不跑判定（否则 import 就会连带执行门禁，
// 上游参考线缺失时 skip() 还会把调用方的进程带走）。
if (process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url) {
    main();
}
