#!/usr/bin/env node
// S14 判据的可执行化（票 01-14 T3）：policy 三实现被宿主真实消费。
//
// 真跑一次 Agent run，断言三件事——
//   ① run 收尾写回恰好一条 verdict 事件（宿主链路真的经过 Acceptance）；
//   ② verdict 取值落在三态闭集内（accepted / needs_review / rejected），且与终态自洽：
//      accepted / needs_review ⇒ completed，rejected ⇒ failed；
//   ③ 失败终态额外写一条 recovery_plan 事件，动作落在闭集内（Recovery 被真实消费）。
//
// 稳定性口径：判据连跑 PASSES=3 次全过才算成立（一次通过不算判据）。每轮各起一次全新
// 的 run。判据不依赖模型输出：verdict 事件在成功与失败两条收尾路径上都会写，脚本只断言
// 「事件存在 + 取值合法 + 与终态自洽」，不要求某一轮必须是某个取值。
//
// 环境门：POLICY_E2E=1 才真跑（需要已启动的后端 + 受管渠道上至少一个可用模型）；缺省
// 打印 SKIP 并以 0 退出——没有环境的机器上它不是失败。
//
// 环境变量：
//   POLICY_E2E_BASE_URL     后端地址（默认 http://127.0.0.1:8080）
//   POLICY_E2E_USERNAME     登录账号（默认 verifyadmin）
//   POLICY_E2E_PASSWORD     登录口令（默认 Verify#2026）
//   POLICY_E2E_CHANNEL_ID   受管渠道（默认 CHANNEL_000001）
//   POLICY_E2E_MODEL        模型（缺省取渠道第一个可用模型）
//   POLICY_E2E_CANVAS_ID    指定画布（缺省取账号下第一个画布）
//   POLICY_E2E_TIMEOUT_MS   单轮轮询上限（默认 600000）
//
// 输出：末行 CONSOLE_POLICY_OK pass=3/3 / CONSOLE_POLICY_FAIL pass=N/3 / SKIP。
// CONSOLE_POLICY_FAIL 以非零退出。

const BASE = (process.env.POLICY_E2E_BASE_URL || "http://127.0.0.1:8080").replace(/\/+$/, "");
const USERNAME = process.env.POLICY_E2E_USERNAME || "verifyadmin";
const PASSWORD = process.env.POLICY_E2E_PASSWORD || "Verify#2026";
const CHANNEL_ID = process.env.POLICY_E2E_CHANNEL_ID || "CHANNEL_000001";
const TIMEOUT_MS = Number(process.env.POLICY_E2E_TIMEOUT_MS || 600_000);
const PASSES = 3;
const PROMPT = "用一句话说明什么是分镜";
const TERMINAL = new Set(["completed", "failed", "cancelled", "rejected"]);
const VERDICTS = new Set(["accepted", "needs_review", "rejected"]);
const RECOVERY_ACTIONS = new Set(["retry", "resume", "degrade", "none"]);

