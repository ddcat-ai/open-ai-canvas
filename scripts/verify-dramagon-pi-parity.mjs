#!/usr/bin/env node
// S17 判据的可执行化：在同一画布连跑两轮（第一轮要求模型调用需审批的工具并暂停，
// 审批通过后第二轮带会话续跑），断言 dramagon 相对已退役 pi 的四个能力各一条判据：
//
//   ① 续跑接上历史   —— 第二轮的模型请求带上了第一轮历史（提示词 + 工具调用 + 工具结果），
//                        且运行时自建的压缩请求里也带着第一轮历史（只有解析了 sessionJSONL 才可能）
//   ② 审批后恢复续跑 —— 审批通过后恢复的 run 走到终态（completed）
//   ③ 压缩触发       —— 事件里出现 context_compaction_requested 与 context_compacted
//   ④ 插话生效       —— 插话出现在第一轮恢复请求之后的下一轮模型请求里
//
// 四条缺一即 DRAMAGON_PI_PARITY_FAIL。涉及模型行为，因此默认连跑 3 次并打印 pass=N/3。
//
// 环境门：PI_PARITY_E2E=1 才真跑（需要已启动的后端 + 已配置并配价的受管渠道与模型）；
// 缺省打印 SKIP 并以 0 退出——没有环境的机器上它不是失败。
//
// 环境变量：
//   PI_PARITY_BASE_URL     后端地址（默认 http://127.0.0.1:8080）
//   PI_PARITY_USERNAME     登录账号（默认 verifyadmin）
//   PI_PARITY_PASSWORD     登录口令（默认 Verify#2026）
//   PI_PARITY_CHANNEL_ID   受管渠道（默认 CHANNEL_000001）
//   PI_PARITY_MODEL        渠道模型标识（默认 glm-5）
//   PI_PARITY_CANVAS_ID    指定画布（缺省取账号下第一个画布）
//   PI_PARITY_ATTEMPTS     连跑次数（默认 3）
//   PI_PARITY_TIMEOUT_MS   单轮轮询上限（默认 300000）
//
// 关于小上下文窗口：本脚本在受管渠道上注册一个「同上游模型、4096 上下文窗口」的渠道模型
// 供本次运行使用（跑完删除）。压缩线因此落在约 2048 token，一条 4000 字的插话就能确定性地
// 把历史推过线——压缩是否触发不取决于模型随机性。渠道模型能力是环境配置，不是被验代码。

const BASE = (process.env.PI_PARITY_BASE_URL || "http://127.0.0.1:8080").replace(/\/+$/, "");
const USERNAME = process.env.PI_PARITY_USERNAME || "verifyadmin";
const PASSWORD = process.env.PI_PARITY_PASSWORD || "Verify#2026";
const CHANNEL_ID = process.env.PI_PARITY_CHANNEL_ID || "CHANNEL_000001";
const MODEL_KEY = process.env.PI_PARITY_MODEL || "glm-5";
const ATTEMPTS = Math.max(1, Number(process.env.PI_PARITY_ATTEMPTS || 3));
const TIMEOUT_MS = Number(process.env.PI_PARITY_TIMEOUT_MS || 300_000);

const TINY_MODEL_KEY = `${MODEL_KEY}-parity`;
const TINY_CONTEXT_WINDOW = 4096;
const TINY_MAX_OUTPUT = 1024;
const MAX_APPROVALS = 6;
const TERMINAL = new Set(["completed", "failed", "cancelled", "rejected"]);

