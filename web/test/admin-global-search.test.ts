import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("后台全局搜索点击结果跳转，键盘选择与无结果状态正常", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/admin-global-search.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
}, 35000);

test("全局搜索与页面工具栏共用布局，不额外占用后台壳层高度", async () => {
    const [shell, css] = await Promise.all([Bun.file(new URL("../src/pages/admin/components/admin-shell.tsx", import.meta.url)).text(), Bun.file(new URL("../src/pages/admin/components/admin-global-search.css", import.meta.url)).text()]);

    expect(shell).toContain("<AdminSearchEntriesContext.Provider value={searchEntries}>");
    expect(shell).toContain("<header className=\"admin-page-header flex shrink-0 flex-col lg:flex-row lg:items-center lg:justify-between\">");
    expect(shell).toContain("{searchEntries.length ? <AdminGlobalSearch entries={searchEntries} /> : null}");
    expect(css).toContain(".admin-page-actions .admin-global-search");
    expect(css).toContain("@media (min-width: 1024px)");
    expect(css).toContain("flex-wrap: nowrap;");
    expect(css).toContain("@media (max-width: 1023px)");
    expect(css).toContain(".admin-page-header");
    expect(css).toContain("flex-basis: 100%;");
    expect(css).toContain("height: var(--admin-control-h);");
    expect(css).toContain(".admin-page-actions .admin-page-theme-toggle");
});
