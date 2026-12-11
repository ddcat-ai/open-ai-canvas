import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("电商首页与画布草稿隔离回归", () => {
    const result = Bun.spawnSync([process.execPath, "test", "./test/fixtures/shop-draft-isolation.harness.ts"], { cwd: resolve(import.meta.dir, ".."), timeout: 30000 });
    const output = new TextDecoder().decode(result.stdout) + new TextDecoder().decode(result.stderr);
    expect(result.exitCode, output).toBe(0);
    expect(output).toContain("8 pass");
}, 35000);
