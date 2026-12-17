// 02-19：功能开放的**挂件显隐投影（widgets）**契约守卫。
//
// 实测事故（2026-12-09 组合测试发现）：关掉「任务中心」与「积分计费」开关后，
// **新登录的普通用户仍看到「历史」入口与积分余额**——因为：
//   - 登录/会话恢复的 payload 只有 features，没有 widgets（AuthSessionPayload 不含该字段）；
//   - store 的 setFeatures 在没收到 widgets 时把挂件显隐**重置为默认值（= 全开）**。
// 同一个错误投影还波及 credits-balance（积分余额）与 inspirations（灵感署名）。
//
// 本文件守三件事：
//   1) 后端三个返回开关的接口都要带 widgets 投影（与 /features 同源）；
//   2) 前端 setFeatures 在**没传** widgets 时必须**保留现值**，不得重置为默认（全开）；
//   3) 登录/会话恢复路径必须补拉一次带 widgets 的取数。
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const SRC_ROOT = fileURLToPath(new URL("../src", import.meta.url));
const readSource = (relative: string) => readFileSync(join(SRC_ROOT, relative), "utf8");
const BACKEND_ROOT = fileURLToPath(new URL("../../backend", import.meta.url));
const readBackend = (relative: string) => readFileSync(join(BACKEND_ROOT, relative), "utf8");

test("后端：返回功能开关的三个接口都要带 widgets 投影（挂件显隐与 features 同源）", () => {
    const handler = readBackend("internal/handler/feature_availability.go");
    // /features、/admin/settings/features(GET)、/admin/settings/features(PATCH)
    const withWidgets = (handler.match(/ProjectWidgets\(/g) || []).length;
    assert.ok(withWidgets >= 3, `三个接口都要投影 widgets，实际只有 ${withWidgets} 处`);
});

test("后端：三个接口下发的 widgets 都带 Agent 启动器的投影（从执行体配置派生，不另开接口）", () => {
    const handler = readBackend("internal/handler/feature_availability.go");
    const withLauncher = (handler.match(/app\.WithAgentLauncher\(app\.ProjectWidgets\([^)]*\), svc\.AgentLauncherAvailable\(\)\)/g) || []).length;
    const projected = (handler.match(/ProjectWidgets\(/g) || []).length;
    // 每一处 flag 投影都要补上启动器：漏一处，那个接口下发的就是不带 agent-launcher 的旧形状。
    assert.ok(projected >= 3, `三个接口都要投影 widgets，实际只有 ${projected} 处`);
    assert.equal(withLauncher, projected, "每一处 widgets 投影都要带 Agent 启动器");
    const binding = readBackend("internal/app/cloud_agent_runtime_binding.go");
    assert.ok(binding.includes('key == "" && s.defaultAgentRuntimeDisabled()'), "不点名执行体的 run 必须跟着默认执行体的启停走，否则停用对默认链路不生效");
});

test("前端：setFeatures 没收到 widgets 时必须保留现值，不能重置为默认（默认 = 全开）", () => {
    const store = readSource("stores/use-user-store.ts");
    const block = store.slice(store.indexOf("setFeatures: (features, widgets)"), store.indexOf("setFeatures: (features, widgets)") + 400);
    assert.ok(block.includes("state.widgets"), "widgets 缺失时必须沿用 state.widgets（保留现值）");
    assert.ok(!/widgets:\s*\{\s*\.\.\.defaultWidgetAvailability,\s*\.\.\.widgets\s*\}/.test(block), "不得在未提供 widgets 时重置为默认投影");
});

test("前端：功能开放状态的取数入口必须同时带回 features 与 widgets", () => {
    const session = readSource("lib/user-session.ts");
    const payloadType = readSource("services/api/auth.ts");
    // 事实：登录 payload 的类型里没有 widgets 字段。
    const typeBlock = payloadType.slice(payloadType.indexOf("export type AuthSessionPayload"), payloadType.indexOf("export type AuthSessionPayload") + 700);
    assert.ok(!typeBlock.includes("widgets"), "AuthSessionPayload 不含 widgets（这是本缺陷的前提）");
    // 因此从服务端取功能开放状态时，features 与 widgets 必须一起带回、一起写进 store。
    assert.ok(session.includes("setFeatures(payload.features, payload.widgets)"), "取数入口必须同时写 features 与 widgets");
    // 刷新点唯一：工作区布局挂载时（覆盖「登录后」与「页面刷新 / 新开标签页」两条路径）。
    const layout = readSource("layouts/user-layout.tsx");
    assert.ok(layout.includes("getFeatureAvailability()"), "挂载刷新必须走带 widgets 的取数接口");
});

test("前端：管理台改开关后要把返回的 widgets 一并写进 store", () => {
    const welcome = readSource("pages/admin/settings/components/welcome-setting.tsx");
    assert.ok(welcome.includes("setFeatures(features, widgets)"), "欢迎页保存后必须连 widgets 一起写回");
    const api = readSource("services/api/auth.ts");
    assert.ok(api.includes("http.patch<{ features: FeatureAvailability; widgets?: PartialWidgetAvailability }>"), "管理台保存接口的返回类型必须含 widgets");
});

test("前端：页面挂载时必须刷一次功能开放状态（不能只靠 visibilitychange）", () => {
    // 实测：刷新只挂在 visibilitychange 上 → 页面刷新 / 新开标签页继续用 localforage 的旧值，
    // 「切换即保存，前台立即生效」不成立（关掉任务中心后刷新页面，任务入口仍在）。
    const layout = readSource("layouts/user-layout.tsx");
    const mountAt = layout.indexOf("void refresh();");
    const listenerAt = layout.indexOf('document.addEventListener("visibilitychange"');
    assert.ok(mountAt > 0, "挂载时必须主动刷一次功能开放状态");
    assert.ok(mountAt < listenerAt, "挂载刷新要挂在 visibilitychange 监听之前（同一处 effect 内）");
    // 管理台工作区不能跳过：会话恢复的 payload 只有 features 没有 widgets，
    // agent-launcher 挂件在管理台也渲染（管理员把执行体停了，新开的标签页要先按投影收起）。
    const refreshEffect = layout.slice(layout.lastIndexOf("useEffect(() => {", mountAt), mountAt);
    assert.ok(refreshEffect.includes("if (!userId) return;"), "挂载刷新的守卫只判登录态");
    assert.ok(!refreshEffect.includes("adminWorkspace"), "挂载刷新不能跳过管理台工作区（agent-launcher 挂件在管理台也渲染）");
});
