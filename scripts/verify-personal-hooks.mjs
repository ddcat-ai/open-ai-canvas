#!/usr/bin/env node
// H3 判据的可执行化：生成 personal 档位 → 起一个独立数据目录的后端 → 触发一次任务创建与一次任务终态
// → 断言日志里五个被关域钩子零执行痕迹 → 还原 full 档位并停后端。
//
// 判据原文（.planning/01-VERIFICATION.md 人工项 H3）：
//   启动 personal 构建的后端，观察日志：无短剧唤醒、无电商提示词改写、无团队授权、无方舟素材校验、
//   无站点流量清理循环 → 五个钩子体均无执行痕迹。
//
// ── 为什么必须带正控 ──────────────────────────────────────────────────────────
// 这五个钩子体在成功路径上**基本不写日志**（只有失败分支才 slog/log.Printf）。
// 所以「日志里没有痕迹」本身是可空真命题：后端没起来、请求没打到、任务没进终态时它同样成立。
// 本脚本因此要求三条正控同时成立，否则判 FAIL 而不是 OK：
//   ① 后端就绪（GET /api/auth/settings 返回 200）
//   ② 日志管线确实在写（故意打一个 4xx，日志里必须出现 "http request"）
//   ③ 任务真的被创建并走到终态（worker 处理过 → AfterTask 钩子调用点确实执行过）
//
// 另附一条装配面痕迹：电商播种日志（builtin ecommerce knowledge ready / industry taxonomy ready）
// 由 ModuleEnabled("ecommerce") 门控，personal 下必须缺席。
//
// ── 环境门与能力门 ────────────────────────────────────────────────────────────
// PERSONAL_E2E=1 才真跑。还需要一个可路由的模型来源，否则任务建不出来、终态不可达，
// 判据无法执行：给 PERSONAL_E2E_SEED_DATA_DIR（复制一份已有数据目录）或 YINGCE_LLM_MODEL 之一即可；
// 两者都没有时打印 SKIP（能力不足，不是失败）。
//
// 环境变量：
//   PERSONAL_E2E=1                 打开环境门
//   PERSONAL_E2E_ADDR              监听地址（默认 127.0.0.1:8099，避开在跑的 8080）
//   PERSONAL_E2E_DATA_DIR          独立数据目录（默认 .local/personal-hooks-data，脚本启动前清空）
//   PERSONAL_E2E_SEED_DATA_DIR     可选：从已有数据目录复制（带渠道与账号）
//   PERSONAL_E2E_USERNAME/PASSWORD 登录账号（默认 verifyadmin / Verify#2026；无种子目录时改为注册首个管理员）
//   PERSONAL_E2E_GO                go 可执行文件（默认 go）
//   PERSONAL_E2E_TIMEOUT_MS        就绪与终态轮询上限（默认 180000）
//   YINGCE_LLM_*                   原样透传给后端（系统渠道来源）
//
// 输出：末行 PERSONAL_HOOKS_OK / PERSONAL_HOOKS_FAIL / SKIP。FAIL 以非零退出。

