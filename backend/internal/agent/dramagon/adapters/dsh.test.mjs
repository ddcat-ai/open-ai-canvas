// DSH adapter 与 adapter 注册表验收：node --test。
//
// 默认不真跑 dsh：翻译表直接喂原生事件，run 用注入的假 spawn（CI 上没有 dsh）。
// 事件名与字段已在票 01-18 对真实 dsh 0.2.2-rc.5 实测核对（见文末「真实 DSH 采样」
// 用例：设 YINGCE_DSH_SAMPLE=<真实 NDJSON 路径> 时逐类断言实测字段名与取值；
// 该文件由 scripts/verify-dsh-e2e.mjs 真跑一次后落盘）。

import test from "node:test";
import assert from "node:assert/strict";
import { EventEmitter } from "node:events";
import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import { Readable } from "node:stream";

import { createDshRuntime } from "../runtime-dsh.mjs";

import {
  MIN_DSH_VERSION,
  RUNTIME_FACT_ENV,
  TRANSLATORS,
  compareDshVersions,
  createDeclarationChannel,
  createDshAdapter,
  dshAdapter,
  dshChildEnv,
  dshEntryEvents,
  dshMessageId,
  mcpDeclarationOf,
  mcpToolNameOf,
  missingRuntimeFacts,
  parseDshVersion,
} from "./dsh.mjs";
import { BridgeFailure } from "../bridge-loop.mjs";
import { CAPABILITIES, createRegistry, listAdapters, registerAdapter, resolveAdapter } from "./registry.mjs";

// 本次 run 的运行期事实（Go 侧每次 run 注入的八项）：profile 只声明拓扑，值全部
// 来自 run 时注入。测试里给出真实形状的值，缺项的行为另有专门用例。
const RUNTIME_FACTS = {
  YINGCE_BACKEND_ORIGIN: "http://127.0.0.1:8080",
  YINGCE_SYSTEM_CHANNEL_ID: "CHANNEL_000001",
  YINGCE_SYSTEM_MODEL_ID: "glm-5",
  YINGCE_API_KEY: "yck-test-key",
  YINGCE_MCP_BRIDGE_CMD: "/usr/local/bin/mcp-stdio",
  YINGCE_MCP_BRIDGE_ARGS: "",
  YINGCE_MCP_USER_ID: "user-1",
  YINGCE_MCP_RUN_ID: "run-1",
};

// backend/internal/agent/contract/events.go 的 12 个 EventKind。
const CONTRACT_EVENT_KINDS = [
  "message_start",
  "message_delta",
  "message_end",
  "session_snapshot",
  "tool_validation_failed",
  "compaction_start",
  "compaction_end",
  "error",
  "settled",
  "runtime_error",
  "bridge_error",
  "approval_wait",
];

// 假 spawn：返回 node:child_process.spawn 在 stdio:["ignore","pipe","pipe"] 下的子进程形状，
// 并记录调用参数。close / error 在下一个 tick 发出，run 的监听器已挂好。
function fakeSpawn({ lines = [], stderr = "", exitCode = 0, spawnError = null, throws = null } = {}) {
  const calls = [];
  const spawn = (command, args, options) => {
    calls.push({ command, args, options });
    if (throws) throw throws;
    const child = new EventEmitter();
    child.stdout = Readable.from(lines.map((line) => `${line}\n`));
    child.stderr = Readable.from(stderr === "" ? [] : [stderr]);
    setImmediate(() => {
      if (spawnError) child.emit("error", spawnError);
      else child.emit("close", exitCode);
    });
    return child;
  };
  spawn.calls = calls;
  return spawn;
}

function collect() {
  const events = [];
  return { events, emit: (event) => events.push(event) };
}

function kindsOf(events) {
  return events.map((event) => event.event);
}

// 反例（用例 1）：翻译层若把 DSH 特有字段提升到 contract 顶层，下面「顶层只有
// event / message / payload」的断言会失败——契约面只有这三个字段，塞进去等于让
// Go 侧依赖 DSH 的私有形状。
test("翻译表把 DSH 原生事件投影成契约事件，DSH 字段留在 payload", () => {
  const adapter = createDshAdapter();
  const cases = [
    // [DSH 原生事件, 期望 contract EventKind]
    [{ type: "session", sessionId: "session-1", cwd: "/repo" }, "session_snapshot"],
    [{ type: "status", phase: "turn_start", turn: 1 }, "message_start"],
    [{ type: "thinking", text: "先看配置" }, "message_delta"],
    [{ type: "text", text: "完成" }, "message_delta"],
    [{ type: "status", phase: "turn_end", turn: 1, reason: { kind: "completed" } }, "message_end"],
    [{ type: "final", sessionId: "session-1", reason: { kind: "completed" }, text: "完成" }, "settled"],
    // 失败的一轮：DSH 仍发 final，但 reason.kind === "error" 且退出码为 1。
    [
      { type: "final", sessionId: "session-1", reason: { kind: "error", error: { code: "E_MODEL", message: "boom" } }, text: "" },
      "runtime_error",
    ],
    [{ type: "error", message: "a task is required" }, "runtime_error"],
    // 工具执行失败用治理层 error 承载。
    [{ type: "tool_result", callId: "call-1", status: "error", result: "", error: { code: "E_TOOL" } }, "error"],
    // 契约没有对应 kind 的事件不投影。
    [{ type: "status", phase: "step_start", turn: 1, step: 2 }, null],
    [{ type: "status", phase: "step_end", turn: 1, step: 2, usage: { inputTokens: 3, outputTokens: 4 } }, null],
    [{ type: "tool_call", callId: "call-1", tool: "bash", input: { command: "ls" } }, null],
    [{ type: "tool_result", callId: "call-1", status: "completed", result: "ok" }, null],
  ];

  for (const [raw, expected] of cases) {
    const projected = adapter.project(raw);
    if (expected === null) {
      assert.equal(projected, null, `不投影: ${JSON.stringify(raw)}`);
      continue;
    }
    assert.equal(projected.event, expected, `kind: ${JSON.stringify(raw)}`);
    assert.deepEqual(
      Object.keys(projected).filter((key) => !["event", "message", "payload"].includes(key)),
      [],
      `contract 顶层只允许 event / message / payload: ${JSON.stringify(raw)}`,
    );
    // DSH 特有字段一个不少地留在 payload 里。
    assert.deepEqual(projected.payload, raw, `payload 保真: ${JSON.stringify(raw)}`);
  }
});

