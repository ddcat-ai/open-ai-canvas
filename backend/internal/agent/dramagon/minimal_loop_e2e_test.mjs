// 票 01-07 票面判据 `TestDSHMinimalLoop` 的 Node 形态落地（G-01-5）。
//
// 背景：票面判据写的是 `go test -count=1 -v -tags e2e -run TestDSHMinimalLoop
// ./internal/agent/...`，但该测试文件从未创建，独立验收据此判 01-07 FAILED。
// 本文件补上这条最小回路的可执行判据。形态选择（.mjs 而不是 Go）的理由：
//   1. 这条链路的可注入测试面在 Node 侧——dsh adapter 的 createDshAdapter({spawn, env})
//      支持注入假 spawn；Go 侧没有等价的注入点。
//   2. 「Go 拉起骨架」一段已被覆盖：basic.test.mjs 的子进程用例真跑
//      node runtime.mjs，cloud_agent_run_config_wiring_test.go 覆盖 Go 侧装配。
//   3. 同形态的 Go 入口见同目录 minimal_loop_e2e_test.go（//go:build e2e），
//      票面那条命令现在能解析到测试并真正执行/按环境门跳过。
//
// 测什么：「Go 拉起骨架 → 骨架按 adapter=dsh 拉起 dsh → 事件回灌」这条链，
// 不含真实模型流量（渠道代理 + MCP 需要后端与密钥，属更上层验收）。
//
// 环境门（文件头检测 process.env.YINGCE_DSH_E2E）：
//   - 未设置：真实 dsh 用例逐个 t.skip（本机/CI 自动跳过），但注入式最小回路
//     照常执行并做真断言——本文件在无 dsh 环境也有真测试在跑，不出现 "0 passes"。
//   - 设置为 1（或 true）：真实骨架子进程用例真跑，需要 dsh ≥0.2.2-rc.5 +
//     Node ≥24 + YINGCE_API_KEY。已知 Node 22 下 launcher 静默空转，dsh adapter
//     的硬化会把它转成 runtime_error（不挂死、不空转判成功），用例按终局事件判定。
//
// 子进程纪律：每个用例的骨架进程在 close 时正常收尾；60s 守护计时器到点强杀
// 进程树（Windows taskkill /T，POSIX 进程组 SIGKILL），测试结束不留孤儿。

import test from "node:test";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { EventEmitter } from "node:events";
import { Readable } from "node:stream";

import { createDshAdapter } from "./adapters/dsh.mjs";

const runtimePath = join(dirname(fileURLToPath(import.meta.url)), "runtime.mjs");

// 环境门：YINGCE_DSH_E2E=1（或 true）启用真实 dsh 子进程用例。
const rawGate = (process.env.YINGCE_DSH_E2E ?? "").trim().toLowerCase();
const E2E_ENABLED = rawGate === "1" || rawGate === "true";
const SKIP_REASON = "需要 dsh ≥0.2.2-rc.5 + Node ≥24 + YINGCE_API_KEY；设 YINGCE_DSH_E2E=1 启用";

// 终局事件：整条链必须在时限内给出其中之一，否则视为挂死。
function terminalOf(events) {
  return {
    settled: events.filter((event) => event.event === "settled"),
    runtimeError: events.filter((event) => event.event === "runtime_error"),
  };
}

// 强杀进程树：骨架被杀时它的 dsh 子进程不能留下来。
function killTree(child) {
  if (process.platform === "win32") {
    if (!child.pid) return;
    try {
      spawn("taskkill", ["/pid", String(child.pid), "/T", "/F"], { stdio: "ignore" });
    } catch {
      try {
        child.kill("SIGKILL");
      } catch {
        // 进程已退出，无需处理。
      }
    }
    return;
  }
  try {
    if (child.pid) process.kill(-child.pid, "SIGKILL");
  } catch {
    try {
      child.kill("SIGKILL");
    } catch {
      // 进程已退出，无需处理。
    }
  }
}

// 拉起真实骨架进程，喂一行请求，收集 stdout 的 JSONL 事件直到进程退出。
// timeoutMs 到点强杀进程树并 reject（用例判挂死失败）；正常路径不触发。
function runRuntimeDsh(request, { envOverrides = {}, timeoutMs = 60000 } = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(process.execPath, [runtimePath], {
      stdio: ["pipe", "pipe", "inherit"],
      // POSIX 下让骨架带独立进程组，守护计时器能整组收割。
      detached: process.platform !== "win32",
      env: { ...process.env, ...envOverrides },
    });
    let stdout = "";
    let finished = false;
    const timer = setTimeout(() => {
      if (finished) return;
      finished = true;
      killTree(child);
      reject(new Error(`骨架 ${timeoutMs}ms 内未给出终局事件（挂死），已强杀进程树`));
    }, timeoutMs);
    child.stdout.setEncoding("utf8");
    child.stdout.on("data", (chunk) => {
      stdout += chunk;
    });
    child.on("error", (error) => {
      if (finished) return;
      finished = true;
      clearTimeout(timer);
      reject(error);
    });
    child.on("close", (code) => {
      if (finished) return;
      finished = true;
      clearTimeout(timer);
      const events = stdout
        .split("\n")
        .filter((line) => line.trim() !== "")
        .map((line) => JSON.parse(line));
      resolve({ code, events });
    });
    child.stdin.write(`${JSON.stringify(request)}\n`);
    child.stdin.end();
  });
}

