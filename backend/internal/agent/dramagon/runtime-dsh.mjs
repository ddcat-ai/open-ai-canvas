// DSH 执行体入口：adapter 优先的宿主 + 宿主事件入口的投递面。
//
// 与 runtime.mjs 的分发差别只有一处：请求点了名 adapter 时先跑它，而不是先走桥环。
// 桥优先是既定设计（桥在时直连会绕过计费切面与工具治理），所以既有入口的分发
// 优先级一个字都不改——第二执行体靠这个新入口实现，不是「同一 runtime 换 adapter」。
//
// 未点名 adapter 时行为与今天逐字不变：仍然桥环。
//
// 治理面不变：DSH 的模型流量走影策系统渠道代理、工具走 MCP 声明通道，两条都在
// Go 侧（计费切面与工具闸），与桥环等价——DSH 不直连上游。
//
// 事件面（D-30）：adapter 投影出的契约事件经**宿主事件入口**（桥回调面那条 HTTP 通路）
// 投递到 Go 侧，URL、鉴权头与载荷形状照既有实现逐字对齐（复用 runtime.mjs 的
// postBridgeEvent）；不扩 ReadOutput 的 stdout 语义——那是控制语义，不是事件流。
//
// stdout 事件形状与 runtime.mjs 相同（{event, message?, payload?}）：Go 侧
// ReadOutput 按同一份契约读。

import { createInterface } from "node:readline";
import { pathToFileURL } from "node:url";

import { dshAdapter, dshEntryEvents } from "./adapters/dsh.mjs";
import { createRegistry, registerAdapter } from "./adapters/registry.mjs";
import { BridgeFailure } from "./bridge-loop.mjs";
import { bridgeOf, createRuntimeHost, postBridgeEvent } from "./runtime.mjs";

function messageOf(error) {
  return error instanceof Error ? error.message : String(error);
}

// stdout 事件写出（宿主默认面；测试经 createDshRuntime 注入收集器，不污染真实 stdout）。
function emit(event, payload = {}) {
  process.stdout.write(`${JSON.stringify({ event, ...payload })}\n`);
}

// entryAdapter 把 dsh adapter 包一层：契约事件照旧写 stdout（协议层诊断面），同时收集起来；
// 适配器跑完后按顺序投到宿主事件入口（桥环那条投递通路）。
//
// 为什么跑完才投：宿主事件入口的投递是异步的（要等 Go 侧应答），而 adapter 的事件回调是
// 同步的。跑完后统一按序投递，既保序（Go 侧时间线顺序不变），又保证「投递失败」发生在
// settled 之后、进程退出之前——回灌面断了必须响亮失败，不能让本轮以「模型没说话」收场。
function entryAdapter(inner, postEvent) {
  return {
    name: inner.name,
    contractVersion: inner.contractVersion,
    capabilities: inner.capabilities,
    project: inner.project,
    async run(request, emit) {
      const collected = [];
      const result = await inner.run(request, (projected) => {
        collected.push(projected);
        emit(projected);
      });
      const bridge = bridgeOf(request);
      if (!bridge) return result;
      for (const entry of dshEntryEvents(collected, { runId: request.runId })) {
        await postEvent(bridge, entry.type, entry.fields);
      }
      return result;
    },
  };
}

// createDshRuntime 是 DSH 入口的具名装配面：同一段分发逻辑，adapter 优先。
// adapter 与 postEvent 可注入（测试用假 adapter 与收集器驱动同一段投递逻辑）；
// 注入 registry 的调用方自带 adapter（那条路不做投递包装，registry 原样生效）。
export function createDshRuntime(options = {}) {
  const inner = options.adapter ?? dshAdapter;
  const postEvent = options.postEvent ?? postBridgeEvent;
  const registry =
    options.registry ??
    (() => {
      const created = createRegistry();
      registerAdapter(created, entryAdapter(inner, postEvent));
      return created;
    })();
  return createRuntimeHost({ ...options, registry, preferAdapter: true });
}

async function main() {
  const { handleLine } = createDshRuntime();
  const lines = createInterface({ input: process.stdin, crlfDelay: Infinity });
  for await (const line of lines) {
    if (line.trim() === "") continue;
    try {
      await handleLine(line);
    } catch (error) {
      // 宿主事件入口投递失败 = 回灌面断了：响亮失败（bridge_error），不发 settled。
      // 其余异常按运行时错误收场（照桥环形态的同一判据）。
      emit(error instanceof BridgeFailure ? "bridge_error" : "runtime_error", { message: messageOf(error) });
      process.exitCode = 1;
      return;
    }
  }
}

// 直接执行才读 stdin；被测试 import 时保持无副作用（判定照 runtime.mjs）。
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main().catch((error) => {
    emit("runtime_error", { message: messageOf(error) });
    process.exitCode = 1;
  });
}