test("失败投影带 contract 顶层 message", () => {
  const adapter = createDshAdapter();
  assert.equal(adapter.project({ type: "error", message: "a task is required" }).message, "a task is required");
  assert.equal(
    adapter.project({
      type: "final",
      sessionId: "s",
      reason: { kind: "error", error: { code: "E_MODEL", message: "boom" } },
      text: "",
    }).message,
    "boom",
  );
  // 成功路径不带 message（内容在 payload 里）。
  assert.equal(adapter.project({ type: "final", sessionId: "s", reason: { kind: "completed" }, text: "ok" }).message, undefined);
});

test("翻译表里出现的每个 kind 都是契约 EventKind", () => {
  for (const [name, translator] of Object.entries(TRANSLATORS)) {
    const kinds = [];
    if (translator.kind !== undefined && translator.kind !== null) kinds.push(translator.kind);
    for (const kind of Object.values(translator.kindBy?.map ?? {})) kinds.push(kind);
    if (translator.kindBy?.fallback !== undefined) kinds.push(translator.kindBy.fallback);
    for (const kind of kinds) {
      assert.ok(CONTRACT_EVENT_KINDS.includes(kind), `${name} 映射到未知 kind: ${kind}`);
    }
  }
});

test("四个协议层事件映射正确", () => {
  const adapter = createDshAdapter();
  assert.equal(adapter.project({ type: "final", sessionId: "s", reason: null, text: "done" }).event, "settled");
  assert.equal(adapter.project({ type: "error", message: "dsh: boom" }).event, "runtime_error");
  assert.equal(adapter.project({ type: "bridge_error", message: "bridge down" }).event, "bridge_error");
  assert.equal(
    adapter.project({ type: "approval_wait", reason: "awaiting_approval", approvalId: "approval-7" }).event,
    "approval_wait",
  );
  // 协议层事件的 DSH 私有字段同样留在 payload，不进 contract 顶层。
  const approval = adapter.project({ type: "approval_wait", reason: "awaiting_approval", approvalId: "approval-7" });
  assert.equal(approval.approvalId, undefined);
  assert.equal(approval.payload.approvalId, "approval-7");
  assert.equal(adapter.project({ type: "bridge_error", message: "bridge down" }).message, "bridge down");
});

test("未知事件返回 null 且不抛错", () => {
  const adapter = createDshAdapter();
  for (const raw of [
    { type: "完全未知" },
    { type: "" },
    {},
    { type: "final", reason: "not-an-object" },
    null,
    undefined,
    "final",
    42,
    [{ type: "final" }],
  ]) {
    assert.equal(adapter.project(raw), null, `应返回 null: ${JSON.stringify(raw ?? null)}`);
  }
});

// 反例（用例 4）：注册表若跳过 capability 校验，下面「声明 run 却没有 run」就不会抛错，
// 宿主会在执行时才撞上「declared but not implemented」——把注册期能发现的错误推到运行期。
test("注册表拒绝声明了但没实现的 capability", () => {
  const registry = createRegistry();
  const half = { name: "half", contractVersion: 1, capabilities: ["run"], project: () => null };
  assert.throws(
    () => registerAdapter(registry, half),
    (error) => error instanceof Error && error.message.includes("half") && error.message.includes('"run"'),
    "错误信息必须同时含 adapter 名与缺失的 capability",
  );
  assert.deepEqual(listAdapters(registry), [], "校验失败不得登记");

  // events 的实现就是契约面的 project，缺它由契约面校验拦下（见下一个用例）；
  // 这里只覆盖契约面之外的执行钩子与工具描述。
  for (const capability of CAPABILITIES.filter((name) => name !== "events")) {
    const stub = { name: `stub-${capability}`, contractVersion: 1, capabilities: [capability], project: () => null };
    assert.throws(() => registerAdapter(registry, stub), /does not implement it/, capability);
  }
});

test("注册表接受完整实现并能取回", () => {
  const registry = createRegistry();
  const full = {
    name: "full",
    contractVersion: 1,
    capabilities: ["events", "run", "tools"],
    project: () => null,
    run: () => [],
    tools: () => [],
  };
  registerAdapter(registry, full);
  assert.equal(resolveAdapter(registry, "full"), full);

  // dsh adapter 自身的声明与实现一致。
  registerAdapter(registry, dshAdapter);
  assert.equal(resolveAdapter(registry, "dsh"), dshAdapter);
  assert.deepEqual(dshAdapter.capabilities, ["events", "run"]);
  assert.equal(typeof dshAdapter.project, "function");
  assert.equal(typeof dshAdapter.run, "function");
});

test("注册表拒绝未知 capability、错误契约版本与未注册名字", () => {
  const registry = createRegistry();
  assert.throws(
    () => registerAdapter(registry, { name: "typo", contractVersion: 1, capabilities: ["event"], project: () => null }),
    /unknown capability/,
  );
  assert.throws(
    () => registerAdapter(registry, { name: "old", contractVersion: 2, capabilities: [], project: () => null }),
    /contract version 1/,
  );
  assert.throws(() => registerAdapter(registry, { name: "", contractVersion: 1, project: () => null }), /must declare a name/);
  assert.throws(() => registerAdapter(registry, { name: "noproject", contractVersion: 1, capabilities: [] }), /must implement project/);
  assert.throws(() => resolveAdapter(registry, "nope"), /unknown adapter: nope/);
});

test("listAdapters 返回排序后的稳定名称数组", () => {
  const registry = createRegistry();
  for (const name of ["zeta", "alpha", "mid"]) {
    registerAdapter(registry, { name, contractVersion: 1, capabilities: [], project: () => null });
  }
  const first = listAdapters(registry);
  assert.deepEqual(first, ["alpha", "mid", "zeta"]);
  assert.deepEqual(listAdapters(registry), first);
});

test("run 拉起 dsh 并翻译 NDJSON，profile 取自环境变量", async () => {
  const spawn = fakeSpawn({
    lines: [
      JSON.stringify({ type: "session", sessionId: "session-1", cwd: "/repo" }),
      JSON.stringify({ type: "text", text: "完成" }),
      JSON.stringify({ type: "final", sessionId: "session-1", reason: { kind: "completed" }, text: "完成" }),
      "not json",
      "",
    ],
  });
  const adapter = createDshAdapter({ spawn, env: { ...RUNTIME_FACTS } });
  const { events, emit } = collect();
  await adapter.run({ prompt: "  hello  " }, emit);

  assert.deepEqual(spawn.calls.length, 1);
  assert.equal(spawn.calls[0].command, "dsh");
  assert.deepEqual(spawn.calls[0].args, ["--profile", "yingce", "--json", "hello"]);
  // 宿主的 stdin 是 JSONL 协议通道，不能让 dsh 读走。
  assert.deepEqual(spawn.calls[0].options.stdio, ["ignore", "pipe", "pipe"]);

  assert.deepEqual(kindsOf(events), ["session_snapshot", "message_delta", "settled"]);
  // final 已投影出 settled：不得再补一条。
  assert.equal(events.filter((event) => event.event === "settled").length, 1);
  assert.equal(events[0].payload.sessionId, "session-1");
});

