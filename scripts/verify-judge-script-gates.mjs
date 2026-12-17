#!/usr/bin/env node
/*
# reuse-check: none
出处说明（确实没有现成工具，故声明 none）：已用 `ls scripts/*.mjs` 全量枚举仓库 scripts/ 下
13 个 .mjs（另 4 个 .py、4 个 .sh、1 个 .ts），逐个核对过用途：
  · verify-*.mjs 11 个 + measure-deploy-profile-sizes.mjs + build-deploy-profile.mjs ——
    全部是「对某个产物 / 某个实例跑断言并打印判定行」的判据脚本或构建器；
  · 没有任何一个脚本会读取**别的 .mjs 的源码**去判断它自身是否带环境门 / 是否会真判红
    （唯一读别人源码的是 measure-deploy-profile-sizes.mjs，它读 verify-deploy-profile-chunks.mjs
    只是为了抽取 DOMAIN_RULES / EXCLUSIONS 两个常量，判据内容完全不同，不可复用）。
  → 结论：判据内容是新的。形态沿用仓库既有判据脚本（node + 只读文件扫描 + 环境变量开关）。
（标记写在块注释里：门禁按行首 `# reuse-check:` 匹配，而 `#` 在 JS 里不是注释语法。）
*/
/**
 * **判据脚本的门禁**（门禁的门禁）：检查 scripts/ 下的判据脚本自己有没有把「判据不通过」
 * 真的变成非零退出，以及有没有环境门。
 *
 * 背景（2026-12-09 实测）：判据脚本可能「从没真跑过」却报绿——
 *   ① 脚本头声明了环境门，代码里却从不检查该环境变量 → 环境门形同虚设；
 *   ② 脚本算出了失败项，却不据此退出 → 判据红在机器上看起来是绿。
 *   本轮实测到的两个真实实例都在 scripts/measure-deploy-profile-sizes.mjs（已修）与
 *   scripts/verify-deploy-profile-chunks.mjs（样板）。
 *
 * 判定两件事（对每个 scripts/verify-*.mjs，跳过本脚本自己）：
 *   ① 环境门：代码里真的读某个环境变量并与字面量比较（!== / ===），且存在「SKIP → 退出 0」路径；
 *      或存在**能力门**（skip() 之类的函数：前置不齐就打印 SKIP 并退出 0）——
 *      两者都满足「没有环境的机器上它不是失败」这条实质要求。
 *   ② 真判红：代码里存在一条**判据不通过就非零退出**的路径。
 *
 * 判定方式不靠单条 grep：先剥掉注释（行注释 / 块注释，字符串与模板字面量内的不算），
 * 再识别 process.exit(1) / process.exitCode = 1 / exit(1) / process.exit(<含 1 的表达式>) /
 * process.exitCode = <被赋过 1 的变量> 等常见写法。注释里承诺不算数。
 *
 * 豁免名单：少数脚本按设计不该有环境门（推送前编排器、CI 常驻的静态检查）。
 * 豁免必须写明理由，且**每次运行都打印出来**，不许静默跳过；豁免只免环境门，真判红仍必查。
 *
 * 环境门：JUDGE_GATES=1 才真跑；缺省打印 SKIP 并以 0 退出——没有环境的机器上它不是失败。
 *
 * 用法：
 *   JUDGE_GATES=1 node scripts/verify-judge-script-gates.mjs
 *
 * 输出：逐脚本判定表 + 总结行 JUDGE_GATES_OK / JUDGE_GATES_FAIL。
 * 判定失败的脚本名 / 缺项 / 豁免理由都在表里，不靠人看表。
 */

import { readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const SCRIPTS_DIR = path.join(ROOT, "scripts");
const SELF = "verify-judge-script-gates.mjs";

// 环境门必须排在读仓库文件之前：否则没开环境的机器上会先崩掉，
// 看起来像「判据报错」，实际是「判据从没跑过」。
if (process.env.JUDGE_GATES !== "1") {
  console.log("SKIP: 需要 JUDGE_GATES=1（纯静态扫描，无外部依赖）。");
  process.exit(0);
}

/**
 * 豁免名单：只豁免「环境门」这一项，真判红仍然必查。
 * 每条必须写明理由——理由不成立时门禁就退化成「什么都判过」。
 */
const EXEMPTIONS = [
  {
    file: "verify-before-push.mjs",
    rule: "env-gate",
    reason:
      "推送前本地验证的**编排器**（自己 spawn 各项检查并汇总退出码），不是判据本体。" +
      "它必须无条件运行：加环境门会让「推送前验证」在没开开关的机器上被整体跳过，" +
      "反而制造假绿。",
  },
  {
    file: "verify-deploy-profile-generated.mjs",
    rule: "env-gate",
    reason:
      "**静态一致性检查**（生成物与档位档案逐字节比对），已接线进 CI 常驻任务" +
      "（.github/workflows/quality.yml:115 与 scripts/verify-before-push.mjs:110）。" +
      "它不需要外部实例，也**不应该**有环境门——加了就等于让 CI 静默跳过这条检查。",
  },
];

// ── 源码扫描工具 ──────────────────────────────────────────────────────────────

/**
 * 剥掉注释；字符串 / 模板字面量的**内容**按 keepStrings 决定是否保留。
 * 判定必须基于**代码**：注释里写「失败以非零退出」不算数；字符串里写
 * "process.exit(1)" 同样不算数（那是文案，不是可执行路径）。
 */
function stripComments(source, keepStrings = true) {
  let out = "";
  let i = 0;
  const n = source.length;
  while (i < n) {
    const ch = source[i];
    const next = source[i + 1];

    // 行注释
    if (ch === "/" && next === "/") {
      while (i < n && source[i] !== "\n") i++;
      continue;
    }
    // 块注释
    if (ch === "/" && next === "*") {
      i += 2;
      while (i < n && !(source[i] === "*" && source[i + 1] === "/")) i++;
      i += 2;
      out += " ";
      continue;
    }
    // 普通字符串
    if (ch === '"' || ch === "'") {
      const quote = ch;
      out += ch;
      i++;
      while (i < n) {
        if (source[i] === "\\") {
          if (keepStrings) out += source.slice(i, i + 2);
          i += 2;
          continue;
        }
        const c = source[i];
        if (c === quote) {
          out += c;
          i++;
          break;
        }
        if (keepStrings) out += c;
        i++;
      }
      continue;
    }
    // 模板字面量：${ } 里的内容是代码（保留），其余是文案（按 keepStrings 决定）
    if (ch === "`") {
      out += ch;
      i++;
      while (i < n) {
        if (source[i] === "\\") {
          if (keepStrings) out += source.slice(i, i + 2);
          i += 2;
          continue;
        }
        if (source[i] === "$" && source[i + 1] === "{") {
          const inner = readTemplateInterpolation(source, i + 2);
          out += "${" + stripComments(inner.text, keepStrings) + "}";
          i = inner.next;
          continue;
        }
        const c = source[i];
        if (c === "`") {
          out += c;
          i++;
          break;
        }
        if (keepStrings) out += c;
        i++;
      }
      continue;
    }
    // 正则字面量：保守处理——只有前一个有效字符像「表达式开头」时才当正则，
    // 避免把除法 a / b 误当正则吞掉后面的代码。
    if (ch === "/" && next !== "/" && next !== "*") {
      const prev = lastSignificant(out);
      if (prev && "(,=:{[!&|?+-*%^~<>".includes(prev)) {
        const close = source.indexOf("/", i + 1);
        const newline = source.indexOf("\n", i + 1);
        if (close > 0 && (newline < 0 || close < newline)) {
          out += source.slice(i, close + 1);
          i = close + 1;
          continue;
        }
      }
    }
    out += ch;
    i++;
  }
  return out;
}

/** 读模板字面量里 ${ ... } 的内部（配平花括号），返回 { text, next }。 */
function readTemplateInterpolation(source, start) {
  let depth = 1;
  let i = start;
  const n = source.length;
  while (i < n && depth > 0) {
    const c = source[i];
    if (c === "\\") {
      i += 2;
      continue;
    }
    if (c === '"' || c === "'" || c === "`") {
      const quote = c;
      i++;
      while (i < n) {
        if (source[i] === "\\") {
          i += 2;
          continue;
        }
        if (source[i] === quote) {
          i++;
          break;
        }
        i++;
      }
      continue;
    }
    if (c === "{") depth++;
    else if (c === "}") {
      depth--;
      if (depth === 0) return { text: source.slice(start, i), next: i + 1 };
    }
    i++;
  }
  return { text: source.slice(start, i), next: i };
}

function lastSignificant(text) {
  for (let i = text.length - 1; i >= 0; i--) {
    if (!/\s/.test(text[i])) return text[i];
  }
  return "";
}

/** 从 `{` 起配平取出一个块的内容（跳过字符串与模板字面量里的花括号）。 */
function readBalancedBlock(code, openIndex) {
  let depth = 0;
  let i = openIndex;
  while (i < code.length) {
    const c = code[i];
    if (c === "\\") {
      i += 2;
      continue;
    }
    if (c === '"' || c === "'" || c === "`") {
      const quote = c;
      i++;
      while (i < code.length) {
        if (code[i] === "\\") {
          i += 2;
          continue;
        }
        if (code[i] === quote) break;
        i++;
      }
      i++;
      continue;
    }
    if (c === "{") depth++;
    else if (c === "}") {
      depth--;
      if (depth === 0) return code.slice(openIndex + 1, i);
    }
    i++;
  }
  return code.slice(openIndex + 1);
}

/** 从 `(` 起配平取出一个调用的实参文本。 */
function readCallArguments(code, openIndex) {
  let depth = 0;
  let i = openIndex;
  while (i < code.length) {
    const c = code[i];
    if (c === '"' || c === "'" || c === "`") {
      const quote = c;
      i++;
      while (i < code.length) {
        if (code[i] === "\\") {
          i += 2;
          continue;
        }
        if (code[i] === quote) break;
        i++;
      }
      i++;
      continue;
    }
    if (c === "(") depth++;
    else if (c === ")") {
      depth--;
      if (depth === 0) return code.slice(openIndex + 1, i);
    }
    i++;
  }
  return code.slice(openIndex + 1);
}

/**
 * 判据是否真的会「红」：存在一条判据不通过就非零退出的路径。
 * 识别写法：process.exit(1) / exit(1) / process.exitCode = 1 /
 * process.exit(<含 1 的表达式>) / process.exitCode = <被赋过 1 的变量>。
 */
function hasRedPath(code) {
  const reasons = [];

  // ① process.exitCode = <表达式>
  const exitCodeAssign = /\bprocess\.exitCode\s*=\s*([^;\n]+)/g;
  let match;
  while ((match = exitCodeAssign.exec(code)) !== null) {
    const value = match[1].trim();
    if (/^1\b/.test(value)) {
      reasons.push(`process.exitCode = ${value}`);
      continue;
    }
    const varMatch = /^([A-Za-z_$][\w$]*)\s*$/.exec(value);
    if (varMatch && new RegExp(`\\b${varMatch[1]}\\s*=\\s*1\\b`).test(code)) {
      reasons.push(`process.exitCode = ${varMatch[1]}（该变量被赋 1）`);
      continue;
    }
    if (/\b1\b/.test(value)) reasons.push(`process.exitCode = ${value}`);
  }

  // ② exit(...) 调用：实参里出现字面量 1 即为红路径（process.exit / 裸 exit 都算）
  const callSites = /\b(?:process\.)?exit\s*\(/g;
  while ((match = callSites.exec(code)) !== null) {
    const openIndex = code.indexOf("(", match.index);
    const args = readCallArguments(code, openIndex);
    if (/(^|[^.\w])1([^.\w]|$)/.test(args)) reasons.push(`exit(${args.trim()})`);
    const varMatch = /^([A-Za-z_$][\w$]*)\s*$/.exec(args.trim());
    if (varMatch && new RegExp(`\\b${varMatch[1]}\\s*=\\s*1\\b`).test(code)) {
      reasons.push(`exit(${varMatch[1]})（该变量被赋 1）`);
    }
    callSites.lastIndex = openIndex + 1;
  }

  return { ok: reasons.length > 0, reasons };
}

/**
 * 判据是否真的有「环境门」：没有环境的机器上必须 SKIP 而不是失败。
 * 两种形态都算数：
 *   (a) 环境开关门：代码里读某个环境变量并与字面量比较（!== / ===），且有 SKIP → 退出 0 路径；
 *   (b) 能力门：skip() 之类的函数——前置不齐就打印 SKIP 并退出 0——且至少被调用一次。
 *
 * codeView  = 剥注释 + 抹掉字符串内容（只看可执行代码）；
 * textView  = 剥注释 + 保留字符串内容（SKIP 是输出文案，在字符串里）。
 */
function hasEnvGate(codeView, textView) {
  const reasons = [];

  // (a) 环境开关门
  const envCompare = /\bprocess\.env\.([A-Z][A-Z0-9_]*)\s*(===|!==)\s*("[^"]*"|'[^']*'|\d+)/g;
  let match;
  const envVars = [];
  while ((match = envCompare.exec(codeView)) !== null) envVars.push(match[1]);
  const hasSkipOutput = /\bSKIP\b/.test(textView);
  const hasExitZero = /\bexit\s*\(\s*0\s*\)/.test(codeView);
  if (envVars.length > 0 && hasSkipOutput && hasExitZero) {
    reasons.push(`环境开关门（${envVars.join(" / ")}）+ SKIP 退出 0`);
  }

  // (b) 能力门：定义一个「退出 0」的函数（前置不齐时跳过），且至少被调用一次。
  //     函数体必须**配平花括号**取：模板字面量里有 ${...} 时，用 [^}]* 截会把函数体切碎
  //     （verify-dsh-e2e.mjs 的 skip() 就是这种形态，曾被误判成「没有能力门」）。
  const skipDefs = /\bfunction\s+([A-Za-z_$][\w$]*)\s*\([^)]*\)\s*\{/g;
  while ((match = skipDefs.exec(codeView)) !== null) {
    const name = match[1];
    const openIndex = codeView.indexOf("{", match.index);
    const body = readBalancedBlock(codeView, openIndex);
    if (!/\bexit\s*\(\s*0\s*\)/.test(body)) continue;
    const called = new RegExp(`\\b${name}\\s*\\(`).test(codeView.replace(match[0], ""));
    if (called && hasSkipOutput) reasons.push(`能力门（${name}() → SKIP 退出 0）`);
    skipDefs.lastIndex = openIndex + 1;
  }
  // 箭头函数形态：const skip = (reason) => { ... }
  const skipArrows = /\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:\([^)]*\)|[A-Za-z_$][\w$]*)\s*=>\s*\{/g;
  while ((match = skipArrows.exec(codeView)) !== null) {
    const name = match[1];
    const openIndex = codeView.indexOf("{", match.index);
    const body = readBalancedBlock(codeView, openIndex);
    if (!/\bexit\s*\(\s*0\s*\)/.test(body)) continue;
    const called = new RegExp(`\\b${name}\\s*\\(`).test(codeView.replace(match[0], ""));
    if (called && hasSkipOutput) reasons.push(`能力门（${name}() → SKIP 退出 0）`);
    skipArrows.lastIndex = openIndex + 1;
  }

  return { ok: reasons.length > 0, reasons };
}

// ── 门禁接线位置（信息项，不参与判定） ───────────────────────────────────────

function readWiring() {
  const sources = [];
  for (const rel of [".github/workflows/quality.yml", "scripts/verify-before-push.mjs"]) {
    try {
      sources.push({ rel, text: readFileSync(path.join(ROOT, rel), "utf8") });
    } catch {
      // 文件缺失不算门禁自身的失败，只是没有接线信息
    }
  }
  return (scriptName) => {
    const hits = [];
    for (const source of sources) {
      source.text.split(/\r?\n/).forEach((line, index) => {
        if (line.includes(scriptName) && !line.trim().startsWith("*") && !line.trim().startsWith("//")) {
          hits.push(`${source.rel}:${index + 1}`);
        }
      });
    }
    return hits;
  };
}

// ── 主流程 ────────────────────────────────────────────────────────────────────

function listScripts(prefix) {
  return readdirSync(SCRIPTS_DIR)
    .filter((name) => name.startsWith(prefix) && name.endsWith(".mjs"))
    .sort();
}

function inspect(file) {
  const full = path.join(SCRIPTS_DIR, file);
  const source = readFileSync(full, "utf8");
  const codeView = stripComments(source, false); // 只看代码：字符串内容不算可执行路径
  const textView = stripComments(source, true); // 保留文案：SKIP 是输出文本
  const gate = hasEnvGate(codeView, textView);
  const red = hasRedPath(codeView);
  return { file, gate, red };
}

function main() {
  const wiring = readWiring();
  const rows = [];

  // 判定范围：scripts/verify-*.mjs（含本脚本，跳过自己）
  for (const file of listScripts("verify-")) {
    if (file === SELF) continue;
    const result = inspect(file);
    const exemption = EXEMPTIONS.find((item) => item.file === file && item.rule === "env-gate");
    const envGateOk = result.gate.ok || Boolean(exemption);
    rows.push({
      ...result,
      scope: "判定",
      envGateOk,
      redOk: result.red.ok,
      exemption,
      wiring: wiring(file),
    });
  }

  // 参考范围：measure-*.mjs 只报不判（判定范围按需求限定在 verify-*.mjs）
  for (const file of listScripts("measure-")) {
    const result = inspect(file);
    const exemption = EXEMPTIONS.find((item) => item.file === file && item.rule === "env-gate");
    const envGateOk = result.gate.ok || Boolean(exemption);
    rows.push({
      ...result,
      scope: "参考",
      envGateOk,
      redOk: result.red.ok,
      exemption,
      wiring: wiring(file),
    });
  }

  console.log("| 脚本 | 范围 | 环境门 | 真判红 | 豁免 | 门禁接线 | 结论 |");
  console.log("| --- | --- | --- | --- | --- | --- | --- |");
  for (const row of rows) {
    const gateText = row.envGateOk ? (row.exemption ? "豁免" : "有") : "缺";
    const redText = row.redOk ? "有" : "缺";
    const exemptionText = row.exemption ? "是" : "—";
    const wiringText = row.wiring.length > 0 ? row.wiring.join(" / ") : "未接线";
    const verdict = row.envGateOk && row.redOk ? "合格" : row.envGateOk ? "缺判红" : row.redOk ? "缺环境门" : "两者皆缺";
    console.log(`| ${row.file} | ${row.scope} | ${gateText} | ${redText} | ${exemptionText} | ${wiringText} | ${verdict} |`);
    if (row.exemption) console.log(`    └ 豁免理由（${row.exemption.rule}）：${row.exemption.reason}`);
    if (!row.envGateOk && !row.exemption) {
      console.log(`    └ 缺环境门：代码里既没有环境变量与字面量的比较，也没有「SKIP → 退出 0」的能力门`);
    }
    if (!row.redOk) {
      console.log(`    └ 缺真判红：代码里找不到判据不通过就非零退出的路径`);
    }
  }

  const judged = rows.filter((row) => row.scope === "判定");
  const failed = judged.filter((row) => !row.envGateOk || !row.redOk);
  const exemptCount = judged.filter((row) => Boolean(row.exemption)).length;
  const unwired = judged.filter((row) => row.wiring.length === 0).map((row) => row.file);

  console.log("");
  console.log(
    `判定范围 ${judged.length} 个 verify-*.mjs（跳过自己）；` +
      `环境门缺失 ${judged.filter((row) => !row.envGateOk).length} 个；` +
      `真判红缺失 ${judged.filter((row) => !row.redOk).length} 个；` +
      `豁免 ${exemptCount} 个（只免环境门，真判红仍必查）。`,
  );
  console.log(`参考行 ${rows.length - judged.length} 个 measure-*.mjs（只报不判）。`);
  console.log(`未接线（信息项，不判红）：${unwired.length > 0 ? unwired.join("、") : "无"}`);

  if (failed.length > 0) {
    console.error("");
    console.error("JUDGE_GATES_FAIL 下列判据脚本缺少必要门禁：");
    for (const row of failed) {
      const missing = [];
      if (!row.envGateOk) missing.push("环境门");
      if (!row.redOk) missing.push("真判红");
      console.error(`  x ${row.file}：缺 ${missing.join("、")}`);
    }
    console.error("  判据脚本「从没真跑过却报绿」或「判红不退出」都会让门禁失去意义；");
    console.error("  若按设计确实不需要该门禁，写进脚本里的 EXEMPTIONS 名单并写明理由，不许静默跳过。");
    process.exit(1);
  }

  console.log("");
  console.log("JUDGE_GATES_OK 全部判定范围内的判据脚本都有环境门与真判红路径。");
}

main();
