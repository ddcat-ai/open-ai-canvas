// adapter 注册表：声明的 capability 必须有实现，否则注册时抛错
// （照 Orca StructuredAgentRegistry 的声明↔实现一致性校验）。
//
// 校验分三段：
//   契约面  name / contractVersion / project —— 照 contract.go 的 Adapter 接口，
//           任何 adapter 都必须具备，不靠声明。
//   声明面  capabilities 里每一项都要有对应实现，声明了没实现就抛错：
//           events → adapter.project   原生事件 → 契约事件
//           run    → adapter.run       执行钩子（不属于契约面，缺省=只声明未实现）
//           tools  → adapter.tools     工具描述（本轮无 adapter 声明，由 MCP server 提供）
//   执行位  execution 声明 adapter 在哪里执行（见 EXECUTIONS）：缺省归一化成 local，
//           未知取值抛错，container 必须声明 run（起容器后靠执行钩子入内执行）。
//
// run 的两种执行形态由宿主按返回值分派：
//   返回可迭代的原生事件序列 → 宿主逐条 project 后写出；
//   返回 Promise             → adapter 自己投影，并通过 emit(contractEvent) 写出。

// 与 backend/internal/agent/contract/contract.go 的 ContractVersion 对齐。
export const CONTRACT_VERSION = 1;

export const CAPABILITIES = ["events", "run", "tools"];

// execution 声明 adapter 的执行位：local（默认，直接在宿主执行）|
// container（经 ContainerDriver 起容器再入内执行）。
export const EXECUTIONS = ["local", "container"];

const DEFAULT_EXECUTION = "local";

const IMPLEMENTATIONS = {
  events: (adapter) => typeof adapter.project === "function",
  run: (adapter) => typeof adapter.run === "function",
  tools: (adapter) => typeof adapter.tools === "function",
};

// normalizeExecution 把缺省（undefined）的 execution 归一化成 local；其余取值原样返回，
// 是否合法由 registerAdapter 判定（null / 空串 / 未知值都算「声明了但不认识」）。
function normalizeExecution(adapter) {
  return adapter.execution === undefined ? DEFAULT_EXECUTION : adapter.execution;
}

// createRegistry 返回一个空的 name → adapter 注册表。
export function createRegistry() {
  return new Map();
}

// registerAdapter 校验后登记 adapter；声明与实现不一致时抛错且不登记。
export function registerAdapter(registry, adapter) {
  if (!adapter || typeof adapter.name !== "string" || adapter.name === "") {
    throw new Error("adapter must declare a name");
  }
  if (adapter.contractVersion !== CONTRACT_VERSION) {
    throw new Error(`adapter ${adapter.name} must implement contract version ${CONTRACT_VERSION}`);
  }
  if (typeof adapter.project !== "function") {
    throw new Error(`adapter ${adapter.name} must implement project`);
  }
  const declared = adapter.capabilities ?? [];
  if (!Array.isArray(declared)) {
    throw new Error(`adapter ${adapter.name} must declare capabilities as an array`);
  }
  for (const capability of declared) {
    if (!CAPABILITIES.includes(capability)) {
      throw new Error(`adapter ${adapter.name} declares unknown capability ${capability}`);
    }
    if (!IMPLEMENTATIONS[capability](adapter)) {
      throw new Error(`adapter "${adapter.name}" declares capability "${capability}" but does not implement it`);
    }
  }
  // 执行位校验放在声明面之后：container 的前置条件是「声明了 run」，而声明面已保证
  // 声明了 run 就有 run 实现，这里只查声明。
  const execution = normalizeExecution(adapter);
  if (!EXECUTIONS.includes(execution)) {
    throw new Error(`adapter "${adapter.name}" declares unknown execution "${execution}"`);
  }
  if (execution === "container" && !declared.includes("run")) {
    throw new Error(`adapter "${adapter.name}" declares execution "container" but does not declare capability "run"`);
  }
  // 归一化写回登记对象：resolveAdapter 按引用返回同一个对象（既有调用方按引用比较），
  // 所以缺省 execution 必须在登记时落成 local，调用方不用自己判空。
  // 校验失败时不会走到这里，被拒绝的 adapter 保持原样。
  adapter.execution = execution;
  registry.set(adapter.name, adapter);
}

// resolveAdapter 取回已登记的 adapter；未登记时抛错，由宿主转成 runtime_error。
export function resolveAdapter(registry, name) {
  const adapter = registry.get(name);
  if (!adapter) {
    throw new Error(`unknown adapter: ${name}`);
  }
  // registerAdapter 登记时已归一化；直接写进 Map（未经 registerAdapter）的条目在这里补齐，
  // 保证调用方拿到的 execution 一定不是 undefined。
  adapter.execution = normalizeExecution(adapter);
  return adapter;
}

// listAdapters 返回排序后的名称数组，保证多次调用结果一致。
export function listAdapters(registry) {
  return [...registry.keys()].sort();
}
