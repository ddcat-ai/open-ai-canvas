// 02-14：Agent 运行时管理台（前端）——执行 Agent 选项来源切换 + 侧栏三闸。
//
// 判据分工：纯函数（解析 / 可选集合 / runConfig 映射 / 三闸判定）在这里跑；
// 页面与面板的接线形态用源码断言钉住（真实交互由浏览器验收）。
// 用 node:test + 相对路径导入：`node --test web/test/agent-runtime-console.test.ts` 与
// `bun test web/test/agent-runtime-console.test.ts` 都能跑（不引 bun:test、不用 @/ 别名）。
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
    agentRuntimeAllowsEntry,
    agentRuntimeDefaultModel,
    agentRuntimeModelScope,
    agentRuntimeRunConfig,
    agentRuntimeStatusMeta,
    filterModelOptionsByAgentScope,
    parseAgentRuntimeList,
    selectableAgentRuntimes,
    sidebarEntryVisible,
    type AgentRuntimeView,
} from "../src/lib/agent-runtime.ts";
import { runtimeState } from "../src/pages/admin/components/agent-runtime-card.tsx";

const SRC_ROOT = fileURLToPath(new URL("../src", import.meta.url));
const readSource = (relative: string) => readFileSync(join(SRC_ROOT, relative), "utf8");

function runtime(overrides: Partial<AgentRuntimeView> = {}): AgentRuntimeView {
    return {
        key: "dsh",
        displayName: "DSH",
        type: "cli",
        integration: "ready",
        adapterKey: "dsh",
        configured: true,
        enabled: true,
        channelId: "CHANNEL_000001",
        defaultModelKey: "glm-5",
        allowedModelKeys: ["glm-5"],
        status: "available",
        reason: "配置齐备，可以执行",
        ...overrides,
    };
}

const builtin = runtime({ key: "dramagon", displayName: "Dramagon", type: "builtin", adapterKey: undefined, entry: "runtime.mjs" });

test("清单解析：形状不对抛可读错误，不当成空清单静默吞掉", () => {
    // 反例：若解析器把坏数据当空清单返回，下面的断言会红——那正是「静默丢弃」的形态。
    assert.throws(() => parseAgentRuntimeList({}), /runtimes/);
    assert.throws(() => parseAgentRuntimeList({ runtimes: [{ displayName: "DSH" }] }), /标识/);
    assert.throws(() => parseAgentRuntimeList({ runtimes: [{ key: "dsh", type: "unknown", integration: "ready", status: "available" }] }), /类型/);
    assert.throws(() => parseAgentRuntimeList({ runtimes: [{ key: "dsh", type: "cli", integration: "ready", status: "unknown" }] }), /可用性状态/);
    const parsed = parseAgentRuntimeList({ runtimes: [builtin, runtime()] });
    assert.equal(parsed.length, 2);
    assert.equal(parsed[0].key, "dramagon");
    assert.equal(parsed[1].allowedModelKeys.length, 1);
});

test("可选执行体只列已启用、依赖齐备且已接入生产路径的", () => {
    const runtimes = [
        builtin,
        runtime({ key: "dsh" }),
        runtime({ key: "codex", integration: "pending", status: "not_integrated" }),
        runtime({ key: "claude-code", enabled: false, status: "disabled" }),
        runtime({ key: "dsh-broken", status: "cli_missing" }),
        runtime({ key: "dsh-old", status: "version_unsupported" }),
        runtime({ key: "dsh-unset", status: "model_unconfigured" }),
    ];
    assert.deepEqual(
        selectableAgentRuntimes(runtimes).map((item) => item.key),
        ["dramagon", "dsh"],
    );
});

