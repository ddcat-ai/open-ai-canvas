import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { explainPlugin } from "../src/pages/admin/components/plugin-tree-drawer";
import { pluginStateBadge, type PluginTreeNode } from "../src/pages/admin/components/plugin-tree-view";
import { defaultFeatureAvailability } from "../src/stores/use-user-store";

// 插件树视图（部署插件的依赖树 + 详情抽屉 + 批量开关）的渲染断言跑在独立进程里：
// AntD / happy-dom 的全局对象在共享的 Bun 进程里会互相污染（同 ecommerce-admin-ui.test.tsx 的做法）。
test("插件树的依赖树、抽屉与批量开关在独立 DOM 中通过", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/plugin-tree.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("0 fail");
}, 60000);

// G-03-2：核心插件常驻、不占档位模块位——文案不能说成「随档位装载」，
// 那会引导管理员去改档位档案（登记核心插件会直接构建失败）。
const CORE_PLUGIN: PluginTreeNode = { id: "agents-runtime", kind: "core-plugin", name: "Agent 执行体", capabilities: [{ id: "agent-runtime" }], dependencies: [] };
const BUSINESS_PLUGIN: PluginTreeNode = { id: "ark", kind: "feature", name: "方舟资产", capabilities: [{ id: "ark-assets" }], dependencies: [] };

test("核心插件的状态文案是「随部署常驻」：改档位关不掉它", () => {
    expect(pluginStateBadge(CORE_PLUGIN, "assembly", defaultFeatureAvailability).label).toBe("随部署常驻");
    // 业务插件的装配型节点仍说「随档位装载」（它们确实随档位装配）。
    expect(pluginStateBadge(BUSINESS_PLUGIN, "assembly", defaultFeatureAvailability).label).toBe("随档位装载");

    const explanation = explainPlugin(CORE_PLUGIN, "assembly", []);
    expect(explanation).toContain("随部署常驻");
    expect(explanation).not.toContain("随档位装载");
    expect(explanation).not.toContain("关掉它得改部署档位");
});

const ADMIN_SHELL_SRC = fileURLToPath(new URL("../src/pages/admin/components/admin-shell.tsx", import.meta.url));
const ROUTER_SRC = fileURLToPath(new URL("../src/router.tsx", import.meta.url));
const ROUTE_PAGES_SRC = fileURLToPath(new URL("../src/pages/admin/admin-route-pages.tsx", import.meta.url));
const PANEL_SRC = fileURLToPath(new URL("../src/pages/admin/components/feature-availability-panel.tsx", import.meta.url));

// 03-R5（用户裁决）：「市场页降级成功能开放页的一个视图、撤掉独立入口」。
// 独立入口撤掉了，插件视图还在功能开放页里——两件事都要有判据。
test("插件市场不再是独立入口：侧栏没有它，路由也没有", () => {
    const shell = readFileSync(ADMIN_SHELL_SRC, "utf8");
    expect(shell).not.toContain("/admin/plugin-market");
    expect(shell).not.toContain("插件市场");

    const router = readFileSync(ROUTER_SRC, "utf8");
    expect(router).not.toContain("plugin-market");
    expect(router).not.toContain("PluginMarketPage");
});

test("插件视图是「功能开放」页的第三个视图", () => {
    const routes = readFileSync(ROUTE_PAGES_SRC, "utf8");
    // 三个看法看同一批开关：依赖 / 分组 / 插件。
    expect(routes).toContain('value: "dependency"');
    expect(routes).toContain('value: "group"');
    expect(routes).toContain('value: "plugin"');
    expect(routes).toContain("view={view}");

    const panel = readFileSync(PANEL_SRC, "utf8");
    expect(panel).toContain('view === "plugin"');
    expect(panel).toContain("PluginTreeView");
    expect(panel).toContain("PluginTreeDrawer");
});

test("开关只有一条写路径：单项与整组都走同一个出口（同一 PATCH、同一回显校验）", () => {
    const panel = readFileSync(PANEL_SRC, "utf8");
    // 面板里只有一个 PATCH 出口：多一个调用点就是多一条写路径。
    const patchCalls = panel.match(/updateAdminFeatureAvailability\(/g) ?? [];
    expect(patchCalls.length).toBe(1);
    expect(panel).toContain("commitFeatures");
    // 单项与整组都落到它上面。
    expect(panel).toContain('commitFeatures(expected, { kind: "feature", key }');
    expect(panel).toContain('commitFeatures(expected, { kind: "plugin", id: node.id }');
});

test("插件视图的写路径与「功能开放」页共用：都读同一批 flag、同一份回显校验", () => {
    const panel = readFileSync(PANEL_SRC, "utf8");
    // 整组开关写的就是功能开放那批 flag（不是另立一套状态）。
    expect(panel).toContain("pluginRuntimeFlags");
    expect(panel).toContain("toEditablePayload");
    expect(panel).toContain("sameEditableFeatures");
});
