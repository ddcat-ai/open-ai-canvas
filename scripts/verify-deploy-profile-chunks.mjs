#!/usr/bin/env node
// H2 判据的可执行化：真实跑一次 personal 档位构建，按**源码路径身份**断言被关域入口不进产物，
// 再还原 full 档位重建，断言 full 的产物与基线一致。
//
// ── 仪器（2026-12-05 主上下文裁决更换）────────────────────────────────────────
// 原仪器是「dist/assets 文件名前缀」（`ls web/dist/assets | grep -ciE '^ecommerce'`）。
// 实测证明该仪器已坏：它把与域同名的**核心** chunk 误判成被关域残留——
//   `workbench-*.js` = pages/skills/workbench（技能工作台，技能库 core）
//   `teams-*.js`     = services/api/teams.ts（被核心钱包 hook 依赖）
//   `projects-*.js`  = services/api/projects.ts（画布项目/角色 API，画布 core）
//   `drama-*.js`     = lib/drama/drama-query-keys.ts、lib/canvas/drama-previs.ts（画布依赖）
//   `ark-*.js`       = lib/ark-assets.ts（画布节点 / 素材页依赖）
// 新仪器读 Vite 构建清单 dist/.vite/manifest.json，按 `src`（源码路径）判定入口是否进产物，
// 同名核心 chunk 不再产生误判。
//
// ── 判据清单来源（预先声明，不由本票 diff 推导）────────────────────────────────
// 每个被关域的「域专属路径」由 `.planning/domain-registry.md` 的域名 + `deploy/profiles/*.json`
// 的模块 key 机械推导：路径任一段（目录名或文件名去扩展名）以域 token 开头，或落在域专属目录前缀下。
// 排除项与归属更正在下方显式登记，不静默丢弃。
//
// ── 四类计数与判定（严格三态，CORE_DEPS > 0 阻断）──────────────────────────────
//   域专属缺席数  域专属路径在 full 清单里是入口、在 personal 清单里消失（gating 生效）
//   真 FAIL 数    域专属路径在 personal 清单里**仍是入口** → DEPLOY_CHUNKS_FAIL（exit 1，真不合格）
//   CORE_DEPS 数  核心源码 import 了被关域模块 → DEPLOY_CHUNKS_BLOCKED_CORE_DEPS（exit 1）
//                 （不算通过；按 REQ-02「有跨域耦合的域先接口化再降级」记 gap + 后续票）
//   域源码可达数  personal 配置下，核心源码沿 import 图**能走到的被关域源文件数**
//                 （不是「域入口缺席」，而是「域源码从核心源码不可达」）
//   真 FAIL = 0 且 CORE_DEPS = 0 且 域源码可达数 = 0 → DEPLOY_CHUNKS_OK（exit 0）
//   判定行同时带「进展」（真 FAIL / 域专属缺席）与「缺口」（CORE_DEPS / 域源码可达数）两个数，
//   以及 full / personal 两次构建的产物字节数（供 02-04 记录体积差值）。
//
// ── 域源码可达数的口径（与 CORE_DEPS 同口径）─────────────────────────────────
// 「可达路径」= 核心源码沿 import 图走到被关域源文件的活边。判活边的规则与 coreDepEdges() 同源：
//   静态值 import（`import x from "y"`）、裸 `import "y"`、`require("y")`、未被档位闸保护的
//   动态 import（`import("y")`）都算可达路径；`import type` 类型边在构建期被擦除、不装载域代码，
//   但仪器对类型边保守计入 CORE_DEPS，为避免两把尺子给出互相矛盾的结论，可达数同样按「算可达」处理。
//   被档位闸条件展开保护的死分支（导入方是该域的 gate 站点 + 该 specifier 只有动态形态 +
//   目标源码路径不在 personal 产物清单里）**不算**可达——这正是摇树把该 chunk 删掉的那条分支。
// 可达数算的是**源文件**（不是边）：同一域文件被多条边指到只算一次。
//
// ── 判定行的取法（下游票面必须照此取）────────────────────────────────────────
// 判定行是**唯一**以 DEPLOY_CHUNKS_ 开头的行，但它**不是末行**：finally 块在其后
// 还会打印两行「已还原生成产物：…」。取判定行必须按前缀过滤（grep -E "^DEPLOY_CHUNKS_"），
// 不能取末行，也不能按行号取。
//
// ── 分组视图（--scope）────────────────────────────────────────────────────────
// --scope drama,teams 只判读指定域组：判定行与退出码只反映该组的真 FAIL、CORE_DEPS 与域源码可达数
// （判据清单段按域组给出该组的域源码可达数）。
// 不传 --scope 时是全量严格三态——分组视图不放宽判定口径，只缩小判读范围。
//
// 环境门：DEPLOY_E2E=1 才真跑（需要 go + bun，会真实改写生成产物并跑两次完整构建）；
// 缺省打印 SKIP 并以 0 退出。
//
// 参数：
//   --scope <域列表>   只判读指定域组（逗号分隔）；缺省判读全量
//
// 环境变量：
//   DEPLOY_E2E=1     打开环境门
//   DEPLOY_E2E_GO    go 可执行文件（默认 go）
//   DEPLOY_E2E_BUN   bun 可执行文件（缺省自动解析到真正可 spawn 的 bun）
//
// 输出：判定行 DEPLOY_CHUNKS_OK / DEPLOY_CHUNKS_BLOCKED_CORE_DEPS / DEPLOY_CHUNKS_FAIL，或 SKIP。