test("执行 Agent → runConfig：已接入生产路径的执行体各自切到自己的 runtime；清单里没有就不映射", () => {
    const runtimes = [builtin, runtime({ key: "dsh" })];
    // DSH 是服务端注册表里的第二个 runtime key（自己的入口），不是「同一个 runtime 换 adapter」。
    assert.deepEqual(agentRuntimeRunConfig(runtimes, "dsh"), { runtime: "dsh" });
    assert.deepEqual(agentRuntimeRunConfig(runtimes, "dramagon"), { runtime: "dramagon" });
    // 反例：找不到就返回 undefined，不静默回退到别的执行体。
    assert.equal(agentRuntimeRunConfig(runtimes, "codex"), undefined);
    // 未选执行 Agent（空串）= 不产生 agent 键：模型覆盖仍然独立生效。
    assert.equal(agentRuntimeRunConfig(runtimes, ""), undefined);
});

test("尚未生产化的候选执行体仍走内置宿主 + adapter（它还没有自己的 runtime 入口）", () => {
    const runtimes = [builtin, runtime({ key: "codex", adapterKey: "codex", integration: "pending", status: "not_integrated" })];
    assert.deepEqual(agentRuntimeRunConfig(runtimes, "codex"), { runtime: "dramagon", agent: "codex" });
});

test("默认模型取配置里的 default_model_key，并带上它所属的渠道（前端模型 id 需要渠道前缀）", () => {
    const runtimes = [builtin, runtime({ key: "dsh", channelId: "CHANNEL_000001", defaultModelKey: "glm-5" })];
    assert.deepEqual(agentRuntimeDefaultModel(runtimes, "dsh"), { modelKey: "glm-5", channelId: "CHANNEL_000001" });
    // 没选执行 Agent / 清单里没有 → 空，不硬塞默认模型。
    assert.deepEqual(agentRuntimeDefaultModel(runtimes, ""), { modelKey: "", channelId: "" });
    assert.deepEqual(agentRuntimeDefaultModel(runtimes, "codex"), { modelKey: "", channelId: "" });
});

test("可用性状态各有可读标签：没接 / 没装 / 版本不满足 / 没配模型 / 已停用分得开", () => {
    assert.equal(agentRuntimeStatusMeta("available").label, "可用");
    assert.equal(agentRuntimeStatusMeta("cli_missing").label, "CLI 未安装");
    assert.equal(agentRuntimeStatusMeta("version_unsupported").label, "版本不满足");
    assert.equal(agentRuntimeStatusMeta("not_integrated").label, "适配器未接入");
    assert.equal(agentRuntimeStatusMeta("model_unconfigured").label, "未配置模型");
    assert.equal(agentRuntimeStatusMeta("disabled").label, "已停用");
});

test("侧栏三闸：档位关、运行期关、执行 Agent 不可用 → 入口都不出现", () => {
    const disabled = [runtime({ key: "dramagon", type: "builtin", adapterKey: undefined, enabled: false, status: "disabled" })];
    const healthy = [builtin];
    assert.equal(sidebarEntryVisible({ moduleEnabled: false, featureEnabled: true }), false, "被关域的条目不出现");
    assert.equal(sidebarEntryVisible({ moduleEnabled: true, featureEnabled: false }), false, "运行期关掉的条目不出现");
    assert.equal(sidebarEntryVisible({ moduleEnabled: true, featureEnabled: true, agentKey: "dramagon", runtimes: disabled }), false, "对应执行 Agent 停用的条目不出现");
    assert.equal(sidebarEntryVisible({ moduleEnabled: true, featureEnabled: true, agentKey: "dramagon", runtimes: healthy }), true, "三个闸都通过时条目必须出现");
});

