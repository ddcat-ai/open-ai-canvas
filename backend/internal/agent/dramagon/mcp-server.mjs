// 影策工具面的 stdio MCP server：JSON-RPC 2.0 over stdin/stdout（按行分隔）。
//
// 纯传输皮：工具清单与执行都来自 Go 侧既有执行面（backend/internal/app 的
// CloudAgentMCPTools / ExecuteCloudAgentMCPTool，经 ServeCloudAgentMCPStdio 暴露成
// 行协议）。本文件不实现任何工具逻辑，也不硬编码任何工具名。
//
// Go 通道：环境变量 YINGCE_MCP_BRIDGE_CMD 指向 Go 桥进程，本文件用行分隔 JSON 与它
// 对话——{"op":"list"} 与 {"op":"call","tool":...,"arguments":...}，应答
// {"id":...,"ok":true|false,...}。选它而不是「清单文件 + 另找执行通道」：
//   1. Node 侧 requiresApproval 双保险必须读到与 Go 白名单同一份清单。静态文件会
//      与线上白名单漂移，漂移时 Node 可能把已变成审批类的工具当成可放行。
//   2. 桥进程是本 server 的子进程，不是新服务：它随本进程启动、随本进程退出被收干净，
//      也不需要给影策后端加新的 HTTP 路由。
// 用户与运行身份由 Go 侧构造会话时固定，本文件不携带、不接受自报身份。
//
// 协议面只实现 initialize / tools/list / tools/call；其余 method 一律 -32601。

import { spawn } from "node:child_process";
import { once } from "node:events";
import { createInterface } from "node:readline";
import { pathToFileURL } from "node:url";

const PROTOCOL_VERSIONS = ["2025-06-18", "2025-03-26", "2024-11-05"];
const SERVER_INFO = { name: "yingce-canvas-mcp", version: "1" };
const DEFAULT_TIMEOUT_MS = 30000;
const KILL_GRACE_MS = 2000;

// JSON-RPC 错误码：-32700/-32600/-32601/-32602 是标准码，-32000 是实现自定义的服务端错误。
const PARSE_ERROR = -32700;
const INVALID_REQUEST = -32600;
const METHOD_NOT_FOUND = -32601;
const INVALID_PARAMS = -32602;
const SERVER_ERROR = -32000;

class RpcError extends Error {
  constructor(code, message) {
    super(message);
    this.name = "RpcError";
    this.code = code;
  }
}

function errorResponse(id, code, message) {
  return { jsonrpc: "2.0", id: id ?? null, error: { code, message } };
}

function resultResponse(id, result) {
  return { jsonrpc: "2.0", id, result };
}

function initializeResult(params) {
  const requested = params && typeof params === "object" ? params.protocolVersion : undefined;
  return {
    protocolVersion: PROTOCOL_VERSIONS.includes(requested) ? requested : PROTOCOL_VERSIONS[0],
    capabilities: { tools: { listChanged: false } },
    serverInfo: SERVER_INFO,
  };
}

// 清单条目原样透传（requiresApproval / readOnly 等标注不改名、不重算）。
function normalizeManifest(response) {
  if (!response || response.ok !== true || !Array.isArray(response.tools)) {
    throw new RpcError(SERVER_ERROR, "Go 侧未返回可用的工具清单");
  }
  for (const entry of response.tools) {
    if (!entry || typeof entry !== "object" || typeof entry.name !== "string" || entry.name === "") {
      throw new RpcError(SERVER_ERROR, "Go 侧工具清单包含无效条目");
    }
  }
  return response.tools;
}

function textOf(result) {
  if (typeof result === "string") return result;
  try {
    return JSON.stringify(result ?? null);
  } catch {
    return String(result);
  }
}

