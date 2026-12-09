// 01-19：画布核心对短剧域专属入口的动态 import 必须按部署档位 gate。
// 判据分工：本文件验源码形态 + gate 语义（用真实源码片段求值，import 换成 stub）；
// 产物里 chunk 是否真缺席由 scripts/verify-deploy-profile-chunks.mjs 的 personal 构建判定。
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const SPECIFIER = "@/lib/canvas/drama-previs";
const GATE = "__M_DRAMA__";
const CLOSED_MESSAGE = "当前部署未启用短剧，剧情段投送不可用";
const SRC_ROOT = fileURLToPath(new URL("../src", import.meta.url));
const SOURCE = readFileSync(new URL("../src/pages/canvas/use-canvas-previs.ts", import.meta.url), "utf8");

const loaderMatch = SOURCE.match(/const loadDramaPrevisModule = ([^;]+);/);
const guardMatch = SOURCE.match(/if \(!loadDramaPrevisModule\) throw new Error\("([^"]+)"\);/);

/** 用真实源码里的条件展开求值；只把 import() 换成 stub，其余原样执行。 */
function evaluateLoader(flag: boolean, calls: string[]) {
    assert.ok(loaderMatch, "use-canvas-previs.ts 必须保留 loadDramaPrevisModule 的条件展开声明");
    const initializer = loaderMatch[1];
    const stubbed = initializer.replace(/import\(\s*("[^"]+")\s*\)/, "stubImport($1)");
    assert.notEqual(stubbed, initializer, "动态 import 语句必须能被替换成 stub 后求值，否则本测试没有真正执行 gate");
    const factory = new Function("__M_DRAMA__", "stubImport", `"use strict"; return (${stubbed});`);
    const stubImport = (specifier: string) => {
        calls.push(specifier);
        return Promise.resolve({ buildDramaPrevisScene: () => ({}), findDramaPrevisDraft: () => undefined });
    };
    return factory(flag, stubImport) as (() => Promise<{ buildDramaPrevisScene: unknown; findDramaPrevisDraft: unknown }>) | null;
}

/** 用真实源码里的 guard 语句求值。 */
function evaluateGuard() {
    assert.ok(guardMatch, "prepareDramaPrevis 必须先判空再解构，否则档位关闭时会崩在解构上");
    return new Function("loadDramaPrevisModule", `if (!loadDramaPrevisModule) throw new Error(${JSON.stringify(guardMatch[1])});`) as (loader: unknown) => void;
}

const MAX_DEPTH = 12;
const MAX_FILES = 4000;

function listSourceFiles(dir: string, depth = 0, out: string[] = []): string[] {
    if (depth > MAX_DEPTH || out.length >= MAX_FILES) return out;
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
        if (out.length >= MAX_FILES) break;
        const full = join(dir, entry.name);
        if (entry.isDirectory()) {
            if (["node_modules", "test", "tests", "__tests__"].includes(entry.name)) continue;
            listSourceFiles(full, depth + 1, out);
        } else if (/\.(ts|tsx)$/.test(entry.name) && !/\.test\.(ts|tsx)$/.test(entry.name)) {
            out.push(full);
        }
    }
    return out;
}

test("档位常量声明在模块顶层，短剧预演入口的动态 import 只出现在 __M_DRAMA__ 条件展开里", () => {
    assert.ok(SOURCE.includes(`declare const ${GATE}: boolean;`), "必须声明构建期常量 __M_DRAMA__（vite.config.ts 的 define 注入）");
    const dynamicImports = [...SOURCE.matchAll(/import\(\s*"@\/lib\/canvas\/drama-previs"\s*\)/g)];
    assert.equal(dynamicImports.length, 1, "动态 import 只能有一处，且必须是被 gate 的那一处");
    assert.equal(SOURCE.match(/await\s+import\("@\/lib\/canvas\/drama-previs"\)/), null, "调用点不得再保留未 gate 的 await import");
    const initializer = loaderMatch?.[1] ?? "";
    assert.ok(initializer.startsWith(`${GATE} ?`), "条件展开的判定必须是构建期常量本身");
    assert.ok(initializer.includes(`import("${SPECIFIER}")`), "full 档位必须仍然 import 同一个模块路径");
    assert.ok(initializer.trimEnd().endsWith(": null"), "档位关闭时整条省略为 null（不置成空函数）");
});

test("full 档位：同一 import 路径、同一调用时序", async () => {
    const calls: string[] = [];
    const loader = evaluateLoader(true, calls);
    assert.equal(typeof loader, "function", "full 档位必须仍然产出可调用的 import 加载器");
    const module = await loader!();
    assert.deepEqual(calls, [SPECIFIER], "full 档位仍然 import 同一个模块路径");
    assert.equal(typeof module.buildDramaPrevisScene, "function");
    assert.equal(typeof module.findDramaPrevisDraft, "function");
    assert.doesNotThrow(() => evaluateGuard()(loader), "full 档位不得触发档位关闭分支");
    assert.ok(SOURCE.indexOf("await loadDramaPrevisModule()") < SOURCE.indexOf("画布或账号已切换"), "import 必须仍在账号/画布切换校验之前发起");
});

test("personal 档位：不产生 import 语句，调用点抛可读错误而不是崩溃或静默空结果", () => {
    const calls: string[] = [];
    const loader = evaluateLoader(false, calls);
    assert.equal(loader, null, "档位关闭时不得留下任何 import 语句（chunk 才不会进产物）");
    assert.deepEqual(calls, [], "档位关闭时不得发起 import");
    assert.equal(guardMatch?.[1], CLOSED_MESSAGE, "关闭态错误文案必须可读且与票面一致");
    assert.throws(
        () => evaluateGuard()(loader),
        (error: unknown) => {
            assert.ok(error instanceof Error, "必须抛 Error");
            assert.ok(!(error instanceof TypeError), "不得崩在解构/解引用上（TypeError）");
            assert.equal(error.message, CLOSED_MESSAGE);
            return true;
        },
    );
});

test("回归护栏：web/src 下动态 import 短剧预演入口的站点只有已 gate 的这一处", () => {
    const importers = listSourceFiles(SRC_ROOT)
        .filter((file) => new RegExp(`import\\(\\s*["']${SPECIFIER}["']\\s*\\)`).test(readFileSync(file, "utf8")))
        .map((file) => relative(SRC_ROOT, file).split("\\").join("/"))
        .sort();
    assert.deepEqual(importers, ["pages/canvas/use-canvas-previs.ts"], "新增未 gate 的动态 import 站点会让 drama-previs 重新进 personal 产物");
    assert.ok(SOURCE.includes(GATE), "唯一站点必须带档位常量");
});
