import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("制作设置方案默认预览平台推荐，可套用、分享和管理个人方案", () => {
    const run = Bun.spawnSync([process.execPath, "test", "./test/fixtures/drama-settings-schemes.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60_000 });
    const output = new TextDecoder().decode(run.stdout) + new TextDecoder().decode(run.stderr);
    expect(run.exitCode, output).toBe(0);
    expect(output).toContain("0 fail");
}, 60_000);
