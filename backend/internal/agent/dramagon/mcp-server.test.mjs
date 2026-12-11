// stdio MCP server 的协议层验收：node --test。
//
// 全部用例注入假 Go 通道（fakeBridge），不 spawn 任何进程、不依赖 Go 运行时，CI 无 Go
// 也能跑。关注点只有一个——MCP 只是传输皮：清单原样来自 Go，执行一律转给 Go，
// 审批类工具在 Node 层就被拒绝，根本不转发。
//
// 反例（Node 层护栏）：如果 handleMessage 不校验 requiresApproval 就把调用转给桥，
// 下面的「审批类工具不转发」会失败——bridge.calls 会出现一条 op=call，审批就被自动
// 放行了。所以该用例同时断言响应是错误、且桥的调用计数为 0。

import test from "node:test";
import assert from "node:assert/strict";
import { createMcpServer } from "./mcp-server.mjs";

// 假清单：形状照 Go 侧 CloudAgentMCPTool 的 JSON 字段。
function manifest() {
  return [
    {
      name: "canvas_get_state",
      description: "读取画布快照",
      inputSchema: { type: "object", properties: {}, required: [], additionalProperties: false },
      requiresApproval: false,
      readOnly: true,
    },
    {
      name: "canvas_apply_ops",
      description: "建空节点、编辑或连线",
      inputSchema: { type: "object", properties: { ops: { type: "array" } }, required: ["ops"] },
      requiresApproval: false,
      readOnly: false,
    },
    {
      name: "drama_adopt_canvas_media",
      description: "把画布媒体采用到短剧",
      inputSchema: { type: "object", properties: {} },
      requiresApproval: true,
      readOnly: false,
    },
    {
      name: "canvas_create_storyboard",
      description: "未显式给出 requiresApproval 的条目",
      inputSchema: { type: "object", properties: {} },
      readOnly: false,
    },
  ];
}

// 假通道：记录 list / call 请求；call 的结果可注入。
function fakeBridge({ tools = manifest(), callResult = { content: '{"nodes":[]}', isError: false } } = {}) {
  const bridge = {
    lists: [],
    calls: [],
    async request(payload) {
      if (payload.op === "list") {
        bridge.lists.push(payload);
        return { id: payload.id, ok: true, tools };
      }
      if (payload.op === "call") {
        bridge.calls.push(payload);
        if (callResult instanceof Error) return { id: payload.id, ok: false, error: callResult.message };
        return { id: payload.id, ok: true, result: callResult };
      }
      throw new Error(`unexpected op: ${payload.op}`);
    },
  };
  return bridge;
}

function request(id, method, params) {
  return { jsonrpc: "2.0", id, method, ...(params === undefined ? {} : { params }) };
}

async function send(server, message) {
  return server.handleLine(JSON.stringify(message));
}

test("initialize 返回 protocolVersion 与 capabilities.tools", async () => {
  const server = createMcpServer({ bridge: fakeBridge() });
  const response = await send(server, request(1, "initialize", { protocolVersion: "2025-06-18" }));
  assert.equal(response.jsonrpc, "2.0");
  assert.equal(response.id, 1);
  assert.equal(response.result.protocolVersion, "2025-06-18");
  assert.ok(response.result.capabilities.tools, "capabilities.tools 必须存在");
  assert.equal(typeof response.result.serverInfo.name, "string");
});

test("tools/list 原样透传 Go 清单（含 requiresApproval / readOnly）", async () => {
  const bridge = fakeBridge();
  const server = createMcpServer({ bridge });
  const response = await send(server, request(2, "tools/list"));
  assert.deepEqual(response.result.tools, manifest());
  assert.equal(bridge.lists.length, 1, "清单必须来自 Go 通道，不能在 Node 硬编码");
  assert.equal(bridge.calls.length, 0);
});

test("tools/call 正常路径把 Go 结果放进 content", async () => {
  const bridge = fakeBridge();
  const server = createMcpServer({ bridge });
  const response = await send(
    server,
    request(3, "tools/call", { name: "canvas_get_state", arguments: { offset: 0 } }),
  );
  assert.equal(response.error, undefined);
  assert.equal(response.result.isError, false);
  assert.equal(response.result.content[0].type, "text");
  assert.equal(response.result.content[0].text, '{"nodes":[]}');
  // 转发给 Go 桥的载荷：工具名与参数原样，id 由通道层（createProcessBridge）补。
  assert.equal(bridge.calls.length, 1);
  assert.equal(bridge.calls[0].op, "call");
  assert.equal(bridge.calls[0].tool, "canvas_get_state");
  assert.deepEqual(bridge.calls[0].arguments, { offset: 0 });
});

test("审批类工具在 Node 层拒绝且不转发给 Go 桥", async () => {
  const bridge = fakeBridge();
  const server = createMcpServer({ bridge });
  // 先 tools/list 建立清单缓存，再调用审批类工具。
  await send(server, request(4, "tools/list"));
  const response = await send(server, request(5, "tools/call", { name: "drama_adopt_canvas_media", arguments: {} }));
  assert.ok(response.error, `审批类工具必须被拒绝，实际: ${JSON.stringify(response)}`);
  assert.equal(bridge.calls.length, 0, "审批被自动放行：Node 层未拦截就转发了");

  // 没有先 tools/list 时也必须拒绝：护栏不能依赖客户端是否先列过清单。
  const cold = fakeBridge();
  const coldServer = createMcpServer({ bridge: cold });
  const coldResponse = await send(
    coldServer,
    request(6, "tools/call", { name: "drama_adopt_canvas_media", arguments: {} }),
  );
  assert.ok(coldResponse.error);
  assert.equal(cold.calls.length, 0);

  // 清单未显式给出 requiresApproval=false 时按需要审批处理（失败安全）。
  const implicit = await send(server, request(7, "tools/call", { name: "canvas_create_storyboard", arguments: {} }));
  assert.ok(implicit.error);
  assert.equal(bridge.calls.length, 0);
});

test("未知工具与未知 method 分别返回 -32602 与 -32601", async () => {
  const server = createMcpServer({ bridge: fakeBridge() });
  const unknownTool = await send(server, request(8, "tools/call", { name: "nope", arguments: {} }));
  assert.equal(unknownTool.error.code, -32602);

  const unknownMethod = await send(server, request(9, "resources/list"));
  assert.equal(unknownMethod.error.code, -32601);
  assert.match(unknownMethod.error.message, /Method not found/);
});

test("非法 JSON 返回 -32700", async () => {
  const server = createMcpServer({ bridge: fakeBridge() });
  const response = await server.handleLine("{not json");
  assert.equal(response.jsonrpc, "2.0");
  assert.equal(response.id, null);
  assert.equal(response.error.code, -32700);
});

test("Go 侧执行失败返回 isError 且带错误文本", async () => {
  const bridge = fakeBridge({ callResult: new Error("工具 canvas_get_state 不在 MCP 暴露白名单内") });
  const server = createMcpServer({ bridge });
  const response = await send(server, request(10, "tools/call", { name: "canvas_get_state", arguments: {} }));
  assert.equal(response.error, undefined);
  assert.equal(response.result.isError, true);
  assert.match(response.result.content[0].text, /不在 MCP 暴露白名单内/);
  assert.equal(bridge.calls.length, 1);
});

test("通知（无 id）不产生应答", async () => {
  const server = createMcpServer({ bridge: fakeBridge() });
  assert.equal(await send(server, { jsonrpc: "2.0", method: "notifications/initialized" }), null);
});