import { execFileSync, spawn } from "node:child_process";
import { closeSync, existsSync, mkdirSync, openSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const GO = process.env.PERSONAL_E2E_GO || "go";
const ADDR = process.env.PERSONAL_E2E_ADDR || "127.0.0.1:8099";
const BASE = `http://${ADDR}`;
const DATA_DIR = resolve(repoRoot, process.env.PERSONAL_E2E_DATA_DIR || ".local/personal-hooks-data");
const SEED_DIR = process.env.PERSONAL_E2E_SEED_DATA_DIR ? resolve(repoRoot, process.env.PERSONAL_E2E_SEED_DATA_DIR) : "";
const USERNAME = process.env.PERSONAL_E2E_USERNAME || "verifyadmin";
const PASSWORD = process.env.PERSONAL_E2E_PASSWORD || "Verify#2026";
const TIMEOUT_MS = Number(process.env.PERSONAL_E2E_TIMEOUT_MS || 180_000);
const LOG_PATH = resolve(repoRoot, ".local/logs/personal-hooks.log");
const BINARY_DIR = resolve(repoRoot, ".local/tmp/personal-hooks");
const BINARY = join(BINARY_DIR, "yingce-server");

const GENERATED = ["backend/internal/app/modules_generated.go", "web/src/lib/deploy-modules.generated.ts"];
const TERMINAL = new Set(["succeeded", "failed", "cancelled"]);

// 五个被关域钩子的执行痕迹。
const HOOK_MARKERS = {
  drama: { label: "短剧唤醒（AfterTask 钩子）", patterns: [/drama scheduler/i, /drama tick/i, /drama dispatch/i, /drama job sync/i, /drama tail backfill/i, /drama recoverable/i, /wakeDrama/i] },
  ecommerce: { label: "电商提示词改写（WorkbenchTaskPreparer 钩子）", patterns: [/ecommerce direction/i, /ecommerce plan claims/i, /ecommerce directions/i, /prepareEcommerce/i] },
  teams: { label: "团队授权（TeamAuthorizer 钩子）", patterns: [/团队授权/, /authorizeQueuedTeamTask/i, /team authoriz/i] },
  ark: { label: "方舟素材校验（PortraitReferenceValidator 钩子）", patterns: [/方舟素材/, /validateArkPortrait/i, /ark portrait/i] },
  traffic: { label: "站点流量清理循环（SiteTrafficCleaner 钩子）", patterns: [/site traffic cleanup/i, /startSiteTrafficCleanup/i] },
};

// 装配面痕迹：与钩子无关但同样由 ModuleEnabled 门控，personal 下必须缺席。
const ASSEMBLY_MARKERS = {
  ecommerce: { label: "电商播种（ModuleEnabled(\"ecommerce\")）", patterns: [/builtin ecommerce knowledge ready/i, /industry taxonomy ready/i] },
};

function skip(reason) {
  console.log(`SKIP ${reason}`);
  process.exit(0);
}

if (process.env.PERSONAL_E2E !== "1") {
  skip("PERSONAL_E2E != 1；需要 go，且本脚本会真实改写生成产物并起一个独立后端");
}
if (SEED_DIR === "" && !process.env.YINGCE_LLM_MODEL) {
  skip("缺少可路由的模型来源：给 PERSONAL_E2E_SEED_DATA_DIR 或 YINGCE_LLM_MODEL，否则任务建不出来、终态不可达，H3 判据无法执行");
}

function run(command, args, cwd) {
  try {
    return execFileSync(command, args, { cwd, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"], maxBuffer: 64 * 1024 * 1024 });
  } catch (error) {
    const stderr = typeof error?.stderr === "string" ? error.stderr.trim() : "";
    const tail = stderr === "" ? "" : `：${stderr.split("\n").slice(-8).join(" | ")}`;
    throw new Error(`${command} ${args.join(" ")}（cwd=${cwd}）失败${tail}`);
  }
}

function sleep(ms) {
  return new Promise((resolve_) => setTimeout(resolve_, ms));
}

let cookie = "";

async function api(path, { method = "GET", body, allowError = false } = {}) {
  const headers = {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (cookie !== "") headers.Cookie = cookie;
  const response = await fetch(`${BASE}${path}`, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), signal: AbortSignal.timeout(30_000) });
  const setCookies = typeof response.headers.getSetCookie === "function" ? response.headers.getSetCookie() : [];
  if (setCookies.length > 0) cookie = setCookies.map((item) => item.split(";")[0]).join("; ");
  const text = await response.text();
  let payload = null;
  try {
    payload = text === "" ? null : JSON.parse(text);
  } catch {
    payload = null;
  }
  if (!response.ok || (payload && payload.code !== undefined && payload.code !== 0)) {
    if (allowError) return { ok: false, status: response.status, payload, text };
    throw new Error(`${method} ${path} failed（HTTP ${response.status}）：${text.slice(0, 300)}`);
  }
  return { ok: true, status: response.status, payload, data: payload?.data ?? payload };
}

const backups = new Map();
let child = null;
let logFd = null;
let exitCode = 0;

function stopBackend() {
  if (child && child.exitCode === null) {
    try {
      child.kill("SIGTERM");
    } catch {
      /* 已退出 */
    }
  }
  if (logFd !== null) {
    try {
      closeSync(logFd);
    } catch {
      /* ignore */
    }
    logFd = null;
  }
}

try {
  for (const rel of GENERATED) backups.set(rel, readFileSync(join(repoRoot, rel)));

  const checkedIn = backups.get("web/src/lib/deploy-modules.generated.ts").toString("utf8");
  if (!/export const DEPLOY_PROFILE = "full";/.test(checkedIn)) {
    console.log("PERSONAL_HOOKS_FAIL 签入的 deploy-modules.generated.ts 不是 full 档位；先还原 full 再跑本脚本");
    exitCode = 1;
  } else {
    console.log(run(GO, ["run", "./cmd/deploy-profile", "-profile", "personal"], join(repoRoot, "backend")).trim());

    mkdirSync(BINARY_DIR, { recursive: true });
    console.log("编译后端…");
    run(GO, ["build", "-o", BINARY, "./cmd/server"], join(repoRoot, "backend"));

    rmSync(DATA_DIR, { recursive: true, force: true });
    mkdirSync(DATA_DIR, { recursive: true });
    if (SEED_DIR !== "") {
      if (!existsSync(SEED_DIR)) throw new Error(`PERSONAL_E2E_SEED_DATA_DIR 不存在：${SEED_DIR}`);
      console.log(`从种子目录复制数据：${SEED_DIR} → ${DATA_DIR}`);
      run("cp", ["-a", `${SEED_DIR}/.`, DATA_DIR], repoRoot);
      // -shm 是共享内存索引，随快照带过来会与新进程抢同一份 WAL 视图；删掉让 SQLite 从 WAL 重建。
      for (const name of readdirSync(DATA_DIR)) {
        if (name.endsWith("-shm")) rmSync(join(DATA_DIR, name), { force: true });
      }
    }

    mkdirSync(dirname(LOG_PATH), { recursive: true });
    logFd = openSync(LOG_PATH, "w");
    const env = {
      ...process.env,
      CANVAS_BACKEND_ADDR: ADDR,
      CANVAS_BACKEND_DATA_DIR: DATA_DIR,
      CANVAS_REGISTRATION_ENABLED: "true",
      CANVAS_CORS_ORIGINS: process.env.CANVAS_CORS_ORIGINS || "http://localhost:3000",
    };
    child = spawn(BINARY, [], { cwd: join(repoRoot, "backend"), env, windowsHide: true, stdio: ["ignore", logFd, logFd] });
    child.on("error", (error) => console.log(`后端进程错误：${error.message}`));

    // 正控 ①：后端就绪。
    const deadline = Date.now() + TIMEOUT_MS;
    let ready = false;
    while (Date.now() < deadline) {
      try {
        const probe = await api("/api/auth/settings", { allowError: true });
        if (probe.ok) {
          ready = true;
          break;
        }
      } catch {
        /* 还没起来 */
      }
      await sleep(1000);
    }
    if (!ready) throw new Error(`后端在 ${TIMEOUT_MS}ms 内没有就绪；见 ${LOG_PATH}`);

    // 账号：种子目录直接登录；否则注册首个管理员（count == 0 分支不需要邮箱验证码）。
    const settings = (await api("/api/auth/settings")).data;
    if (settings?.firstUser) {
      await api("/api/auth/register", { method: "POST", body: { username: USERNAME, password: PASSWORD, acceptedTerms: true } });
      console.log(`已注册首个管理员：${USERNAME}`);
    } else {
      await api("/api/auth/login", { method: "POST", body: { username: USERNAME, password: PASSWORD } });
      console.log(`登录成功：${USERNAME}`);
    }

    // 正控 ②：故意打一个 4xx，让日志里必须出现 "http request"。
    await api("/api/tasks", { method: "POST", body: {}, allowError: true });

    // 选一个可用的系统渠道与模型；没有就用 YINGCE_LLM_* 建一个探针渠道
    // （任务只需走到终态，上游不通也会失败收尾，不影响钩子调用点被执行）。
    async function usableChannel() {
      const channels = (await api("/api/channels/system")).data?.channels ?? [];
      return channels.find((channel) => channel.enabled && Array.isArray(channel.models) && channel.models.length > 0);
    }
    let usable = await usableChannel();
    if (!usable) {
      const baseUrl = (process.env.YINGCE_LLM_BASE_URL || "").trim();
      const apiKey = (process.env.YINGCE_LLM_API_KEY || "").trim();
      const model = (process.env.YINGCE_LLM_MODEL || "").trim();
      if (baseUrl === "" || model === "") throw new Error("账号下没有可用的系统渠道，且未提供 YINGCE_LLM_BASE_URL / YINGCE_LLM_MODEL 建探针渠道：任务建不出来，H3 判据无法执行");
      console.log("没有可用系统渠道，用 YINGCE_LLM_* 建探针渠道");
      await api("/api/admin/channels", {
        method: "POST",
        body: { name: "personal-hooks-probe", baseUrl, apiKey, apiFormat: "openai", models: [model], enabled: true },
      });
      usable = await usableChannel();
    }
    if (!usable) throw new Error("账号下没有可用的系统渠道与模型：任务建不出来，H3 判据无法执行");
    // 渠道的 models 数组是展示名；任务路由按 ChannelModel.ModelKey 查，必须取真实 key 且要求已配置协议。
    const channelModels = (await api(`/api/admin/channels/${usable.id}/models`)).data?.models ?? [];
    const routable = channelModels.find((item) => item.enabled && item.protocol);
    if (!routable) throw new Error(`渠道 ${usable.id} 下没有已启用且已配置请求协议的模型：任务建不出来，H3 判据无法执行`);
    const modelKey = routable.modelKey;
    console.log(`系统渠道 ${usable.id} / 模型 ${modelKey}（协议 ${routable.protocol}）`);

    // 触发一次任务创建（CreateTask 内的 WorkbenchFor().PrepareWorkbenchTask 调用点在此执行）。
    const created = await api("/api/tasks", {
      method: "POST",
      body: {
        type: "text",
        prompt: "personal 档位钩子判据探针",
        input: { mode: "text", config: { channelId: usable.id, model: modelKey } },
      },
    });
    const taskId = created.data?.id;
    if (!taskId) throw new Error(`任务创建没有返回 id：${JSON.stringify(created.payload).slice(0, 300)}`);
    console.log(`任务已创建：${taskId}`);

    // 正控 ③：等到任务终态（worker 处理过 → AfterTaskFor().AfterTask 调用点在此执行）。
    let status = "";
    const terminalDeadline = Date.now() + TIMEOUT_MS;
    while (Date.now() < terminalDeadline) {
      const tasks = (await api("/api/tasks?pageSize=50")).data ?? [];
      const mine = (Array.isArray(tasks) ? tasks : tasks.tasks ?? []).find((task) => task.id === taskId);
      status = mine?.status ?? "";
      if (TERMINAL.has(status)) break;
      await sleep(2000);
    }
    console.log(`任务终态：${status || "（超时未达终态）"}`);

    await sleep(3000);
    const log = readFileSync(LOG_PATH, "utf8");

    const controls = [];
    if (!ready) controls.push("后端未就绪");
    if (!log.includes("http request")) controls.push("日志里没有 \"http request\"：日志管线未确认，「零痕迹」不可信");
    if (!TERMINAL.has(status)) controls.push(`任务没有走到终态（status=${status || "空"}）：AfterTask 钩子调用点未执行，「零痕迹」不可信`);

    const traces = [];
    for (const [key, marker] of Object.entries(HOOK_MARKERS)) {
      const hits = log.split("\n").filter((line) => marker.patterns.some((pattern) => pattern.test(line)));
      console.log(`[钩子] ${key}（${marker.label}）：痕迹 ${hits.length} 条`);
      for (const line of hits.slice(0, 5)) console.log(`      ${line.slice(0, 240)}`);
      if (hits.length > 0) traces.push(`${key} 钩子有执行痕迹（${hits.length} 条）`);
    }
    for (const [key, marker] of Object.entries(ASSEMBLY_MARKERS)) {
      const hits = log.split("\n").filter((line) => marker.patterns.some((pattern) => pattern.test(line)));
      console.log(`[装配面] ${key}（${marker.label}）：痕迹 ${hits.length} 条`);
      for (const line of hits.slice(0, 5)) console.log(`      ${line.slice(0, 240)}`);
      if (hits.length > 0) traces.push(`${key} 装配面有执行痕迹（${hits.length} 条）`);
    }

    if (controls.length > 0) {
      console.log(`PERSONAL_HOOKS_FAIL 正控未成立：${controls.join("；")}`);
      exitCode = 1;
    } else if (traces.length > 0) {
      console.log(`PERSONAL_HOOKS_FAIL ${traces.join("；")}`);
      exitCode = 1;
    } else {
      console.log(`PERSONAL_HOOKS_OK 五个被关域钩子与电商装配面零执行痕迹；正控成立（就绪 / 日志管线 / 任务终态 ${status}）`);
    }
  }
} catch (error) {
  console.log(`PERSONAL_HOOKS_FAIL ${error instanceof Error ? error.message : String(error)}`);
  exitCode = 1;
} finally {
  stopBackend();
  // 无论成败都按原始字节还原生成产物，不把后端留在 personal 档位。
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
