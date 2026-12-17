#!/usr/bin/env node
// S13 判据的可执行化（票 01-13 T3）：真实起两个 Agent（manager + worker，不同模型），
// 经宿主 mailbox 协作完成一个任务，并断言三件事——
//   ① 任务板上至少一条 manager 派发与一条 worker 回报；
//   ② 同一条消息没有被投递两次（按 成员 + 消息 id 去重计数）；
//   ③ 所有 mailbox waiter 都已退出（parkedWaiters == 0）。
//
// 另外核对「同一任务可切换 runtime」子判据：注册表只有 dramagon 一个可解析 runtime key 时
// 打印 S13_RUNTIME_SWITCH_BLOCKED（前置是登记第二个 key），绝不用「同一 runtime 换
// adapter」冒充；登记了第二个 key 时脚本才会真跑切换并打印 S13_RUNTIME_SWITCH_OK。
//
// 稳定性口径：判据必须连跑 PASSES=3 次全过才算成立（一次通过不算判据——协作链路里
// 成员提示词来自模型输出，单次成败可能只是碰巧）。每轮各起一次全新的团队 run。
//
// 环境门：TEAM_E2E=1 才真跑（需要已启动的后端 + 受管渠道上至少两个可用模型）；缺省打印
// SKIP 并以 0 退出——没有环境的机器上它不是失败。
//
// 环境变量：
//   TEAM_E2E_BASE_URL        后端地址（默认 http://127.0.0.1:8080）
//   TEAM_E2E_USERNAME        登录账号（默认 verifyadmin）
//   TEAM_E2E_PASSWORD        登录口令（默认 Verify#2026）
//   TEAM_E2E_CHANNEL_ID      受管渠道（默认 CHANNEL_000001）
//   TEAM_E2E_MANAGER_MODEL   manager 模型（缺省取渠道第一个可用模型）
//   TEAM_E2E_WORKER_MODEL    worker 模型（缺省取渠道里与 manager 不同的第一个模型）
//   TEAM_E2E_CANVAS_ID       指定画布（缺省取账号下第一个画布）
//   TEAM_E2E_TIMEOUT_MS      单轮轮询上限（默认 600000）
//
// 输出：末行三态——S13_OK（两 Agent 协作 + 画布发起 + runtime 切换三条全成立）/
// S13_PARTIAL runtimeSwitch=not_applicable（协作与画布发起成立、runtime 切换未达成，末行
// 点名未达成子项与它的前置）/ S13_FAIL（外加一行 S13_RUNTIME_SWITCH_BLOCKED 或
// S13_RUNTIME_SWITCH_OK）。S13_PARTIAL 与 S13_FAIL 都以非零退出：未达成不得被退出码当成绿。

import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const BASE = (process.env.TEAM_E2E_BASE_URL || "http://127.0.0.1:8080").replace(/\/+$/, "");
const USERNAME = process.env.TEAM_E2E_USERNAME || "verifyadmin";
const PASSWORD = process.env.TEAM_E2E_PASSWORD || "Verify#2026";
const CHANNEL_ID = process.env.TEAM_E2E_CHANNEL_ID || "CHANNEL_000001";
const TIMEOUT_MS = Number(process.env.TEAM_E2E_TIMEOUT_MS || 600_000);
const PASSES = 3;
const PROMPT = "把「今天适合写一个短剧开场」扩写成两句话";
const TERMINAL = new Set(["completed", "failed", "cancelled", "rejected"]);
const REGISTRY_FILE = join(dirname(fileURLToPath(import.meta.url)), "..", "backend", "internal", "agent", "runtime", "runtime.go");

// 判定行带版本指纹：光看末行分不清是哪个提交的哪版判据产的。
function verdictFingerprint() {
  let self = "unknown";
  try {
    self = createHash("sha1").update(readFileSync(fileURLToPath(import.meta.url))).digest("hex").slice(0, 12);
  } catch {}
  let head = "unknown";
  try {
    head = execFileSync("git", ["rev-parse", "--short", "HEAD"], { encoding: "utf8" }).trim();
  } catch {}
  return `script-sha1=${self} head=${head}`;
}

if (process.env.TEAM_E2E !== "1") {
  console.log("SKIP TEAM_E2E != 1；需要已启动的后端与受管渠道上至少两个可用模型才能真跑 S13 判据");
  process.exit(0);
}

let cookie = "";

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

