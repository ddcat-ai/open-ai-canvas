#!/usr/bin/env node
/*
# reuse-check: scripts/verify-deploy-profile-chunks.mjs
出处说明：域规则（DOMAIN_RULES / EXCLUSIONS）与「域专属入口残留 = 0」的判定口径全部从该脚本现取，
本脚本只补上「逐模块关 → 量体积 / 量入口数 / 真判红」这一个组合维度，不另立一套域规则。
（标记写在块注释里：门禁按行首 `# reuse-check:` 匹配，而 `#` 在 JS 里不是注释语法。）
*/
/**
 * 部署档位的**逐模块体积矩阵**（2026-12-09 组合测试产物化）。
 *
 * 做什么：构建 full 一次取基线 → 对每个模块生成「只关它」的临时档位 → 构建 → 量
 *   dist 字节、Vite manifest 的源码入口数、该域专属入口是否真的从产物消失。
 * 域规则从 scripts/verify-deploy-profile-chunks.mjs 的 DOMAIN_RULES 现取，避免与仓库脚本漂移。
 *
 * 判据（能机器判定的部分在这里判红，不靠人看表）：
 *   ① 域专属入口残留 = 0：某个域关掉后，它的专属入口仍出现在产物清单里 → 档位闸失效 → FAIL。
 *      personal 档位按「所有域的残留之和」判，不写死 0。
 *   ② 域规则漂移 = 0：DOMAIN_RULES 的 key 集合必须覆盖后端 moduleKeys 的全部 key；
 *      少一个域 → 该域的残留判定根本没跑过 → 假绿 → FAIL。
 *   ③ 零贡献 key：某域关掉后源码入口数与 dist 字节都没变 → 该 key 没有产物贡献。
 *      在档位档案 `semanticOnlyModules` 里**显式声明**过的 → 记为「已声明的语义闸」（不算问题）；
 *      没声明过的 → WARN（疑似假开关：留着会让人误以为「关它能裁功能/能瘦身」）。
 *      WARN 不判红：档位表是维护者的控制权，门禁只如实报出来。
 *
 * 用法（需 go + bun，且会真实改写生成产物并跑多次完整构建）：
 *   DEPLOY_E2E=1 node scripts/measure-deploy-profile-sizes.mjs
 *   DEPLOY_E2E=1 node scripts/measure-deploy-profile-sizes.mjs --modules drama,ecommerce
 *
 * 环境门：没设 DEPLOY_E2E=1 时打印 SKIP 并以 0 退出——没有环境的机器上它不是失败。
 *
 * 产物：.local/deploy-matrix/size-matrix.md（表格）+ combo-<模块>.json（单组合明细）。
 * 结束时会还原生成物并删掉临时档位档案，工作区保持干净。
 */

