// Dramagon runtime：stdio + JSONL 协议层 + 真实执行环。
//
// 执行环两条路径，按「桥是否齐备」分流：
//   桥齐备（bridgeURL + bridgeToken + model.id）→ bridge-loop.mjs 的桥回调环（生产唯一路径）：
//     模型步 POST /model、工具步 POST /tool，模型流量走 run 上指定的受管渠道，计费与工具
//     治理都在 Go 侧。
//   无桥 → 请求带 llm 配置（Go 侧从 YINGCE_LLM_* 环境变量注入）时直连 OpenAI 兼容端点
//     （llm.mjs）执行一轮并回完整事件流；llm 也没有时走 adapter 注册表（默认 dsh，拉起 CLI
//     并翻译 NDJSON 事件）。无桥是独立运行形态（e2e / 本地直跑），不是降级。
// 旧 pi 执行进程（agent-runtime.mjs）已退役，本文件是唯一内嵌 runtime 入口。
//
// 请求里两个名字分属两个命名空间，不要混用：
//   runtime  Go 侧注册表的 key，决定拉起哪个入口文件（dramagon → 本文件）。
//            宿主不解释它。
//   adapter  本文件内部 adapter 注册表的 key，默认 dsh。
//
// stdout 事件形状（contract.go 的 EventKind）：
//   message_start / message_delta / message_end   openai 执行路径的对话事件
//   settled        成功完成（Go 侧 ReadOutput 返回 nil）
//   runtime_error  失败，带 message（Go 侧 ReadOutput 返回 error）
//   approval_wait  等待审批，不是失败（Go 侧 ReadOutput 识别但不当作错误）
//   bridge_error   宿主回调面投递失败（Go 侧 ReadOutput 同样判失败）
// Go 侧消费方：backend/internal/agent/runtime/runtime.go 的 ReadOutput。
//
// 契约形状：顶层只有 event / message / payload 三个键，message 只在错误事件里出现且
// 必须是字符串（contract.Event.Message）。其余字段一律进 payload——ReadOutput 按
// `message string` 解整行，顶层放对象会让整行解码失败、本轮被判失败。
//
// 两套信封不要混用：
//   stdout   {event, payload}  协议层诊断面，ReadOutput 读
//   桥回调   {type, ...fields} 治理层回灌面，app 的 cloudAgentPiEvent 读（平铺）
// 只有治理层事件走桥回调；settled / runtime_error / bridge_error / approval_wait 是
// 协议层语义，只写 stdout。

import { createInterface } from "node:readline";
import { pathToFileURL } from "node:url";

import { createRegistry, registerAdapter, resolveAdapter } from "./adapters/registry.mjs";
import { dshAdapter } from "./adapters/dsh.mjs";
import { BridgeFailure, modelIdOf, runBridgeLoop } from "./bridge-loop.mjs";
import { callChatCompletions } from "./llm.mjs";

const DEFAULT_ADAPTER = "dsh";

// llmOf 从请求里解析直连 OpenAI 兼容端点的配置（Go 侧从 YINGCE_LLM_* 环境变量
// 注入，全非空才带这个字段）。返回 null 表示请求没带 llm——runtime 侧 llm 缺失时
// dsh / 骨架按既有语义走；带了但形状残缺是协议违约，直接抛错响亮失败，
// 绝不静默降级（错误消息只描述字段形状，不含 apiKey）。
function llmOf(request) {
  const llm = request.llm;
  if (llm === undefined || llm === null) return null;
  const malformed = "Agent runtime request field llm must be an object with non-empty baseUrl, apiKey and model";
  if (typeof llm !== "object" || Array.isArray(llm)) {
    throw new Error(malformed);
  }
  const { baseUrl, apiKey, model } = llm;
  if (
    typeof baseUrl !== "string" || baseUrl.trim() === "" ||
    typeof apiKey !== "string" || apiKey.trim() === "" ||
    typeof model !== "string" || model.trim() === ""
  ) {
    throw new Error(malformed);
  }
  return { baseUrl, apiKey, model };
}