import { execFileSync, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { delimiter, dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");

// 判定行带版本指纹：光有「CORE_DEPS=0」分不清是哪个提交的哪版判据产的，
// 也分不清「当时 57 条」与「今天 0 条」。指纹 = 本脚本自身的 sha1 + 仓库 HEAD。
function verdictFingerprint() {
  let self = "unknown";
  try {
    self = createHash("sha1").update(readFileSync(fileURLToPath(import.meta.url))).digest("hex").slice(0, 12);
  } catch {}
  let head = "unknown";
  try {
    head = execFileSync("git", ["rev-parse", "--short", "HEAD"], { cwd: repoRoot, encoding: "utf8" }).trim();
  } catch {}
  return `script-sha1=${self} head=${head}`;
}
const WEB = join(repoRoot, "web");
const SRC = join(WEB, "src");
const MANIFEST = join(WEB, "dist", ".vite", "manifest.json");
const GO = process.env.DEPLOY_E2E_GO || "go";

// 生成产物：切档位会改写它们，必须备份并在 finally 里按原始字节还原。
const GENERATED = ["backend/internal/app/modules_generated.go", "web/src/lib/deploy-modules.generated.ts"];

// 域 → 域专属路径规则。来源见文件头；registry 一列为 `.planning/domain-registry.md` 的对应条目。
// 规则有三类：`dirs`（目录前缀）、`namePrefixes`（文件名/目录名的域前缀）、`paths`（逐个文件点名的
// 显式路径清单——用来登记「不在域目录里、也不带域前缀」的域文件）。`paths` 最具体，优先于前两类。
const DOMAIN_RULES = {
  drama: { dirs: ["src/pages/projects/"], namePrefixes: ["drama"], registry: "短剧（interface-first，internal/production）" },
  ecommerce: { dirs: [], namePrefixes: ["ecommerce"], registry: "电商 / 电商目录 / 电商知识 / 电商技能（interface-first）" },
  teams: { dirs: [], namePrefixes: ["team"], registry: "团队协作（interface-first）" },
  workbench: { dirs: [], namePrefixes: ["workbench"], registry: "创建台（pluggable，internal/workbench）" },
  traffic: { dirs: [], namePrefixes: ["traffic", "site-traffic"], registry: "访问统计 + 站点流量（leaf）" },
  ark: { dirs: [], namePrefixes: ["ark"], registry: "方舟资产（interface-first）" },
  poselib: { dirs: [], namePrefixes: ["pose-library", "poselib"], registry: "姿势库（leaf，01-10 已移出）" },
  // 灵感域（B4 归属裁决）：域分两半。可摘半 = 灵感大厅页面 + 它的专属 store / service；
  // core 半 = src/lib/inspirations/（目录 / 每日排序 / 解析），创作页直接依赖，任何档位都必须装，
  // 因此**不**登记进域路径——登记了会把创作页打断。
  inspiration: {
    dirs: ["src/pages/inspirations/"],
    paths: ["src/stores/use-inspiration-store.ts", "src/services/inspiration-catalog.ts"],
    namePrefixes: ["inspiration-feed", "inspirationFeed"],
    registry: "灵感（leaf，后端叶子域已移出；前端可摘半＝灵感大厅页面 + 专属 store/service，core 半 lib/inspirations/ 常驻）",
  },
};
const MODULE_KEYS = Object.keys(DOMAIN_RULES);

// 01-19 票面点名的那条真 FAIL；只有它确实已缺席时才写进末行的进展说明，不写死结论。
const DRAMA_PREVIS = "src/lib/canvas/drama-previs.ts";

// 显式排除：路径 token 撞域名但归属另有其域。不登记就会被误判成被关域残留。
const EXCLUSIONS = [
  {
    prefix: "src/pages/skills/workbench/",
    module: "workbench",
    reason: "技能工作台属「技能库」域；registry 判定技能库 = core（不可裁，F8），不属于创建台域",
  },
  {
    prefix: "src/i18n/messages/areas/drama/",
    module: "drama",
    reason: "i18n 区域文案目录属核心 i18n 设施——同目录下 create/library/account/canvasPage/canvasA~C 七个区域本就登记为核心，仓库没有「文案随域开关」的机制；域能力本身（短剧页面/API/库）在 personal 档位不装载，随核心常驻的只有文案字典（7 文件 / 约 1.2KB 源码）。域名表从未登记前端 i18n 区域目录，脚本按目录 token 前缀归域属启发式误判（裁决见 .planning/02-CONTEXT.md D-29）",
  },
  {
    prefix: "src/i18n/messages/areas/ecommerce/",
    module: "ecommerce",
    reason: "同 drama：i18n 区域文案目录属核心 i18n 设施，随核心常驻的只有文案字典（约 1.2KB 源码）；D-29",
  },
];

function skip(reason) {
  console.log(`SKIP ${reason}`);
  process.exit(0);
}

// ── 命令行参数 ────────────────────────────────────────────────────────────────

function fail(message) {
  console.log(`DEPLOY_CHUNKS_FAIL ${message}`);
  process.exit(1);
}

function parseArgs(argv) {
  const result = { scope: [] };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--scope") {
      const next = argv[++i];
      if (!next) fail("--scope 需要参数（逗号分隔的域 key）");
      const keys = next.split(",").map((item) => item.trim()).filter(Boolean);
      if (keys.length === 0) fail("--scope 需要至少一个域 key");
      const unknown = keys.filter((key) => !MODULE_KEYS.includes(key));
      if (unknown.length > 0) fail(`未知域 key：${unknown.join("、")}；可用：${MODULE_KEYS.join("、")}`);
      result.scope = keys;
    } else if (arg === "-h" || arg === "--help") {
      console.log(readFileSync(fileURLToPath(import.meta.url), "utf8").split("// 输出：")[0]);
      process.exit(0);
    } else {
      fail(`未知参数：${arg}`);
    }
  }
  return result;
}

