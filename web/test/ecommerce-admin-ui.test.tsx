import { expect, test } from "bun:test";
import { resolve } from "node:path";

// Keep AntD/happy-dom globals isolated from other test files in the shared Bun process.
test("电商后台知识库搜索防乱序与行业品类窄屏布局在独立 DOM 中通过", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/ecommerce-admin-ui.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("0 fail");
}, 60000);