test("run 的 profile 可被环境变量覆盖", async () => {
  const spawn = fakeSpawn({ lines: [JSON.stringify({ type: "session", sessionId: "s1", cwd: "/tmp" })] });
  const adapter = createDshAdapter({ spawn, env: { ...RUNTIME_FACTS, YINGCE_DSH_PROFILE: "headless" } });
  const { events, emit } = collect();
  await adapter.run({ prompt: "hi" }, emit);
  assert.deepEqual(spawn.calls[0].args, ["--profile", "headless", "--json", "hi"]);
  // 有 session 投影 → 正常收尾补 settled。
  assert.deepEqual(kindsOf(events), ["session_snapshot", "settled"]);
});

test("run 在零投影事件时不补 settled（防进程空转被判成功）", async () => {
  const spawn = fakeSpawn({ lines: [], exitCode: 0 });
  const adapter = createDshAdapter({ spawn, env: { ...RUNTIME_FACTS } });
  const { events, emit } = collect();
  await adapter.run({ prompt: "hello" }, emit);

  // 真实 dsh 必先发 session；零投影 + 无错误 + 退出码 0 = launcher 静默空转
  // （版本不匹配 / Node 运行时不支持）。此时补 settled 会让 Go 侧把空跑判成成功。
  assert.deepEqual(kindsOf(events), ["runtime_error"]);
  assert.match(events[0].message, /produced no runtime events/);
});

test("run 在有投影事件但未发 settled 时补发 settled", async () => {
  const spawn = fakeSpawn({ lines: [JSON.stringify({ type: "session", sessionId: "s1", cwd: "/tmp" })], exitCode: 0 });
  const adapter = createDshAdapter({ spawn, env: { ...RUNTIME_FACTS } });
  const { events, emit } = collect();
  await adapter.run({ prompt: "hello" }, emit);

  assert.deepEqual(kindsOf(events), ["session_snapshot", "settled"]);
  assert.equal(events[1].payload.synthesized, true);
  assert.equal(events[1].payload.exitCode, 0);
});

test("run 把 stderr、失败退出码与 spawn 失败都发成 runtime_error", async () => {
  const stderrCase = createDshAdapter({ spawn: fakeSpawn({ stderr: "dsh: E_MODEL: boom\n", exitCode: 1 }), env: { ...RUNTIME_FACTS } });
  const first = collect();
  await stderrCase.run({ prompt: "hello" }, first.emit);
  assert.equal(first.events[0].event, "runtime_error");
  assert.equal(first.events[0].message, "dsh: E_MODEL: boom");

  // 静默崩溃：没有错误事件也没有 stderr，不能被 settled 兜底掩盖成成功。
  // 发过 runtime_error 后不补 settled——否则 ReadOutput 的 lastError 会被 settled 掩盖。
  const silent = createDshAdapter({ spawn: fakeSpawn({ exitCode: 1 }), env: { ...RUNTIME_FACTS } });
  const second = collect();
  await silent.run({ prompt: "hello" }, second.emit);
  assert.deepEqual(kindsOf(second.events), ["runtime_error"]);
  assert.match(second.events[0].message, /exited with code 1/);

  const errored = createDshAdapter({ spawn: fakeSpawn({ spawnError: new Error("ENOENT") }), env: { ...RUNTIME_FACTS } });
  const third = collect();
  await errored.run({ prompt: "hello" }, third.emit);
  assert.deepEqual(kindsOf(third.events), ["runtime_error"]);
  assert.match(third.events[0].message, /dsh spawn failed: ENOENT/);

  const thrown = createDshAdapter({ spawn: fakeSpawn({ throws: new Error("EACCES") }), env: { ...RUNTIME_FACTS } });
  const fourth = collect();
  await thrown.run({ prompt: "hello" }, fourth.emit);
  assert.deepEqual(kindsOf(fourth.events), ["runtime_error"]);
  assert.match(fourth.events[0].message, /dsh spawn failed: EACCES/);
});

test("run 拒绝空 task，不拉起进程", async () => {
  const spawn = fakeSpawn();
  const adapter = createDshAdapter({ spawn, env: { ...RUNTIME_FACTS } });
  for (const request of [{}, { prompt: "" }, { prompt: "   " }, { prompt: 42 }, null]) {
    const { events, emit } = collect();
    await adapter.run(request, emit);
    assert.deepEqual(kindsOf(events), ["runtime_error"]);
    assert.match(events[0].message, /non-empty request\.prompt/);
  }
  assert.equal(spawn.calls.length, 0);
});

// ── 版本探测（票 01-18：版本不满足必须响亮失败，不许静默空转）─────────────────
test("版本比较按 semver 处理预发布，0.2.2-rc.5 是本 adapter 的下限", () => {
  const min = parseDshVersion(MIN_DSH_VERSION);
  assert.deepEqual(min, { major: 0, minor: 2, patch: 2, prerelease: ["rc", "5"] });
  // 反例：把 rc 与 alpha 的顺序弄反、或忽略预发布，下面几条就会判错。
  assert.equal(compareDshVersions(parseDshVersion("0.2.2-rc.4"), min), -1);
  assert.equal(compareDshVersions(parseDshVersion("0.2.2-rc.5"), min), 0);
  assert.equal(compareDshVersions(parseDshVersion("0.2.2"), min), 1);
  assert.equal(compareDshVersions(parseDshVersion("0.2.3-alpha.1"), min), 1);
  assert.equal(compareDshVersions(parseDshVersion("0.1.5-rc.1"), min), -1);
  assert.equal(compareDshVersions(parseDshVersion("0.10.0"), parseDshVersion("0.9.9")), 1);
  assert.equal(parseDshVersion(""), null);
  assert.equal(parseDshVersion("no version here"), null);
});