test("执行 Agent 闸：配置读不到或尚未配置时放行（退回今天的行为），停用 / 不可用时不放行", () => {
    assert.equal(agentRuntimeAllowsEntry(null, "dramagon"), true, "读不到配置时按今天的行为显示");
    assert.equal(agentRuntimeAllowsEntry([], "dramagon"), true);
    assert.equal(agentRuntimeAllowsEntry([runtime({ key: "dramagon", type: "builtin", adapterKey: undefined, configured: false, enabled: false, status: "model_unconfigured" })], "dramagon"), true, "尚未配置时平台默认链路仍然可用");
    assert.equal(agentRuntimeAllowsEntry([runtime({ key: "dramagon", type: "builtin", adapterKey: undefined, enabled: false, status: "disabled" })], "dramagon"), false, "管理员明确停用后不放行");
    assert.equal(agentRuntimeAllowsEntry([runtime({ key: "dramagon", type: "builtin", adapterKey: undefined, status: "cli_missing" })], "dramagon"), false, "依赖缺失不可用时不放行");
});

test("画布面板的执行 Agent 选项改由管理台配置驱动，不再用前端写死的选项串", () => {
    const panel = readSource("components/canvas/canvas-cloud-agent-panel.tsx");
    assert.ok(panel.includes('from "@/services/api/agent-runtime"'), "面板必须读管理台的执行 Agent 配置");
    assert.ok(panel.includes("loadAgentRuntimes()"), "面板必须加载执行 Agent 清单");
    assert.ok(panel.includes("selectableAgentRuntimes(agentRuntimes)"), "下拉选项必须来自清单里的可选执行体");
    assert.ok(panel.includes("agentRuntimeRunConfig(agentRuntimes, runConfigSelection)"), "runConfig 必须由配置映射出来");
    assert.ok(panel.includes("agentRuntimeDefaultModel(agentRuntimes, next)"), "默认模型必须取配置里的 default_model_key");
    // 反例：只要面板还引用前端写死的选项串或映射，「来源切换」就没有真正发生。
    assert.ok(!panel.includes("EXECUTION_AGENT_OPTIONS"), "面板不得再引用前端写死的执行 Agent 选项串");
    assert.ok(!panel.includes("executionAgentRunConfig("), "面板不得再走前端写死的执行 Agent 映射");
    // 模型覆盖独立于执行 Agent（既有契约）：没有选执行 Agent 时用户选的模型照发。
    assert.ok(panel.includes("withRunConfigModel(agentRuntimeRunConfig(agentRuntimes, runConfigSelection), runConfigModel)"), "模型覆盖必须仍叠加在执行 Agent 映射之上");
    // 登录后才拉配置：未登录时的 401 不能被当成「读不到配置」缓存下来。
    assert.ok(panel.includes("if (!userId) return;"), "面板必须在登录后才拉执行 Agent 配置");
});

test("侧栏条目按档位常量 + 运行期开关 + 执行 Agent 配置三闸判定", () => {
    const sidebar = readSource("components/layout/workspace-sidebar-nav.tsx");
    // 档位这一闸的标记源搬到了 lib（单一来源），但「侧栏条目仍受编译期档位约束」这条契约不变：
    // 每个域条目都要把档位判定传进三闸函数，缺一个域即红。
    assert.ok(sidebar.includes('from "@/lib/deploy-modules"'), "侧栏必须读统一的档位派生（单一来源）");
    assert.ok(!/declare const __M_/.test(sidebar), "侧栏不得再自带写死的档位常量声明");
    for (const domain of ["drama", "ecommerce", "workbench", "teams"]) {
        assert.ok(sidebar.includes(`deployModuleEnabled("${domain}")`), `侧栏的 ${domain} 域必须走编译期档位闸`);
    }
    assert.ok(sidebar.includes("sidebarEntryVisible("), "侧栏条目必须走三闸判定");
    assert.ok(sidebar.includes("moduleEnabled: deployModuleEnabled("), "三闸的档位这一闸不得被摘掉");
    assert.ok(sidebar.includes("agentKey: NAV_AGENT_KEYS.projects"), "短剧条目必须声明对应的执行 Agent");
    assert.ok(sidebar.includes("agentKey: NAV_AGENT_KEYS.ecommerce"), "电商条目必须声明对应的执行 Agent");
    assert.ok(sidebar.includes("loadAgentRuntimes()"), "侧栏必须读执行 Agent 配置");
    assert.ok(sidebar.includes("if (!user?.id) return;"), "侧栏必须在登录后才拉执行 Agent 配置");
});

