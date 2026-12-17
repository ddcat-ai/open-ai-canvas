// Dramagon 桥驱动执行环：模型步走 POST {bridgeURL}/model，工具步走 POST {bridgeURL}/tool。
//
// 这是生产唯一路径（桥在就走桥）。模型流量因此落在 run 上指定的受管渠道，计费、渠道路由、
// 工具治理与审批全部由 Go 侧桥处理器持有；本文件不读环境变量、不持有任何上游密钥——
// 桥请求只带本轮的 bridge bearer，密钥既不进请求体也不进错误消息。
//
// 无桥（bridgeURL / bridgeToken / model.id 任一缺失）时本文件不参与：runtime.mjs 走既有
// 直连 LLM 路径，那是独立运行形态（e2e / 本地直跑），不是降级。
//
// 终局语义（Go 侧 ReadOutput 与 coordinator 的判定依据）：
//   settled         正常收尾（模型给出最终回答，或工具要求终止本轮）
//   approval_wait   等审批 / 等用户输入：不是失败，**不发 settled**
//   bridge_error    桥回调失败（网络、非 2xx、响应形状违约）：**不发 settled**
//   runtime_error   步骤上限用尽、压缩失败等非桥失败：**不发 settled**，不静默截断
//
// 四个运行时能力都在这里接线（治理层零改动）：
//   会话续跑   request.sessionJSONL 解析回历史，本轮消息按同一形状写回并投 session_snapshot
//   审批恢复   暂停前把挂起的调用写成占位工具结果并落快照；恢复的 run 带历史与恢复提示词进来
//   上下文压缩 越线时发 compaction_start / compaction_end，把老消息折叠成摘要消息
//   插话       本步送达的 steeringMessages 在「有工具结果」「直接收尾」「暂停」三条路径上都不丢
//
// 桥模式**不发布模型文本治理事件**（message_start / message_delta / message_end，stdout 与
// 桥都不发）：模型文本的权威来源已经是 Go 侧模型步（/model 桥自己落 assistant_delta /
// assistant_message），运行时再发一遍就是第二个来源，前端会渲染出两个一模一样的助手气泡
// （messageId 不同）。运行时在桥模式下只发自己才有事实依据的事件：
//   tool_call / tool_result  工具步（Go 侧执行器另发 tool_completed 回执）
//   session_snapshot         会话快照（只投桥：见 snapshot 的说明）
//   compaction_start / compaction_end  压缩生命周期（只投桥）
//   approval_wait            审批 / 用户输入暂停
//   settled / bridge_error / runtime_error  协议层终局
// 非桥的直连 LLM 路径没有 Go 模型步，运行时仍是唯一来源，那里照发不误（见 runtime.mjs）。
//
// stdout 契约（contract.go）：顶层只有 event / message / payload；message 只在错误事件里
// 且必须是字符串。approval_wait 的 reason / approvalId / toolName / callId 是 Go 侧
// ReadOutput 直接从顶层解的标量字段（全部字符串），其余治理层字段一律进 payload。

import {
  compactionRequestMessages,
  estimateMessagesTokens,
  foldMessages,
  isContextOverflowError,
  planCompaction,
} from "./compaction.mjs";
import { SessionError, parseSessionJSONL, serializeSessionJSONL, sessionEntries, writeSessionFile } from "./session.mjs";

const DEFAULT_MAX_STEPS = 12;

// 审批暂停时 Go 侧交给运行时的占位结果；缺失时用同一句兜底，
// 让 Go 侧 repair 仍能把它认成占位并换成批准后的真实回执。
const APPROVAL_PAUSE_TEXT = "操作正在等待用户审批。";

// BridgeFailure 是「宿主回调面失败」的共同基类：/model、/tool 与 /event 的投递失败都归它，
// 由调用方转成 bridge_error。runtime.mjs 的 BridgeEventError 继承同一个基类，两处判据一致。
export class BridgeFailure extends Error {}

// BridgeCallError 标记一次桥调用本身失败（不可达、非 2xx、响应形状违约）。
export class BridgeCallError extends BridgeFailure {}

function messageOf(error) {
  return error instanceof Error ? error.message : String(error);
}