// Go 侧 executeCloudAgentRuntimeTool 的结果形状见 cloudAgentPiToolResult：
// {content, isError} 本来就是给文本消费方的规范投影，直接映射成 MCP content。
// pause 表示运行在等影策侧的人工动作（审批 / 浏览器回执 / 媒体批次），MCP 推不动，
// 只能如实报成错误，不能当成成功的工具结果。
function projectResult(result) {
  if (result && typeof result === "object" && result.pause === true) {
    const waiting = typeof result.content === "string" && result.content !== "" ? result.content : "运行正在等待影策侧处理";
    return {
      content: [{ type: "text", text: `${waiting}（MCP 无法推进审批或页面回执，请在影策内继续）` }],
      isError: true,
    };
  }
  if (result && typeof result === "object" && typeof result.content === "string") {
    return { content: [{ type: "text", text: result.content }], isError: result.isError === true };
  }
  return {
    content: [{ type: "text", text: textOf(result) }],
    isError: Boolean(result) && typeof result === "object" && result.isError === true,
  };
}

// createMcpServer 只依赖 bridge.request(payload)；测试注入假通道，不起真实 Go 进程。
export function createMcpServer({ bridge }) {
  let manifest = null;

  async function tools({ refresh }) {
    if (!refresh && manifest) return manifest;
    manifest = normalizeManifest(await bridge.request({ op: "list" }));
    return manifest;
  }

  async function callTool(params) {
    const name = params && typeof params === "object" ? params.name : undefined;
    if (typeof name !== "string" || name === "") {
      throw new RpcError(INVALID_PARAMS, "tools/call 缺少工具名");
    }
    const known = await tools({ refresh: false });
    const entry = known.find((tool) => tool.name === name);
    if (!entry) {
      throw new RpcError(INVALID_PARAMS, `未知工具: ${name}`);
    }
    // 双保险：清单未显式给出 requiresApproval=false 一律按需要审批处理（失败安全）。
    // 真正的权限、审批、计费、画布写入仍由 Go 侧执行面判定，这里只是不转发。
    if (entry.requiresApproval !== false) {
      throw new RpcError(SERVER_ERROR, `工具 ${name} 需要审批，MCP 层不自动放行；请在影策内完成审批`);
    }
    const args = params.arguments === undefined || params.arguments === null ? {} : params.arguments;
    if (typeof args !== "object" || Array.isArray(args)) {
      throw new RpcError(INVALID_PARAMS, "tools/call 参数必须是对象");
    }
    const response = await bridge.request({ op: "call", tool: name, arguments: args });
    if (!response || response.ok !== true) {
      const text =
        response && typeof response.error === "string" && response.error !== ""
          ? response.error
          : "Go 侧执行失败";
      return { content: [{ type: "text", text }], isError: true };
    }
    return projectResult(response.result);
  }

  async function handleMessage(message) {
    if (message === null || typeof message !== "object" || Array.isArray(message)) {
      return errorResponse(null, INVALID_REQUEST, "Invalid Request");
    }
    const hasId = Object.hasOwn(message, "id") && message.id !== undefined;
    const method = message.method;
    if (typeof method !== "string" || method === "") {
      return hasId ? errorResponse(message.id, INVALID_REQUEST, "Invalid Request") : null;
    }
    // 通知（无 id）按 JSON-RPC 规定不产生应答。
    if (!hasId) return null;
    try {
      switch (method) {
        case "initialize":
          return resultResponse(message.id, initializeResult(message.params));
        case "tools/list":
          return resultResponse(message.id, { tools: await tools({ refresh: true }) });
        case "tools/call":
          return resultResponse(message.id, await callTool(message.params));
        default:
          return errorResponse(message.id, METHOD_NOT_FOUND, `Method not found: ${method}`);
      }
    } catch (error) {
      if (error instanceof RpcError) return errorResponse(message.id, error.code, error.message);
      const detail = error instanceof Error ? error.message : String(error);
      return errorResponse(message.id, SERVER_ERROR, detail === "" ? "MCP 内部错误" : detail);
    }
  }

  async function handleLine(line) {
    let message;
    try {
      message = JSON.parse(line);
    } catch {
      return errorResponse(null, PARSE_ERROR, "Parse error");
    }
    return handleMessage(message);
  }

  return { handleMessage, handleLine };
}