// stdout 事件写出（宿主默认面；测试经 createRuntimeHost 注入收集器，不污染真实 stdout）。
function emit(event, payload = {}) {
  process.stdout.write(`${JSON.stringify({ event, ...payload })}\n`);
}

function messageOf(error) {
  return error instanceof Error ? error.message : String(error);
}

// BridgeEventError 标记「宿主回调面投递失败」，与模型调用失败分开：
// 前者发 bridge_error、后者发 runtime_error。两者都让 Go 侧 ReadOutput 判失败，
// 但诊断语义不同——是回调面断了，还是模型调用断了。
// 基类 BridgeFailure 与 bridge-loop.mjs 的桥调用失败共用同一个判据。
class BridgeEventError extends BridgeFailure {}

// bridgeOf 从请求里解析宿主回调端点（Go 侧 Run 注入 bridgeURL / bridgeToken）。
// 两个字段要么都缺（没有回调面，治理层事件只写 stdout），要么都是非空字符串；
// 只给一半是协议违约，直接抛错响亮失败，绝不静默当成「没有回调面」。
//
// 导出给 DSH 入口复用：adapter 形态的事件也经这条宿主事件入口投递（同一套 URL 与鉴权头）。
export function bridgeOf(request) {
  const url = request.bridgeURL;
  const token = request.bridgeToken;
  const absent = (value) => value === undefined || value === null;
  if (absent(url) && absent(token)) return null;
  if (typeof url !== "string" || url.trim() === "" || typeof token !== "string" || token.trim() === "") {
    throw new Error("Agent runtime request fields bridgeURL and bridgeToken must both be non-empty strings");
  }
  return { url: url.replace(/\/+$/, ""), token };
}

// postBridgeEvent 把一条治理层事件投给宿主回调面（POST {bridgeURL}/event）。
// 宿主按平铺 {type, ...} 读，不是 {type, data}；鉴权是 bearer token。
// 失败必须响亮：回复送不到用户手里比本轮失败更糟，所以网络错误与非 2xx 都抛
// BridgeEventError，由调用方转成 bridge_error 并终止（不发 settled）。
//
// 导出给 DSH 入口复用：adapter 形态的事件走同一条投递通路（URL、鉴权头、载荷形状逐字对齐）。
export async function postBridgeEvent(bridge, type, fields) {
  let response;
  try {
    response = await fetch(`${bridge.url}/event`, {
      method: "POST",
      headers: { Authorization: `Bearer ${bridge.token}`, "Content-Type": "application/json" },
      body: JSON.stringify({ type, ...fields }),
    });
  } catch (error) {
    throw new BridgeEventError(`Agent runtime bridge event ${type} is unreachable: ${messageOf(error)}`);
  }
  if (!response.ok) {
    throw new BridgeEventError(`Agent runtime bridge event ${type} failed with HTTP ${response.status}`);
  }
}

// adapter 注册表：形状照 contract.go 的 Adapter（name / contractVersion / project）。
// run 是 adapter 的执行钩子，不属于契约面；缺省 run 表示「只声明、尚未实现」。
// 校验（声明的 capability 必须有实现）集中在 adapters/registry.mjs。
const registry = createRegistry();

// dsh adapter 由 adapters/dsh.mjs 提供：拉起 dsh 并把 NDJSON 翻译成契约事件。
registerAdapter(registry, dshAdapter);