test("run 在 dsh 版本低于要求时响亮失败且不拉起进程", async () => {
  const spawn = fakeSpawn({ lines: [JSON.stringify({ type: "session", sessionId: "s", cwd: "/tmp" })] });
  const probes = [];
  const adapter = createDshAdapter({
    spawn,
    env: { ...RUNTIME_FACTS },
    versionProbe: (command) => {
      probes.push(command);
      return {
        ok: false,
        version: "0.1.5-rc.1",
        reason: "dsh 0.1.5-rc.1 低于本 adapter 要求的 0.2.2-rc.5（旧版 headless 不认 --json）",
      };
    },
  });
  const { events, emit } = collect();
  await adapter.run({ prompt: "hello" }, emit);

  assert.deepEqual(kindsOf(events), ["runtime_error"]);
  assert.match(events[0].message, /版本不满足要求/);
  assert.match(events[0].message, /0\.1\.5-rc\.1/);
  // 反例：若不校验版本，旧版 dsh 会以退出码 0 + 零事件空转，这里就会 spawn 一次。
  assert.equal(spawn.calls.length, 0);
  assert.deepEqual(probes, ["dsh"]);
});

test("run 在探测不到版本时响亮失败；dsh 不在 PATH 时交给真实 spawn 报 spawn failed", async () => {
  const unparsable = createDshAdapter({
    spawn: fakeSpawn(),
    env: { ...RUNTIME_FACTS },
    versionProbe: () => ({ ok: false, reason: 'dsh --version 没有给出可解析的版本号: ""' }),
  });
  const first = collect();
  await unparsable.run({ prompt: "hi" }, first.emit);
  assert.deepEqual(kindsOf(first.events), ["runtime_error"]);
  assert.match(first.events[0].message, /版本不满足要求/);
  assert.equal(unparsable.name, "dsh");

  // dsh 根本不在 PATH 上：探测放行，由真实 spawn 产出统一的 spawn failed 错误面，
  // 不把「没装」和「版本不对」混成两种错误。
  const missingSpawn = fakeSpawn({ spawnError: new Error("ENOENT") });
  const missing = createDshAdapter({
    spawn: missingSpawn,
    env: { ...RUNTIME_FACTS },
    versionProbe: () => ({ ok: false, missing: true, reason: "dsh --version 无法执行: spawnSync dsh ENOENT" }),
  });
  const second = collect();
  await missing.run({ prompt: "hi" }, second.emit);
  assert.deepEqual(kindsOf(second.events), ["runtime_error"]);
  assert.match(second.events[0].message, /dsh spawn failed: ENOENT/);
  assert.equal(missingSpawn.calls.length, 1);
});

test("run 在版本满足时照常拉起 dsh；注入 spawn 时不做版本探测", async () => {
  const spawn = fakeSpawn({ lines: [JSON.stringify({ type: "session", sessionId: "s", cwd: "/tmp" })] });
  const adapter = createDshAdapter({ spawn, env: { ...RUNTIME_FACTS }, versionProbe: () => ({ ok: true, version: "0.2.2-rc.5" }) });
  const { events, emit } = collect();
  await adapter.run({ prompt: "hi" }, emit);
  assert.deepEqual(kindsOf(events), ["session_snapshot", "settled"]);
  assert.equal(spawn.calls.length, 1);

  // 注入 spawn 的调用方本来就不跑 dsh：不给 versionProbe 时不得探测（否则「没装 dsh」
  // 会把注入式最小回路变成新的失败面）。
  const injected = fakeSpawn({ lines: [JSON.stringify({ type: "session", sessionId: "s", cwd: "/tmp" })] });
  const quiet = createDshAdapter({ spawn: injected, env: { ...RUNTIME_FACTS } });
  const second = collect();
  await quiet.run({ prompt: "hi" }, second.emit);
  assert.deepEqual(kindsOf(second.events), ["session_snapshot", "settled"]);
});

// ── 成功路径上的 stderr 诊断（票 01-18 实测回归）──────────────────────────────
test("成功路径上的 stderr 诊断不判失败（真实 dsh 会写 MCP 客户端诊断）", async () => {
  const diagnostics = [];
  const spawn = fakeSpawn({
    lines: [
      JSON.stringify({ type: "session", sessionId: "s", cwd: "/tmp" }),
      JSON.stringify({ type: "text", text: "完成" }),
      JSON.stringify({ type: "final", sessionId: "s", reason: { kind: "completed" }, text: "完成" }),
    ],
    stderr: "缺少 YINGCE_MCP_BRIDGE_CMD：MCP server 需要 Go 侧执行桥\n",
    exitCode: 0,
  });
  const adapter = createDshAdapter({ spawn, env: { ...RUNTIME_FACTS }, diagnostics: { write: (chunk) => diagnostics.push(chunk) } });
  const { events, emit } = collect();
  await adapter.run({ prompt: "hi" }, emit);

  // 反例：旧实现把任何 stderr 都发成 runtime_error，这一轮会被判失败且不发 settled。
  assert.deepEqual(kindsOf(events), ["session_snapshot", "message_delta", "settled"]);
  assert.equal(events.filter((event) => event.event === "runtime_error").length, 0);
  // DSH 自己的 final 已投影 settled，payload 保真；诊断走 stderr 汇，不进契约流。
  assert.equal(events[2].payload.type, "final");
  assert.deepEqual(diagnostics, ["缺少 YINGCE_MCP_BRIDGE_CMD：MCP server 需要 Go 侧执行桥\n"]);
});

test("成功但未发 final 时，补发的 settled 带 stderr 诊断", async () => {
  const spawn = fakeSpawn({
    lines: [JSON.stringify({ type: "session", sessionId: "s", cwd: "/tmp" })],
    stderr: "mcp-client: retry 1\n",
    exitCode: 0,
  });
  const adapter = createDshAdapter({ spawn, env: { ...RUNTIME_FACTS }, diagnostics: { write: () => {} } });
  const { events, emit } = collect();
  await adapter.run({ prompt: "hi" }, emit);

  assert.deepEqual(kindsOf(events), ["session_snapshot", "settled"]);
  assert.equal(events[1].payload.synthesized, true);
  assert.equal(events[1].payload.stderr, "mcp-client: retry 1");
});

// ── 真实 DSH 采样（票 01-18）：逐类核对 TRANSLATORS 的实测字段名与取值 ────────
// 采样文件由 scripts/verify-dsh-e2e.mjs 真跑一次 dsh 后落盘（.local/cache/dsh-e2e/）；
// 未提供时跳过——CI 与无 dsh 的机器上这份文件不存在，但翻译表仍由上面的注入用例守住。
const SAMPLE_PATH = (process.env.YINGCE_DSH_SAMPLE ?? "").trim();

