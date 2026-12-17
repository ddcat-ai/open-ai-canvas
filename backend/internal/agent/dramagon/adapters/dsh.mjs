// DSH adapter：拉起 `dsh --profile <profile> --json <task>`，把 NDJSON 运行事件
// 翻译成 contract 事件（{event, message?, payload?}）。
//
// 事件形态来源（票 01-18 对真实 dsh 0.2.2-rc.5 实测，采样见
// backend/internal/agent/dramagon/adapters/dsh.test.mjs 的真实采样用例）：
//   session       {type, sessionId, cwd}
//   status        {type, phase: turn_start|step_start|step_end|turn_end, turn, step?, usage?, reason?}
//   thinking/text {type, text}
//   tool_call     {type, callId, tool, input}
//   tool_result   {type, callId, status: completed|error, result, error?}
//   final         {type, sessionId, reason, text}（reason 为 turn/end 的 reason 或 null）
//   error         {type, message}（headless 的 fail() 与 --json 用法错误）
//   bridge_error / approval_wait：DSH 的 --json 投影不产生这两类（实测零命中），
//     保留在表里供 adapter 自身与后续 DSH 版本使用，不得因为「没观察到」删掉。
// 升级 dsh 后先跑一次真实采样，再改下面的表。
//
// 翻译层隔离：DSH 特有字段一律留在 payload 里，contract 顶层只有 event / message / payload。

import { spawn, spawnSync } from "node:child_process";
import { createInterface } from "node:readline";

import { CONTRACT_VERSION } from "./registry.mjs";

const DEFAULT_PROFILE = "yingce";

// 本 adapter 依赖的最低 dsh 版本：0.2.2-rc.5 之前的 headless 应用不认 `--json`
// （0.1.5-rc.1 实测 `error: unknown option '--json'`），旧版必须响亮失败而不是空转。
export const MIN_DSH_VERSION = "0.2.2-rc.5";

