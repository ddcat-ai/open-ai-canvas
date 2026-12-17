// 桥驱动执行环的验收：模型步与工具步都经桥回调，暂停与失败各有终局事件。
//
// 这里的每条用例都对着一个真 HTTP 回调面（不是注入的假 fetch）：路径、bearer、请求体
// 字段与响应形状都是桥契约的一部分，注入假实现会把「拼错路径」「漏带 bearer」这类
// 缺陷一起放过。
//
// 反例（各自会让哪条断言失败）：
//   - 模型步不走 /model 而直连上游 → 用例 1 的 /model 请求数为 0。
//   - 工具结果不回灌进 messages → 用例 2 第二步 /model 看不到 toolResult 消息，工具循环不收敛。
//   - /tool 返回 pause 仍补 settled → 用例 3 失败（审批等待被当成成功完成）。
//   - /model 非 2xx 被吞成成功 → 用例 4 失败（桥断了却判本轮成功）。
//   - 步骤上限用尽后静默收尾 → 用例 5 失败（截断被伪装成完成）。
//   - 把密钥写进请求体或错误消息 → 用例 6 失败。
//   - 空工具结果原样回灌 → 用例 7 失败（模型会回空回复）。
//   - 桥模式仍发 message_start / message_delta / message_end → 用例 8 失败
//     （Go 侧模型步已是文本权威来源，运行时再发一遍前端会渲染两个相同气泡）。

import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { runBridgeLoop } from "./bridge-loop.mjs";
import { parseSessionJSONL, serializeSessionJSONL } from "./session.mjs";

const TOKEN = "b".repeat(64);
const MODEL = { id: "glm-5", name: "glm-5", contextWindow: 128000, maxTokens: 8192 };
const TOOLS = [{ name: "canvas_get_state", label: "读取画布", description: "读取当前画布状态", parameters: { type: "object", properties: {} } }];

function request(overrides = {}) {
  return {
    runId: "run-1",
    prompt: "先读取当前画布状态",
    systemPrompt: "你是画布助手",
    model: MODEL,
    tools: TOOLS,
    ...overrides,
  };
}

// 宿主收集器：stdout 事件、退出码与桥事件投递都落在内存里。
function host({ maxSteps, runDir } = {}) {
  const events = [];
  const exits = [];
  const posted = [];
  return {
    events,
    exits,
    posted,
    options: {
      writeEvent: (event, payload = {}) => events.push({ event, ...payload }),
      postEvent: async (bridge, type, fields) => {
        posted.push({ type, ...fields });
      },
      exit: (code) => exits.push(code),
      ...(maxSteps === undefined ? {} : { maxSteps }),
      ...(runDir === undefined ? {} : { runDir }),
    },
  };
}

// snapshotsOf 取出投给桥的会话快照（只走桥回调，不写 stdout），按投递顺序返回 JSONL。
function snapshotsOf(posted) {
  return posted.filter((event) => event.type === "session_snapshot").map((event) => event.sessionJSONL);
}

// messagesOf 把一条会话快照解析回运行时消息（形状由 session.mjs 校验）。
function messagesOf(jsonl) {
  return parseSessionJSONL(jsonl);
}

