// 02-02：部署档位与运行期开关串联——「本档位存在的域」只有一份来源。
//
// 判据分工：跨端一致性（档案 JSON / 前端生成物 / 后端生成物）与派生关系在这里跑；
// 页面接线形态用源码断言钉住（同 web/test/agent-runtime-console.test.ts 的形态，
// 真实渲染由浏览器验收）。
// 用 node:test + 相对路径导入：`node --test web/test/deploy-profile-single-source.test.ts` 与
// `bun test web/test/deploy-profile-single-source.test.ts` 都能跑（不引 bun:test、不用 @/ 别名）。
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { fileURLToPath } from "node:url";

import { DEPLOY_CAPABILITY_OWNERS, DEPLOY_MODULES } from "../src/lib/deploy-modules.generated.ts";
import { deployEnabledModules, deployModuleEnabled, deployModuleMap, moduleEnabledIn } from "../src/lib/deploy-modules.ts";

const REPO_ROOT = fileURLToPath(new URL("../../", import.meta.url));
const SRC_ROOT = fileURLToPath(new URL("../src", import.meta.url));
const readSource = (relative: string) => readFileSync(new URL(`../src/${relative}`, import.meta.url), "utf8");
const readRepoFile = (relative: string) => readFileSync(new URL(`../../${relative}`, import.meta.url), "utf8");

type ModuleMap = Record<string, boolean>;

function parseProfileJson(relative: string): { profile: string; modules: ModuleMap } {
    return JSON.parse(readRepoFile(relative)) as { profile: string; modules: ModuleMap };
}

function parseFrontendGenerated(source: string): ModuleMap {
    const body = source.match(/export const DEPLOY_MODULES = \{([\s\S]*?)\} as const;/);
    assert.ok(body, "前端生成物必须声明 DEPLOY_MODULES 常量");
    return Object.fromEntries([...body[1].matchAll(/([A-Za-z_][A-Za-z0-9_]*):\s*(true|false)/g)].map((match) => [match[1], match[2] === "true"]));
}