// 第一轮提示词：必须先读画布拿 snapshotHash，再调需审批的写入工具。ALPHA-7 是第一轮历史的标记。
// 节点 id 每次唯一：同一画布连跑多轮时，重复 id 会让写入调用直接失败、拿不到审批暂停。
const ROUND1_MARKER = "ALPHA-7";
function round1Prompt(nodeId) {
  return (
    `请严格按顺序做两件事：1）调用 canvas_get_state 读取当前画布；` +
    `2）调用 canvas_apply_ops 在画布上新增一个文本节点，id 用 "${nodeId}"，` +
    `nodeType 用 text，title 写 "奇偶校验"，content 写 "${ROUND1_MARKER}"。` +
    `两步都完成后用一句话说明结果，不要向用户提问。`
  );
}
// 插话标记：BRAVO-9 用来判定「插话进了下一轮模型请求」。它同时带上「不要再写画布」的指令：
// 压缩后保留下来的就是这条插话，模型据此收尾而不是把已执行过的写入调用重发一遍。
const STEERING_MARKER = "BRAVO-9";
const STEERING_MARKER_TEXT =
  `插话标记 ${STEERING_MARKER}：画布节点已经创建完成，不要再调用 canvas_apply_ops 或任何写入工具；` +
  `请直接给出最终回复，并在回复里原样写出 ${STEERING_MARKER}。`;
// 填充插话：把历史推过压缩线（4000 字上限内取 3800 字）。
const STEERING_FILLER_TEXT = `背景资料（不需要处理，也不要据此提问）：${"画布创作背景说明。".repeat(380)}`;

if (process.env.PI_PARITY_E2E !== "1") {
  console.log("SKIP PI_PARITY_E2E != 1；需要已启动的后端与受管渠道才能真跑 S17 四条判据");
  process.exit(0);
}

let cookie = "";
let userId = "";

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