const options = parseArgs(process.argv.slice(2));
// 不传 --scope 时判读全量：分组视图只缩小范围，不放宽判定口径。
const scopeKeys = options.scope.length > 0 ? options.scope : MODULE_KEYS;
const scopeLabel = options.scope.length > 0 ? options.scope.join(",") : "all";

// 环境门放在参数校验之后：拼错的域 key 不该被 SKIP 吞掉。
if (process.env.DEPLOY_E2E !== "1") {
  skip("DEPLOY_E2E != 1；需要 go + bun，且本脚本会真实改写生成产物并跑两次完整构建");
}

/**
 * 解析可 spawn 的 bun：Windows 的 PATH 上只有无扩展名的 npm shim
 * （AppData\Roaming\npm\bun + bun.cmd，没有 bun.exe），Node 不经 shell 无法 spawn 它。
 * 顺序：显式环境变量 → PATH 上的 bun.exe → shim 同级目录与 npm 全局包目录下的
 * bun.exe → ~/.bun/bin/bun → 裸 bun（交给 shell 解析）。
 */
function resolveBun() {
  const override = (process.env.DEPLOY_E2E_BUN || "").trim();
  if (override !== "") return { command: override, shell: false };
  const candidates = [];
  if (process.platform === "win32") {
    for (const dir of (process.env.PATH || "").split(delimiter).filter(Boolean)) {
      candidates.push(join(dir, "bun.exe"));
      // npm 全局包目录就在 shim 同级：<shim 目录>\node_modules\bun\bin\bun.exe
      candidates.push(join(dir, "node_modules", "bun", "bin", "bun.exe"));
    }
    const appData = process.env.APPDATA || "";
    if (appData !== "") candidates.push(join(appData, "npm", "node_modules", "bun", "bin", "bun.exe"));
    const localAppData = process.env.LOCALAPPDATA || "";
    if (localAppData !== "") candidates.push(join(localAppData, "bun", "bin", "bun.exe"));
  }
  candidates.push("bun");
  const home = process.env.HOME || process.env.USERPROFILE || "";
  if (home !== "") candidates.push(join(home, ".bun", "bin", "bun"));
  for (const candidate of candidates) {
    const probe = spawnSync(candidate, ["--version"], { encoding: "utf8" });
    if (!probe.error && probe.status === 0) return { command: candidate, shell: false };
  }
  return { command: "bun", shell: true };
}

