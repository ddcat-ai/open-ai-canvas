import { expect, test } from "bun:test";
import { resolve } from "node:path";

test("新建短剧使用平台方案，作品草稿独立恢复", () => {
    const run = Bun.spawnSync([process.execPath, "test", "./test/fixtures/drama-create-platform-preset.harness.tsx"], { cwd: resolve(import.meta.dir, ".."), timeout: 60_000 });
    const output = new TextDecoder().decode(run.stdout) + new TextDecoder().decode(run.stderr);
    expect(run.exitCode, output).toBe(0);
    expect(output).toContain("0 fail");
});