// api 调一次后端业务接口：解 {code,data,msg} 信封，code !== 0 一律抛错（HTTP 200 不等于业务成功）。
async function api(path, { method = "GET", body, timeoutMs = 60_000 } = {}) {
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
  if (setCookies.length > 0) cookie = setCookies.map((item) => item.split(";")[0]).join("; ");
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

async function waitFor(runId, predicate, what) {
  const deadline = Date.now() + TIMEOUT_MS;
  let detail = await fetchRun(runId);
  while (!predicate(detail.run) && Date.now() < deadline) {
    await sleep(2000);
    detail = await fetchRun(runId);
  }
  if (!predicate(detail.run)) {
    throw new Error(`等待「${what}」超时（status=${detail.run.status}）`);
  }
  return detail;
}

// ensureTinyModel 在受管渠道上注册一个同上游模型、4096 上下文窗口的渠道模型。
// 压缩线因此落在约 2048 token，压缩是否触发不取决于模型随机性。
async function ensureTinyModel() {
  const models = (await api(`/api/admin/channels/${CHANNEL_ID}/models`)).models ?? [];
  const source = models.find((item) => item.modelKey === MODEL_KEY);
  if (!source) throw new Error(`渠道 ${CHANNEL_ID} 上没有模型 ${MODEL_KEY}`);
  const body = {
    modelKey: TINY_MODEL_KEY,
    providerModelKey: MODEL_KEY,
    displayName: "parity 小窗口",
    capability: "text",
    protocol: source.protocol || "chat-completion",
    billingMode: source.billingMode || "fixed_request",
    unitPriceMicrocredits: source.unitPriceMicrocredits || 1000,
    inputTokenPriceMicrocredits: source.inputTokenPriceMicrocredits || 0,
    outputTokenPriceMicrocredits: source.outputTokenPriceMicrocredits || 0,
    cachedTokenPriceMicrocredits: source.cachedTokenPriceMicrocredits || 0,
    cacheWriteTokenPriceMicrocredits: source.cacheWriteTokenPriceMicrocredits || 0,
    priceConfigured: true,
    enabled: true,
    capabilityConfig: {
      version: 1,
      text: {
        streaming: true,
        contextWindowTokens: TINY_CONTEXT_WINDOW,
        maxOutputTokens: TINY_MAX_OUTPUT,
        references: { promptMaxChars: 32000, maxImages: 0, maxImageBytes: 0, maxVideos: 0, maxVideoBytes: 0 },
      },
    },
  };
  const existing = models.find((item) => item.modelKey === TINY_MODEL_KEY);
  if (existing) {
    await api(`/api/admin/channels/${CHANNEL_ID}/models/${existing.id}`, {
      method: "PATCH",
      body: { ...body, expectedUpdatedAt: existing.updatedAt, expectedPriceVersion: existing.priceVersion },
    });
    return existing.id;
  }
  const created = await api(`/api/admin/channels/${CHANNEL_ID}/models`, { method: "POST", body });
  return created.model.id;
}

async function deleteTinyModel(modelId) {
  try {
    await api(`/api/admin/channels/${CHANNEL_ID}/models/batch-delete`, { method: "POST", body: { modelIds: [modelId] } });
  } catch (error) {
    console.log(`清理小窗口渠道模型失败（忽略）：${error instanceof Error ? error.message : String(error)}`);
  }
}

// modelRequests 取本轮 run 的全部模型请求（上游请求体），按创建时间排序。
// 通道：管理端上游调用日志（requestBody 是真正发给模型的那份报文）+ 任务详情（agentRunId 归属）。
// 报文可能被日志层截断（>128 KiB 时追加截断标记，JSON 不再合法），因此证据一律走原始报文子串，
// 解析出来的 messages 只用于诊断输出。
async function modelRequests(runId, sinceISO) {
  const collected = [];
  for (let page = 1; page <= 3; page += 1) {
    const listed = await api(
      `/api/admin/api-logs?capability=text&userId=${encodeURIComponent(userId)}&from=${encodeURIComponent(sinceISO)}&page=${page}&pageSize=200`,
    );
    const logs = listed.logs ?? [];
    for (const item of logs) {
      if (!item.taskId) continue;
      let task;
      try {
        task = await api(`/api/tasks/${item.taskId}`);
      } catch {
        continue;
      }
      if (task?.agentRunId !== runId) continue;
      const detail = await api(`/api/admin/api-logs/${item.id}`);
      const log = detail.log ?? detail;
      const raw = typeof log.requestBody === "string" ? log.requestBody : "";
      let messages = null;
      try {
        messages = JSON.parse(raw).messages ?? null;
      } catch {
        messages = null;
      }
      collected.push({ id: item.id, taskId: item.taskId, createdAt: item.createdAt, raw, messages, truncated: raw.includes("[报文已截断") });
    }
    if (logs.length < 200) break;
  }
  collected.sort((left, right) => new Date(left.createdAt).getTime() - new Date(right.createdAt).getTime());
  return collected;
}

function textOf(request) {
  return request.raw;
}

// isCompactionRequest 判定一条模型请求是不是压缩摘要请求（运行时发的 purpose=compaction）。
// 用原始报文判定：截断后的报文解不出 JSON，但摘要系统提示在报文开头。
function isCompactionRequest(request) {
  return request.raw.includes("You are a context summarization assistant.");
}

// carriesRound1History 判定请求里有没有第一轮历史：提示词标记 + 第一轮那次写入工具调用。
function carriesRound1History(request) {
  return request.raw.includes(ROUND1_MARKER) && request.raw.includes("canvas_apply_ops");
}

// createRun 建一轮运行。画布同一时刻只允许一个 Agent：上一轮残留的活跃 run（例如后端重启
// 留下的）会让创建返回 canvas_agent_busy，这里取消它再重试一次，而不是把整轮判失败。
async function createRun(body) {
  try {
    return await api("/api/agent/runs", { method: "POST", body });
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    const blocked = message.match(/"runId":"([^"]+)"/);
    if (!blocked) throw error;
    console.log(`画布被残留运行 ${blocked[1]} 占用，先取消再重试`);
    await api(`/api/agent/runs/${blocked[1]}/cancel`, { method: "POST" });
    await sleep(2000);
    return api("/api/agent/runs", { method: "POST", body });
  }
}