function run(command, args, cwd, { shell = false } = {}) {
  try {
    return execFileSync(command, args, { cwd, encoding: "utf8", shell, stdio: ["ignore", "pipe", "pipe"], maxBuffer: 64 * 1024 * 1024 });
  } catch (error) {
    const stderr = typeof error?.stderr === "string" ? error.stderr.trim() : "";
    const tail = stderr === "" ? "" : `：${stderr.split("\n").slice(-8).join(" | ")}`;
    throw new Error(`${command} ${args.join(" ")}（cwd=${cwd}）失败${tail}`);
  }
}

function generate(profile) {
  return run(GO, ["run", "./cmd/deploy-profile", "-profile", profile], join(repoRoot, "backend"));
}

/** 目录下所有文件的字节数之和：产物体积，供 full / personal 的体积差记录。 */
function dirBytes(dir) {
  let total = 0;
  for (const name of readdirSync(dir)) {
    const full = join(dir, name);
    const info = statSync(full);
    total += info.isDirectory() ? dirBytes(full) : info.size;
  }
  return total;
}

function build(label, bun) {
  rmSync(join(WEB, "dist"), { recursive: true, force: true });
  const started = Date.now();
  run(bun.command, ["run", "build"], WEB, { shell: bun.shell });
  if (!existsSync(MANIFEST)) throw new Error(`构建后没有 ${MANIFEST}；vite.config.ts 需要 build.manifest = true`);
  const manifest = JSON.parse(readFileSync(MANIFEST, "utf8"));
  const entries = new Set();
  for (const value of Object.values(manifest)) {
    if (typeof value?.src === "string" && value.src.startsWith("src/")) entries.add(value.src);
  }
  const assetCount = readdirSync(join(WEB, "dist", "assets")).length;
  const distBytes = dirBytes(join(WEB, "dist"));
  console.log(`[${label}] build ok in ${((Date.now() - started) / 1000).toFixed(1)}s；清单源码入口 ${entries.size} 个，dist/assets 文件 ${assetCount} 个，dist 产物 ${distBytes} 字节`);
  return { entries, assetCount, distBytes };
}

// ── 源码扫描 ──────────────────────────────────────────────────────────────────

const SOURCE_EXTENSIONS = [".ts", ".tsx", ".css"];
const TEST_PATTERN = /(^|\/)(test|tests|__tests__)\/|\.test\.(ts|tsx)$/;

function walk(dir, out = []) {
  for (const name of readdirSync(dir)) {
    const full = join(dir, name);
    if (statSync(full).isDirectory()) walk(full, out);
    else if (SOURCE_EXTENSIONS.some((ext) => name.endsWith(ext))) out.push(full);
  }
  return out;
}

