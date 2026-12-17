#!/usr/bin/env node
// S8 判据的可执行化：用真实影策渠道跑通一次 Agent 任务，并断言四件事——
//   ① 事件里有 assistant 文本（模型步真的产出了回复）
//   ② run.spentCredits > 0（计费切面记录到该任务）
//   ③ 事件里有工具执行回执 tool_completed（工具步真的被执行器执行过）
//   ④ 同一 run 内没有「文本相同但 messageId 不同」的 assistant 文本事件
//      （模型文本只有 Go 侧模型步一个来源；运行时再发一遍会让前端渲染两个相同气泡）
//
// 模型步与工具步都必须经桥回调（/model + /tool）：直连 LLM 的旧路径不会产生计费，
// 也不会产生工具回执，所以这几条同时成立才说明执行环走的是桥。
//
// 环境门：AGENT_E2E=1 才真跑（需要已启动的后端 + 已配置并配价的受管渠道与模型）；
// 缺省打印 SKIP 并以 0 退出——没有环境的机器上它不是失败。
//
// 环境变量：
//   AGENT_E2E_BASE_URL    后端地址（默认 http://127.0.0.1:8080）
//   AGENT_E2E_USERNAME    登录账号（默认 verifyadmin）
//   AGENT_E2E_PASSWORD    登录口令（默认 Verify#2026）
//   AGENT_E2E_CHANNEL_ID  受管渠道（默认 CHANNEL_000001）
//   AGENT_E2E_MODEL       渠道模型标识（默认 glm-5）
//   AGENT_E2E_CANVAS_ID   指定画布（缺省取账号下第一个画布）
//   AGENT_E2E_TIMEOUT_MS  轮询上限（默认 300000）
//
// 输出：末行 S8_OK / S8_FAIL / SKIP。S8_FAIL 以非零退出。

const BASE = (process.env.AGENT_E2E_BASE_URL || "http://127.0.0.1:8080").replace(/\/+$/, "");
const USERNAME = process.env.AGENT_E2E_USERNAME || "verifyadmin";
const PASSWORD = process.env.AGENT_E2E_PASSWORD || "Verify#2026";
const CHANNEL_ID = process.env.AGENT_E2E_CHANNEL_ID || "CHANNEL_000001";
const MODEL_KEY = process.env.AGENT_E2E_MODEL || "glm-5";
const TIMEOUT_MS = Number(process.env.AGENT_E2E_TIMEOUT_MS || 300_000);
const PROMPT = "先读取当前画布状态，再用一句话说明你看到了什么";
const TERMINAL = new Set(["completed", "failed", "cancelled", "rejected"]);

if (process.env.AGENT_E2E !== "1") {
  console.log("SKIP AGENT_E2E != 1；需要已启动的后端与受管渠道才能真跑 S8 判据");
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

function messageIdOf(event) {
  const value = event?.payload?.messageId;
  return typeof value === "string" ? value : "";
}

// duplicateTextSources 找出「文本相同但 messageId 不同」的助手文本事件。
// 模型文本的权威来源是 Go 侧模型步；运行时若再发一遍 message_delta / message_end，
// 前端会按不同 messageId 渲染出两个一模一样的助手气泡。
// 判据：按 (文本, messageId) 唯一化后的组数必须等于按文本唯一化后的条数。
function duplicateTextSources(textEvents) {
  const pairs = new Set();
  const texts = new Set();
  const idsByText = new Map();
  for (const event of textEvents) {
    const text = textOf(event);
    const id = messageIdOf(event);
    pairs.add(`${id}\u0000${text}`);
    texts.add(text);
    if (!idsByText.has(text)) idsByText.set(text, new Set());
    idsByText.get(text).add(id);
  }
  const offenders = [...idsByText.entries()].filter(([, ids]) => ids.size > 1).map(([text, ids]) => `${JSON.stringify(text.slice(0, 40))} → ${[...ids].join(" / ")}`);
  return { pairCount: pairs.size, textCount: texts.size, offenders };
}

async function main() {
  await api("/api/auth/login", { method: "POST", body: { username: USERNAME, password: PASSWORD } });
  console.log(`login ok: ${USERNAME}`);

  let canvasId = process.env.AGENT_E2E_CANVAS_ID || "";
  if (canvasId === "") {
    const projects = (await api("/api/canvas-projects")).projects ?? [];
    if (projects.length === 0) {
      throw new Error("账号下没有画布：S8 判据要求读画布工具可执行，先在画布工作台建一个画布");
    }
    canvasId = projects[0].id;
  }
  console.log(`canvas: ${canvasId}`);

  const idempotencyKey = `s8-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
  const created = await api("/api/agent/runs", {
    method: "POST",
    body: {
      canvasId,
      prompt: PROMPT,
      channelId: CHANNEL_ID,
      channelModelKey: MODEL_KEY,
      permissionMode: "read_only",
      contextScope: ["canvas"],
      budget: { maxCredits: 5 },
      idempotencyKey,
    },
  });
  const runId = created.run.id;
  console.log(`run created: ${runId}`);

  const deadline = Date.now() + TIMEOUT_MS;
  let detail = await fetchRun(runId);
  while (!TERMINAL.has(detail.run.status) && Date.now() < deadline) {
    await sleep(2000);
    detail = await fetchRun(runId);
  }
  const { run, events } = detail;
  const status = run.status;
  const kinds = new Map();
  for (const event of events) kinds.set(event.type, (kinds.get(event.type) ?? 0) + 1);
  console.log(`run status: ${status} spentCredits: ${run.spentCredits} events: ${events.length}`);
  console.log(`event types: ${JSON.stringify(Object.fromEntries(kinds))}`);
  if (run.failureMessage) console.log(`failureMessage: ${run.failureMessage}`);

  const assistantTexts = events.filter((event) => (event.type === "assistant_message" || event.type === "assistant_delta") && textOf(event) !== "");
  const toolReceipts = events.filter((event) => event.type === "tool_completed");
  const spentCredits = Number(run.spentCredits ?? 0);
  const duplicates = duplicateTextSources(assistantTexts);
  console.log(`assistant text events: ${assistantTexts.length}（文本 ${duplicates.textCount} 条 / 文本+messageId ${duplicates.pairCount} 组）`);

  const failures = [];
  if (status !== "completed") failures.push(`运行未成功收尾（status=${status}）`);
  if (assistantTexts.length === 0) failures.push("事件里没有 assistant 文本");
  if (!(spentCredits > 0)) failures.push(`run.spentCredits=${spentCredits} 未大于 0：计费切面没有记录到该任务`);
  if (toolReceipts.length === 0) failures.push("事件里没有工具执行回执（tool_completed）");
  if (duplicates.pairCount !== duplicates.textCount) {
    failures.push(`同一文本出现多个 messageId（重复来源）：${duplicates.offenders.join("；")}`);
  }

  if (failures.length > 0) {
    console.log(`S8_FAIL ${failures.join("；")}`);
    process.exitCode = 1;
    return;
  }
  console.log(`S8_OK run=${runId} status=${status} spentCredits=${spentCredits} toolReceipts=${toolReceipts.length} assistantTexts=${assistantTexts.length} textMessageIds=${duplicates.pairCount}`);
}

main().catch((error) => {
  console.log(`S8_FAIL ${error instanceof Error ? error.message : String(error)}`);
  process.exitCode = 1;
});