import { execFileSync, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const WEB = path.join(ROOT, "web");
const BACKEND = path.join(ROOT, "backend");
const PROFILE_DIR = path.join(ROOT, "deploy", "profiles");
const VERIFIER = path.join(ROOT, "scripts", "verify-deploy-profile-chunks.mjs");
const GENERATOR = path.join(BACKEND, "cmd", "deploy-profile", "main.go");
const OUT_DIR = path.join(ROOT, ".local", "deploy-matrix");
const TMP_PREFIX = "matrix-";

// 环境门必须排在读仓库文件之前：否则没开环境的机器上会在读判据脚本时先崩掉，
// 看起来像「判据报错」，实际是「判据从没跑过」。
if (process.env.DEPLOY_E2E !== "1") {
  console.log("SKIP: 需要 DEPLOY_E2E=1（脚本会改写生成产物并跑多次完整构建）。");
  process.exit(0);
}

// ── 从仓库既有判据脚本里现场抽取域规则（不复制常量，避免漂移）────────────────
/** 按括号配平取一个字面量（对象或数组都行）。 */
function extractLiteral(source, header) {
  const start = source.indexOf(header);
  if (start < 0) throw new Error("在 " + VERIFIER + " 里找不到 " + header);
  const open = source.indexOf("[", start) < source.indexOf("{", start) ? source.indexOf("[", start) : source.indexOf("{", start);
  const openCh = source[open];
  const closeCh = openCh === "[" ? "]" : "}";
  let depth = 0;
  for (let i = open; i < source.length; i++) {
    const ch = source[i];
    if (ch === openCh) depth++;
    else if (ch === closeCh) {
      depth--;
      if (depth === 0) return source.slice(open, i + 1);
    }
  }
  throw new Error("在 " + VERIFIER + " 里 " + header + " 的字面量没有闭合");
}
const verifierSrc = readFileSync(VERIFIER, "utf8");
const DOMAIN_RULES = new Function(`return ${extractLiteral(verifierSrc, "const DOMAIN_RULES =")}`)();
const EXCLUSIONS = new Function(`return ${extractLiteral(verifierSrc, "const EXCLUSIONS =")}`)();
const MODULE_KEYS = Object.keys(DOMAIN_RULES);

/**
 * 档位档案里显式声明的「语义闸」模块：这些 key 没有产物贡献（域已物理搬出编译树），
 * 保留只是为了模块表形状稳定。声明写在 `deploy/profiles/<档位>.json` 的 `semanticOnlyModules`
 * 里（值是理由），生成器会忽略这个字段——它只给人与判据读。
 */
function readSemanticOnlyModules() {
  const file = path.join(PROFILE_DIR, "full.json");
  try {
    const parsed = JSON.parse(readFileSync(file, "utf8"));
    return parsed.semanticOnlyModules && typeof parsed.semanticOnlyModules === "object" ? parsed.semanticOnlyModules : {};
  } catch (error) {
    console.error("  ! 读档位档案的 semanticOnlyModules 失败：" + error.message);
    return {};
  }
}

/** 后端生成器的 moduleKeys 是产物里的权威模块表；DOMAIN_RULES 必须覆盖它，否则有域没被判定。 */
function generatorModuleKeys() {
  const src = readFileSync(GENERATOR, "utf8");
  const header = "var moduleKeys = []string{";
  const start = src.indexOf(header);
  if (start < 0) throw new Error("在 " + GENERATOR + " 里找不到 " + header);
  // 从 header 末尾的花括号起配平（不能用 extractLiteral：它会先撞上 []string 的 [）。
  let depth = 0;
  let end = -1;
  for (let i = start + header.length - 1; i < src.length; i++) {
    const ch = src[i];
    if (ch === "{") depth++;
    else if (ch === "}") {
      depth--;
      if (depth === 0) {
        end = i;
        break;
      }
    }
  }
  if (end < 0) throw new Error("在 " + GENERATOR + " 里 moduleKeys 的字面量没有闭合");
  return src
    .slice(start + header.length, end)
    .split("\n")
    .map((line) => line.trim())
    .filter((line) => line.length > 0)
    .map((line) => {
      const match = line.match(/^"([^"]+)"/);
      if (!match) throw new Error("moduleKeys 里出现非字面量行：" + line);
      return match[1];
    });
}