if (process.env.POLICY_E2E !== "1") {
  console.log("SKIP POLICY_E2E != 1；需要已启动的后端与受管渠道上至少一个可用模型才能真跑 S14 判据");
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

function eventsOf(events, type) {
  return events.filter((event) => event.type === type);
}

async function pickModel() {
  const channels = (await api("/api/admin/channels")).channels ?? [];
  const channel = channels.find((item) => item.id === CHANNEL_ID);
  if (!channel) {
    throw new Error(`受管渠道 ${CHANNEL_ID} 不存在：S14 判据要求在受管渠道上跑一个真实模型`);
  }
  const available = (channel.models ?? []).filter((model) => typeof model === "string" && model !== "");
  const model = process.env.POLICY_E2E_MODEL || available[0] || "";
  if (model === "") {
    throw new Error(`受管渠道 ${CHANNEL_ID} 上没有可用模型：${JSON.stringify(available)}`);
  }
  return { channel, model };
}

async function createRun({ canvasId, model }) {
  const idempotencyKey = `s14-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
  const body = {
    prompt: PROMPT,
    channelId: CHANNEL_ID,
    channelModelKey: model,
    permissionMode: "read_only",
    budget: { maxCredits: 5 },
    idempotencyKey,
  };
  // 画布级 run 是互斥的：别的执行还在跑时建 run 会被 409 拒绝。缺省走平台级（无画布）
  // run，判据因此不依赖「别人有没有在跑」；需要画布时用 POLICY_E2E_CANVAS_ID 指定。
  if (canvasId !== "") {
    body.canvasId = canvasId;
    body.contextScope = ["canvas"];
  }
  const created = await api("/api/agent/runs", { method: "POST", body });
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

// assertVerdict 核对一轮 run 的三条判据。
async function assertVerdict(runId) {
  const { run, events } = await waitTerminal(runId);
  const failures = [];
  if (!TERMINAL.has(run.status)) {
    failures.push(`run 未在上限内收敛（status=${run.status}）`);
  }

  const verdicts = eventsOf(events, "verdict");
  if (verdicts.length !== 1) {
    failures.push(`verdict 事件数 = ${verdicts.length}，期望 1`);
  }
  const verdict = verdicts[0]?.payload?.verdict;
  if (!VERDICTS.has(verdict)) {
    failures.push(`verdict 取值 ${JSON.stringify(verdict)} 不在三态闭集内`);
  }
  const reason = verdicts[0]?.payload?.reason;
  if (typeof reason !== "string" || reason.trim() === "") {
    failures.push(`verdict 必须带理由：${JSON.stringify(verdicts[0]?.payload)}`);
  }

  // verdict 与终态必须自洽：拒绝 ⇒ failed；达标 / 待确认 ⇒ completed。
  if (verdict === "rejected" && run.status !== "failed") {
    failures.push(`verdict=rejected 但 status=${run.status}，期望 failed`);
  }
  if ((verdict === "accepted" || verdict === "needs_review") && run.status !== "completed") {
    failures.push(`verdict=${verdict} 但 status=${run.status}，期望 completed`);
  }

  // 失败终态必须写出恢复计划（Recovery 被真实消费）。
  const plans = eventsOf(events, "recovery_plan");
  if (run.status === "failed") {
    if (plans.length !== 1) {
      failures.push(`失败终态的 recovery_plan 事件数 = ${plans.length}，期望 1`);
    }
    const action = plans[0]?.payload?.action;
    if (!RECOVERY_ACTIONS.has(action)) {
      failures.push(`恢复动作 ${JSON.stringify(action)} 不在闭集内`);
    }
  }

  return { run, events, failures, verdict, reason, plans };
}

async function main() {
  await api("/api/auth/login", { method: "POST", body: { username: USERNAME, password: PASSWORD } });
  console.log(`login ok: ${USERNAME}`);

  const { model } = await pickModel();
  console.log(`channel: ${CHANNEL_ID} model=${model}`);

  const canvasId = process.env.POLICY_E2E_CANVAS_ID || "";
  console.log(`canvas: ${canvasId === "" ? "（平台级 run，无画布）" : canvasId}`);

  const results = [];
  for (let pass = 1; pass <= PASSES; pass++) {
    const runId = await createRun({ canvasId, model });
    console.log(`pass ${pass}/${PASSES}: run created: ${runId}`);
    const result = await assertVerdict(runId);
    results.push(result);
    console.log(`pass ${pass}/${PASSES}: status=${result.run.status} verdict=${result.verdict} events=${result.events.length}`);
    console.log(`pass ${pass}/${PASSES}: reason=${JSON.stringify(result.reason)}`);
    console.log(
      `pass ${pass}/${PASSES}: event types=${JSON.stringify(
        Object.fromEntries([...new Set(result.events.map((event) => event.type))].map((type) => [type, eventsOf(result.events, type).length])),
      )}`,
    );
    if (result.plans.length > 0) {
      console.log(`pass ${pass}/${PASSES}: recovery_plan=${JSON.stringify(result.plans[0].payload)}`);
    }
    if (result.failures.length > 0) {
      console.log(`pass ${pass}/${PASSES}: failures=${result.failures.join("；")}`);
    }
  }

  const passed = results.filter((item) => item.failures.length === 0).length;
  if (passed !== PASSES) {
    const firstFailed = results.find((item) => item.failures.length > 0);
    console.log(`CONSOLE_POLICY_FAIL pass=${passed}/${PASSES} ${firstFailed.failures.join("；")}`);
    process.exitCode = 1;
    return;
  }
  const last = results[results.length - 1];
  console.log(
    `CONSOLE_POLICY_OK pass=${passed}/${PASSES} status=${last.run.status} verdict=${last.verdict} ` +
      `verdictEvents=1 recoveryPlans=${last.plans.length}`,
  );
}

main().catch((error) => {
  console.log(`CONSOLE_POLICY_FAIL ${error instanceof Error ? error.message : String(error)}`);
  process.exitCode = 1;
});