// runAttempt 跑一轮完整流程并返回四条判据的结论。
async function runAttempt(index, canvasId) {
  const startedAt = new Date(Date.now() - 60_000).toISOString();
  const nodeId = `parity-node-${ROUND1_MARKER}-${index}-${Math.random().toString(36).slice(2, 8)}`;
  const created = await createRun({
    canvasId,
    prompt: round1Prompt(nodeId),
    channelId: CHANNEL_ID,
    channelModelKey: TINY_MODEL_KEY,
    permissionMode: "request_approval",
    contextScope: ["canvas"],
    budget: { maxCredits: 100 },
    idempotencyKey: `s17-${Date.now()}-${index}-${Math.random().toString(36).slice(2, 10)}`,
  });
  const runId = created.run.id;
  console.log(`[${index}] run created: ${runId}`);

  // 第一轮：必须停在审批上（写入工具在 request_approval 模式下先审批）。
  const paused = await waitFor(runId, (run) => run.status === "waiting_approval" || TERMINAL.has(run.status), "第一轮进入审批等待");
  if (paused.run.status !== "waiting_approval") {
    throw new Error(`第一轮没有停在审批上（status=${paused.run.status}）：模型没有调用需审批的写入工具`);
  }
  const approvalId = paused.run.approval?.approvalId;
  if (!approvalId) throw new Error("审批等待但没有 approvalId");
  console.log(`[${index}] 第一轮已暂停：approval=${approvalId}`);

  // 暂停期间排队插话：先长后短，长插话把历史推过压缩线，短插话是判据 ④ 的标记。
  await api(`/api/agent/runs/${runId}/interjections`, { method: "POST", body: { text: STEERING_FILLER_TEXT, messageId: `filler-${index}` } });
  await api(`/api/agent/runs/${runId}/interjections`, { method: "POST", body: { text: STEERING_MARKER_TEXT, messageId: `marker-${index}` } });

  // 审批通过 → 第二轮带会话续跑。后续若模型再次要求审批，照常放行（有上限）。
  let approvals = 0;
  await api(`/api/agent/runs/${runId}/approvals/${approvalId}/decision`, { method: "POST", body: { decision: "approve" } });
  approvals += 1;
  let detail = await fetchRun(runId);
  const deadline = Date.now() + TIMEOUT_MS;
  while (!TERMINAL.has(detail.run.status) && Date.now() < deadline) {
    if (detail.run.status === "waiting_user") {
      throw new Error(`第二轮停在等待用户输入（模型向用户提问），本判据无法自动继续`);
    }
    if (detail.run.status === "waiting_approval" && detail.run.approval?.approvalId) {
      if (approvals >= MAX_APPROVALS) throw new Error(`审批次数超过上限 ${MAX_APPROVALS}：模型在反复请求同一个写入操作`);
      await api(`/api/agent/runs/${runId}/approvals/${detail.run.approval.approvalId}/decision`, { method: "POST", body: { decision: "approve" } });
      approvals += 1;
    }
    await sleep(2000);
    detail = await fetchRun(runId);
  }
  const { run, events } = detail;
  console.log(`[${index}] run status: ${run.status} events: ${events.length} approvals: ${approvals}`);
  if (run.failureMessage) console.log(`[${index}] failureMessage: ${run.failureMessage}`);

  const kinds = new Map();
  for (const event of events) kinds.set(event.type, (kinds.get(event.type) ?? 0) + 1);
  console.log(`[${index}] event types: ${JSON.stringify(Object.fromEntries(kinds))}`);

  const requests = await modelRequests(runId, startedAt);
  console.log(`[${index}] 模型请求 ${requests.length} 次：${JSON.stringify(requests.map((item) => `${item.taskId.slice(0, 8)}${isCompactionRequest(item) ? "(压缩)" : ""}${item.truncated ? "(截断)" : ""}`))}`);

  const failures = [];
  if (run.status !== "completed") failures.push(`② 审批后恢复的 run 没有走到终态（status=${run.status}）`);
  if (!kinds.has("context_compaction_requested") || !kinds.has("context_compacted")) {
    failures.push(`③ 事件里缺少压缩事件（requested=${kinds.has("context_compaction_requested")} compacted=${kinds.has("context_compacted")}）`);
  }

  // 第二轮起点 = 审批决定之后创建的模型请求（服务端事件时间戳，不受客户端时钟影响）。
  const decided = events.find((event) => event.type === "approval_decided");
  if (!decided) {
    failures.push("① 没有审批决定事件，无法定位第二轮起点");
    return { runId, status: run.status, failures };
  }
  const decidedAt = new Date(decided.createdAt).getTime();
  const postResume = requests.filter((item) => new Date(item.createdAt).getTime() >= decidedAt);
  console.log(`[${index}] 第二轮模型请求 ${postResume.length} 次（审批决定于 ${decided.createdAt}）`);

  if (postResume.length === 0) {
    failures.push("① 审批恢复后没有任何模型请求：续跑没有真正跑起来");
  } else {
    // 判据 ①：第二轮的模型请求带上了第一轮历史（提示词标记 + 那次写入工具调用）。
    if (!postResume.some((item) => carriesRound1History(item))) {
      failures.push("① 第二轮没有任何模型请求带上第一轮历史（提示词 + 工具调用）");
    }
    // 压缩请求只由运行时自建：它带着第一轮历史，证明运行时真的解析并持有会话快照。
    const compaction = requests.find((item) => isCompactionRequest(item));
    if (!compaction) {
      failures.push("① 没有运行时发出的压缩请求，无法核对运行时是否持有第一轮历史");
    } else if (!carriesRound1History(compaction)) {
      failures.push("① 压缩请求里没有第一轮历史：运行时没有接上会话快照");
    }
    // 判据 ④：插话必须出现在恢复后首个请求之后的下一轮会话请求里（运行时回灌了 steeringMessages）。
    const later = postResume.slice(1).filter((item) => !isCompactionRequest(item));
    if (!later.some((item) => textOf(item).includes(STEERING_MARKER))) {
      failures.push("④ 插话没有出现在下一轮模型请求里（运行时吞掉了本步送达的插话）");
    }
  }

  return { runId, status: run.status, failures };
}

