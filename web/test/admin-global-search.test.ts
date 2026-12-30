import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("后台全局搜索点击结果跳转，键盘选择与无结果状态正常", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/admin-global-search.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
}, 35000);

test("全局搜索内嵌于侧栏头部，单层 SiteHeader 不重复页面标题", async () => {
    const [shell, css] = await Promise.all([Bun.file(new URL("../src/pages/admin/components/admin-shell.tsx", import.meta.url)).text(), Bun.file(new URL("../src/pages/admin/components/admin-global-search.css", import.meta.url)).text()]);

    expect(shell).toContain("<AdminSearchEntriesContext.Provider value={searchEntries}>");
    expect(shell).toContain('className="admin-sidebar-search shrink-0"');
    expect(shell).toContain('<header className="admin-page-header flex shrink-0 items-center justify-between">');
    expect(shell).toContain("<AdminGlobalSearch entries={searchEntries} />");
    expect(css).toContain(".admin-sidebar-search");
    expect(css).toContain(".admin-kbd");
});
