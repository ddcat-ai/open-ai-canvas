#!/usr/bin/env node
// S15 判据的可执行化：存储 / 鉴权 / 通知 / 限流四个切面全关时，
// 「创建任务」「Agent 模型步」「系统渠道代理」三条主流程必须无报错跑通，且不留悬空预扣。
//
// 环境门：ASPECTS_E2E=1 才真跑；缺省打印 SKIP 并以 0 退出——没有环境的机器上它不是失败。
//
// 前置：后端必须以 CANVAS_ASPECTS_OFF=storage,auth,notify,ratelimit 启动
//   （四个切面共用这一个开关来源）。脚本先探测限流切面是否真的关掉：
//   同一 IP 连续错误登录在限流开启时会返回 429；探测到 429 说明后端没按要求启动，
//   打印 SKIP（环境不满足，不是失败）。
//
// 「无扣费」的口径（只断言探测自身产生了什么，全部是增量，不是绝对值）：
//   ① 探测前后 reservedMicrocredits 不得增加；
//   ② 探测自己创建并取消的那个任务，其订单必须已释放——账本里出现对应 refund 流水；
//   ③ 探测期间不得新增 uncertain 订单。
//
// 为什么不断言「reservedMicrocredits == 0」：uncertain 订单是计费切面 MarkBillingUncertain
// 按设计保留的「费用状态待核对」的钱（等人工核对），既不是泄漏，也不会被本判据的探测产生。
// 绝对值会把既存的待核对订单误判成失败——独立复验已证实：探测自身新增的 reserve 为 0，
// 而账号上原本就有 2 笔 uncertain 订单各 1000 微积分。断言必须指向「探测新增了什么」。
//
// Agent 模型步与系统渠道代理本身是真实模型调用，按渠道定价正常计费（settle），
// 不在「无扣费」断言内；它们只要不留下悬空预扣、不新增 uncertain 订单即可。
//
// 环境变量：
//   ASPECTS_E2E_BASE_URL   后端地址（默认 http://127.0.0.1:8080）
//   ASPECTS_E2E_USERNAME   登录账号（默认 verifyadmin）
//   ASPECTS_E2E_PASSWORD   登录口令（默认 Verify#2026）
//   ASPECTS_E2E_CHANNEL_ID 受管渠道（默认 CHANNEL_000001）
//   ASPECTS_E2E_MODEL      渠道模型标识（默认 Qwen3.6-35B）
//   ASPECTS_E2E_CANVAS_ID  指定画布（缺省取账号下第一个画布）
//   ASPECTS_E2E_TIMEOUT_MS 轮询上限（默认 300000）
//
// 输出：末行 ASPECTS_OFF_OK / ASPECTS_OFF_FAIL / SKIP。ASPECTS_OFF_FAIL 以非零退出。

const BASE = (process.env.ASPECTS_E2E_BASE_URL || "http://127.0.0.1:8080").replace(/\/+$/, "");
const USERNAME = process.env.ASPECTS_E2E_USERNAME || "verifyadmin";
const PASSWORD = process.env.ASPECTS_E2E_PASSWORD || "Verify#2026";
const CHANNEL_ID = process.env.ASPECTS_E2E_CHANNEL_ID || "CHANNEL_000001";
const MODEL_KEY = process.env.ASPECTS_E2E_MODEL || "Qwen3.6-35B";
const TIMEOUT_MS = Number(process.env.ASPECTS_E2E_TIMEOUT_MS || 300_000);
const AGENT_PROMPT = "用一句话说明当前画布的用途";
const TASK_PROMPT = "只回复 OK";
const TERMINAL = new Set(["completed", "failed", "cancelled", "rejected"]);

if (process.env.ASPECTS_E2E !== "1") {
  console.log("SKIP ASPECTS_E2E != 1；需要以 CANVAS_ASPECTS_OFF=storage,auth,notify,ratelimit 启动的后端才能真跑 S15 判据");
  process.exit(0);
}

let cookie = "";

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

// api 调一次后端业务接口：解 {code,data,msg} 信封，code !== 0 一律抛错（HTTP 200 不等于业务成功）。
async function api(path, { method = "GET", body, timeoutMs = 60_000, allowStatus = [] } = {}) {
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
  if (!response.ok && !allowStatus.includes(response.status)) {
    throw new Error(`${method} ${path} failed with HTTP ${response.status}: ${text.slice(0, 300)}`);
  }
  if (response.ok && payload && payload.code !== undefined && payload.code !== 0) {
    throw new Error(`${method} ${path} failed with code ${payload.code}: ${payload.msg ?? ""}`);
  }
  return { status: response.status, payload, data: payload?.data ?? payload };
}