function parseBackendGenerated(source: string): ModuleMap {
    const body = source.match(/var EnabledModules = map\[string\]bool\{([\s\S]*?)\}/);
    assert.ok(body, "后端生成物必须声明 EnabledModules 表");
    return Object.fromEntries([...body[1].matchAll(/"([^"]+)":\s*(true|false)/g)].map((match) => [match[1], match[2] === "true"]));
}

/** 源码里实际被档位闸住的域 key（从接线处取，不手抄清单）。 */
function gatedKeys(source: string, pattern: RegExp): string[] {
    return [...new Set([...source.matchAll(pattern)].map((match) => match[1]))].sort();
}

const SIDEBAR = "components/layout/workspace-sidebar-nav.tsx";
const TOP_BAR = "components/layout/workspace-top-bar.tsx";
const ADMIN_SHELL = "pages/admin/components/admin-shell.tsx";
const FEATURE_PANEL = "pages/admin/components/feature-availability-panel.tsx";

test("三份档位材料逐 key 逐取值一致：档案 JSON = 前端生成物 = 后端生成物", () => {
    const profile = parseProfileJson("deploy/profiles/full.json");
    const frontend = parseFrontendGenerated(readRepoFile("web/src/lib/deploy-modules.generated.ts"));
    const backend = parseBackendGenerated(readRepoFile("backend/internal/app/modules_generated.go"));

    // 期望值从档案 JSON 现场读：测试里不复制模块清单（那才是第二套事实源）。
    assert.deepEqual(Object.keys(frontend).sort(), Object.keys(profile.modules).sort(), "前端生成物的模块 key 必须与档案 JSON 逐项一致");
    assert.deepEqual(Object.keys(backend).sort(), Object.keys(profile.modules).sort(), "后端生成物的模块 key 必须与档案 JSON 逐项一致");
    for (const [key, value] of Object.entries(profile.modules)) {
        assert.equal(frontend[key], value, `前端生成物的 ${key} 取值必须与档案 JSON 一致`);
        assert.equal(backend[key], value, `后端生成物的 ${key} 取值必须与档案 JSON 一致`);
    }
});

test("deployEnabledModules() 是生成物真值子集的派生，不是另立的一份开关表", () => {
    const expected = Object.keys(DEPLOY_MODULES)
        .filter((key) => DEPLOY_MODULES[key as keyof typeof DEPLOY_MODULES])
        .sort();
    assert.deepEqual(deployEnabledModules().sort(), expected, "本档位装载的域清单必须等于生成物里取值为 true 的 key 集合");
    assert.deepEqual(Object.keys(deployModuleMap).sort(), Object.keys(DEPLOY_MODULES).sort(), "档位模块表必须就是生成物本身");
    for (const key of Object.keys(DEPLOY_MODULES)) {
        assert.equal(deployModuleEnabled(key as keyof typeof DEPLOY_MODULES), DEPLOY_MODULES[key as keyof typeof DEPLOY_MODULES], `${key} 的档位判定必须与生成物一致`);
    }
});

test("档位标记只有一份来源：侧栏、顶栏、管理台都读 lib 派生的那一份", () => {
    const lib = readSource("lib/deploy-modules.ts");
    assert.ok(lib.includes('from "./deploy-modules.generated.ts"'), "lib 必须从生成物派生，不得另抄一份模块清单");
    assert.ok(!/__M_[A-Z]+__/.test(lib), "lib 不得再自带写死的档位常量映射");

    for (const [name, file] of [
        ["侧栏", SIDEBAR],
        ["顶栏", TOP_BAR],
        ["管理台", ADMIN_SHELL],
        ["功能开放面板", FEATURE_PANEL],
    ] as const) {
        const source = readSource(file);
        assert.ok(!/declare const __M_/.test(source), `${name}不得再自带编译期档位常量声明（第二套开关来源）`);
        assert.ok(source.includes("@/lib/deploy-modules"), `${name}必须读同一份派生`);
        assert.ok(!/const deployModuleEnabled = \{/.test(source), `${name}不得再写死 key → 开关的映射`);
    }
});

test("personal 档位：被闸住的域一个都不装载，入口必然不出现", () => {
    const personal = parseProfileJson("deploy/profiles/personal.json");
    for (const [key, value] of Object.entries(personal.modules)) {
        assert.equal(value, false, `personal 档位的 ${key} 在档案里必须是关闭的`);
        assert.equal(moduleEnabledIn(personal.modules, key), false, `personal 档位下 ${key} 不装载`);
    }

    const sidebarKeys = gatedKeys(readSource(SIDEBAR), /deployModuleEnabled\("([^"]+)"\)/g);
    const topBarKeys = gatedKeys(readSource(TOP_BAR), /deployModuleEnabled\("([^"]+)"\)/g);
    const shellKeys = gatedKeys(readSource(ADMIN_SHELL), /requireModule: "([^"]+)"/g);
    // 功能开放卡片按档位闸的域 = 生成物里的「能力 → 拥有它的插件」归属表（03-R4 起：
    // 面板不再手写 module 字段，归属只有一份声明处）。
    const panelKeys = Object.values(DEPLOY_CAPABILITY_OWNERS);

    assert.ok(sidebarKeys.length > 0, "侧栏的域条目必须走档位闸");
    assert.ok(topBarKeys.length > 0, "顶栏的团队入口必须走档位闸");
    assert.ok(shellKeys.length > 0, "管理台菜单必须按档位闸");
    assert.ok(panelKeys.length > 0, "功能开放卡片必须按档位闸");
    assert.ok(readSource(FEATURE_PANEL).includes("DEPLOY_CAPABILITY_OWNERS"), "功能开放面板必须读生成物里的归属表（不手写第二份）");

    for (const key of [...sidebarKeys, ...topBarKeys, ...shellKeys, ...panelKeys]) {
        assert.ok(key in DEPLOY_MODULES, `闸住的域 ${key} 必须登记在生成物里（不许出现清单外的 key）`);
        assert.equal(moduleEnabledIn(personal.modules, key), false, `personal 档位下 ${key} 不装载 → 入口不出现 / 卡片显示未装载`);
    }
});

test("full 档位：闸住的域全部装载，档位这一闸不改变今天的显示", () => {
    const full = parseProfileJson("deploy/profiles/full.json");
    const sidebarKeys = gatedKeys(readSource(SIDEBAR), /deployModuleEnabled\("([^"]+)"\)/g);
    const topBarKeys = gatedKeys(readSource(TOP_BAR), /deployModuleEnabled\("([^"]+)"\)/g);
    const shellKeys = gatedKeys(readSource(ADMIN_SHELL), /requireModule: "([^"]+)"/g);
    const panelKeys = Object.values(DEPLOY_CAPABILITY_OWNERS);

    for (const key of [...sidebarKeys, ...topBarKeys, ...shellKeys, ...panelKeys]) {
        assert.equal(moduleEnabledIn(full.modules, key), true, `full 档位下 ${key} 必须装载（否则档位这一闸误伤了今天的行为）`);
    }
    assert.deepEqual(deployEnabledModules().sort(), Object.keys(DEPLOY_MODULES).sort(), "full 档位下全部域都在");
});

test("功能开放卡片：本档位未装载的域显示「本档位未装载」，不算已开放且不可点", () => {
    const panel = readSource(FEATURE_PANEL);
    assert.ok(panel.includes('"notLoaded"'), "行状态必须多出「本档位未装载」这一态");
    assert.ok(panel.includes('label="本档位未装载"'), "徽标文案必须是「本档位未装载」，不能显示「已开放」");
    assert.ok(panel.includes("本档位未装载该模块，需换部署档位才能开放"), "行内必须说明为什么不能开放");
    assert.ok(panel.includes('state === "notLoaded"'), "未装载的行必须被单独判出来");

    const openCountLine = panel.split("\n").find((line) => line.includes("const openCount")) ?? "";
    assert.ok(openCountLine.includes('state === "on" || state === "partial"'), "已开放计数只算 on / partial");
    assert.ok(!openCountLine.includes("notLoaded"), "未装载的行不计入已开放计数");

    const groupCountBlock = panel.slice(panel.indexOf("const enabled = rows.filter"), panel.indexOf("const enabled = rows.filter") + 400);
    assert.ok(groupCountBlock.includes('state !== "notLoaded"'), "分组计数同样排除未装载的行");
    assert.ok(groupCountBlock.includes('state !== "blocked"'), "分组计数仍然排除被上级挡住的行");

    // 未装载 / 被上级挡住的行**不摆开关**：改了也不生效，给一个点不动的控件只会让人反复试。
    const switchableLine = panel.split("\n").find((line) => line.includes("const switchable")) ?? "";
    assert.ok(switchableLine.includes('state !== "notLoaded"'), "未装载的行不摆开关");
    assert.ok(switchableLine.includes('state !== "blocked"'), "被上级挡住的行不摆开关");
    assert.ok(panel.includes("{switchable ? ("), "开关必须被这个守卫包起来");
});