// parseDshVersion 从 `dsh --version` 的输出里取语义版本；取不到返回 null。
export function parseDshVersion(text) {
  const matched = /(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?/.exec(text ?? "");
  if (!matched) return null;
  return {
    major: Number(matched[1]),
    minor: Number(matched[2]),
    patch: Number(matched[3]),
    prerelease: matched[4] === undefined ? [] : matched[4].split("."),
  };
}

// compareDshVersions 按 semver 比较（含预发布：0.2.2-rc.5 < 0.2.2 < 0.2.3-alpha.1）。
export function compareDshVersions(left, right) {
  for (const key of ["major", "minor", "patch"]) {
    if (left[key] !== right[key]) return left[key] < right[key] ? -1 : 1;
  }
  if (left.prerelease.length === 0 && right.prerelease.length === 0) return 0;
  // 正式版高于同版本号的任何预发布。
  if (left.prerelease.length === 0) return 1;
  if (right.prerelease.length === 0) return -1;
  const length = Math.max(left.prerelease.length, right.prerelease.length);
  for (let index = 0; index < length; index += 1) {
    const a = left.prerelease[index];
    const b = right.prerelease[index];
    if (a === undefined) return -1;
    if (b === undefined) return 1;
    const numericA = /^\d+$/.test(a);
    const numericB = /^\d+$/.test(b);
    if (numericA && numericB) {
      const valueA = Number(a);
      const valueB = Number(b);
      if (valueA !== valueB) return valueA < valueB ? -1 : 1;
      continue;
    }
    // 数字标识符优先级低于字母标识符（semver 规则）。
    if (numericA !== numericB) return numericA ? -1 : 1;
    if (a !== b) return a < b ? -1 : 1;
  }
  return 0;
}

// probeDshVersion 跑一次 `dsh --version` 判定版本是否满足要求。
//   missing  dsh 根本不在 PATH 上：不在这里报错，交给真实 spawn 产出统一的
//            `dsh spawn failed`，避免把「没装」和「版本不对」混成两种错误面。
//   ok       版本满足要求。
//   其余     dsh 在但版本过低 / 输出无法解析：一律响亮失败（旧版会静默空转）。
export function probeDshVersion(command = "dsh") {
  let result;
  try {
    result = spawnSync(command, ["--version"], { encoding: "utf8", timeout: 20_000 });
  } catch (error) {
    return { ok: false, missing: true, reason: `dsh --version 无法执行: ${error instanceof Error ? error.message : String(error)}` };
  }
  if (result.error) {
    const missing = result.error.code === "ENOENT";
    return { ok: false, missing, reason: `dsh --version 无法执行: ${result.error.message}` };
  }
  const raw = `${result.stdout ?? ""}`.trim();
  const version = parseDshVersion(raw);
  if (version === null) {
    return { ok: false, reason: `dsh --version 没有给出可解析的版本号: ${JSON.stringify(raw.slice(0, 120))}` };
  }
  const found = `${version.major}.${version.minor}.${version.patch}${version.prerelease.length === 0 ? "" : `-${version.prerelease.join(".")}`}`;
  if (compareDshVersions(version, parseDshVersion(MIN_DSH_VERSION)) < 0) {
    return { ok: false, version: found, reason: `dsh ${found} 低于本 adapter 要求的 ${MIN_DSH_VERSION}（旧版 headless 不认 --json）` };
  }
  return { ok: true, version: found };
}

// 声明式翻译表：DSH 原生事件名（NDJSON 的 type 字段）→ contract EventKind。
//   kind         固定映射的契约事件种类；null 表示契约没有对应 kind，不投影。
//   kindBy       DSH 把语义压在字段里时按字段取值选 kind；map 里没有的值不投影，
//                fallback 给出兜底种类（省略即不投影）。
//   messageFrom  取作 contract 顶层 message 的字段路径（点号分隔）；null 表示不带 message。
export const TRANSLATORS = {
  // 开场事件：会话身份 + 工作目录。
  session: { kind: "session_snapshot", messageFrom: null },
  // DSH 把一轮的生命周期压进一个 status 事件，用 phase 区分；契约只有 message 边界，
  // step 级（step_start / step_end）没有对应 kind，不投影。
  status: {
    kindBy: {
      field: "phase",
      map: { turn_start: "message_start", turn_end: "message_end" },
    },
    messageFrom: null,
  },
  // 已提交的推理块与文本块（DSH 只在 assistant/message 落盘后投影，不是实时 delta）。
  thinking: { kind: "message_delta", messageFrom: null },
  text: { kind: "message_delta", messageFrom: null },
  // 契约没有工具调用/工具结果 kind；工具执行失败用治理层 error 承载，成功结果不投影
  // （内容已经在 text 里）。
  tool_call: { kind: null, messageFrom: null },
  tool_result: {
    kindBy: { field: "status", map: { error: "error" } },
    messageFrom: null,
  },
  // 终局：reason.kind === "error" 时 DSH 仍发 final 但退出码为 1，必须投影成失败，
  // 否则宿主会把失败的一轮当成功收尾。
  final: {
    kindBy: {
      field: "reason.kind",
      map: { error: "runtime_error" },
      fallback: "settled",
    },
    messageFrom: "reason.error.message",
  },
  // 直接驱动失败与用法错误（DSH 写完该事件后退出码为 1）。
  error: { kind: "runtime_error", messageFrom: "message" },
  // 协议层同名事件透传：DSH 的 --json 投影不定义审批等待与桥错误，
  // 这两条供 adapter 自身或后续 DSH 版本使用，字段照旧留在 payload。
  bridge_error: { kind: "bridge_error", messageFrom: "message" },
  approval_wait: { kind: "approval_wait", messageFrom: null },
};

// 路径中途遇到非对象（形状不符）与字段缺省要分开：缺省走兜底，形状不符不投影——
// 不认识的形状不能当成成功收尾。
const MALFORMED = Symbol("malformed");

function readPath(source, path) {
  if (typeof path !== "string" || path === "") return undefined;
  let value = source;
  for (const key of path.split(".")) {
    if (value === null || value === undefined) return undefined;
    if (typeof value !== "object") return MALFORMED;
    value = value[key];
  }
  return value;
}

function kindOf(translator, raw) {
  if (translator.kindBy === undefined) return translator.kind ?? null;
  const value = readPath(raw, translator.kindBy.field);
  if (value === MALFORMED) return null;
  const mapped = typeof value === "string" ? translator.kindBy.map[value] : undefined;
  return mapped ?? translator.kindBy.fallback ?? null;
}

// project 把一条 DSH 原生事件投影成契约事件；无法识别或契约无对应 kind 时返回 null，
// 由宿主兜底，不抛错。
export function projectDshEvent(raw) {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
  const translator = TRANSLATORS[raw.type];
  if (translator === undefined) return null;
  const kind = kindOf(translator, raw);
  if (kind === null) return null;
  const event = { event: kind, payload: raw };
  const message = readPath(raw, translator.messageFrom);
  if (typeof message === "string" && message !== "") event.message = message;
  return event;
}

function messageOf(error) {
  return error instanceof Error ? error.message : String(error);
}

// ── 宿主事件入口的投影面（D-30）────────────────────────────────────────────────
// adapter 形态的契约事件经**宿主事件入口**（桥回调面那条 HTTP 通路）投递到 Go 侧，
// 不扩 ReadOutput 的 stdout 语义：事件 handler 在 app 层，runtime 层不能反向依赖它；
// 工具闸与审批闸也都在入口那条路上。
//
// 宿主入口只认这些平铺形状（照 Go 侧 cloud_agent_pi_bridge.go 的 handler）：
//   message_start  {role, messageId}
//   message_delta  {delta, messageId}
//   message_end    {role, messageId, message: {role, content: [{type, text}]}}
//   error / approval_wait
// 形状差异在 Node 侧消化，Go 侧 handler 不改。

// dshMessageId 是 adapter 形态的助手消息身份：由 adapter 自己生成（D-30），Go 侧不生成、
// 不猜测、不合并。形状与桥环一致——一个 messageId 对应一条助手消息（前端气泡按它定稿），
// 同一轮的多条 assistant 消息归到同一个 id。
export function dshMessageId(runId, turn) {
  const id = String(runId ?? "").trim();
  const index = Number.isInteger(turn) && turn > 0 ? turn : 0;
  return `dsh-${id}-${index}`;
}

// dshEntryEvents 把 adapter 投影出的契约事件翻译成宿主事件入口要的平铺事件。
//
// 投影出来的载荷仍是 DSH 原生事件（契约顶层只有 event / message / payload），所以正文按
// 原生字段取：text 事件才是模型正文，thinking 是推理（桥环形态也不把它当模型正文发）。
//
// 只产出宿主入口认的事件：协议层语义（settled / runtime_error / bridge_error）仍只写 stdout，
// 那是 ReadOutput 的控制语义，不是事件流。
export function dshEntryEvents(projected, options = {}) {
  const runId = String(options.runId ?? "");
  const entries = [];
  let messageId = "";
  let texts = [];
  for (const event of Array.isArray(projected) ? projected : []) {
    if (!event || typeof event !== "object") continue;
    const payload = event.payload && typeof event.payload === "object" ? event.payload : {};
    if (event.event === "message_start") {
      const turn = Number.isInteger(payload.turn) ? payload.turn : 0;
      messageId = dshMessageId(runId, turn);
      texts = [];
      entries.push({ type: "message_start", fields: { role: "assistant", messageId } });
      continue;
    }
    if (event.event === "message_delta") {
      // 推理不是模型正文：桥环形态也不发它（它只进助手消息的 thinking 分片）。
      if (payload.type !== "text" || messageId === "") continue;
      const delta = typeof payload.text === "string" ? payload.text : "";
      if (delta === "") continue;
      texts.push(delta);
      entries.push({ type: "message_delta", fields: { delta, messageId } });
      continue;
    }
    if (event.event === "message_end") {
      if (messageId === "") continue;
      entries.push({
        type: "message_end",
        fields: {
          role: "assistant",
          messageId,
          message: { role: "assistant", content: [{ type: "text", text: texts.join("") }] },
        },
      });
      texts = [];
      continue;
    }
    if (event.event === "error") {
      const detail = readPath(payload, "error.message");
      const fallback = typeof payload.result === "string" ? payload.result : "";
      entries.push({ type: "error", fields: { error: typeof detail === "string" && detail !== "" ? detail : fallback } });
      continue;
    }
    if (event.event === "approval_wait") {
      const fields = {};
      for (const key of ["reason", "approvalId", "toolName", "callId"]) {
        if (typeof payload[key] === "string" && payload[key] !== "") fields[key] = payload[key];
      }
      entries.push({ type: "approval_wait", fields });
    }
  }
  return entries;
}

// ── 影策 MCP 声明通道 ────────────────────────────────────────────────────────
// DSH 的模型自己声明工具调用（NDJSON 的 tool_call 事件），而 Go 侧 MCP 执行闸要求
// 「必须指向已声明的待执行调用」。adapter 正是观察到这些事件的一侧，所以由它把
// mcp__<server>__<rawName> 的调用登记给 Go；MCP 客户端自己声明不了——它拉起的桥实例
// 不开声明通道（见 backend/cmd/mcp-stdio 与 cloud_agent_tools_mcp.go）。
//
// 顺序：声明与 MCP 调用是两条独立通道，谁先到没有保证。Go 侧 call 会**有界等待**声明
// 落库，等不到仍按既有闸拒绝；这里只负责「看到模型声明就立刻登记」，不阻塞事件流。

const DEFAULT_MCP_SERVER = "yingce";

// ── DSH 运行期事实（与影策 profile 的注入契约逐字对齐）────────────────────────
// deploy/dsh/profile-yingce/cordis.patch.yml:17-28 声明 Go 每次 run 必须注入这八项：
// profile 只声明拓扑，值全部来自 run 时注入（profile 里没有渠道 ID / origin / SKU）。
// 缺任一项时响亮失败并说明缺哪一项，不静默用默认值——缺了就是治理面断链
// （模型流量不走系统渠道代理、工具不走 MCP 通道）。
export const RUNTIME_FACT_ENV = [
  "YINGCE_BACKEND_ORIGIN",
  "YINGCE_SYSTEM_CHANNEL_ID",
  "YINGCE_SYSTEM_MODEL_ID",
  "YINGCE_API_KEY",
  "YINGCE_MCP_BRIDGE_CMD",
  "YINGCE_MCP_BRIDGE_ARGS",
  "YINGCE_MCP_USER_ID",
  "YINGCE_MCP_RUN_ID",
];

// DSH 子进程环境的基础白名单：只有执行 CLI 需要的非敏感变量。宿主环境整体不进
// 子进程——凭据形状的变量里只保留 YINGCE_API_KEY，它就是本次 run 的模型流量凭据。
// CANVAS_BACKEND_DATA_DIR / CANVAS_AUTO_MIGRATE 是 MCP 执行桥（Go 进程）要的：它必须
// 打开与后端同一个数据目录，否则工具闸会落到空库上。
// YINGCE_MCP_SERVER_PATH 是影策 MCP server 的绝对路径：profile 的缺省值是仓库相对
// 路径，DSH 子进程的工作目录不是仓库根，解析不到那个文件。
const BASE_ENV_NAMES = ["PATH", "HOME", "TMPDIR", "NODE_ENV", "LANG", "DSH_HOME", "CANVAS_BACKEND_DATA_DIR", "CANVAS_AUTO_MIGRATE", "YINGCE_MCP_SERVER_PATH"];

// missingRuntimeFacts 列出本次 run 缺哪几项运行期事实。
// YINGCE_MCP_BRIDGE_ARGS 允许为空（没有额外参数就是没有参数），其余必须非空。
export function missingRuntimeFacts(env) {
  const missing = [];
  for (const name of RUNTIME_FACT_ENV) {
    const value = env?.[name];
    if (value === undefined || value === null) {
      missing.push(name);
      continue;
    }
    if (name === "YINGCE_MCP_BRIDGE_ARGS") continue;
    if (String(value).trim() === "") missing.push(name);
  }
  return missing;
}

// dshChildEnv 组装 DSH 子进程环境：基础白名单 + 本次 run 的运行期事实。
// 不透传宿主的其余变量：子进程只拿到它需要的东西。
export function dshChildEnv(env) {
  const child = {};
  for (const name of BASE_ENV_NAMES) {
    const value = env?.[name];
    if (value !== undefined && value !== null) child[name] = String(value);
  }
  for (const name of RUNTIME_FACT_ENV) {
    const value = env?.[name];
    if (value !== undefined && value !== null) child[name] = String(value);
  }
  return child;
}

// mcpToolNameOf 把 DSH 侧的 MCP 工具名（mcp__<server>__<rawName>）还原成影策工具名；
// 不是该 server 的工具返回 null（DSH 自带的 read 等原生工具不归影策治理）。
export function mcpToolNameOf(tool, serverName = DEFAULT_MCP_SERVER) {
  if (typeof tool !== "string") return null;
  const prefix = `mcp__${serverName}__`;
  if (!tool.startsWith(prefix)) return null;
  const raw = tool.slice(prefix.length);
  return raw === "" ? null : raw;
}

// mcpDeclarationOf 把一条 DSH tool_call 事件转成 Go 声明载荷；不是影策 MCP 调用返回 null。
// 载荷里只有「模型声明了哪一次调用」，没有任何身份字段——身份由桥进程入口固定。
export function mcpDeclarationOf(raw, serverName = DEFAULT_MCP_SERVER) {
  if (!raw || typeof raw !== "object" || Array.isArray(raw) || raw.type !== "tool_call") return null;
  const tool = mcpToolNameOf(raw.tool, serverName);
  if (tool === null) return null;
  const callId = typeof raw.callId === "string" ? raw.callId : "";
  if (callId === "") return null;
  const input = raw.input === undefined || raw.input === null ? {} : raw.input;
  if (typeof input !== "object" || Array.isArray(input)) return null;
  return { op: "declare", callId, tool, arguments: input };
}

// createDeclarationChannel 起一个声明侧桥进程（Go 侧 --declare 实例），按行写声明并按
// FIFO 配对应答。任何退出路径都要把子进程收干净：dispose 先 SIGTERM，宽限后 SIGKILL。
export function createDeclarationChannel({
  command,
  args = [],
  env = process.env,
  spawn: spawnFn = spawn,
  timeoutMs = 20000,
}) {
  const child = spawnFn(command, args, { stdio: ["pipe", "pipe", "inherit"], env });
  const lines = createInterface({ input: child.stdout, crlfDelay: Infinity });
  const pending = [];
  let nextId = 1;
  let failure = null;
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
      settle(entry, new Error("声明桥应答错位"));
      return;
    }
    settle(entry, null, message);
  });

  child.on("error", (error) => {
    failure = error;
    failAll(error);
  });
  child.on("close", (code) => {
    failure = new Error(`声明桥进程已退出（code ${code}）`);
    failAll(failure);
  });

  function declare(payload) {
    if (failure) return Promise.reject(failure);
    const id = nextId++;
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        const index = pending.findIndex((entry) => entry.id === id);
        if (index >= 0) pending.splice(index, 1);
        reject(new Error(`声明桥请求超时（${timeoutMs}ms）`));
      }, timeoutMs);
      timer.unref?.();
      pending.push({ id, resolve, reject, timer });
      child.stdin.write(`${JSON.stringify({ id, ...payload })}\n`);
    });
  }

  function dispose() {
    if (disposed) return disposed;
    disposed = (async () => {
      failAll(new Error("声明桥已关闭"));
      lines.close();
      if (child.exitCode !== null || child.signalCode !== null) return;
      const closed = new Promise((resolve) => child.once("close", resolve));
      child.kill("SIGTERM");
      const timer = setTimeout(() => child.kill("SIGKILL"), 2000);
      timer.unref?.();
      await closed;
      clearTimeout(timer);
    })();
    return disposed;
  }

  return { declare, dispose };
}