// ── 工具 ──────────────────────────────────────────────────────────────────────
function run(command, args, cwd) {
  // windowsHide：Windows 上不设它，每个控制台子进程（go / bun / vite worker）都会弹一个
  // 控制台窗口——本脚本要连跑 10 组构建，用户屏幕上就是满屏闪窗。
  // 同一处理见 scripts/verify-before-push.mjs（那里有同样的注释与做法）。
  return execFileSync(command, args, { cwd, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"], maxBuffer: 256 * 1024 * 1024, windowsHide: true });
}

function resolveBun() {
  if (process.env.DEPLOY_E2E_BUN) return { command: process.env.DEPLOY_E2E_BUN, shell: false };
  const candidates = [];
  if (process.platform === "win32") {
    for (const dir of (process.env.PATH || "").split(path.delimiter).filter(Boolean)) {
      candidates.push(path.join(dir, "bun.exe"));
      candidates.push(path.join(dir, "node_modules", "bun", "bin", "bun.exe"));
    }
    const appData = process.env.APPDATA || "";
    if (appData) candidates.push(path.join(appData, "npm", "node_modules", "bun", "bin", "bun.exe"));
  }
  candidates.push("bun");
  for (const candidate of candidates) {
    // windowsHide 同上：逐个探候选可执行文件时不该每个都闪一个窗口。
    const probe = spawnSync(candidate, ["--version"], { encoding: "utf8", windowsHide: true });
    if (!probe.error && probe.status === 0) return { command: candidate, shell: false };
  }
  return { command: "bun", shell: true };
}

function dirBytes(dir) {
  let total = 0;
  for (const name of readdirSync(dir)) {
    const full = path.join(dir, name);
    const info = statSync(full);
    total += info.isDirectory() ? dirBytes(full) : info.size;
  }
  return total;
}

function domainOf(rel) {
  for (const [key, rule] of Object.entries(DOMAIN_RULES)) {
    const dirs = rule.dirs || [];
    const prefixes = rule.namePrefixes || [];
    const paths = rule.paths || [];
    if (paths.includes(rel)) return key;
    if (dirs.some((dir) => rel.startsWith(dir))) return key;
    const base = rel.split("/").pop().replace(/\.(ts|tsx|css)$/, "");
    if (prefixes.some((prefix) => base === prefix || base.startsWith(prefix))) return key;
    const segments = rel.split("/");
    if (segments.some((seg) => prefixes.some((prefix) => seg === prefix || seg.startsWith(prefix)))) return key;
  }
  return null;
}

function excluded(rel) {
  return EXCLUSIONS.find((item) => rel.startsWith(item.prefix)) || null;
}

// ── 构建与测量 ────────────────────────────────────────────────────────────────
function buildAndMeasure(label, bun) {
  rmSync(path.join(WEB, "dist"), { recursive: true, force: true });
  const started = Date.now();
  run(bun.command, ["run", "build"], WEB);
  const manifestPath = path.join(WEB, "dist", ".vite", "manifest.json");
  if (!existsSync(manifestPath)) throw new Error("构建后没有 manifest.json");
  const manifest = JSON.parse(readFileSync(manifestPath, "utf8"));
  const entries = new Set();
  for (const value of Object.values(manifest)) {
    if (typeof value?.src === "string" && value.src.startsWith("src/")) entries.add(value.src);
  }
  const distBytes = dirBytes(path.join(WEB, "dist"));
  const secs = ((Date.now() - started) / 1000).toFixed(1);
  console.log(`  [${label}] 构建 ${secs}s；源码入口 ${entries.size} 个；dist ${distBytes} 字节`);
  return { entries, distBytes };
}

/** 某个域在当前产物里的专属入口数（残留判定）。 */
function leakCount(entries, key) {
  return [...entries].filter((rel) => !excluded(rel) && domainOf(rel) === key).length;
}

/** 所有域的残留之和（personal 档位判据：全关后不得有任何域的入口还在）。 */
function leakAll(entries) {
  return MODULE_KEYS.reduce((sum, key) => sum + leakCount(entries, key), 0);
}

function restoreArtifacts() {
  for (const rel of ["backend/internal/app/modules_generated.go", "web/src/lib/deploy-modules.generated.ts"]) {
    try {
      run("git", ["checkout", "--", rel], ROOT);
    } catch (error) {
      console.error("  ! 还原生成物失败：" + rel + "（" + error.message + "）");
    }
  }
}

/** 每个组合的结果单独落盘（断点续跑：已算过就跳过）。 */
function comboResultPath(key) {
  return path.join(OUT_DIR, "combo-" + key + ".json");
}

function writeProfile(name, modules) {
  const file = path.join(PROFILE_DIR, name + ".json");
  writeFileSync(file, JSON.stringify({ profile: name, modules }, null, 2) + "\n", "utf8");
  return file;
}

// ── 主流程 ────────────────────────────────────────────────────────────────────
function main() {
  mkdirSync(OUT_DIR, { recursive: true });
  const bun = resolveBun();
  const only = (process.argv.find((a) => a.startsWith("--modules=")) || "").replace("--modules=", "");
  const targets = only ? only.split(",").map((s) => s.trim()).filter(Boolean) : MODULE_KEYS;
  const semanticOnly = readSemanticOnlyModules();

  const failures = [];
  const warnings = [];
  const declared = [];
  const results = [];
  let baseline = null;

  // 判据 ②：域规则漂移 → 少一个域就等于该域没被判定（假绿）。
  const generatorKeys = generatorModuleKeys();
  const missingRules = generatorKeys.filter((key) => !MODULE_KEYS.includes(key));
  if (missingRules.length > 0) {
    console.error("FAIL: 后端 moduleKeys 里的域没有对应的 DOMAIN_RULES：" + missingRules.join(", "));
    console.error("      这些域的残留判定没跑过 → 矩阵会假绿。补进 " + VERIFIER + " 的 DOMAIN_RULES 后再跑。");
    process.exit(1);
  }

  try {
    // 基线 full
    console.log("== 基线 full ==");
    run("go", ["run", "./cmd/deploy-profile", "-profile", "full"], BACKEND);
    baseline = buildAndMeasure("full", bun);
    restoreArtifacts();

    // personal（全部关）：残留按所有域求和，不写死 0。
    console.log("== 档位 personal（全部关）==");
    run("go", ["run", "./cmd/deploy-profile", "-profile", "personal"], BACKEND);
    const personal = buildAndMeasure("personal", bun);
    restoreArtifacts();
    const personalLeak = leakAll(personal.entries);
    if (personalLeak > 0) failures.push("personal 档位仍有 " + personalLeak + " 个域专属入口残留");
    results.push({ label: "personal（8 域全关）", distBytes: personal.distBytes, entries: personal.entries.size, leaked: personalLeak });

    // 逐个模块只关它
    for (const key of targets) {
      const name = TMP_PREFIX + key;
      console.log("== 只关 " + key + " ==");
      const modules = {};
      for (const k of MODULE_KEYS) modules[k] = k !== key;
      writeProfile(name, modules);
      try {
        run("go", ["run", "./cmd/deploy-profile", "-profile", name], BACKEND);
        const cached = existsSync(comboResultPath(key)) ? JSON.parse(readFileSync(comboResultPath(key), "utf8")) : null;
        if (cached) {
          console.log("  [缓存命中] " + key);
          results.push(cached);
          continue;
        }
        const built = buildAndMeasure(name, bun);
        restoreArtifacts();
        // 残留判定：该域的专属路径在产物清单里仍是入口 → 档位闸失效。
        const leaked = leakCount(built.entries, key);
        if (leaked > 0) failures.push("只关 " + key + " 后，该域仍有 " + leaked + " 个专属入口残留在产物清单里");
        // 零贡献 key：入口数与字节都没变 → 该 key 没有产物贡献。
        const zeroContribution = built.entries.size === baseline.entries.size && built.distBytes === baseline.distBytes;
        if (zeroContribution) {
          if (semanticOnly[key]) {
            declared.push("key " + key + "：产物零变化，但已在档位档案 semanticOnlyModules 里声明为语义闸 → " + String(semanticOnly[key]).slice(0, 40) + "…");
          } else {
            warnings.push("key " + key + " 关掉后产物零变化（无专属入口、无字节差）且**未在档位档案 semanticOnlyModules 里声明** → 疑似假开关");
          }
        }
        const record = {
          label: "只关 " + key,
          distBytes: built.distBytes,
          entries: built.entries.size,
          leaked,
          module: key,
          zeroContribution,
          declaredSemanticOnly: Boolean(zeroContribution && semanticOnly[key]),
        };
        writeFileSync(comboResultPath(key), JSON.stringify(record, null, 2), "utf8");
        results.push(record);
      } finally {
        rmSync(path.join(PROFILE_DIR, name + ".json"), { force: true });
      }
    }
  } finally {
    restoreArtifacts();
  }

  // ── 输出表 ──────────────────────────────────────────────────────────────────
  // 行里 entries 一律是「数字」，不要再当集合取 .size（取过一次会得到 undefined）。
  const base = baseline.distBytes;
  const lines = [];
  lines.push("| 档位 | dist 字节 | 相对 full | 源码入口 | 该域专属入口残留 |");
  lines.push("| --- | ---: | ---: | ---: | ---: |");
  const rows = [{ label: "full（基线）", distBytes: base, entries: baseline.entries.size, leaked: "-" }, ...results];
  for (const row of rows) {
    const delta = row.distBytes - base;
    const deltaText = row.label.startsWith("full") ? "—" : (delta >= 0 ? "+" : "") + (delta / 1024).toFixed(0) + " KB";
    lines.push("| " + row.label + " | " + (row.distBytes / 1024).toFixed(0) + " KB | " + deltaText + " | " + row.entries + " | " + row.leaked + " |");
  }
  const table = lines.join("\n");
  writeFileSync(path.join(OUT_DIR, "size-matrix.md"), table + "\n", "utf8");
  writeFileSync(
    path.join(OUT_DIR, "results.json"),
    JSON.stringify(
      {
        baseline: { distBytes: base, entries: baseline.entries.size },
        results: results.map((r) => ({ label: r.label, distBytes: r.distBytes, leaked: r.leaked, entries: r.entries })),
        failures,
        warnings,
        declaredSemanticOnly: declared,
      },
      null,
      2,
    ),
    "utf8",
  );
  console.log("\n" + table);
  console.log("\n产物：" + path.join(OUT_DIR, "size-matrix.md"));

  if (declared.length > 0) {
    console.log("\n已声明的语义闸（无产物贡献，已在档位档案里写明理由）：");
    for (const item of declared) console.log("  · " + item);
  }
  if (warnings.length > 0) {
    console.log("\nWARN（不判红，档位表是维护者的控制权）：");
    for (const warning of warnings) console.log("  ! " + warning);
  }
  if (failures.length > 0) {
    console.error("\nFAIL：");
    for (const failure of failures) console.error("  x " + failure);
    process.exit(1);
  }
  console.log("\nOK：所有域的专属入口残留 = 0。");
}

main();