// modelIdOf 取本轮模型标识。桥路径必须有它：Go 侧 /model 会按运行配置校验 modelId，
// 空标识既无法路由也无法计费。缺失时返回空串，runtime.mjs 据此回落到直连路径。
export function modelIdOf(request) {
  const id = request?.model?.id;
  return typeof id === "string" && id.trim() !== "" ? id.trim() : "";
}

// toolsOf 把请求里的工具清单投影成 /model 认的 {name, description, parameters}。
// 缺 description 时用工具名兜底（Go 侧 runtimeToolSchemas 同样兜底），缺 parameters 时给
// 空对象 schema——工具白名单与执行仍由 Go 侧按运行状态裁决，这里只负责声明形状。
function toolsOf(request) {
  const tools = Array.isArray(request?.tools) ? request.tools : [];
  const result = [];
  for (const tool of tools) {
    if (!tool || typeof tool !== "object" || Array.isArray(tool)) continue;
    const name = typeof tool.name === "string" ? tool.name.trim() : "";
    if (name === "") continue;
    const description = typeof tool.description === "string" && tool.description.trim() !== "" ? tool.description : name;
    const parameters = tool.parameters && typeof tool.parameters === "object" ? tool.parameters : { type: "object", properties: {} };
    result.push({ name, description, parameters });
  }
  return result;
}

// toolCallsOf 取出并校验模型步返回的工具调用。形状违约（缺 id / 缺名字 / 参数不是对象）
// 直接抛 BridgeCallError：把坏批次交回 Go 只会得到一句泛化校验错误，掩盖真实原因。
function toolCallsOf(result) {
  const calls = Array.isArray(result?.toolCalls) ? result.toolCalls : [];
  const parsed = [];
  for (const call of calls) {
    if (!call || typeof call !== "object" || Array.isArray(call)) {
      throw new BridgeCallError("Agent bridge model response contains a malformed tool call");
    }
    const id = typeof call.id === "string" ? call.id.trim() : "";
    const name = typeof call.name === "string" ? call.name.trim() : "";
    if (id === "" || name === "") {
      throw new BridgeCallError("Agent bridge model response tool call is missing an id or name");
    }
    let args = call.arguments;
    if (typeof args === "string") {
      try {
        args = JSON.parse(args);
      } catch {
        args = null;
      }
    }
    if (!args || typeof args !== "object" || Array.isArray(args)) {
      throw new BridgeCallError(`Agent bridge model response tool call ${id} has non-object arguments`);
    }
    const entry = { id, name, arguments: args };
    if (typeof call.item_id === "string" && call.item_id !== "") entry.item_id = call.item_id;
    if (typeof call.thoughtSignature === "string" && call.thoughtSignature !== "") entry.thoughtSignature = call.thoughtSignature;
    parsed.push(entry);
  }
  return parsed;
}

// assistantMessage 把模型步结果还原成运行时消息形状（canonicalFromRuntimeMessages 认的
// assistant content parts）。思考回传内容只经 thinkingSignature 往返，运行时不解读。
function assistantMessage(result, calls) {
  const content = [];
  if (typeof result.reasoningPassback === "string" && result.reasoningPassback !== "") {
    content.push({
      type: "thinking",
      thinking: typeof result.reasoning === "string" ? result.reasoning : "",
      thinkingSignature: result.reasoningPassback,
    });
  }
  if (typeof result.text === "string" && result.text !== "") {
    content.push({ type: "text", text: result.text });
  }
  for (const call of calls) {
    const part = { type: "toolCall", id: call.id, name: call.name, arguments: call.arguments };
    if (call.item_id) part.itemId = call.item_id;
    if (call.thoughtSignature) part.thoughtSignature = call.thoughtSignature;
    content.push(part);
  }
  return { role: "assistant", content };
}

// toolContent 把 /tool 回执转成回灌给模型的正文。空正文 / "null" 会让模型回空回复，
// 统一替换成结构化错误占位（与 Go 侧 cloudAgentPiToolResult 的兜底一致）。
function toolContent(result) {
  const raw = result.content ?? result;
  let text = typeof raw === "string" ? raw : JSON.stringify(raw ?? {});
  if (typeof text !== "string" || text.trim() === "" || text === "null") {
    text = JSON.stringify({ error: "工具没有返回结果" });
  }
  return text;
}

