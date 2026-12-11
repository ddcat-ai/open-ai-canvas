// 02-17：管理台导航不得指向「本档位未装载」的页面。
//
// 背景（真实用户层证据）：personal 档位真机点验时，管理台左栏仍列出「电商 Agent 配置」「工作台工具」，
// 点击落到 SPA 的 404 页（Page not found）——因为这两页的路由在 router.tsx 里被档位常量保护
// （__M_ECOMMERCE__ / __M_WORKBENCH__），关档时整条路由连同 import() 一起从路由表消失，
// 而导航项是静态清单，与路由表之间没有任何一致性约束。
//
// 判据口径：源码级双向一致性——
//   1) 路由表里由档位常量保护的路径，导航项必须声明同名 requireModule；
//   2) 导航项声明了 requireModule，就必须由该模块的档位闸路由提供（防写错模块名 / 写了没人管）；
//   3) requireModule 的取值必须是部署档位里真实存在的模块 key。
// 产物层（personal 构建里 chunk 与路由真的缺席）由 scripts/verify-deploy-profile-chunks.mjs 判，
// 本文件守源码侧，避免「改了导航忘了加 requireModule」这类回归。
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { test } from "node:test";

import { allFeatureRows, featureRowLink } from "../src/pages/admin/components/feature-availability-panel.tsx";
import { DEPLOY_CAPABILITY_OWNERS } from "../src/lib/deploy-modules.generated.ts";

const ROUTER_SRC = fileURLToPath(new URL("../src/router.tsx", import.meta.url));
const ADMIN_SHELL_SRC = fileURLToPath(new URL("../src/pages/admin/components/admin-shell.tsx", import.meta.url));
const FEATURE_PANEL_SRC = fileURLToPath(new URL("../src/pages/admin/components/feature-availability-panel.tsx", import.meta.url));
const DEPLOY_MODULES_SRC = fileURLToPath(new URL("../src/lib/deploy-modules.generated.ts", import.meta.url));

type GatedRoute = { module: string; relativePath: string; adminPath: string };

/** router.tsx 里被档位常量保护的管理台路由清单：模块 → 路由。 */
function gatedAdminRoutes(): GatedRoute[] {
    const source = readFileSync(ROUTER_SRC, "utf8");
    const bindings = [...source.matchAll(/__M_([A-Z]+)__ \? (\w+AdminRoutes)\(\) : \[\]/g)];
    const routes: GatedRoute[] = [];
    for (const binding of bindings) {
        const module = binding[1].toLowerCase();
        const fn = binding[2];
        const body = source.match(new RegExp(`function ${fn}\\(\\): RouteObject\\[\\] \\{([\\s\\S]*?)\\n\\}`));
        assert.ok(body, `router.tsx 里找不到 ${fn} 的函数体`);
        for (const pathMatch of body[1].matchAll(/path:\s*"([^"]+)"/g)) {
            const relativePath = pathMatch[1];
            routes.push({ module, relativePath, adminPath: `/admin/${relativePath}` });
        }
    }
    return routes;
}

type NavItem = { path: string; requireModule?: string };

/** 管理台导航项：path 与可选的 requireModule。 */
function adminNavItems(): NavItem[] {
    const source = readFileSync(ADMIN_SHELL_SRC, "utf8");
    const start = source.indexOf("const adminNavigation");
    assert.notEqual(start, -1, "admin-shell.tsx 里找不到 adminNavigation 清单");
    const end = source.indexOf("\n];", start);
    assert.notEqual(end, -1, "admin-shell.tsx 里找不到 adminNavigation 清单的结束位置");
    const block = source.slice(start, end);
    const items: NavItem[] = [];
    const matches = [...block.matchAll(/path:\s*"([^"]+)"/g)];
    for (const [index, match] of matches.entries()) {
        const rest = block.slice(match.index, matches[index + 1]?.index ?? block.length);
        const moduleMatch = rest.match(/requireModule:\s*"([^"]+)"/);
        items.push({ path: match[1], requireModule: moduleMatch?.[1] });
    }
    return items;
}

function deployModuleKeys(): string[] {
    const source = readFileSync(DEPLOY_MODULES_SRC, "utf8");
    return [...source.matchAll(/^\s{4}(\w+):\s*(?:true|false),/gm)].map((match) => match[1]);
}