// api 调一次后端业务接口：解 {code,data,msg} 信封，code !== 0 一律抛错（HTTP 200 不等于业务成功）。
async function api(path, { method = "GET", body, timeoutMs = 30_000 } = {}) {
  const headers = {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (cookie !== "") headers.Cookie = cookie;
  const response = await fetch(`${BASE}${path}`, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
    signal: AbortSignal.timeout(timeoutMs),
  });
  const setCookies = typeof response.headers.getSetCookie === "function" ? response.headers.getSetCookie() : [];
  if (setCookies.length > 0) {
    cookie = setCookies.map((item) => item.split(";")[0]).join("; ");
  }
  const text = await response.text();
  let payload = null;
  try {
    payload = text === "" ? null : JSON.parse(text);
  } catch {
    payload = null;
  }
  if (!response.ok) {
    throw new Error(`${method} ${path} failed with HTTP ${response.status}: ${text.slice(0, 300)}`);
  }
  if (payload && payload.code !== undefined && payload.code !== 0) {
    throw new Error(`${method} ${path} failed with code ${payload.code}: ${payload.msg ?? ""}`);
  }
  return payload?.data ?? payload;
}

// fetchRun 读运行详情，并把事件分页读全（单页上限 500，超出用 sinceSeq 续读）。
async function fetchRun(runId) {
  let run = (await api(`/api/agent/runs/${runId}?fromStart=true&eventLimit=500`)).run;
  const events = [...(run.events ?? [])];
  let lastSeq = events.length > 0 ? events[events.length - 1].seq : 0;
  while (lastSeq < (run.latestSeq ?? 0)) {
    run = (await api(`/api/agent/runs/${runId}?sinceSeq=${lastSeq}&eventLimit=500`)).run;
    const page = run.events ?? [];
    if (page.length === 0) break;
    events.push(...page);
    lastSeq = page[page.length - 1].seq;
  }
  return { run, events };
}

function textOf(event) {
  const value = event?.payload?.text;
  return typeof value === "string" ? value.trim() : "";
}

function eventsOf(events, type) {
  return events.filter((event) => event.type === type);
}

// registeredRuntimes 从注册表源文件读出可解析的 runtime 条目（D-16：注册表解析，
// 不按名字分支）。每条同时取 key 与**入口文件**——只取 key 的话，「同一个入口换个
// 名字登记成第二个 runtime」会被当成真切换放行（判据自己得能判这件事）。
// 读不到时返回空数组，由调用方按 blocked 处理（fail-closed）。
function registeredRuntimes() {
  let source = "";
  try {
    source = readFileSync(REGISTRY_FILE, "utf8");
  } catch {
    return [];
  }
  const start = source.indexOf("runtimeRegistry = map[string]runtimeKind{");
  if (start < 0) return [];
  const end = source.indexOf("\n}", start);
  if (end < 0) return [];
  const block = source.slice(start, end);
  return [...block.matchAll(/^\s*"([^"]+)"\s*:\s*\{[^}]*?entry:\s*"([^"]+)"/gm)].map((match) => ({
    key: match[1],
    entry: match[2],
  }));
}

// defaultRuntimeKey 从注册表源文件读出「请求未指定 runtime 时用哪个」——
// 不写死 "dramagon"：默认 key 一改名，按名字分支的判定就会整条短路
// （把默认 key 改名后，另一个 key 指向同一入口也会被放行）。
function defaultRuntimeKey() {
  let source = "";
  try {
    source = readFileSync(REGISTRY_FILE, "utf8");
  } catch {
    return "";
  }
  const match = source.match(/const\s+defaultRuntime\s*=\s*"([^"]+)"/);
  return match ? match[1] : "";
}

async function pickModels() {
  const channels = (await api("/api/admin/channels")).channels ?? [];
  const channel = channels.find((item) => item.id === CHANNEL_ID);
  if (!channel) {
    throw new Error(`受管渠道 ${CHANNEL_ID} 不存在：S13 判据要求在受管渠道上跑两个真实模型`);
  }
  const available = (channel.models ?? []).filter((model) => typeof model === "string" && model !== "");
  const managerModel = process.env.TEAM_E2E_MANAGER_MODEL || available[0] || "";
  const workerModel =
    process.env.TEAM_E2E_WORKER_MODEL || available.find((model) => model !== managerModel) || "";
  if (managerModel === "" || workerModel === "" || managerModel === workerModel) {
    throw new Error(
      `受管渠道 ${CHANNEL_ID} 上需要至少两个不同模型（当前 ${JSON.stringify(available)}）；` +
        "给渠道登记第二个模型后重跑，或用 TEAM_E2E_MANAGER_MODEL / TEAM_E2E_WORKER_MODEL 指定",
    );
  }
  return { channel, managerModel, workerModel };
}

