#!/usr/bin/env node
/*
# reuse-check: none
出处说明（确实没有现成工具，故声明 none）：已逐个核对仓库 scripts/ 下的判据脚本与 .github/workflows/quality.yml 的既有步骤——
没有任何一个比对「我们与上游线共同祖先」的文件差集，也没有把删除登记成受维护者控制的登记表：
verify-deploy-profile-chunks.mjs 判的是被关域入口残留、verify-deploy-profile-generated.mjs 判的是生成物与档位逐字一致、
verify-dockerfile-copy-paths.mjs 判的是镜像 COPY 源路径存在、verify-judge-script-gates.mjs 判的是判据脚本自身。
本脚本要判的是「相对基准线被删掉的文件是否都在 deploy/removals.json 登记」——没有现成工具可抄。
（标记写在块注释里：门禁按行首 `# reuse-check:` 匹配，而 `#` 在 JS 里不是注释语法。）
*/
/**
 * 删除登记门禁：相对**基准线**被删掉的文件，必须在 deploy/removals.json 的 removals 段有登记项。
 *
 * 基准线 = 我们与上游线的**共同祖先**（git merge-base HEAD <上游参考线>），
 * 不是上游的当前 tip：上游 tip 比我们多两天提交，直接比 tip 会把「我们还没合上游」
 * 误判成几百条删除（实测 763 条 vs 真实 2 条）。
 *
 * 上游参考线的解析顺序：环境变量 YINGCE_UPSTREAM_REF → 仓库既有的只读参考线
 * refs/remotes/854771076/main → 都没有就 SKIP 退出 0（判据要能区分「没跑过」与
 * 「跑过且通过」；CI 里由工作流先 fetch 再设这个变量，fetch 失败是工作流自己红）。
 *
 * 登记表是维护者的控制权：本脚本只读、不写。加条目是人工动作。
 *
 * 末行：REMOVAL_OK / REMOVAL_FAIL；--self-test 跑负例（自检红 = 自检通过）。
 */
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const ROOT = resolve(fileURLToPath(new URL(".", import.meta.url)), "..");

/** 环境门：没有上游参考线就 SKIP（判据没跑过 ≠ 判据通过）。 */
function skip() {
    console.log("SKIP: 没有上游参考线（设 YINGCE_UPSTREAM_REF，或仓库里有 refs/remotes/854771076/main）；本次未判定。");
    process.exit(0);
}

function git(args, cwd = ROOT) {
    return execFileSync("git", args, { cwd, encoding: "utf8", maxBuffer: 128 * 1024 * 1024 }).trim();
}

/**
 * 上游参考线：环境变量 → 仓库既有的只读参考线 → 空（空 = SKIP）。
 * 不新增远端、不改远端名：仓库既有的参考线已经指向同一个上游仓库。
 */
export function resolveUpstreamRef() {
    const explicit = (process.env.YINGCE_UPSTREAM_REF || "").trim();
    if (explicit) return explicit;
    try {
        git(["rev-parse", "--verify", "--quiet", "refs/remotes/854771076/main"]);
        return "refs/remotes/854771076/main";
    } catch {
        return "";
    }
}

/** 我们与上游线的共同祖先：基准不是上游 tip（见文件头）。 */
export function mergeBaseWith(ref) {
    const base = git(["merge-base", "HEAD", ref]);
    if (!base) throw new Error(`取不到 HEAD 与 ${ref} 的共同祖先（浅克隆？CI 里要先补齐历史）`);
    return base;
}

/** 登记表（维护者的控制权：脚本只读，不写）。 */
export function readRemovalRegistry(root = ROOT) {
    const file = join(root, "deploy", "removals.json");
    if (!existsSync(file)) throw new Error(`找不到登记表：${file}`);
    const parsed = JSON.parse(readFileSync(file, "utf8"));
    return {
        removals: Array.isArray(parsed.removals) ? parsed.removals : [],
        renames: Array.isArray(parsed.renames) ? parsed.renames : [],
    };
}

/** 基准树的文件清单。 */
function listTreeFiles(ref) {
    const output = git(["-c", "core.quotepath=false", "ls-tree", "-r", "--name-only", ref]);
    return output ? output.split("\n").filter(Boolean) : [];
}

/**
 * 基准线 → 当前提交之间的删除差集。
 * **重命名感知**：文件被搬到别处（改名）是加法不是删除，不算「删了既有功能」。
 * quotepath 关掉，否则中文路径会被 git 转义成八进制（跟登记表对不上）。
 */
function listDeletedFiles(base) {
    const output = git(["-c", "core.quotepath=false", "diff", "--diff-filter=D", "--name-only", base, "HEAD"]);
    return output ? output.split("\n").filter(Boolean) : [];
}

/** 当前工作区的已跟踪文件（索引里有、盘上已经没了的未提交删除单独算）。 */
function listCurrentFiles(root = ROOT) {
    const output = git(["-c", "core.quotepath=false", "ls-files"], root);
    const files = new Set();
    const missing = [];
    for (const path of output.split("\n").filter(Boolean)) {
        if (existsSync(join(root, path))) files.add(path);
        else missing.push(path);
    }
    return { files, missing };
}

/**
 * 判定：相对基准线被删掉的文件必须都在 removals 段登记；登记表不许说谎；登记项不许是空壳。
 * @returns {{ problems: string[], hints: string[], removed: number }}
 */