// openai 真实执行路径：请求带 llm 配置时，dramagon 入口直连 OpenAI 兼容端点跑
// 一轮最小执行环（不含工具调用与多步编排，属后续票）。事件顺序照 contract.go 的
// EventKind：message_start → message_delta（非流式，整段 content 一次发出）→
// message_end → settled。失败只发一个错误事件、不发 settled（Go 侧 ReadOutput
// 据此判失败）；错误消息不得含 apiKey——llm.mjs 已保证，这里不做二次包装。
async function runLLMTurn(request, llm, { writeEvent, llmCall, exit, bridge, postEvent }) {
  const messageId = `msg-${request.runId || request.sessionId || "1"}`;
  // 治理层事件双写：stdout 是协议层诊断面（契约形状 {event, payload}），宿主回调面
  // 是前端回灌面（平铺 {type, ...}）。没有回调面时只写 stdout——那是独立运行形态
  // （e2e / 本地直跑），不是降级：那种形态本来就没有前端可回灌。
  async function publish(kind, fields) {
    writeEvent(kind, { payload: fields });
    if (bridge) await postEvent(bridge, kind, fields);
  }
  try {
    await publish("message_start", { role: "assistant", messageId });
    const { content, usage } = await llmCall({
      baseUrl: llm.baseUrl,
      apiKey: llm.apiKey,
      model: llm.model,
      prompt: typeof request.prompt === "string" ? request.prompt : "",
      systemPrompt: typeof request.systemPrompt === "string" ? request.systemPrompt : "",
    });
    await publish("message_delta", { delta: content, messageId });
    // messageId 必须与 delta 流一致：宿主据此把整段回复落成 assistant_message，
    // 前端按同一个 id 定稿流式气泡；缺了它会按 eventId 新开一条重复气泡。
    await publish("message_end", {
      messageId,
      message: { role: "assistant", content: [{ type: "text", text: content }] },
      contextUsage: null,
      usage: usage ?? null,
    });
    writeEvent("settled", { payload: { contextUsage: null, sessionFile: "", entries: 0 } });
  } catch (error) {
    writeEvent(error instanceof BridgeEventError ? "bridge_error" : "runtime_error", {
      message: messageOf(error),
    });
    exit(1);
  }
}

// adapterNameOf 从请求里解析点名的 adapter：空串 = 没点名。
// 字段存在但不是字符串是协议违约：响亮失败，不当成「没点名」（否则一次拼错的
// adapter 会静默变成别的执行形态）。
export function adapterNameOf(request) {
  const raw = request?.adapter;
  if (raw === undefined || raw === null) return "";
  if (typeof raw !== "string") {
    throw new Error("Agent runtime request field adapter must be a string");
  }
  return raw.trim();
}