// 每一类的实测字段名：required 必须逐字出现，optional 允许缺席；`truncated` 是
// headless 的 payload 截断标记，任何一类都可能带。
const MEASURED_FIELDS = {
  session: { required: ["type", "sessionId", "cwd"], optional: [] },
  status: { required: ["type", "phase", "turn"], optional: ["step", "usage", "reason"] },
  thinking: { required: ["type", "text"], optional: [] },
  text: { required: ["type", "text"], optional: [] },
  tool_call: { required: ["type", "callId", "tool", "input"], optional: [] },
  tool_result: { required: ["type", "callId", "status", "result"], optional: ["error"] },
  final: { required: ["type", "sessionId", "reason", "text"], optional: [] },
  error: { required: ["type", "message"], optional: [] },
  // DSH 的 --json 投影不产生这两类（实测零命中）；字段形状照 adapter 自身约定。
  bridge_error: { required: ["type", "message"], optional: [] },
  approval_wait: { required: ["type"], optional: [] },
};

const STATUS_PHASES = ["turn_start", "step_start", "step_end", "turn_end"];

function assertFields(type, event) {
  const spec = MEASURED_FIELDS[type];
  const keys = Object.keys(event);
  for (const key of spec.required) {
    assert.ok(keys.includes(key), `${type} 缺实测字段 ${key}: ${JSON.stringify(event)}`);
  }
  const allowed = new Set([...spec.required, ...spec.optional, "truncated"]);
  for (const key of keys) {
    assert.ok(allowed.has(key), `${type} 出现翻译表未覆盖的字段 ${key}: ${JSON.stringify(event)}`);
  }
}

function assertValues(type, event) {
  if (type === "session") {
    assert.equal(typeof event.sessionId, "string");
    assert.notEqual(event.sessionId, "");
    assert.equal(typeof event.cwd, "string");
    return;
  }
  if (type === "status") {
    assert.ok(STATUS_PHASES.includes(event.phase), `status.phase 实测取值越界: ${event.phase}`);
    assert.equal(typeof event.turn, "number");
    if (event.phase === "step_start" || event.phase === "step_end") assert.equal(typeof event.step, "number");
    if (event.usage !== undefined) {
      assert.equal(typeof event.usage, "object");
      assert.equal(typeof event.usage.inputTokens, "number");
      assert.equal(typeof event.usage.outputTokens, "number");
    }
    if (event.phase === "turn_end") assert.equal(typeof event.reason?.kind, "string");
    return;
  }
  if (type === "thinking" || type === "text") {
    assert.equal(typeof event.text, "string");
    assert.notEqual(event.text, "");
    return;
  }
  if (type === "tool_call") {
    assert.equal(typeof event.callId, "string");
    assert.notEqual(event.callId, "");
    assert.equal(typeof event.tool, "string");
    assert.notEqual(event.tool, "");
    assert.ok(event.input !== undefined, "tool_call 必须带 input");
    return;
  }
  if (type === "tool_result") {
    assert.ok(["completed", "error"].includes(event.status), `tool_result.status 实测取值越界: ${event.status}`);
    assert.equal(typeof event.result, "string");
    // 实测：status=error 时 error 字段可缺省——MCP 断连只有 result 文本
    // （`Error: mcp-client(yingce): server is disconnected`），FS 类错误才带 {name, code}。
    // 翻译表只按 status 选 kind，不读 error，因此两种形态都能投影。
    if (event.error !== undefined) {
      assert.equal(typeof event.error, "object");
      if (event.error.code !== undefined) assert.equal(typeof event.error.code, "string");
    }
    return;
  }
  if (type === "final") {
    assert.equal(typeof event.sessionId, "string");
    assert.equal(typeof event.text, "string");
    // 无终局 turn 时 reason 为 null；有终局时必须是带 kind 的对象。
    if (event.reason !== null) assert.equal(typeof event.reason?.kind, "string");
    return;
  }
  if (type === "error" || type === "bridge_error") {
    assert.equal(typeof event.message, "string");
    assert.notEqual(event.message, "");
  }
}

// 每一类观测到的样本必须按翻译表投影成预期的契约事件种类。
function expectedKind(event) {
  if (event.type === "status") {
    if (event.phase === "turn_start") return "message_start";
    if (event.phase === "turn_end") return "message_end";
    return null;
  }
  if (event.type === "tool_call") return null;
  if (event.type === "tool_result") return event.status === "error" ? "error" : null;
  if (event.type === "final") return event.reason?.kind === "error" ? "runtime_error" : "settled";
  return TRANSLATORS[event.type].kind ?? null;
}

test("真实 DSH 采样：九类事件的字段名与取值逐条对上翻译表", (t) => {
  if (SAMPLE_PATH === "") {
    t.skip("设 YINGCE_DSH_SAMPLE=<真实 dsh NDJSON 路径> 启用（由 scripts/verify-dsh-e2e.mjs 落盘）");
    return;
  }
  const events = readFileSync(SAMPLE_PATH, "utf8")
    .split("\n")
    .filter((line) => line.trim() !== "")
    .map((line) => JSON.parse(line));
  assert.ok(events.length > 0, "采样文件不能为空");

  // 真实输出里不允许出现翻译表不认识的 type：出现即说明翻译表漏了一类。
  for (const event of events) {
    assert.ok(Object.hasOwn(TRANSLATORS, event.type), `真实 DSH 出现翻译表未覆盖的事件类型: ${event.type}`);
  }

  const seen = new Map();
  for (const event of events) {
    assertFields(event.type, event);
    assertValues(event.type, event);
    const projected = dshAdapter.project(event);
    const want = expectedKind(event);
    assert.equal(projected === null ? null : projected.event, want, `投影种类: ${JSON.stringify(event)}`);
    if (!seen.has(event.type)) seen.set(event.type, []);
    seen.get(event.type).push(event);
  }

  // tool_call 与 tool_result 按 callId 成对（实测：一次调用一条 result）。
  for (const result of seen.get("tool_result") ?? []) {
    const call = (seen.get("tool_call") ?? []).find((item) => item.callId === result.callId);
    assert.ok(call, `tool_result ${result.callId} 没有对应的 tool_call`);
  }

  // DSH 的 --json 投影不产生桥错误与审批等待：实测零命中，但翻译表不得因此删类。
  assert.equal((seen.get("bridge_error") ?? []).length, 0, "真实 DSH --json 不应产生 bridge_error");
  assert.equal((seen.get("approval_wait") ?? []).length, 0, "真实 DSH --json 不应产生 approval_wait");
  for (const type of Object.keys(MEASURED_FIELDS)) {
    assert.ok(Object.hasOwn(TRANSLATORS, type), `翻译表缺 ${type}（不得因未观察到而删类）`);
  }

  // 采样至少要覆盖一次真实模型回复，否则这份文件证明不了 assistant 事件。
  assert.ok((seen.get("text") ?? []).length > 0, "采样里必须有 text 事件（真实模型回复）");
  assert.ok((seen.get("final") ?? []).length > 0, "采样里必须有 final 事件");
});

