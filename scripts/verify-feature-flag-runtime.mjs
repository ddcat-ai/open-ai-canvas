#!/usr/bin/env node
/*
# reuse-check: none
出处说明（确实没有现成工具，故声明 none）：已检索仓库 scripts/ 下 13 个脚本——
  · 没有任何脚本探测 /api/admin/settings/features 或 /api/features（grep 命中 0）；
  · 有 7 个脚本做「登录 + 打后端 API 断言」（verify-console-policy / -aspects-off /
    -team-mailbox-e2e / -agent-bridge-e2e / -dsh-e2e / -dramagon-pi-parity /
    -personal-hooks），但它们各自绑死自己的判据（policy 三实现、Agent run、画布钩子…），
    没有可复用的公共探测模块，本脚本不复用其中任何一份代码。
  → 结论：判据内容是新的，形态沿用仓库既有脚本（node + fetch + 环境变量开关）。
（标记写在块注释里：门禁按行首 `# reuse-check:` 匹配，而 `#` 在 JS 里不是注释语法。）
*/
/**
 * 功能开放开关的**运行时组合判据**（2026-12-09 组合测试产物化）。
 *
 * 对真实后端跑若干开关组合，逐组验三件事：
 *   1. 写入开关后，前台公开接口 /api/features 返回的开关与写入的**逐项一致**（前台显示不会脱节）；
 *   2. 被开关守着的接口：**开关关着 → 真拒绝（403 + 可读原因）**，开着 → 不因该开关被拒；
 *   3. **角色分层**：插件中心这类「admin 豁免」的功能，管理面 admin 仍可达，使用面普通用户受限。
 *
 * 用法（两种参数写法都认：`--name=value` 与 `--name value`）：
 *   FEATURE_FLAG_E2E=1 node scripts/verify-feature-flag-runtime.mjs \
 *     --base http://127.0.0.1:8080 --cookie <admin会话> --user-cookie <普通用户会话>
 *
 * 三条硬纪律（2026-12-09 实测事故）：
 *   ① **环境门**：本脚本会真实改写平台开关，没设 FEATURE_FLAG_E2E=1 时打印 SKIP 并以 0 退出——
 *      没有环境的机器上它不是失败（与仓库其它 E2E 判据同一口径）。
 *   ② **快照还原**：跑之前先读当前开关，结束（无论成败）后原样写回。判据不得在被测系统留下改动
 *      ——此前版本跑完把共享后端的开关停在最后一组，本轮实测把开发实例留在了「全关」。
 *   ③ **参数两种写法都认**：只认等号形式时，照文档里的空格写法跑会静默拿到空值，
 *      表现为 401 或连错实例，很难查。
 */

import { readFileSync } from "node:fs";

const args = process.argv.slice(2);
/** 两种写法都要认：`--name=value` 与 `--name value`。 */
const argOf = (name, fallback) => {
  const inline = args.find((a) => a.startsWith(`--${name}=`));
  if (inline) return inline.slice(name.length + 3);
  const index = args.indexOf(`--${name}`);
  if (index >= 0 && args[index + 1] && !args[index + 1].startsWith("--")) return args[index + 1];
  return fallback;
};
const BASE = argOf("base", "http://127.0.0.1:8080");
// cookie 惰性读：给了 --cookie 就不碰文件（Windows 下 /tmp 路径会解析成 D:\tmp）。
const COOKIE = argOf("cookie", "") || (() => {
  try {
    const line = readFileSync("/tmp/dev-cookie.txt", "utf8").split("\n").find((l) => l.includes("open_ai_canvas_session"));
    return line ? line.split("\t").pop().trim() : "";
  } catch {
    return "";
  }
})();

const FLAGS = [
  "shortDramaEnabled", "taskCenterEnabled", "creditsEnabled", "teamsEnabled", "customChannelsEnabled",
  "inspirationSourcesVisible", "imageWorkbenchEnabled", "videoWorkbenchEnabled", "ecommerceEnabled",
  "ecommerceVideoEnabled", "frontendModelsEnabled", "pluginCenterEnabled", "systemPluginsVisibleToUsers",
];

const ALL_ON = Object.fromEntries(FLAGS.map((f) => [f, true]));
const ALL_OFF = Object.fromEntries(FLAGS.map((f) => [f, false]));

const COMBOS = [
  { name: "全开", flags: ALL_ON },
  { name: "全关", flags: ALL_OFF },
  {
    name: "依赖违例（电商开但图片/视频关；团队开但积分关）",
    flags: { ...ALL_ON, imageWorkbenchEnabled: false, videoWorkbenchEnabled: false, creditsEnabled: false },
  },
  {
    name: "父关子开（电商关、商品视频开）",
    flags: { ...ALL_ON, ecommerceEnabled: false },
  },
  {
    name: "只开短剧",
    flags: { ...ALL_OFF, shortDramaEnabled: true },
  },
];

/** 被开关守着的 GET 接口：开了不该因这个开关被拒，关了一定 403。 */
const GUARDED = [
  { feature: "shortDramaEnabled", path: "/api/projects" },
  { feature: "teamsEnabled", path: "/api/teams" },
  // 插件中心特殊：守卫中间件里 **admin 直接放行**（plugin.go:312），
  // 只有普通用户受开关限制 → 「管理面永远可达，使用面受开关管」。
  { feature: "pluginCenterEnabled", path: "/api/plugins", adminExempt: true },
];