export function checkRemovals({ baseFiles, deletedFiles, currentFiles, registry }) {
    const problems = [];
    const hints = [];
    const baseSet = new Set(baseFiles);
    const deletedSet = new Set(deletedFiles);

    // 枚举自检：基准树的文件清单为空 = 抽取失配（不许静默变成「什么都没删」）。
    if (baseSet.size === 0) {
        problems.push("REMOVAL_ENUM_EMPTY 基准树的文件清单枚举为空（抽取失配，不能当成「什么都没删」）");
    }

    // 登记项质量门（两段同规则）：reason / rollback 不得为空——
    // 否则「加一条空登记」就能把门禁架空（renames 段尤其危险：它本身是放宽判定的通道）。
    for (const [segment, entries] of [
        ["removals", registry.removals],
        ["renames", registry.renames],
    ]) {
        for (const entry of entries) {
            const path = String(entry.path || "").trim();
            if (!path) problems.push(`REMOVAL_REGISTRY_INVALID ${segment} 段有条目缺少 path`);
            if (!String(entry.reason || "").trim()) problems.push(`REMOVAL_REGISTRY_INVALID ${segment} 段的 ${path || "(无 path)"} 缺少 reason（登记要写清为什么删）`);
            if (!String(entry.rollback || "").trim()) problems.push(`REMOVAL_REGISTRY_INVALID ${segment} 段的 ${path || "(无 path)"} 缺少 rollback（登记要写清怎么回滚）`);
        }
    }

    // 逐条差集：被删掉的文件必须在 removals 段有登记项。
    const registered = new Map(registry.removals.map((entry) => [entry.path, entry]));
    for (const path of deletedSet) {
        if (!registered.has(path)) {
            problems.push(`REMOVAL_NOT_REGISTERED ${path}（相对基准线被删了，但没在 deploy/removals.json 的 removals 段登记）`);
        }
    }

    for (const entry of registry.removals) {
        const path = String(entry.path || "").trim();
        // 登记说它被删了，但它还在 → 登记表不许说谎。
        if (currentFiles.has(path)) {
            problems.push(`REMOVAL_STALE ${path}（登记说它被删了，但它还在）`);
            continue;
        }
        // 不再对应任何差集的条目只提示不判红：上游推进后差集会自然缩小，
        // 硬判红就是逼人反复改登记表。
        if (!deletedSet.has(path)) {
            hints.push(`REMOVAL_ENTRY_UNMATCHED ${path}（当前差集里没有这一条，登记项可能已过时）`);
        }
    }

    return { problems, hints, removed: deletedSet.size };
}

/** 递归列目录下的文件（自检夹具用）。 */
function listFilesIn(dir, prefix = "") {
    const files = [];
    for (const name of readdirSync(dir)) {
        const full = join(dir, name);
        const rel = prefix ? `${prefix}/${name}` : name;
        if (statSync(full).isDirectory()) files.push(...listFilesIn(full, rel));
        else files.push(rel);
    }
    return files;
}

/** 自检：在临时目录里造「未登记的删除」，判定必须把它判红。 */
function selfTest() {
    const dir = mkdtempSync(join(tmpdir(), "yingce-removal-self-test-"));
    try {
        const base = join(dir, "base");
        const current = join(dir, "current");
        mkdirSync(base, { recursive: true });
        mkdirSync(current, { recursive: true });
        writeFileSync(join(base, "kept.txt"), "base");
        writeFileSync(join(base, "gone.txt"), "base");
        writeFileSync(join(current, "kept.txt"), "current");
        const baseFiles = listFilesIn(base);
        const currentFiles = new Set(listFilesIn(current));

        const unregistered = checkRemovals({ baseFiles, deletedFiles: ["gone.txt"], currentFiles, registry: { removals: [], renames: [] } });
        if (!unregistered.problems.some((problem) => problem.startsWith("REMOVAL_NOT_REGISTERED"))) {
            console.error("REMOVAL_SELF_TEST_FAIL 未登记的删除没有被判红");
            process.exit(1);
        }

        const registered = checkRemovals({
            baseFiles,
            deletedFiles: ["gone.txt"],
            currentFiles,
            registry: { removals: [{ path: "gone.txt", reason: "自检夹具", rollback: "自检夹具：恢复该文件" }], renames: [] },
        });
        if (registered.problems.length > 0) {
            console.error("REMOVAL_SELF_TEST_FAIL 登记之后仍被判红：" + registered.problems.join("；"));
            process.exit(1);
        }

        console.log("REMOVAL_SELF_TEST_OK 未登记的删除会红、登记之后放行");
    } finally {
        rmSync(dir, { recursive: true, force: true });
    }
}

function main() {
    if (process.argv.includes("--self-test")) {
        selfTest();
        return;
    }
    const ref = resolveUpstreamRef();
    if (!ref) skip();
    try {
        const base = mergeBaseWith(ref);
        const baseFiles = listTreeFiles(base);
        const current = listCurrentFiles();
        // 删除差集 = 基准线到当前提交的删除（重命名感知）+ 工作区里未提交就删掉的文件。
        const deletedFiles = [...new Set([...listDeletedFiles(base), ...current.missing])];
        const registry = readRemovalRegistry();
        const { problems, hints, removed } = checkRemovals({ baseFiles, deletedFiles, currentFiles: current.files, registry });
        for (const hint of hints) console.log(`[verify-no-silent-removal] ${hint}`);
        if (problems.length > 0) {
            for (const problem of problems) console.error(`[verify-no-silent-removal] ${problem}`);
            console.log(`REMOVAL_FAIL ${problems.length} 条`);
            process.exit(1);
        }
        console.log(`REMOVAL_OK removed=${removed} registered=${registry.removals.length}`);
    } catch (error) {
        console.error(`[verify-no-silent-removal] 判据自身跑不起来：${error instanceof Error ? error.message : error}`);
        console.log("REMOVAL_FAIL 判据自身跑不起来");
        process.exit(1);
    }
}

// 作为模块被另一个判据脚本 import 时不跑判定（共用的是下面的辅助函数）。
if (process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url) {
    main();
}
