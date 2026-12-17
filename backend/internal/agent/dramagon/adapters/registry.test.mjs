// adapter 注册表 execution 执行位验收：node --test。
//
// 全部纯 JS：不 spawn 任何进程、不依赖 Go 侧。container 的起容器逻辑在
// backend/internal/agent/dramagon/container_driver.go（ContainerDriver），
// 这里只校验注册表把执行位声明收严：未知取值拒绝、container 必须声明 run、
// 缺省归一化成 local，且既有 capability / 契约面校验不回归。
//
// 断言对象是真实的 registerAdapter / resolveAdapter（从 ./registry.mjs import），
// 不在测试里重新实现一遍注册逻辑。

import test from "node:test";
import assert from "node:assert/strict";

import { EXECUTIONS, createRegistry, listAdapters, registerAdapter, resolveAdapter } from "./registry.mjs";

// 完整 adapter 工厂：默认声明 events + run 并给出实现；execution 只在显式传入时挂上，
// 不传即「缺省」（用例 1 依赖这个前置）。
function makeAdapter(name, execution) {
  const adapter = {
    name,
    contractVersion: 1,
    capabilities: ["events", "run"],
    project: () => null,
    run: () => [],
  };
  if (execution !== undefined) adapter.execution = execution;
  return adapter;
}

test("EXECUTIONS 只含 local 与 container", () => {
  assert.deepEqual(EXECUTIONS, ["local", "container"]);
  assert.equal(EXECUTIONS.length, 2, "不新增执行位取值");
});

// 反例（用例 1）：实现若把缺省 execution 留成 undefined（不归一化），下面
// 「resolveAdapter 返回 execution === local」就会失败，调用方又得自己判空。
test("缺省 execution 登记成功并归一化成 local", () => {
  const registry = createRegistry();
  const adapter = makeAdapter("local-default");
  assert.equal(adapter.execution, undefined, "前置：待登记的 adapter 不带 execution");

  registerAdapter(registry, adapter);

  const resolved = resolveAdapter(registry, "local-default");
  assert.equal(resolved.execution, "local", "缺省 execution 必须归一化成 local");
  assert.deepEqual(listAdapters(registry), ["local-default"]);
});

test("显式 container 登记成功并原样保留", () => {
  const registry = createRegistry();
  registerAdapter(registry, makeAdapter("boxed", "container"));

  assert.equal(resolveAdapter(registry, "boxed").execution, "container");
  assert.deepEqual(listAdapters(registry), ["boxed"]);
});

// 反例（用例 3）：实现若不校验未知 execution，下面 assert.throws 就不会抛错，
// 宿主会在执行期才撞上「不认识执行位」——把注册期能发现的错误推到运行期。
test("未知 execution 抛错且不登记", () => {
  const registry = createRegistry();
  const adapter = makeAdapter("vm", "vm");

  assert.throws(
    () => registerAdapter(registry, adapter),
    (error) =>
      error instanceof Error && error.message.includes("vm") && error.message.includes("unknown execution"),
    "错误信息必须同时含 adapter 名与 unknown execution",
  );
  assert.deepEqual(listAdapters(registry), [], "校验失败不得登记");
  assert.equal(adapter.execution, "vm", "被拒绝的 adapter 不被写回");
});

test("container 执行位必须声明 run", () => {
  const registry = createRegistry();
  const noRun = {
    name: "boxed-norun",
    contractVersion: 1,
    execution: "container",
    capabilities: ["events"],
    project: () => null,
  };

  assert.throws(
    () => registerAdapter(registry, noRun),
    (error) => error instanceof Error && error.message.includes("boxed-norun") && error.message.includes("container"),
    "错误信息必须同时含 adapter 名与 container",
  );
  assert.deepEqual(listAdapters(registry), [], "校验失败不得登记");

  // 反例对照：同样没有 run，但走 local 可以登记（local 不需要入内执行的钩子）。
  registerAdapter(registry, { ...noRun, name: "local-norun", execution: "local" });
  assert.equal(resolveAdapter(registry, "local-norun").execution, "local");
});

test("既有校验不回归：声明无实现 / 契约版本 / 未知 capability", () => {
  const registry = createRegistry();

  assert.throws(
    () => registerAdapter(registry, { name: "half", contractVersion: 1, capabilities: ["run"], project: () => null }),
    /declares capability/,
  );
  assert.throws(
    () => registerAdapter(registry, { name: "old", contractVersion: 2, capabilities: [], project: () => null }),
    /contract version 1/,
  );
  assert.throws(
    () =>
      registerAdapter(registry, {
        name: "typo",
        contractVersion: 1,
        capabilities: ["telepathy"],
        project: () => null,
      }),
    /unknown capability/,
  );
  assert.deepEqual(listAdapters(registry), [], "三类校验失败都不得登记");
});

test("local 路径不回归：project / run 函数引用与注册时同一个", () => {
  const registry = createRegistry();
  const adapter = makeAdapter("same-refs");
  // 先抓住注册前的函数引用，才能证明登记/解析过程没有包装或代理既有钩子。
  const project = adapter.project;
  const run = adapter.run;

  registerAdapter(registry, adapter);
  const resolved = resolveAdapter(registry, "same-refs");

  assert.strictEqual(resolved, adapter, "resolveAdapter 必须按引用返回登记对象");
  assert.strictEqual(resolved.project, project);
  assert.strictEqual(resolved.run, run);
  assert.deepEqual(resolved.capabilities, ["events", "run"], "归一化只补 execution，不改声明面");
  assert.equal(resolved.execution, "local");
});

test("listAdapters 返回字典序且多次调用一致", () => {
  const registry = createRegistry();
  for (const name of ["zeta", "alpha", "mid"]) {
    registerAdapter(registry, makeAdapter(name));
  }

  const first = listAdapters(registry);
  assert.deepEqual(first, ["alpha", "mid", "zeta"]);
  assert.deepEqual(listAdapters(registry), first, "多次调用结果一致");
  // 返回形态是名称数组（runtime.mjs 等调用方依赖它），不是 {name, execution} 对象数组。
  assert.ok(
    first.every((entry) => typeof entry === "string"),
    "listAdapters 必须返回名称数组",
  );
});