// ── 影策 MCP 声明通道（票 01-21 T2）──────────────────────────────────────────
// DSH 的模型自己声明工具调用；Go 侧执行闸要求「必须指向已声明的待执行调用」，所以
// adapter 必须把 mcp__yingce__* 的 tool_call 登记给 Go，且不能登记原生工具。

// 假声明桥进程：stdin 收行、stdout 出应答；kill 后发 close。
function fakeBridgeSpawn({ responses = [], exitOnStart = false } = {}) {
  const written = [];
  const child = new EventEmitter();
  child.exitCode = null;
  child.signalCode = null;
  child.stdout = new Readable({ read() {} });
  child.stdin = {
    write: (chunk) => {
      written.push(chunk);
      const next = responses.shift();
      if (next !== undefined) setImmediate(() => child.stdout.push(`${JSON.stringify(next)}\n`));
      return true;
    },
  };
  child.kill = (signal) => {
    child.killSignal = signal;
    setImmediate(() => {
      child.exitCode = 0;
      child.emit("close", 0);
    });
    return true;
  };
  const spawn = (command, args, options) => {
    spawn.calls.push({ command, args, options });
    if (exitOnStart) setImmediate(() => child.emit("close", 1));
    return child;
  };
  spawn.calls = [];
  return { spawn, child, written };
}

test("mcpToolNameOf / mcpDeclarationOf 只认影策 MCP 工具并还原工具名", () => {
  assert.equal(mcpToolNameOf("mcp__yingce__canvas_get_state"), "canvas_get_state");
  assert.equal(mcpToolNameOf("mcp__yingce__canvas_get_state", "yingce"), "canvas_get_state");
  // 反例：DSH 原生工具、别的 server、空工具名都不是影策 MCP 调用。
  assert.equal(mcpToolNameOf("read"), null);
  assert.equal(mcpToolNameOf("mcp__other__canvas_get_state"), null);
  assert.equal(mcpToolNameOf("mcp__yingce__"), null);
  assert.equal(mcpToolNameOf(undefined), null);

  assert.deepEqual(
    mcpDeclarationOf({ type: "tool_call", callId: "call-1", tool: "mcp__yingce__canvas_get_state", input: { canvasId: "c1" } }),
    { op: "declare", callId: "call-1", tool: "canvas_get_state", arguments: { canvasId: "c1" } },
  );
  // 缺 input 时按空对象声明（与 Go 侧 cloudAgentMCPArguments 的口径一致）。
  assert.deepEqual(
    mcpDeclarationOf({ type: "tool_call", callId: "call-2", tool: "mcp__yingce__skill_search" }),
    { op: "declare", callId: "call-2", tool: "skill_search", arguments: {} },
  );
  // 反例：原生工具 / 非 tool_call / 缺 callId / 参数不是对象一律不声明。
  assert.equal(mcpDeclarationOf({ type: "tool_call", callId: "c", tool: "read", input: {} }), null);
  assert.equal(mcpDeclarationOf({ type: "tool_result", callId: "c", tool: "mcp__yingce__x" }), null);
  assert.equal(mcpDeclarationOf({ type: "tool_call", tool: "mcp__yingce__x", input: {} }), null);
  assert.equal(mcpDeclarationOf({ type: "tool_call", callId: "c", tool: "mcp__yingce__x", input: [] }), null);
  assert.equal(mcpDeclarationOf(null), null);
});

test("run 把模型声明的影策 MCP 调用登记给 Go，原生工具不登记", async () => {
  const declared = [];
  let disposeCalls = 0;
  const channel = {
    declare: (payload) => {
      declared.push(payload);
      return Promise.resolve({ ok: true });
    },
    dispose: () => {
      disposeCalls += 1;
      return Promise.resolve();
    },
  };
  const spawn = fakeSpawn({
    lines: [
      JSON.stringify({ type: "session", sessionId: "s", cwd: "/tmp" }),
      JSON.stringify({ type: "tool_call", callId: "call-1", tool: "mcp__yingce__canvas_get_state", input: { canvasId: "c1" } }),
      JSON.stringify({ type: "tool_result", callId: "call-1", status: "completed", result: "ok" }),
      JSON.stringify({ type: "tool_call", callId: "call-2", tool: "read", input: { path: "web/package.json" } }),
      JSON.stringify({ type: "final", sessionId: "s", reason: { kind: "completed" }, text: "完成" }),
    ],
  });
  const adapter = createDshAdapter({ spawn, env: { ...RUNTIME_FACTS }, declarationChannel: channel });
  const { events, emit } = collect();
  await adapter.run({ prompt: "hi" }, emit);

  assert.deepEqual(declared, [{ op: "declare", callId: "call-1", tool: "canvas_get_state", arguments: { canvasId: "c1" } }]);
  // 注入的通道归调用方所有：adapter 不得替它 dispose。
  assert.equal(disposeCalls, 0);
  // 声明不改变契约事件流（本轮仍是成功收尾）。
  assert.deepEqual(kindsOf(events), ["session_snapshot", "settled"]);
});

test("未配置声明通道时不起第二个进程，也不声明（反例）", async () => {
  const spawn = fakeSpawn({
    lines: [
      JSON.stringify({ type: "session", sessionId: "s", cwd: "/tmp" }),
      JSON.stringify({ type: "tool_call", callId: "call-1", tool: "mcp__yingce__canvas_get_state", input: {} }),
      JSON.stringify({ type: "final", sessionId: "s", reason: { kind: "completed" }, text: "完成" }),
    ],
  });
  const adapter = createDshAdapter({ spawn, env: { ...RUNTIME_FACTS } });
  const { events, emit } = collect();
  await adapter.run({ prompt: "hi" }, emit);

  // 只有 dsh 一个子进程：没有 YINGCE_MCP_DECLARE_CMD 就没有声明桥。
  assert.equal(spawn.calls.length, 1);
  assert.equal(spawn.calls[0].command, "dsh");
  assert.deepEqual(kindsOf(events), ["session_snapshot", "settled"]);
});