async function createTeamRun({ canvasId, managerModel, workerModel, runtime }) {
  const idempotencyKey = `s13-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
  const runConfig = {
    team: [
      { id: "manager", role: "manager", adapter: "dsh", model: managerModel, workspace: "s13-manager" },
      { id: "worker", role: "worker", adapter: "dsh", model: workerModel, workspace: "s13-worker" },
    ],
  };
  if (runtime !== undefined && runtime !== "") runConfig.runtime = runtime;
  const created = await api("/api/agent/runs", {
    method: "POST",
    body: {
      canvasId,
      prompt: PROMPT,
      channelId: CHANNEL_ID,
      channelModelKey: managerModel,
      permissionMode: "read_only",
      contextScope: ["canvas"],
      budget: { maxCredits: 5 },
      idempotencyKey,
      runConfig,
    },
  });
  return created.run.id;
}

async function waitTerminal(runId) {
  const deadline = Date.now() + TIMEOUT_MS;
  let detail = await fetchRun(runId);
  while (!TERMINAL.has(detail.run.status) && Date.now() < deadline) {
    await sleep(2000);
    detail = await fetchRun(runId);
  }
  return detail;
}

// assertCollaboration 核对一轮团队 run 的三条判据 + 成员真实执行事实。
async function assertCollaboration(runId, { managerModel, workerModel, canvasId }) {
  const { run, events } = await waitTerminal(runId);
  const failures = [];
  if (run.status !== "completed") {
    failures.push(`运行未成功收尾（status=${run.status}${run.failureMessage ? `，${run.failureMessage}` : ""}）`);
  }
  // 画布发起：父 run 必须绑在请求发起的那张画布上（成员 run 是平台级无画布，这里只看父 run）。
  if (canvasId !== undefined && canvasId !== "" && run.canvasId !== canvasId) {
    failures.push(`父 run 未绑在发起画布上（canvasId=${JSON.stringify(run.canvasId)}，期望 ${canvasId}）`);
  }

  const started = eventsOf(events, "team_started");
  if (started.length !== 1) failures.push(`team_started 事件数 = ${started.length}，期望 1`);
  const members = started[0]?.payload?.members ?? [];
  const models = members.map((member) => member.model);
  if (members.length !== 2) failures.push(`成员数 = ${members.length}，期望 2（manager + worker）`);
  if (new Set(models).size !== models.length) failures.push(`两个成员必须用不同模型：${JSON.stringify(models)}`);
  if (models[0] !== managerModel || models[1] !== workerModel) {
    failures.push(`成员模型 = ${JSON.stringify(models)}，期望 ${JSON.stringify([managerModel, workerModel])}`);
  }

  // 成员真实执行：每个成员都有自己的 run，且产出了助手文本。
  const memberStarted = eventsOf(events, "team_member_started");
  const memberFinished = eventsOf(events, "team_member_finished");
  if (memberStarted.length !== 2 || memberFinished.length !== 2) {
    failures.push(`成员执行事件数 started=${memberStarted.length} finished=${memberFinished.length}，期望各 2`);
  }
  for (const event of memberFinished) {
    if (event.payload?.status !== "completed") {
      failures.push(`成员 ${event.payload?.memberId} 未成功（status=${event.payload?.status}）`);
    }
    if (!(Number(event.payload?.outputRunes ?? 0) > 0)) {
      failures.push(`成员 ${event.payload?.memberId} 没有产出文本`);
    }
  }
  for (const event of memberStarted) {
    const memberRunId = event.payload?.runId;
    if (typeof memberRunId !== "string" || memberRunId === "") {
      failures.push(`成员 ${event.payload?.memberId} 没有落库 run`);
      continue;
    }
    const memberDetail = await fetchRun(memberRunId);
    const texts = memberDetail.events.filter(
      (item) => (item.type === "assistant_message" || item.type === "assistant_delta") && textOf(item) !== "",
    );
    if (memberDetail.run.status !== "completed") {
      failures.push(`成员 run ${memberRunId} 终态 = ${memberDetail.run.status}`);
    }
    if (texts.length === 0) failures.push(`成员 run ${memberRunId} 没有 assistant 文本事件`);
    if (memberDetail.run.model !== event.payload?.model) {
      failures.push(`成员 run ${memberRunId} 的模型 = ${memberDetail.run.model}，期望 ${event.payload?.model}`);
    }
  }

  // ① 任务板上至少一条 manager 派发与一条 worker 回报。
  const completed = eventsOf(events, "team_completed");
  if (completed.length !== 1) {
    failures.push(`team_completed 事件数 = ${completed.length}，期望 1`);
  }
  const board = completed[0]?.payload?.board ?? [];
  const dispatched = board.filter((task) => task.from === "manager" && task.assignee === "worker");
  const reported = board.filter((task) => (task.status === "done" || task.status === "failed") && (task.result || task.error));
  if (dispatched.length === 0) failures.push("任务板上没有 manager 派发的任务");
  if (reported.length === 0) failures.push("任务板上没有 worker 回报的任务");

  // ② 同一条消息没有被投递两次（按 成员 + 消息 id 计数）。
  const messages = eventsOf(events, "team_message");
  const counts = new Map();
  const kinds = new Map();
  for (const event of messages) {
    const memberId = event.payload?.memberId;
    const messageId = event.payload?.messageId;
    if (typeof messageId !== "string" || messageId === "") {
      failures.push(`team_message 缺少 messageId：${JSON.stringify(event.payload)}`);
      continue;
    }
    const key = `${memberId}\u0000${messageId}`;
    counts.set(key, (counts.get(key) ?? 0) + 1);
    kinds.set(event.payload?.kind, (kinds.get(event.payload?.kind) ?? 0) + 1);
  }
  const duplicated = [...counts.entries()].filter(([, count]) => count > 1);
  if (duplicated.length > 0) {
    failures.push(`同一消息被重复投递：${duplicated.map(([key, count]) => `${key.replace("\u0000", "/")}×${count}`).join("，")}`);
  }
  if ((kinds.get("task.assigned") ?? 0) === 0) failures.push("没有 manager → worker 的派发消息（task.assigned）");
  if ((kinds.get("task.reported") ?? 0) === 0) failures.push("没有 worker → manager 的回报消息（task.reported）");

  // ③ 所有 mailbox waiter 都已退出。
  const parkedWaiters = Number(completed[0]?.payload?.parkedWaiters ?? -1);
  if (parkedWaiters !== 0) failures.push(`收敛后仍有 ${parkedWaiters} 个 mailbox waiter 未退出`);
  const duplicates = completed[0]?.payload?.duplicates ?? [];
  if (Array.isArray(duplicates) && duplicates.length > 0) {
    failures.push(`宿主侧记录的重复投递：${JSON.stringify(duplicates)}`);
  }
  if (completed[0]?.payload?.converged !== true) failures.push("任务板未收敛");

  return { run, events, failures, board, messages, kinds };
}

async function main() {
  await api("/api/auth/login", { method: "POST", body: { username: USERNAME, password: PASSWORD } });
  console.log(`login ok: ${USERNAME}`);

  const { managerModel, workerModel } = await pickModels();
  console.log(`channel: ${CHANNEL_ID} manager=${managerModel} worker=${workerModel}`);

  let canvasId = process.env.TEAM_E2E_CANVAS_ID || "";
  if (canvasId === "") {
    const projects = (await api("/api/canvas-projects")).projects ?? [];
    if (projects.length === 0) {
      throw new Error("账号下没有画布：团队 run 需要一个已保存画布作为父 run 的绑定");
    }
    canvasId = projects[0].id;
  }
  console.log(`canvas: ${canvasId}`);

  // 判据连跑 PASSES 轮：每轮起一次全新的团队 run，全过才算成立。
  const results = [];
  for (let pass = 1; pass <= PASSES; pass++) {
    const runId = await createTeamRun({ canvasId, managerModel, workerModel });
    console.log(`pass ${pass}/${PASSES}: team run created: ${runId}`);
    const result = await assertCollaboration(runId, { managerModel, workerModel, canvasId });
    results.push(result);
    console.log(`pass ${pass}/${PASSES}: status=${result.run.status} events=${result.events.length}`);
    console.log(`pass ${pass}/${PASSES}: event types=${JSON.stringify(Object.fromEntries([...new Set(result.events.map((event) => event.type))].map((type) => [type, eventsOf(result.events, type).length])))}`);
    console.log(`pass ${pass}/${PASSES}: board=${JSON.stringify(result.board)}`);
    console.log(`pass ${pass}/${PASSES}: message kinds=${JSON.stringify(Object.fromEntries(result.kinds))}`);
    if (result.failures.length > 0) {
      console.log(`pass ${pass}/${PASSES}: failures=${result.failures.join("；")}`);
    }
  }
  const passed = results.filter((item) => item.failures.length === 0).length;

  // 「同一任务可切换 runtime」子判据：注册表只有 1 个可解析 key 时标 blocked，不冒充；
  // 第二个 key 必须指向**另一个入口文件**——同一入口换名字不算切换。
  const runtimes = registeredRuntimes();
  const defaultKey = defaultRuntimeKey();
  // fail-closed：默认 runtime 读不出来（常量改名 / 格式变了）就不能判切换 ——
  // 否则「取第一个 key」会把默认 runtime 自己当成「另一个执行体」而假绿。
  let runtimeSwitchApplicable = runtimes.length >= 2 && defaultKey !== "" && runtimes.some((item) => item.key === defaultKey);
  const alternateRuntime = defaultKey === "" ? undefined : runtimes.find((item) => item.key !== defaultKey);
  // 「真切换」= 第二个 key 的入口文件与**除自己以外每一个**已登记 key 的入口都不同。
  // 只跟默认 runtime 比是不够的：默认 key 改名后整条按名字分支的判定会短路。
  const sharedEntryWith = alternateRuntime
    ? runtimes.find((item) => item.key !== alternateRuntime.key && item.entry === alternateRuntime.entry)
    : undefined;
  if (runtimeSwitchApplicable && alternateRuntime && sharedEntryWith) {
    runtimeSwitchApplicable = false;
    console.log(
      `S13_RUNTIME_SWITCH_BLOCKED 第二个 runtime key（${alternateRuntime.key}）与另一个已登记 runtime` +
        `（${sharedEntryWith.key}）指向同一入口文件（${alternateRuntime.entry}）；同一入口换名字不算切换，需真正不同的执行形态`,
    );
  } else if (!runtimeSwitchApplicable) {
    console.log(
      `S13_RUNTIME_SWITCH_BLOCKED 注册表只有 ${runtimes.length} 个可解析 runtime key（${JSON.stringify(runtimes)}）；` +
        "前置是登记第二个 key，不得用同一 runtime 换 adapter 冒充",
    );
  } else {
    const alternate = alternateRuntime?.key ?? runtimes[0].key;
    let switchPassed = 0;
    for (let pass = 1; pass <= PASSES; pass++) {
      const switchedRunId = await createTeamRun({ canvasId, managerModel, workerModel, runtime: alternate });
      console.log(`runtime switch pass ${pass}/${PASSES}: run created ${switchedRunId} (runtime=${alternate})`);
      const switched = await assertCollaboration(switchedRunId, { managerModel, workerModel, canvasId });
      if (switched.failures.length === 0) {
        switchPassed++;
      } else {
        console.log(`runtime switch pass ${pass}/${PASSES}: failures=${switched.failures.join("；")}`);
      }
    }
    if (switchPassed !== PASSES) {
      console.log(`S13_FAIL runtime 切换（${alternate}）未稳定跑通：pass=${switchPassed}/${PASSES}`);
      process.exitCode = 1;
      return;
    }
    console.log(`S13_RUNTIME_SWITCH_OK runtime=${alternate} pass=${switchPassed}/${PASSES} verdict ${verdictFingerprint()}`);
  }

  if (passed !== PASSES) {
    const firstFailed = results.find((item) => item.failures.length > 0);
    console.log(`S13_FAIL pass=${passed}/${PASSES} ${firstFailed.failures.join("；")}`);
    process.exitCode = 1;
    return;
  }
  const last = results[results.length - 1];
  if (!runtimeSwitchApplicable) {
    // 协作与画布发起成立、runtime 切换未达成：如实报 PARTIAL 并点名未达成子项，
    // 不用 S13_OK 把它盖成绿（判据原文在 .planning/01-CONTEXT.md，不因实现困难改写）。
    console.log(
      `S13_PARTIAL runtimeSwitch=not_applicable collaboration=ok canvasInitiation=ok pass=${passed}/${PASSES} ` +
        `status=${last.run.status} board=${last.board.length} messages=${last.messages.length} parkedWaiters=0 ` +
        `未达成子项：同一任务可切换 runtime（注册表当前 ${JSON.stringify(runtimes)}）—— 需第二个可解析 runtime key = 新范围`,
    );
    process.exitCode = 1;
    return;
  }
  console.log(
    `S13_OK pass=${passed}/${PASSES} status=${last.run.status} board=${last.board.length} messages=${last.messages.length} ` +
      `parkedWaiters=0 runtimeSwitch=ok verdict ${verdictFingerprint()}`,
  );
}

main().catch((error) => {
  console.log(`S13_FAIL ${error instanceof Error ? error.message : String(error)}`);
  process.exitCode = 1;
});