const allSourceFiles = walk(SRC)
  .map((full) => full.slice(SRC.length + 1).split("\\").join("/"))
  .map((rel) => `src/${rel}`)
  .filter((rel) => !TEST_PATTERN.test(rel))
  .sort();
const fileSet = new Set(allSourceFiles);

function excluded(rel) {
  return EXCLUSIONS.find((item) => rel.startsWith(item.prefix)) || null;
}

function domainOf(rel) {
  if (excluded(rel)) return null;
  const segments = rel.split("/");
  const base = segments[segments.length - 1].replace(/\.(tsx?|css)$/, "");
  // 显式路径清单最具体，先于目录前缀与文件名前缀。
  for (const [key, rule] of Object.entries(DOMAIN_RULES)) {
    if (rule.paths?.some((path) => rel === path)) return key;
  }
  for (const [key, rule] of Object.entries(DOMAIN_RULES)) {
    if (rule.dirs.some((dir) => rel.startsWith(dir))) return key;
  }
  for (const [key, rule] of Object.entries(DOMAIN_RULES)) {
    if (rule.namePrefixes.some((prefix) => base.startsWith(prefix))) return key;
  }
  for (const segment of segments.slice(0, -1)) {
    for (const [key, rule] of Object.entries(DOMAIN_RULES)) {
      if (rule.namePrefixes.some((prefix) => segment.startsWith(prefix))) return key;
    }
  }
  return null;
}

const domainPaths = allSourceFiles.filter((rel) => domainOf(rel) !== null);
const domainPathSet = new Set(domainPaths);

// ── import 图：找出「核心源码 → 被关域模块」的耦合边 ──────────────────────────

const IMPORT_PATTERNS = [/\bfrom\s*["']([^"'\n]+)["']/g, /\bimport\s*["']([^"'\n]+)["']/g, /\bimport\s*\(\s*["']([^"'\n]+)["']\s*\)/g, /\brequire\s*\(\s*["']([^"'\n]+)["']\s*\)/g];
const RESOLVE_SUFFIXES = ["", ".ts", ".tsx", ".css", "/index.ts", "/index.tsx"];

// gate 站点：源码里出现该域的构建期常量 `__M_<域>__` 的文件。
// 只是「可能已保护」的必要条件，不充分：gate 只保护**动态** import——
// 静态 import 写在被 gate 的文件里，只要该文件本身仍被构建，模块照样进产物。
// 因此一条边要算「gate 已保护」必须同时满足三条（缺一即回到 CORE_DEPS）：
//   1. 导入方是 gate 站点（文件里出现该域的 `__M_<域>__`）；
//   2. 该 specifier 只有动态 `import()` 形态，没有静态值导入（`import x from` / `import "x"` / `require`）；
//      整条 `import type ... from` 会被构建期擦除，不算静态值导入；
//   3. 目标源码路径**不在 personal 清单里**（按实际存在性兜底，产物里还在就不算已保护）。
// 这类边不计入 CORE_DEPS，但会在输出里单列，不静默丢弃。
function gateConstant(key) {
  return `__M_${key.toUpperCase()}__`;
}

function scanGateSites() {
  const sites = new Map();
  for (const rel of allSourceFiles) {
    const code = readFileSync(join(repoRoot, "web", rel), "utf8");
    const keys = MODULE_KEYS.filter((key) => code.includes(gateConstant(key)));
    if (keys.length > 0) sites.set(rel, new Set(keys));
  }
  return sites;
}

const gateSites = scanGateSites();

function specifiersOf(code) {
  const specs = new Set();
  for (const pattern of IMPORT_PATTERNS) {
    pattern.lastIndex = 0;
    let match;
    while ((match = pattern.exec(code)) !== null) specs.add(match[1]);
  }
  return [...specs];
}