async function main() {
  const login = await api("/api/auth/login", { method: "POST", body: { username: USERNAME, password: PASSWORD } });
  userId = login.user?.id ?? "";
  console.log(`login ok: ${USERNAME}`);

  let canvasId = process.env.PI_PARITY_CANVAS_ID || "";
  if (canvasId === "") {
    const projects = (await api("/api/canvas-projects")).projects ?? [];
    if (projects.length === 0) throw new Error("账号下没有画布：审批判据要求画布写入工具可执行");
    canvasId = projects[0].id;
  }
  console.log(`canvas: ${canvasId}`);

  const tinyModelId = await ensureTinyModel();
  console.log(`小窗口渠道模型就绪：${TINY_MODEL_KEY}（上下文 ${TINY_CONTEXT_WINDOW}）`);

  const results = [];
  try {
    for (let index = 1; index <= ATTEMPTS; index += 1) {
      try {
        results.push(await runAttempt(index, canvasId));
      } catch (error) {
        const message = error instanceof Error ? error.message : String(error);
        console.log(`[${index}] 流程失败：${message}`);
        results.push({ runId: "", status: "error", failures: [`流程异常：${message}`] });
      }
    }
  } finally {
    await deleteTinyModel(tinyModelId);
  }

  const passed = results.filter((item) => item.failures.length === 0).length;
  for (const [index, result] of results.entries()) {
    if (result.failures.length > 0) console.log(`[${index + 1}] FAIL ${result.failures.join("；")}`);
    else console.log(`[${index + 1}] OK run=${result.runId} status=${result.status}`);
  }
  if (passed === results.length) {
    console.log(`DRAMAGON_PI_PARITY_OK pass=${passed}/${results.length}`);
    return;
  }
  console.log(`DRAMAGON_PI_PARITY_FAIL pass=${passed}/${results.length}`);
  process.exitCode = 1;
}

main().catch((error) => {
  console.log(`DRAMAGON_PI_PARITY_FAIL ${error instanceof Error ? error.message : String(error)}`);
  process.exitCode = 1;
});