test("管理台有 Agent 运行时入口与页面，接口走管理端路径", () => {
    const shell = readSource("pages/admin/components/admin-shell.tsx");
    const router = readSource("router.tsx");
    const api = readSource("services/api/agent-runtime.ts");
    assert.ok(shell.includes('path: "/admin/agent-runtimes"'), "管理台菜单必须有 Agent 运行时入口");
    assert.ok(router.includes('path: "agent-runtimes"'), "Agent 运行时必须有已注册的路由（菜单与路由一一对应）");
    assert.ok(api.includes('"/admin/agent-runtimes"'), "清单接口走管理端路径");
    assert.ok(api.includes("/admin/agent-runtimes/${encodeURIComponent(key)}"), "写入接口走管理端路径");
    assert.ok(api.includes("updateAdminAgentRuntime"), "必须提供写入单个执行 Agent 配置的调用");
});

test("Agent 入口跟着执行体配置走：挂件、命令面板、管理台移动端按钮读同一个投影，保存配置后刷新投影", () => {
    // 面板的行为（收起、留住在跑的轮次）由 cloud-agent-panel-sync.harness.tsx 用真实面板覆盖；这里钉住各入口的接线形态。
    const panel = readSource("components/canvas/canvas-cloud-agent-panel.tsx");
    assert.ok(panel.includes('useWidgets()["agent-launcher"]'), "面板必须从挂件投影取 Agent 入口的显隐，不另读一份执行体配置");
    assert.ok(panel.includes("{!agentEntryShown ? null :"), "挂件要受入口显隐约束");
    assert.ok(panel.includes("{open && agentEntryShown ? ("), "面板要受入口显隐约束");
    const palette = readSource("components/layout/workspace-command-palette.tsx");
    assert.ok(palette.includes('...(agentLauncherVisible ? [{ id: "agent"'), "命令面板的 Agent 条目要受入口显隐约束");
    const shell = readSource("pages/admin/components/admin-shell.tsx");
    assert.ok(shell.includes("{agentLauncherVisible ? ("), "管理台移动端的 Agent 按钮要受入口显隐约束");
    const page = readSource("pages/admin/agent-runtimes-page.tsx");
    assert.ok(page.includes("refreshFeatureAvailability()"), "保存执行体配置后必须把挂件投影刷回 store：入口显隐就是这份配置的投影");
});

test("管理页把不可用原因原样呈现：条目不隐藏、原因不吞掉", () => {
    const card = readSource("pages/admin/components/agent-runtime-card.tsx");
    const page = readSource("pages/admin/agent-runtimes-page.tsx");
    assert.ok(card.includes("runtime.reason"), "卡片必须读后端给出的原因");
    assert.ok(card.includes("state.blockers"), "卡片必须把后端原因原样呈现（按条目列出）");
    assert.ok(card.includes("agentRuntimeStatusMeta(runtime.status)"), "卡片必须显示可用性状态");
    assert.ok(page.includes("runtimes.map"), "清单逐行渲染全部执行体");
    assert.ok(!page.includes("selectableAgentRuntimes"), "管理台不能按「用户能选的」过滤——没接入的候选也要列出来");
    assert.ok(page.includes("catch (cause)"), "保存失败必须把可读原因呈现出来，不静默吞掉");
    // 行为断言（比源码断言更强）：后端给的原因原样到达状态句，只去掉与状态词重复的前缀。
    const state = runtimeState(runtime({ status: "cli_missing", reason: "claude-code 未安装：PATH 上找不到该命令" }));
    assert.equal(state.label, "CLI 未安装");
    assert.ok(
        state.blockers.some((item) => item.includes("PATH 上找不到该命令")),
        "后端给的权威原因必须原样呈现",
    );
    assert.ok(state.next.length > 0, "要告诉管理员下一步该做什么");
    const ready = runtimeState(runtime({ reason: "配置齐备，可以执行" }));
    assert.equal(ready.blockers.length, 0, "可用时不要再重复一遍「可以执行」");
});