test("声明通道按行协议写声明并等应答；桥进程先退出则拒绝", async () => {
  const bridge = fakeBridgeSpawn({ responses: [{ id: 1, ok: true }] });
  const channel = createDeclarationChannel({ command: "mcp-stdio", args: ["--declare"], env: { ...RUNTIME_FACTS }, spawn: bridge.spawn });
  const response = await channel.declare({ op: "declare", callId: "call-1", tool: "canvas_get_state", arguments: { a: 1 } });
  assert.deepEqual(response, { id: 1, ok: true });
  assert.deepEqual(JSON.parse(bridge.written[0]), {
    id: 1,
    op: "declare",
    callId: "call-1",
    tool: "canvas_get_state",
    arguments: { a: 1 },
  });
  assert.deepEqual(bridge.spawn.calls[0].args, ["--declare"]);
  await channel.dispose();
  assert.equal(bridge.child.killSignal, "SIGTERM");

  // 反例：桥进程没应答就退出，声明必须失败（不能静默当成已声明）。
  const dead = fakeBridgeSpawn({ exitOnStart: true });
  const deadChannel = createDeclarationChannel({ command: "mcp-stdio", env: { ...RUNTIME_FACTS }, spawn: dead.spawn });
  await assert.rejects(() => deadChannel.declare({ op: "declare", callId: "c", tool: "t", arguments: {} }));
});

// ── 运行期事实注入（票 02-05：八项事实逐字进子进程，缺项响亮失败）────────────
test("八个运行期事实逐字进入 DSH 子进程环境，且子进程环境不含意外变量", async () => {
  const spawn = fakeSpawn({
    lines: [
      JSON.stringify({ type: "session", sessionId: "s1", cwd: "/tmp" }),
      JSON.stringify({ type: "final", sessionId: "s1", reason: { kind: "completed" }, text: "完成" }),
    ],
  });
  // 宿主环境里多一个无关变量（数据库连接）：它不得进 DSH 子进程。
  const adapter = createDshAdapter({
    spawn,
    env: { ...RUNTIME_FACTS, PATH: "/usr/bin", HOME: "/tmp/run", DATABASE_URL: "postgres://secret" },
  });
  const { events, emit } = collect();
  await adapter.run({ prompt: "hi" }, emit);

  assert.deepEqual(kindsOf(events), ["session_snapshot", "settled"]);
  assert.equal(spawn.calls.length, 1);
  const childEnv = spawn.calls[0].options.env;
  for (const name of RUNTIME_FACT_ENV) {
    assert.equal(childEnv[name], RUNTIME_FACTS[name], `子进程环境 ${name} 与注入值不一致`);
  }
  // 基础白名单之外不得有别的变量（凭据形状的只有 YINGCE_API_KEY 这一项）。
  const allowed = new Set([...RUNTIME_FACT_ENV, "PATH", "HOME", "TMPDIR", "NODE_ENV", "LANG", "DSH_HOME", "CANVAS_BACKEND_DATA_DIR", "CANVAS_AUTO_MIGRATE", "YINGCE_MCP_SERVER_PATH"]);
  for (const name of Object.keys(childEnv)) {
    assert.ok(allowed.has(name), `子进程环境出现意外变量 ${name}`);
  }
  assert.equal(childEnv.DATABASE_URL, undefined, "宿主环境的无关变量不得进子进程");
});

test("缺任一项运行期事实时响亮失败并点名缺哪一项，不拉起进程", async () => {
  for (const name of RUNTIME_FACT_ENV) {
    const spawn = fakeSpawn({ lines: [] });
    const env = { ...RUNTIME_FACTS };
    delete env[name];
    const adapter = createDshAdapter({ spawn, env });
    const { events, emit } = collect();
    await adapter.run({ prompt: "hi" }, emit);

    assert.deepEqual(kindsOf(events), ["runtime_error"], `缺 ${name} 必须是响亮失败`);
    assert.match(events[0].message, /运行期事实缺失/);
    assert.ok(events[0].message.includes(name), `错误信息必须点名缺哪一项: ${events[0].message}`);
    assert.equal(spawn.calls.length, 0, `缺 ${name} 时不得拉起 dsh`);
  }
  // 空值同样算缺（YINGCE_MCP_BRIDGE_ARGS 除外：没有参数就是没有参数）。
  const empty = createDshAdapter({ spawn: fakeSpawn({ lines: [] }), env: { ...RUNTIME_FACTS, YINGCE_API_KEY: "  " } });
  const { events, emit } = collect();
  await empty.run({ prompt: "hi" }, emit);
  assert.deepEqual(kindsOf(events), ["runtime_error"]);
  assert.match(events[0].message, /YINGCE_API_KEY/);
});

test("missingRuntimeFacts 与 dshChildEnv 的判定口径一致", () => {
  assert.deepEqual(missingRuntimeFacts(RUNTIME_FACTS), []);
  // 反例：缺一项就报一项，报的是变量名而不是别的。
  const partial = { ...RUNTIME_FACTS };
  delete partial.YINGCE_SYSTEM_MODEL_ID;
  assert.deepEqual(missingRuntimeFacts(partial), ["YINGCE_SYSTEM_MODEL_ID"]);
  // 子进程环境只带白名单里的变量。
  assert.deepEqual(Object.keys(dshChildEnv({ ...RUNTIME_FACTS, PATH: "/usr/bin", HOME: "/tmp/run", SECRET_TOKEN: "x" })).sort(), [
    "HOME",
    "PATH",
    "YINGCE_API_KEY",
    "YINGCE_BACKEND_ORIGIN",
    "YINGCE_MCP_BRIDGE_ARGS",
    "YINGCE_MCP_BRIDGE_CMD",
    "YINGCE_MCP_RUN_ID",
    "YINGCE_MCP_USER_ID",
    "YINGCE_SYSTEM_CHANNEL_ID",
    "YINGCE_SYSTEM_MODEL_ID",
  ]);
});