// createRuntimeHost 组装骨架的行协议分发面（照 mcp-server.mjs 的 createMcpServer 模式）：
// registry / emit / exit 可注入，测试用自建注册表与收集器驱动同一段分发逻辑，
// 不起子进程、不写真实 stdout；缺省参数就是进程形态。
export function createRuntimeHost(options = {}) {
  const adapters = options.registry ?? registry;
  const writeEvent = options.emit ?? emit;
  const exit = options.exit ?? ((code) => {
    process.exitCode = code;
  });
  // llmCall 是 openai 执行路径的模型调用注入点：缺省直连真实端点，
  // 测试可替换成假实现驱动同一段事件序列逻辑。
  const llmCall = typeof options.llmCall === "function" ? options.llmCall : callChatCompletions;
  // postEvent 是宿主回调面的投递注入点：缺省真发 HTTP，测试可替换成收集器。
  const postEvent = typeof options.postEvent === "function" ? options.postEvent : postBridgeEvent;
  // maxSteps 是桥执行环的模型步上限（缺省 12）；测试用它驱动「上限用尽」分支。
  const maxSteps = options.maxSteps;
  // preferAdapter 是 adapter 优先形态（runtime-dsh.mjs）：请求点了名 adapter 时先跑它，
  // 而不是先走桥环。既有入口（runtime.mjs）不设它，桥优先的既定设计一个字不改。
  const preferAdapter = options.preferAdapter === true;

  // 宿主级协议错误（畸形输入、未知 adapter、未实现 adapter、执行位不支持）直接发
  // runtime_error，不经过 adapter 投影——它们不是 runtime 原生事件。
  function fail(message) {
    writeEvent("runtime_error", { message });
    exit(1);
  }

  function emitProjected(projected) {
    const { event, ...payload } = projected;
    writeEvent(event, payload);
  }

  function handleLine(line) {
    let request;
    try {
      request = JSON.parse(line);
    } catch (error) {
      fail(`Agent runtime request is not valid JSON: ${messageOf(error)}`);
      return;
    }
    if (!request || typeof request !== "object" || Array.isArray(request)) {
      fail("Agent runtime request must be a JSON object");
      return;
    }
    // 桥与 llm 配置都是协议字段：形状残缺一律响亮失败，不静默当成「没有」。
    let llm;
    let bridge;
    try {
      llm = llmOf(request);
      bridge = bridgeOf(request);
    } catch (error) {
      fail(messageOf(error));
      return;
    }
    // adapter 优先形态：请求点了名 adapter 就先跑它（第二执行体 DSH 走这条）。
    // 没点名时行为与今天逐字不变——仍然桥环。
    if (preferAdapter) {
      let named;
      try {
        named = adapterNameOf(request);
      } catch (error) {
        fail(messageOf(error));
        return;
      }
      if (named !== "") {
        return runAdapter(request, named);
      }
    }
    if (bridge && modelIdOf(request) !== "") {
      // 桥齐备就走桥回调环（生产唯一路径）：模型步与工具步都经 /model /tool，模型流量
      // 落在 run 上指定的受管渠道。带 llm 也不走直连——桥在时直连会绕过计费切面与工具治理。
      return runBridgeLoop(request, { writeEvent, postEvent, bridge, exit, maxSteps });
    }
    if (llm) {
      return runLLMTurn(request, llm, { writeEvent, llmCall, exit, bridge, postEvent });
    }
    let named;
    try {
      named = adapterNameOf(request);
    } catch (error) {
      fail(messageOf(error));
      return;
    }
    return runAdapter(request, named === "" ? DEFAULT_ADAPTER : named);
  }

  // runAdapter 按名字取 adapter 并执行它：未知 adapter、执行位不支持、未实现的
  // adapter 一律响亮失败，绝不静默降级。
  function runAdapter(request, name) {
    let adapter;
    try {
      adapter = resolveAdapter(adapters, name);
    } catch {
      fail(`unknown Agent runtime adapter: ${name}`);
      return undefined;
    }
    // 执行位守门：registry 只允许 local | container，但本宿主只实现了 local。
    // 声明 container 的 adapter 在这里响亮失败，绝不静默降级成 local 直跑——
    // 静默降级会让「起容器入内执行」的声明变成宿主内直跑，隔离边界被无声撕掉。
    if (adapter.execution === "container") {
      fail(`Agent runtime adapter ${name}: execution "container" is declared but this runtime host only supports "local"`);
      return undefined;
    }
    if (typeof adapter.run !== "function") {
      fail(`Agent runtime adapter ${name} is declared but not implemented`);
      return undefined;
    }
    // run 的两种形态（见 adapters/registry.mjs）：返回 Promise 的 adapter 自己投影并通过
    // emit 写出契约事件；返回原生事件序列的由宿主逐条 project 后写出。
    const result = adapter.run(request, emitProjected);
    if (result && typeof result.then === "function") {
      return result;
    }
    for (const raw of result) {
      const projected = adapter.project(raw);
      if (projected) emitProjected(projected);
    }
    return undefined;
  }

  return { handleLine };
}

// createDramagonRuntime 是 dramagon 入口的具名装配面：与 createRuntimeHost 同参，
// 含 llmCall 注入点（openai 执行路径的测试替换位）。名字即入口语义——「dramagon
// 走真实执行」的可注入测试面在这里，宿主分发逻辑只有一份。
export function createDramagonRuntime(options = {}) {
  return createRuntimeHost(options);
}

async function main() {
  const { handleLine } = createRuntimeHost();
  const lines = createInterface({ input: process.stdin, crlfDelay: Infinity });
  for await (const line of lines) {
    if (line.trim() === "") continue;
    await handleLine(line);
  }
}

// 直接执行才读 stdin；被测试 import 时保持无副作用（判定照 mcp-server.mjs）。
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main().catch((error) => {
    emit("runtime_error", { message: messageOf(error) });
    process.exitCode = 1;
  });
}