test("执行 Agent 的模型范围：绑定渠道 + 允许模型集合；未配置的执行 Agent 不施加限制", () => {
    const runtimes = [runtime({ key: "dramagon", type: "builtin", adapterKey: undefined, configured: false, channelId: "", allowedModelKeys: [] }), runtime({ key: "dsh", channelId: "CHANNEL_000001", allowedModelKeys: ["glm-5"] })];
    assert.deepEqual(agentRuntimeModelScope(runtimes, "dsh"), { channelId: "CHANNEL_000001", allowedModelKeys: ["glm-5"] });
    // 反例：未配置的执行 Agent 不该凭空得到一个范围。
    assert.equal(agentRuntimeModelScope(runtimes, "dramagon"), undefined);
    assert.equal(agentRuntimeModelScope(runtimes, "codex"), undefined, "清单里没有的执行 Agent 不该有范围");
});

test("模型范围过滤：跨渠道的模型不给，范围外的模型不给，范围内的留下；没有范围时原样返回", () => {
    const options = ["CHANNEL_000001::glm-5", "CHANNEL_000001::qwen-3", "CHANNEL_000002::glm-5"];
    assert.deepEqual(filterModelOptionsByAgentScope(options, { channelId: "CHANNEL_000001", allowedModelKeys: [] }), ["CHANNEL_000001::glm-5", "CHANNEL_000001::qwen-3"], "允许集合为空 = 该渠道的模型都可选");
    assert.deepEqual(filterModelOptionsByAgentScope(options, { channelId: "CHANNEL_000001", allowedModelKeys: ["glm-5"] }), ["CHANNEL_000001::glm-5"], "允许集合收窄到指定模型");
    assert.deepEqual(filterModelOptionsByAgentScope(options, { channelId: "CHANNEL_000009", allowedModelKeys: [] }), [], "渠道不匹配时一个都不给");
    assert.deepEqual(filterModelOptionsByAgentScope(options, undefined), options, "没有范围时不做任何过滤");
});

test("面板的模型下拉按「本轮渠道 + 执行 Agent 范围」两道收窄，越界的模型不会发出去", () => {
    const panel = readSource("components/canvas/canvas-cloud-agent-panel.tsx");
    assert.ok(panel.includes("agentRuntimeModelScope(agentRuntimes, runConfigSelection)"), "模型下拉必须按选中执行 Agent 的配置范围收窄");
    assert.ok(panel.includes("filterModelOptionsByAgentScope("), "模型下拉必须走范围过滤");
    assert.ok(panel.includes("decodeChannelModel(option)?.channelId === runChannelId"), "模型下拉只列本轮运行渠道下的模型");
    assert.ok(panel.includes('if (runConfigModel && !allowed.includes(runConfigModel)) setRunConfigModel("")'), "切换执行 Agent 后落在新范围外的选择要被清掉");
});

test("渠道模型编码规则只有一处来源：lib 与配置目录共用同一份", () => {
    const lib = readSource("lib/agent-runtime.ts");
    const options = readSource("stores/config-model-options.ts");
    const channelModel = readSource("lib/channel-model.ts");
    assert.ok(channelModel.includes('export const CHANNEL_MODEL_SEPARATOR = "::";'), "分隔符必须有唯一来源");
    assert.ok(lib.includes('from "./channel-model"'), "lib 的范围判定必须用同一份编码规则");
    assert.ok(options.includes('from "../lib/channel-model"'), "配置目录必须用同一份编码规则");
});