function resolveSpecifier(fromRel, spec) {
  let base;
  if (spec.startsWith("@/")) base = `src/${spec.slice(2)}`;
  else if (spec.startsWith("./") || spec.startsWith("../")) base = join(dirname(fromRel), spec).split("\\").join("/");
  else return null;
  for (const suffix of RESOLVE_SUFFIXES) {
    const candidate = base + suffix;
    if (fileSet.has(candidate)) return candidate;
  }
  return null;
}

/**
 * 逐个引号出现点回看当前语句，判定该 specifier 的导入形态。
 * 静态语句可能跨行，所以回看 400 字符并截到上一个 `;` 之后。
 */
function importForms(code, spec) {
  const escaped = spec.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const quoted = new RegExp(`["']${escaped}["']`, "g");
  const forms = { dynamic: false, staticValue: false, typeOnly: false };
  let match;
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

function coreDepEdges(personalEntries) {
  const edges = [];
  const gated = [];
  for (const rel of allSourceFiles) {
    if (domainPathSet.has(rel)) continue; // 域内部互引不算核心依赖
    const code = readFileSync(join(repoRoot, "web", rel), "utf8");
    for (const spec of specifiersOf(code)) {
      const target = resolveSpecifier(rel, spec);
      if (!target || !domainPathSet.has(target)) continue;
      const module = domainOf(target);
      const forms = importForms(code, spec);
      const edge = { core: rel, domain: target, module, ...forms };
      const gateSite = gateSites.get(rel)?.has(module) ?? false;
      const absentInPersonal = !personalEntries.has(target);
      if (gateSite && forms.dynamic && !forms.staticValue && absentInPersonal) gated.push(edge);
      else edges.push(edge);
    }
  }
  return { edges, gated };
}

/**
 * 域源码可达数：personal 配置下，核心源码沿 import 图能走到的被关域源文件。
 * 活边判据与 coreDepEdges() 同源（见文件头「域源码可达数的口径」）：静态值 import、裸 import、
 * require、未被档位闸保护的动态 import 都算活边；被档位闸条件展开保护的死分支不算。
 * 返回值是被关域源文件路径的集合（同一文件被多条边指到只算一次）。
 */
function domainReachableFiles(personalEntries) {
  const reachable = new Set();
  const visited = new Set();
  const queue = [];
  for (const rel of allSourceFiles) {
    if (domainPathSet.has(rel)) continue; // 起点是核心源码
    visited.add(rel);
    queue.push(rel);
  }
  while (queue.length > 0) {
    const rel = queue.shift();
    const code = readFileSync(join(repoRoot, "web", rel), "utf8");
    for (const spec of specifiersOf(code)) {
      const target = resolveSpecifier(rel, spec);
      if (!target || visited.has(target)) continue;
      const module = domainOf(target);
      if (module) {
        const forms = importForms(code, spec);
        const gateSite = gateSites.get(rel)?.has(module) ?? false;
        const deadBranch = gateSite && forms.dynamic && !forms.staticValue && !personalEntries.has(target);
        if (deadBranch) continue; // 死分支：域关闭时不装载，既不可达也不往下走
        reachable.add(target);
      }
      visited.add(target);
      queue.push(target);
    }
  }
  return reachable;
}

// ── 主流程 ────────────────────────────────────────────────────────────────────

const backups = new Map();
let exitCode = 0;

try {
  for (const rel of GENERATED) backups.set(rel, readFileSync(join(repoRoot, rel)));

  const checkedIn = backups.get("web/src/lib/deploy-modules.generated.ts").toString("utf8");
  if (!/export const DEPLOY_PROFILE = "full";/.test(checkedIn)) {
    console.log("DEPLOY_CHUNKS_FAIL 签入的 deploy-modules.generated.ts 不是 full 档位；先还原 full 再跑本脚本");
    exitCode = 1;
  } else {
    const bun = resolveBun();
    console.log(`bun 可执行文件：${bun.command}${bun.shell ? "（经 shell 解析）" : ""}`);
    console.log(generate("full").trim());
    const full = build("full-baseline", bun);

    console.log(generate("personal").trim());
    const personal = build("personal", bun);

    console.log(generate("full").trim());
    const restored = build("full-restored", bun);

    // 域专属入口：full 清单里是入口、personal 清单里消失 = gating 生效。
    // --scope 只判读指定域组：过滤的是判读范围，不是判定口径。
    const inScope = (rel) => scopeKeys.includes(domainOf(rel));
    const fullDomainEntries = domainPaths.filter((rel) => inScope(rel) && full.entries.has(rel));
    const stillPresent = fullDomainEntries.filter((rel) => personal.entries.has(rel));
    const absent = fullDomainEntries.filter((rel) => !personal.entries.has(rel));
    // 域专属路径在 personal 清单里出现、但 full 里不是入口（不该发生，出现即说明清单漂移）。
    const appearedOnlyInPersonal = domainPaths.filter((rel) => inScope(rel) && personal.entries.has(rel) && !full.entries.has(rel));

    const { edges: allEdges, gated: allGated } = coreDepEdges(personal.entries);
    const edges = allEdges.filter((edge) => scopeKeys.includes(edge.module));
    const gated = allGated.filter((edge) => scopeKeys.includes(edge.module));

    console.log("");
    console.log("── 判据清单（预先声明，来源 .planning/domain-registry.md + deploy/profiles）──");
    const reachableFiles = domainReachableFiles(personal.entries);
    const reachableByDomain = new Map();
    for (const rel of reachableFiles) {
      const key = domainOf(rel);
      if (!key) continue;
      if (!reachableByDomain.has(key)) reachableByDomain.set(key, []);
      reachableByDomain.get(key).push(rel);
    }
    const scopedReachable = [...reachableFiles].filter((rel) => scopeKeys.includes(domainOf(rel)));
    for (const key of scopeKeys) {
      const paths = domainPaths.filter((rel) => domainOf(rel) === key);
      const entries = paths.filter((rel) => full.entries.has(rel));
      const gone = entries.filter((rel) => !personal.entries.has(rel));
      const left = entries.filter((rel) => personal.entries.has(rel));
      console.log(`  ${key}（${DOMAIN_RULES[key].registry}）：域专属路径 ${paths.length}，其中 full 清单入口 ${entries.length}，personal 缺席 ${gone.length}，personal 仍在 ${left.length}，域源码可达数 ${(reachableByDomain.get(key) ?? []).length}`);
      for (const rel of left) console.log(`      仍在产物：${rel}`);
    }
    console.log("── 排除项（token 撞名但归属另有其域）──");
    for (const item of EXCLUSIONS) {
      const hits = allSourceFiles.filter((rel) => rel.startsWith(item.prefix));
      console.log(`  ${item.prefix}（${hits.length} 个文件，不计入 ${item.module}）：${item.reason}`);
    }
    console.log("── 核心依赖被关域模块（CORE_DEPS，阻断项）──");
    if (edges.length === 0) {
      console.log("  无");
    } else {
      for (const edge of edges) {
        const gateSite = gateSites.get(edge.core)?.has(edge.module) ?? false;
        const why = !gateSite ? "" : edge.staticValue || !edge.dynamic ? "（gate 站点但未受保护：静态 import）" : "（gate 站点但未受保护：目标仍在 personal 清单）";
        console.log(`  [${edge.module}] 核心 ${edge.core} → 被关域 ${edge.domain}${why}`);
      }
    }
    console.log(`── gate 站点动态 import（gate 站点 + 纯动态 import + 目标不在 personal 清单，不计入 CORE_DEPS）：${gated.length} 条 ──`);
    for (const edge of gated) console.log(`  [${edge.module}] gate 站点 ${edge.core} → ${edge.domain}`);
    console.log("── 域源码可达数（personal 配置下核心沿 import 图可达的被关域源文件，阻断项）──");
    if (scopedReachable.length === 0) {
      console.log("  无：核心源码够不到任何被关域源文件");
    } else {
      for (const rel of scopedReachable) console.log(`  [${domainOf(rel)}] ${rel}`);
    }
    console.log("");

    const realFail = stillPresent.length + appearedOnlyInPersonal.length;
    console.log(`域专属缺席数 ${absent.length} / 真 FAIL 数 ${realFail} / CORE_DEPS 数 ${edges.length} / 域源码可达数 ${scopedReachable.length}（scope=${scopeLabel}）`);

    const realFailReasons = [];
    if (stillPresent.length > 0) realFailReasons.push(`域专属入口仍在 personal 产物：${stillPresent.join(" ")}`);
    if (appearedOnlyInPersonal.length > 0) realFailReasons.push(`域专属路径只在 personal 清单出现（清单漂移）：${appearedOnlyInPersonal.join(" ")}`);
    const driftReasons = [];
    if (restored.assetCount !== full.assetCount) driftReasons.push(`full 档位 dist/assets 文件数漂移：基线 ${full.assetCount} → 还原后 ${restored.assetCount}`);
    if (restored.entries.size !== full.entries.size) driftReasons.push(`full 档位清单入口数漂移：基线 ${full.entries.size} → 还原后 ${restored.entries.size}`);

    // 判定行同时给出「进展」（真 FAIL 与域专属缺席）与「缺口」（CORE_DEPS），两个数都在：
    // 真 FAIL 归零是真实进展，不能因为 CORE_DEPS 还堵着就把它从判定行里抹掉。
    // 判定行以 DEPLOY_CHUNKS_ 开头，但它不是末行（finally 块在其后还打印两行还原日志）——
    // 下游取判定行必须按前缀过滤（见文件头「判定行的取法」）。
    const progressNote =
      realFail === 0 ? `真FAIL=0（域专属入口全部缺席 ${absent.length} 个${absent.includes(DRAMA_PREVIS) ? `，含 ${DRAMA_PREVIS}` : ""}）` : `真FAIL=${realFail}（${realFailReasons.join("；")}）`;
    const gapNote = edges.length > 0 ? `CORE_DEPS=${edges.length}（核心依赖被关域模块，需接口化/归属重划，后续票）` : "CORE_DEPS=0（无核心依赖残留）";
    // 域源码可达数：域入口缺席之外的第二道口径——域源码从核心源码不可达。
    const reachNote =
      scopedReachable.length > 0
        ? `域源码可达数=${scopedReachable.length}（核心沿 import 图可达的被关域源文件：${scopedReachable.slice(0, 10).join(" ")}${scopedReachable.length > 10 ? " …" : ""}）`
        : "域源码可达数=0（personal 配置下核心源码够不到任何被关域源文件）";
    const driftNote = driftReasons.length > 0 ? ` ${driftReasons.join("；")}` : "";
    const scopeNote = `scope=${scopeLabel}`;
    // 产物体积：full 与 personal 两次构建的 dist 字节数，供 02-04 记录体积差值。
    const sizeNote = `产物字节 full=${full.distBytes} personal=${personal.distBytes}（差 ${personal.distBytes - full.distBytes}）`;

    if (realFailReasons.length > 0 || driftReasons.length > 0) {
      console.log(`DEPLOY_CHUNKS_FAIL ${scopeNote} ${progressNote} ${gapNote} ${reachNote}${driftNote} ${sizeNote} verdict ${verdictFingerprint()}`);
      exitCode = 1;
    } else if (edges.length > 0 || scopedReachable.length > 0) {
      console.log(`DEPLOY_CHUNKS_BLOCKED_CORE_DEPS ${scopeNote} ${progressNote} ${gapNote} ${reachNote} ${sizeNote} verdict ${verdictFingerprint()}`);
      exitCode = 1;
    } else {
      console.log(`DEPLOY_CHUNKS_OK ${scopeNote} ${progressNote} ${gapNote} ${reachNote} ${sizeNote} verdict ${verdictFingerprint()}`);
    }
  }
} catch (error) {
  console.log(`DEPLOY_CHUNKS_FAIL ${error instanceof Error ? error.message : String(error)}`);
  exitCode = 1;
} finally {
  for (const [rel, bytes] of backups) {
    try {
      writeFileSync(join(repoRoot, rel), bytes);
      console.log(`已还原生成产物：${rel}`);
    } catch (error) {
      console.log(`还原 ${rel} 失败：${error instanceof Error ? error.message : String(error)}`);
      exitCode = 1;
    }
  }
}

process.exitCode = exitCode;