// fetchRun 读运行详情，并把事件分页读全（单页上限 500，超出用 sinceSeq 续读）。
async function fetchRun(runId) {
  let run = (await api(`/api/agent/runs/${runId}?fromStart=true&eventLimit=500`)).data.run;
  const events = [...(run.events ?? [])];
  let lastSeq = events.length > 0 ? events[events.length - 1].seq : 0;
  while (lastSeq < (run.latestSeq ?? 0)) {
    run = (await api(`/api/agent/runs/${runId}?sinceSeq=${lastSeq}&eventLimit=500`)).data.run;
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

async function wallet() {
  const { data } = await api("/api/wallet");
  return {
    available: Number(data?.account?.availableMicrocredits ?? 0),
    reserved: Number(data?.account?.reservedMicrocredits ?? 0),
  };
}

// ledgerRefundExists 判断账本里是否已有该订单的释放流水（refund / release）。
async function ledgerRefundExists(orderId) {
  if (!orderId) return false;
  for (const type of ["refund", "release"]) {
    const { data } = await api(`/api/wallet?type=${type}&page=1&limit=100`);
    const entries = data?.entries ?? [];
    if (entries.some((entry) => entry?.billingOrderId === orderId)) return true;
  }
  return false;
}

// billingOrders 读管理端订单列表（按状态过滤，分页读全前若干页）。
async function billingOrders(status) {
  const items = [];
  for (let page = 1; page <= 5; page += 1) {
    const { data } = await api(`/api/admin/billing-orders?status=${status}&page=${page}&limit=100`);
    const orders = data?.orders ?? [];
    items.push(...orders);
    if (orders.length < 100) break;
  }
  return items;
}

// probeRateLimitOff 用连续错误登录探测限流切面是否已关掉：关掉时不会返回 429。
async function probeRateLimitOff() {
  const attempts = 12;
  for (let index = 0; index < attempts; index += 1) {
    const { status } = await api("/api/auth/login", {
      method: "POST",
      body: { username: "aspects-off-probe", password: "wrong-password" },
      allowStatus: [400, 401, 403, 429],
    });
    if (status === 429) return false;
  }
  return true;
}

async function main() {
  await api("/api/auth/login", { method: "POST", body: { username: USERNAME, password: PASSWORD } });
  console.log(`login ok: ${USERNAME}`);

  if (!(await probeRateLimitOff())) {
    console.log("SKIP 限流切面仍在拦截（连续错误登录返回 429）：后端未以 CANVAS_ASPECTS_OFF=storage,auth,notify,ratelimit 启动");
    return;
  }
  console.log("rate limit aspect off: 连续 12 次错误登录未触发 429");

  let canvasId = process.env.ASPECTS_E2E_CANVAS_ID || "";
  if (canvasId === "") {
    const projects = (await api("/api/canvas-projects")).data.projects ?? [];
    if (projects.length === 0) {
      throw new Error("账号下没有画布：创建任务路径需要画布，先在画布工作台建一个画布");
    }
    canvasId = projects[0].id;
  }
  console.log(`canvas: ${canvasId}`);

  const failures = [];

  // 基线：探测开始前的预扣与既存 uncertain 订单。断言全部是「探测新增了什么」的增量，
  // 不用绝对值——既存 uncertain 订单是 MarkBillingUncertain 按设计保留的待核对金额。
  const beforeWallet = await wallet();
  const beforeUncertainIds = new Set((await billingOrders("uncertain")).map((order) => order.id));
  console.log(
    `baseline: reserved=${beforeWallet.reserved} available=${beforeWallet.available} uncertainOrders=${beforeUncertainIds.size}`,
  );

  // 路径一：创建任务（创建后立即取消；订单是否释放由末尾的账本/订单状态断言判定）。
  //
  // 这里刻意不比较「创建前后的可用余额」：取消被拒（第三方请求已提交）时退款是异步落账的，
  // 紧接着读钱包会读到退款前的中间态，断言会误报。订单释放以末尾的账本 refund 流水 +
  // 订单状态为准。
  const created = await api("/api/tasks", {
    method: "POST",
    body: {
      type: "canvas_text",
      prompt: TASK_PROMPT,
      projectId: canvasId,
      input: { config: { channelId: CHANNEL_ID, model: MODEL_KEY } },
      maxChargeMicrocredits: 100_000,
      idempotencyKey: `aspects-off-task-${Date.now()}`,
    },
  });
  const taskId = created.data?.id;
  const taskOrderId = created.data?.billingOrderId ?? "";
  if (!taskId) failures.push("创建任务没有返回任务 ID");
  console.log(`task created: ${taskId} order=${taskOrderId || "(none)"}`);
  if (taskId) {
    const cancelled = await api(`/api/tasks/${taskId}/cancel`, { method: "POST", allowStatus: [400] });
    if (cancelled.status === 400) {
      console.log(`task cancel skipped: ${cancelled.payload?.msg ?? "任务已终态"}`);
    } else {
      console.log("task cancelled");
    }
  }

  // 路径二：Agent 模型步（真实模型调用，必须收尾成功并产出助手文本）。
  const run = (
    await api("/api/agent/runs", {
      method: "POST",
      body: {
        canvasId,
        prompt: AGENT_PROMPT,
        channelId: CHANNEL_ID,
        channelModelKey: MODEL_KEY,
        permissionMode: "read_only",
        contextScope: ["canvas"],
        budget: { maxCredits: 5 },
        idempotencyKey: `aspects-off-run-${Date.now()}`,
      },
    })
  ).data.run;
  console.log(`agent run created: ${run.id}`);
  const deadline = Date.now() + TIMEOUT_MS;
  let detail = await fetchRun(run.id);
  while (!TERMINAL.has(detail.run.status) && Date.now() < deadline) {
    await sleep(2000);
    detail = await fetchRun(run.id);
  }
  const assistantTexts = detail.events.filter(
    (event) => (event.type === "assistant_message" || event.type === "assistant_delta") && textOf(event) !== "",
  );
  console.log(`agent run status: ${detail.run.status} events: ${detail.events.length} assistantTexts: ${assistantTexts.length}`);
  if (detail.run.failureMessage) console.log(`agent failureMessage: ${detail.run.failureMessage}`);
  if (detail.run.status !== "completed") failures.push(`Agent 运行未成功收尾（status=${detail.run.status}）`);
  if (assistantTexts.length === 0) failures.push("Agent 运行没有产出助手文本（模型步没有跑通）");

  // 路径三：系统渠道代理（真实上游调用，必须返回可用回复）。
  const proxy = await api(`/api/ai/system/${CHANNEL_ID}/chat/completions`, {
    method: "POST",
    body: { model: MODEL_KEY, messages: [{ role: "user", content: TASK_PROMPT }] },
    timeoutMs: 120_000,
  });
  const proxyContent = proxy.payload?.choices?.[0]?.message?.content ?? "";
  console.log(`system proxy: HTTP ${proxy.status} content length ${String(proxyContent).length}`);
  if (proxy.status !== 200) failures.push(`系统渠道代理返回 HTTP ${proxy.status}`);
  if (String(proxyContent).trim() === "") failures.push("系统渠道代理没有返回助手内容");

  // 增量断言：只看探测自身产生了什么（绝对值 reserved == 0 不作为判据，见文件头说明）。
  const afterWallet = await wallet();
  const afterUncertain = await billingOrders("uncertain");
  const newUncertain = afterUncertain.filter((order) => !beforeUncertainIds.has(order.id));
  const probeOrder = (await billingOrders("all")).find((order) => order.id === taskOrderId);
  const probeOrderStatus = taskOrderId === "" ? "(no-order)" : (probeOrder?.status ?? "(missing)");
  const orderReleased =
    taskOrderId === "" ? true : (await ledgerRefundExists(taskOrderId)) && probeOrderStatus === "refunded";
  console.log(
    `wallet: reserved ${beforeWallet.reserved} → ${afterWallet.reserved}（available ${beforeWallet.available} → ${afterWallet.available}）`,
  );
  console.log(
    `assertions: reservedNotIncreased=${afterWallet.reserved <= beforeWallet.reserved} probeOrderReleased=${orderReleased}(status=${probeOrderStatus}) newUncertainOrders=${newUncertain.length}`,
  );
  if (afterWallet.reserved > beforeWallet.reserved) {
    failures.push(`探测新增了预扣：reservedMicrocredits ${beforeWallet.reserved} → ${afterWallet.reserved}`);
  }
  if (!orderReleased) {
    failures.push(
      `探测自己创建的任务订单没有释放（账本 refund 流水或订单状态不成立）：order=${taskOrderId} status=${probeOrderStatus}`,
    );
  }
  if (newUncertain.length > 0) {
    failures.push(`探测新增了 ${newUncertain.length} 笔 uncertain 订单：${newUncertain.map((order) => order.id).join(",")}`);
  }

  if (failures.length > 0) {
    console.log(`ASPECTS_OFF_FAIL ${failures.join("；")}`);
    process.exitCode = 1;
    return;
  }
  console.log(
    `ASPECTS_OFF_OK task=${taskId} run=${run.id} runStatus=${detail.run.status} assistantTexts=${assistantTexts.length} reservedBefore=${beforeWallet.reserved} reservedAfter=${afterWallet.reserved} probeOrderReleased=${orderReleased} probeOrderStatus=${probeOrderStatus} newUncertainOrders=${newUncertain.length}`,
  );
}

main().catch((error) => {
  console.log(`ASPECTS_OFF_FAIL ${error instanceof Error ? error.message : String(error)}`);
  process.exitCode = 1;
});
