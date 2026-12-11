#!/usr/bin/env node
/**
 * 按部署档位产出该档位的包：一条命令 = 重跑生成器 + 前端构建 + 后端构建。
 *
 *   node scripts/build-deploy-profile.mjs                          # 缺省 full
 *   node scripts/build-deploy-profile.mjs --profile personal
 *   node scripts/build-deploy-profile.mjs --profile personal --generate-only
 *   DEPLOY_PROFILE=personal node scripts/build-deploy-profile.mjs
 *
 * 档位名优先级：--profile > 环境变量 DEPLOY_PROFILE > 缺省 full。
 * 缺省必须是 full——漏配参数不能产出 personal（D-26 的安全默认）。
 *
 * 产物格式的唯一来源是 backend/cmd/deploy-profile：两个生成物由它写，
 * 本脚本只负责编排（跑生成器 → 跑构建 → 透出结果），不另写一份格式。
 *
 * 环境变量：
 *   DEPLOY_PROFILE        档位名（--profile 优先）
 *   DEPLOY_PROFILE_BUN    可执行文件路径，覆盖 bun 的自动解析
 */
import { spawnSync } from "node:child_process";
import { existsSync, readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const WEB = path.join(ROOT, "web");
const BACKEND = path.join(ROOT, "backend");
const PROFILE_DIR = path.join(ROOT, "deploy", "profiles");
const DEFAULT_PROFILE = "full";
const GO = process.env.DEPLOY_PROFILE_GO || "go";

const options = parseArgs(process.argv.slice(2));

function parseArgs(argv) {
    const result = { profile: "", generateOnly: false };
    for (let i = 0; i < argv.length; i++) {
        const arg = argv[i];
        if (arg === "--profile") {
            const next = argv[++i];
            if (!next) fail("--profile 需要参数");
            result.profile = next;
        } else if (arg === "--generate-only") {
            result.generateOnly = true;
        } else if (arg === "-h" || arg === "--help") {
            console.log(readFileSync(fileURLToPath(import.meta.url), "utf8").split("*/")[0]);
            process.exit(0);
        } else {
            fail(`未知参数：${arg}`);
        }
    }
    return result;
}

function fail(message) {
    console.error(`[build-deploy-profile] ${message}`);
    process.exit(1);
}

/** 档位名与来源：--profile 优先于环境变量，两者都缺省时用 full。 */
function resolveProfile() {
    const flagValue = options.profile.trim();
    const envValue = (process.env.DEPLOY_PROFILE || "").trim();
    if (flagValue !== "") return { name: flagValue, source: "--profile" };
    if (envValue !== "") return { name: envValue, source: "环境变量 DEPLOY_PROFILE" };
    return { name: DEFAULT_PROFILE, source: "缺省" };
}

/** 档位名只能是 deploy/profiles 下的文件名：挡住路径穿越与越权读。 */
function assertProfileName(name) {
    if (name === "." || name === ".." || name.includes("/") || name.includes("\\")) {
        fail(`档位名非法：${name}（只能是 deploy/profiles 下的文件名，不含路径分隔符）`);
    }
}

/** 档案必须先存在再动手：缺档案时报清楚，而不是让生成器在半路失败。 */
function assertProfileArchive(name) {
    const file = path.join(PROFILE_DIR, `${name}.json`);
    if (!existsSync(file)) {
        const available = existsSync(PROFILE_DIR)
            ? readdirSync(PROFILE_DIR)
                  .filter((entry) => entry.endsWith(".json"))
                  .map((entry) => entry.replace(/\.json$/, ""))
                  .sort()
            : [];
        fail(`档位档案不存在：deploy/profiles/${name}.json${available.length ? `；可用档位：${available.join("、")}` : ""}`);
    }
}

/**
 * 解析可 spawn 的 bun：Windows 的 PATH 上只有无扩展名的 npm shim，
 * Node 不经 shell 无法 spawn 它（ENOENT）。顺序：显式环境变量 → PATH 上的
 * bun.exe → npm 全局包目录 → ~/.bun/bin/bun → 裸 bun（交给 shell 解析）。
 */
function resolveBun() {
    const override = (process.env.DEPLOY_PROFILE_BUN || "").trim();
    if (override !== "") return { command: override, shell: false };
    const candidates = [];
    if (process.platform === "win32") {
        candidates.push("bun.exe");
        const appData = process.env.APPDATA || "";
        if (appData !== "") candidates.push(path.join(appData, "npm", "node_modules", "bun", "bin", "bun.exe"));
        const localAppData = process.env.LOCALAPPDATA || "";
        if (localAppData !== "") candidates.push(path.join(localAppData, "bun", "bin", "bun.exe"));
    }
    candidates.push("bun");
    const home = process.env.HOME || process.env.USERPROFILE || "";
    if (home !== "") candidates.push(path.join(home, ".bun", "bin", "bun"));
    for (const candidate of candidates) {
        const probe = spawnSync(candidate, ["--version"], { encoding: "utf8" });
        if (!probe.error && probe.status === 0) return { command: candidate, shell: false };
    }
    return { command: "bun", shell: true };
}

/** 跑一条命令并收集 stdout；失败即抛错（带最后几行 stderr）。 */
function runCaptured(command, args, cwd, { shell = false } = {}) {
    const result = spawnSync(command, args, { cwd, encoding: "utf8", shell, maxBuffer: 64 * 1024 * 1024 });
    if (result.error) throw new Error(`${command} ${args.join(" ")} 无法启动：${result.error.message}`);
    if (result.status !== 0) {
        const detail = (result.stderr || "").trim() || (result.stdout || "").trim();
        throw new Error(`${command} ${args.join(" ")} 失败（退出码 ${result.status}）${detail ? `：${detail.split("\n").slice(-8).join(" | ")}` : ""}`);
    }
    return { stdout: result.stdout || "", stderr: result.stderr || "" };
}

/** 跑一条命令并把输出直接透出（构建过程要能实时看到）。 */
function runInherit(command, args, cwd, { shell = false } = {}) {
    const result = spawnSync(command, args, { cwd, shell, stdio: "inherit" });
    if (result.error) throw new Error(`${command} ${args.join(" ")} 无法启动：${result.error.message}`);
    if (result.status !== 0) throw new Error(`${command} ${args.join(" ")} 失败（退出码 ${result.status}）`);
}

/** 从生成器 stdout 里取模块取值表：生成器是唯一来源，键序也按它打印的来。 */
function parseModuleTable(stdout) {
    const table = [];
    for (const line of stdout.split("\n")) {
        const match = /^\s+([A-Za-z_][A-Za-z0-9_]*)\s+(true|false)\s*$/.exec(line);
        if (match) table.push({ key: match[1], enabled: match[2] === "true" });
    }
    return table;
}

function printModuleTable(profile, table) {
    console.log(`[build-deploy-profile] 档位 ${profile} 的模块取值表：`);
    for (const item of table) console.log(`  ${item.key.padEnd(12)} ${item.enabled}`);
}

const profile = resolveProfile();
assertProfileName(profile.name);
assertProfileArchive(profile.name);

console.log(`[build-deploy-profile] 档位 ${profile.name}（来源：${profile.source}）`);

const generatorArgs = ["-C", "backend", "run", "./cmd/deploy-profile", "-profile", profile.name];
console.log(`[build-deploy-profile] 重跑生成器：${GO} ${generatorArgs.join(" ")}`);
let generatorStdout = "";
try {
    const generator = runCaptured(GO, generatorArgs, ROOT);
    generatorStdout = generator.stdout;
    // go 的下载/告警走 stderr，原样透出，别让人以为没跑。
    if (generator.stderr) process.stderr.write(generator.stderr);
} catch (error) {
    fail(error instanceof Error ? error.message : String(error));
}
// 生成器 stdout 原样透出：它同时是「已写入 / 未变化」的幂等证据。
process.stdout.write(generatorStdout);

const table = parseModuleTable(generatorStdout);
if (table.length === 0) fail("生成器没有打印模块取值表，无法确认档位内容");

if (!options.generateOnly) {
    const bun = resolveBun();
    console.log(`[build-deploy-profile] 前端构建：${bun.command} run build（cwd=web）`);
    try {
        runInherit(bun.command, ["run", "build"], WEB, { shell: bun.shell });
    } catch (error) {
        fail(error instanceof Error ? error.message : String(error));
    }
    console.log(`[build-deploy-profile] 后端构建：${GO} -C backend build ./...`);
    try {
        runInherit(GO, ["-C", "backend", "build", "./..."], ROOT);
    } catch (error) {
        fail(error instanceof Error ? error.message : String(error));
    }
}

printModuleTable(profile.name, table);
console.log(`[build-deploy-profile] 完成：档位 ${profile.name}${options.generateOnly ? "（仅生成产物）" : ""}`);