/** 普通用户会话（cookie）——用于验「使用面受限」。没给就跳过普通用户那几项。 */
const USER_COOKIE = argOf("user-cookie", "");

// 环境门：没开就不跑，更不能碰被测系统的开关。
if (process.env.FEATURE_FLAG_E2E !== "1") {
  console.log("SKIP: 需要 FEATURE_FLAG_E2E=1（本脚本会真实改写平台开关，跑完会原样写回）。");
  process.exit(0);
}

async function call(path, options = {}, cookie = COOKIE) {
  const response = await fetch(BASE + path, {
    ...options,
    headers: { "Content-Type": "application/json", ...(cookie ? { Cookie: "open_ai_canvas_session=" + cookie } : {}), ...(options.headers || {}) },
  });
  let body = null;
  try { body = await response.json(); } catch { /* 非 JSON */ }
  return { status: response.status, body };
}

let failures = 0;
function check(label, ok, detail) {
  if (!ok) failures++;
  console.log(`${ok ? "PASS" : "FAIL"}  ${label}${ok ? "" : "  → " + detail}`);
}

// 快照：跑之前先读当前开关（读不到就直接退出，绝不盲改）。
const before = await call("/api/admin/settings/features");
const beforeFeatures = (before.body && before.body.data && before.body.data.features) || {};
const ORIGINAL = Object.fromEntries(FLAGS.map((flag) => [flag, beforeFeatures[flag]]));
if (before.status !== 200 || FLAGS.some((flag) => typeof ORIGINAL[flag] !== "boolean")) {
  console.error(`读不到当前开关（status=${before.status}）——管理员会话无效或后端不可达。不改动任何状态，退出。`);
  console.error("需要：--cookie <管理员会话>，或先启动后端。");
  process.exit(1);
}
console.log("已快照当前开关，跑完会原样写回。");

try {
  for (const combo of COMBOS) {
    console.log(`\n=== 组合：${combo.name} ===`);
    const patch = await call("/api/admin/settings/features", { method: "PATCH", body: JSON.stringify(combo.flags) });
    check("写入开关成功", patch.status === 200, `status=${patch.status} ${JSON.stringify(patch.body).slice(0, 160)}`);

    const pub = await call("/api/features");
    check("前台公开接口可读", pub.status === 200, `status=${pub.status}`);
    const published = (pub.body && pub.body.data && pub.body.data.features) || {};
    const mismatched = FLAGS.filter((flag) => published[flag] !== combo.flags[flag]);
    check("前台拿到的开关与写入的逐项一致（前台显示不会脱节）", mismatched.length === 0, `不一致项：${mismatched.join(",")}`);

    for (const guard of GUARDED) {
      const on = combo.flags[guard.feature];
      // 管理面（admin）：开关关着也不该因这个开关被拒（admin 豁免）。
      const asAdmin = await call(guard.path);
      if (on) {
        check(`[管理面] ${guard.feature}=开 → ${guard.path} 不因该开关被拒`, asAdmin.status !== 403, `status=${asAdmin.status} ${JSON.stringify(asAdmin.body).slice(0, 120)}`);
      } else if (guard.adminExempt) {
        check(`[管理面] ${guard.feature}=关 → ${guard.path} 仍可达（admin 豁免：管理面永远可达）`, asAdmin.status !== 403, `status=${asAdmin.status}`);
      } else {
        const rejected = asAdmin.status === 403;
        const reason = asAdmin.body && asAdmin.body.reason ? asAdmin.body.reason : asAdmin.body && asAdmin.body.msg;
        check(`[管理面] ${guard.feature}=关 → ${guard.path} 被拒且有可读原因`, rejected && Boolean(reason), `status=${asAdmin.status} body=${JSON.stringify(asAdmin.body).slice(0, 140)}`);
      }
      // 使用面（普通用户）：开关关着必须被拒；开着不该因这个开关被拒。
      if (!USER_COOKIE) continue;
      const asUser = await call(guard.path, {}, USER_COOKIE);
      if (on) {
        check(`[使用面] ${guard.feature}=开 → ${guard.path} 不因该开关被拒`, asUser.status !== 403, `status=${asUser.status} ${JSON.stringify(asUser.body).slice(0, 120)}`);
      } else {
        const rejected = asUser.status === 403;
        const reason = asUser.body && asUser.body.reason ? asUser.body.reason : asUser.body && asUser.body.msg;
        check(`[使用面] ${guard.feature}=关 → ${guard.path} 被拒且有可读原因`, rejected && Boolean(reason), `status=${asUser.status} body=${JSON.stringify(asUser.body).slice(0, 140)}`);
      }
    }
  }
} finally {
  // 还原：无论成败都把开关写回跑之前的状态（判据不得在被测系统留改动）。
  const restore = await call("/api/admin/settings/features", { method: "PATCH", body: JSON.stringify(ORIGINAL) });
  console.log(
    restore.status === 200
      ? "\n=== 已把开关还原到跑之前的状态 ==="
      : `\n=== 还原失败（status=${restore.status}）——请手动把功能开放开关恢复原状 ===`,
  );
}

console.log("\n" + (failures === 0 ? "全部通过" : `${failures} 项失败`));
process.exit(failures ? 1 : 0);
