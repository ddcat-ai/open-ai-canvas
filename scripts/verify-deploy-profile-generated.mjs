#!/usr/bin/env node
/**
 * 生成物一致性门禁：两个入库生成物必须与它们声明的档位档案逐字节一致。
 *
 *   node scripts/verify-deploy-profile-generated.mjs                # 比对产物自己声明的档位
 *   node scripts/verify-deploy-profile-generated.mjs --expect personal
 *
 * 两层口径（不是同一件事）：
 *   (a) 比对目标 = 生成物自己声明的档位名（读 web/src/lib/deploy-modules.generated.ts 的
 *       DEPLOY_PROFILE），不是硬编码 full——personal 构建后门禁必须能绿。
 *   (b) 提交态偏离安全默认（生成物声明的档位不是 full）时门禁红，除非环境变量
 *       CANVAS_DEPLOY_PROFILE 显式声明了那个档位（那是有意构建的档位，属合法状态）。
 *
 * 比对由生成器自己的 -check 开关完成（生成器是产物格式的唯一来源，本脚本不重写格式），
 * 只读不写：不改工作区、不改暂存区。
 *
 * 末行固定：DEPLOY_PROFILE_GENERATED_OK profile=<name> modules=8/8
 *           DEPLOY_PROFILE_GENERATED_FAIL profile=<name> <差异说明>
 * 失败以非零退出。
 */
import { spawnSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const TS_ARTIFACT = "web/src/lib/deploy-modules.generated.ts";
const SAFE_DEFAULT_PROFILE = "full";
const EXPECTED_MODULE_COUNT = 8;
const GO = process.env.DEPLOY_PROFILE_GO || "go";

const options = parseArgs(process.argv.slice(2));

function parseArgs(argv) {
    const result = { expect: "" };
    for (let i = 0; i < argv.length; i++) {
        const arg = argv[i];
        if (arg === "--expect") {
            const next = argv[++i];
            if (!next) fail("--expect 需要参数");
            result.expect = next;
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
    console.error(`[verify-deploy-profile-generated] ${message}`);
    process.exit(1);
}

/** 读生成物自己声明的档位名：门禁的比对基准取自产物，不取自脚本里的常量。 */
function readDeclaredProfile() {
    const file = path.join(ROOT, TS_ARTIFACT);
    if (!existsSync(file)) return "";
    const content = readFileSync(file, "utf8");
    const match = /export const DEPLOY_PROFILE = "([^"]*)";/.exec(content);
    return match ? match[1].trim() : "";
}

/** 从生成器 -check 的输出里取逐模块比对结果。 */
function parseModules(stdout) {
    const modules = [];
    for (const line of stdout.split("\n")) {
        const match = /^\[check\] module ([A-Za-z_][A-Za-z0-9_]*)=(true|false)\s*$/.exec(line);
        if (match) modules.push({ key: match[1], enabled: match[2] === "true" });
    }
    return modules;
}

/** 从生成器 -check 的输出里取逐产物的差异说明（末行用它概括差异）。 */
function parseDiffs(stdout) {
    const diffs = [];
    for (const line of stdout.split("\n")) {
        const match = /^\[check\] (.+?) 不一致：(.+)$/.exec(line);
        if (match) diffs.push(`${match[1]} 不一致（${match[2]}）`);
    }
    return diffs;
}

const declared = readDeclaredProfile();
const target = options.expect.trim() !== "" ? options.expect.trim() : declared;
const reasons = [];

if (declared === "") {
    reasons.push(`读不到生成物声明的档位名（${TS_ARTIFACT} 里没有 DEPLOY_PROFILE）`);
}
if (target === "") {
    reasons.push("没有可比对的档位名：生成物没声明档位，也没有 --expect");
}

let modules = [];
if (target !== "") {
    const args = ["-C", "backend", "run", "./cmd/deploy-profile", "-profile", target, "-check"];
    console.log(`[verify-deploy-profile-generated] 比对档位 ${target}（产物声明 ${declared || "未知"}）：${GO} ${args.join(" ")}`);
    const result = spawnSync(GO, args, { cwd: ROOT, encoding: "utf8", maxBuffer: 64 * 1024 * 1024 });
    if (result.error) {
        reasons.push(`生成器无法启动：${result.error.message}`);
    } else {
        // 生成器的输出是逐文件、逐模块 key 的比对结果，原样透出。
        if (result.stdout) process.stdout.write(result.stdout);
        if (result.stderr) process.stderr.write(result.stderr);
        modules = parseModules(result.stdout || "");
        if (result.status !== 0) {
            const diffs = parseDiffs(result.stdout || "");
            const stderrLines = (result.stderr || "").trim().split("\n").filter(Boolean);
            const generatorError = stderrLines.find((line) => line.startsWith("deploy-profile:")) || "";
            if (diffs.length > 0) reasons.push(diffs.join("；"));
            else if (generatorError !== "") reasons.push(generatorError);
            else reasons.push(`生成器校验失败（退出码 ${result.status}）`);
        } else if (modules.length !== EXPECTED_MODULE_COUNT) {
            reasons.push(`生成器只比对了 ${modules.length}/${EXPECTED_MODULE_COUNT} 个模块 key`);
        }
    }
}

// (b) 提交态偏离安全默认：产物声明的档位不是 full 且没有显式声明时，门禁红。
const envProfile = (process.env.CANVAS_DEPLOY_PROFILE || "").trim();
if (declared !== "" && declared !== SAFE_DEFAULT_PROFILE && envProfile !== declared) {
    reasons.push(`提交态档位是 ${declared}，偏离安全默认 ${SAFE_DEFAULT_PROFILE}，且未显式声明（CANVAS_DEPLOY_PROFILE=${envProfile || "未设置"}）`);
}

if (reasons.length > 0) {
    console.log(`DEPLOY_PROFILE_GENERATED_FAIL profile=${target || "unknown"} ${reasons.join("；")}`);
    process.exit(1);
}

console.log(`DEPLOY_PROFILE_GENERATED_OK profile=${target} modules=${modules.length}/${EXPECTED_MODULE_COUNT}`);