// ── DSH 执行体入口（票 02-05：真的另一种执行形态）──────────────────────────
// runtime-dsh.mjs 是 adapter 优先的宿主入口：它与 runtime.mjs 的差别只有分发优先级。
// 判据钉住两件事：点了名 adapter 时它先跑（桥一次都没被调用）；没点名时行为与今天
// 逐字不变（仍然桥环）。
test("DSH 执行体入口：点了名 adapter 先跑它，没点名仍走桥环", async () => {
  const bridgeCalls = [];
  const server = createServer((req, res) => {
    bridgeCalls.push(req.url);
    req.resume();
    req.on("end", () => {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ ok: true }));
    });
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const { port } = server.address();

  const registry = createRegistry();
  const adapterCalls = [];
  registerAdapter(registry, {
    name: "fake",
    contractVersion: 1,
    capabilities: ["events", "run"],
    project: (raw) => ({ event: "settled", payload: raw }),
    run: (request, emit) => {
      adapterCalls.push(request.prompt);
      emit({ event: "settled", payload: { source: "adapter" } });
      return [];
    },
  });

  const events = [];
  const host = createDshRuntime({
    registry,
    emit: (event, payload = {}) => events.push({ event, ...payload }),
    exit: () => {},
    maxSteps: 1,
  });
  const bridge = { bridgeURL: `http://127.0.0.1:${port}`, bridgeToken: "t".repeat(64) };

  // 桥齐备但点了名 adapter：adapter 先跑——这正是与 runtime.mjs 的差别。
  await host.handleLine(JSON.stringify({ adapter: "fake", prompt: "hi", model: { id: "m" }, ...bridge }));
  assert.deepEqual(adapterCalls, ["hi"], "点了名 adapter 必须先跑");
  assert.deepEqual(bridgeCalls, [], "adapter 优先时不得走桥环");
  assert.deepEqual(events.map((event) => event.event), ["settled"]);

  // 没点名 adapter：行为与今天逐字不变——仍然桥环，adapter 一次都不被调用。
  events.length = 0;
  await host.handleLine(JSON.stringify({ prompt: "hi", model: { id: "m" }, ...bridge }));
  assert.deepEqual(adapterCalls, ["hi"], "没点名 adapter 时不得调用 adapter");
  assert.ok(bridgeCalls.length > 0, "没点名 adapter 时必须仍然走桥环");

  server.close();
});

// ── 宿主事件入口的投递面（票 02-16 / D-30）──────────────────────────────────
// adapter 形态的契约事件经宿主事件入口（桥回调面那条 HTTP 通路）投递到 Go 侧；
// messageId 由 adapter 自己生成；形状差异在 Node 侧消化，Go 侧 handler 不改。

// 一条 DSH 原生事件流投影出来的契约事件（照 adapters/dsh.mjs 的投影结果）。
function projectedTurn() {
  return [
    { event: "message_start", payload: { type: "status", phase: "turn_start", turn: 1 } },
    { event: "message_delta", payload: { type: "thinking", text: "先看配置" } },
    { event: "message_delta", payload: { type: "text", text: "完成" } },
    { event: "message_end", payload: { type: "status", phase: "turn_end", turn: 1 } },
    { event: "settled", payload: { type: "final", sessionId: "s1", reason: { kind: "completed" }, text: "完成" } },
  ];
}

test("dshEntryEvents 把契约事件翻译成宿主入口要的平铺形状，messageId 由 adapter 自己生成", () => {
  const entries = dshEntryEvents(projectedTurn(), { runId: "run-9" });
  // settled 是协议层语义（ReadOutput 的控制语义），不当事件投出去。
  assert.deepEqual(entries.map((entry) => entry.type), ["message_start", "message_delta", "message_end"]);
  // 载荷与 Go 侧 handler 逐字对齐：不多带字段，也不缺字段。
  assert.deepEqual(entries[0].fields, { role: "assistant", messageId: "dsh-run-9-1" });
  assert.deepEqual(entries[1].fields, { delta: "完成", messageId: "dsh-run-9-1" });
  assert.deepEqual(entries[2].fields, {
    role: "assistant",
    messageId: "dsh-run-9-1",
    message: { role: "assistant", content: [{ type: "text", text: "完成" }] },
  });
  // 推理不是模型正文：桥环形态也不把它当模型正文发。
  assert.equal(entries.filter((entry) => entry.fields.delta === "先看配置").length, 0);
  // messageId 形状与桥环一致（一个 id 对应一条助手消息，同一轮的多条消息归同一个 id）。
  assert.equal(dshMessageId("run-9", 1), "dsh-run-9-1");
  assert.equal(dshMessageId("run-9", 2), "dsh-run-9-2");
  // 反例：没有轮次就不产出事件（messageId 为空会让前端开一个空气泡）。
  assert.deepEqual(dshEntryEvents([{ event: "message_delta", payload: { type: "text", text: "孤儿" } }], { runId: "run-9" }), []);
});

test("DSH 入口把 adapter 的契约事件投到宿主事件入口（URL、鉴权头、载荷形状逐字对齐）", async () => {
  const posted = [];
  const adapter = {
    name: "dsh",
    contractVersion: 1,
    capabilities: ["events", "run"],
    project: (raw) => ({ event: "message_delta", payload: raw }),
    async run(request, emit) {
      for (const event of projectedTurn()) emit(event);
    },
  };
  const host = createDshRuntime({
    adapter,
    postEvent: async (bridge, type, fields) => {
      posted.push({ bridge, type, fields });
      return { ok: true };
    },
    emit: () => {},
    exit: () => {},
  });
  await host.handleLine(
    JSON.stringify({ prompt: "hi", runId: "run-1", bridgeURL: "http://127.0.0.1:9", bridgeToken: "t".repeat(64) }),
  );

  assert.deepEqual(posted.map((item) => item.type), ["message_start", "message_delta", "message_end"]);
  assert.deepEqual(posted[0].fields, { role: "assistant", messageId: "dsh-run-1-1" });
  assert.deepEqual(posted[2].fields.message, { role: "assistant", content: [{ type: "text", text: "完成" }] });
  // 走的就是宿主事件入口那条通路：URL 与 bearer 由既有实现拼，DSH 入口只复用不重写。
  assert.equal(posted[0].bridge.url, "http://127.0.0.1:9");
  assert.equal(posted[0].bridge.token, "t".repeat(64));
});

test("宿主事件入口投递失败时响亮失败，不静默当成「模型没说话」", async () => {
  const adapter = {
    name: "dsh",
    contractVersion: 1,
    capabilities: ["events", "run"],
    project: (raw) => ({ event: "message_delta", payload: raw }),
    async run(request, emit) {
      emit({ event: "message_start", payload: { type: "status", phase: "turn_start", turn: 1 } });
    },
  };
  const host = createDshRuntime({
    adapter,
    postEvent: async () => {
      throw new BridgeFailure("宿主事件入口不可达");
    },
    emit: () => {},
    exit: () => {},
  });
  // 反例：投递失败若被吞掉，本轮会以「模型没说话」收场——回复送不到用户手里比失败更糟。
  await assert.rejects(
    () => host.handleLine(JSON.stringify({ prompt: "hi", runId: "run-1", bridgeURL: "http://127.0.0.1:9", bridgeToken: "t".repeat(64) })),
    /宿主事件入口不可达/,
  );
});