// bridgeArgList 解析桥进程参数：JSON 数组优先，否则按空白切分。
function bridgeArgList(raw) {
  const text = typeof raw === "string" ? raw.trim() : "";
  if (text === "") return [];
  try {
    const parsed = JSON.parse(text);
    if (Array.isArray(parsed)) return parsed.map(String);
  } catch {
    // 不是 JSON 数组时按空白切分。
  }
  return text.split(/\s+/).filter((part) => part !== "");
}

// createDshAdapter 返回一个 dsh adapter；spawn / env 可注入，测试用假 spawn，不真跑 dsh。
//
// run 的子进程形状：{ stdout, stderr, on("error"|"close") }，即 node:child_process.spawn
// 在 stdio: ["ignore", "pipe", "pipe"] 下的返回值。stdin 必须 ignore：宿主的 stdin 是
// JSONL 协议通道，不能让 dsh 读走。
export function createDshAdapter(options = {}) {
  const spawnFn = options.spawn ?? spawn;
  const env = options.env ?? process.env;
  // 版本探测只在真拉起 dsh 时做：注入 spawn 的调用方本来就不跑 dsh（单元测试、
  // 最小回路注入用例），给它们加探测会把「没装 dsh」变成新的失败面。
  const versionProbe = options.versionProbe ?? (options.spawn === undefined ? probeDshVersion : null);
  // 成功路径上的 stderr 诊断出口：契约没有诊断事件种类，写到 runtime 自己的 stderr。
  const diagnostics = options.diagnostics ?? process.stderr;
  // 声明通道：显式注入优先；否则按环境变量起一个声明侧桥进程（未配置 = 不声明，
  // DSH 回到只有原生工具的形态）。MCP server 名与 profile 的 serverName 一致。
  const serverName = (env.YINGCE_MCP_SERVER_NAME ?? "").trim() || DEFAULT_MCP_SERVER;
  const declareCommand = (env.YINGCE_MCP_DECLARE_CMD ?? "").trim();
  // 声明通道按 run 创建：每次 run 起一个声明侧桥进程，run 收尾即收干净；未配置
  // YINGCE_MCP_DECLARE_CMD 时不声明（DSH 回到只有原生工具的形态）。显式注入的通道
  // 归调用方所有，adapter 不替它 dispose。
  const ownsDeclarationChannel = options.declarationChannel === undefined;
  const openDeclarationChannel = () =>
    options.declarationChannel ??
    (declareCommand === ""
      ? null
      : createDeclarationChannel({
          command: declareCommand,
          args: bridgeArgList(env.YINGCE_MCP_DECLARE_ARGS),
          env,
          spawn: spawnFn,
        }));

  const adapter = {
    name: "dsh",
    contractVersion: CONTRACT_VERSION,
    // tools 由后续票的 MCP server 提供，本轮不声明。
    capabilities: ["events", "run"],

    project(raw) {
      return projectDshEvent(raw);
    },

    // run 拉起 dsh 并把 NDJSON 逐行翻译后回灌；返回值是 Promise，宿主等它收尾。
    async run(request, emit) {
      const task = typeof request?.prompt === "string" ? request.prompt.trim() : "";
      if (task === "") {
        emit({ event: "runtime_error", message: "dsh adapter requires a non-empty request.prompt" });
        return;
      }
      const profile = (env.YINGCE_DSH_PROFILE ?? "").trim() || DEFAULT_PROFILE;
      const args = ["--profile", profile, "--json", task];

      // 运行期事实齐备才拉起：缺哪一项就说哪一项，不静默用默认值顶。
      const missing = missingRuntimeFacts(env);
      if (missing.length > 0) {
        emit({
          event: "runtime_error",
          message: `DSH 运行期事实缺失：${missing.join("、")}（本次 run 必须注入这些环境变量）`,
        });
        return;
      }

      // 版本不够 / 探测不出版本时响亮失败，绝不静默空转（旧版 headless 不认 --json，
      // 会以退出码 0 + 零事件结束）。dsh 不在 PATH 上时放行给下面的真实 spawn，
      // 由它产出统一的 `dsh spawn failed`。
      if (versionProbe) {
        const probed = await versionProbe("dsh");
        if (!probed || probed.ok !== true) {
          if (!probed || probed.missing !== true) {
            emit({
              event: "runtime_error",
              message: `dsh 版本不满足要求: ${probed?.reason ?? "版本探测没有返回结果"}`,
            });
            return;
          }
        }
      }

      let child;
      const channel = openDeclarationChannel();
      const closeChannel = async () => {
        if (!channel || !ownsDeclarationChannel) return;
        try {
          await channel.dispose();
        } catch {
          // 收尾失败不影响本轮判定：声明桥进程已随本轮结束被放弃。
        }
      };
      try {
        child = spawnFn("dsh", args, { stdio: ["ignore", "pipe", "pipe"], env: dshChildEnv(env) });
      } catch (error) {
        await closeChannel();
        emit({ event: "runtime_error", message: `dsh spawn failed: ${messageOf(error)}` });
        return;
      }

      let spawnError;
      let exitCode = null;
      const closed = new Promise((resolve) => {
        child.on("error", (error) => {
          spawnError = error;
          resolve();
        });
        child.on("close", (code) => {
          exitCode = code;
          resolve();
        });
      });

      let stderrText = "";
      child.stderr.setEncoding("utf8");
      child.stderr.on("data", (chunk) => {
        stderrText += chunk;
      });

      let settled = false;
      let failed = false;
      // 真实 dsh 一定先发 session 事件；零投影事件说明进程空转（launcher 静默退出、
      // 版本不匹配等），不能被下面的 settled 兜底掩盖成成功。
      let projectedAny = false;
      const emitEvent = (event) => {
        if (event.event === "settled") settled = true;
        if (event.event === "runtime_error" || event.event === "bridge_error") failed = true;
        emit(event);
      };

      const lines = createInterface({ input: child.stdout, crlfDelay: Infinity });
      for await (const line of lines) {
        if (line.trim() === "") continue;
        let raw;
        try {
          raw = JSON.parse(line);
        } catch {
          // 非 JSON 行等价于未知事件：不投影、不抛错。
          continue;
        }
        const projected = adapter.project(raw);
        if (projected) {
          projectedAny = true;
          emitEvent(projected);
        }
        // 模型声明了影策 MCP 工具调用：立刻登记给 Go（不阻塞事件流，Go 侧 call 会等
        // 声明落库）。声明失败只写诊断——执行仍由 Go 侧既有闸判定，不会因为声明
        // 失败而放行。
        const declaration = channel ? mcpDeclarationOf(raw, serverName) : null;
        if (declaration) {
          channel.declare(declaration).catch((error) => {
            diagnostics.write(`影策 MCP 声明失败: ${messageOf(error)}\n`);
          });
        }
      }

      await closed;
      await closeChannel();

      if (spawnError) {
        emitEvent({ event: "runtime_error", message: `dsh spawn failed: ${messageOf(spawnError)}` });
        return;
      }
      // 真实 dsh 0.2.2-rc.5 在成功路径上也会写 stderr（实测：MCP 客户端启动失败会
      // 重试并逐次写一行诊断，退出码仍是 0、final 的 reason.kind 仍是 completed）。
      // 因此 stderr 非空本身不等于失败：只有「已发错误事件 / 退出码非 0 / 零投影事件」
      // 才判失败，否则成功的一轮会被判成 runtime_error。
      const stderr = stderrText.trim();
      const unsuccessful = failed || exitCode !== 0 || !projectedAny;
      if (unsuccessful) {
        if (stderr !== "") emitEvent({ event: "runtime_error", message: stderr });
        // 静默崩溃（无错误事件、无 stderr）不能被 settled 兜底掩盖成成功。
        if (!failed && exitCode !== 0) {
          emitEvent({
            event: "runtime_error",
            message: exitCode === null ? "dsh exited without an exit status" : `dsh exited with code ${exitCode}`,
          });
        }
        // 零投影事件 + 无错误 + 退出码 0 = 进程空转（launcher 静默退出 / 版本不匹配）。
        // 真实 dsh 必先发 session；此时不能补 settled，否则 Go 侧会把空跑判成成功。
        if (!failed && !projectedAny) {
          emitEvent({
            event: "runtime_error",
            message: "dsh produced no runtime events; the process likely did not start (check dsh version and Node runtime)",
          });
        }
        // 已发过错误事件时不补 settled——否则 Go 侧会同时收到 runtime_error 与 settled，
        // ReadOutput 的 lastError 会被 settled 掩盖，空跑/崩溃被判成成功。
        return;
      }
      // 成功路径：ReadOutput 缺 settled 就判失败；DSH 只在成功路径发 final，其余由这里补齐。
      if (!settled) {
        emitEvent({
          event: "settled",
          payload: { synthesized: true, exitCode, ...(stderr === "" ? {} : { stderr }) },
        });
        return;
      }
      // DSH 自己的 final 已投影出 settled，payload 必须保真；诊断另走 stderr 汇。
      if (stderr !== "") diagnostics.write(`${stderr}\n`);
    },
  };

  return adapter;
}

export const dshAdapter = createDshAdapter();

export default dshAdapter;