// 起一个真 HTTP 回调面：按路径分流，responder 决定每个请求的回应。
async function startBridge(responder) {
  const calls = [];
  const server = createServer((req, res) => {
    let body = "";
    req.setEncoding("utf8");
    req.on("data", (chunk) => {
      body += chunk;
    });
    req.on("end", async () => {
      const call = {
        method: req.method,
        url: req.url,
        authorization: req.headers.authorization,
        contentType: req.headers["content-type"],
        body: body === "" ? {} : JSON.parse(body),
      };
      calls.push(call);
      const reply = await responder(call, calls);
      res.writeHead(reply.status ?? 200, { "Content-Type": "application/json" });
      res.end(JSON.stringify(reply.body ?? {}));
    });
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const { port } = server.address();
  return {
    url: `http://127.0.0.1:${port}`,
    token: TOKEN,
    calls,
    close: () => new Promise((resolve) => server.close(resolve)),
  };
}

function kindsOf(events) {
  return events.map((event) => event.event);
}

test("模型步与工具步都经桥回调：/model 请求体照契约，工具结果回灌后收敛", async () => {
  const bridge = await startBridge((call, calls) => {
    if (call.url === "/model") {
      const modelCalls = calls.filter((item) => item.url === "/model").length;
      if (modelCalls === 1) {
        return { body: { text: "我先读一下画布。", toolCalls: [{ id: "call-1", name: "canvas_get_state", arguments: {} }], usage: { totalTokens: 12 } } };
      }
      return { body: { text: "画布上有 2 个节点。", toolCalls: [] } };
    }
    if (call.url === "/tool") {
      return { body: { content: '{"nodes":[{"id":"n1"},{"id":"n2"}]}', isError: false } };
    }
    return { status: 404, body: { error: "unexpected path" } };
  });
  try {
    const { events, exits, posted, options } = host();
    await runBridgeLoop(request(), { ...options, bridge });

    const modelCalls = bridge.calls.filter((call) => call.url === "/model");
    const toolCalls = bridge.calls.filter((call) => call.url === "/tool");
    assert.equal(modelCalls.length, 2, `模型步应发生 2 次，实际 ${JSON.stringify(bridge.calls.map((call) => call.url))}`);
    assert.equal(toolCalls.length, 1);
    for (const call of bridge.calls) {
      assert.equal(call.method, "POST");
      assert.equal(call.authorization, `Bearer ${TOKEN}`);
      assert.match(String(call.contentType), /application\/json/);
    }
    // /model 请求体照 cloudAgentPiModelRequest。
    const first = modelCalls[0].body;
    assert.equal(first.modelId, "glm-5");
    assert.equal(first.purpose, "conversation");
    assert.equal(first.systemPrompt, "你是画布助手");
    assert.equal(first.thinkingLevel, "off");
    assert.equal(first.contextUsage, null);
    assert.deepEqual(first.messages, [{ role: "user", content: "先读取当前画布状态" }]);
    assert.deepEqual(first.tools, [{ name: "canvas_get_state", description: "读取当前画布状态", parameters: { type: "object", properties: {} } }]);
    // /tool 请求体照桥契约：callId / name / arguments。
    assert.deepEqual(toolCalls[0].body, { callId: "call-1", name: "canvas_get_state", arguments: {} });
    // 第二步必须带着 assistant 工具调用与对应工具结果，否则服务端历史校验判失败。
    const second = modelCalls[1].body.messages;
    assert.equal(second.length, 3);
    assert.equal(second[1].role, "assistant");
    assert.deepEqual(second[1].content, [
      { type: "text", text: "我先读一下画布。" },
      { type: "toolCall", id: "call-1", name: "canvas_get_state", arguments: {} },
    ]);
    assert.deepEqual(second[2], { role: "toolResult", toolCallId: "call-1", content: '{"nodes":[{"id":"n1"},{"id":"n2"}]}' });
    // 终局：正常收尾，settled 只写 stdout。
    assert.deepEqual(kindsOf(events), ["tool_call", "tool_result", "settled"]);
    assert.deepEqual(exits, []);
    // settled 报告真实会话：条目数是本轮攒下的消息条数，不再写死零。
    assert.equal(events.at(-1).payload.entries, 4);
    // 每步结束与收尾前都投一条会话快照（Go 侧据此落库，续轮与审批恢复靠它）。
    const snapshots = snapshotsOf(posted);
    assert.equal(snapshots.length, 2);
    assert.deepEqual(messagesOf(snapshots.at(-1)).map((message) => message.role), ["user", "assistant", "toolResult", "assistant"]);
  } finally {
    await bridge.close();
  }
});

test("工具循环收敛：工具步之后模型给出最终回答即 settled，不再多发 /tool", async () => {
  const bridge = await startBridge((call, calls) => {
    if (call.url === "/model") {
      const modelCalls = calls.filter((item) => item.url === "/model").length;
      return modelCalls === 1
        ? { body: { text: "", toolCalls: [{ id: "call-1", name: "canvas_get_state", arguments: { scope: "all" } }] } }
        : { body: { text: "看完了。", toolCalls: [] } };
    }
    return { body: { content: "{}", isError: false } };
  });
  try {
    const { events, exits, options } = host();
    await runBridgeLoop(request(), { ...options, bridge });

    assert.equal(bridge.calls.filter((call) => call.url === "/tool").length, 1);
    assert.equal(events.filter((event) => event.event === "settled").length, 1);
    assert.equal(events.filter((event) => event.event === "tool_call").length, 1);
    assert.equal(events.filter((event) => event.event === "tool_result").length, 1);
    // 工具步的治理层事件带 callId 与工具名，回执语义可核。
    const receipt = events.find((event) => event.event === "tool_result");
    assert.deepEqual(receipt.payload, { callId: "call-1", toolName: "canvas_get_state", isError: false });
    assert.deepEqual(exits, []);
  } finally {
    await bridge.close();
  }
});

test("/tool 返回 pause：发 approval_wait（stdout + 桥）、不发 settled、不再进步", async () => {
  const bridge = await startBridge((call) => {
    if (call.url === "/model") {
      return { body: { text: "", toolCalls: [{ id: "call-1", name: "canvas_apply_ops", arguments: { ops: [] } }] } };
    }
    return { body: { pause: true, approvalId: "run-1-1-0", content: "操作正在等待用户审批。" } };
  });
  try {
    const { events, exits, posted, options } = host();
    await runBridgeLoop(request(), { ...options, bridge });

    const waits = events.filter((event) => event.event === "approval_wait");
    assert.equal(waits.length, 1, `events: ${JSON.stringify(events)}`);
    // Go 侧 ReadOutput 从顶层解这些标量字段。
    assert.equal(waits[0].approvalId, "run-1-1-0");
    assert.equal(waits[0].toolName, "canvas_apply_ops");
    assert.equal(waits[0].callId, "call-1");
    assert.equal(typeof waits[0].reason, "string");
    assert.equal(events.filter((event) => event.event === "settled").length, 0, "审批等待不得补 settled");
    assert.deepEqual(exits, [], "审批等待不是失败，不设退出码");
    assert.ok(posted.some((event) => event.type === "approval_wait"), "暂停也要回灌治理层");
    assert.equal(bridge.calls.filter((call) => call.url === "/model").length, 1, "暂停后不得再发模型步");
  } finally {
    await bridge.close();
  }
});

test("/model 返回 pause（等审批）：同样发 approval_wait 且不发 settled", async () => {
  const bridge = await startBridge(() => ({ body: { pause: true, reason: "awaiting_approval" } }));
  try {
    const { events, exits, options } = host();
    await runBridgeLoop(request(), { ...options, bridge });

    assert.equal(events.filter((event) => event.event === "approval_wait").length, 1);
    assert.equal(events.at(-1).reason, "awaiting_approval");
    assert.equal(events.filter((event) => event.event === "settled").length, 0);
    assert.equal(bridge.calls.filter((call) => call.url === "/tool").length, 0);
    assert.deepEqual(exits, []);
  } finally {
    await bridge.close();
  }
});

test("/model 非 2xx：发 bridge_error、不发 settled、退出码 1", async () => {
  const bridge = await startBridge(() => ({ status: 422, body: { error: "run already terminated" } }));
  try {
    const { events, exits, options } = host();
    await runBridgeLoop(request(), { ...options, bridge });

    const errors = events.filter((event) => event.event === "bridge_error");
    assert.equal(errors.length, 1, `events: ${JSON.stringify(events)}`);
    assert.equal(typeof errors[0].message, "string");
    assert.match(errors[0].message, /\/model failed with HTTP 422/);
    assert.equal(events.filter((event) => event.event === "settled").length, 0);
    assert.equal(events.filter((event) => event.event === "runtime_error").length, 0, "桥失败与步骤上限语义不同");
    assert.deepEqual(exits, [1]);
  } finally {
    await bridge.close();
  }
});

test("桥不可达（连接被拒）：发 bridge_error、不发 settled", async () => {
  const bridge = await startBridge(() => ({ body: {} }));
  const deadURL = bridge.url;
  await bridge.close();

  const { events, exits, options } = host();
  await runBridgeLoop(request(), { ...options, bridge: { url: deadURL, token: TOKEN } });

  const errors = events.filter((event) => event.event === "bridge_error");
  assert.equal(errors.length, 1);
  assert.match(errors[0].message, /is unreachable/);
  assert.equal(events.filter((event) => event.event === "settled").length, 0);
  assert.deepEqual(exits, [1]);
});

test("步骤上限用尽：runtime_error、不发 settled（不静默截断）", async () => {
  const bridge = await startBridge((call, calls) => {
    if (call.url === "/model") {
      const step = calls.filter((item) => item.url === "/model").length;
      return { body: { text: "", toolCalls: [{ id: `call-${step}`, name: "canvas_get_state", arguments: {} }] } };
    }
    return { body: { content: "{}", isError: false } };
  });
  try {
    const { events, exits, options } = host({ maxSteps: 2 });
    await runBridgeLoop(request(), { ...options, bridge });

    const errors = events.filter((event) => event.event === "runtime_error");
    assert.equal(errors.length, 1, `events: ${JSON.stringify(kindsOf(events))}`);
    assert.match(errors[0].message, /2-step budget/);
    assert.equal(events.filter((event) => event.event === "settled").length, 0, "上限用尽不得伪装成完成");
    assert.equal(bridge.calls.filter((call) => call.url === "/model").length, 2);
    assert.deepEqual(exits, [1]);
  } finally {
    await bridge.close();
  }
});

test("桥模式不发布模型文本治理事件：stdout 与桥都不发 message_start / message_delta / message_end", async () => {
  const bridge = await startBridge((call, calls) => {
    if (call.url === "/model") {
      const step = calls.filter((item) => item.url === "/model").length;
      return step === 1
        ? { body: { text: "我先读一下画布。", toolCalls: [{ id: "call-1", name: "canvas_get_state", arguments: {} }] } }
        : { body: { text: "画布上有 2 个节点。", toolCalls: [] } };
    }
    return { body: { content: '{"nodes":[]}', isError: false } };
  });
  try {
    const { events, posted, options } = host();
    await runBridgeLoop(request(), { ...options, bridge });

    // 模型文本的权威来源是 Go 侧模型步：运行时再发一遍就是第二个来源，
    // 前端会按不同 messageId 渲染出两个一模一样的助手气泡。
    const textKinds = ["message_start", "message_delta", "message_end"];
    for (const kind of textKinds) {
      assert.equal(events.filter((event) => event.event === kind).length, 0, `stdout 不得发 ${kind}: ${JSON.stringify(events)}`);
      assert.equal(posted.filter((event) => event.type === kind).length, 0, `桥不得收 ${kind}: ${JSON.stringify(posted)}`);
    }
    // 运行时仍有自己才有事实依据的事件要发（会话快照是治理层持久化事件，只投桥）。
    assert.deepEqual(posted.filter((event) => event.type !== "session_snapshot").map((event) => event.type), ["tool_call", "tool_result"]);
    assert.ok(posted.some((event) => event.type === "session_snapshot"), "会话快照必须投给桥回调面");
    // 文本仍然回灌进下一步的上下文（否则工具结果无从配对）。
    const second = bridge.calls.filter((call) => call.url === "/model")[1].body.messages;
    assert.equal(second[1].content[0].text, "我先读一下画布。");
  } finally {
    await bridge.close();
  }
});

test("桥路径不携带任何上游密钥：请求体与错误消息都不含 apiKey", async () => {
  const bridge = await startBridge(() => ({ status: 500, body: { error: "upstream refused" } }));
  try {
    const { events, options } = host();
    // 请求里同时带 llm（宿主环境变量注入的直连配置）：桥在时不得使用，也不得外泄。
    const withLLM = request({ llm: { baseUrl: "http://127.0.0.1:9/v1", apiKey: "sk-secret-value", model: "glm-5" } });
    await runBridgeLoop(withLLM, { ...options, bridge });

    const serialized = JSON.stringify(bridge.calls);
    assert.ok(!serialized.includes("sk-secret-value"), "桥请求体不得带上游密钥");
    assert.ok(!serialized.includes("apiKey"), "桥请求体不得带 apiKey 字段");
    const errorText = JSON.stringify(events);
    assert.ok(!errorText.includes("sk-secret-value"), "错误消息不得泄漏密钥");
    assert.ok(bridge.calls.every((call) => call.url === "/model"), "桥路径不得直连上游");
  } finally {
    await bridge.close();
  }
});

test("空工具结果不回灌空文本：替换成结构化占位，避免模型回空回复", async () => {
  const bridge = await startBridge((call, calls) => {
    if (call.url === "/model") {
      const modelCalls = calls.filter((item) => item.url === "/model").length;
      return modelCalls === 1
        ? { body: { text: "", toolCalls: [{ id: "call-1", name: "canvas_get_state", arguments: {} }] } }
        : { body: { text: "好的。", toolCalls: [] } };
    }
    return { body: { content: "null" } };
  });
  try {
    const { events, options } = host();
    await runBridgeLoop(request(), { ...options, bridge });

    const second = bridge.calls.filter((call) => call.url === "/model")[1].body.messages;
    const toolMessage = second.find((message) => message.role === "toolResult");
    assert.ok(toolMessage, "工具结果必须回灌");
    assert.notEqual(toolMessage.content, "null");
    assert.match(toolMessage.content, /工具没有返回结果/);
    assert.equal(events.filter((event) => event.event === "settled").length, 1);
  } finally {
    await bridge.close();
  }
});

test("模型步响应形状违约（工具调用缺 id）：bridge_error，不发 settled", async () => {
  const bridge = await startBridge(() => ({ body: { text: "", toolCalls: [{ name: "canvas_get_state", arguments: {} }] } }));
  try {
    const { events, exits, options } = host();
    await runBridgeLoop(request(), { ...options, bridge });

    const errors = events.filter((event) => event.event === "bridge_error");
    assert.equal(errors.length, 1);
    assert.match(errors[0].message, /missing an id or name/);
    assert.equal(events.filter((event) => event.event === "settled").length, 0);
    assert.deepEqual(exits, [1]);
  } finally {
    await bridge.close();
  }
});

test("工具要求终止本轮（terminate）：不再发模型步，正常 settled", async () => {
  const bridge = await startBridge((call) => {
    if (call.url === "/model") {
      return { body: { text: "", toolCalls: [{ id: "call-1", name: "ask_user", arguments: { phase: "question" } }] } };
    }
    return { body: { content: '{"phase":"question"}', isError: false, terminate: true } };
  });
  try {
    const { events, exits, options } = host();
    await runBridgeLoop(request(), { ...options, bridge });

    assert.equal(bridge.calls.filter((call) => call.url === "/model").length, 1);
    assert.equal(events.filter((event) => event.event === "settled").length, 1);
    assert.deepEqual(exits, []);
  } finally {
    await bridge.close();
  }
});

test("插话（steeringMessages）在工具结果之后回灌为 user 消息", async () => {
  const bridge = await startBridge((call, calls) => {
    if (call.url === "/model") {
      const modelCalls = calls.filter((item) => item.url === "/model").length;
      if (modelCalls === 1) {
        return { body: { text: "", toolCalls: [{ id: "call-1", name: "canvas_get_state", arguments: {} }], steeringMessages: ["顺便看看分镜"] } };
      }
      return { body: { text: "好的。", toolCalls: [] } };
    }
    return { body: { content: "{}", isError: false } };
  });
  try {
    const { options } = host();
    await runBridgeLoop(request(), { ...options, bridge });

    const second = bridge.calls.filter((call) => call.url === "/model")[1].body.messages;
    assert.equal(second.at(-1).role, "user");
    assert.equal(second.at(-1).content, "顺便看看分镜");
    // 插话必须在工具结果之后：调用未配对时插入 user 消息会让服务端历史校验失败。
    const toolIndex = second.findIndex((message) => message.role === "toolResult");
    assert.ok(toolIndex >= 0 && toolIndex < second.length - 1);
  } finally {
    await bridge.close();
  }
});

// —— 四个运行时能力：会话续跑 / 审批恢复 / 上下文压缩 / 插话全覆盖 ——
//
// 反例（各自会让哪条断言失败）：
//   - 忽略 request.sessionJSONL 只用提示词起一轮 → 续跑与恢复两条用例的第一步 /model
//     看不到历史。
//   - 暂停前不落快照 / 不写占位工具结果 → 恢复的 run 接不上挂起的调用。
//   - 越线不压缩，或压缩请求带 tools → 压缩用例的 compaction 事件与请求体断言失败。
//   - 压缩失败后继续用原历史 → 压缩失败用例会看到第二次会话模型步。
//   - 收尾或暂停路径吞掉插话 → 插话两条用例的快照 / 下一步请求里没有插话。

const PAUSE_TEXT = "操作正在等待用户审批。";
const RESUME_PROMPT = "用户已批准刚才等待审批的操作，已执行完成，结果如下：\n{\"ok\":true}";

// historyJSONL 造一份上一轮落库的会话：提示词 + 工具调用 + 工具结果 + 最终回答。
function historyJSONL() {
  return serializeSessionJSONL([
    { role: "user", content: "先读取当前画布状态" },
    {
      role: "assistant",
      content: [{ type: "text", text: "我先读一下画布。" }, { type: "toolCall", id: "call-1", name: "canvas_get_state", arguments: {} }],
    },
    { role: "toolResult", toolCallId: "call-1", content: '{"nodes":[{"id":"n1"}]}' },
    { role: "assistant", content: [{ type: "text", text: "画布上有 1 个节点。" }] },
  ]);
}

test("会话续跑：带 sessionJSONL 的第二轮把历史接在提示词之前，settled 报告真实会话文件", async () => {
  const bridge = await startBridge((call) => {
    if (call.url === "/model") return { body: { text: "好的。", toolCalls: [] } };
    return { status: 404, body: { error: "unexpected path" } };
  });
  const dir = await mkdtemp(join(tmpdir(), "dramagon-bridge-"));
  try {
    const { events, exits, posted, options } = host({ runDir: dir });
    await runBridgeLoop(request({ sessionJSONL: historyJSONL(), prompt: "再看一眼分镜" }), { ...options, bridge });

    const first = bridge.calls.find((call) => call.url === "/model").body;
    assert.deepEqual(first.messages.map((message) => message.role), ["user", "assistant", "toolResult", "assistant", "user"]);
    assert.equal(first.messages.at(-1).content, "再看一眼分镜");
    // 历史必须逐字带上（工具调用与结果都在），否则续轮等于重新开工。
    assert.deepEqual(first.messages[1].content.at(-1), { type: "toolCall", id: "call-1", name: "canvas_get_state", arguments: {} });
    assert.equal(first.messages[2].toolCallId, "call-1");
    // 收尾前落快照；settled 报告真实会话文件与条目数。
    const snapshots = snapshotsOf(posted);
    assert.equal(snapshots.length, 1);
    assert.equal(events.at(-1).event, "settled");
    assert.equal(events.at(-1).payload.entries, 6, "历史 4 条 + 本轮提示词 + 本轮回答");
    const sessionFile = events.at(-1).payload.sessionFile;
    assert.equal(sessionFile, join(dir, "sessions", "session.jsonl"));
    assert.equal(await readFile(sessionFile, "utf8"), snapshots.at(-1));
    assert.deepEqual(exits, []);
  } finally {
    await bridge.close();
    await rm(dir, { recursive: true, force: true });
  }
});

test("审批暂停：挂起的调用写成占位工具结果并落快照，不发 settled", async () => {
  const bridge = await startBridge((call) => {
    if (call.url === "/model") {
      return { body: { text: "我来创建节点。", toolCalls: [{ id: "call-1", name: "canvas_apply_ops", arguments: { ops: [] } }] } };
    }
    return { body: { pause: true, approvalId: "run-1-1-0", content: PAUSE_TEXT } };
  });
  try {
    const { events, exits, posted, options } = host();
    await runBridgeLoop(request(), { ...options, bridge });

    assert.equal(events.filter((event) => event.event === "settled").length, 0, "审批等待不得补 settled");
    const waits = events.filter((event) => event.event === "approval_wait");
    assert.equal(waits.length, 1);
    assert.equal(waits[0].approvalId, "run-1-1-0");
    // 快照里挂起的调用必须留痕：恢复的 run 靠它接上历史（Go 侧 repair 会把占位换成真实回执）。
    const snapshot = messagesOf(snapshotsOf(posted).at(-1));
    assert.deepEqual(snapshot.map((message) => message.role), ["user", "assistant", "toolResult"]);
    assert.deepEqual(snapshot.at(-1), { role: "toolResult", toolCallId: "call-1", content: PAUSE_TEXT });
    // 暂停前必须先落快照：快照丢了，恢复就接不上历史。
    const types = posted.map((event) => event.type);
    assert.ok(types.lastIndexOf("session_snapshot") < types.lastIndexOf("approval_wait"));
    assert.deepEqual(exits, []);
  } finally {
    await bridge.close();
  }
});

test("审批恢复：第二轮带会话与恢复提示词，第一步 /model 带历史、挂起的调用与恢复提示词", async () => {
  const pausedSession = serializeSessionJSONL([
    { role: "user", content: "先读取当前画布状态" },
    {
      role: "assistant",
      content: [{ type: "text", text: "我来创建节点。" }, { type: "toolCall", id: "call-1", name: "canvas_apply_ops", arguments: { ops: [] } }],
    },
    { role: "toolResult", toolCallId: "call-1", content: PAUSE_TEXT },
  ]);
  const bridge = await startBridge((call) => {
    if (call.url === "/model") return { body: { text: "节点已创建。", toolCalls: [] } };
    return { status: 404, body: { error: "unexpected path" } };
  });
  try {
    const { events, exits, options } = host();
    await runBridgeLoop(request({ sessionJSONL: pausedSession, prompt: RESUME_PROMPT }), { ...options, bridge });

    const first = bridge.calls.find((call) => call.url === "/model").body;
    assert.deepEqual(first.messages.map((message) => message.role), ["user", "assistant", "toolResult", "user"]);
    // 挂起的调用与它的占位结果都接上了，恢复提示词接在末尾。
    assert.equal(first.messages[2].toolCallId, "call-1");
    assert.equal(first.messages.at(-1).content, RESUME_PROMPT);
    assert.equal(events.filter((event) => event.event === "settled").length, 1);
    assert.deepEqual(exits, []);
  } finally {
    await bridge.close();
  }
});

test("收尾路径上的插话不被吞：模型直接给最终回答时仍再走一步，插话进下一步请求", async () => {
  const bridge = await startBridge((call, calls) => {
    if (call.url === "/model") {
      const modelCalls = calls.filter((item) => item.url === "/model").length;
      return modelCalls === 1
        ? { body: { text: "完成了。", toolCalls: [], steeringMessages: ["顺便看看分镜"] } }
        : { body: { text: "好的，分镜也看过了。", toolCalls: [] } };
    }
    return { status: 404, body: { error: "unexpected path" } };
  });
  try {
    const { events, exits, options } = host();
    await runBridgeLoop(request(), { ...options, bridge });

    const modelCalls = bridge.calls.filter((call) => call.url === "/model");
    assert.equal(modelCalls.length, 2, "带插话的收尾必须再走一步");
    const second = modelCalls[1].body.messages;
    assert.equal(second.at(-1).role, "user");
    assert.equal(second.at(-1).content, "顺便看看分镜");
    assert.equal(events.filter((event) => event.event === "settled").length, 1, "插话送达后才收尾");
    assert.equal(events.filter((event) => event.event === "approval_wait").length, 0);
    assert.deepEqual(exits, []);
  } finally {
    await bridge.close();
  }
});

test("暂停路径上的插话不被吞：快照里插话接在占位工具结果之后", async () => {
  const bridge = await startBridge((call) => {
    if (call.url === "/model") {
      return {
        body: {
          text: "我来创建节点。",
          toolCalls: [{ id: "call-1", name: "canvas_apply_ops", arguments: { ops: [] } }],
          steeringMessages: ["别忘了字幕"],
        },
      };
    }
    return { body: { pause: true, approvalId: "run-1-1-0", content: PAUSE_TEXT } };
  });
  try {
    const { events, exits, posted, options } = host();
    await runBridgeLoop(request(), { ...options, bridge });

    const snapshot = messagesOf(snapshotsOf(posted).at(-1));
    assert.deepEqual(snapshot.map((message) => message.role), ["user", "assistant", "toolResult", "user"]);
    // 插话必须在占位工具结果之后：插进未配对的调用之间会让服务端历史校验失败。
    assert.equal(snapshot.at(-1).content, "别忘了字幕");
    assert.equal(snapshot[2].toolCallId, "call-1");
    assert.equal(events.filter((event) => event.event === "approval_wait").length, 1);
    assert.equal(events.filter((event) => event.event === "settled").length, 0);
    assert.equal(bridge.calls.filter((call) => call.url === "/model").length, 1);
    assert.deepEqual(exits, []);
  } finally {
    await bridge.close();
  }
});

// compactionRequest 造一份会越线的请求：窗口 4096、reserve 2048 → 触发线 2048 token。
function compactionRequest(overrides = {}) {
  return request({
    model: { ...MODEL, contextWindow: 4096 },
    compaction: { enabled: true, reserveTokens: 2048, keepRecentTokens: 1024 },
    prompt: "画".repeat(9000),
    ...overrides,
  });
}

test("上下文压缩触发：发 compaction_start / compaction_end，摘要请求不带工具，历史折叠成摘要", async () => {
  const bridge = await startBridge((call) => {
    if (call.url !== "/model") return { status: 404, body: { error: "unexpected path" } };
    if (call.body.purpose === "compaction") return { body: { text: "用户要读画布；已读到 1 个节点。", toolCalls: [] } };
    return { body: { text: "好的。", toolCalls: [] } };
  });
  try {
    const { events, exits, posted, options } = host({ maxSteps: 1 });
    await runBridgeLoop(compactionRequest(), { ...options, bridge });

    const starts = posted.filter((event) => event.type === "compaction_start");
    const ends = posted.filter((event) => event.type === "compaction_end");
    assert.equal(starts.length, 1);
    assert.equal(ends.length, 1);
    assert.equal(typeof starts[0].compactionId, "string");
    assert.equal(ends[0].compactionId, starts[0].compactionId);
    assert.equal(ends[0].hasResult, true);
    assert.ok(ends[0].tokensBefore >= 2048);
    assert.ok(ends[0].estimatedTokensAfter < ends[0].tokensBefore, "压缩必须真的缩短历史");

    const modelCalls = bridge.calls.filter((call) => call.url === "/model");
    const summaryCall = modelCalls.find((call) => call.body.purpose === "compaction");
    assert.ok(summaryCall, "必须发一次 purpose 为 compaction 的模型请求");
    assert.deepEqual(summaryCall.body.tools, [], "压缩请求不得携带工具");
    assert.equal(summaryCall.body.messages[0].role, "system");
    assert.ok(summaryCall.body.messages[0].content.startsWith("You are a context summarization assistant."));
    // 折叠后的会话请求以摘要消息开头，原始提示词不再原样重复。
    const conversation = modelCalls.find((call) => call.body.purpose === "conversation");
    assert.equal(conversation.body.messages[0].role, "compactionSummary");
    assert.equal(conversation.body.messages[0].summary, "用户要读画布；已读到 1 个节点。");
    // 压缩步不占会话步预算：maxSteps=1 仍能收尾。
    assert.equal(events.filter((event) => event.event === "settled").length, 1);
    assert.deepEqual(exits, []);
  } finally {
    await bridge.close();
  }
});

test("压缩失败不静默继续：发 compaction_end（hasResult=false）并让本轮响亮失败", async () => {
  const bridge = await startBridge((call) => {
    if (call.url !== "/model") return { status: 404, body: { error: "unexpected path" } };
    if (call.body.purpose === "compaction") return { status: 500, body: { error: "upstream refused" } };
    return { body: { text: "好的。", toolCalls: [] } };
  });
  try {
    const { events, exits, posted, options } = host();
    await runBridgeLoop(compactionRequest(), { ...options, bridge });

    const ends = posted.filter((event) => event.type === "compaction_end");
    assert.equal(ends.length, 1);
    assert.equal(ends[0].hasResult, false);
    assert.equal(typeof ends[0].errorMessage, "string");
    // 绝不静默继续：压缩失败后不得再发会话模型步，也不得补 settled。
    assert.equal(bridge.calls.filter((call) => call.url === "/model").length, 1);
    assert.equal(events.filter((event) => event.event === "settled").length, 0);
    assert.equal(events.filter((event) => event.event === "bridge_error").length, 1);
    assert.deepEqual(exits, [1]);
  } finally {
    await bridge.close();
  }
});

test("压缩摘要为空同样不静默继续：发 compaction_end（hasResult=false）并失败", async () => {
  const bridge = await startBridge((call) => {
    if (call.url !== "/model") return { status: 404, body: { error: "unexpected path" } };
    if (call.body.purpose === "compaction") return { body: { text: "   ", toolCalls: [] } };
    return { body: { text: "好的。", toolCalls: [] } };
  });
  try {
    const { events, exits, posted, options } = host();
    await runBridgeLoop(compactionRequest(), { ...options, bridge });

    assert.equal(posted.filter((event) => event.type === "compaction_end")[0].hasResult, false);
    assert.equal(bridge.calls.filter((call) => call.url === "/model").length, 1);
    assert.equal(events.filter((event) => event.event === "runtime_error").length, 1);
    assert.equal(events.filter((event) => event.event === "settled").length, 0);
    assert.deepEqual(exits, [1]);
  } finally {
    await bridge.close();
  }
});

test("压缩途中撞上审批暂停：压缩标记为已取消并发 approval_wait，不发 settled", async () => {
  const bridge = await startBridge((call) => {
    if (call.url !== "/model") return { status: 404, body: { error: "unexpected path" } };
    if (call.body.purpose === "compaction") return { body: { pause: true, reason: "awaiting_approval" } };
    return { body: { text: "好的。", toolCalls: [] } };
  });
  try {
    const { events, exits, posted, options } = host();
    await runBridgeLoop(compactionRequest(), { ...options, bridge });

    const end = posted.filter((event) => event.type === "compaction_end")[0];
    assert.equal(end.aborted, true);
    assert.equal(end.hasResult, false);
    assert.equal(events.filter((event) => event.event === "approval_wait").length, 1);
    assert.equal(events.filter((event) => event.event === "settled").length, 0);
    assert.equal(bridge.calls.filter((call) => call.url === "/model").length, 1, "暂停后不得再发模型步");
    assert.deepEqual(exits, []);
  } finally {
    await bridge.close();
  }
});

test("上游超窗标记：就地压缩后重做同一步（Go 侧不重发同一份超大输入）", async () => {
  const bridge = await startBridge((call, calls) => {
    if (call.url !== "/model") return { status: 404, body: { error: "unexpected path" } };
    if (call.body.purpose === "compaction") return { body: { text: "用户要读画布。", toolCalls: [] } };
    const conversationCalls = calls.filter((item) => item.url === "/model" && item.body.purpose === "conversation").length;
    return conversationCalls === 1
      ? { status: 422, body: { error: "Agent request exceeds the context window; compact the conversation before retrying" } }
      : { body: { text: "好的。", toolCalls: [] } };
  });
  try {
    const { events, exits, posted, options } = host();
    // 历史远未越线（估算没到触发线），但上游判定装不下：必须强制压缩再重试。
    await runBridgeLoop(
      request({ model: { ...MODEL, contextWindow: 4096 }, compaction: { enabled: true, reserveTokens: 2048, keepRecentTokens: 10 } }),
      { ...options, bridge },
    );

    const modelCalls = bridge.calls.filter((call) => call.url === "/model");
    assert.equal(modelCalls.length, 3, "超窗 → 压缩 → 重做同一步");
    assert.equal(modelCalls[1].body.purpose, "compaction");
    assert.equal(modelCalls[2].body.messages[0].role, "compactionSummary");
    assert.equal(posted.filter((event) => event.type === "compaction_start")[0].reason, "context_overflow");
    assert.equal(events.filter((event) => event.event === "settled").length, 1);
    assert.deepEqual(exits, []);
  } finally {
    await bridge.close();
  }
});