// pauseContent 取暂停时回灌给历史的占位结果。Go 侧 repair 认得这句占位，
// 恢复后会用批准后的真实回执替换它，模型因此看得到「这次调用当时在等审批」。
function pauseContent(result) {
  const raw = result?.content;
  if (typeof raw === "string" && raw.trim() !== "" && raw !== "null") return raw;
  return APPROVAL_PAUSE_TEXT;
}

// steeringOf 取出本步送达的插话正文。插话必须真正到达模型：服务端在送达时已标记，
// 运行时不回灌就等于吞掉用户消息。
function steeringOf(result) {
  const list = Array.isArray(result?.steeringMessages) ? result.steeringMessages : [];
  return list.filter((text) => typeof text === "string" && text.trim() !== "");
}

// appendSteering 把本步送达的插话按 user 消息接在历史末尾。位置只能在工具结果之后
// （或没有任何未配对调用时）：插进未配对的工具调用之间会让服务端历史校验判失败。
function appendSteering(messages, steering) {
  for (const text of steering) messages.push({ role: "user", content: text });
}

// contextUsageOf 把运行时估算包装成 Go 侧 compaction 事件认的读数形状。
function contextUsageOf(tokens, contextWindow) {
  if (!Number.isFinite(contextWindow) || contextWindow <= 0) return null;
  return { tokens, contextWindow, percent: Math.round((tokens / contextWindow) * 1000) / 10 };
}

