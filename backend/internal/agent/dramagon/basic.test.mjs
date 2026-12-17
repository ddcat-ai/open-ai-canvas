// Dramagon runtime 的协议层验收：node --test。
//
// 关注点只有一个——Go 侧 backend/internal/agent/runtime/runtime.go 的 ReadOutput
// 能否正确消费 runtime 的 stdout：settled → nil；runtime_error / bridge_error → error；
// approval_wait → 识别但不当作错误。
//
// 反例（Go 侧判定）：runtime 若只发 progress 就退出、从不发 settled，
// ReadOutput 会返回 "agent runtime closed before settled: unexpected EOF"，
// 整轮运行被判失败。所以每个成功用例都必须断言终局事件真的出现了。
//
// adapter 注册表里只有 dsh（拉起真实 CLI）。子进程用例在没装 dsh 的机器上会回
// runtime_error，装了则走真实执行——两条路径都给出终局事件，断言按终局判定；
// 确定性的 settled 断言走进程内注入（createRuntimeHost + 假 adapter），
// 不依赖本机装没装 dsh。

import test from "node:test";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { createRuntimeHost } from "./runtime.mjs";
import { createRegistry, registerAdapter } from "./adapters/registry.mjs";

const runtimePath = join(dirname(fileURLToPath(import.meta.url)), "runtime.mjs");

// 喂若干行 JSONL 给 runtime，收集 stdout 的 JSONL 事件。
function runRuntime(lines) {
  return new Promise((resolve, reject) => {
    const child = spawn(process.execPath, [runtimePath], { stdio: ["pipe", "pipe", "inherit"] });
    let stdout = "";
    child.stdout.setEncoding("utf8");
    child.stdout.on("data", (chunk) => {
      stdout += chunk;
    });
    child.on("error", reject);
    child.on("close", (code) => {
      const events = stdout
        .split("\n")
        .filter((line) => line.trim() !== "")
        .map((line) => JSON.parse(line));
      resolve({ code, events });
    });
    for (const line of lines) child.stdin.write(`${line}\n`);
    child.stdin.end();
  });
}

// 一条合法 ProcessRequest 形状的请求（字段名照 Go 侧 ProcessRequest 的 json tag）。
function processRequest(overrides = {}) {
  return JSON.stringify({
    bridgeURL: "http://127.0.0.1:1",
    bridgeToken: "t".repeat(64),
    prompt: "hello",
    systemPrompt: "",
    tools: [{ name: "canvas_apply_ops" }],
    model: { id: "m" },
    ...overrides,
  });
}

// 桥齐备（bridgeURL + bridgeToken + model.id）时宿主走桥回调环，adapter 分发面只在
// 无桥的独立运行形态下可达。adapter 相关用例必须显式去掉桥与模型，否则测到的是桥环
// 而不是注册表分发（JSON.stringify 会丢掉 undefined 键）。
function adapterRequest(overrides = {}) {
  return processRequest({ bridgeURL: undefined, bridgeToken: undefined, model: undefined, ...overrides });
}

function eventsOfKind(events, kind) {
  return events.filter((event) => event.event === kind);
}

test("畸形 JSON 输出 runtime_error 且带 message", async () => {
  const { code, events } = await runRuntime(["{not json"]);
  const errors = eventsOfKind(events, "runtime_error");
  assert.equal(errors.length, 1, `events: ${JSON.stringify(events)}`);
  assert.equal(typeof errors[0].message, "string");
  assert.notEqual(errors[0].message, "");
  assert.equal(eventsOfKind(events, "settled").length, 0);
  assert.equal(code, 1);
});

test("非对象输入输出 runtime_error", async () => {
  const { events } = await runRuntime(["[1,2,3]"]);
  const errors = eventsOfKind(events, "runtime_error");
  assert.equal(errors.length, 1);
  assert.match(errors[0].message, /must be a JSON object/);
});

// 确定性成功路径：注册表注入假 local adapter，宿主把原生事件逐条 project 后写出。
// 子进程用例的 adapter 只有 dsh（真实 CLI），settled 与否取决于本机装没装 dsh，
// 所以「投影 → 写出」这段确定性行为在进程内断言。
test("宿主分发：adapter.run 的原生事件经 project 写成契约事件", async () => {
  const registry = createRegistry();
  registerAdapter(registry, {
    name: "fake",
    contractVersion: 1,
    capabilities: ["events", "run"],
    project(raw) {
      if (raw.type === "settled") {
        return { event: "settled", contextUsage: null, sessionFile: "", entries: 0 };
      }
      return null;
    },
    run: () => [{ type: "settled" }],
  });
  const events = [];
  const host = createRuntimeHost({
    registry,
    emit: (event, payload = {}) => events.push({ event, ...payload }),
    exit: () => {},
  });

  await host.handleLine(adapterRequest({ adapter: "fake" }));

  assert.equal(eventsOfKind(events, "settled").length, 1, `events: ${JSON.stringify(events)}`);
  assert.equal(eventsOfKind(events, "runtime_error").length, 0);
});