// 行协议桥：长驻一个 Go 子进程，按 FIFO 配对应答（Go 侧逐行顺序应答）。
// 任何退出路径都要把子进程收干净：dispose 先 SIGTERM，宽限后 SIGKILL，并等 close。
export function createProcessBridge({ command, args = [], env = process.env, timeoutMs = DEFAULT_TIMEOUT_MS }) {
  const child = spawn(command, args, { stdio: ["pipe", "pipe", "inherit"], env });
  const lines = createInterface({ input: child.stdout, crlfDelay: Infinity });
  const pending = [];
  let nextId = 1;
  let exited = false;
  let disposed = null;

  function settle(entry, error, value) {
    clearTimeout(entry.timer);
    if (error) entry.reject(error);
    else entry.resolve(value);
  }

  function failAll(error) {
    while (pending.length > 0) settle(pending.shift(), error);
  }

  lines.on("line", (line) => {
    if (line.trim() === "") return;
    let message;
    try {
      message = JSON.parse(line);
    } catch {
      // 桥进程不要往 stdout 写日志；非 JSON 行忽略，交给超时兜底。
      return;
    }
    const entry = pending.shift();
    if (!entry) return;
    if (message && Object.hasOwn(message, "id") && message.id !== entry.id) {
      settle(entry, new Error("MCP 桥应答错位"));
      return;
    }
    settle(entry, null, message);
  });

  child.on("error", (error) => {
    exited = true;
    failAll(error);
  });

  child.on("close", (code) => {
    exited = true;
    failAll(new Error(`MCP 桥进程已退出（code ${code}）`));
  });

  function request(payload) {
    if (exited) return Promise.reject(new Error("MCP 桥进程不可用"));
    const id = nextId++;
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        const index = pending.findIndex((entry) => entry.id === id);
        if (index >= 0) pending.splice(index, 1);
        reject(new Error(`MCP 桥请求超时（${timeoutMs}ms）`));
      }, timeoutMs);
      timer.unref?.();
      pending.push({ id, resolve, reject, timer });
      child.stdin.write(`${JSON.stringify({ id, ...payload })}\n`);
    });
  }

  function dispose() {
    if (disposed) return disposed;
    disposed = (async () => {
      failAll(new Error("MCP 桥已关闭"));
      lines.close();
      if (child.exitCode !== null || child.signalCode !== null) return;
      const closed = once(child, "close");
      child.kill("SIGTERM");
      const timer = setTimeout(() => child.kill("SIGKILL"), KILL_GRACE_MS);
      timer.unref?.();
      await closed;
      clearTimeout(timer);
    })();
    return disposed;
  }

  return { request, dispose };
}

export async function serve({ input, output, bridge }) {
  const server = createMcpServer({ bridge });
  const lines = createInterface({ input, crlfDelay: Infinity });
  for await (const line of lines) {
    if (line.trim() === "") continue;
    const response = await server.handleLine(line);
    if (response) output.write(`${JSON.stringify(response)}\n`);
  }
}

function bridgeArgs(raw) {
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw);
    if (Array.isArray(parsed)) return parsed.map(String);
  } catch {
    // 不是 JSON 数组时按空白切分。
  }
  return raw.split(/\s+/).filter((part) => part !== "");
}

async function main() {
  const command = process.env.YINGCE_MCP_BRIDGE_CMD;
  if (!command) {
    process.stderr.write("缺少 YINGCE_MCP_BRIDGE_CMD：MCP server 需要 Go 侧执行桥\n");
    process.exitCode = 1;
    return;
  }
  const timeout = Number.parseInt(process.env.YINGCE_MCP_TIMEOUT_MS ?? "", 10);
  const bridge = createProcessBridge({
    command,
    args: bridgeArgs(process.env.YINGCE_MCP_BRIDGE_ARGS),
    timeoutMs: Number.isFinite(timeout) && timeout > 0 ? timeout : DEFAULT_TIMEOUT_MS,
  });
  // exit 回调必须同步生效：dispose 在第一个 await 之前就已经发出 SIGTERM。
  process.on("exit", () => {
    void bridge.dispose();
  });
  try {
    await serve({ input: process.stdin, output: process.stdout, bridge });
  } finally {
    await bridge.dispose();
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main().catch((error) => {
    process.stderr.write(`${error instanceof Error ? error.message : String(error)}\n`);
    process.exitCode = 1;
  });
}