test("管理台导航项指向档位闸路由时必须声明同名 requireModule", () => {
    const gated = gatedAdminRoutes();
    assert.ok(gated.length > 0, "没解析出任何档位闸路由，判据本身失效");
    const navItems = adminNavItems();
    assert.ok(navItems.length > 0, "没解析出任何导航项，判据本身失效");

    const missing: string[] = [];
    for (const nav of navItems) {
        const owner = gated.find((route) => route.adminPath === nav.path);
        if (!owner) continue;
        if (nav.requireModule !== owner.module) {
            missing.push(`${nav.path} 由 ${owner.module} 档位闸提供，导航声明的是 ${nav.requireModule ?? "(无)"}`);
        }
    }
    assert.deepEqual(missing, [], `以下导航项会在关档部署里变成死链：\n${missing.join("\n")}`);
});

test("导航项声明的 requireModule 必须由该模块的档位闸路由提供", () => {
    const gated = gatedAdminRoutes();
    const mismatched: string[] = [];
    for (const nav of adminNavItems()) {
        if (!nav.requireModule) continue;
        const owned = gated.filter((route) => route.adminPath === nav.path);
        if (owned.length === 0 || !owned.some((route) => route.module === nav.requireModule)) {
            mismatched.push(`${nav.path} 声明 ${nav.requireModule}，但该路径不由这个模块的档位闸提供`);
        }
    }
    assert.deepEqual(mismatched, [], `\n${mismatched.join("\n")}`);
});

test("requireModule 的取值必须是部署档位里真实存在的模块 key", () => {
    const known = new Set(deployModuleKeys());
    assert.ok(known.size > 0, "没解析出档位模块清单，判据本身失效");
    const unknown = adminNavItems()
        .map((nav) => nav.requireModule)
        .filter((module): module is string => Boolean(module))
        .filter((module) => !known.has(module));
    assert.deepEqual([...new Set(unknown)], [], "导航项用了档位里不存在的模块 key");
});

test("关档域的管理台页面（电商 / 工作台）必须声明档位闸", () => {
    const navItems = adminNavItems();
    const byPath = new Map(navItems.map((nav) => [nav.path, nav]));
    assert.equal(byPath.get("/admin/ecommerce/agent")?.requireModule, "ecommerce");
    assert.equal(byPath.get("/admin/ecommerce/library")?.requireModule, "ecommerce");
    assert.equal(byPath.get("/admin/workbench-tools")?.requireModule, "workbench");
});

test("功能开放卡片：本档位未装载的域不给配置链接（那是死链）", () => {
    // 目标页面随档位闸一起不在产物里，给链接点进去只剩「页面不存在」。
    const row = { key: "ecommerceEnabled", title: "电商 Agent", location: "侧栏", description: "", icon: null, module: "ecommerce", link: { to: "/admin/ecommerce/agent", label: "电商 Agent 配置" } };
    assert.equal(featureRowLink(row as never, "notLoaded"), null, "未装载的域仍然给了配置链接");
    assert.notEqual(featureRowLink(row as never, "on"), null, "已装载的域反而没有配置链接");
});

test("功能开放卡片里声明的链接目标必须由它所属域的档位闸路由提供", () => {
    // 卡片归哪个域，读生成物里的归属表（DEPLOY_CAPABILITY_OWNERS）——面板不再手写 module 字段，
    // 这里也不能再从源码正则里抠那份已经不存在的手写声明。
    const gated = gatedAdminRoutes();
    const links = allFeatureRows.filter((row) => Boolean(row.link));
    assert.ok(links.length > 0, "没解析出任何功能卡片链接，判据本身失效");
    const dangling: string[] = [];
    for (const row of links) {
        const link = row.link!.to;
        const owner = gated.find((route) => route.adminPath === link);
        if (!owner) {
            dangling.push(`${link} 不在任何档位闸路由里（若是常驻页面请从本判据里排除）`);
            continue;
        }
        // 这一行归哪个插件域：来自生成物的归属表（唯一声明处）。
        const ownerModule = DEPLOY_CAPABILITY_OWNERS[row.key as keyof typeof DEPLOY_CAPABILITY_OWNERS];
        if (ownerModule !== owner.module) {
            dangling.push(`${link} 由 ${owner.module} 档位闸提供，但功能「${row.title}」归 ${ownerModule ?? "(核心能力)"}`);
        }
    }
    assert.deepEqual(dangling, [], `\n${dangling.join("\n")}`);
});