// dsh 是注册表里的真实 adapter（spawn dsh 进程）：子进程用例只断言「注册表能按
// name 解析出 adapter 并给出终局事件」，不依赖本机是否装了可用的 dsh —— 装了会走
// 真实执行并回 settled，没装则 spawn 失败回 runtime_error，两条路径都不该让解析
// 本身失败。缺省（不带 adapter 字段）落到 DEFAULT_ADAPTER（dsh），同样按终局判定。
test("adapter 注册表按 name 解析（缺省与显式 dsh 都给出终局事件）", async () => {
  for (const request of [adapterRequest(), adapterRequest({ adapter: "dsh" })]) {
    const { code, events } = await runRuntime([request]);
    const kinds = new Set(events.map((event) => event.event));
    assert.ok(
      kinds.has("settled") || kinds.has("runtime_error"),
      `应给出终局事件，实际: ${[...kinds].join(",")}`,
    );
    for (const event of events) {
      assert.doesNotMatch(
        String(event.message ?? ""),
        /unknown Agent runtime adapter/,
        `已登记的 adapter 不得被注册表拒绝: ${JSON.stringify(events)}`,
      );
    }
    assert.notEqual(code, null);
  }

  // 未注册的名字：注册表解析失败。
  const unknown = await runRuntime([adapterRequest({ adapter: "nope" })]);
  const unknownErrors = eventsOfKind(unknown.events, "runtime_error");
  assert.equal(unknownErrors.length, 1);
  assert.match(unknownErrors[0].message, /unknown Agent runtime adapter: nope/);
  assert.equal(eventsOfKind(unknown.events, "settled").length, 0);
});

// Go 侧用 runtime 选实现（拉起哪个入口文件），宿主用 adapter 选内部 adapter；
// 两个命名空间不能互相解释：runtime: "dramagon" 落到宿主里必须仍是默认 adapter
//（dsh），绝不能把 runtime 名当成 adapter 名去解析。
test("runtime 字段不参与 adapter 解析", async () => {
  const { events } = await runRuntime([adapterRequest({ runtime: "dramagon" })]);
  for (const event of events) {
    assert.doesNotMatch(
      String(event.message ?? ""),
      /adapter: dramagon/,
      `runtime 名不得被当成 adapter 名解析: ${JSON.stringify(events)}`,
    );
  }
  const kinds = new Set(events.map((event) => event.event));
  assert.ok(
    kinds.has("settled") || kinds.has("runtime_error"),
    `应给出终局事件，实际: ${[...kinds].join(",")}`,
  );
});

test("多条 JSONL 请求逐行应答", async () => {
  const { events } = await runRuntime(["{not json", adapterRequest({ adapter: "nope" })]);
  assert.equal(eventsOfKind(events, "runtime_error").length, 2, `events: ${JSON.stringify(events)}`);
  assert.equal(eventsOfKind(events, "settled").length, 0);
});

// 反例：没有 settled 的应答（未知 adapter / 畸形输入）会让 Go 侧
// ReadOutput 返回错误——上面用例已经断言这些路径 eventsOfKind(settled) 为 0。
test("缺 settled 的应答必然让 Go 侧判失败", async () => {
  for (const line of ["{not json", adapterRequest({ adapter: "nope" })]) {
    const { events } = await runRuntime([line]);
    assert.equal(eventsOfKind(events, "settled").length, 0, `line: ${line}`);
    assert.ok(eventsOfKind(events, "runtime_error").length > 0, `line: ${line}`);
  }
});

// G-01-6：宿主必须对 container 执行位响亮报错。registry 接受 container 声明
//（起容器入内执行是 ContainerDriver 的事），但宿主只实现了 local——若这里静默
// 按 local 跑，声明就变成了无声撕掉隔离边界。用进程内 createRuntimeHost 驱动
// 同一段分发逻辑（自建注册表才能登记 container adapter；内置 dsh 是 local）。
test("container 执行位经宿主运行响亮报 runtime_error，不静默按 local 跑", async () => {
  const registry = createRegistry();
  let ran = false;
  registerAdapter(registry, {
    name: "boxed",
    contractVersion: 1,
    execution: "container",
    capabilities: ["events", "run"],
    project: () => null,
    run: () => {
      ran = true;
      return [];
    },
  });
  const events = [];
  const host = createRuntimeHost({
    registry,
    emit: (event, payload = {}) => events.push({ event, ...payload }),
    exit: () => {},
  });

  await host.handleLine(adapterRequest({ adapter: "boxed" }));

  const errors = eventsOfKind(events, "runtime_error");
  assert.equal(errors.length, 1, `events: ${JSON.stringify(events)}`);
  assert.match(
    errors[0].message,
    /execution "container" is declared but this runtime host only supports "local"/,
  );
  assert.equal(ran, false, "container 声明不得静默降级成 local 执行");
  assert.equal(eventsOfKind(events, "settled").length, 0);
});