// bridgeCall 发一次桥调用。失败一律抛 BridgeCallError（网络错误与非 2xx 都算）：
// 桥断掉时本轮必须响亮失败，绝不能当成「模型没说话」继续走完并补一个 settled。
async function bridgeCall(bridge, path, body) {
  let response;
  try {
    response = await fetch(`${bridge.url}${path}`, {
      method: "POST",
      headers: { Authorization: `Bearer ${bridge.token}`, "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
  } catch (error) {
    throw new BridgeCallError(`Agent bridge ${path} is unreachable: ${messageOf(error)}`);
  }
  let data = {};
  try {
    data = await response.json();
  } catch {
    data = {};
  }
  if (!response.ok) {
    const detail = typeof data?.error === "string" ? data.error.trim() : "";
    throw new BridgeCallError(`Agent bridge ${path} failed with HTTP ${response.status}${detail === "" ? "" : `: ${detail}`}`);
  }
  if (!data || typeof data !== "object" || Array.isArray(data)) {
    throw new BridgeCallError(`Agent bridge ${path} returned a non-object response`);
  }
  return data;
}

// pauseFields 只保留 Go 侧 ReadOutput 从顶层解的标量字段（全部字符串）。
function pauseFields(fields) {
  const out = {};
  for (const key of ["reason", "approvalId", "toolName", "callId"]) {
    if (typeof fields[key] === "string" && fields[key] !== "") out[key] = fields[key];
  }
  return out;
}

// sessionMessages 组装本轮起始历史：落库会话 + 本轮提示词。
// 会话非空时 Go 侧把提示词换成恢复提示词（runCloudAgentPiSession 第 6 步），
// 所以这里照旧把它作为一条新的 user 消息接在历史末尾。
function sessionMessages(request, prompt) {
  const messages = parseSessionJSONL(request?.sessionJSONL);
  if (prompt !== "") messages.push({ role: "user", content: prompt });
  return messages;
}

// runBridgeLoop 跑完一整轮桥驱动执行环。
//
// writeEvent 写 stdout 契约事件；postEvent 投治理层事件到桥回调面（两者双写，见 publish）；
// bridge 是 {url, token}；exit 设置退出码；maxSteps 是本轮模型步上限（默认 12）；
// runDir 是父进程给的本轮私有目录（默认读 YINGCE_AGENT_RUN_DIR），只用于落会话文件。
export async function runBridgeLoop(request, { writeEvent, postEvent, bridge, exit, maxSteps = DEFAULT_MAX_STEPS, runDir = process.env.YINGCE_AGENT_RUN_DIR ?? "" }) {
  const modelId = modelIdOf(request);
  const prompt = typeof request?.prompt === "string" ? request.prompt : "";
  const systemPrompt = typeof request?.systemPrompt === "string" ? request.systemPrompt : "";
  const tools = toolsOf(request);
  const limit = Number.isInteger(maxSteps) && maxSteps > 0 ? maxSteps : DEFAULT_MAX_STEPS;
  // 首轮由会话快照与提示词构成；后续步由本文件追加 assistant / toolResult / 插话消息。
  // 解析放在 try 里：坏快照按 runtime_error 收场，不能让恢复的 run 在半截历史上开工。
  let messages = [];
  let sessionFile = "";
  let compactionSeq = 0;

  // 治理层事件双写：stdout 是协议层诊断面（契约形状 {event, payload}），桥回调面是前端
  // 回灌面（平铺 {type, ...}）。
  async function publish(kind, fields) {
    writeEvent(kind, { payload: fields });
    await postEvent(bridge, kind, fields);
  }

  function fail(kind, message) {
    writeEvent(kind, { message });
    exit(1);
  }

  // 暂停不是失败：发 approval_wait（stdout + 桥）并终止，不发 settled。
  // 桥投递失败仍按桥失败收场——回灌面断了必须响亮。
  async function pause(fields) {
    const scalars = pauseFields(fields);
    writeEvent("approval_wait", scalars);
    await postEvent(bridge, "approval_wait", scalars);
  }

  // snapshot 把当前会话投给 Go 侧落库（handlePiSessionSnapshot）。它只走桥回调、不写
  // stdout：快照是治理层持久化事件，正文可达数 MB，而 stdout 是协议层诊断面且单行有上限。
  // 投递失败必须让本轮失败——快照丢了，审批恢复与续轮就接不上历史。
  async function snapshot() {
    const sessionJSONL = serializeSessionJSONL(messages);
    await postEvent(bridge, "session_snapshot", { sessionJSONL, contextUsage: null });
    sessionFile = await writeSessionFile(runDir, sessionJSONL);
  }

  // compact 折叠老消息：发 compaction_start → 用 purpose 为 compaction 且不带 tools 的
  // /model 求摘要 → 把老消息换成摘要消息 → 发 compaction_end。
  // 返回 false 表示压缩途中撞上审批暂停，本轮到此为止（调用方不得再发模型步）。
  // 压缩失败一律先发 compaction_end（hasResult 为 false）再抛错：绝不静默继续用原历史。
  async function compact(plan, reason) {
    const { policy, older, recent, tokensBefore } = plan;
    const compactionId = `compaction-${++compactionSeq}`;
    const before = contextUsageOf(tokensBefore, policy.contextWindow);
    await postEvent(bridge, "compaction_start", { compactionId, reason, contextUsage: before });
    let result;
    try {
      result = await bridgeCall(bridge, "/model", {
        modelId,
        purpose: "compaction",
        systemPrompt: "",
        messages: compactionRequestMessages(older),
        tools: [],
        thinkingLevel: "off",
        contextUsage: null,
      });
    } catch (error) {
      await postEvent(bridge, "compaction_end", {
        compactionId, reason, aborted: false, willRetry: false, hasResult: false,
        errorMessage: messageOf(error), tokensBefore, contextUsage: before,
      });
      throw error;
    }
    if (result.pause === true) {
      await postEvent(bridge, "compaction_end", {
        compactionId, reason, aborted: true, willRetry: false, hasResult: false, tokensBefore, contextUsage: before,
      });
      await pause({ reason: typeof result.reason === "string" ? result.reason : "awaiting_approval" });
      return false;
    }
    const summary = typeof result.text === "string" ? result.text.trim() : "";
    if (summary === "") {
      const message = "Agent bridge compaction returned an empty summary";
      await postEvent(bridge, "compaction_end", {
        compactionId, reason, aborted: false, willRetry: false, hasResult: false,
        errorMessage: message, tokensBefore, contextUsage: before,
      });
      throw new Error(message);
    }
    messages.length = 0;
    messages.push(...foldMessages(summary, recent));
    const estimatedTokensAfter = estimateMessagesTokens(messages);
    await postEvent(bridge, "compaction_end", {
      compactionId, reason, aborted: false, willRetry: false, hasResult: true,
      tokensBefore, estimatedTokensAfter, contextUsage: contextUsageOf(estimatedTokensAfter, policy.contextWindow),
    });
    return true;
  }

  // modelStep 发一次会话模型步。超窗标记（Go 侧不重发同一份超大输入）在这里就地压缩
  // 再重做同一步；其余失败照旧抛给调用方。
  async function modelStep() {
    const body = () => ({
      modelId,
      purpose: "conversation",
      systemPrompt,
      messages,
      tools,
      thinkingLevel: "off",
      contextUsage: null,
    });
    try {
      return await bridgeCall(bridge, "/model", body());
    } catch (error) {
      if (!(error instanceof BridgeCallError) || !isContextOverflowError(error)) throw error;
      // 上游已判定超窗：估算只是估算，这里强制折叠（有可折叠的老消息就压）。
      const plan = planCompaction(messages, request, { force: true });
      if (plan === null) throw error;
      const compacted = await compact(plan, "context_overflow");
      if (!compacted) return null;
      await snapshot();
      return bridgeCall(bridge, "/model", body());
    }
  }

  let settled = false;
  try {
    messages = sessionMessages(request, prompt);
    for (let step = 1; step <= limit; step += 1) {
      const plan = planCompaction(messages, request);
      if (plan !== null) {
        const compacted = await compact(plan, "context_pressure");
        if (!compacted) return;
        await snapshot();
      }
      const result = await modelStep();
      if (result === null) return;
      if (result.pause === true) {
        await snapshot();
        await pause({ reason: typeof result.reason === "string" ? result.reason : "awaiting_approval" });
        return;
      }
      // 模型文本只回灌进 messages（下一步的上下文），不发布治理事件：Go 侧模型步已经是
      // 文本的权威来源，运行时再发一遍会让前端渲染出两个相同内容的助手气泡。
      const calls = toolCallsOf(result);
      const steering = steeringOf(result);
      messages.push(assistantMessage(result, calls));
      if (calls.length === 0) {
        if (steering.length > 0) {
          // 收尾路径上的插话不能吞：挂着的插话让会话再走一步（与 pi 的 steer 语义一致）。
          appendSteering(messages, steering);
          await snapshot();
          continue;
        }
        settled = true;
        break;
      }
      let terminated = false;
      for (const call of calls) {
        await publish("tool_call", { callId: call.id, toolName: call.name });
        const toolResult = await bridgeCall(bridge, "/tool", { callId: call.id, name: call.name, arguments: call.arguments });
        if (toolResult.pause === true) {
          // 挂起的调用写占位工具结果，本步已送达的插话接在它后面，然后落快照再暂停：
          // 恢复的 run 由此接得上历史、挂起的调用与插话（Go 侧 repair 会把占位换成真实回执）。
          messages.push({ role: "toolResult", toolCallId: call.id, content: pauseContent(toolResult) });
          appendSteering(messages, steering);
          await snapshot();
          await pause({
            reason: typeof toolResult.reason === "string" ? toolResult.reason : "awaiting_approval",
            approvalId: toolResult.approvalId,
            toolName: call.name,
            callId: call.id,
          });
          return;
        }
        const content = toolContent(toolResult);
        await publish("tool_result", { callId: call.id, toolName: call.name, isError: Boolean(toolResult.isError) });
        messages.push({ role: "toolResult", toolCallId: call.id, content });
        if (toolResult.terminate === true) terminated = true;
      }
      // 插话只能在工具结果之后追加：调用未配对时插入 user 消息会让服务端历史校验失败。
      appendSteering(messages, steering);
      await snapshot();
      if (terminated) {
        // 工具要求终止本轮（如向用户提问）：运行状态由服务端持久化，本轮正常收尾。
        settled = true;
        break;
      }
    }
    if (!settled) {
      fail("runtime_error", `Agent bridge loop exhausted its ${limit}-step budget before the model produced a final answer`);
      return;
    }
    await snapshot();
    writeEvent("settled", { payload: { contextUsage: null, sessionFile, entries: sessionEntries(messages) } });
  } catch (error) {
    if (error instanceof SessionError) {
      fail("runtime_error", messageOf(error));
      return;
    }
    fail(error instanceof BridgeFailure ? "bridge_error" : "runtime_error", messageOf(error));
  }
}