// 环境门未启用时也要有真断言：import createDshAdapter 注入假 spawn，把
// 「run → NDJSON 翻译 → settled」最小回路完整走一遍并断言事件序列。
// 这条不依赖 dsh 与 Node 版本，恒真跑。
test("注入假 spawn 的最小回路：run → 事件翻译 → settled（不依赖 dsh）", async () => {
  const calls = [];
  const nativeLines = [
    JSON.stringify({ type: "session", sessionId: "session-e2e", cwd: "/repo" }),
    JSON.stringify({ type: "status", phase: "turn_start", turn: 1 }),
    JSON.stringify({ type: "text", text: "第一段" }),
    JSON.stringify({ type: "tool_call", callId: "call-1", tool: "bash", input: { command: "ls" } }),
    JSON.stringify({ type: "text", text: "第二段" }),
    JSON.stringify({ type: "status", phase: "turn_end", turn: 1 }),
    JSON.stringify({ type: "final", sessionId: "session-e2e", reason: { kind: "completed" }, text: "第二段" }),
  ];
  const fakeSpawn = (command, args, options) => {
    calls.push({ command, args, options });
    const child = new EventEmitter();
    child.stdout = Readable.from(nativeLines.map((line) => `${line}\n`));
    child.stderr = Readable.from([]);
    setImmediate(() => child.emit("close", 0));
    return child;
  };

  const adapter = createDshAdapter({ spawn: fakeSpawn, env: {} });
  const events = [];
  await adapter.run(
    { adapter: "dsh", runtime: "dramagon", prompt: "最小回路" },
    (event) => events.push(event),
  );

  // spawn 链路：dsh --profile yingce --json <prompt>，stdin 必须被 ignore。
  assert.equal(calls.length, 1);
  assert.equal(calls[0].command, "dsh");
  assert.deepEqual(calls[0].args, ["--profile", "yingce", "--json", "最小回路"]);
  assert.deepEqual(calls[0].options.stdio, ["ignore", "pipe", "pipe"]);

  // 事件序列：session → status 翻译 → text 增量（tool_call 不投影）→ final → settled。
  assert.deepEqual(
    events.map((event) => event.event),
    ["session_snapshot", "message_start", "message_delta", "message_delta", "message_end", "settled"],
  );
  // settled 来自 final 投影本身，不得再补第二条。
  assert.equal(events.filter((event) => event.event === "settled").length, 1);
  assert.equal(events[0].payload.sessionId, "session-e2e");
});

// 真实链路用例 1：骨架解析 adapter=dsh → dsh adapter spawn dsh → 事件回灌 → 终局。
// 判据：60s 内给出 settled 或 runtime_error（不挂死）；两者不得同时出现；
// settled 收尾时链上必有投影事件（空转判成功已被 adapter 硬化挡住，这里守住回灌面）。
test("真实骨架：adapter=dsh 拉起 dsh 并回灌终局事件（60s 不挂死）", async (t) => {
  if (!E2E_ENABLED) {
    t.skip(SKIP_REASON);
    return;
  }
  const { code, events } = await runRuntimeDsh({
    adapter: "dsh",
    runtime: "dramagon",
    prompt: "用一句话说明你是谁",
  });
  const kinds = events.map((event) => event.event);
  const { settled, runtimeError } = terminalOf(events);

  assert.ok(settled.length + runtimeError.length >= 1, `必须以 settled 或 runtime_error 收尾: ${JSON.stringify(kinds)}`);
  assert.ok(!(settled.length >= 1 && runtimeError.length >= 1), "settled 与 runtime_error 不得同时出现");
  if (settled.length >= 1) {
    assert.ok(
      events.some((event) => ["session_snapshot", "message_start", "message_delta", "message_end"].includes(event.event)),
      `settled 收尾时链上应有投影事件: ${JSON.stringify(kinds)}`,
    );
  } else {
    assert.notEqual(runtimeError[0].message, "", "runtime_error 必须带 message");
  }
  assert.notEqual(code, null, "骨架进程应自行退出（不被信号终止）");
});

// 真实链路用例 2：dsh 不存在（子进程 PATH 置空 → 真实 ENOENT，假 spawn 覆盖不到的路径）
// → 骨架必须回 runtime_error 且含 spawn failed，绝不补 settled。
test("真实骨架：dsh 不存在（ENOENT）→ runtime_error 含 spawn failed", async (t) => {
  if (!E2E_ENABLED) {
    t.skip(SKIP_REASON);
    return;
  }
  const { events } = await runRuntimeDsh(
    { adapter: "dsh", runtime: "dramagon", prompt: "hi" },
    { envOverrides: { PATH: "", PATHEXT: "" } },
  );
  const { settled, runtimeError } = terminalOf(events);
  assert.equal(runtimeError.length, 1, `events: ${JSON.stringify(events)}`);
  assert.match(runtimeError[0].message, /spawn failed/);
  assert.equal(settled.length, 0, "spawn 失败不得补 settled");
});
